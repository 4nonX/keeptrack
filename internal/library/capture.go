package library

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"keeptrack/internal/detect"
	"keeptrack/internal/fetch"
	"keeptrack/internal/meta"
)

// Capture modes.
const (
	ModeSave    = "save"    // keep this page; the episode is where the person is now
	ModeAuto    = "auto"    // a playing video reported its position
	ModeWatched = "watched" // the episode or video was seen to the end
)

// finishedShare is how much of a video counts as watched, which leaves room for credits.
const finishedShare = 0.85

// maxAge is the oldest that a report can be, in seconds. Browsers keep only a few of them.
const maxAge = 365 * 24 * 3600

// nearlyDone reports whether a video that was stopped here counts as watched.
func nearlyDone(position, duration int) bool {
	return duration > 0 && float64(position) >= finishedShare*float64(duration)
}

// tooShort reports whether a video is a trailer or clip rather than the title it was matched with.
func tooShort(it *Item, duration int) bool {
	switch {
	case duration == 0:
		return false
	case it.RuntimeMinutes > 0 && (it.Kind == detect.KindMovie || it.Episodic()):
		return duration < it.RuntimeMinutes*60/3 // the running time is an average, and single episodes can be much shorter
	}
	return it.Kind == detect.KindMovie && duration < 20*60
}

// Capture is a report from a browser about a page.
type Capture struct {
	Page detect.Page `json:"page"`
	Mode string      `json:"mode"`
	// Create allows a new item in auto mode. The other modes always create.
	Create   bool `json:"create"`
	Position int  `json:"position"`
	Duration int  `json:"duration"`
	// Age is how many seconds ago the video was at that position. Reports that a browser kept
	// while the server was away arrive late. It is an age because the clocks can differ.
	Age int `json:"age"`
	// Corrections by the person. Zero values keep what was detected.
	Title   string  `json:"title"`
	Kind    string  `json:"kind"`
	Season  int     `json:"season"`
	Episode float64 `json:"episode"`
	Special bool    `json:"special"` // the episode is one of season 0
	Version string  `json:"version"` // the cut of a film
	Status  string  `json:"status"`
	// Corrected says that the person changed the season or episode that a preview showed.
	// The site's numbers are read that way from then on.
	Corrected bool `json:"corrected"`
	// ItemID attaches the page to a known item, which also teaches its name there.
	ItemID string `json:"item_id"`
}

// Preview is what a capture would do.
type Preview struct {
	Detection detect.Detection `json:"detection"`
	Item      *Item            `json:"item"`
}

// Preview parses a page and finds the item it belongs to, without saving.
func (l *Library) Preview(ctx context.Context, p detect.Page) (*Preview, error) {
	d := detect.Detect(p)
	out := &Preview{Detection: d}
	at, err := l.locate(ctx, l.db, p.URL, d, "", true)
	if err != nil {
		return out, err
	}
	out.Item = at.item
	if at.sequel == "" {
		out.Detection.Season, out.Detection.Episode = at.season, at.episode
	}
	return out, nil
}

// same reports whether a number is one of those that a browser was shown, or none.
func same[N int | float64](sent, seen, placed N) bool {
	return sent == 0 || sent == seen || sent == placed
}

