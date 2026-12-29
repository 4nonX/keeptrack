package fakes

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"keeptrack/internal/trackers"
)

// Listed is a title on one of the fake accounts.
type Listed struct {
	Status   string
	Progress int
	Rating   int
	// Repeat and Again are how AniList and MyAnimeList keep what is watched again.
	Repeat int
	Again  bool
	Kind   string // "movies" or "shows", on Trakt and Simkl
	Seen   map[[2]int]int
	Title  string
	Year   int
	IDs    map[string]any
}

// Accounts are the lists that a person has on the fake services.
type Accounts struct {
	Mu sync.Mutex
	// Each is keyed by the service's own number for a title.
	AniList, MAL, Trakt, Simkl map[int]*Listed
	// Version changes with every write, as the services' "last activity" does.
	Version int
	// Writes counts requests that changed something, by service.
	Writes map[string]int
	// Refreshes counts renewed logins.
	Refreshes int
	// Expire makes the services refuse the current access tokens once.
	Expire bool
	access int
	polls  map[string]int
}

func (a *Accounts) token() string { return "access-" + strconv.Itoa(a.access) }

func newAccounts() *Accounts {
	return &Accounts{
		AniList: map[int]*Listed{}, MAL: map[int]*Listed{}, Trakt: map[int]*Listed{}, Simkl: map[int]*Listed{},
		Version: 1, Writes: map[string]int{}, polls: map[string]int{},
	}
}

// Trackers points the clients of the connected services at the fakes.
func (s *Services) Trackers() trackers.Config { return trackers.DefaultConfig().At(s.URL) }

func answer(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if v != nil {
		json.NewEncoder(w).Encode(v)
	}
}

func isForm(r *http.Request) bool {
	return r.Header.Get("Content-Type") == "application/x-www-form-urlencoded"
}

func isJSON(r *http.Request) bool { return r.Header.Get("Content-Type") == "application/json" }

// guarded refuses requests without the current token.
func (s *Services) guarded(check func(*http.Request) bool, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		a := s.Accounts
		a.Mu.Lock()
		defer a.Mu.Unlock()
		if a.Expire {
			a.Expire = false
			a.access++
		}
		if r.Header.Get("Authorization") != "Bearer "+a.token() || !check(r) {
			answer(w, http.StatusUnauthorized, object{"error": "invalid_token"})
			return
		}
		h(w, r)
	}
}

// grant hands out tokens. Each refresh token works once.
func (s *Services) grant(w http.ResponseWriter, refresh string, first bool) {
	a := s.Accounts
	if !first {
		if refresh != "refresh-"+strconv.Itoa(a.access) && refresh != "refresh-"+strconv.Itoa(a.access-1) {
			answer(w, http.StatusBadRequest, object{"error": "invalid_grant"})
			return
		}
		a.Refreshes++
	}
	answer(w, http.StatusOK, object{"token_type": "Bearer", "expires_in": 604800, "access_token": a.token(), "refresh_token": "refresh-" + strconv.Itoa(a.access)})
}

