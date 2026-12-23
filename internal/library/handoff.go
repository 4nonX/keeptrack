package library

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"keeptrack/internal/detect"
	"keeptrack/internal/trackers"
)

// Letterboxd and Goodreads take changes from outside only as a file on their import
// pages. The browser extension puts that file into the page, where the person is
// signed in, and the person confirms it there. This file works out what is new.

// maxHandoff keeps a file well below the 1 MB that Letterboxd accepts.
const maxHandoff = 1000

type handoffList struct {
	service, name, kind string
	// has reports whether an item belongs on the list.
	has func(*Item) bool
}

var handoffLists = []handoffList{
	{trackers.Letterboxd, "films", detect.KindMovie, func(i *Item) bool { return i.Status == Completed }},
	{trackers.Letterboxd, "watchlist", detect.KindMovie, func(i *Item) bool { return i.Status == Planned }},
	{trackers.Goodreads, "books", detect.KindBook, func(i *Item) bool {
		return i.Status == Completed || i.Status == Watching || i.Status == Planned
	}},
}

// Handoff says how much of one list a site doesn't know yet.
type Handoff struct {
	Service string `json:"service"`
	List    string `json:"list"`
	// URL is the page of the site that takes the file.
	URL    string `json:"url"`
	Titles int    `json:"titles"`
	// LastSent counts the titles of the newest file, handed over at LastAt.
	LastSent int        `json:"last_sent"`
	LastAt   *time.Time `json:"last_at"`
}

// HandoffFile is what goes into the import page.
type HandoffFile struct {
	Handoff
	Name string `json:"name"`
	CSV  string `json:"csv"`
	// Entries holds the state of every title in the file, by item.
	Entries map[string]string `json:"entries"`
}

// handoffRating is a rating as precise as the site keeps it.
func handoffRating(service string, rating int) int {
	if service == trackers.Goodreads {
		return (rating + 1) / 2
	}
	return rating
}

func handoffState(service string, it *Item) string {
	if service == trackers.Letterboxd && it.Status == Planned {
		return Planned // a watchlist keeps nothing else
	}
	day := ""
	if it.Status == Completed && it.CompletedAt != nil {
		day = it.CompletedAt.Format(time.DateOnly)
	}
	return fmt.Sprintf("%s/%d/%s", it.Status, handoffRating(service, stateOf(it).Rating), day)
}

// waiting returns the items of a list that the site has not been given, or does not show, in their present state.
func (l *Library) waiting(ctx context.Context, list handoffList) ([]*Item, error) {
	items, err := l.queryItems(ctx, l.db, `AND i.kind=$1 ORDER BY i.completed_at, i.created_at, i.id`, list.kind)
	if err != nil {
		return nil, err
	}
	rows, err := l.db.Query(ctx, `SELECT item_id::text, state FROM handoffs WHERE person_id=$1 AND service=$2 AND list=$3`, l.person, list.service, list.name)
	if err != nil {
		return nil, err
	}
	given := map[string]string{}
	var id, state string
	if _, err := pgx.ForEachRow(rows, []any{&id, &state}, func() error { given[id] = state; return nil }); err != nil {
		return nil, err
	}
	book, err := l.openBook(ctx, list.service)
	if err != nil {
		return nil, err
	}
	var out []*Item
	for _, it := range items {
		if !list.has(it) || given[it.ID] == handoffState(list.service, it) {
			continue
		}
		if r, ok := book.byItem[it.ID]; ok && r.Remote != nil && r.Remote.Status == it.Status &&
			handoffRating(list.service, r.Remote.Rating) == handoffRating(list.service, stateOf(it).Rating) {
			continue // the profile shows it already
		}
		out = append(out, it)
	}
	return out, nil
}

func (l *Library) handoff(ctx context.Context, list handoffList) (Handoff, []*Item, error) {
	h := Handoff{Service: list.service, List: list.name, URL: l.remote.ImportPage(list.service, list.name == "watchlist")}
	items, err := l.waiting(ctx, list)
	if err != nil {
		return h, nil, err
	}
	h.Titles = len(items)
	err = l.db.QueryRow(ctx, `SELECT count(*), max(sent_at) FROM handoffs WHERE person_id=$1 AND service=$2 AND list=$3
		AND sent_at = (SELECT max(sent_at) FROM handoffs WHERE person_id=$1 AND service=$2 AND list=$3)`, l.person, list.service, list.name).Scan(&h.LastSent, &h.LastAt)
	return h, items, err
}

