package library

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"keeptrack/internal/detect"
)

// sitting is how long after its end a viewing still counts as going on. Seeking back
// through the credits, or a second click on "Watched", is not another viewing.
const sitting = 4 * time.Hour

// startShare is how much of a video counts as its beginning, where another viewing starts.
const startShare = 0.1

// past is the newest viewing of an episode or film before a report arrives.
type past struct {
	id       string
	finished bool
	lastAt   time.Time
}

// over reports whether a report belongs to a viewing after this one.
func (p past) over(it *Item, c Capture, now time.Time) bool {
	switch {
	case it.RoundSince != nil && p.lastAt.Before(*it.RoundSince) && !now.Before(*it.RoundSince):
		return true
	case !p.finished:
		return false
	case c.Mode == ModeWatched:
		return now.Sub(p.lastAt) > sitting
	case nearlyDone(c.Position, c.Duration):
		return false // still at its end
	}
	return now.Sub(p.lastAt) > sitting || float64(c.Position) < startShare*float64(c.Duration)
}

// record files a report under the viewing it belongs to, or begins a new one.
// It reports whether the report brought a viewing to its end.
func record(ctx context.Context, tx pgx.Tx, it *Item, season int, episode float64, site string, c Capture, finished bool, now time.Time) (bool, error) {
	var p past
	// A report that comes late can't belong to a viewing that began after it.
	err := tx.QueryRow(ctx, `SELECT id::text, finished, last_at FROM history WHERE item_id=$1 AND season=$2 AND episode=$3 AND (NOT $4 OR first_at <= $5) ORDER BY last_at DESC, id LIMIT 1`,
		it.ID, season, episode, c.Age > 0, now).Scan(&p.id, &p.finished, &p.lastAt)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	if err == nil && c.Age > 0 && p.lastAt.After(now) {
		// The viewing went on after this report, so its place is newer.
		_, err := tx.Exec(ctx, `UPDATE history SET finished=finished OR $2 WHERE id=$1`, p.id, finished)
		return finished && !p.finished, err
	}
	if err != nil || p.over(it, c, now) {
		_, err := tx.Exec(ctx, `INSERT INTO history (item_id, season, episode, site, url, position_seconds, duration_seconds, finished, first_at, last_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$9)`,
			it.ID, season, episode, site, c.Page.URL, c.Position, c.Duration, finished, now)
		return finished, err
	}
	_, err = tx.Exec(ctx, `UPDATE history SET site=$2, url=$3, position_seconds=$4, duration_seconds=$5, finished=finished OR $6, last_at=$7 WHERE id=$1`,
		p.id, site, c.Page.URL, c.Position, c.Duration, finished, now)
	return finished && !p.finished, err
}

