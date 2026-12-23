package meta

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"keeptrack/internal/detect"
)

var (
	reTags = regexp.MustCompile(`<[^>]*>`)
	reBR   = regexp.MustCompile(`(?i)<br\s*/?>|</p>`)
	reGaps = regexp.MustCompile(`\n\s*\n\s*(?:\n\s*)*`)
	reYear = regexp.MustCompile(`\b(?:19|20)\d{2}\b`)
)

func plainText(s string) string {
	s = reTags.ReplaceAllString(reBR.ReplaceAllString(s, "\n"), "")
	return strings.TrimSpace(reGaps.ReplaceAllString(html.UnescapeString(s), "\n\n"))
}

func year(s string) int {
	n, _ := strconv.Atoi(reYear.FindString(s))
	return n
}

// ---- AniList (anime) ----

const mediaFields = `id idMal siteUrl format status episodes duration averageScore genres synonyms bannerImage
description(asHtml:false) title{romaji english native} coverImage{extraLarge large} startDate{year}
nextAiringEpisode{episode airingAt}`

type aniMedia struct {
	ID           int      `json:"id"`
	IDMal        int      `json:"idMal"`
	SiteURL      string   `json:"siteUrl"`
	Format       string   `json:"format"`
	Status       string   `json:"status"`
	Episodes     int      `json:"episodes"`
	Duration     int      `json:"duration"`
	AverageScore int      `json:"averageScore"`
	Genres       []string `json:"genres"`
	Synonyms     []string `json:"synonyms"`
	BannerImage  string   `json:"bannerImage"`
	Description  string   `json:"description"`
	Title        struct{ Romaji, English, Native string }
	CoverImage   struct {
		ExtraLarge string `json:"extraLarge"`
		Large      string `json:"large"`
	} `json:"coverImage"`
	StartDate struct {
		Year int `json:"year"`
	} `json:"startDate"`
	NextAiringEpisode *struct {
		Episode  int   `json:"episode"`
		AiringAt int64 `json:"airingAt"`
	} `json:"nextAiringEpisode"`
	Relations struct {
		Edges []struct {
			RelationType string `json:"relationType"`
			Node         struct {
				ID     int    `json:"id"`
				Format string `json:"format"`
				Type   string `json:"type"`
			} `json:"node"`
		} `json:"edges"`
	} `json:"relations"`
}

func (m aniMedia) result() Result {
	r := Result{
		Provider: AniList, ID: strconv.Itoa(m.ID), Kind: detect.KindAnime, Title: m.Title.English, OriginalTitle: m.Title.Romaji,
		AltTitles: append([]string{m.Title.Native}, m.Synonyms...), Year: m.StartDate.Year, Cover: m.CoverImage.ExtraLarge,
		Banner: m.BannerImage, Description: plainText(m.Description), Genres: m.Genres, Score: m.AverageScore,
		TotalEpisodes: m.Episodes, RuntimeMinutes: m.Duration, URL: m.SiteURL, Anime: true,
		IDs: map[string]string{"anilist": strconv.Itoa(m.ID)},
	}
	if m.IDMal > 0 {
		r.IDs["mal"] = strconv.Itoa(m.IDMal)
	}
	if r.Title == "" {
		r.Title = m.Title.Romaji
	}
	if r.Cover == "" {
		r.Cover = m.CoverImage.Large
	}
	switch m.Status {
	case "RELEASING", "HIATUS":
		r.AirStatus = Airing
	case "NOT_YET_RELEASED":
		r.AirStatus = Upcoming
	default:
		r.AirStatus = Ended
		r.AiredEpisodes = m.Episodes
	}
	if n := m.NextAiringEpisode; n != nil {
		at := time.Unix(n.AiringAt, 0).UTC()
		r.NextAirsAt, r.NextEpisode, r.AiredEpisodes = &at, n.Episode, n.Episode-1
	}
	for _, e := range m.Relations.Edges {
		if e.RelationType == "SEQUEL" && e.Node.Type == "ANIME" && (e.Node.Format == "TV" || e.Node.Format == "ONA" || e.Node.Format == "TV_SHORT") {
			r.SequelID = strconv.Itoa(e.Node.ID)
			break
		}
	}
	return r
}

func (s *Service) aniQuery(ctx context.Context, query string, vars map[string]any, out any) error {
	return s.AniListAs(ctx, "", query, vars, out)
}

