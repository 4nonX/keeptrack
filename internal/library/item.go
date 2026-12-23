// Package library holds the rules for what is being watched and how far along it is.
package library

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"keeptrack/internal/covers"
	"keeptrack/internal/detect"
	"keeptrack/internal/fetch"
	"keeptrack/internal/meta"
	"keeptrack/internal/trackers"
)

// Item statuses.
const (
	Planned   = trackers.Planned
	Watching  = trackers.Watching
	Paused    = trackers.Paused
	Completed = trackers.Completed
	Dropped   = trackers.Dropped
)

// ErrNotFound means that the item does not exist.
var ErrNotFound = errors.New("not found")

// InputError is a mistake in a request, worded for the person who made it.
type InputError string

func (e InputError) Error() string { return string(e) }

// Item is one title or bookmark, with the values worked out from its episodes and links.
type Item struct {
	ID            string `json:"id" db:"id"`
	Kind          string `json:"kind" db:"kind"`
	KindSure      bool   `json:"kind_sure" db:"kind_sure"`
	Title         string `json:"title" db:"title"`
	TitleEdited   bool   `json:"title_edited" db:"title_edited"`
	OriginalTitle string `json:"original_title" db:"original_title"`
	// Version names a cut of a film that is kept apart from the usual one, which has "".
	Version      string   `json:"version" db:"version"`
	Status       string   `json:"status" db:"status"`
	Favorite     bool     `json:"favorite" db:"favorite"`
	Rating       *int     `json:"rating" db:"rating"`
	Notes        string   `json:"notes" db:"notes"`
	Tags         []string `json:"tags" db:"tags"`
	Genres       []string `json:"genres" db:"genres"`
	Description  string   `json:"description" db:"description"`
	Year         int      `json:"year" db:"year"`
	Score        int      `json:"score" db:"score"`
	Cover        string   `json:"cover" db:"cover"`
	CoverSource  string   `json:"-" db:"cover_source"`
	CoverEdited  bool     `json:"cover_edited" db:"cover_edited"`
	Banner       string   `json:"banner" db:"banner"`
	BannerSource string   `json:"-" db:"banner_source"`
	Provider     string   `json:"provider" db:"provider"`
	ProviderID   string   `json:"provider_id" db:"provider_id"`
	ProviderURL  string   `json:"provider_url" db:"provider_url"`
	// IDs holds what other services call this title, keyed like meta.Result.IDs.
	IDs             map[string]string `json:"-" db:"ids"`
	AirStatus       string            `json:"air_status" db:"air_status"`
	RuntimeMinutes  int               `json:"runtime_minutes" db:"runtime_minutes"`
	TotalEpisodes   int               `json:"total_episodes" db:"total_episodes"`
	NextAirsAt      *time.Time        `json:"next_airs_at" db:"next_airs_at"`
	NextAirEpisode  int               `json:"next_air_episode" db:"next_air_episode"`
	ProgressSeason  int               `json:"progress_season" db:"progress_season"`
	ProgressEpisode int               `json:"progress_episode" db:"progress_episode"`
	CurrentSeason   int               `json:"current_season" db:"current_season"`
	// CurrentEpisode can lie between two regular ones, such as 12.5. In season 0 it is a special.
	CurrentEpisode  float64    `json:"current_episode" db:"current_episode"`
	PositionSeconds int        `json:"position_seconds" db:"position_seconds"`
	DurationSeconds int        `json:"duration_seconds" db:"duration_seconds"`
	SeasonHint      int        `json:"-" db:"season_hint"`
	MetaState       string     `json:"meta_state" db:"meta_state"`
	MetaError       string     `json:"meta_error" db:"meta_error"`
	MetaAttempts    int        `json:"-" db:"meta_attempts"`
	ArtAttempts     int        `json:"-" db:"art_attempts"`
	CreatedAt       time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at" db:"updated_at"`
	LastWatchedAt   *time.Time `json:"last_watched_at" db:"last_watched_at"`
	CompletedAt     *time.Time `json:"completed_at" db:"completed_at"`
	// Rewatches counts how often the whole title was watched again after the first time.
	Rewatches int `json:"rewatches" db:"rewatches"`
	// Rewatching means that the progress belongs to another round. RoundSince is when the newest one began.
	Rewatching bool       `json:"rewatching" db:"rewatching"`
	RoundSince *time.Time `json:"-" db:"round_since"`
	// SequelID is the next anime entry at the provider, nil while nobody asked and "" when there is none.
	SequelID *string `json:"-" db:"sequel_id"`

	// Worked out when the item is read.
	WatchedCount    int    `json:"watched_count" db:"watched_count"`
	AiredCount      int    `json:"aired_count" db:"aired_count"`
	NextSeason      int    `json:"next_season" db:"next_season"`
	NextEpisode     int    `json:"next_episode" db:"next_episode"`
	NextEpisodeName string `json:"next_episode_name" db:"next_episode_name"`
	LinkURL         string `json:"link_url" db:"link_url"`
	LinkSite        string `json:"link_site" db:"link_site"`
	// Sites are all the websites the item has a page on, latest first.
	Sites       []string `json:"sites" db:"sites"`
	LinkSeason  int      `json:"link_season" db:"link_season"`
	LinkEpisode float64  `json:"link_episode" db:"link_episode"`
	NextURL     string   `json:"next_url" db:"-"`
	// ResumeURL opens the unfinished video at PositionSeconds.
	ResumeURL string `json:"resume_url" db:"resume_url"`
}

