package trackers

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"time"

	"keeptrack/internal/detect"
)

// ---- Trakt ----

type trakt struct{ *Set }

func traktHeader(app App) map[string]string {
	return map[string]string{"trakt-api-version": "2", "trakt-api-key": app.ClientID}
}

func (c trakt) renew(ctx context.Context, a *Account) error {
	var out tokenAnswer
	if _, err := c.do(ctx, request{service: Trakt, method: http.MethodPost, url: c.cfg.TraktAuthURL + "/oauth/token", header: traktHeader(a.App), json: map[string]string{
		"refresh_token": a.Tokens.Refresh, "client_id": a.App.ClientID, "client_secret": a.App.ClientSecret,
		"redirect_uri": "urn:ietf:wg:oauth:2.0:oob", "grant_type": "refresh_token"}}, &out); err != nil {
		return err
	}
	return a.renewed(ctx, out)
}

func (c trakt) call(ctx context.Context, a *Account, method, path string, body, out any) (http.Header, error) {
	return c.authorized(ctx, a, request{service: Trakt, method: method, url: c.cfg.TraktURL + path, header: traktHeader(a.App), json: body}, c.renew, out)
}

func (c trakt) who(ctx context.Context, a *Account) (string, error) {
	var out struct {
		User struct {
			Username string `json:"username"`
		} `json:"user"`
	}
	_, err := c.call(ctx, a, http.MethodGet, "/users/settings", nil, &out)
	return out.User.Username, err
}

type traktMedia struct {
	Title string `json:"title"`
	Year  int    `json:"year"`
	IDs   struct {
		Trakt flexID `json:"trakt"`
		IMDb  flexID `json:"imdb"`
		TMDB  flexID `json:"tmdb"`
		TVDB  flexID `json:"tvdb"`
	} `json:"ids"`
}

type traktRow struct {
	Rating        int         `json:"rating"`
	LastWatchedAt string      `json:"last_watched_at"`
	Movie         *traktMedia `json:"movie"`
	Show          *traktMedia `json:"show"`
	Seasons       []struct {
		Number   int `json:"number"`
		Episodes []struct {
			Number int `json:"number"`
		} `json:"episodes"`
	} `json:"seasons"`
}