// AniListAs sends a GraphQL request, on behalf of an account when token is set.
func (s *Service) AniListAs(ctx context.Context, token, query string, vars map[string]any, out any) error {
	var env struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
			Status  int    `json:"status"`
		} `json:"errors"`
	}
	var header map[string]string
	if token != "" {
		header = map[string]string{"Authorization": "Bearer " + token}
	}
	if err := s.call(ctx, AniList, http.MethodPost, s.cfg.AniListURL, map[string]any{"query": query, "variables": vars}, &env, header); err != nil {
		return err
	}
	if len(env.Errors) > 0 {
		switch e := env.Errors[0]; {
		case e.Status == http.StatusNotFound:
			return ErrNotFound
		case e.Status == http.StatusUnauthorized || strings.EqualFold(e.Message, "Invalid token"):
			return ErrUnauthorized
		default:
			return fmt.Errorf("anilist: %s", e.Message)
		}
	}
	return json.Unmarshal(env.Data, out)
}

func (s *Service) searchAniList(ctx context.Context, q string) ([]Result, error) {
	var out struct{ Page struct{ Media []aniMedia } }
	err := s.aniQuery(ctx, `query($q:String){Page(perPage:10){media(search:$q,type:ANIME,sort:SEARCH_MATCH){`+mediaFields+`}}}`, map[string]any{"q": q}, &out)
	return aniResults(out.Page.Media), err
}

func aniResults(media []aniMedia) []Result {
	res := make([]Result, 0, len(media))
	for _, m := range media {
		res = append(res, m.result())
	}
	return res
}

func (s *Service) getAniList(ctx context.Context, id string) (*Result, error) {
	n, err := strconv.Atoi(id)
	if err != nil {
		return nil, ErrNotFound
	}
	var out struct{ Media *aniMedia }
	if err := s.aniQuery(ctx, `query($id:Int){Media(id:$id,type:ANIME){`+mediaFields+` relations{edges{relationType(version:2) node{id format type}}}}}`, map[string]any{"id": n}, &out); err != nil {
		return nil, err
	}
	if out.Media == nil {
		return nil, ErrNotFound
	}
	r := out.Media.result()
	r.SequelKnown = true
	return &r, nil
}

// AnimeByMalID finds anime by their MyAnimeList numbers, at most 50 per request.
func (s *Service) AnimeByMalID(ctx context.Context, ids []int) (map[int]Result, error) {
	found := map[int]Result{}
	for chunk := range slices.Chunk(ids, 50) {
		var out struct{ Page struct{ Media []aniMedia } }
		if err := s.aniQuery(ctx, `query($ids:[Int]){Page(perPage:50){media(idMal_in:$ids,type:ANIME){`+mediaFields+`}}}`, map[string]any{"ids": chunk}, &out); err != nil {
			return found, err
		}
		for _, m := range out.Page.Media {
			found[m.IDMal] = m.result()
		}
	}
	return found, nil
}

// ListEntry is one title on an AniList list.
type ListEntry struct {
	Media    Result
	Status   string
	Progress int
	Repeat   int     // how often it was watched again
	Score    float64 // 0 to 10
	Notes    string
	// FinishedAt is nil unless the full date is known.
	FinishedAt *time.Time
}

// AniListProfile reads a user's public anime list, or all of it when token belongs to that user.
func (s *Service) AniListProfile(ctx context.Context, token, user string) ([]ListEntry, error) {
	var out struct {
		MediaListCollection *struct {
			Lists []struct {
				Entries []struct {
					Status   string  `json:"status"`
					Progress int     `json:"progress"`
					Repeat   int     `json:"repeat"`
					Score    float64 `json:"score"`
					Notes    string  `json:"notes"`
					Finished struct {
						Year, Month, Day int
					} `json:"completedAt"`
					Media aniMedia `json:"media"`
				} `json:"entries"`
			} `json:"lists"`
		}
	}
	err := s.AniListAs(ctx, token, `query($u:String){MediaListCollection(userName:$u,type:ANIME){lists{entries{status progress repeat score(format:POINT_10_DECIMAL) notes completedAt{year month day} media{`+mediaFields+`}}}}}`, map[string]any{"u": user}, &out)
	if err != nil || out.MediaListCollection == nil {
		return nil, err
	}
	var entries []ListEntry
	seen := map[int]bool{}
	for _, l := range out.MediaListCollection.Lists {
		for _, e := range l.Entries {
			if seen[e.Media.ID] {
				continue
			}
			seen[e.Media.ID] = true
			entry := ListEntry{Media: e.Media.result(), Status: e.Status, Progress: e.Progress, Repeat: e.Repeat, Score: e.Score, Notes: e.Notes}
			if f := e.Finished; f.Year > 0 && f.Month > 0 && f.Day > 0 {
				at := time.Date(f.Year, time.Month(f.Month), f.Day, 0, 0, 0, 0, time.UTC)
				entry.FinishedAt = &at
			}
			entries = append(entries, entry)
		}
	}
	return entries, nil
}