type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// resolve returns the id of the item that a page belongs to, or "".
func (l *Library) resolve(ctx context.Context, q rowQuerier, rawURL string, d detect.Detection) (string, error) {
	find := func(sql string, args ...any) (string, error) {
		var id string
		err := q.QueryRow(ctx, sql, args...).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}
		return id, err
	}
	named := d.Title != "" && detect.NormTitle(d.Title) != "" && d.Title != d.Site
	version := "" // the cut that has to be found, if the page names one
	if d.Kind == detect.KindMovie {
		version = d.Version
		// The page of a cut may not say which one it is, and what the person said about a page wins.
		id, err := find(`SELECT l.item_id::text FROM links l JOIN items i ON i.id=l.item_id WHERE i.person_id=$1 AND l.url_key=$2 AND i.kind='movie' AND (l.said OR lower(i.version)=lower($3) OR $3='')
			ORDER BY NOT l.said, i.version='', lower(i.version)<>lower($3), l.visited_at DESC LIMIT 1`, l.person, detect.URLKey(rawURL), d.Version)
		if err != nil || id != "" {
			return id, err
		}
	}
	if ids, _ := detect.TitlePage(rawURL); len(ids) > 0 {
		for name, value := range ids {
			id, err := find(`SELECT id::text FROM items WHERE person_id=$4 AND ids @> jsonb_build_object($1::text, $2::text) AND ($1<>'tmdb' OR kind=$3) AND ($5='' OR lower(version)=lower($5))
				ORDER BY version<>'', created_at LIMIT 1`, name, value, d.Kind, l.person, version)
			if err != nil || id != "" {
				return id, err
			}
		}
	}
	if named && d.Kind == detect.KindBook {
		id, err := find(`SELECT item_id::text FROM aliases WHERE person_id=$1 AND title_key=$2 AND season=0`, l.person, aliasKey(d.Kind, d.Title))
		if err != nil || id != "" {
			return id, err
		}
	}
	if named && (d.Kind == detect.KindAnime || d.Kind == detect.KindTV || d.Kind == detect.KindMovie) {
		key := detect.NormTitle(d.Title)
		if d.Season > 1 {
			// A show keeps all seasons in one item; an anime season is an item of its own.
			id, err := find(`SELECT item_id::text FROM aliases WHERE person_id=$1 AND title_key=$2 AND season=$3`, l.person, key, d.Season)
			if err != nil || id != "" {
				return id, err
			}
			id, err = find(`SELECT a.item_id::text FROM aliases a JOIN items i ON i.id=a.item_id WHERE a.person_id=$1 AND a.title_key=$2 AND a.season=0 AND i.kind='tv'`, l.person, key)
			if err != nil || id != "" {
				return id, err
			}
		} else {
			id, err := find(`SELECT item_id::text FROM aliases WHERE person_id=$1 AND title_key=$2 AND season=0 AND version=lower($3)`, l.person, key, d.Version)
			if err != nil || id != "" {
				return id, err
			}
		}
		if d.Episode > 0 {
			return "", nil
		}
	}
	return find(`SELECT l.item_id::text FROM links l JOIN items i ON i.id=l.item_id WHERE i.person_id=$1 AND l.url_key=$2 AND ($3='' OR i.kind<>'movie') ORDER BY l.visited_at DESC LIMIT 1`, l.person, detect.URLKey(rawURL), version)
}

// ErrNotTracked means that an automatic report matched nothing and may not create an item.
var ErrNotTracked = errors.New("this page is not in the library")