// tick marks an episode as watched in the present round.
func tick(ctx context.Context, tx pgx.Tx, it *Item, season, episode int) error {
	tag, err := tx.Exec(ctx, `UPDATE history SET finished=true, last_at=now() WHERE id=(SELECT id FROM history WHERE item_id=$1 AND season=$2 AND episode=$3
		AND ($4::timestamptz IS NULL OR last_at >= $4) ORDER BY last_at DESC, id LIMIT 1)`, it.ID, season, episode, it.RoundSince)
	if err != nil || tag.RowsAffected() > 0 {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO history (item_id, season, episode, finished) VALUES ($1,$2,$3,true)`, it.ID, season, episode)
	return err
}

// endRound counts a round that is complete.
func (i *Item) endRound() {
	if i.Rewatching {
		i.Rewatches++
		i.Rewatching = false
	}
}

// Rewatch starts a finished title from the beginning. What was watched before stays in the history.
func (l *Library) Rewatch(ctx context.Context, id string) (*Item, error) {
	return l.change(ctx, id, func(tx pgx.Tx, it *Item) error {
		if it.Status != Completed {
			return InputError("Only something you have finished can start over.")
		}
		return l.startOver(ctx, tx, it)
	})
}

func (l *Library) startOver(ctx context.Context, tx pgx.Tx, it *Item) error {
	if it.CompletedAt != nil {
		// The day it was finished goes into the history, where a film's own viewing may already say so.
		if _, err := tx.Exec(ctx, `INSERT INTO history (item_id, finished, first_at, last_at) SELECT $1, true, $2, $2
			WHERE $3 OR NOT EXISTS (SELECT 1 FROM history WHERE item_id=$1 AND finished)`, it.ID, *it.CompletedAt, it.Episodic()); err != nil {
			return err
		}
	}
	now := time.Now()
	it.Status, it.CompletedAt, it.Rewatching, it.RoundSince = Watching, nil, true, &now
	it.ProgressSeason, it.ProgressEpisode = 1, 0
	it.CurrentSeason, it.CurrentEpisode, it.PositionSeconds, it.DurationSeconds = 0, 0, 0, 0
	return nil
}

// StopRewatch gives up another round. The title is finished as before.
func (l *Library) StopRewatch(ctx context.Context, id string) (*Item, error) {
	return l.change(ctx, id, func(tx pgx.Tx, it *Item) error {
		if !it.Rewatching {
			return InputError("This is not being watched again.")
		}
		it.Rewatching = false
		var row string
		var at time.Time
		err := tx.QueryRow(ctx, `SELECT id::text, last_at FROM history WHERE item_id=$1 AND season=0 AND episode=0 AND finished AND last_at < $2 AND ($3 OR url='')
			ORDER BY last_at DESC, id LIMIT 1`, it.ID, it.RoundSince, !it.Episodic()).Scan(&row, &at)
		switch {
		case err == nil:
			it.CompletedAt = &at
			if it.Episodic() {
				if _, err := tx.Exec(ctx, `DELETE FROM history WHERE id=$1`, row); err != nil {
					return err
				}
			}
			return l.setStatus(ctx, tx, it, Completed)
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		// Nobody knew the day, and it was not today.
		if err := l.setStatus(ctx, tx, it, Completed); err != nil {
			return err
		}
		it.CompletedAt = nil
		return nil
	})
}

// Viewing is one that a person adds by hand.
type Viewing struct {
	Season  int       `json:"season"` // 0 for a special
	Episode float64   `json:"episode"`
	At      time.Time `json:"at"`
}

// AddViewing files something that was watched where KeepTrack could not see it.
func (l *Library) AddViewing(ctx context.Context, id string, v Viewing) (*Item, error) {
	now := time.Now()
	if v.At.IsZero() {
		v.At = now
	}
	if v.At.Year() < 1900 || v.At.After(now.Add(24*time.Hour)) {
		return nil, InputError("Enter a day that is not in the future.")
	}
	return l.change(ctx, id, func(tx pgx.Tx, it *Item) error {
		if it.Episodic() {
			v.Episode = math.Round(v.Episode*10) / 10
			if v.Season < 0 || v.Season > 200 || !(v.Episode > 0 && v.Episode <= 10000) {
				return InputError("That season or episode number is out of range.")
			}
			if it.Kind == detect.KindAnime {
				v.Season = min(v.Season, 1)
			}
		} else {
			v.Season, v.Episode = 0, 0
		}
		if _, err := tx.Exec(ctx, `INSERT INTO history (item_id, season, episode, finished, first_at, last_at) VALUES ($1,$2,$3,true,$4,$4)`, it.ID, v.Season, v.Episode, v.At); err != nil {
			return err
		}
		if it.LastWatchedAt == nil || v.At.After(*it.LastWatchedAt) {
			it.LastWatchedAt = &v.At
		}
		earlier := it.RoundSince != nil && v.At.Before(*it.RoundSince)
		if !it.Episodic() {
			if it.Status == Completed || earlier {
				it.Rewatches++
				if it.Status == Completed && (it.CompletedAt == nil || v.At.After(*it.CompletedAt)) {
					it.CompletedAt = &v.At
				}
				return nil
			}
			it.CompletedAt = &v.At
			return l.setStatus(ctx, tx, it, Completed)
		}
		if it.Status == Planned {
			it.Status = Watching
		}
		if !earlier && !extra(v.Season, v.Episode) && after(v.Season, v.Episode, it.ProgressSeason, it.ProgressEpisode) {
			it.ProgressSeason, it.ProgressEpisode = v.Season, int(v.Episode)
		}
		return l.settleCompletion(ctx, tx, it, false)
	})
}

// DeleteViewing removes one entry of the history. Progress stays where it is.
func (l *Library) DeleteViewing(ctx context.Context, id, viewing string) (*Item, error) {
	return l.change(ctx, id, func(tx pgx.Tx, it *Item) error {
		var finished bool
		err := tx.QueryRow(ctx, `DELETE FROM history WHERE item_id=$1 AND id=$2 RETURNING finished`, id, viewing).Scan(&finished)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err == nil && finished && !it.Episodic() && it.Rewatches > 0 {
			it.Rewatches--
		}
		return err
	})
}

const errSameVersion = InputError("That version is in your library already.")

func cleanVersion(name string) (string, error) {
	name = detect.Version(name)
	if len(name) > 100 {
		return "", InputError("Choose a shorter name for the version.")
	}
	return name, nil
}

// setVersion says which cut of a film an item is.
func (l *Library) setVersion(ctx context.Context, tx pgx.Tx, it *Item, name string) error {
	name, err := cleanVersion(name)
	if err != nil || name == it.Version {
		return err
	}
	if it.Kind != detect.KindMovie && name != "" {
		return InputError("Only films have versions.")
	}
	var taken bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM items o JOIN items i ON i.id=$1 WHERE o.person_id=i.person_id AND o.id<>i.id
		AND i.provider<>'' AND o.provider=i.provider AND o.provider_id=i.provider_id AND lower(o.version)=lower($2))`, it.ID, name).Scan(&taken); err != nil {
		return err
	}
	if taken {
		return errSameVersion
	}
	it.Version = name
	// Pages that name this cut lead here from now on.
	return addAlias(ctx, tx, it, it.Title, 0, name)
}

