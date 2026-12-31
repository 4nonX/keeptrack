package library

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"keeptrack/internal/detect"
	"keeptrack/internal/trackers"
)

const (
	pullEvery = 30 * time.Minute
	// pushEvery is the shortest time between two rounds of sending changes.
	pushEvery = time.Minute
	syncTick  = 5 * time.Second
)

// Connection states.
const (
	connPending = "pending" // the login is not finished
	connActive  = "active"
	connExpired = "expired" // the service wants a new login
)

// Connection is an account or profile on another service, as the web app sees it.
type Connection struct {
	Service string `json:"service"`
	State   string `json:"state"`
	Account string `json:"account"`
	// Push reports whether changes made here are sent there.
	Push       bool       `json:"push"`
	ClientID   string     `json:"client_id"`
	OpenURL    string     `json:"open_url"`
	UserCode   string     `json:"user_code"`
	LastSyncAt *time.Time `json:"last_sync_at"`
	LastError  string     `json:"last_error"`
	Received   int        `json:"received"`
	Sent       int        `json:"sent"`
	Busy       bool       `json:"busy"`
}

// connectionKey tells the connections of all people apart.
type connectionKey struct{ person, service string }

type connection struct {
	Person     string           `db:"person_id"`
	Service    string           `db:"service"`
	State      string           `db:"state"`
	Account    string           `db:"account"`
	Push       bool             `db:"push"`
	App        trackers.App     `db:"app"`
	Tokens     trackers.Tokens  `db:"tokens"`
	Pending    trackers.Pending `db:"pending"`
	Cursor     string           `db:"cursor"`
	NextPullAt *time.Time       `db:"next_pull_at"`
	PushedAt   *time.Time       `db:"pushed_at"`
	Failures   int              `db:"failures"`
	LastSyncAt *time.Time       `db:"last_sync_at"`
	LastError  string           `db:"last_error"`
	Received   int              `db:"received"`
	Sent       int              `db:"sent"`
}

const selectConnection = `SELECT person_id::text, service, state, account, push, app, tokens, pending, cursor, next_pull_at, pushed_at, failures, last_sync_at, last_error, received, sent
	FROM connections `

func (l *Library) loadConnections(ctx context.Context) ([]connection, error) {
	rows, err := l.db.Query(ctx, selectConnection+`WHERE person_id=$1 ORDER BY created_at`, l.person)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByName[connection])
}

func (l *Library) loadConnection(ctx context.Context, service string) (connection, error) {
	all, err := l.loadConnections(ctx)
	if err != nil {
		return connection{}, err
	}
	for _, c := range all {
		if c.Service == service {
			return c, nil
		}
	}
	return connection{}, ErrNotFound
}

// Connections lists the connected services.
func (l *Library) Connections(ctx context.Context) ([]Connection, error) {
	all, err := l.loadConnections(ctx)
	if err != nil {
		return nil, err
	}
	out := []Connection{}
	for _, c := range all {
		v := Connection{Service: c.Service, State: c.State, Account: c.Account, Push: c.Push, ClientID: c.App.ClientID, LastSyncAt: c.LastSyncAt, LastError: c.LastError, Received: c.Received, Sent: c.Sent}
		switch {
		case c.State == connPending && !c.Pending.Waiting() && c.Pending.Late():
			// The way to the service would only lead to a refusal at the end, so the form comes back.
			v.State, v.LastError = connExpired, sayWhy(trackers.ErrLate)
		case c.State == connPending:
			v.OpenURL, v.UserCode = c.Pending.OpenURL, c.Pending.UserCode
		}
		l.syncMu.Lock()
		v.Busy = l.syncing[connectionKey{l.person, c.Service}]
		l.syncMu.Unlock()
		out = append(out, v)
	}
	return out, nil
}

// ConnectRequest starts a connection.
type ConnectRequest struct {
	trackers.App
	Push bool `json:"push"`
	// Profile is the name or address of a profile to follow.
	Profile string `json:"profile"`
	// Origin is the address under which the person has the web app open.
	Origin string `json:"origin"`
}

// inputError turns a service's message for the person into one of ours.
func inputError(err error) error {
	var u trackers.UserError
	if errors.As(err, &u) {
		return InputError(u.Error())
	}
	return err
}