// Capture records a page. The boolean reports whether a new item was made.
func (l *Library) Capture(ctx context.Context, c Capture) (*Item, bool, error) {
	u, err := fetch.ValidURL(c.Page.URL)
	if err != nil {
		return nil, false, InputError("Only http and https pages can be saved.")
	}
	c.Page.URL = detect.CleanURL(u.String())
	switch c.Mode {
	case ModeSave, ModeAuto, ModeWatched:
	default:
		return nil, false, InputError("Unknown capture mode.")
	}
	if c.Kind != "" && !validKind(c.Kind) {
		return nil, false, InputError("Unknown type.")
	}
	if c.Duration < 0 || c.Position < 0 || c.Duration > 7*24*3600 {
		c.Position, c.Duration = 0, 0
	}
	c.Position = min(c.Position, c.Duration)
	if c.Mode != ModeAuto {
		c.Age = 0
	}
	c.Age = min(max(c.Age, 0), maxAge)

	seen := detect.Detect(c.Page)
	d := seen
	if c.Title != "" {
		d.Title = c.Title
	}
	if c.Kind != "" {
		d.KindSure = d.KindSure && c.Kind == d.Kind || c.Kind != d.Kind
		d.Kind = c.Kind
		if d.Kind == detect.KindMovie && seen.Kind != detect.KindMovie {
			// Only now is it known that the end of the title can name a cut.
			d.Title, d.Version = detect.CutVersion(d.Title)
		}
	}
	if c.Version != "" {
		if d.Version, err = cleanVersion(c.Version); err != nil {
			return nil, false, err
		}
	}
	if d.Kind != detect.KindMovie {
		d.Version = ""
	}
	c.Episode = max(0, math.Round(c.Episode*10)/10)
	if c.Season < 0 || c.Season > 200 || c.Episode > 10000 {
		return nil, false, InputError("That season or episode number is out of range.")
	}

	l.addMu.Lock()
	defer l.addMu.Unlock()
	var id string
	created := false
	err = pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		at, err := l.locate(ctx, tx, c.Page.URL, d, c.ItemID, c.Title == "")
		if err != nil {
			return err
		}
		if at.item == nil && d.Version != "" && c.Version == "" && c.Mode == ModeAuto && !c.Create {
			// Nothing may be added, so another cut counts for the film that is here.
			d.Version = ""
			if at, err = l.locate(ctx, tx, c.Page.URL, d, c.ItemID, c.Title == ""); err != nil {
				return err
			}
		}
		if c.Version != "" && c.ItemID == "" && at.item != nil && at.item.Kind == detect.KindMovie && !strings.EqualFold(at.item.Version, d.Version) {
			if at.item, err = l.otherVersion(ctx, tx, at.item, c.Page.URL, d.Version); err != nil {
				return err
			}
		}
		sure := c.Mode == ModeWatched || at.taught // the person vouches for the number
		// Browsers send back the numbers they were shown. Only other ones mean something.
		id = idOf(at.item)
		if c.Corrected || !same(c.Season, seen.Season, at.season) || !same(c.Episode, seen.Episode, at.episode) {
			sure = true
			if c.ItemID != "" {
				id = c.ItemID // the person said which one it is, however long that is
			}
			if c.Episode > 0 || c.Corrected {
				d.Episode, d.Special = c.Episode, c.Special && c.Episode > 0
			}
			if c.Season > 0 || c.Corrected {
				d.Season = c.Season
			}
			if d.Season > 0 {
				d.Special = false
			}
			if c.ItemID == "" && d.Season > 0 && d.Season != at.season {
				if id, err = l.resolve(ctx, tx, c.Page.URL, d); err != nil {
					return err
				}
			}
		} else {
			d.Season, d.Episode = at.season, at.episode
			for _, p := range at.passed {
				if err := l.finishPassed(ctx, tx, p); err != nil {
					return err
				}
			}
			if at.sequel != "" {
				if id, created, err = l.addSequel(ctx, tx, at.item, at.sequel); err != nil {
					return err
				}
			}
			if at.ask {
				if err := askForSequel(ctx, tx, id); err != nil {
					return err
				}
			}
		}
		if id == "" {
			// Without a real name there is nothing worth adding on its own.
			if c.Mode == ModeAuto && (!c.Create || d.Title == "" || d.Title == d.Site) {
				return ErrNotTracked
			}
			if id, err = l.create(ctx, tx, c.Page.URL, d); err != nil {
				return err
			}
			created = true
		}
		it, err := l.getItem(ctx, tx, id, true)
		if err != nil {
			return err
		}
		// The extension reports from every site, and pages about a title often show its trailer. Specials are often short, too.
		if c.Mode == ModeAuto && !created && !d.Special && !extra(1, d.Episode) && tooShort(it, c.Duration) {
			return ErrNotTracked
		}
		// A bookmark that turns out to be a film or show gets looked up.
		if it.Kind == detect.KindLink && d.Kind != detect.KindLink {
			if err := l.clearMatch(ctx, tx, it, d.Kind); err != nil {
				return err
			}
			it.KindSure = d.KindSure
		}
		if err := teach(ctx, tx, it, seen, d); err != nil {
			return err
		}
		if (c.Corrected || c.Title != "" || c.ItemID != "") && plain(seen) && it.Episodic() && d.Episode > 0 && !extra(max(d.Season, 1), d.Episode) && !d.Special && !extra(1, seen.Episode) {
			// Compared with what the page alone leads to, which the names learnt above are part of.
			alone, err := l.locate(ctx, tx, c.Page.URL, seen, "", true)
			if err != nil {
				return err
			}
			if idOf(alone.item) != it.ID || alone.sequel != "" || alone.episode != d.Episode || (it.Kind == detect.KindTV && max(alone.season, 1) != max(d.Season, 1)) {
				if err := l.learn(ctx, tx, seen, it, d.Season, d.Episode); err != nil {
					return err
				}
			}
		}
		if err := l.apply(ctx, tx, it, d, c, created, sure); err != nil {
			return err
		}
		return save(ctx, tx, it)
	})
	if err != nil {
		return nil, false, err
	}
	it, err := l.Get(ctx, id)
	if err != nil {
		return nil, false, err
	}
	l.notify(id)
	l.wakeAll()
	return it, created, nil
}