// AddVersion puts another cut of a film next to the one that is here, with a status, progress and rating of its own.
func (l *Library) AddVersion(ctx context.Context, id, name string) (*Item, error) {
	name, err := cleanVersion(name)
	if err != nil {
		return nil, err
	}
	l.addMu.Lock()
	defer l.addMu.Unlock()
	var added string
	err = pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		it, err := l.getItem(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if it.Kind != detect.KindMovie {
			return InputError("Only films have versions.")
		}
		if it.Provider == "" {
			return InputError("KeepTrack has to know which film this is first. Match it with the database.")
		}
		if strings.EqualFold(name, it.Version) {
			return errSameVersion
		}
		err = tx.QueryRow(ctx, `INSERT INTO items (person_id, kind, kind_sure, title, title_edited, original_title, version, genres, description, year, score, cover, cover_source, cover_edited,
				banner, banner_source, provider, provider_id, provider_url, ids, air_status, runtime_minutes, meta_state, meta_due_at, art_due_at)
			SELECT person_id, kind, true, title, title_edited, original_title, $2, genres, description, year, score, cover, cover_source, cover_edited,
				banner, banner_source, provider, provider_id, provider_url, ids, air_status, runtime_minutes, meta_state, NULL, art_due_at
			FROM items i WHERE id=$1 AND NOT EXISTS (SELECT 1 FROM items o WHERE o.person_id=i.person_id AND o.provider=i.provider AND o.provider_id=i.provider_id AND lower(o.version)=lower($2))
			RETURNING id::text`, id, name).Scan(&added)
		if errors.Is(err, pgx.ErrNoRows) {
			return errSameVersion
		}
		if err != nil {
			return err
		}
		// It goes by the same names, together with its version.
		_, err = tx.Exec(ctx, `INSERT INTO aliases (person_id, title_key, season, version, item_id) SELECT DISTINCT person_id, title_key, 0, lower($3), $2::uuid FROM aliases WHERE item_id=$1 AND season=0
			ON CONFLICT DO NOTHING`, id, added, name)
		return err
	})
	if err != nil {
		return nil, err
	}
	l.notify(added)
	l.wakeAll()
	return l.Get(ctx, added)
}
