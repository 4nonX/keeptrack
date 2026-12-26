package library

import (
	"context"
	"errors"
	"math"

	"github.com/jackc/pgx/v5"

	"keeptrack/internal/detect"
	"keeptrack/internal/meta"
)

// Sites and databases count episodes in different ways. AniList has an entry for each
// season, while many sites count on: their episode 30 is episode 6 of the second entry.
// What can be worked out from the episode counts is, and what a person corrects is remembered.

// Numbering says that a site's episodes from From on, plus Shift, are those of this item.
type Numbering struct {
	ID       string `json:"id" db:"id"`
	Site     string `json:"site" db:"site"`
	Season   int    `json:"season" db:"season"` // as the site says it, 0 when it doesn't
	From     int    `json:"from" db:"from_episode"`
	ToSeason int    `json:"to_season" db:"to_season"`
	Shift    int    `json:"shift" db:"shift"`
}

func (l *Library) numberingOf(ctx context.Context, id string) ([]Numbering, error) {
	rows, err := l.db.Query(ctx, `SELECT id::text, site, season, from_episode, to_season, shift FROM numbering WHERE person_id=$1 AND item_id=$2 ORDER BY site, season, from_episode`, l.person, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByName[Numbering])
}

// ForgetNumbering makes a site's own numbers count again.
func (l *Library) ForgetNumbering(ctx context.Context, id, rule string) error {
	tag, err := l.db.Exec(ctx, `DELETE FROM numbering WHERE person_id=$1 AND item_id=$2 AND id=$3`, l.person, id, rule)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err == nil {
		l.notify(id)
	}
	return err
}

type reader interface {
	querier
	rowQuerier
}

// spot is where an episode that a site shows belongs.
type spot struct {
	// item is nil when the title is not in the library.
	item    *Item
	season  int
	episode float64
	// sequel is set when the episode belongs to the entry after item, which is not in the library yet.
	sequel string
	// passed holds the entries that come before the episode, so all of them were seen.
	passed []string
	// taught means that the place comes from a correction that the person made on the site.
	taught bool
	// ask means that the database has to say what comes after item before this can be decided.
	ask bool
}

// plain reports whether a page shows a regular episode, the only kind that is counted on over seasons.
func plain(d detect.Detection) bool {
	return d.Episode > 0 && !d.Special && (d.Kind == detect.KindAnime || d.Kind == detect.KindTV)
}

// locate finds the item and episode that a page is about. id names the item when it is known
// already. Without it, and with learnt set, corrections that a person made on the site count.
func (l *Library) locate(ctx context.Context, q reader, rawURL string, d detect.Detection, id string, learnt bool) (spot, error) {
	s := spot{season: d.Season, episode: d.Episode}
	fixed := false
	if id == "" && learnt && plain(d) {
		var shift int
		err := q.QueryRow(ctx, `SELECT item_id::text, to_season, shift FROM numbering WHERE person_id=$1 AND site=$2 AND title_key=$3 AND season=$4 AND from_episode<=$5
			ORDER BY from_episode DESC LIMIT 1`, l.person, d.Site, detect.NormTitle(d.Title), d.Season, d.Episode).Scan(&id, &s.season, &shift)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return s, err
		}
		if err == nil {
			s.taught = true
			s.episode += float64(shift)
			fixed = shift == 0 // the person said that the site's own number is right
		}
	}
	if id == "" {
		var err error
		if id, err = l.resolve(ctx, q, rawURL, d); err != nil || id == "" {
			return s, err
		}
	}
	var err error
	if s.item, err = l.getItem(ctx, q, id, false); err != nil || fixed || !plain(d) {
		return s, err
	}
	switch s.item.Kind {
	case detect.KindAnime:
		return l.placeAnime(ctx, q, s)
	case detect.KindTV:
		return placeShow(ctx, q, s)
	}
	return s, nil
}