// Episodic reports whether the item is counted in episodes.
func (i *Item) Episodic() bool { return i.Kind == detect.KindAnime || i.Kind == detect.KindTV }

// Counted reports whether progress is a number: episodes, or the pages of a book.
func (i *Item) Counted() bool { return i.Episodic() || i.Kind == detect.KindBook }

const selectItem = `
SELECT i.id::text, i.kind, i.kind_sure, i.title, i.title_edited, i.original_title, i.status, i.favorite, i.rating, i.notes, i.tags, i.genres,
  i.description, i.year, i.score, i.cover, i.cover_source, i.cover_edited, i.banner, i.banner_source, i.provider, i.provider_id, i.provider_url, i.ids,
  i.air_status, i.runtime_minutes, i.total_episodes, i.next_airs_at, i.next_air_episode, i.progress_season, i.progress_episode,
  i.current_season, i.current_episode, i.position_seconds, i.duration_seconds, i.season_hint, i.meta_state, i.meta_error, i.meta_attempts,
  i.art_attempts, i.created_at, i.updated_at, i.last_watched_at, i.completed_at, i.version, i.rewatches, i.rewatching, i.round_since, i.sequel_id,
  CASE WHEN ep.total > 0 THEN ep.watched ELSE i.progress_episode END::int AS watched_count,
  CASE WHEN ep.total > 0 THEN ep.aired ELSE i.aired_episodes + (i.next_airs_at IS NOT NULL AND i.next_airs_at <= now())::int END::int AS aired_count,
  coalesce(nx.season, i.progress_season)::int AS next_season,
  coalesce(nx.number, CASE WHEN ep.total > 0 THEN 0 ELSE i.progress_episode + 1 END)::int AS next_episode,
  coalesce(nx.name, '') AS next_episode_name,
  coalesce(l.url, '') AS link_url, coalesce(l.site, '') AS link_site, coalesce(l.season, 0) AS link_season, coalesce(l.episode, 0) AS link_episode,
  coalesce(h.url, '') AS resume_url,
  ARRAY(SELECT site FROM links WHERE item_id = i.id AND site <> '' ORDER BY visited_at DESC) AS sites
FROM items i
CROSS JOIN LATERAL (
  SELECT count(*) AS total, count(*) FILTER (WHERE (e.season, e.number) <= (i.progress_season, i.progress_episode)) AS watched,
    count(*) FILTER (WHERE e.airs_at <= now()) AS aired
  FROM episodes e WHERE e.item_id = i.id) ep
LEFT JOIN LATERAL (
  SELECT e.season, e.number, e.name FROM episodes e
  WHERE e.item_id = i.id AND (e.season, e.number) > (i.progress_season, i.progress_episode) ORDER BY e.season, e.number LIMIT 1) nx ON true
LEFT JOIN LATERAL (SELECT * FROM links WHERE item_id = i.id ORDER BY visited_at DESC LIMIT 1) l ON true
LEFT JOIN LATERAL (SELECT url FROM history WHERE item_id = i.id AND season = i.current_season AND episode = i.current_episode ORDER BY last_at DESC LIMIT 1) h ON true `

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// queryItems returns the person's items. more continues the condition and may set
// an order; its arguments count from $1.
func (l *Library) queryItems(ctx context.Context, q querier, more string, args ...any) ([]*Item, error) {
	mine := fmt.Sprintf(`WHERE i.person_id = $%d `, len(args)+1)
	rows, err := q.Query(ctx, selectItem+mine+more, append(slices.Clone(args), l.person)...)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, pgx.RowToAddrOfStructByNameLax[Item])
	for _, i := range items {
		i.finish()
	}
	return items, err
}

