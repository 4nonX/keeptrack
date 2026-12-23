package library

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"keeptrack/internal/detect"
	"keeptrack/internal/meta"
)

// workerKinds splits lookups so that a long anime import does not hold up a film.
var workerKinds = map[string][]string{
	"anime": {detect.KindAnime},
	"tv":    {detect.KindTV},
	"movie": {detect.KindMovie},
	"book":  {detect.KindBook},
	"web":   {detect.KindVideo, detect.KindLink},
}

const (
	artWorker   = "art"
	maxAttempts = 10
)

func (l *Library) wakeAll() {
	for _, c := range l.wake {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

// Run looks up titles and artwork for everyone in the background until ctx ends.
func (l *Library) Run(ctx context.Context) {
	var workers sync.WaitGroup
	defer workers.Wait()
	for name, kinds := range workerKinds {
		workers.Go(func() { l.loop(ctx, name, func() (bool, error) { return l.enrichNext(ctx, kinds) }) })
	}
	workers.Go(func() { l.loop(ctx, artWorker, func() (bool, error) { return l.artNext(ctx) }) })
	workers.Go(func() { l.syncLoop(ctx) })
	prune := time.NewTicker(24 * time.Hour)
	defer prune.Stop()
	for {
		if err := l.pruneCovers(ctx); err != nil && ctx.Err() == nil {
			slog.Error("could not tidy artwork", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-prune.C:
		}
	}
}

func (l *Library) loop(ctx context.Context, name string, next func() (bool, error)) {
	for ctx.Err() == nil {
		worked, err := next()
		if err != nil && ctx.Err() == nil {
			slog.Error("background lookup failed", "worker", name, "error", err)
		}
		if worked && err == nil {
			continue
		}
		t := time.NewTimer(time.Minute)
		select {
		case <-ctx.Done():
		case <-l.wake[name]:
		case <-t.C:
		}
		t.Stop()
	}
}

func (l *Library) enrichNext(ctx context.Context, kinds []string) (bool, error) {
	var id, person string
	err := l.db.QueryRow(ctx, `SELECT id::text, person_id::text FROM items WHERE meta_due_at <= now() AND kind = ANY($1)
		ORDER BY meta_state <> 'pending', meta_attempts, created_at DESC LIMIT 1`, kinds).Scan(&id, &person)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, l.For(person).enrich(ctx, id)
}

// enrich looks one item up and stores the outcome, including failures.
func (l *Library) enrich(ctx context.Context, id string) error {
	it, err := l.Get(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	res, err := l.lookup(ctx, it)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, meta.ErrNotFound):
		// A known title that vanished keeps what we have.
		_, err = l.db.Exec(ctx, `UPDATE items SET meta_state=CASE WHEN provider='' THEN 'unmatched' ELSE meta_state END, meta_error='', meta_due_at=NULL WHERE id=$1 AND kind=$2`, id, it.Kind)
	case err != nil:
		slog.Warn("lookup failed", "kind", it.Kind, "error", err)
		_, err = l.db.Exec(ctx, `UPDATE items SET meta_error=$2, meta_attempts=meta_attempts+1,
			meta_state=CASE WHEN provider='' AND meta_attempts+1 >= $3 THEN 'unmatched' ELSE meta_state END,
			meta_due_at=CASE WHEN meta_attempts+1 >= $3 AND provider='' THEN NULL ELSE now() + least(interval '12 hours', interval '1 minute' * (2 ^ least(meta_attempts, 10))) END
			WHERE id=$1`, id, err.Error(), maxAttempts)
	case res == nil:
		_, err = l.db.Exec(ctx, `UPDATE items SET meta_state='none', meta_error='', meta_due_at=NULL WHERE id=$1 AND kind=$2`, id, it.Kind)
	default:
		_, err = l.applyResult(ctx, id, *res)
		if errors.Is(err, ErrNotFound) {
			return nil // deleted while we were looking
		}
	}
	l.notify(id)
	return err
}

func (l *Library) lookup(ctx context.Context, it *Item) (*meta.Result, error) {
	if it.Provider != "" {
		return l.meta.Get(ctx, it.Provider, it.ProviderID)
	}
	switch it.Kind {
	case detect.KindAnime, detect.KindTV, detect.KindMovie:
		if res, err := l.meta.ByIDs(ctx, it.Kind, it.IDs); !errors.Is(err, meta.ErrNotFound) {
			return res, err
		}
		return l.meta.Find(ctx, meta.Wanted{Kind: it.Kind, Sure: it.KindSure, Title: it.Title, Season: it.SeasonHint, Year: it.Year})
	case detect.KindBook:
		res, err := l.meta.ByIDs(ctx, it.Kind, it.IDs)
		if errors.Is(err, meta.ErrNotFound) {
			res, err = l.meta.Find(ctx, meta.Wanted{Kind: it.Kind, Sure: true, Title: it.Title, Author: it.OriginalTitle})
		}
		if res != nil {
			res.KeepTitle = true
		}
		return res, err
	}
	if id := detect.YouTubeID(it.LinkURL); id != "" {
		return l.meta.Get(ctx, meta.YouTube, id)
	}
	if it.CoverSource == "" && it.LinkURL != "" {
		if p, err := l.web.Page(ctx, it.LinkURL); err == nil {
			d := detect.Detect(p)
			_, err := l.db.Exec(ctx, `UPDATE items SET cover_source=$2, art_due_at=CASE WHEN $2='' THEN NULL ELSE now() END, art_attempts=0,
				description=CASE WHEN description='' THEN $3 ELSE description END WHERE id=$1 AND cover_source='' AND NOT cover_edited`, it.ID, d.Image, d.Description)
			if err != nil {
				return nil, err
			}
			l.wakeAll()
		}
	}
	return nil, nil
}

// Rematch ties an item to a title that the person chose.
func (l *Library) Rematch(ctx context.Context, id, provider, providerID string) (*Item, error) {
	if _, err := l.Get(ctx, id); err != nil {
		return nil, err
	}
	res, err := l.meta.Get(ctx, provider, providerID)
	if err != nil {
		return nil, err
	}
	// The choice replaces the wrong title and the names learnt from it.
	if _, err := l.db.Exec(ctx, `UPDATE items SET provider='', provider_id='', ids='{}', title_edited=false WHERE person_id=$4 AND id=$1 AND (provider, provider_id) <> ($2, $3)`, id, provider, providerID, l.person); err != nil {
		return nil, err
	}
	kept, err := l.applyResult(ctx, id, *res)
	if err != nil {
		return nil, err
	}
	l.notify(id)
	l.wakeAll()
	return l.Get(ctx, kept)
}

// Refresh asks for a new lookup now.
func (l *Library) Refresh(ctx context.Context, id string) (*Item, error) {
	tag, err := l.db.Exec(ctx, `UPDATE items SET meta_due_at=now(), meta_attempts=0, meta_error='', meta_state=CASE WHEN provider='' THEN 'pending' ELSE meta_state END,
		art_attempts=0, art_due_at=CASE WHEN cover_source<>'' OR banner_source<>'' THEN now() END WHERE person_id=$1 AND id=$2`, l.person, id)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrNotFound
	}
	l.notify(id)
	l.wakeAll()
	return l.Get(ctx, id)
}

// clearMatch forgets a provider match so that the item is looked up as another kind.
func (l *Library) clearMatch(ctx context.Context, tx pgx.Tx, it *Item, kind string) error {
	it.Kind, it.KindSure, it.TotalEpisodes = kind, true, 0
	if kind != detect.KindMovie {
		it.Version = ""
	}
	if _, err := tx.Exec(ctx, `DELETE FROM episodes WHERE item_id=$1`, it.ID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE items SET provider='', provider_id='', provider_url='', ids='{}', air_status='', aired_episodes=0, next_airs_at=NULL,
		next_air_episode=0, sequel_id=NULL, meta_state='pending', meta_error='', meta_attempts=0, meta_due_at=now() WHERE id=$1`, it.ID)
	it.AirStatus = ""
	return err
}

// applyResult stores what a provider knows. When the title is already in the
// library, the two items become one, and the surviving id is returned.
func (l *Library) applyResult(ctx context.Context, id string, r meta.Result) (string, error) {
	l.addMu.Lock()
	defer l.addMu.Unlock()
	kept := id
	err := pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		it, err := l.getItem(ctx, tx, id, true)
		if err != nil {
			return err
		}
		var other string
		err = tx.QueryRow(ctx, `SELECT id::text FROM items WHERE person_id=$1 AND provider=$2 AND provider_id=$3 AND id<>$4 AND version=$5 FOR UPDATE`, l.person, r.Provider, r.ID, id, it.Version).Scan(&other)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if other != "" {
			if err := setKind(ctx, tx, it, r.Kind); err != nil {
				return err
			}
			if err := l.merge(ctx, tx, it, other); err != nil {
				return err
			}
			kept = other
			if it, err = l.getItem(ctx, tx, other, true); err != nil {
				return err
			}
		}
		return l.store(ctx, tx, it, r)
	})
	if err == nil && kept != id {
		l.notify(kept)
	}
	if err == nil {
		l.wakeAll()
	}
	return kept, err
}

// upsertResult finds or creates the item for a provider title, stores the
// provider's data, and lets fn adjust the item.
func (l *Library) upsertResult(ctx context.Context, r meta.Result, fn func(tx pgx.Tx, it *Item, created bool) error) (string, bool, error) {
	l.addMu.Lock()
	defer l.addMu.Unlock()
	var id string
	created := false
	err := pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT id::text FROM items WHERE person_id=$1 AND provider=$2 AND provider_id=$3 ORDER BY version<>'', created_at LIMIT 1`, l.person, r.Provider, r.ID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			created = true
			err = tx.QueryRow(ctx, `INSERT INTO items (person_id, kind, kind_sure, title) VALUES ($1, $2, true, $3) RETURNING id::text`, l.person, r.Kind, r.Title).Scan(&id)
		}
		if err != nil {
			return err
		}
		it, err := l.getItem(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := l.store(ctx, tx, it, r); err != nil {
			return err
		}
		if it, err = l.getItem(ctx, tx, id, true); err != nil {
			return err
		}
		if err := fn(tx, it, created); err != nil {
			return err
		}
		return save(ctx, tx, it)
	})
	return id, created, err
}