// ---- TVmaze (TV shows) ----

type mazeShow struct {
	ID             int      `json:"id"`
	URL            string   `json:"url"`
	Name           string   `json:"name"`
	Type           string   `json:"type"`
	Language       string   `json:"language"`
	Genres         []string `json:"genres"`
	Status         string   `json:"status"`
	Runtime        int      `json:"runtime"`
	AverageRuntime int      `json:"averageRuntime"`
	Premiered      string   `json:"premiered"`
	Summary        string   `json:"summary"`
	Rating         struct {
		Average float64 `json:"average"`
	} `json:"rating"`
	Image *struct {
		Original string `json:"original"`
		Medium   string `json:"medium"`
	} `json:"image"`
	Externals struct {
		TVDB int    `json:"thetvdb"`
		IMDb string `json:"imdb"`
	} `json:"externals"`
	Embedded struct {
		Episodes []struct {
			Season   int    `json:"season"`
			Number   *int   `json:"number"`
			Name     string `json:"name"`
			Airstamp string `json:"airstamp"`
		} `json:"episodes"`
		Akas []struct {
			Name string `json:"name"`
		} `json:"akas"`
		Images []struct {
			Type        string `json:"type"`
			Resolutions struct {
				Original struct {
					URL string `json:"url"`
				} `json:"original"`
			} `json:"resolutions"`
		} `json:"images"`
	} `json:"_embedded"`
}

func (m mazeShow) result() Result {
	r := Result{
		Provider: TVmaze, ID: strconv.Itoa(m.ID), Kind: detect.KindTV, Title: m.Name, Year: year(m.Premiered), Description: plainText(m.Summary),
		Genres: m.Genres, Score: int(m.Rating.Average * 10), RuntimeMinutes: max(m.Runtime, m.AverageRuntime), URL: m.URL,
		Anime: slices.Contains(m.Genres, "Anime") || m.Language == "Japanese",
	}
	r.IDs = map[string]string{}
	if m.Externals.IMDb != "" {
		r.IDs["imdb"] = m.Externals.IMDb
	}
	if m.Externals.TVDB > 0 {
		r.IDs["tvdb"] = strconv.Itoa(m.Externals.TVDB)
	}
	if m.Image != nil {
		r.Cover = m.Image.Original
	}
	switch m.Status {
	case "Ended":
		r.AirStatus = Ended
	case "In Development":
		r.AirStatus = Upcoming
	default:
		r.AirStatus = Airing
	}
	for _, a := range m.Embedded.Akas {
		r.AltTitles = append(r.AltTitles, a.Name)
	}
	for _, img := range m.Embedded.Images {
		if img.Type == "background" || (img.Type == "banner" && r.Banner == "") {
			r.Banner = img.Resolutions.Original.URL
			if img.Type == "background" {
				break
			}
		}
	}
	now := time.Now()
	for _, e := range m.Embedded.Episodes {
		if e.Number == nil {
			continue
		}
		ep := Episode{Season: e.Season, Number: *e.Number, Name: e.Name}
		if at, err := time.Parse(time.RFC3339, e.Airstamp); err == nil {
			ep.AirsAt = &at
			if at.After(now) && (r.NextAirsAt == nil || at.Before(*r.NextAirsAt)) {
				r.NextAirsAt, r.NextEpisode = &at, ep.Number
			}
		}
		r.Episodes = append(r.Episodes, ep)
	}
	r.TotalEpisodes = len(r.Episodes)
	r.AiredEpisodes = countAired(r.Episodes, now)
	return r
}

func (s *Service) searchTVmaze(ctx context.Context, q string) ([]Result, error) {
	var out []struct {
		Show mazeShow `json:"show"`
	}
	if err := s.call(ctx, TVmaze, http.MethodGet, s.cfg.TVmazeURL+"/search/shows?q="+url.QueryEscape(q), nil, &out, nil); err != nil {
		return nil, err
	}
	res := make([]Result, 0, len(out))
	for _, o := range out {
		res = append(res, o.Show.result())
	}
	return res, nil
}