func (i *Item) finish() {
	seen := i.CurrentEpisode > 0 && !after(i.CurrentSeason, i.CurrentEpisode, i.ProgressSeason, i.ProgressEpisode)
	// An episode that was ticked off can still be watched again and stopped halfway.
	if i.PositionSeconds > 0 && !(seen && nearlyDone(i.PositionSeconds, i.DurationSeconds)) {
		i.ResumeURL = detect.ResumeURL(i.ResumeURL, i.PositionSeconds)
	} else {
		i.ResumeURL = ""
	}
	if i.Episodic() && i.LinkEpisode > 0 && !extra(i.LinkSeason, i.LinkEpisode) && !after(i.LinkSeason, i.LinkEpisode, i.ProgressSeason, i.ProgressEpisode) {
		i.NextURL = detect.NextEpisodeURL(i.LinkURL, int(i.LinkEpisode))
	}
}

// after reports whether season/episode a comes later than b.
func after[A, B int | float64](as int, ae A, bs int, be B) bool {
	return as > bs || (as == bs && float64(ae) > float64(be))
}

// extra reports whether an episode stands outside the regular count: a special, or one such as 12.5.
// Extras have viewings and a place to resume, but progress never rests on them.
func extra(season int, episode float64) bool {
	return episode > 0 && (season == 0 || episode != math.Trunc(episode))
}

// Link is the latest page of an item on one site.
type Link struct {
	ID        string    `json:"id" db:"id"`
	Site      string    `json:"site" db:"site"`
	URL       string    `json:"url" db:"url"`
	PageTitle string    `json:"page_title" db:"page_title"`
	Season    int       `json:"season" db:"season"`
	Episode   float64   `json:"episode" db:"episode"`
	VisitedAt time.Time `json:"visited_at" db:"visited_at"`
}

// Watch is one viewing in an item's history.
type Watch struct {
	ID              string    `json:"id" db:"id"`
	Season          int       `json:"season" db:"season"`
	Episode         float64   `json:"episode" db:"episode"`
	Site            string    `json:"site" db:"site"`
	URL             string    `json:"url" db:"url"`
	PositionSeconds int       `json:"position_seconds" db:"position_seconds"`
	DurationSeconds int       `json:"duration_seconds" db:"duration_seconds"`
	Finished        bool      `json:"finished" db:"finished"`
	LastAt          time.Time `json:"last_at" db:"last_at"`
	// Times is how often the episode or film had been seen to the end by then.
	Times int `json:"times" db:"times"`
	// ResumeURL opens the video where it was stopped, unless that was the very end.
	ResumeURL string `json:"resume_url" db:"-"`
}

// atTheEnd is how many seconds before its end a video has nothing left to resume.
const atTheEnd = 30

// Detail is an item with everything attached to it.
type Detail struct {
	*Item
	Links    []Link         `json:"links"`
	History  []Watch        `json:"history"`
	Episodes []meta.Episode `json:"episodes"`
	SimklURL string         `json:"simkl_url"`
	// Numbering is what was learnt about sites that count its episodes in another way.
	Numbering []Numbering `json:"numbering"`
}

// Library is one person's library. Its methods are safe for concurrent use, and
// reach only what belongs to that person. The one that New returns belongs to
// nobody: it does the background work for everyone and hands out the others.
type Library struct {
	*shared
	// person is the id of the person whose library this is. Without it, every query fails.
	person string
}

// shared is what all libraries on a server have in common.
type shared struct {
	db     *pgxpool.Pool
	meta   *meta.Service
	web    *fetch.Client
	covers *covers.Store
	remote *trackers.Set
	// syncing holds the connections that are being worked on right now.
	syncMu  sync.Mutex
	syncing map[connectionKey]bool
	// announce tells a person's connected devices that an item changed.
	announce func(person, itemID string)
	// addMu keeps two captures of a new title from creating it twice.
	addMu sync.Mutex
	wake  map[string]chan struct{}
}

