// Package fakes stands in for the metadata services in tests.
package fakes

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"time"

	"keeptrack/internal/meta"
)

// Services is a fake of every provider plus an image host.
type Services struct {
	*httptest.Server
	Down     atomic.Bool // answers 503 to everything while set
	Accounts *Accounts
}

type object = map[string]any

func anime(id, mal, episodes int, status, english, romaji string, sequel int, host string) object {
	m := object{"id": id, "idMal": mal, "siteUrl": fmt.Sprintf("https://anilist.co/anime/%d", id), "format": "TV", "status": status, "episodes": episodes,
		"duration": 24, "averageScore": 90, "genres": []string{"Adventure", "Fantasy"}, "synonyms": []string{}, "bannerImage": nil,
		"description": "An elf looks back.<br><br>Then she walks on.", "title": object{"romaji": romaji, "english": english, "native": nil},
		"coverImage": object{"extraLarge": fmt.Sprintf("%s/img/%d.png", host, id), "large": nil}, "startDate": object{"year": 2023}, "nextAiringEpisode": nil,
		"relations": object{"edges": []object{}}}
	if status == "RELEASING" {
		m["episodes"] = nil
		m["nextAiringEpisode"] = object{"episode": episodes + 1, "airingAt": time.Now().Add(72 * time.Hour).Unix()}
	}
	if sequel > 0 {
		m["relations"] = object{"edges": []object{{"relationType": "SEQUEL", "node": object{"id": sequel, "format": "TV", "type": "ANIME"}}}}
	}
	return m
}

