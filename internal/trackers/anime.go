package trackers

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"keeptrack/internal/detect"
	"keeptrack/internal/meta"
)

// ---- AniList ----

type aniList struct{ *Set }

func (c aniList) as(ctx context.Context, a *Account, query string, vars map[string]any, out any) error {
	err := c.meta.AniListAs(ctx, a.Tokens.Access, query, vars, out)
	if errors.Is(err, meta.ErrUnauthorized) {
		return ErrExpired // AniList has no refresh tokens
	}
	return err
}

func (c aniList) who(ctx context.Context, a *Account) (string, error) {
	var out struct{ Viewer struct{ Name string } }
	err := c.as(ctx, a, `query{Viewer{name}}`, nil, &out)
	return out.Viewer.Name, err
}

var aniToLocal = map[string]string{"CURRENT": Watching, "REPEATING": Watching, "PLANNING": Planned, "COMPLETED": Completed, "PAUSED": Paused, "DROPPED": Dropped}
var localToAni = map[string]string{Watching: "CURRENT", Planned: "PLANNING", Completed: "COMPLETED", Paused: "PAUSED", Dropped: "DROPPED"}

// AniListEntries reads a list by user name. An empty token shows what is public.
func (s *Set) AniListEntries(ctx context.Context, token, user string) ([]Entry, error) {
	list, err := s.meta.AniListProfile(ctx, token, user)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(list))
	for _, e := range list {
		out = append(out, Entry{Key: e.Media.ID, Kind: detect.KindAnime, IDs: e.Media.IDs, Title: e.Media.Title, Year: e.Media.Year, Total: e.Media.TotalEpisodes, Notes: e.Notes, Media: &e.Media, FinishedAt: e.FinishedAt,
			State: aniState(e.Status, e.Progress, e.Repeat, e.Score)})
	}
	return out, nil
}

func aniState(status string, progress, repeat int, score float64) State {
	return State{Status: known(aniToLocal[status]), Season: 1, Episode: progress, Rating: int(math.Round(score)), Rewatches: repeat, Rewatching: status == "REPEATING"}
}

func known(status string) string {
	if status == "" {
		return Planned
	}
	return status
}

func (c aniList) Pull(ctx context.Context, a *Account, _ string) ([]Entry, string, error) {
	entries, err := c.AniListEntries(ctx, a.Tokens.Access, a.Name)
	if errors.Is(err, meta.ErrUnauthorized) {
		err = ErrExpired
	}
	return entries, "", err
}

func (aniList) GoesBack() bool { return true }

func (aniList) Key(kind string, ids map[string]string) (string, bool) {
	return ids["anilist"], kind == detect.KindAnime && ids["anilist"] != ""
}

func (c aniList) Push(ctx context.Context, a *Account, ch Change) (State, error) {
	vars := map[string]any{"id": number(ch.IDs["anilist"]), "status": localToAni[ch.Now.Status], "progress": ch.Now.Episode}
	decl, args := "$id:Int,$status:MediaListStatus,$progress:Int", "mediaId:$id,status:$status,progress:$progress"
	if ch.Now.Rewatching && ch.Now.Status == Watching {
		vars["status"] = "REPEATING"
	}
	if ch.Now.Rewatches != ch.Before.Rewatches {
		vars["repeat"] = ch.Now.Rewatches
		decl, args = decl+",$repeat:Int", args+",repeat:$repeat"
	}
	if ch.Now.Rating != ch.Before.Rating {
		vars["score"] = ch.Now.Rating * 10
		decl, args = decl+",$score:Int", args+",scoreRaw:$score"
	}
	var out struct {
		SaveMediaListEntry struct {
			Status   string
			Progress int
			Repeat   int
			Score    float64
		}
	}
	if err := c.as(ctx, a, `mutation(`+decl+`){SaveMediaListEntry(`+args+`){status progress repeat score(format:POINT_10_DECIMAL)}}`, vars, &out); err != nil {
		return State{}, err
	}
	e := out.SaveMediaListEntry
	return aniState(e.Status, e.Progress, e.Repeat, e.Score), nil
}

// ---- MyAnimeList ----

type myAnimeList struct{ *Set }

func (c myAnimeList) renew(ctx context.Context, a *Account) error {
	form := url.Values{"client_id": {a.App.ClientID}, "grant_type": {"refresh_token"}, "refresh_token": {a.Tokens.Refresh}}
	if a.App.ClientSecret != "" {
		form.Set("client_secret", a.App.ClientSecret)
	}
	var out tokenAnswer
	if _, err := c.do(ctx, request{service: MyAnimeList, method: http.MethodPost, url: c.cfg.MALAuthURL + "/v1/oauth2/token", form: form}, &out); err != nil {
		return err
	}
	return a.renewed(ctx, out)
}