// New returns the Library that Run and For are called on. announce gets the id of
// the person and of the item, and may be called from any goroutine.
func New(db *pgxpool.Pool, m *meta.Service, web *fetch.Client, c *covers.Store, t *trackers.Set, announce func(person, itemID string)) *Library {
	l := &Library{shared: &shared{db: db, meta: m, web: web, covers: c, remote: t, syncing: map[connectionKey]bool{}, announce: announce, wake: map[string]chan struct{}{}}}
	for name := range workerKinds {
		l.wake[name] = make(chan struct{}, 1)
	}
	l.wake[artWorker] = make(chan struct{}, 1)

	return l
}

// For returns the library of one person.
func (l *Library) For(person string) *Library { return &Library{shared: l.shared, person: person} }

func (l *Library) notify(itemID string) { l.announce(l.person, itemID) }

// List returns every item, most recently touched first.
func (l *Library) List(ctx context.Context) ([]*Item, error) {
	return l.queryItems(ctx, l.db, `ORDER BY coalesce(i.last_watched_at, i.created_at) DESC, i.id`)
}

// Get returns one item.
func (l *Library) Get(ctx context.Context, id string) (*Item, error) {
	return l.getItem(ctx, l.db, id, false)
}

func (l *Library) getItem(ctx context.Context, q querier, id string, lock bool) (*Item, error) {
	more := `AND i.id = $1`
	if lock {
		more += ` FOR UPDATE OF i`
	}
	items, err := l.queryItems(ctx, q, more, id)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, ErrNotFound
	}
	return items[0], nil
}

// Detail returns an item with its links, history and episodes.
func (l *Library) Detail(ctx context.Context, id string) (*Detail, error) {
	it, err := l.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	d := &Detail{Item: it}
	rows, _ := l.db.Query(ctx, `SELECT id::text, site, url, page_title, season, episode, visited_at FROM links WHERE item_id = $1 ORDER BY visited_at DESC`, id)
	if d.Links, err = pgx.CollectRows(rows, pgx.RowToStructByName[Link]); err != nil {
		return nil, err
	}
	rows, _ = l.db.Query(ctx, `SELECT id::text, season, episode, site, url, position_seconds, duration_seconds, finished, last_at,
		(count(*) FILTER (WHERE finished) OVER (PARTITION BY season, episode ORDER BY last_at, id))::int AS times
		FROM history WHERE item_id = $1 ORDER BY last_at DESC, season DESC, episode DESC LIMIT 200`, id)
	if d.History, err = pgx.CollectRows(rows, pgx.RowToStructByName[Watch]); err != nil {
		return nil, err
	}
	for i := range d.History {
		if w := &d.History[i]; w.PositionSeconds > 0 && w.PositionSeconds < w.DurationSeconds-atTheEnd {
			w.ResumeURL = detect.ResumeURL(w.URL, w.PositionSeconds)
		}
	}
	rows, _ = l.db.Query(ctx, `SELECT season, number, name, airs_at FROM episodes WHERE item_id = $1 ORDER BY season, number`, id)
	d.Episodes, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (e meta.Episode, err error) {
		err = r.Scan(&e.Season, &e.Number, &e.Name, &e.AirsAt)
		return e, err
	})
	if err != nil {
		return nil, err
	}
	if d.Numbering, err = l.numberingOf(ctx, id); err != nil {
		return nil, err
	}
	d.SimklURL, err = l.simklURL(ctx, id)
	return d, err
}

// simklURL is the page of an item on Simkl, which asks for this link wherever its data is shown.
// It is empty for items that are not in step with Simkl.
func (l *Library) simklURL(ctx context.Context, id string) (string, error) {
	var key, kind string
	err := l.db.QueryRow(ctx, `SELECT remote_key, coalesce(ids->>'kind', '') FROM sync_state WHERE person_id = $1 AND service = $2 AND item_id = $3`, l.person, trackers.Simkl, id).Scan(&key, &kind)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && strings.HasPrefix(key, ownKey) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	path := map[string]string{detect.KindMovie: "movies", detect.KindTV: "tv", detect.KindAnime: "anime"}[kind]
	if path == "" {
		return "", nil
	}
	return "https://simkl.com/" + path + "/" + url.PathEscape(key), nil
}