// Handoffs lists what could be handed over to the followed profiles that should get changes.
func (l *Library) Handoffs(ctx context.Context) ([]Handoff, error) {
	all, err := l.loadConnections(ctx)
	if err != nil {
		return nil, err
	}
	out := []Handoff{}
	for _, c := range all {
		for _, list := range handoffLists {
			if c.Service != list.service || !c.Push {
				continue
			}
			h, _, err := l.handoff(ctx, list)
			if err != nil {
				return nil, err
			}
			out = append(out, h)
		}
	}
	return out, nil
}

func (l *Library) findHandoff(ctx context.Context, service, name string) (handoffList, error) {
	for _, list := range handoffLists {
		if list.service == service && list.name == name {
			c, err := l.loadConnection(ctx, service)
			if err == nil && !c.Push {
				err = ErrNotFound
			}
			return list, err
		}
	}
	return handoffList{}, ErrNotFound
}

// HandoffFile returns the file with everything that is new for a site.
func (l *Library) HandoffFile(ctx context.Context, service, name string) (*HandoffFile, error) {
	list, err := l.findHandoff(ctx, service, name)
	if err != nil {
		return nil, err
	}
	h, items, err := l.handoff(ctx, list)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, InputError("There is nothing new to send.")
	}
	items = items[:min(len(items), maxHandoff)]
	h.Titles = len(items)
	data, err := writeCSV(service, items)
	if err != nil {
		return nil, err
	}
	f := &HandoffFile{Handoff: h, Name: "keeptrack-" + name + ".csv", CSV: string(data), Entries: map[string]string{}}
	for _, it := range items {
		f.Entries[it.ID] = handoffState(service, it)
	}
	return f, nil
}

// HandedOver records that the import page received a file with these entries.
func (l *Library) HandedOver(ctx context.Context, service, name string, entries map[string]string) error {
	list, err := l.findHandoff(ctx, service, name)
	if err != nil {
		return err
	}
	if len(entries) == 0 || len(entries) > maxHandoff {
		return InputError("That is not a list from this server.")
	}
	ids, states := make([]string, 0, len(entries)), make([]string, 0, len(entries))
	for id, state := range entries {
		if len(state) > 100 {
			return InputError("That is not a list from this server.")
		}
		ids, states = append(ids, id), append(states, state)
	}
	err = pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		// Compared as text, so that a made-up id matches nothing instead of failing.
		tag, err := tx.Exec(ctx, `INSERT INTO handoffs (person_id, service, list, item_id, state, sent_at)
			SELECT i.person_id, $1, $2, i.id, e.state, now() FROM unnest($3::text[], $4::text[]) AS e(id, state) JOIN items i ON i.id::text = e.id AND i.person_id = $5
			ON CONFLICT (person_id, service, list, item_id) DO UPDATE SET state=excluded.state, sent_at=excluded.sent_at`, service, list.name, ids, states, l.person)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE connections SET sent=sent+$3 WHERE person_id=$1 AND service=$2`, l.person, service, tag.RowsAffected())
		return err
	})
	if err == nil {
		l.notify("")
	}
	return err
}

// OfferAgain forgets the newest file, for when it was not confirmed on the site.
func (l *Library) OfferAgain(ctx context.Context, service, name string) error {
	list, err := l.findHandoff(ctx, service, name)
	if err != nil {
		return err
	}
	err = pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM handoffs WHERE person_id=$1 AND service=$2 AND list=$3 AND sent_at = (SELECT max(sent_at) FROM handoffs WHERE person_id=$1 AND service=$2 AND list=$3)`, l.person, service, list.name)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE connections SET sent=greatest(0, sent-$3) WHERE person_id=$1 AND service=$2`, l.person, service, tag.RowsAffected())
		return err
	})
	if err == nil {
		l.notify("")
	}
	return err
}