// placeShow handles sites that count a show's episodes through all seasons.
func placeShow(ctx context.Context, q rowQuerier, s spot) (spot, error) {
	whole := math.Trunc(s.episode)
	var season, number int
	err := q.QueryRow(ctx, `WITH n AS (SELECT season, number, row_number() OVER (ORDER BY season, number) AS nth FROM episodes WHERE item_id=$1 AND season>0)
		SELECT season, number FROM n WHERE nth=$3 AND ($2::int=0 OR season=$2) AND NOT EXISTS (SELECT 1 FROM n WHERE season=greatest($2::int, 1) AND number=$3)`,
		s.item.ID, s.season, int(whole)).Scan(&season, &number)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, nil
	}
	if err == nil {
		s.season, s.episode = season, float64(number)+s.episode-whole
	}
	return s, err
}

// maxSeasons ends the walk along entries that point at each other.
const maxSeasons = 30

// placeAnime follows the entries of a show until the one that has the episode.
// When the counts don't add up, the site's own number stays.
func (l *Library) placeAnime(ctx context.Context, q reader, s spot) (spot, error) {
	start, season := s, s.season
	for range maxSeasons {
		it, total := s.item, float64(s.item.TotalEpisodes)
		if it.Provider != meta.AniList || it.AirStatus != meta.Ended || total == 0 || math.Trunc(s.episode) <= total {
			return s, nil
		}
		if season > 1 {
			before, known, err := l.episodesBefore(ctx, q, it, season-1)
			if err != nil {
				return start, err
			}
			if !known {
				return start, nil // it could be counted from the first season on, so don't guess
			}
			if first := math.Trunc(s.episode) - before; first >= 1 && first <= total {
				s.episode -= before
				return s, nil
			}
			season = 0
		}
		if it.SequelID == nil {
			s.ask = true
			return s, nil
		}
		if *it.SequelID == "" {
			return start, nil
		}
		s.passed = append(s.passed, it.ID)
		s.episode -= total
		next, err := l.queryItems(ctx, q, `AND i.provider=$1 AND i.provider_id=$2 LIMIT 1`, it.Provider, *it.SequelID)
		if err != nil {
			return start, err
		}
		if len(next) == 0 {
			s.sequel = *it.SequelID
			return s, nil
		}
		s.item = next[0]
	}
	return start, nil
}

// episodesBefore adds up the entries that come before an anime. It needs to know at least as many as the site counts.
func (l *Library) episodesBefore(ctx context.Context, q reader, it *Item, seasons int) (sum float64, known bool, err error) {
	id := it.ProviderID
	n := 0
	for ; n < maxSeasons; n++ {
		found, err := l.queryItems(ctx, q, `AND i.provider=$1 AND i.sequel_id=$2 LIMIT 1`, it.Provider, id)
		if err != nil {
			return 0, false, err
		}
		if len(found) == 0 {
			break
		}
		if found[0].TotalEpisodes == 0 {
			return 0, false, nil
		}
		sum += float64(found[0].TotalEpisodes)
		id = found[0].ProviderID
	}
	return sum, n >= seasons, nil
}

// askForSequel has the background worker look up what comes after an anime.
func askForSequel(ctx context.Context, tx pgx.Tx, id string) error {
	_, err := tx.Exec(ctx, `UPDATE items SET meta_due_at=now() WHERE id=$1 AND sequel_id IS NULL AND (meta_due_at IS NULL OR meta_attempts=0)`, id)
	return err
}