// Patch lists the fields a person can edit. Nil fields stay as they are.
type Patch struct {
	Title           *string   `json:"title"`
	Kind            *string   `json:"kind"`
	Version         *string   `json:"version"` // of a film; "" is the usual one
	Status          *string   `json:"status"`
	Favorite        *bool     `json:"favorite"`
	Rating          *int      `json:"rating"` // 0 clears it
	Notes           *string   `json:"notes"`
	Tags            *[]string `json:"tags"`
	TotalEpisodes   *int      `json:"total_episodes"`
	ProgressSeason  *int      `json:"progress_season"`
	ProgressEpisode *int      `json:"progress_episode"`
}

// Update applies a person's edits.
func (l *Library) Update(ctx context.Context, id string, p Patch) (*Item, error) {
	return l.change(ctx, id, func(tx pgx.Tx, it *Item) error {
		if p.Title != nil {
			t := strings.TrimSpace(*p.Title)
			if t == "" {
				return InputError("The title can't be empty.")
			}
			if t != it.Title {
				it.Title, it.TitleEdited = t, true
			}
		}
		if p.Kind != nil && *p.Kind != it.Kind {
			if !validKind(*p.Kind) {
				return InputError("Unknown type.")
			}
			// A match belongs to one kind, so look the title up again.
			if err := l.clearMatch(ctx, tx, it, *p.Kind); err != nil {
				return err
			}
		}
		if p.Version != nil {
			if err := l.setVersion(ctx, tx, it, *p.Version); err != nil {
				return err
			}
		}
		if p.Favorite != nil {
			it.Favorite = *p.Favorite
		}
		if p.Rating != nil {
			switch {
			case *p.Rating == 0:
				it.Rating = nil
			case *p.Rating < 1 || *p.Rating > 10:
				return InputError("Ratings go from 1 to 10.")
			default:
				it.Rating = p.Rating
			}
		}
		if p.Notes != nil {
			it.Notes = *p.Notes
		}
		if p.Tags != nil {
			it.Tags = cleanTags(*p.Tags)
		}
		if p.TotalEpisodes != nil {
			if *p.TotalEpisodes < 0 || *p.TotalEpisodes > 10000 {
				return InputError("Enter an episode count from 0 to 10000.")
			}
			it.TotalEpisodes = *p.TotalEpisodes
		}
		if p.ProgressSeason != nil || p.ProgressEpisode != nil {
			s, e := it.ProgressSeason, it.ProgressEpisode
			if p.ProgressSeason != nil {
				s = *p.ProgressSeason
			}
			if p.ProgressEpisode != nil {
				e = *p.ProgressEpisode
			}
			if s < 1 || s > 200 || e < 0 || e > 10000 {
				return InputError("That season or episode number is out of range.")
			}
			if err := l.setProgress(ctx, tx, it, s, e); err != nil {
				return err
			}
		}
		if p.Status != nil {
			if err := l.setStatus(ctx, tx, it, *p.Status); err != nil {
				return err
			}
		}
		return nil
	})
}

func validKind(k string) bool {
	switch k {
	case detect.KindAnime, detect.KindTV, detect.KindMovie, detect.KindBook, detect.KindVideo, detect.KindLink:
		return true
	}
	return false
}

func cleanTags(in []string) []string {
	out, seen := []string{}, map[string]bool{}
	for _, t := range in {
		t = strings.TrimSpace(t)
		if k := strings.ToLower(t); t != "" && !seen[k] {
			seen[k] = true
			out = append(out, t)
		}
	}
	return out
}

// change loads an item, lets fn modify it, and saves it.
func (l *Library) change(ctx context.Context, id string, fn func(pgx.Tx, *Item) error) (*Item, error) {
	var out *Item
	err := pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		it, err := l.getItem(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := fn(tx, it); err != nil {
			return err
		}
		if err := save(ctx, tx, it); err != nil {
			return err
		}
		out, err = l.getItem(ctx, tx, id, false)
		return err
	})
	if err != nil {
		return nil, err
	}
	l.notify(id)
	l.wakeAll()
	return out, nil
}