// all reads every page of a list.
func (c trakt) all(ctx context.Context, a *Account, path string, q url.Values, limit int) ([]traktRow, error) {
	var out []traktRow
	for page := 1; ; page++ {
		var rows []traktRow
		q.Set("page", strconv.Itoa(page))
		q.Set("limit", strconv.Itoa(limit))
		h, err := c.call(ctx, a, http.MethodGet, path+"?"+q.Encode(), nil, &rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
		if len(rows) == 0 || page >= number(h.Get("X-Pagination-Page-Count")) {
			return out, nil
		}
	}
}

func (c trakt) Pull(ctx context.Context, a *Account, cursor string) ([]Entry, string, error) {
	var last struct {
		All string `json:"all"`
	}
	if _, err := c.call(ctx, a, http.MethodGet, "/sync/last_activities", nil, &last); err != nil {
		return nil, "", err
	}
	if last.All != "" && last.All == cursor {
		return nil, cursor, nil
	}
	entries := map[string]*Entry{}
	entry := func(r traktRow) *Entry {
		kind, m := detect.KindMovie, r.Movie
		if m == nil {
			kind, m = detect.KindTV, r.Show
		}
		if m == nil || m.IDs.Trakt == "" {
			return nil
		}
		key := kind + ":" + string(m.IDs.Trakt)
		e := entries[key]
		if e == nil {
			e = &Entry{Key: key, Kind: kind, Title: m.Title, Year: m.Year, IDs: map[string]string{}, State: State{Season: 1}}
			put(e.IDs, "imdb", string(m.IDs.IMDb))
			put(e.IDs, "tmdb", string(m.IDs.TMDB))
			put(e.IDs, "tvdb", string(m.IDs.TVDB))
			entries[key] = e
		}
		return e
	}
	for _, list := range []struct {
		path  string
		limit int
		use   func(*Entry, traktRow)
	}{
		{"/sync/watched/movies", 250, func(e *Entry, r traktRow) { e.Status, e.FinishedAt = Completed, day(r.LastWatchedAt) }},
		{"/sync/watched/shows", 100, func(e *Entry, r traktRow) {
			e.Status = Watching
			for _, s := range r.Seasons {
				for _, ep := range s.Episodes {
					if at := (State{Season: s.Number, Episode: ep.Number}); s.Number > 0 && at.Further(e.State) {
						e.Season, e.Episode = s.Number, ep.Number
					}
				}
			}
		}},
		{"/sync/watchlist/movies", 250, func(e *Entry, _ traktRow) {
			if e.Status == "" {
				e.Status = Planned
			}
		}},
		{"/sync/watchlist/shows", 250, func(e *Entry, _ traktRow) {
			if e.Status == "" {
				e.Status = Planned
			}
		}},
		{"/sync/ratings/movies", 250, func(e *Entry, r traktRow) {
			e.Rating = r.Rating
			if e.Status == "" {
				e.Status = Completed
			}
		}},
		{"/sync/ratings/shows", 250, func(e *Entry, r traktRow) {
			e.Rating = r.Rating
			if e.Status == "" {
				e.Status = Watching
			}
		}},
	} {
		q := url.Values{}
		if list.path == "/sync/watched/shows" {
			q.Set("extended", "progress")
		}
		rows, err := c.all(ctx, a, list.path, q, list.limit)
		if err != nil {
			return nil, "", err
		}
		for _, r := range rows {
			if e := entry(r); e != nil {
				list.use(e, r)
			}
		}
	}
	return ordered(entries), last.All, nil
}

func ordered(m map[string]*Entry) []Entry {
	out := make([]Entry, 0, len(m))
	for _, k := range slices.Sorted(maps.Keys(m)) {
		out = append(out, *m[k])
	}
	return out
}

func (trakt) GoesBack() bool { return false }

func (trakt) Key(kind string, ids map[string]string) (string, bool) {
	switch kind {
	case detect.KindMovie:
		return "", ids["imdb"] != "" || ids["tmdb"] != ""
	case detect.KindTV:
		return "", ids["imdb"] != "" || ids["tvdb"] != ""
	}
	return "", false
}

// remoteIDs writes ids the way Trakt and Simkl expect them: all numbers except IMDb's.
func remoteIDs(ids map[string]string, keys ...string) map[string]any {
	out := map[string]any{}
	for _, k := range keys {
		if v := ids[k]; v != "" {
			if n, err := strconv.Atoi(v); err == nil {
				out[k] = n
			} else {
				out[k] = v
			}
		}
	}
	return out
}

func seenAt(c Change) string {
	at := time.Now()
	if c.SeenAt != nil {
		at = *c.SeenAt
	}
	return at.UTC().Format(time.RFC3339)
}

// bySeason groups episodes the way both services want them.
func bySeason(list []Number, at string) []map[string]any {
	var out []map[string]any
	for _, n := range list {
		if len(out) == 0 || out[len(out)-1]["number"] != n.Season {
			out = append(out, map[string]any{"number": n.Season, "episodes": []map[string]any{}})
		}
		s := out[len(out)-1]
		s["episodes"] = append(s["episodes"].([]map[string]any), map[string]any{"number": n.Episode, "watched_at": at})
	}
	return out
}

func (c trakt) Push(ctx context.Context, a *Account, ch Change) (State, error) {
	list := "movies"
	if ch.Kind == detect.KindTV {
		list = "shows"
	}
	after := ch.Before
	send := func(path string, extra map[string]any) error {
		m := map[string]any{"ids": remoteIDs(ch.IDs, "imdb", "tmdb", "tvdb"), "title": ch.Title, "year": ch.Year}
		maps.Copy(m, extra)
		var out struct {
			NotFound map[string][]json.RawMessage `json:"not_found"`
		}
		if _, err := c.call(ctx, a, http.MethodPost, path, map[string]any{list: []any{m}}, &out); err != nil {
			return err
		}
		return missing(out.NotFound)
	}
	switch {
	case ch.Kind == detect.KindMovie && ch.Now.Status == Completed && ch.Before.Status != Completed:
		if err := send("/sync/history", map[string]any{"watched_at": seenAt(ch)}); err != nil {
			return after, err
		}
		after.Status = Completed
	case ch.Kind == detect.KindTV && len(ch.Episodes) > 0:
		if err := send("/sync/history", map[string]any{"seasons": bySeason(ch.Episodes, seenAt(ch))}); err != nil {
			return after, err
		}
		after.Status, after.Season, after.Episode = Watching, ch.Now.Season, ch.Now.Episode
	case ch.Now.Status == Planned && ch.Before.Status == "":
		if err := send("/sync/watchlist", nil); err != nil {
			return after, err
		}
		after.Status = Planned
	}
	if ch.Now.Rating != ch.Before.Rating {
		path, extra := "/sync/ratings", map[string]any{"rating": ch.Now.Rating}
		if ch.Now.Rating == 0 {
			path, extra = "/sync/ratings/remove", nil
		}
		if err := send(path, extra); err != nil {
			return after, err
		}
		after.Rating = ch.Now.Rating
	}
	return after, nil
}

// ErrUnknownTitle means that the service has no such title.
var ErrUnknownTitle = errors.New("the service does not know this title")

func missing(lists map[string][]json.RawMessage) error {
	for _, l := range lists {
		if len(l) > 0 {
			return ErrUnknownTitle
		}
	}
	return nil
}

// ---- Simkl ----

type simkl struct{ *Set }

func (s *Set) simklURL(app App, path string, q url.Values) string {
	if q == nil {
		q = url.Values{}
	}
	q.Set("client_id", app.ClientID)
	q.Set("app-name", "keeptrack")
	q.Set("app-version", s.cfg.Version)
	return s.cfg.SimklURL + path + "?" + q.Encode()
}

func (c simkl) renew(ctx context.Context, a *Account) error {
	form := url.Values{"grant_type": {"refresh_token"}, "client_id": {a.App.ClientID}, "refresh_token": {a.Tokens.Refresh}}
	if a.App.ClientSecret != "" {
		form.Set("client_secret", a.App.ClientSecret)
	}
	var out tokenAnswer
	if _, err := c.do(ctx, request{service: Simkl, method: http.MethodPost, url: c.simklURL(a.App, "/oauth2/token", nil), form: form}, &out); err != nil {
		return err
	}
	return a.renewed(ctx, out)
}

func (c simkl) call(ctx context.Context, a *Account, method, path string, q url.Values, body, out any) error {
	_, err := c.authorized(ctx, a, request{service: Simkl, method: method, url: c.simklURL(a.App, path, q), json: body}, c.renew, out)
	return err
}

// who checks the login. The account name needs a permission that KeepTrack does not ask for.
func (c simkl) who(ctx context.Context, a *Account) (string, error) {
	return "", c.call(ctx, a, http.MethodGet, "/sync/activities", nil, nil, nil)
}

var simklToLocal = map[string]string{"watching": Watching, "plantowatch": Planned, "hold": Paused, "completed": Completed, "dropped": Dropped, "notinteresting": Dropped}
var localToSimkl = map[string]string{Watching: "watching", Planned: "plantowatch", Paused: "hold", Completed: "completed", Dropped: "dropped"}

type simklMedia struct {
	Title string `json:"title"`
	Year  int    `json:"year"`
	IDs   struct {
		Simkl   flexID `json:"simkl"`
		IMDb    flexID `json:"imdb"`
		TMDB    flexID `json:"tmdb"`
		TVDB    flexID `json:"tvdb"`
		MAL     flexID `json:"mal"`
		AniList flexID `json:"anilist"`
	} `json:"ids"`
}

type simklRow struct {
	Status       string      `json:"status"`
	Rating       int         `json:"user_rating"`
	LastWatched  string      `json:"last_watched"`
	WatchedCount int         `json:"watched_episodes_count"`
	TotalCount   int         `json:"total_episodes_count"`
	WatchedAt    string      `json:"last_watched_at"`
	Show         *simklMedia `json:"show"`
	Movie        *simklMedia `json:"movie"`
	Anime        *simklMedia `json:"anime"`
}

var reSimklEpisode = regexp.MustCompile(`^(?:S(\d+))?E(\d+)$`)

func (c simkl) Pull(ctx context.Context, a *Account, cursor string) ([]Entry, string, error) {
	var last struct {
		All string `json:"all"`
	}
	if err := c.call(ctx, a, http.MethodGet, "/sync/activities", nil, nil, &last); err != nil {
		return nil, "", err
	}
	if last.All != "" && last.All == cursor {
		return nil, cursor, nil
	}
	q := url.Values{}
	if cursor != "" {
		q.Set("date_from", cursor)
	}
	var lists struct {
		Shows, Anime, Movies []simklRow
	}
	if err := c.call(ctx, a, http.MethodGet, "/sync/all-items", q, nil, &lists); err != nil {
		return nil, "", err
	}
	var out []Entry
	add := func(kind string, rows []simklRow) {
		for _, r := range rows {
			m := r.Movie
			if m == nil {
				m = r.Show
			}
			if m == nil {
				m = r.Anime
			}
			if m == nil || m.IDs.Simkl == "" {
				continue
			}
			e := Entry{Key: string(m.IDs.Simkl), Kind: kind, Title: m.Title, Year: m.Year, IDs: map[string]string{}, Total: r.TotalCount,
				State: State{Status: known(simklToLocal[r.Status]), Season: 1, Rating: r.Rating}}
			if e.Status == Completed {
				e.FinishedAt = day(r.WatchedAt)
			}
			if kind == detect.KindAnime {
				// Seasons share their ids on the TV databases, so only the anime databases tell them apart.
				put(e.IDs, "mal", string(m.IDs.MAL))
				put(e.IDs, "anilist", string(m.IDs.AniList))
				e.Episode = r.WatchedCount
			} else {
				put(e.IDs, "imdb", string(m.IDs.IMDb))
				put(e.IDs, "tmdb", string(m.IDs.TMDB))
				put(e.IDs, "tvdb", string(m.IDs.TVDB))
			}
			if ep := reSimklEpisode.FindStringSubmatch(r.LastWatched); ep != nil && kind != detect.KindMovie {
				special := ep[1] != "" && number(ep[1]) == 0
				if at := (State{Season: max(number(ep[1]), 1), Episode: number(ep[2])}); !special && at.Further(e.State) {
					e.Season, e.Episode = at.Season, at.Episode
				}
			}
			out = append(out, e)
		}
	}
	add(detect.KindTV, lists.Shows)
	add(detect.KindAnime, lists.Anime)
	add(detect.KindMovie, lists.Movies)
	return out, last.All, nil
}

func (simkl) GoesBack() bool { return false }

func (simkl) Key(kind string, ids map[string]string) (string, bool) {
	if kind == detect.KindAnime {
		return "", ids["mal"] != "" || ids["anilist"] != ""
	}
	return trakt{}.Key(kind, ids)
}

func (c simkl) Push(ctx context.Context, a *Account, ch Change) (State, error) {
	list, keys := "shows", []string{"imdb", "tmdb", "tvdb"}
	switch ch.Kind {
	case detect.KindMovie:
		list = "movies"
	case detect.KindAnime:
		keys = []string{"mal", "anilist"}
	}
	if ch.Now.Rewatching {
		// Simkl keeps one round, and "watching" would take the title off the list of finished ones.
		ch.Now.Status, ch.Episodes = ch.Before.Status, nil
	}
	after := ch.Before
	send := func(path string, extra map[string]any) (string, error) {
		m := map[string]any{"ids": remoteIDs(ch.IDs, keys...), "title": ch.Title}
		if ch.Year > 0 {
			m["year"] = ch.Year
		}
		maps.Copy(m, extra)
		var out struct {
			Added    json.RawMessage              `json:"added"`
			NotFound map[string][]json.RawMessage `json:"not_found"`
		}
		if err := c.call(ctx, a, http.MethodPost, path, nil, map[string]any{list: []any{m}}, &out); err != nil {
			return "", err
		}
		// add-to-list answers with the status it settled on, which can differ from the one sent.
		var added map[string][]struct {
			To string `json:"to"`
		}
		if json.Unmarshal(out.Added, &added) == nil && len(added[list]) == 1 {
			return simklToLocal[added[list][0].To], missing(out.NotFound)
		}
		return "", missing(out.NotFound)
	}
	at := seenAt(ch)
	if len(ch.Episodes) > 0 {
		extra := map[string]any{}
		if ch.Kind == detect.KindAnime {
			extra["episodes"] = bySeason(ch.Episodes, at)[0]["episodes"]
		} else {
			extra["seasons"] = bySeason(ch.Episodes, at)
		}
		if _, err := send("/sync/history", extra); err != nil {
			return after, err
		}
		after.Status, after.Season, after.Episode = Watching, ch.Now.Season, ch.Now.Episode
	}
	// Films are planned, seen or dropped there, and nothing in between.
	if ch.Now.Status != after.Status && (ch.Kind != detect.KindMovie || (ch.Now.Status != Watching && ch.Now.Status != Paused)) {
		extra := map[string]any{"to": localToSimkl[ch.Now.Status]}
		if ch.Now.Status == Completed {
			extra["watched_at"] = at
		}
		set, err := send("/sync/add-to-list", extra)
		if err != nil {
			return after, err
		}
		after.Status = ch.Now.Status
		if set != "" {
			after.Status = set
		}
	}
	if ch.Now.Rating != ch.Before.Rating {
		path, extra := "/sync/ratings", map[string]any{"rating": ch.Now.Rating}
		if ch.Now.Rating == 0 {
			path, extra = "/sync/ratings/remove", nil
		}
		if _, err := send(path, extra); err != nil {
			return after, err
		}
		after.Rating = ch.Now.Rating
	}
	return after, nil
}