// otherVersion finds the cut that the person named for a page which leads to another one until now.
// It returns nil when that cut is not in the library.
func (l *Library) otherVersion(ctx context.Context, tx pgx.Tx, it *Item, rawURL, version string) (*Item, error) {
	if _, err := tx.Exec(ctx, `DELETE FROM links WHERE item_id=$1 AND url_key=$2`, it.ID, detect.URLKey(rawURL)); err != nil {
		return nil, err
	}
	found, err := l.queryItems(ctx, tx, `AND i.kind='movie' AND lower(i.version)=lower($1) AND ((i.provider<>'' AND i.provider=$2 AND i.provider_id=$3) OR
		EXISTS (SELECT 1 FROM aliases a JOIN aliases b ON b.person_id=a.person_id AND b.title_key=a.title_key WHERE a.item_id=i.id AND b.item_id=$4)) LIMIT 1`,
		version, it.Provider, it.ProviderID, it.ID)
	if err != nil || len(found) == 0 {
		return nil, err
	}
	return found[0], nil
}

func (l *Library) create(ctx context.Context, tx pgx.Tx, page string, d detect.Detection) (string, error) {
	title := d.Title
	if title == "" {
		title = d.Site
	}
	ids, _ := detect.TitlePage(page)
	if ids == nil {
		ids = map[string]string{}
	}
	var id string
	err := tx.QueryRow(ctx, `INSERT INTO items (person_id, kind, kind_sure, title, description, cover_source, art_due_at, season_hint, ids, version)
		VALUES ($8,$1,$2,$3,$4,$5, CASE WHEN $5='' THEN NULL ELSE now() END, $6, $7, $9) RETURNING id::text`,
		d.Kind, d.KindSure, title, d.Description, d.Image, d.Season, ids, l.person, d.Version).Scan(&id)
	return id, err
}

// teach remembers the names a site uses for an item.
func teach(ctx context.Context, tx pgx.Tx, it *Item, names ...detect.Detection) error {
	for _, d := range names {
		if d.Title == "" || d.Title == d.Site || d.Kind == detect.KindVideo || d.Kind == detect.KindLink {
			continue
		}
		if it.Kind == detect.KindMovie && !strings.EqualFold(d.Version, it.Version) {
			// The name belongs to another cut, which may not be in the library yet.
			continue
		}
		if err := addAlias(ctx, tx, it, d.Title, d.Season, d.Version); err != nil {
			return err
		}
	}
	return nil
}

// aliasKey is how a name is remembered. Books are kept apart from films and shows of the same name.
func aliasKey(kind, title string) string {
	key := detect.NormTitle(title)
	if kind == detect.KindBook && key != "" {
		return "book:" + key
	}
	return key
}

func addAlias(ctx context.Context, tx pgx.Tx, it *Item, title string, season int, version string) error {
	key := aliasKey(it.Kind, title)
	if key == "" {
		return nil
	}
	if season <= 1 || (it.Kind == detect.KindTV && it.KindSure) {
		season = 0
	}
	_, err := tx.Exec(ctx, `INSERT INTO aliases (person_id, title_key, season, item_id, version) SELECT person_id, $1, $2, id, lower($4) FROM items WHERE id=$3 ON CONFLICT DO NOTHING`, key, season, it.ID, version)
	return err
}