func save(ctx context.Context, tx pgx.Tx, it *Item) error {
	_, err := tx.Exec(ctx, `UPDATE items SET kind=$2, kind_sure=$3, title=$4, title_edited=$5, status=$6, favorite=$7, rating=$8, notes=$9, tags=$10,
		total_episodes=$11, progress_season=$12, progress_episode=$13, current_season=$14, current_episode=$15, position_seconds=$16, duration_seconds=$17,
		last_watched_at=$18, completed_at=$19, version=$20, rewatches=$21, rewatching=$22, round_since=$23, updated_at=now() WHERE id=$1`,
		it.ID, it.Kind, it.KindSure, it.Title, it.TitleEdited, it.Status, it.Favorite, it.Rating, it.Notes, it.Tags,
		it.TotalEpisodes, it.ProgressSeason, it.ProgressEpisode, it.CurrentSeason, it.CurrentEpisode, it.PositionSeconds, it.DurationSeconds,
		it.LastWatchedAt, it.CompletedAt, it.Version, it.Rewatches, it.Rewatching, it.RoundSince)
	return err
}

func (l *Library) setProgress(ctx context.Context, tx pgx.Tx, it *Item, season, episode int) error {
	forward := after(season, episode, it.ProgressSeason, it.ProgressEpisode)
	it.ProgressSeason, it.ProgressEpisode = season, episode
	// A resume point at or before the new progress no longer means anything.
	if !after(it.CurrentSeason, it.CurrentEpisode, season, episode) {
		it.CurrentSeason, it.CurrentEpisode, it.PositionSeconds, it.DurationSeconds = 0, 0, 0, 0
	}
	if it.Kind == detect.KindBook {
		// Pages are not watched one by one, so a book has no history of them.
		if forward {
			now := time.Now()
			it.LastWatchedAt = &now
			if it.Status != Completed {
				it.Status = Watching
			}
		}
		return l.settleCompletion(ctx, tx, it, !forward)
	}
	if forward {
		now := time.Now()
		it.LastWatchedAt = &now
		if it.Status != Completed {
			it.Status = Watching
		}
		if episode > 0 {
			if err := tick(ctx, tx, it, season, episode); err != nil {
				return err
			}
		}
	} else {
		// Viewings from an earlier round happened all the same.
		if _, err := tx.Exec(ctx, `UPDATE history SET finished=false WHERE item_id=$1 AND (season, episode) > ($2::int, $3::int) AND ($4::timestamptz IS NULL OR last_at >= $4)`,
			it.ID, season, episode, it.RoundSince); err != nil {
			return err
		}
	}
	return l.settleCompletion(ctx, tx, it, !forward)
}

// settleCompletion marks a finished show as completed, and reopens it when progress went back.
func (l *Library) settleCompletion(ctx context.Context, tx pgx.Tx, it *Item, reopen bool) error {
	done, err := isDone(ctx, tx, it)
	if err != nil {
		return err
	}
	if done && it.Status != Completed && it.Status != Dropped {
		now := time.Now()
		it.Status, it.CompletedAt = Completed, &now
		it.endRound()
	} else if !done && reopen && it.Status == Completed {
		it.Status, it.CompletedAt = Watching, nil
	}
	return nil
}