func (s *Services) trackerRoutes(mux *http.ServeMux) {
	a := s.Accounts
	locked := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			a.Mu.Lock()
			defer a.Mu.Unlock()
			h(w, r)
		}
	}
	always := func(*http.Request) bool { return true }

	// AniList's approval page, which ends with a token to copy.
	mux.HandleFunc("GET /anilist-site/api/v2/oauth/authorize", locked(func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("response_type") != "token" || r.FormValue("client_id") == "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, a.token())
	}))

	// MyAnimeList.
	mux.HandleFunc("GET /mal-site/v1/oauth2/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("client_id") != "mal-client" || !strings.HasSuffix(q.Get("redirect_uri"), "/connect/myanimelist") || strings.Contains(q.Get("redirect_uri"), "unregistered") {
			answer(w, http.StatusUnauthorized, object{"error": "invalid_client", "message": "Client authentication failed"}) // the same for both, like the real one
			return
		}
		if q.Get("code_challenge_method") != "plain" || len(q.Get("code_challenge")) < 43 || len(q.Get("code_challenge")) > 128 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		back := url.Values{"code": {"code:" + q.Get("code_challenge") + "|" + q.Get("redirect_uri")}, "state": {q.Get("state")}}
		http.Redirect(w, r, q.Get("redirect_uri")+"?"+back.Encode(), http.StatusFound)
	})
	mux.HandleFunc("POST /mal-site/v1/oauth2/token", locked(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case !isForm(r) || r.FormValue("client_id") != "mal-client" || r.FormValue("client_secret") == "wrong":
			answer(w, http.StatusUnauthorized, object{"error": "invalid_client"})
		case r.FormValue("grant_type") == "refresh_token":
			s.grant(w, r.FormValue("refresh_token"), false)
		case r.FormValue("grant_type") == "authorization_code" && r.FormValue("code") == "code:"+r.FormValue("code_verifier")+"|"+r.FormValue("redirect_uri"):
			s.grant(w, "", true)
		default:
			answer(w, http.StatusBadRequest, object{"error": "invalid_grant"})
		}
	}))
	mux.HandleFunc("GET /mal/v2/anime/1", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-MAL-CLIENT-ID") != "mal-client" {
			answer(w, http.StatusBadRequest, object{"message": "Invalid client id", "error": "bad_request"})
			return
		}
		answer(w, http.StatusOK, object{"id": 1, "title": "Cowboy Bebop"})
	})
	mux.HandleFunc("GET /mal/v2/users/@me", s.guarded(always, func(w http.ResponseWriter, _ *http.Request) { answer(w, 200, object{"id": 1, "name": "sam-mal"}) }))
	malNames := map[string]string{Watching: "watching", Planned: "plan_to_watch", Completed: "completed", Paused: "on_hold", Dropped: "dropped"}
	mux.HandleFunc("GET /mal/v2/users/@me/animelist", s.guarded(always, func(w http.ResponseWriter, r *http.Request) {
		ids := slices.Sorted(maps.Keys(a.MAL))
		from, _ := strconv.Atoi(r.FormValue("offset"))
		rows := []object{}
		limit, _ := strconv.Atoi(r.FormValue("limit"))
		for _, id := range ids[min(from, len(ids)):min(from+limit, len(ids))] {
			e := a.MAL[id]
			rows = append(rows, object{"node": object{"id": id, "title": e.Title, "num_episodes": 0}, "list_status": object{"status": malNames[e.Status], "score": e.Rating, "num_episodes_watched": e.Progress, "is_rewatching": e.Again}})
			if strings.Contains(r.FormValue("fields"), "list_status{num_times_rewatched}") {
				rows[len(rows)-1]["list_status"].(object)["num_times_rewatched"] = e.Repeat
			}
		}
		paging := object{}
		if from+limit < len(ids) {
			paging["next"] = "https://api.myanimelist.net/more"
		}
		answer(w, 200, object{"data": rows, "paging": paging})
	}))
	mux.HandleFunc("PATCH /mal/v2/anime/{id}/my_list_status", s.guarded(isForm, func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.PathValue("id"))
		if err := r.ParseForm(); err != nil || id == 0 {
			answer(w, 400, nil)
			return
		}
		e := a.MAL[id]
		if e == nil {
			e = &Listed{}
			a.MAL[id] = e
		}
		for local, name := range malNames {
			if r.PostForm.Get("status") == name {
				e.Status = local
			}
		}
		e.Progress, _ = strconv.Atoi(r.PostForm.Get("num_watched_episodes"))
		if r.PostForm.Has("score") {
			e.Rating, _ = strconv.Atoi(r.PostForm.Get("score"))
		}
		if r.PostForm.Has("num_times_rewatched") {
			e.Repeat, _ = strconv.Atoi(r.PostForm.Get("num_times_rewatched"))
		}
		if r.PostForm.Has("is_rewatching") {
			e.Again = r.PostForm.Get("is_rewatching") == "true"
		}
		a.Writes["myanimelist"]++
		answer(w, 200, object{"status": malNames[e.Status], "score": e.Rating, "num_episodes_watched": e.Progress, "is_rewatching": e.Again, "num_times_rewatched": e.Repeat})
	}))

	// Trakt.
	traktKey := func(r *http.Request) bool {
		return r.Header.Get("trakt-api-key") == "trakt-client" && r.Header.Get("trakt-api-version") == "2"
	}
	device := func(service string, form bool) http.HandlerFunc {
		return locked(func(w http.ResponseWriter, r *http.Request) {
			id := r.FormValue("client_id")
			if !form {
				var in map[string]string
				json.NewDecoder(r.Body).Decode(&in)
				id = in["client_id"]
			}
			if id != service+"-client" || form != isForm(r) {
				answer(w, http.StatusUnauthorized, object{"error": "invalid_client"})
				return
			}
			a.polls[service] = 0
			answer(w, 200, object{"device_code": service + "-device", "user_code": "ABCD-1234", "verification_url": s.URL + "/approve/" + service, "expires_in": 600, "interval": 1})
		})
	}
	mux.HandleFunc("GET /approve/{service}", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "Approve") })
	mux.HandleFunc("POST /trakt-auth/oauth/device/code", device("trakt", false))
	mux.HandleFunc("POST /trakt-auth/oauth/device/token", locked(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		json.NewDecoder(r.Body).Decode(&in)
		if in["code"] != "trakt-device" || in["client_secret"] != "trakt-secret" {
			answer(w, 404, nil)
			return
		}
		if a.polls["trakt"]++; a.polls["trakt"] < 2 {
			answer(w, 400, nil)
			return
		}
		s.grant(w, "", true)
	}))
	mux.HandleFunc("POST /trakt-auth/oauth/token", locked(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		json.NewDecoder(r.Body).Decode(&in)
		s.grant(w, in["refresh_token"], false)
	}))
	mux.HandleFunc("GET /trakt/users/settings", s.guarded(traktKey, func(w http.ResponseWriter, _ *http.Request) {
		answer(w, 200, object{"user": object{"username": "sam-trakt"}})
	}))
	mux.HandleFunc("GET /trakt/sync/last_activities", s.guarded(traktKey, func(w http.ResponseWriter, _ *http.Request) {
		answer(w, 200, object{"all": fmt.Sprintf("v%d", a.Version)})
	}))
	mux.HandleFunc("GET /trakt/sync/{list}/{kind}", s.guarded(traktKey, func(w http.ResponseWriter, r *http.Request) {
		list, kind, rows := r.PathValue("list"), r.PathValue("kind"), []object{}
		for _, id := range slices.Sorted(maps.Keys(a.Trakt)) {
			e := a.Trakt[id]
			if e.Kind != kind {
				continue
			}
			ids := maps.Clone(e.IDs)
			ids["trakt"] = id
			row := object{strings.TrimSuffix(kind, "s"): object{"title": e.Title, "year": e.Year, "ids": ids}}
			switch {
			case list == "ratings" && e.Rating > 0:
				row["rating"] = e.Rating
			case list == "watchlist" && e.Status == Planned:
			case list == "watched" && len(e.Seen) > 0:
				row["last_watched_at"] = "2026-01-02T03:04:05.000Z"
				if kind == "shows" && r.FormValue("extended") == "progress" {
					seasons := map[int][]object{}
					for at := range e.Seen {
						seasons[at[0]] = append(seasons[at[0]], object{"number": at[1], "plays": 1})
					}
					all := []object{}
					for n, eps := range seasons {
						all = append(all, object{"number": n, "episodes": eps})
					}
					row["seasons"] = all
				}
			default:
				continue
			}
			rows = append(rows, row)
		}
		// One entry per page.
		page, _ := strconv.Atoi(r.FormValue("page"))
		w.Header().Set("X-Pagination-Page-Count", strconv.Itoa(len(rows)))
		answer(w, 200, rows[min(page-1, len(rows)):min(page, len(rows))])
	}))
	mux.HandleFunc("POST /trakt/sync/{list}", s.guarded(func(r *http.Request) bool { return traktKey(r) && isJSON(r) }, func(w http.ResponseWriter, r *http.Request) {
		s.sync(w, r, "trakt", a.Trakt)
	}))

	// Simkl.
	simklKey := func(r *http.Request) bool {
		q := r.URL.Query()
		return q.Get("client_id") == "simkl-client" && q.Get("app-name") != "" && q.Get("app-version") != "" && r.UserAgent() != ""
	}
	mux.HandleFunc("POST /simkl/oauth2/device", device("simkl", true))
	mux.HandleFunc("POST /simkl/oauth2/token", locked(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.FormValue("grant_type") == "refresh_token":
			s.grant(w, r.FormValue("refresh_token"), false)
		case r.FormValue("device_code") != "simkl-device":
			answer(w, 400, object{"error": "expired_token"})
		default:
			if a.polls["simkl"]++; a.polls["simkl"] < 2 {
				answer(w, 400, object{"error": "authorization_pending"})
				return
			}
			s.grant(w, "", true)
		}
	}))
	mux.HandleFunc("GET /simkl/sync/activities", s.guarded(simklKey, func(w http.ResponseWriter, _ *http.Request) {
		answer(w, 200, object{"all": fmt.Sprintf("v%d", a.Version)})
	}))
	simklNames := map[string]string{Watching: "watching", Planned: "plantowatch", Completed: "completed", Paused: "hold", Dropped: "dropped"}
	mux.HandleFunc("GET /simkl/sync/all-items", s.guarded(simklKey, func(w http.ResponseWriter, _ *http.Request) {
		out := object{}
		for _, id := range slices.Sorted(maps.Keys(a.Simkl)) {
			e := a.Simkl[id]
			ids := maps.Clone(e.IDs)
			ids["simkl"] = id
			list, name := e.Kind, strings.TrimSuffix(e.Kind, "s")
			if ids["mal"] != nil {
				list = "anime"
			}
			row := object{"status": simklNames[e.Status], "user_rating": e.Rating, name: object{"title": e.Title, "year": e.Year, "ids": ids}, "watched_episodes_count": len(e.Seen)}
			last := [2]int{}
			for at := range e.Seen {
				if at[0] > last[0] || (at[0] == last[0] && at[1] > last[1]) {
					last = at
				}
			}
			if list == "anime" {
				row["last_watched"] = fmt.Sprintf("E%d", last[1])
			} else if list == "shows" {
				row["last_watched"] = fmt.Sprintf("S%02dE%02d", last[0], last[1])
			}
			rows, _ := out[list].([]object)
			out[list] = append(rows, row)
		}
		answer(w, 200, out)
	}))
	mux.HandleFunc("POST /simkl/sync/{list}", s.guarded(func(r *http.Request) bool { return simklKey(r) && isJSON(r) }, func(w http.ResponseWriter, r *http.Request) {
		s.sync(w, r, "simkl", a.Simkl)
	}))

	// What an account lists now, for tests that run in another process.
	mux.HandleFunc("GET /accounts/{service}", locked(func(w http.ResponseWriter, r *http.Request) {
		rows := map[string]object{}
		for id, e := range map[string]map[int]*Listed{"anilist": a.AniList, "myanimelist": a.MAL, "trakt": a.Trakt, "simkl": a.Simkl}[r.PathValue("service")] {
			rows[strconv.Itoa(id)] = object{"title": e.Title, "status": e.Status, "progress": e.Progress, "rating": e.Rating, "seen": len(e.Seen)}
		}
		answer(w, 200, rows)
	}))

	// Profiles that can only be read.
	// Import pages, which take a file from a member. The watchlist shows its form after a click.
	form := func(service, before string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprintf(w, `<!doctype html><title>Import</title><input type="file" accept="image/*" name="avatar">%s
<form method="post" enctype="multipart/form-data" action="/imported/%s"><input type="file" name="file" accept=".csv,text/csv" onchange="document.querySelector('output').textContent = this.files[0].name"><output></output><button>Import</button></form>`, before, service)
		}
	}
	mux.HandleFunc("GET /letterboxd/import/{$}", form("films", ""))
	mux.HandleFunc("GET /goodreads/review/import", form("books", ""))
	mux.HandleFunc("GET /letterboxd/watchlist/{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<!doctype html><title>Watchlist</title><button onclick="this.outerHTML = '<form method=post enctype=multipart/form-data action=/imported/watchlist><input type=file name=file><button>Import</button></form>'">Import films</button>`)
	})
	var imported sync.Map
	mux.HandleFunc("POST /imported/{list}", func(w http.ResponseWriter, r *http.Request) {
		file, _, err := r.FormFile("file")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		data, err := io.ReadAll(file)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		imported.Store(r.PathValue("list"), string(data))
		fmt.Fprint(w, "Imported.")
	})
	mux.HandleFunc("GET /imported/{list}", func(w http.ResponseWriter, r *http.Request) {
		data, _ := imported.Load(r.PathValue("list"))
		fmt.Fprint(w, data)
	})
	mux.HandleFunc("GET /letterboxd/sam/rss/", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<?xml version='1.0' encoding='utf-8'?><rss version="2.0" xmlns:letterboxd="https://letterboxd.com" xmlns:tmdb="https://themoviedb.org"><channel><title>Letterboxd - Sam</title>
<item><title>The Matrix, 1999 - ★★★★½</title><link>https://letterboxd.com/sam/film/the-matrix/</link><letterboxd:watchedDate>2026-12-01</letterboxd:watchedDate><letterboxd:rewatch>No</letterboxd:rewatch><letterboxd:filmTitle>The Matrix</letterboxd:filmTitle><letterboxd:filmYear>1999</letterboxd:filmYear><letterboxd:memberRating>4.5</letterboxd:memberRating><tmdb:movieId>603</tmdb:movieId></item>
<item><title>A list</title><link>https://letterboxd.com/sam/list/a/</link></item></channel></rss>`)
	})
	var widgets sync.Map
	mux.HandleFunc("GET /goodreads/review/custom_widget/{id}", func(w http.ResponseWriter, r *http.Request) {
		// The markup of the real widget, shortened.
		book := func(review, id, title, author string, stars int) string {
			rating := ""
			for n := range 5 {
				state := "inactive"
				if n < stars {
					state = "active"
				}
				rating += `<img alt=\"\" src=\"https://s.gr-assets.com/images/layout/gr_flat_red_star_` + state + `.png\" />`
			}
			return `<div class=\"gr_custom_each_container_1\">\n <div class=\"gr_custom_book_container_1\"><a title=\"x\" href=\"https://www.goodreads.com/review/show/` + review + `?utm_medium=api&amp;utm_source=custom_widget\"><img src=\"https://i.gr-assets.com/images/S/compressed.photo.goodreads.com/books/1l/` + id + `._SY160_.jpg\" /><\/a><\/div>` +
				`<div class=\"gr_custom_rating_1\"><span>` + rating + `<\/span><\/div><div class=\"gr_custom_title_1\">\n<a href=\"https://www.goodreads.com/review/show/` + review + `\">` + title + `<\/a><\/div><div class=\"gr_custom_author_1\">\n by <a href=\"x\">` + author + `<\/a><\/div><\/div>`
		}
		w.Header().Set("Content-Type", "text/javascript")
		if r.PathValue("id") != "42" {
			fmt.Fprint(w, `  var widget_code = '  This <a href=\"https://www.goodreads.com/\">Goodreads<\/a>\n  widget is not correct.\n'`)
			return
		}
		// Like the real one, it goes on answering with the first shelf a widget asked for.
		first, _ := widgets.LoadOrStore(r.FormValue("widget_id"), r.FormValue("shelf"))
		shelf := first.(string)
		books := ""
		switch shelf {
		case "read":
			books = book("901", "44767458", "Dune (Dune, #1)", "Frank Herbert", 5)
		case "to-read":
			books = book("902", "44492285", "Dune Messiah (Dune, #2)", "Frank Herbert", 0) + book("903", "77", `The World\'s Own`, "Someone", 0)
		}
		fmt.Fprint(w, `  var widget_code = '  <div class=\"gr_custom_container_1\">\n<h2 class=\"gr_custom_header_1\"><a href=\"https://www.goodreads.com/review/list/42-sam?shelf=`+shelf+`&amp;utm_medium=api\">Sam\'s books<\/a><\/h2>`+books+`<\/div>'
  var widget_div = document.getElementById('gr_custom_widget_1')`)
	})
}