// inList reports whether progress may move to an episode that a page shows. A misread number
// that the show doesn't have would finish it. Lists of running shows can be behind, so there
// the episode after the last known one counts as well.
func inList(ctx context.Context, tx pgx.Tx, it *Item, season, episode int) (bool, error) {
	running := it.AirStatus != meta.Ended && it.AirStatus != ""
	var known int
	var listed, before bool
	if err := tx.QueryRow(ctx, `SELECT count(*), coalesce(bool_or(season=$2 AND number=$3), false), coalesce(bool_or(season=$2 AND number=$3-1), false)
		FROM episodes WHERE item_id=$1 AND season>0`, it.ID, season, episode).Scan(&known, &listed, &before); err != nil {
		return false, err
	}
	if known == 0 {
		// Only the number of episodes is known, if anything.
		last := it.TotalEpisodes
		if running && it.AiredCount > 0 {
			last = it.AiredCount
		}
		listed, before = last == 0 || episode <= last, episode-1 <= last
	}
	if listed || !running {
		return listed, nil
	}
	if episode == 1 {
		return season == it.ProgressSeason+1, nil
	}
	return before || (season == it.ProgressSeason && episode-1 <= it.ProgressEpisode+1), nil
}

// apply moves an item's progress according to a capture. sure means that the person vouches for the episode number.
func (l *Library) apply(ctx context.Context, tx pgx.Tx, it *Item, d detect.Detection, c Capture, created, sure bool) error {
	now := time.Now().Add(-time.Duration(c.Age) * time.Second)
	// Something was watched after this, so it only adds to what is known and takes nothing back.
	late := c.Age > 0 && it.LastWatchedAt != nil && it.LastWatchedAt.After(now)
	finished := c.Mode == ModeWatched || nearlyDone(c.Position, c.Duration)
	played := c.Mode == ModeWatched || c.Position > 0
	season, episode := 0, 0.0
	if it.Episodic() && d.Episode > 0 {
		episode = d.Episode
		season = max(d.Season, 1)
		if it.Kind == detect.KindAnime {
			season = 1
		}
		if d.Special {
			season = 0
		}
	}
	aside := extra(season, episode)
	whole := int(episode)

	// Saving an old tab must not pull a later episode back.
	stale := late || (c.Mode == ModeSave && it.CurrentEpisode > 0 && after(it.CurrentSeason, it.CurrentEpisode, season, episode))
	if _, err := tx.Exec(ctx, `INSERT INTO links (item_id, site, url, url_key, page_title, season, episode, said, visited_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$10,$11)
		ON CONFLICT (item_id, site) DO UPDATE SET url=excluded.url, url_key=excluded.url_key, page_title=excluded.page_title,
			season=excluded.season, episode=excluded.episode, visited_at=excluded.visited_at,
			said=excluded.said OR (links.said AND links.url_key=excluded.url_key)
		WHERE NOT $9 AND (NOT $8 OR (excluded.season, excluded.episode) >= (links.season, links.episode))`,
		it.ID, d.Site, c.Page.URL, detect.URLKey(c.Page.URL), c.Page.Title, season, episode, c.Mode == ModeSave, aside || late, c.Version != "" || c.ItemID != "", now); err != nil {
		return err
	}
	ended := false
	if played {
		var err error
		if ended, err = record(ctx, tx, it, season, episode, d.Site, c, finished, now); err != nil {
			return err
		}
	}

	if late && it.RoundSince != nil && now.Before(*it.RoundSince) {
		return nil // it belongs to an earlier round, whose history has it now
	}
	moves := true // whether progress may follow
	if whole > 0 && season > 0 && !sure {
		var err error
		if moves, err = inList(ctx, tx, it, season, whole); err != nil {
			return err
		}
	}

	switch {
	case aside:
		// Being on 12.5 means that 1 to 12 are behind you. A special says nothing about the seasons.
		if moves && season > 0 && after(season, whole, it.ProgressSeason, it.ProgressEpisode) {
			it.ProgressSeason, it.ProgressEpisode = season, whole
		}
		switch samePlace := it.CurrentSeason == season && it.CurrentEpisode == episode; {
		case finished && samePlace && !late:
			it.CurrentSeason, it.CurrentEpisode, it.PositionSeconds, it.DurationSeconds = 0, 0, 0, 0
		case !finished && !stale && (played || !samePlace):
			it.CurrentSeason, it.CurrentEpisode, it.PositionSeconds, it.DurationSeconds = season, episode, c.Position, c.Duration
		}
		if it.Status != Completed && !late {
			it.Status = Watching
		}
	case episode > 0:
		// Being on episode 7 means that 1 to 6 are behind you.
		if moves && after(season, whole-1, it.ProgressSeason, it.ProgressEpisode) {
			it.ProgressSeason, it.ProgressEpisode = season, whole-1
		}
		if moves && finished && after(season, whole, it.ProgressSeason, it.ProgressEpisode) {
			it.ProgressSeason, it.ProgressEpisode = season, whole
		}
		if !stale {
			samePlace := it.CurrentSeason == season && it.CurrentEpisode == episode
			it.CurrentSeason, it.CurrentEpisode = season, episode
			if played || !samePlace {
				it.PositionSeconds, it.DurationSeconds = c.Position, c.Duration
			}
		}
		if it.Status != Completed && !late {
			it.Status = Watching
		}
	case it.Episodic():
		// The page doesn't tell which episode this is, but the position still helps.
		if played && !late && it.CurrentEpisode == 0 {
			it.PositionSeconds, it.DurationSeconds = c.Position, c.Duration
		}
	default:
		if played && !late {
			it.PositionSeconds, it.DurationSeconds = c.Position, c.Duration
		}
		switch {
		case finished:
			if it.Status != Completed {
				it.Status, it.CompletedAt = Completed, &now
				it.endRound()
			} else if ended && (it.CompletedAt == nil || now.Sub(*it.CompletedAt) > sitting) {
				it.Rewatches++
				it.CompletedAt = &now
			}
			if !late {
				it.PositionSeconds, it.DurationSeconds = 0, 0
			}
		case played && !late && it.Status != Completed:
			it.Status = Watching
		}
	}
	if !late && (played || (created && episode > 0)) {
		it.LastWatchedAt = &now
	}
	if c.Status != "" {
		return l.setStatus(ctx, tx, it, c.Status)
	}
	return l.settleCompletion(ctx, tx, it, false)
}