// Connect starts a login, or follows a profile right away.
func (l *Library) Connect(ctx context.Context, service string, in ConnectRequest) error {
	switch service {
	case trackers.Letterboxd, trackers.Goodreads:
		profile, err := trackers.Profile(service, in.Profile)
		if err != nil {
			return inputError(err)
		}
		if err := l.forgetOther(ctx, service, profile); err != nil {
			return err
		}
		if _, err := l.db.Exec(ctx, `INSERT INTO connections (person_id, service, state, account, push, next_pull_at) VALUES ($4,$1,'active',$2,$3,now())
			ON CONFLICT (person_id, service) DO UPDATE SET state='active', account=$2, push=$3, cursor='', next_pull_at=now(), failures=0, last_error=''`, service, profile, in.Push, l.person); err != nil {
			return err
		}
	case trackers.AniList, trackers.MyAnimeList, trackers.Trakt, trackers.Simkl:
		in.ClientID, in.ClientSecret = strings.TrimSpace(in.ClientID), strings.TrimSpace(in.ClientSecret)
		old, err := l.loadConnection(ctx, service)
		if err != nil && !gone(err) {
			return err
		}
		if in.ClientSecret == "" && in.ClientID == old.App.ClientID {
			in.ClientSecret = old.App.ClientSecret // the form never shows it, so a new login keeps it
		}
		if in.ClientID == "" || len(in.ClientID) > 200 || len(in.ClientSecret) > 200 {
			return InputError("Enter the client ID of your app.")
		}
		if service == trackers.Trakt && in.ClientSecret == "" {
			return InputError("Trakt also needs the client secret of your app.")
		}
		p, err := l.remote.Start(ctx, service, in.App, in.Origin)
		if err != nil {
			return inputError(err)
		}
		if _, err := l.db.Exec(ctx, `INSERT INTO connections (person_id, service, state, push, app, pending) VALUES ($5,$1,'pending',$2,$3,$4)
			ON CONFLICT (person_id, service) DO UPDATE SET state='pending', push=$2, app=$3, pending=$4, tokens='{}', last_error=''`, service, in.Push, in.App, p, l.person); err != nil {
			return err
		}
	default:
		return ErrNotFound
	}
	l.connectionsChanged()
	return nil
}

func (l *Library) connectionsChanged() {
	l.notify("")
	l.wakeAll()
}

// forgetOther drops what was agreed with a different account of the same service.
func (l *Library) forgetOther(ctx context.Context, service, account string) error {
	if _, err := l.db.Exec(ctx, `DELETE FROM handoffs WHERE person_id=$3 AND service=$1 AND EXISTS (SELECT 1 FROM connections WHERE person_id=$3 AND service=$1 AND account<>$2)`, service, account, l.person); err != nil {
		return err
	}
	_, err := l.db.Exec(ctx, `DELETE FROM sync_state WHERE person_id=$3 AND service=$1 AND EXISTS (SELECT 1 FROM connections WHERE person_id=$3 AND service=$1 AND (account<>$2 OR account=''))`, service, account, l.person)
	return err
}

// FinishConnect ends a login with what the person brought back from the service.
func (l *Library) FinishConnect(ctx context.Context, service, answer string) error {
	c, err := l.loadConnection(ctx, service)
	if err != nil {
		return err
	}
	if c.State != connPending || c.Pending.Waiting() {
		return InputError("There is no login to finish. Start again.")
	}
	tokens, err := l.remote.Finish(ctx, service, c.App, c.Pending, answer)
	if errors.Is(err, trackers.ErrSpent) {
		if err := l.giveUpLogin(ctx, service, err); err != nil {
			return err
		}
	}
	if err != nil {
		return inputError(err)
	}
	return l.activate(ctx, c, tokens)
}

func (l *Library) activate(ctx context.Context, c connection, tokens trackers.Tokens) error {
	c.Tokens = tokens
	name, err := l.remote.Who(ctx, c.Service, l.account(c))
	if errors.Is(err, trackers.ErrExpired) {
		return InputError("The service did not accept that login. Start again.")
	}
	if err != nil {
		return err
	}
	if err := l.forgetOther(ctx, c.Service, name); err != nil {
		return err
	}
	_, err = l.db.Exec(ctx, `UPDATE connections SET state='active', account=$2, tokens=$3, pending='{}', cursor='', next_pull_at=now(), pushed_at=NULL, failures=0, last_error='' WHERE person_id=$4 AND service=$1`,
		c.Service, name, tokens, l.person)
	l.connectionsChanged()
	return err
}

