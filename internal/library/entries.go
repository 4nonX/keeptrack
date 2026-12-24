package library

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"keeptrack/internal/detect"
	"keeptrack/internal/fetch"
	"keeptrack/internal/meta"
	"keeptrack/internal/trackers"
)

// Everything that arrives from another service, by file or by account, becomes
// a trackers.Entry and is brought in here.

func stateOf(it *Item) trackers.State {
	s := trackers.State{Status: it.Status, Season: it.ProgressSeason, Episode: it.ProgressEpisode, Rewatches: it.Rewatches, Rewatching: it.Rewatching}
	if it.Rating != nil {
		s.Rating = *it.Rating
	}
	return s
}

// rank orders statuses by how far along they are.
func rank(status string) int {
	switch status {
	case Watching:
		return 1
	case Paused, Dropped:
		return 2
	case Completed:
		return 3
	}
	return 0
}

// withMedia looks up the anime that are new here in one go, which spares the
// background worker hundreds of single requests. What fails is left to it.
func (l *Library) withMedia(ctx context.Context, entries []trackers.Entry) error {
	rows, err := l.db.Query(ctx, `SELECT ids->>'mal' FROM items WHERE person_id=$1 AND ids ? 'mal'`, l.person)
	if err != nil {
		return err
	}
	have, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, id := range have {
		known[id] = true
	}
	var ids []int
	for _, e := range entries {
		if n := toNumber(e.IDs["mal"]); e.Kind == detect.KindAnime && e.Media == nil && n > 0 && !known[e.IDs["mal"]] {
			ids = append(ids, n)
		}
	}
	found, err := l.meta.AnimeByMalID(ctx, ids)
	if err != nil {
		slog.Warn("could not look up the whole list at once", "error", err)
	}
	for i := range entries {
		if e := &entries[i]; e.Kind == detect.KindAnime && e.Media == nil {
			if r, ok := found[toNumber(e.IDs["mal"])]; ok {
				e.Media = &r
			}
		}
	}
	return ctx.Err()
}

// importEntries brings a whole list in.
func (l *Library) importEntries(ctx context.Context, entries []trackers.Entry) (ImportSummary, error) {
	var sum ImportSummary
	if err := l.withMedia(ctx, entries); err != nil {
		return sum, err
	}
	for _, e := range entries {
		if strings.TrimSpace(e.Title) == "" && e.Media == nil {
			sum.Skipped++
			continue
		}
		_, created, err := l.mergeEntry(ctx, e)
		if err != nil {
			return sum, err
		}
		if created {
			sum.Added++
		} else {
			sum.Updated++
		}
	}
	l.wakeAll()
	return sum, nil
}

// mergeEntry adds an entry, or fills in what an existing item lacks. The
// further progress and the person's own rating and notes always stay.
func (l *Library) mergeEntry(ctx context.Context, e trackers.Entry) (id string, created bool, err error) {
	l.addMu.Lock()
	defer l.addMu.Unlock()
	e.Title = strings.TrimSpace(e.Title)
	err = pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		if id, err = l.findEntry(ctx, tx, e); err != nil {
			return err
		}
		if id == "" {
			created = true
			title := e.Title
			if title == "" {
				title = e.Media.Title
			}
			if err := tx.QueryRow(ctx, `INSERT INTO items (person_id, kind, kind_sure, title, original_title, year, cover_source, art_due_at)
				VALUES ($6, $1, true, $2, $3, $4, $5, CASE WHEN $5='' THEN NULL ELSE now() END) RETURNING id::text`,
				e.Kind, title, e.Author, e.Year, e.Cover, l.person).Scan(&id); err != nil {
				return err
			}
		}
		it, err := l.getItem(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if e.Media != nil {
			if err := l.store(ctx, tx, it, *e.Media); err != nil {
				return err
			}
			if it, err = l.getItem(ctx, tx, id, true); err != nil {
				return err
			}
		}
		if err := addAlias(ctx, tx, it, e.Title, 0, ""); err != nil {
			return err
		}
		if len(e.IDs) > 0 && (it.Kind == e.Kind) {
			// What is known already wins: another edition or listing must not replace it.
			if _, err := tx.Exec(ctx, `UPDATE items SET ids = $2::jsonb || ids WHERE id=$1`, id, e.IDs); err != nil {
				return err
			}
		}
		if _, err := fetch.ValidURL(e.URL); err == nil {
			if _, err := tx.Exec(ctx, `INSERT INTO links (item_id, site, url, url_key) VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING`,
				id, detect.Site(e.URL), e.URL, detect.URLKey(e.URL)); err != nil {
				return err
			}
		}
		if err := l.absorb(ctx, tx, it, e, created); err != nil {
			return err
		}
		return save(ctx, tx, it)
	})
	if err == nil {
		l.notify(id)
	}
	return id, created, err
}