func isDone(ctx context.Context, tx pgx.Tx, it *Item) (bool, error) {
	if it.Kind == detect.KindBook {
		return it.TotalEpisodes > 0 && it.ProgressEpisode >= it.TotalEpisodes, nil
	}
	if !it.Episodic() || it.TotalEpisodes == 0 || (it.AirStatus != meta.Ended && it.AirStatus != "") {
		return false, nil
	}
	var known, left int
	err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE (season, number) > ($2::int, $3::int)) FROM episodes WHERE item_id=$1`,
		it.ID, it.ProgressSeason, it.ProgressEpisode).Scan(&known, &left)
	if err != nil {
		return false, err
	}
	if known > 0 {
		return left == 0, nil
	}
	return it.ProgressEpisode >= it.TotalEpisodes, nil
}

func (l *Library) setStatus(ctx context.Context, tx pgx.Tx, it *Item, status string) error {
	switch status {
	case Planned, Watching, Paused, Dropped:
		if it.Kind == detect.KindBook && it.Status == Completed {
			it.ProgressEpisode = 0 // reading it again starts at the first page
		}
		it.CompletedAt = nil
	case Completed:
		now := time.Now()
		if it.CompletedAt == nil {
			it.CompletedAt = &now
		}
		it.endRound()
		it.CurrentSeason, it.CurrentEpisode, it.PositionSeconds, it.DurationSeconds = 0, 0, 0, 0
		if it.Kind == detect.KindBook {
			it.ProgressEpisode = max(it.ProgressEpisode, it.TotalEpisodes)
		}
		if it.Episodic() {
			// Everything that has aired counts as seen.
			var s, e int
			err := tx.QueryRow(ctx, `SELECT season, number FROM episodes WHERE item_id=$1 AND (airs_at IS NULL OR airs_at <= now()) ORDER BY season DESC, number DESC LIMIT 1`, it.ID).Scan(&s, &e)
			switch {
			case err == nil:
				it.ProgressSeason, it.ProgressEpisode = s, e
			case !errors.Is(err, pgx.ErrNoRows):
				return err
			case max(it.AiredCount, it.TotalEpisodes) > 0:
				seen := it.TotalEpisodes
				if it.AirStatus == meta.Airing && it.AiredCount > 0 {
					seen = it.AiredCount
				}
				it.ProgressEpisode = max(it.ProgressEpisode, seen)
			}
		}
	default:
		return InputError("Unknown status.")
	}
	it.Status = status
	return nil
}

// Advance moves progress one episode forward or back.
func (l *Library) Advance(ctx context.Context, id string, delta int) (*Item, error) {
	if delta != 1 && delta != -1 {
		return nil, InputError("Progress moves one episode at a time.")
	}
	return l.change(ctx, id, func(tx pgx.Tx, it *Item) error {
		if !it.Episodic() {
			if delta > 0 {
				return l.setStatus(ctx, tx, it, Completed)
			}
			return l.setStatus(ctx, tx, it, Watching)
		}
		var known bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM episodes WHERE item_id=$1)`, id).Scan(&known); err != nil {
			return err
		}
		s, e := it.ProgressSeason, it.ProgressEpisode
		if known {
			q := `SELECT season, number FROM episodes WHERE item_id=$1 AND (season, number) > ($2::int, $3::int) ORDER BY season, number LIMIT 1`
			if delta < 0 {
				q = `SELECT season, number FROM episodes WHERE item_id=$1 AND (season, number) < ($2::int, $3::int) ORDER BY season DESC, number DESC LIMIT 1`
			}
			err := tx.QueryRow(ctx, q, id, s, e).Scan(&s, &e)
			if errors.Is(err, pgx.ErrNoRows) {
				if delta > 0 {
					return InputError("That was the last known episode.")
				}
				s, e = 1, 0
			} else if err != nil {
				return err
			}
		} else {
			e += delta
			if e < 0 {
				return nil
			}
			if it.TotalEpisodes > 0 && e > it.TotalEpisodes {
				return InputError("That was the last known episode.")
			}
		}
		return l.setProgress(ctx, tx, it, s, e)
	})
}

// Delete removes an item and everything attached to it.
func (l *Library) Delete(ctx context.Context, id string) error {
	tag, err := l.db.Exec(ctx, `DELETE FROM items WHERE person_id=$1 AND id=$2`, l.person, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	l.notify(id)
	return nil
}

// AddLink attaches a page to an item, replacing its page on the same site.
func (l *Library) AddLink(ctx context.Context, id, raw string) error {
	u, err := fetch.ValidURL(raw)
	if err != nil {
		return InputError("Enter a full address that starts with http:// or https://.")
	}
	if _, err := l.Get(ctx, id); err != nil {
		return err
	}
	d := detect.Detect(detect.Page{URL: u.String()})
	if d.Episode > 0 && d.Season == 0 && !d.Special {
		d.Season = 1
	}
	_, err = l.db.Exec(ctx, `INSERT INTO links (item_id, site, url, url_key, season, episode, said) VALUES ($1,$2,$3,$4,$5,$6,true)
		ON CONFLICT (item_id, site) DO UPDATE SET url=excluded.url, url_key=excluded.url_key, season=excluded.season, episode=excluded.episode, page_title='', visited_at=now(), said=true`,
		id, d.Site, u.String(), detect.URLKey(u.String()), d.Season, d.Episode)
	if err == nil {
		l.notify(id)
	}
	return err
}

// DeleteLink removes a page from an item.
func (l *Library) DeleteLink(ctx context.Context, id, linkID string) error {
	tag, err := l.db.Exec(ctx, `DELETE FROM links WHERE item_id=(SELECT id FROM items WHERE person_id=$1 AND id=$2) AND id=$3`, l.person, id, linkID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	l.notify(id)
	return nil
}