func (l *Library) account(c connection) *trackers.Account {
	return &trackers.Account{Name: c.Account, App: c.App, Tokens: c.Tokens, Save: func(ctx context.Context, t trackers.Tokens) error {
		// A renewed token must be kept even when the request that needed it is cancelled.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_, err := l.db.Exec(ctx, `UPDATE connections SET tokens=$3 WHERE person_id=$1 AND service=$2`, l.person, c.Service, t)
		return err
	}}
}

// SetPush chooses whether changes made here are sent to the service, or offered
// to the browser extension where the service only takes files.
func (l *Library) SetPush(ctx context.Context, service string, push bool) error {
	return l.touchConnection(ctx, `UPDATE connections SET push=$3, pushed_at=NULL WHERE person_id=$1 AND service=$2`, l.person, service, push)
}

// SyncNow asks for a round of syncing without waiting for the next one.
func (l *Library) SyncNow(ctx context.Context, service string) error {
	return l.touchConnection(ctx, `UPDATE connections SET next_pull_at=now(), pushed_at=NULL WHERE person_id=$1 AND service=$2 AND state='active'`, l.person, service)
}

// Disconnect forgets an account. The library and the account's own list stay as they are.
func (l *Library) Disconnect(ctx context.Context, service string) error {
	return l.touchConnection(ctx, `DELETE FROM connections WHERE person_id=$1 AND service=$2`, l.person, service)
}

func (l *Library) touchConnection(ctx context.Context, sql string, args ...any) error {
	tag, err := l.db.Exec(ctx, sql, args...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	l.connectionsChanged()
	return nil
}

// everyConnection lists the connections of all people.
func (l *Library) everyConnection(ctx context.Context) ([]connection, error) {
	rows, err := l.db.Query(ctx, selectConnection+`ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByName[connection])
}

// syncLoop keeps everyone's connections going until ctx ends.
func (l *Library) syncLoop(ctx context.Context) {
	var running sync.WaitGroup
	defer running.Wait()
	for ctx.Err() == nil {
		all, err := l.everyConnection(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("could not read the connections", "error", err)
		}
		for _, c := range all {
			key := connectionKey{c.Person, c.Service}
			l.syncMu.Lock()
			busy := l.syncing[key]
			if !busy {
				l.syncing[key] = true
			}
			l.syncMu.Unlock()
			if busy {
				continue
			}
			running.Go(func() {
				defer func() {
					l.syncMu.Lock()
					delete(l.syncing, key)
					l.syncMu.Unlock()
				}()
				if err := l.For(c.Person).serveConnection(ctx, c); err != nil && ctx.Err() == nil {
					slog.Error("could not keep a connection going", "service", c.Service, "error", err)
				}
			})
		}
		t := time.NewTimer(syncTick)
		select {
		case <-ctx.Done():
		case <-t.C:
		}
		t.Stop()
	}
}

// serveConnection does whatever is due for one connection.
func (l *Library) serveConnection(ctx context.Context, c connection) error {
	// The list was read before this connection was claimed, so another round may have finished since.
	c, err := l.loadConnection(ctx, c.Service)
	if err != nil {
		if gone(err) {
			return nil
		}
		return err
	}
	now := time.Now()
	switch {
	case c.State == connPending && c.Pending.Waiting() && now.After(c.Pending.NextPollAt):
		return l.pollLogin(ctx, c)
	case c.State != connActive:
		return nil
	}
	pull := c.NextPullAt == nil || !c.NextPullAt.After(now)
	push := false
	if c.Push && l.remote.Writer(c.Service) != nil && c.Failures == 0 && (c.PushedAt == nil || now.Sub(*c.PushedAt) >= pushEvery) {
		if err := l.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM items WHERE person_id=$2 AND ($1::timestamptz IS NULL OR updated_at > $1))`, c.PushedAt, l.person).Scan(&push); err != nil {
			return err
		}
	}
	if !pull && !push {
		return nil
	}
	return l.syncOnce(ctx, c, pull)
}

func (l *Library) pollLogin(ctx context.Context, c connection) error {
	tokens, err := l.remote.Poll(ctx, c.Service, c.App, &c.Pending)
	if errors.Is(err, trackers.ErrPending) {
		_, err = l.db.Exec(ctx, `UPDATE connections SET pending=$2 WHERE person_id=$4 AND service=$1 AND state='pending' AND pending->>'secret'=$3`, c.Service, c.Pending, c.Pending.Secret, l.person)
		return err
	}
	if err == nil {
		err = l.activate(ctx, c, tokens)
	}
	if err == nil || ctx.Err() != nil {
		return ctx.Err()
	}
	// The code is used up either way, so the person has to start again.
	return l.giveUpLogin(ctx, c.Service, err)
}