func (s *Service) getTVmaze(ctx context.Context, id string) (*Result, error) {
	if _, err := strconv.Atoi(id); err != nil {
		return nil, ErrNotFound
	}
	var show mazeShow
	if err := s.call(ctx, TVmaze, http.MethodGet, s.cfg.TVmazeURL+"/shows/"+id+"?embed[]=episodes&embed[]=akas&embed[]=images", nil, &show, nil); err != nil {
		return nil, err
	}
	r := show.result()
	return &r, nil
}

// tvmazeBy finds a show by what IMDb or TheTVDB calls it.
func (s *Service) tvmazeBy(service string) func(context.Context, string) (*Result, error) {
	return func(ctx context.Context, id string) (*Result, error) {
		var show mazeShow
		if err := s.call(ctx, TVmaze, http.MethodGet, s.cfg.TVmazeURL+"/lookup/shows?"+url.Values{service: {id}}.Encode(), nil, &show, nil); err != nil {
			return nil, err
		}
		return s.getTVmaze(ctx, strconv.Itoa(show.ID))
	}
}

// ---- Cinemeta (movies, no key needed) ----

type cineMeta struct {
	ID          string          `json:"id"`
	IMDbID      string          `json:"imdb_id"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Poster      string          `json:"poster"`
	Background  string          `json:"background"`
	Genres      []string        `json:"genres"`
	ReleaseInfo json.RawMessage `json:"releaseInfo"`
	Year        json.RawMessage `json:"year"`
	Released    string          `json:"released"`
	Runtime     string          `json:"runtime"`
	IMDbRating  json.RawMessage `json:"imdbRating"`
	TMDBID      json.RawMessage `json:"moviedb_id"`
}

var reIMDb = regexp.MustCompile(`^tt\d{5,10}$`)

func (m cineMeta) result() Result {
	r := Result{Provider: Cinemeta, ID: m.IMDbID, Kind: detect.KindMovie, Title: m.Name, Description: plainText(m.Description), Cover: strings.Replace(m.Poster, "/poster/small/", "/poster/medium/", 1),
		Banner: m.Background, Genres: m.Genres, AirStatus: Ended, Year: year(string(m.ReleaseInfo))}
	if r.ID == "" {
		r.ID = m.ID
	}
	if r.Year == 0 {
		r.Year = year(string(m.Year))
	}
	if n, err := strconv.ParseFloat(strings.Trim(string(m.IMDbRating), `"`), 64); err == nil {
		r.Score = int(n * 10)
	}
	r.IDs = map[string]string{"imdb": r.ID}
	if n, err := strconv.Atoi(strings.Trim(string(m.TMDBID), `"`)); err == nil && n > 0 {
		r.IDs["tmdb"] = strconv.Itoa(n)
	}
	r.RuntimeMinutes = minutes(m.Runtime)
	r.URL = "https://www.imdb.com/title/" + r.ID + "/"
	if at, err := time.Parse(time.RFC3339, m.Released); err == nil && at.After(time.Now()) {
		r.AirStatus, r.NextAirsAt = Upcoming, &at
	}
	return r
}

var reMinutes = regexp.MustCompile(`(?:(\d+)\s*h)?\s*(?:(\d+)\s*m)?`)

func minutes(s string) int {
	m := reMinutes.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0
	}
	h, _ := strconv.Atoi(m[1])
	n, _ := strconv.Atoi(m[2])
	return h*60 + n
}

func (s *Service) searchCinemeta(ctx context.Context, q string) ([]Result, error) {
	var out struct {
		Metas []cineMeta `json:"metas"`
	}
	if err := s.call(ctx, Cinemeta, http.MethodGet, s.cfg.CinemetaURL+"/catalog/movie/top/search="+url.PathEscape(q)+".json", nil, &out, nil); err != nil {
		return nil, err
	}
	res := []Result{}
	for _, m := range out.Metas[:min(len(out.Metas), 15)] {
		if r := m.result(); reIMDb.MatchString(r.ID) {
			res = append(res, r)
		}
	}
	return res, nil
}

func (s *Service) getCinemeta(ctx context.Context, id string) (*Result, error) {
	if !reIMDb.MatchString(id) {
		return nil, ErrNotFound
	}
	var out struct {
		Meta *cineMeta `json:"meta"`
	}
	if err := s.call(ctx, Cinemeta, http.MethodGet, s.cfg.CinemetaURL+"/meta/movie/"+id+".json", nil, &out, nil); err != nil {
		return nil, err
	}
	if out.Meta == nil || out.Meta.Name == "" {
		return nil, ErrNotFound
	}
	r := out.Meta.result()
	return &r, nil
}