// addSequel finds or creates the item for the entry after an anime. The worker fills in what it is.
func (l *Library) addSequel(ctx context.Context, tx pgx.Tx, it *Item, sequel string) (id string, created bool, err error) {
	err = tx.QueryRow(ctx, `SELECT id::text FROM items WHERE person_id=$1 AND provider=$2 AND provider_id=$3`, l.person, it.Provider, sequel).Scan(&id)
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, false, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO items (person_id, kind, kind_sure, title, provider, provider_id) VALUES ($1,$2,true,$3,$4,$5) RETURNING id::text`,
		l.person, detect.KindAnime, it.Title+" (continued)", it.Provider, sequel).Scan(&id)
	return id, true, err
}

// finishPassed completes an entry, because the person is at an episode of a later one.
func (l *Library) finishPassed(ctx context.Context, tx pgx.Tx, id string) error {
	it, err := l.getItem(ctx, tx, id, true)
	if err != nil {
		return err
	}
	if it.Status == Completed || it.Status == Dropped || it.Rewatching {
		return nil
	}
	it.ProgressSeason, it.ProgressEpisode = 1, max(it.ProgressEpisode, it.TotalEpisodes)
	it.CurrentSeason, it.CurrentEpisode, it.PositionSeconds, it.DurationSeconds = 0, 0, 0, 0
	if err := l.settleCompletion(ctx, tx, it, false); err != nil {
		return err
	}
	return save(ctx, tx, it)
}

// learn remembers a correction for all episodes that the site counts in the same way.
func (l *Library) learn(ctx context.Context, tx pgx.Tx, seen detect.Detection, it *Item, season int, episode float64) error {
	key := detect.NormTitle(seen.Title)
	if key == "" || seen.Title == seen.Site {
		return nil
	}
	if it.Kind == detect.KindAnime {
		season = 1
	}
	shift := int(episode - seen.Episode)
	from := max(1, 1-shift)
	// A correction replaces what was learnt before about the same stretch.
	if _, err := tx.Exec(ctx, `DELETE FROM numbering WHERE person_id=$1 AND site=$2 AND title_key=$3 AND season=$4 AND from_episode BETWEEN $5 AND $6`,
		l.person, seen.Site, key, seen.Season, from, int(seen.Episode)); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO numbering (person_id, site, title_key, season, from_episode, item_id, to_season, shift) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		l.person, seen.Site, key, seen.Season, from, it.ID, max(season, 1), shift)
	return err
}

// sortOut moves progress to where it belongs once the database has said how long an anime is.
func (l *Library) sortOut(ctx context.Context, tx pgx.Tx, it *Item) error {
	total := float64(it.TotalEpisodes)
	top := math.Max(it.CurrentEpisode, float64(it.ProgressEpisode))
	if it.Kind != detect.KindAnime || it.AirStatus != meta.Ended || total == 0 || math.Trunc(top) <= total {
		return nil
	}
	var fixed bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM numbering WHERE person_id=$1 AND item_id=$2 AND shift=0)`, l.person, it.ID).Scan(&fixed); err != nil || fixed {
		return err
	}
	fresh, err := l.getItem(ctx, tx, it.ID, true)
	if err != nil {
		return err
	}
	s, err := l.placeAnime(ctx, tx, spot{item: fresh, season: it.SeasonHint, episode: top})
	if err != nil {
		return err
	}
	if len(s.passed) == 0 {
		if s.ask {
			return askForSequel(ctx, tx, it.ID)
		}
		if shift := top - s.episode; shift > 0 {
			if err := l.moveEpisodes(ctx, tx, it, it, shift, shift); err != nil {
				return err
			}
			return save(ctx, tx, it)
		}
		return nil
	}
	// One step at a time: the next entry sorts out its own rest.
	id, created, err := l.addSequel(ctx, tx, fresh, *fresh.SequelID)
	if err != nil {
		return err
	}
	next, err := l.getItem(ctx, tx, id, true)
	if err != nil {
		return err
	}
	if err := l.moveEpisodes(ctx, tx, it, next, total, total); err != nil {
		return err
	}
	for _, changed := range []*Item{it, next} {
		if err := save(ctx, tx, changed); err != nil {
			return err
		}
	}
	if !created {
		return l.sortOut(ctx, tx, next)
	}
	return nil
}