func setKind(ctx context.Context, tx pgx.Tx, it *Item, kind string) error {
	it.Kind, it.KindSure = kind, true
	switch kind {
	case detect.KindAnime:
		// Each anime season is its own title, so its episodes all sit in season 1.
		if it.ProgressSeason != 1 {
			it.ProgressSeason = 1
		}
		if it.CurrentSeason > 1 {
			it.CurrentSeason = 1
		}
		if _, err := tx.Exec(ctx, `UPDATE history SET season=1 WHERE item_id=$1 AND season>1`, it.ID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE links SET season=1 WHERE item_id=$1 AND season>1`, it.ID)
		return err
	case detect.KindTV:
		// A show covers all of its seasons, so its names count for each of them.
		if _, err := tx.Exec(ctx, `INSERT INTO aliases (person_id, title_key, season, item_id) SELECT DISTINCT person_id, title_key, 0, item_id FROM aliases WHERE item_id=$1 AND season>0
			ON CONFLICT DO NOTHING`, it.ID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM aliases WHERE item_id=$1 AND season>0`, it.ID)
		return err
	}
	return nil
}

// store writes provider data to an item.
func (l *Library) store(ctx context.Context, tx pgx.Tx, it *Item, r meta.Result) error {
	seasonHint, recognised := it.SeasonHint, it.Provider == ""
	if err := setKind(ctx, tx, it, r.Kind); err != nil {
		return err
	}
	if r.Kind == detect.KindBook {
		for _, name := range []string{it.Title, r.Title} {
			if err := addAlias(ctx, tx, it, name, 0, ""); err != nil {
				return err
			}
		}
	} else if r.Kind != detect.KindVideo {
		// The person's own spelling keeps leading here after the title changes.
		for _, name := range append([]string{it.Title, r.Title, r.OriginalTitle}, r.AltTitles...) {
			d := detect.Detect(detect.Page{URL: "https://alias.invalid/", OGTitle: name, OGType: "video.tv_show"})
			season := 0
			if name == it.Title && r.Kind == detect.KindAnime && seasonHint > 1 {
				season = seasonHint
			}
			if err := addAlias(ctx, tx, it, name, season, it.Version); err != nil {
				return err
			}
			if d.Season > 1 && d.Title != "" {
				if err := addAlias(ctx, tx, it, d.Title, d.Season, ""); err != nil {
					return err
				}
			}
		}
	}
	if !it.TitleEdited && !r.KeepTitle && r.Title != "" {
		it.Title = r.Title
	}
	if (r.TotalEpisodes > 0 && (r.Kind != detect.KindBook || it.TotalEpisodes == 0)) || r.Provider == meta.TVmaze {
		it.TotalEpisodes = r.TotalEpisodes
	}
	it.AirStatus = r.AirStatus
	ids := r.IDs
	if ids == nil {
		ids = map[string]string{}
	}
	genres := r.Genres
	if genres == nil {
		genres = []string{}
	}
	var sequel *string
	if r.SequelKnown {
		sequel = &r.SequelID
	}
	coverChanged := r.Cover != "" && r.Cover != it.CoverSource && !it.CoverEdited && !(r.KeepTitle && it.CoverSource != "")
	bannerChanged := r.Banner != "" && r.Banner != it.BannerSource
	if coverChanged {
		it.CoverSource = r.Cover
	}
	if bannerChanged {
		it.BannerSource = r.Banner
	}
	if _, err := tx.Exec(ctx, `UPDATE items SET provider=$2, provider_id=$3, provider_url=$4, original_title=$5, description=CASE WHEN $6='' THEN description ELSE $6 END,
		year=$7, score=$8, genres=$9, runtime_minutes=$10, air_status=$11, aired_episodes=$12, next_airs_at=$13, next_air_episode=$14,
		cover_source=$15, banner_source=$16, art_due_at=CASE WHEN $17 THEN now() ELSE art_due_at END, art_attempts=CASE WHEN $17 THEN 0 ELSE art_attempts END,
		meta_state='matched', meta_error='', meta_attempts=0, meta_due_at=$18, ids=ids || $19::jsonb,
		sequel_id=CASE WHEN provider_id=$3 THEN coalesce($20, sequel_id) ELSE $20 END WHERE id=$1`,
		it.ID, r.Provider, r.ID, r.URL, r.OriginalTitle, r.Description, r.Year, r.Score, genres, r.RuntimeMinutes, r.AirStatus, r.AiredEpisodes, r.NextAirsAt, r.NextEpisode,
		it.CoverSource, it.BannerSource, coverChanged || bannerChanged, nextRefresh(r, time.Now()), ids, sequel); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM episodes WHERE item_id=$1`, it.ID); err != nil {
		return err
	}
	batch := &pgx.Batch{}
	for _, e := range r.Episodes {
		batch.Queue(`INSERT INTO episodes (item_id, season, number, name, airs_at) VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, it.ID, e.Season, e.Number, e.Name, e.AirsAt)
	}
	if err := tx.SendBatch(ctx, batch).Close(); err != nil {
		return err
	}
	if recognised && it.Kind == detect.KindTV && seasonHint == 0 && len(r.Episodes) > 0 {
		if err := spreadOut(ctx, tx, it); err != nil {
			return err
		}
	}
	if it.Status == Completed && it.ProgressEpisode == 0 && it.Counted() {
		// Added as finished before anybody knew how long it is.
		now, err := l.getItem(ctx, tx, it.ID, true)
		if err != nil {
			return err
		}
		it.AiredCount = now.AiredCount
		finished := it.CompletedAt
		if err := l.setStatus(ctx, tx, it, Completed); err != nil {
			return err
		}
		it.CompletedAt = finished
	}
	if err := l.settleCompletion(ctx, tx, it, false); err != nil {
		return err
	}
	if it.Status == Completed && it.Kind == detect.KindTV {
		// A new season puts a finished show back on the list.
		var fresh bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM episodes WHERE item_id=$1 AND (season, number) > ($2::int, $3::int) AND airs_at <= now())`,
			it.ID, it.ProgressSeason, it.ProgressEpisode).Scan(&fresh); err != nil {
			return err
		}
		if fresh && it.ProgressEpisode > 0 {
			it.Status, it.CompletedAt = Watching, nil
		}
	}
	if err := save(ctx, tx, it); err != nil {
		return err
	}
	return l.sortOut(ctx, tx, it)
}

// nextRefresh decides when running titles are looked up again.
func nextRefresh(r meta.Result, now time.Time) *time.Time {
	if r.AirStatus == meta.Ended || r.Provider == meta.YouTube {
		return nil
	}
	at := now.Add(12 * time.Hour)
	if r.AirStatus == meta.Upcoming {
		at = now.Add(24 * time.Hour)
	}
	if r.NextAirsAt != nil {
		if aired := r.NextAirsAt.Add(time.Hour); aired.After(now) && aired.Before(at) {
			at = aired
		}
	}
	return &at
}

// merge folds an item into another one and deletes it.
func (l *Library) merge(ctx context.Context, tx pgx.Tx, from *Item, intoID string) error {
	into, err := l.getItem(ctx, tx, intoID, true)
	if err != nil {
		return err
	}
	for _, q := range []string{
		`INSERT INTO links (item_id, site, url, url_key, page_title, season, episode, visited_at, said)
			SELECT $2, site, url, url_key, page_title, season, episode, visited_at, said FROM links WHERE item_id=$1
			ON CONFLICT (item_id, site) DO UPDATE SET url=excluded.url, url_key=excluded.url_key, page_title=excluded.page_title, season=excluded.season,
				episode=excluded.episode, visited_at=excluded.visited_at, said=excluded.said WHERE (excluded.season, excluded.episode) >= (links.season, links.episode)`,
		// An episode that was only ticked off here is not another viewing of one that is known there.
		`DELETE FROM history h WHERE item_id=$1 AND finished AND site='' AND EXISTS (SELECT 1 FROM history o WHERE o.item_id=$2 AND o.season=h.season AND o.episode=h.episode AND o.finished)`,
		`UPDATE history SET item_id=$2 WHERE item_id=$1`,
		`UPDATE numbering SET item_id=$2 WHERE item_id=$1`,
		`UPDATE aliases SET item_id=$2 WHERE item_id=$1`,
		`UPDATE items SET ids=(SELECT ids FROM items WHERE id=$1) || ids WHERE id=$2`,
		`UPDATE sync_state s SET item_id=$2, local=NULL WHERE item_id=$1 AND NOT EXISTS (SELECT 1 FROM sync_state o WHERE o.person_id=s.person_id AND o.service=s.service AND o.item_id=$2)`,
	} {
		if _, err := tx.Exec(ctx, q, from.ID, intoID); err != nil {
			return err
		}
	}
	if after(from.ProgressSeason, from.ProgressEpisode, into.ProgressSeason, into.ProgressEpisode) {
		into.ProgressSeason, into.ProgressEpisode = from.ProgressSeason, from.ProgressEpisode
	}
	if after(from.CurrentSeason, from.CurrentEpisode, into.CurrentSeason, into.CurrentEpisode) {
		into.CurrentSeason, into.CurrentEpisode, into.PositionSeconds, into.DurationSeconds = from.CurrentSeason, from.CurrentEpisode, from.PositionSeconds, from.DurationSeconds
	}
	if from.Status == Watching && into.Status != Completed {
		into.Status = Watching
	}
	if into.LastWatchedAt == nil || (from.LastWatchedAt != nil && from.LastWatchedAt.After(*into.LastWatchedAt)) {
		into.LastWatchedAt = from.LastWatchedAt
	}
	if into.Rating == nil {
		into.Rating = from.Rating
	}
	into.Rewatches = max(into.Rewatches, from.Rewatches)
	into.Favorite = into.Favorite || from.Favorite
	into.Tags = cleanTags(append(into.Tags, from.Tags...))
	if from.Notes != "" && from.Notes != into.Notes {
		if into.Notes != "" {
			into.Notes += "\n\n"
		}
		into.Notes += from.Notes
	}
	if err := save(ctx, tx, into); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `DELETE FROM items WHERE id=$1`, from.ID)
	return err
}

// Merge joins two items on the person's request.
func (l *Library) Merge(ctx context.Context, fromID, intoID string) (*Item, error) {
	if fromID == intoID {
		return nil, InputError("Choose a different item to merge into.")
	}
	l.addMu.Lock()
	defer l.addMu.Unlock()
	err := pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		from, err := l.getItem(ctx, tx, fromID, true)
		if err != nil {
			return err
		}
		return l.merge(ctx, tx, from, intoID)
	})
	if err != nil {
		return nil, err
	}
	l.notify(fromID)
	l.notify(intoID)
	return l.Get(ctx, intoID)
}

// ---- artwork ----

func (l *Library) artNext(ctx context.Context) (bool, error) {
	var id, person, coverSrc, bannerSrc, referer string
	var edited bool
	err := l.db.QueryRow(ctx, `SELECT i.id::text, i.person_id::text, i.cover_source, i.banner_source, i.cover_edited,
		coalesce((SELECT url FROM links WHERE item_id=i.id ORDER BY visited_at DESC LIMIT 1), '')
		FROM items i WHERE i.art_due_at <= now() ORDER BY i.art_attempts, i.created_at DESC LIMIT 1`).Scan(&id, &person, &coverSrc, &bannerSrc, &edited, &referer)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var cover, banner string
	var failed error
	if coverSrc != "" && !edited {
		cover, failed = l.download(ctx, coverSrc, referer)
	}
	if bannerSrc != "" {
		var err error
		if banner, err = l.download(ctx, bannerSrc, referer); err != nil && failed == nil {
			failed = err
		}
	}
	if ctx.Err() != nil {
		return true, ctx.Err()
	}
	if failed != nil {
		slog.Warn("could not download artwork", "error", failed)
	}
	// The sources may have changed meanwhile; only file what still belongs.
	_, err = l.db.Exec(ctx, `UPDATE items SET
		cover=CASE WHEN $2<>'' AND cover_source=$3 AND NOT cover_edited THEN $2 ELSE cover END,
		banner=CASE WHEN $4<>'' AND banner_source=$5 THEN $4 ELSE banner END,
		art_attempts=CASE WHEN $6 THEN art_attempts+1 ELSE 0 END,
		art_due_at=CASE WHEN cover_source<>$3 OR banner_source<>$5 THEN now()
			WHEN $6 AND art_attempts+1 < $7 THEN now() + interval '1 minute' * (2 ^ art_attempts) END
		WHERE id=$1`, id, cover, coverSrc, banner, bannerSrc, failed != nil, maxAttempts)
	l.For(person).notify(id)
	return true, err
}

func (l *Library) download(ctx context.Context, src, referer string) (string, error) {
	data, ext, err := l.web.Image(ctx, src, referer)
	if err != nil {
		return "", err
	}
	return l.covers.Put(data, ext)
}

// SetCover stores a cover the person chose.
func (l *Library) SetCover(ctx context.Context, id string, data []byte, ext string) (*Item, error) {
	name, err := l.covers.Put(data, ext)
	if err != nil {
		return nil, err
	}
	tag, err := l.db.Exec(ctx, `UPDATE items SET cover=$2, cover_edited=true, updated_at=now() WHERE id=$1 AND person_id=$3`, id, name, l.person)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, ErrNotFound
	}
	l.notify(id)
	return l.Get(ctx, id)
}

// SetCoverURL downloads a cover from an address the person gave.
func (l *Library) SetCoverURL(ctx context.Context, id, src string) (*Item, error) {
	if _, err := l.Get(ctx, id); err != nil {
		return nil, err
	}
	data, ext, err := l.web.Image(ctx, src, "")
	if err != nil {
		return nil, InputError("Could not use that image: " + err.Error() + ".")
	}
	return l.SetCover(ctx, id, data, ext)
}

// HasArtwork reports whether an image belongs to one of the person's items.
func (l *Library) HasArtwork(ctx context.Context, name string) (bool, error) {
	var has bool
	err := l.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM items WHERE person_id=$1 AND cover=$2 AND cover<>'')
		OR EXISTS (SELECT 1 FROM items WHERE person_id=$1 AND banner=$2 AND banner<>'')`, l.person, name).Scan(&has)
	return has, err
}

// pruneCovers deletes the images that nobody's items use.
func (l *Library) pruneCovers(ctx context.Context) error {
	rows, err := l.db.Query(ctx, `SELECT cover FROM items WHERE cover<>'' UNION SELECT banner FROM items WHERE banner<>''`)
	if err != nil {
		return err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	keep := map[string]bool{}
	for _, n := range names {
		keep[n] = true
	}
	n, err := l.covers.Prune(keep)
	if n > 0 {
		slog.Info("removed unused artwork", "files", n)
	}
	return err
}