// giveUpLogin ends a login that failed and keeps the reason, so that the person can correct their app and start again.
func (l *Library) giveUpLogin(ctx context.Context, service string, why error) error {
	_, err := l.db.Exec(ctx, `UPDATE connections SET state='expired', pending='{}', last_error=$3 WHERE person_id=$1 AND service=$2`, l.person, service, sayWhy(why))
	l.connectionsChanged()
	return err
}

func sayWhy(err error) string {
	var bad InputError
	var u trackers.UserError
	switch {
	case errors.As(err, &bad):
		return bad.Error()
	case errors.As(err, &u):
		return u.Error()
	case errors.Is(err, trackers.ErrExpired):
		return InputError("The service no longer accepts this connection. Connect again to go on.").Error()
	}
	return InputError("The last try failed: " + err.Error() + ".").Error()
}

// syncOnce runs one round and records how it went.
func (l *Library) syncOnce(ctx context.Context, c connection, pull bool) error {
	started := time.Now()
	if pull {
		l.notify("") // shows "syncing" in the web app
	}
	received, sent, cursor, err := l.exchange(ctx, c, pull)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	defer l.connectionsChanged()
	switch {
	case errors.Is(err, trackers.ErrExpired):
		_, err = l.db.Exec(ctx, `UPDATE connections SET state='expired', last_error=$3 WHERE person_id=$1 AND service=$2`, l.person, c.Service, sayWhy(err))
	case err != nil:
		slog.Warn("syncing failed", "service", c.Service, "error", err)
		wait := min(5*time.Minute<<min(c.Failures, 7), 6*time.Hour)
		_, err = l.db.Exec(ctx, `UPDATE connections SET failures=failures+1, last_error=$3, next_pull_at=$4 WHERE person_id=$1 AND service=$2`, l.person, c.Service, sayWhy(err), time.Now().Add(wait))
	default:
		next := c.NextPullAt
		if pull {
			at := time.Now().Add(pullEvery)
			next = &at
		}
		_, err = l.db.Exec(ctx, `UPDATE connections SET failures=0, last_error='', last_sync_at=now(), cursor=$2, received=received+$3, sent=sent+$4, pushed_at=$5,
			next_pull_at=CASE WHEN next_pull_at IS NOT DISTINCT FROM $7 THEN $6 ELSE next_pull_at END WHERE person_id=$8 AND service=$1`,
			c.Service, cursor, received, sent, started, next, c.NextPullAt, l.person)
	}
	return err
}

// syncRow is what both sides said about one title when they last agreed.
type syncRow struct {
	Key    string          `db:"remote_key"`
	ItemID *string         `db:"item_id"`
	Local  *trackers.State `db:"local"`
	Remote *trackers.State `db:"remote"`
	// IDs holds the title's kind and ids.
	IDs map[string]string `db:"ids"`
}

func rowIDs(kind string, ids map[string]string) map[string]string {
	m := maps.Clone(ids)
	if m == nil {
		m = map[string]string{}
	}
	m["kind"] = kind
	return m
}

// about reports whether the row belongs to a title with these ids.
func (r syncRow) about(kind string, ids map[string]string) bool {
	if r.IDs["kind"] != kind {
		return false
	}
	for name, value := range ids {
		if r.IDs[name] == value {
			return true
		}
	}
	return false
}

// ownKey marks a title that was sent to a service whose own key is not known yet.
const ownKey = "item:"

// syncBook holds the rows of one connection.
type syncBook struct {
	l       *Library
	service string
	byKey   map[string]syncRow
	byItem  map[string]syncRow
}

func (l *Library) openBook(ctx context.Context, service string) (*syncBook, error) {
	rows, err := l.db.Query(ctx, `SELECT remote_key, item_id::text, local, remote, ids FROM sync_state WHERE person_id=$1 AND service=$2`, l.person, service)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, pgx.RowToStructByName[syncRow])
	if err != nil {
		return nil, err
	}
	b := &syncBook{l: l, service: service, byKey: map[string]syncRow{}, byItem: map[string]syncRow{}}
	for _, r := range all {
		b.note(r)
	}
	return b, nil
}