// Statuses of the fake lists.
const (
	Planned   = trackers.Planned
	Watching  = trackers.Watching
	Paused    = trackers.Paused
	Completed = trackers.Completed
	Dropped   = trackers.Dropped
)

// sync takes the writes that Trakt and Simkl share.
func (s *Services) sync(w http.ResponseWriter, r *http.Request, service string, all map[int]*Listed) {
	type item struct {
		IDs     map[string]any `json:"ids"`
		Title   string         `json:"title"`
		Year    int            `json:"year"`
		Rating  int            `json:"rating"`
		To      string         `json:"to"`
		Seasons []struct {
			Number   int `json:"number"`
			Episodes []struct {
				Number int `json:"number"`
			} `json:"episodes"`
		} `json:"seasons"`
		Episodes []struct {
			Number int `json:"number"`
		} `json:"episodes"`
	}
	var in map[string][]item
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		answer(w, 400, nil)
		return
	}
	a := s.Accounts
	added, unknown := object{}, object{"movies": []any{}, "shows": []any{}}
	for kind, items := range in {
		for _, i := range items {
			if i.IDs["imdb"] == "tt0000404" {
				unknown[kind] = []any{i}
				continue
			}
			var e *Listed
			for _, have := range all {
				for k, v := range i.IDs {
					if have.Kind == kind && fmt.Sprint(have.IDs[k]) == fmt.Sprint(v) {
						e = have
					}
				}
			}
			if e == nil {
				e = &Listed{Kind: kind, IDs: i.IDs, Title: i.Title, Year: i.Year, Seen: map[[2]int]int{}}
				all[9000+len(all)] = e
			}
			if e.Seen == nil {
				e.Seen = map[[2]int]int{}
			}
			switch list := r.PathValue("list"); list {
			case "history":
				if kind == "movies" {
					e.Status = Completed
					e.Seen[[2]int{0, 0}]++
				} else {
					e.Status = Watching
				}
				for _, season := range i.Seasons {
					for _, ep := range season.Episodes {
						e.Seen[[2]int{season.Number, ep.Number}]++
					}
				}
				for _, ep := range i.Episodes {
					e.Seen[[2]int{1, ep.Number}]++
				}
			case "ratings":
				e.Rating = i.Rating
			case "watchlist":
				e.Status = Planned
			case "add-to-list":
				e.Status = map[string]string{"watching": Watching, "plantowatch": Planned, "completed": Completed, "hold": Paused, "dropped": Dropped}[i.To]
				added[kind] = []object{{"to": i.To, "ids": i.IDs}}
			}
		}
	}
	a.Writes[service]++
	a.Version++
	answer(w, http.StatusCreated, object{"added": added, "not_found": unknown})
}