// moveEpisodes gives the episodes after a number to an item, counted from there on. from and into can be the same.
func (l *Library) moveEpisodes(ctx context.Context, tx pgx.Tx, from, into *Item, after, shift float64) error {
	same := from.ID == into.ID
	if _, err := tx.Exec(ctx, `UPDATE history SET item_id=$2, episode=episode-$4 WHERE item_id=$1 AND season=1 AND trunc(episode)>$3`, from.ID, into.ID, after, shift); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE links l SET item_id=$2, episode=episode-$4 WHERE item_id=$1 AND trunc(episode)>$3
		AND ($1::uuid=$2::uuid OR NOT EXISTS (SELECT 1 FROM links o WHERE o.item_id=$2 AND o.site=l.site))`, from.ID, into.ID, after, shift); err != nil {
		return err
	}
	if !same {
		if _, err := tx.Exec(ctx, `DELETE FROM links WHERE item_id=$1 AND trunc(episode)>$2`, from.ID, after); err != nil {
			return err
		}
	}
	progress := from.ProgressEpisode - int(shift)
	if same {
		from.ProgressEpisode = max(progress, 0)
		if from.CurrentEpisode > after {
			from.CurrentEpisode -= shift
		}
		return l.settleCompletion(ctx, tx, from, false)
	}
	if math.Trunc(from.CurrentEpisode) > after {
		if !(into.CurrentEpisode > from.CurrentEpisode-shift) {
			into.CurrentSeason, into.CurrentEpisode, into.PositionSeconds, into.DurationSeconds = 1, from.CurrentEpisode-shift, from.PositionSeconds, from.DurationSeconds
			progress = max(progress, int(into.CurrentEpisode)-1) // the ones before it are behind the person
		}
		from.CurrentSeason, from.CurrentEpisode, from.PositionSeconds, from.DurationSeconds = 0, 0, 0, 0
	}
	into.ProgressEpisode = max(into.ProgressEpisode, progress)
	if into.Status == Planned {
		into.Status = Watching
	}
	if into.LastWatchedAt == nil || (from.LastWatchedAt != nil && from.LastWatchedAt.After(*into.LastWatchedAt)) {
		into.LastWatchedAt = from.LastWatchedAt
	}
	from.ProgressEpisode = from.TotalEpisodes
	if err := l.settleCompletion(ctx, tx, from, false); err != nil {
		return err
	}
	return l.settleCompletion(ctx, tx, into, false)
}

// spreadOut does the same for a show that was just recognised, whose site may count through all seasons.
func spreadOut(ctx context.Context, tx pgx.Tx, it *Item) error {
	for _, table := range []string{"history", "links"} {
		if _, err := tx.Exec(ctx, `WITH n AS (SELECT season, number, row_number() OVER (ORDER BY season, number) AS nth FROM episodes WHERE item_id=$1 AND season>0)
			UPDATE `+table+` t SET season=n.season, episode=n.number + t.episode - trunc(t.episode) FROM n WHERE t.item_id=$1 AND t.season=1 AND n.nth=trunc(t.episode)
				AND NOT EXISTS (SELECT 1 FROM n o WHERE o.season=1 AND o.number=trunc(t.episode))`, it.ID); err != nil {
			return err
		}
	}
	if it.CurrentSeason == 1 && it.CurrentEpisode > 0 {
		s, err := placeShow(ctx, tx, spot{item: it, episode: it.CurrentEpisode})
		if err != nil {
			return err
		}
		it.CurrentSeason, it.CurrentEpisode = max(s.season, 1), s.episode
	}
	if it.ProgressSeason == 1 && it.ProgressEpisode > 0 {
		s, err := placeShow(ctx, tx, spot{item: it, episode: float64(it.ProgressEpisode)})
		if err != nil {
			return err
		}
		it.ProgressSeason, it.ProgressEpisode = max(s.season, 1), int(s.episode)
	}
	return nil
}