func (l *Library) absorb(ctx context.Context, tx pgx.Tx, it *Item, e trackers.Entry, created bool) error {
	if it.TotalEpisodes == 0 && e.Total > 0 && it.Counted() {
		it.TotalEpisodes = e.Total
	}
	before := it.Status
	if it.Rewatching && !e.Rewatching {
		// The entry tells of the first time, which is not where this round stands.
		e.Status, e.Season, e.Episode = it.Status, 0, 0
	}
	if created || (before == Completed && e.Status == Completed) {
		it.Rewatches = max(it.Rewatches, e.Rewatches)
	}
	if created {
		it.Rewatching = e.Rewatching
	}
	if created || (rank(e.Status) > rank(it.Status) && (e.Status == Completed || it.Status == Planned)) {
		if err := l.setStatus(ctx, tx, it, e.Status); err != nil {
			return err
		}
	}
	if season := max(e.Season, 1); fitsProgress(it, e.State) && after(season, e.Episode, it.ProgressSeason, it.ProgressEpisode) {
		it.ProgressSeason, it.ProgressEpisode = season, e.Episode
		if err := l.settleCompletion(ctx, tx, it, false); err != nil {
			return err
		}
	}
	if created && it.Status == Completed && e.FinishedAt == nil {
		it.CompletedAt, it.LastWatchedAt = nil, nil // finished some day, and not today
	}
	if e.FinishedAt != nil && it.Status == Completed && (created || before != Completed) {
		it.CompletedAt, it.LastWatchedAt = e.FinishedAt, e.FinishedAt
	}
	if it.Rating == nil && e.Rating > 0 && e.Rating <= 10 {
		it.Rating = &e.Rating
	}
	if it.Notes == "" {
		it.Notes = strings.TrimSpace(e.Notes)
	}
	it.Favorite = it.Favorite || e.Favorite
	it.Tags = cleanTags(append(it.Tags, e.Tags...))
	return nil
}

// fitsProgress reports whether a place in an entry means the same place here. An
// anime season is an item of its own, so season 2 of a show says nothing about it.
func fitsProgress(it *Item, s trackers.State) bool {
	return it.Counted() && s.Episode >= 0 && s.Episode <= 10000 && s.Season <= 200 && (it.Kind == detect.KindTV || s.Season <= 1)
}

// findEntry returns the id of the item that an entry is about, or "".
func (l *Library) findEntry(ctx context.Context, tx pgx.Tx, e trackers.Entry) (string, error) {
	// Every query gets the person as $1.
	find := func(sql string, args ...any) (*Item, error) {
		var id string
		err := tx.QueryRow(ctx, sql, append([]any{l.person}, args...)...).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return l.getItem(ctx, tx, id, false)
	}
	if e.Media != nil {
		if it, err := find(`SELECT id::text FROM items WHERE person_id=$1 AND provider=$2 AND provider_id=$3 ORDER BY version<>'', created_at LIMIT 1`, e.Media.Provider, e.Media.ID); err != nil || it != nil {
			return idOf(it), err
		}
	}
	for name, value := range e.IDs {
		one, err := json.Marshal(map[string]string{name: value})
		if err != nil {
			return "", err
		}
		if it, err := find(`SELECT id::text FROM items WHERE person_id=$1 AND kind=$2 AND ids @> $3::jsonb ORDER BY version<>'', created_at LIMIT 1`, e.Kind, string(one)); err != nil || it != nil {
			return idOf(it), err
		}
	}
	if e.URL != "" {
		if it, err := find(`SELECT l.item_id::text FROM links l JOIN items i ON i.id=l.item_id WHERE i.person_id=$1 AND l.url_key=$2 LIMIT 1`, detect.URLKey(e.URL)); err != nil || it != nil {
			return idOf(it), err
		}
	}
	if e.Title == "" {
		return "", nil
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`SELECT id::text FROM items WHERE person_id=$1 AND kind=$2 AND (lower(title)=lower($3) OR ($2<>'book' AND lower(original_title)=lower($3)))
			AND ($4=0 OR year=0 OR $2='book' OR abs(year-$4)<=1) ORDER BY version<>'', abs(year-$4), created_at LIMIT 1`, []any{e.Kind, e.Title, e.Year}},
		{`SELECT item_id::text FROM aliases WHERE person_id=$1 AND title_key=$2 AND season=0 AND version=''`, []any{aliasKey(e.Kind, e.Title)}},
	} {
		it, err := find(q.sql, q.args...)
		if err != nil {
			return "", err
		}
		if it != nil && sameTitle(it, e) {
			return it.ID, nil
		}
	}
	return "", nil
}