func (c myAnimeList) call(ctx context.Context, a *Account, method, path string, form url.Values, out any) error {
	_, err := c.authorized(ctx, a, request{service: MyAnimeList, method: method, url: c.cfg.MALURL + "/v2" + path, form: form}, c.renew, out)
	return err
}

func (c myAnimeList) who(ctx context.Context, a *Account) (string, error) {
	var out struct {
		Name string `json:"name"`
	}
	err := c.call(ctx, a, http.MethodGet, "/users/@me", nil, &out)
	return out.Name, err
}

type malStatus struct {
	Status     string `json:"status"`
	Score      int    `json:"score"`
	Watched    int    `json:"num_episodes_watched"`
	Rewatching bool   `json:"is_rewatching"`
	Rewatched  int    `json:"num_times_rewatched"`
	FinishDate string `json:"finish_date"`
}

func (m malStatus) state() State {
	st := State{Status: MALStatus(m.Status), Season: 1, Episode: m.Watched, Rating: m.Score, Rewatches: m.Rewatched, Rewatching: m.Rewatching}
	if m.Rewatching {
		st.Status = Watching
	}
	return st
}

// MALStatus translates the words and numbers of MyAnimeList's interface and files.
func MALStatus(s string) string {
	switch s {
	case "watching", "Watching", "1":
		return Watching
	case "completed", "Completed", "2":
		return Completed
	case "on_hold", "On-Hold", "On Hold", "on-hold", "3":
		return Paused
	case "dropped", "Dropped", "4":
		return Dropped
	}
	return Planned
}

var localToMAL = map[string]string{Watching: "watching", Planned: "plan_to_watch", Completed: "completed", Paused: "on_hold", Dropped: "dropped"}

func (c myAnimeList) Pull(ctx context.Context, a *Account, _ string) ([]Entry, string, error) {
	const page = 500
	var out []Entry
	for offset := 0; ; offset += page {
		var in struct {
			Data []struct {
				Node struct {
					ID       int    `json:"id"`
					Title    string `json:"title"`
					Episodes int    `json:"num_episodes"`
					Start    struct {
						Year int `json:"year"`
					} `json:"start_season"`
				} `json:"node"`
				Status malStatus `json:"list_status"`
			} `json:"data"`
			Paging struct {
				Next string `json:"next"`
			} `json:"paging"`
		}
		q := url.Values{"fields": {"list_status{num_times_rewatched},num_episodes,start_season"}, "limit": {strconv.Itoa(page)}, "offset": {strconv.Itoa(offset)}, "nsfw": {"true"}}
		if err := c.call(ctx, a, http.MethodGet, "/users/@me/animelist?"+q.Encode(), nil, &in); err != nil {
			return nil, "", err
		}
		for _, d := range in.Data {
			id := strconv.Itoa(d.Node.ID)
			out = append(out, Entry{Key: id, Kind: detect.KindAnime, IDs: map[string]string{"mal": id}, Title: d.Node.Title, Year: d.Node.Start.Year, Total: d.Node.Episodes,
				State: d.Status.state(), FinishedAt: day(d.Status.FinishDate)})
		}
		if in.Paging.Next == "" || len(in.Data) == 0 {
			return out, "", nil
		}
	}
}

func (myAnimeList) GoesBack() bool { return true }

func (myAnimeList) Key(kind string, ids map[string]string) (string, bool) {
	return ids["mal"], kind == detect.KindAnime && ids["mal"] != ""
}

func (c myAnimeList) Push(ctx context.Context, a *Account, ch Change) (State, error) {
	form := url.Values{"status": {localToMAL[ch.Now.Status]}, "num_watched_episodes": {strconv.Itoa(ch.Now.Episode)}}
	again := ch.Now.Rewatching && ch.Now.Status == Watching
	if again {
		form.Set("status", localToMAL[Completed]) // that is how a title that is watched again is kept there
	}
	if again || ch.Before.Rewatching {
		form.Set("is_rewatching", strconv.FormatBool(again))
	}
	if ch.Now.Rewatches != ch.Before.Rewatches {
		form.Set("num_times_rewatched", strconv.Itoa(ch.Now.Rewatches))
	}
	if ch.Now.Rating != ch.Before.Rating {
		form.Set("score", strconv.Itoa(ch.Now.Rating))
	}
	var out malStatus
	err := c.call(ctx, a, http.MethodPatch, "/anime/"+url.PathEscape(ch.IDs["mal"])+"/my_list_status", form, &out)
	return out.state(), err
}

// day reads the date formats that services use.
func day(s string) *time.Time {
	for _, layout := range []string{time.DateOnly, "2006/01/02", time.RFC3339, time.RFC1123Z, "Mon, 2 Jan 2006 15:04:05 -0700", "2006/1/2", "02.01.2006"} {
		if t, err := time.Parse(layout, s); err == nil && t.Year() > 1900 {
			return &t
		}
	}
	return nil
}

// Day reads a date from a file, or returns nil.
func Day(s string) *time.Time { return day(s) }