// ---- TMDB (movies, used when a key is configured) ----

type tmdbMovie struct {
	ID            int     `json:"id"`
	Title         string  `json:"title"`
	OriginalTitle string  `json:"original_title"`
	Overview      string  `json:"overview"`
	PosterPath    string  `json:"poster_path"`
	BackdropPath  string  `json:"backdrop_path"`
	ReleaseDate   string  `json:"release_date"`
	VoteAverage   float64 `json:"vote_average"`
	Runtime       int     `json:"runtime"`
	IMDbID        string  `json:"imdb_id"`
	Genres        []struct {
		Name string `json:"name"`
	} `json:"genres"`
}

func (m tmdbMovie) result() Result {
	r := Result{Provider: TMDB, ID: strconv.Itoa(m.ID), Kind: detect.KindMovie, Title: m.Title, OriginalTitle: m.OriginalTitle, Description: m.Overview,
		Year: year(m.ReleaseDate), Score: int(m.VoteAverage * 10), RuntimeMinutes: m.Runtime, AirStatus: Ended, URL: "https://www.themoviedb.org/movie/" + strconv.Itoa(m.ID)}
	r.IDs = map[string]string{"tmdb": r.ID}
	if m.IMDbID != "" {
		r.IDs["imdb"] = m.IMDbID
	}
	if m.PosterPath != "" {
		r.Cover = "https://image.tmdb.org/t/p/w780" + m.PosterPath
	}
	if m.BackdropPath != "" {
		r.Banner = "https://image.tmdb.org/t/p/w1280" + m.BackdropPath
	}
	for _, g := range m.Genres {
		r.Genres = append(r.Genres, g.Name)
	}
	if at, err := time.Parse(time.DateOnly, m.ReleaseDate); err == nil && at.After(time.Now()) {
		r.AirStatus, r.NextAirsAt = Upcoming, &at
	}
	return r
}

// tmdb accepts both the short v3 key and the long v4 read token.
func (s *Service) tmdb(ctx context.Context, path string, q url.Values, out any) error {
	header := map[string]string{}
	if len(s.cfg.TMDBKey) > 40 {
		header["Authorization"] = "Bearer " + s.cfg.TMDBKey
	} else {
		q.Set("api_key", s.cfg.TMDBKey)
	}
	return s.call(ctx, TMDB, http.MethodGet, s.cfg.TMDBURL+path+"?"+q.Encode(), nil, out, header)
}

func (s *Service) searchTMDB(ctx context.Context, q string) ([]Result, error) {
	var out struct {
		Results []tmdbMovie `json:"results"`
	}
	if err := s.tmdb(ctx, "/3/search/movie", url.Values{"query": {q}}, &out); err != nil {
		return nil, err
	}
	res := make([]Result, 0, len(out.Results))
	for _, m := range out.Results {
		res = append(res, m.result())
	}
	return res, nil
}

func (s *Service) getTMDB(ctx context.Context, id string) (*Result, error) {
	if _, err := strconv.Atoi(id); err != nil {
		return nil, ErrNotFound
	}
	if s.cfg.TMDBKey == "" {
		return nil, fmt.Errorf("tmdb: no API key is configured")
	}
	var m tmdbMovie
	if err := s.tmdb(ctx, "/3/movie/"+id, url.Values{}, &m); err != nil {
		return nil, err
	}
	r := m.result()
	return &r, nil
}

// ---- YouTube (public oEmbed, no key needed) ----

func (s *Service) getYouTube(ctx context.Context, id string) (*Result, error) {
	watch := "https://www.youtube.com/watch?v=" + id
	var out struct {
		Title        string `json:"title"`
		AuthorName   string `json:"author_name"`
		ThumbnailURL string `json:"thumbnail_url"`
	}
	if err := s.call(ctx, YouTube, http.MethodGet, s.cfg.YouTubeURL+"/oembed?format=json&url="+url.QueryEscape(watch), nil, &out, nil); err != nil {
		return nil, err
	}
	return &Result{Provider: YouTube, ID: id, Kind: detect.KindVideo, Title: out.Title, OriginalTitle: out.AuthorName, Cover: out.ThumbnailURL, URL: watch, AirStatus: Ended}, nil
}