// Address is a page to save, with what a browser knows about it.
type Address struct {
	URL      string `json:"url"`
	Title    string `json:"title"`
	Status   string `json:"status"`
	Position int    `json:"position"`
	Duration int    `json:"duration"`
}

// AddURL saves an address, reading the page for its title and artwork. A title
// that a browser saw wins, because many sites show servers something else.
func (l *Library) AddURL(ctx context.Context, a Address) (*Item, bool, error) {
	if _, err := fetch.ValidURL(a.URL); err != nil {
		return nil, false, InputError("Enter a full address that starts with http:// or https://.")
	}
	p := l.readPage(ctx, a.URL)
	if title := strings.TrimSpace(a.Title); title != "" {
		p.Title, p.OGTitle, p.Heading = title, "", ""
	}
	return l.Capture(ctx, Capture{Page: p, Mode: ModeSave, Status: a.Status, Position: a.Position, Duration: a.Duration})
}

// readPage downloads a page. Many sites refuse servers, so a failure still leaves the address to go by.
func (l *Library) readPage(ctx context.Context, raw string) detect.Page {
	if detect.YouTubeID(raw) != "" {
		return detect.Page{URL: raw, Title: "YouTube video"} // the worker asks YouTube for the real title
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	p, err := l.web.Page(ctx, raw)
	if err != nil {
		slog.Info("could not read page", "site", detect.Site(raw), "error", err)
	}
	return p
}

// Add puts a title from a provider search into the library.
func (l *Library) Add(ctx context.Context, provider, id, status string) (*Item, error) {
	res, err := l.meta.Get(ctx, provider, id)
	if err != nil {
		return nil, err
	}
	if status == "" {
		status = Planned
	}
	itemID, _, err := l.upsertResult(ctx, *res, func(tx pgx.Tx, it *Item, created bool) error {
		if !created {
			return nil
		}
		return l.setStatus(ctx, tx, it, status)
	})
	if err != nil {
		return nil, err
	}
	l.notify(itemID)
	l.wakeAll()
	return l.Get(ctx, itemID)
}