type aniVars struct {
	ID, Progress, Score int
	Repeat              *int
	Status              string
}

// aniAccount answers AniList requests that carry a token. It reports whether it did.
func (s *Services) aniAccount(w http.ResponseWriter, r *http.Request, query string, media func(int) object, vars aniVars) bool {
	a := s.Accounts
	a.Mu.Lock()
	defer a.Mu.Unlock()
	token := r.Header.Get("Authorization")
	if token == "" {
		return false
	}
	if a.Expire {
		a.Expire = false
		a.access++
	}
	if token != "Bearer "+a.token() {
		answer(w, 400, object{"errors": []object{{"message": "Invalid token", "status": 400}}, "data": nil})
		return true
	}
	names := map[string]string{Watching: "CURRENT", Planned: "PLANNING", Completed: "COMPLETED", Paused: "PAUSED", Dropped: "DROPPED"}
	switch {
	case strings.Contains(query, "Viewer"):
		answer(w, 200, object{"data": object{"Viewer": object{"name": "sam-ani"}}})
	case strings.Contains(query, "SaveMediaListEntry"):
		e := a.AniList[vars.ID]
		if e == nil {
			e = &Listed{}
			a.AniList[vars.ID] = e
		}
		for local, name := range names {
			if name == vars.Status {
				e.Status = local
			}
		}
		e.Again = vars.Status == "REPEATING"
		if e.Again {
			e.Status = Watching
		}
		if vars.Repeat != nil {
			e.Repeat = *vars.Repeat
		}
		e.Progress = vars.Progress
		if strings.Contains(query, "scoreRaw") {
			e.Rating = vars.Score / 10
		}
		a.Writes["anilist"]++
		answer(w, 200, object{"data": object{"SaveMediaListEntry": object{"status": vars.Status, "progress": e.Progress, "repeat": e.Repeat, "score": e.Rating}}})
	case strings.Contains(query, "MediaListCollection"):
		rows := []object{}
		for _, id := range slices.Sorted(maps.Keys(a.AniList)) {
			e := a.AniList[id]
			status := names[e.Status]
			if e.Again {
				status = "REPEATING"
			}
			rows = append(rows, object{"status": status, "progress": e.Progress, "repeat": e.Repeat, "score": e.Rating, "notes": nil, "media": media(id)})
		}
		answer(w, 200, object{"data": object{"MediaListCollection": object{"lists": []object{{"entries": rows}}}}})
	default:
		return false
	}
	return true
}