func idOf(it *Item) string {
	if it == nil {
		return ""
	}
	return it.ID
}

// sameTitle checks that an item found by name is not merely a namesake.
func sameTitle(it *Item, e trackers.Entry) bool {
	if it.Kind != e.Kind && it.KindSure && it.Kind != detect.KindAnime && e.Kind != detect.KindAnime {
		return false
	}
	if e.Kind == detect.KindBook {
		return e.Author == "" || it.OriginalTitle == "" || meta.SameAuthor(e.Author, it.OriginalTitle)
	}
	if it.Kind == e.Kind {
		for name, value := range e.IDs {
			if have := it.IDs[name]; have != "" && have != value {
				return false
			}
		}
	}
	d := it.Year - e.Year
	return it.Year == 0 || e.Year == 0 || (d >= -1 && d <= 1)
}

// adopt applies what changed on a service since both sides last agreed.
// It returns the item's state afterwards.
func (l *Library) adopt(ctx context.Context, id string, was syncRow, want trackers.State, goesBack bool) (now trackers.State, err error) {
	it, err := l.change(ctx, id, func(tx pgx.Tx, it *Item) error {
		cur, local, remote := stateOf(it), trackers.State{}, trackers.State{}
		if was.Local != nil {
			local = *was.Local
		}
		if was.Remote != nil {
			remote = *was.Remote
		}
		if goesBack && was.Local != nil && cur.Rewatches == local.Rewatches && cur.Rewatching == local.Rewatching {
			if want.Rewatching && !it.Rewatching {
				// It is being watched again there.
				if it.Status == Completed {
					if err := l.startOver(ctx, tx, it); err != nil {
						return err
					}
				}
				it.Rewatching = true
			}
			if want.Rewatches > it.Rewatches && want.Rewatches != remote.Rewatches {
				it.Rewatches = want.Rewatches
				if want.Status == Completed {
					it.Rewatching = false // counted there already
				}
			}
		}
		untouched := was.Local != nil && cur.Season == local.Season && cur.Episode == local.Episode
		moved := want.Season != remote.Season || want.Episode != remote.Episode
		if it.Rewatching && !want.Rewatching && !goesBack {
			moved = false // plays that a service collected say nothing about this round
			remote.Status = want.Status
		}
		if fitsProgress(it, want) && moved && (want.Further(cur) || (goesBack && untouched && cur.Further(want))) {
			if err := l.setProgress(ctx, tx, it, max(want.Season, 1), want.Episode); err != nil {
				return err
			}
			if goesBack {
				remote.Status = "" // moving on made it "watching", so the service's own status counts again
			}
		}
		if was.Local != nil && cur.Status == local.Status && want.Status != remote.Status && want.Status != "" && want.Status != it.Status &&
			(goesBack || rank(want.Status) > rank(it.Status)) {
			if err := l.setStatus(ctx, tx, it, want.Status); err != nil {
				return err
			}
			if want.Status == Completed {
				at := time.Now()
				it.LastWatchedAt = &at
			}
		}
		if was.Local != nil && cur.Rating == local.Rating && want.Rating != remote.Rating {
			it.Rating = nil
			if want.Rating > 0 {
				it.Rating = &want.Rating
			}
		}
		return nil
	})
	if err != nil {
		return now, err
	}
	return stateOf(it), nil
}