func (b *syncBook) note(r syncRow) {
	b.byKey[r.Key] = r
	if r.ItemID != nil {
		b.byItem[*r.ItemID] = r
	}
}

// write stores a row, taking the item over from any other row that had it.
func (b *syncBook) write(ctx context.Context, r syncRow) error {
	err := pgx.BeginFunc(ctx, b.l.db, func(tx pgx.Tx) error {
		if r.ItemID != nil {
			if _, err := tx.Exec(ctx, `DELETE FROM sync_state WHERE person_id=$5 AND service=$1 AND item_id=$2 AND remote_key<>$3 AND starts_with(remote_key, $4)`, b.service, *r.ItemID, r.Key, ownKey, b.l.person); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE sync_state SET item_id=NULL WHERE person_id=$4 AND service=$1 AND item_id=$2 AND remote_key<>$3`, b.service, *r.ItemID, r.Key, b.l.person); err != nil {
				return err
			}
			// Deleted while the service was being asked: keep the row without an item.
			var there bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM items WHERE person_id=$1 AND id=$2)`, b.l.person, *r.ItemID).Scan(&there); err != nil {
				return err
			}
			if !there {
				r.ItemID = nil
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO sync_state (person_id, service, remote_key, item_id, local, remote, ids) VALUES ($7,$1,$2,$3,$4,$5,$6)
			ON CONFLICT (person_id, service, remote_key) DO UPDATE SET item_id=excluded.item_id, local=excluded.local, remote=excluded.remote, ids=excluded.ids`, b.service, r.Key, r.ItemID, r.Local, r.Remote, r.IDs, b.l.person)
		return err
	})
	if err == nil {
		b.note(r)
	}
	return err
}

// orphan finds the row of a title whose item was deleted.
func (b *syncBook) orphan(kind string, ids map[string]string) syncRow {
	for _, r := range b.byKey {
		if r.ItemID == nil && r.about(kind, ids) {
			return r
		}
	}
	return syncRow{}
}

// exchange brings both sides up to date.
func (l *Library) exchange(ctx context.Context, c connection, pull bool) (received, sent int, cursor string, err error) {
	reader, writer, account := l.remote.Reader(c.Service), l.remote.Writer(c.Service), l.account(c)
	if reader == nil {
		return 0, 0, "", InputError("This version of KeepTrack does not know that service.")
	}
	book, err := l.openBook(ctx, c.Service)
	if err != nil {
		return 0, 0, "", err
	}
	cursor = c.Cursor
	if pull {
		var entries []trackers.Entry
		if entries, cursor, err = reader.Pull(ctx, account, c.Cursor); err != nil {
			return 0, 0, "", err
		}
		if received, err = l.receive(ctx, book, entries, writer == nil || writer.GoesBack()); err != nil {
			return received, 0, "", err
		}
	}
	if c.Push && writer != nil {
		sent, err = l.send(ctx, book, writer, account)
	}
	return received, sent, cursor, err
}

func (l *Library) receive(ctx context.Context, book *syncBook, entries []trackers.Entry, goesBack bool) (int, error) {
	n := 0
	var fresh []trackers.Entry
	for _, e := range entries {
		was, known := book.byKey[e.Key]
		if !known {
			fresh = append(fresh, e)
			continue
		}
		if was.ItemID == nil || (was.Remote != nil && *was.Remote == e.State) {
			continue // deleted here, or nothing new there
		}
		before, err := l.Get(ctx, *was.ItemID)
		if gone(err) {
			continue
		}
		if err != nil {
			return n, err
		}
		after, err := l.adopt(ctx, *was.ItemID, was, e.State, goesBack)
		if gone(err) {
			continue
		}
		if err != nil {
			return n, err
		}
		row := syncRow{Key: e.Key, ItemID: was.ItemID, Remote: &e.State, IDs: was.IDs}
		if was.Local != nil && stateOf(before) == *was.Local {
			row.Local = &after // only the service had news, so both sides agree now
		}
		if after != stateOf(before) {
			n++
		}
		if err := book.write(ctx, row); err != nil {
			return n, err
		}
	}
	if len(fresh) == 0 {
		return n, nil
	}
	if err := l.withMedia(ctx, fresh); err != nil {
		return n, err
	}
	for _, e := range fresh {
		if e.Key == "" || (e.Title == "" && e.Media == nil) {
			continue
		}
		id, _, err := l.mergeEntry(ctx, e)
		if err != nil {
			return n, err
		}
		n++
		row := syncRow{Key: e.Key, ItemID: &id, Remote: &e.State, IDs: rowIDs(e.Kind, e.IDs)}
		if other, taken := book.byItem[id]; taken && !strings.HasPrefix(other.Key, ownKey) {
			row.ItemID = nil // the service lists one title twice; the first entry leads
		}
		if err := book.write(ctx, row); err != nil {
			return n, err
		}
	}
	l.wakeAll()
	return n, nil
}

func (l *Library) send(ctx context.Context, book *syncBook, w trackers.Writer, a *trackers.Account) (int, error) {
	items, err := l.List(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	leads := leading(items)
	for _, it := range items {
		key, ok := w.Key(it.Kind, it.IDs)
		if !ok || !leads[it.ID] {
			continue
		}
		row, known := book.byItem[it.ID]
		if key != "" && (!known || row.Key != key) {
			// New here, matched to another title since, or deleted and added again.
			row = book.byKey[key]
			if row.ItemID != nil && *row.ItemID != it.ID {
				continue // another item already stands for this entry
			}
			row.Key, row.Local = key, nil
		} else if !known {
			// A title that was deleted and added again is still listed there.
			row = book.orphan(it.Kind, it.IDs)
			row.Local = nil
			if row.Key == "" {
				row.Key = ownKey + it.ID
			}
		}
		row.IDs = rowIDs(it.Kind, it.IDs)
		now := stateOf(it)
		if row.Local != nil && *row.Local == now {
			continue
		}
		var before trackers.State
		if row.Remote != nil {
			before = *row.Remote
		}
		row.ItemID = &it.ID
		after := before
		if before.Status != now.Status || before.Rewatches != now.Rewatches || before.Rewatching != now.Rewatching || before.Rating != now.Rating || (it.Episodic() && (before.Season != now.Season || before.Episode != now.Episode)) {
			ch := trackers.Change{Kind: it.Kind, IDs: it.IDs, Title: it.Title, Year: it.Year, Now: now, Before: before, SeenAt: it.LastWatchedAt}
			if it.Episodic() && now.Further(before) {
				if ch.Episodes, err = l.episodesBetween(ctx, it, before, now); err != nil {
					return n, err
				}
			}
			after, err = w.Push(ctx, a, ch)
			switch {
			case trackers.Refused(err):
				// Asking again would not help, so it waits for the next change of this title.
				slog.Info("a service did not take a title", "service", book.service, "error", err)
			case err != nil:
				return n, err
			case after != before:
				n++
			}
		}
		row.Local = &now
		if after != (trackers.State{}) {
			row.Remote = &after
		}
		if err := book.write(ctx, row); err != nil {
			return n, err
		}
	}
	return n, nil
}

// leading picks the item that stands for each title. The services know no versions of a
// film, so only one of them is sent: the usual one, or else the one that was here first.
func leading(items []*Item) map[string]bool {
	first := map[string]*Item{}
	out := map[string]bool{}
	for _, it := range items {
		if it.Provider == "" {
			out[it.ID] = true
			continue
		}
		key := it.Provider + "/" + it.ProviderID
		if o := first[key]; o == nil || (o.Version != "" && (it.Version == "" || it.CreatedAt.Before(o.CreatedAt))) {
			first[key] = it
		}
	}
	for _, it := range first {
		out[it.ID] = true
	}
	return out
}

const maxSent = 2000

// episodesBetween lists what was seen after one state, up to another.
func (l *Library) episodesBetween(ctx context.Context, it *Item, from, to trackers.State) ([]trackers.Number, error) {
	if it.Kind == detect.KindTV {
		rows, err := l.db.Query(ctx, `SELECT season, number FROM episodes WHERE item_id=$1 AND season > 0 AND (season, number) > ($2::int, $3::int) AND (season, number) <= ($4::int, $5::int)
			ORDER BY season, number LIMIT $6`, it.ID, from.Season, from.Episode, to.Season, to.Episode, maxSent)
		if err != nil {
			return nil, err
		}
		found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[trackers.Number])
		if err != nil || len(found) > 0 {
			return found, err
		}
	}
	first := 1
	if from.Season == to.Season {
		first = from.Episode + 1
	}
	var out []trackers.Number
	for e := first; e <= to.Episode && len(out) < maxSent; e++ {
		out = append(out, trackers.Number{Season: to.Season, Episode: e})
	}
	return out, nil
}