// New starts the fake services.
func New() *Services {
	s := &Services{Accounts: newAccounts()}
	mux := http.NewServeMux()
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.Down.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	reply := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("POST /anilist", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Query     string
			Variables struct {
				Q   string
				IDs []int
				U   string
				aniVars
			}
		}
		json.NewDecoder(r.Body).Decode(&in)
		all := []object{
			anime(1, 101, 28, "FINISHED", "Frieren: Beyond Journey's End", "Sousou no Frieren", 2, s.URL),
			anime(2, 102, 6, "RELEASING", "Frieren: Beyond Journey's End Season 2", "Sousou no Frieren 2nd Season", 0, s.URL),
			anime(3, 103, 26, "FINISHED", "Mushishi", "Mushishi", 0, s.URL),
			anime(4, 104, 25, "FINISHED", "Hero Story", "Yuusha no Hanashi", 5, s.URL),
			anime(5, 105, 12, "FINISHED", "Hero Story: The Long Arc", "Yuusha no Hanashi: Nagai Hen", 0, s.URL),
		}
		byID := func(id int) object {
			for _, m := range all {
				if m["id"] == id {
					return m
				}
			}
			return nil
		}
		if s.aniAccount(w, r, in.Query, byID, in.Variables.aniVars) {
			return
		}
		switch {
		case strings.Contains(in.Query, "MediaListCollection"):
			if in.Variables.U != "sam" {
				w.WriteHeader(http.StatusNotFound)
				reply(w, object{"errors": []object{{"message": "User not found", "status": 404}}, "data": nil})
				return
			}
			reply(w, object{"data": object{"MediaListCollection": object{"lists": []object{{"isCustomList": false, "entries": []object{
				{"status": "CURRENT", "progress": 9, "score": 8.5, "notes": nil, "media": all[2]},
				{"status": "COMPLETED", "progress": 28, "score": 10, "notes": "again", "media": all[0]}}}}}}})
		case strings.Contains(in.Query, "Media(id"):
			for _, m := range all {
				if m["id"] == in.Variables.ID {
					reply(w, object{"data": object{"Media": m}})
					return
				}
			}
			w.WriteHeader(http.StatusNotFound)
		case strings.Contains(in.Query, "idMal_in"):
			found := []object{}
			for _, m := range all {
				for _, id := range in.Variables.IDs {
					if m["idMal"] == id {
						found = append(found, m)
					}
				}
			}
			reply(w, object{"data": object{"Page": object{"media": found}}})
		default:
			found := []object{}
			word := strings.ToLower(strings.Fields(in.Variables.Q + " -")[0])
			for _, m := range all {
				t := m["title"].(object)
				if strings.Contains(strings.ToLower(fmt.Sprint(t["english"], t["romaji"])), strings.Trim(word, ":")) {
					found = append(found, m)
				}
			}
			reply(w, object{"data": object{"Page": object{"media": found}}})
		}
	})
	dark := object{"id": 17861, "url": "https://www.tvmaze.com/shows/17861/dark", "name": "Dark", "type": "Scripted", "language": "German", "genres": []string{"Drama", "Mystery"},
		"status": "Ended", "averageRuntime": 55, "premiered": "2017-12-01", "summary": "<p>A missing child.</p>", "rating": object{"average": 8.6},
		"externals": object{"tvrage": nil, "thetvdb": 334824, "imdb": "tt5753856"}}
	mux.HandleFunc("GET /tvmaze/search/shows", func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(strings.ToLower(r.FormValue("q")), "dark") {
			reply(w, []object{{"score": 1, "show": dark}})
			return
		}
		reply(w, []object{})
	})
	mux.HandleFunc("GET /tvmaze/shows/17861", func(w http.ResponseWriter, _ *http.Request) {
		eps := []object{}
		for season, n := range map[int]int{1: 3, 2: 2} {
			for e := 1; e <= n; e++ {
				eps = append(eps, object{"season": season, "number": e, "name": fmt.Sprintf("Part %d.%d", season, e), "airstamp": "2019-06-21T12:00:00+00:00"})
			}
		}
		full := object{"image": object{"original": s.URL + "/img/dark.png"}, "_embedded": object{"episodes": eps, "akas": []object{}, "images": []object{}}}
		for k, v := range dark {
			full[k] = v
		}
		reply(w, full)
	})
	mux.HandleFunc("GET /tvmaze/lookup/shows", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("imdb") == "tt5753856" || r.FormValue("thetvdb") == "334824" {
			http.Redirect(w, r, "/tvmaze/shows/17861", http.StatusMovedPermanently)
			return
		}
		http.NotFound(w, r)
	})
	matrix := object{"id": "tt0133093", "imdb_id": "tt0133093", "type": "movie", "name": "The Matrix", "releaseInfo": "1999", "poster": s.URL + "/img/matrix.png"}
	mux.HandleFunc("GET /cinemeta/catalog/movie/top/{search}", func(w http.ResponseWriter, r *http.Request) {
		metas := []object{}
		if strings.Contains(strings.ToLower(r.PathValue("search")), "matrix") {
			metas = append(metas, matrix)
		}
		reply(w, object{"metas": metas})
	})
	mux.HandleFunc("GET /cinemeta/meta/movie/tt0133093.json", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, object{"meta": object{"id": "tt0133093", "imdb_id": "tt0133093", "name": "The Matrix", "year": "1999", "runtime": "136 min", "moviedb_id": 603, "imdbRating": "8.7",
			"genres": []string{"Action"}, "description": "A hacker learns the truth.", "poster": s.URL + "/img/matrix.png"}})
	})
	books := []object{
		{"key": "/works/OL893415W", "title": "Dune", "author_name": []string{"Frank Herbert"}, "first_publish_year": 1965, "cover_i": 11481354, "number_of_pages_median": 592, "ratings_average": 4.3,
			"subject": []string{"Science fiction", "award:hugo_award=1966", "Deserts"}},
		{"key": "/works/OL893526W", "title": "Dune Messiah", "author_name": []string{"Frank Herbert"}, "first_publish_year": 1969, "cover_i": 2421405, "number_of_pages_median": 256},
		{"key": "/works/OL1W", "title": "Dune", "author_name": []string{"Somebody Else"}, "first_publish_year": 2001},
	}
	mux.HandleFunc("GET /openlibrary/search.json", func(w http.ResponseWriter, r *http.Request) {
		q, found := r.FormValue("q"), []object{}
		for _, b := range books {
			switch {
			case strings.HasPrefix(q, "isbn:"):
				if q == "isbn:9780441013593" && b["key"] == "/works/OL893415W" {
					found = append(found, b)
				}
			case strings.HasPrefix(q, "key:"):
				if q == "key:"+b["key"].(string) {
					found = append(found, b)
				}
			case strings.Contains(strings.ToLower(q), "dune"):
				found = append(found, b)
			}
		}
		reply(w, object{"docs": found})
	})
	mux.HandleFunc("GET /openlibrary/works/{id}", func(w http.ResponseWriter, r *http.Request) {
		reply(w, object{"description": object{"type": "/type/text", "value": "A desert planet."}})
	})
	mux.HandleFunc("GET /openlibrary/b/id/{name}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/img/"+r.PathValue("name")+".png", http.StatusFound)
	})
	s.trackerRoutes(mux)
	mux.HandleFunc("GET /youtube/oembed", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, object{"title": "A long talk", "author_name": "Some Channel", "thumbnail_url": s.URL + "/img/talk.png"})
	})
	mux.HandleFunc("GET /img/{name}", func(w http.ResponseWriter, r *http.Request) {
		seed := 0
		for _, c := range r.PathValue("name") {
			seed = seed*31 + int(c)
		}
		img := image.NewRGBA(image.Rect(0, 0, 200, 300))
		for y := range 300 {
			for x := range 200 {
				img.Set(x, y, color.RGBA{uint8(seed + y/2), uint8(seed/7 + x/2), uint8(seed / 3), 255})
			}
		}
		var buf bytes.Buffer
		png.Encode(&buf, img)
		w.Header().Set("Content-Type", "image/png")
		w.Write(buf.Bytes())
	})
	return s
}

// Config points the metadata service at the fakes.
func (s *Services) Config() meta.Config {
	return meta.Config{AniListURL: s.URL + "/anilist", TVmazeURL: s.URL + "/tvmaze", CinemetaURL: s.URL + "/cinemeta", TMDBURL: s.URL + "/tmdb", YouTubeURL: s.URL + "/youtube", OpenLibraryURL: s.URL + "/openlibrary"}
}