// ---- Open Library (books, no key needed) ----

type olBook struct {
	Key         string   `json:"key"`
	Title       string   `json:"title"`
	Subtitle    string   `json:"subtitle"`
	Authors     []string `json:"author_name"`
	Year        int      `json:"first_publish_year"`
	CoverID     int      `json:"cover_i"`
	Pages       int      `json:"number_of_pages_median"`
	RatingsMean float64  `json:"ratings_average"`
	Subjects    []string `json:"subject"`
}

var reWork = regexp.MustCompile(`^OL\d+W$`)

func (s *Service) olResult(b olBook) Result {
	id := strings.TrimPrefix(b.Key, "/works/")
	r := Result{Provider: OpenLibrary, ID: id, Kind: detect.KindBook, Title: b.Title, OriginalTitle: strings.Join(b.Authors[:min(len(b.Authors), 3)], ", "),
		Year: b.Year, Score: int(b.RatingsMean * 20), TotalEpisodes: b.Pages, AirStatus: Ended, URL: "https://openlibrary.org/works/" + id, IDs: map[string]string{"openlibrary": id}}
	if b.CoverID > 0 {
		r.Cover = s.cfg.coversURL() + "/b/id/" + strconv.Itoa(b.CoverID) + "-L.jpg"
	}
	for _, subject := range b.Subjects {
		// Subjects hold everything from genres to library codes; only plain words are useful here.
		same := func(g string) bool { return detect.NormTitle(g) == detect.NormTitle(subject) }
		if len(r.Genres) < 5 && len(subject) <= 25 && !strings.HasPrefix(subject, "New York Times") && !slices.ContainsFunc(r.Genres, same) && !strings.ContainsAny(subject, ":=,()/_") {
			r.Genres = append(r.Genres, subject)
		}
	}
	return r
}

// coversURL is where the cover images live, which tests serve from the same address.
func (c Config) coversURL() string {
	if c.OpenLibraryURL == DefaultConfig().OpenLibraryURL {
		return "https://covers.openlibrary.org"
	}
	return c.OpenLibraryURL
}

func (s *Service) searchOpenLibrary(ctx context.Context, q string) ([]Result, error) {
	var out struct {
		Docs []olBook `json:"docs"`
	}
	v := url.Values{"q": {q}, "limit": {"10"}, "fields": {"key,title,subtitle,author_name,first_publish_year,cover_i,number_of_pages_median,ratings_average,subject"}}
	if err := s.call(ctx, OpenLibrary, http.MethodGet, s.cfg.OpenLibraryURL+"/search.json?"+v.Encode(), nil, &out, nil); err != nil {
		return nil, err
	}
	res := []Result{}
	for _, b := range out.Docs {
		if r := s.olResult(b); reWork.MatchString(r.ID) && r.Title != "" {
			res = append(res, r)
		}
	}
	return res, nil
}

func (s *Service) getOpenLibrary(ctx context.Context, id string) (*Result, error) {
	if !reWork.MatchString(id) {
		return nil, ErrNotFound
	}
	return s.openLibraryFull(ctx, "key:/works/"+id)
}

var reISBN = regexp.MustCompile(`^(?:\d{9}[\dX]|\d{13})$`)

func (s *Service) openLibraryByISBN(ctx context.Context, isbn string) (*Result, error) {
	if !reISBN.MatchString(isbn) {
		return nil, ErrNotFound
	}
	return s.openLibraryFull(ctx, "isbn:"+isbn)
}

// openLibraryFull takes the first hit and adds its description, which searches leave out.
func (s *Service) openLibraryFull(ctx context.Context, q string) (*Result, error) {
	hits, err := s.searchOpenLibrary(ctx, q)
	if err != nil {
		return nil, err
	}
	if len(hits) == 0 {
		return nil, ErrNotFound
	}
	r := hits[0]
	var work struct {
		Description json.RawMessage `json:"description"`
	}
	if err := s.call(ctx, OpenLibrary, http.MethodGet, s.cfg.OpenLibraryURL+"/works/"+r.ID+".json", nil, &work, nil); err != nil {
		return nil, err
	}
	// The description is either a text or an object that holds one.
	var text string
	if json.Unmarshal(work.Description, &text) != nil {
		var typed struct {
			Value string `json:"value"`
		}
		if json.Unmarshal(work.Description, &typed) == nil {
			text = typed.Value
		}
	}
	r.Description = plainText(text)
	return &r, nil
}
