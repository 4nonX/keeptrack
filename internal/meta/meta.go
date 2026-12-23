// Package meta looks up titles, cover art and episode lists.
package meta

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"keeptrack/internal/detect"
)

// Provider names, stored with each item.
const (
	AniList  = "anilist"
	TVmaze   = "tvmaze"
	Cinemeta = "cinemeta"
	TMDB     = "tmdb"
	YouTube  = "youtube"
	// OpenLibrary covers books.
	OpenLibrary = "openlibrary"
)

// Airing states.
const (
	Upcoming = "upcoming"
	Airing   = "airing"
	Ended    = "ended"
)

// ErrNotFound means that the provider answered and has no such title.
var ErrNotFound = errors.New("title not found")

// ErrUnauthorized means that the service no longer accepts an account's token.
var ErrUnauthorized = errors.New("the service refused the account")

// ErrRejected means that the service does not accept a request, now or later.
var ErrRejected = errors.New("the service rejected the request")

// Episode is one entry in a show's episode list.
type Episode struct {
	Season int        `json:"season"`
	Number int        `json:"number"`
	Name   string     `json:"name"`
	AirsAt *time.Time `json:"airs_at"`
}

// Result is a title as a provider describes it.
type Result struct {
	Provider       string     `json:"provider"`
	ID             string     `json:"id"`
	Kind           string     `json:"kind"`
	Title          string     `json:"title"`
	OriginalTitle  string     `json:"original_title"`
	AltTitles      []string   `json:"-"`
	Year           int        `json:"year"`
	Cover          string     `json:"cover"`
	Banner         string     `json:"banner"`
	Description    string     `json:"description"`
	Genres         []string   `json:"genres"`
	Score          int        `json:"score"` // 0 to 100
	TotalEpisodes  int        `json:"total_episodes"`
	AiredEpisodes  int        `json:"aired_episodes"`
	RuntimeMinutes int        `json:"runtime_minutes"`
	AirStatus      string     `json:"air_status"`
	URL            string     `json:"url"`
	NextAirsAt     *time.Time `json:"next_airs_at"`
	NextEpisode    int        `json:"next_episode"`
	Episodes       []Episode  `json:"-"`
	// IDs holds what other services call this title, keyed like detect.TitlePage.
	IDs map[string]string `json:"-"`
	// KeepTitle leaves the name and cover an item already has. Book databases know works by
	// their original title, which is not what stands on a translated copy.
	KeepTitle bool   `json:"-"`
	SequelID  string `json:"-"`
	// SequelKnown reports whether the provider was asked for a sequel, so that no SequelID means that there is none.
	SequelKnown bool `json:"-"`
	// Anime marks a TV entry that an anime of the same name should win against,
	// such as a live-action remake.
	Anime bool `json:"-"`
}

// Match scores how well the result fits a title, from 0 to 1.
func (r Result) Match(title string) float64 {
	best := detect.Similarity(title, r.Title)
	if r.Kind == detect.KindBook {
		// Databases differ on whether a subtitle belongs to the title.
		short, _, _ := strings.Cut(title, ":")
		own, _, _ := strings.Cut(r.Title, ":")
		return max(best, 0.97*detect.Similarity(short, own))
	}
	best = max(best, detect.Similarity(title, r.OriginalTitle))
	for _, a := range r.AltTitles {
		best = max(best, detect.Similarity(title, a))
	}
	return best
}

// Config holds provider addresses, which tests replace, and the optional TMDB key.
type Config struct {
	AniListURL, TVmazeURL, CinemetaURL, TMDBURL, YouTubeURL, OpenLibraryURL string
	TMDBKey                                                                 string
}

// DefaultConfig points at the public services.
func DefaultConfig() Config {
	return Config{
		AniListURL: "https://graphql.anilist.co", TVmazeURL: "https://api.tvmaze.com",
		CinemetaURL: "https://v3-cinemeta.strem.io", TMDBURL: "https://api.themoviedb.org", YouTubeURL: "https://www.youtube.com",
		OpenLibraryURL: "https://openlibrary.org",
	}
}

// Service queries the providers.
type Service struct {
	cfg    Config
	client *http.Client
	limits map[string]*limiter
}

// New returns a Service.
func New(cfg Config) *Service {
	return &Service{cfg: cfg, client: &http.Client{Timeout: 20 * time.Second}, limits: map[string]*limiter{
		// AniList allows 30 requests a minute at present; the others are far more generous.
		AniList: {gap: 2100 * time.Millisecond, burst: 4}, TVmaze: {gap: 500 * time.Millisecond, burst: 6},
		Cinemeta: {gap: 250 * time.Millisecond, burst: 6}, TMDB: {gap: 100 * time.Millisecond, burst: 10}, YouTube: {gap: 250 * time.Millisecond, burst: 6},
		OpenLibrary: {gap: 1100 * time.Millisecond, burst: 3},
	}}
}

// limiter spaces out requests, allowing short bursts.
type limiter struct {
	mu    sync.Mutex
	gap   time.Duration
	burst int
	next  time.Time
}

func (l *limiter) wait(ctx context.Context) error {
	l.mu.Lock()
	now := time.Now()
	if floor := now.Add(-l.gap * time.Duration(l.burst)); l.next.Before(floor) {
		l.next = floor
	}
	l.next = l.next.Add(l.gap)
	d := l.next.Sub(now)
	l.mu.Unlock()
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (l *limiter) pause(d time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if t := time.Now().Add(d); t.After(l.next) {
		l.next = t
	}
}

func (s *Service) call(ctx context.Context, provider, method, addr string, body, out any, header map[string]string) error {
	lim := s.limits[provider]
	if err := lim.wait(ctx); err != nil {
		return err
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, addr, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "KeepTrack/1.0")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // the address may carry an API key
		}
		return fmt.Errorf("%s: %w", provider, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return ErrNotFound
	case resp.StatusCode == http.StatusTooManyRequests:
		sec, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
		lim.pause(time.Duration(max(sec, 10)) * time.Second)
		return fmt.Errorf("%s is limiting requests, retrying later", provider)
	case resp.StatusCode == http.StatusBadRequest:
		// AniList reports a bad token this way, among real mistakes.
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		if header["Authorization"] != "" && bytes.Contains(b, []byte("Invalid token")) {
			return ErrUnauthorized
		}
		return fmt.Errorf("%s: %w", provider, ErrRejected)
	case resp.StatusCode == http.StatusUnauthorized && header["Authorization"] != "":
		return ErrUnauthorized
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("%s answered %s", provider, resp.Status)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out)
}

// Search finds titles of one kind.
func (s *Service) Search(ctx context.Context, kind, q string) ([]Result, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, nil
	}
	switch kind {
	case detect.KindAnime:
		return s.searchAniList(ctx, q)
	case detect.KindTV:
		return s.searchTVmaze(ctx, q)
	case detect.KindMovie:
		if s.cfg.TMDBKey != "" {
			if r, err := s.searchTMDB(ctx, q); err == nil && len(r) > 0 {
				return r, nil
			}
		}
		return s.searchCinemeta(ctx, q)
	case detect.KindBook:
		return s.searchOpenLibrary(ctx, q)
	}
	return nil, nil
}

// Get loads the full record of one title.
func (s *Service) Get(ctx context.Context, provider, id string) (*Result, error) {
	switch provider {
	case AniList:
		return s.getAniList(ctx, id)
	case TVmaze:
		return s.getTVmaze(ctx, id)
	case Cinemeta:
		return s.getCinemeta(ctx, id)
	case TMDB:
		return s.getTMDB(ctx, id)
	case YouTube:
		return s.getYouTube(ctx, id)
	case OpenLibrary:
		return s.getOpenLibrary(ctx, id)
	}
	return nil, fmt.Errorf("unknown provider %q", provider)
}

const acceptScore = 0.72

// Wanted describes a title to look for.
type Wanted struct {
	Kind string
	// Sure is false when Kind is only a guess, so that other kinds are searched too.
	Sure   bool
	Title  string
	Season int
	// Year and Author are used to tell titles of the same name apart. Both may be empty.
	Year   int
	Author string
}

// fits scores a result between 0 and 1, best first.
func (w Wanted) fits(r Result, rank int) float64 {
	score := r.Match(w.Title) - float64(rank)*0.005
	if r.Kind == w.Kind {
		score += 0.01
	}
	if r.Kind == detect.KindTV && r.Anime && !w.Sure {
		score -= 0.05 // the anime database has better art and per-season entries
	}
	if w.Year > 0 && r.Year > 0 && r.Kind != detect.KindBook { // a book's year depends on the edition
		switch d := w.Year - r.Year; {
		case d == 0:
			score += 0.03
		case d < -1 || d > 1:
			score -= 0.2
		}
	}
	if w.Author != "" && r.Kind == detect.KindBook && r.OriginalTitle != "" {
		if SameAuthor(w.Author, r.OriginalTitle) {
			score += 0.03
		} else {
			score -= 0.2
		}
	}
	return score
}

// SameAuthor reports whether two author lines share a family name.
func SameAuthor(a, b string) bool {
	names := map[string]bool{}
	for one := range strings.SplitSeq(a, ",") {
		if w := strings.Fields(detect.NormTitle(one)); len(w) > 0 {
			names[w[len(w)-1]] = true
		}
	}
	for one := range strings.SplitSeq(b, ",") {
		if w := strings.Fields(detect.NormTitle(one)); len(w) > 0 && names[w[len(w)-1]] {
			return true
		}
	}
	return false
}

var reTitleYear = regexp.MustCompile(`^(.+?)\s*[(\[]((?:19|20)\d{2})[)\]]$`)

// Find picks the title that a site most likely means.
func (s *Service) Find(ctx context.Context, w Wanted) (*Result, error) {
	if m := reTitleYear.FindStringSubmatch(w.Title); m != nil {
		// "The Matrix (1999)" names the film and its year.
		w.Title = m[1]
		if w.Year == 0 {
			w.Year, _ = strconv.Atoi(m[2])
		}
	}
	kinds := []string{w.Kind}
	if !w.Sure {
		switch w.Kind {
		case detect.KindTV, detect.KindAnime:
			kinds = []string{detect.KindTV, detect.KindAnime}
		case detect.KindMovie:
			kinds = []string{detect.KindMovie, detect.KindAnime}
		}
	}
	var best Result
	var bestScore float64
	var firstErr error
	answered := false
	for _, k := range kinds {
		results, err := s.Search(ctx, k, w.Title)
		if err == nil && k == detect.KindBook && w.Author != "" {
			// Common titles need the author to come up at all.
			author, _, _ := strings.Cut(w.Author, ",")
			short, _, _ := strings.Cut(w.Title, ":")
			var more []Result
			if more, err = s.Search(ctx, k, short+" "+author); err == nil {
				results = append(more, results...)
			}
		}
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		answered = true
		for i, r := range results {
			score := w.fits(r, i)
			if score > bestScore {
				best, bestScore = r, score
			}
		}
	}
	// An outage must not turn into a wrong or missing match.
	if firstErr != nil && (!answered || bestScore < 0.95) {
		return nil, firstErr
	}
	if bestScore < acceptScore {
		return nil, ErrNotFound
	}
	full, err := s.Get(ctx, best.Provider, best.ID)
	if err != nil {
		return nil, err
	}
	// Anime databases list each season as its own title.
	if full.Provider == AniList && w.Season > 1 {
		return s.findAnimeSeason(ctx, w.Title, w.Season, full)
	}
	return full, nil
}

// ByIDs loads a title by what other services call it. It returns ErrNotFound
// when none of the ids can be looked up directly.
func (s *Service) ByIDs(ctx context.Context, kind string, ids map[string]string) (*Result, error) {
	try := func(get func(context.Context, string) (*Result, error), id string) (*Result, error) {
		if id == "" {
			return nil, ErrNotFound
		}
		return get(ctx, id)
	}
	var steps []func() (*Result, error)
	switch kind {
	case detect.KindAnime:
		steps = append(steps,
			func() (*Result, error) { return try(s.getAniList, ids["anilist"]) },
			func() (*Result, error) {
				n, err := strconv.Atoi(ids["mal"])
				if err != nil {
					return nil, ErrNotFound
				}
				found, err := s.AnimeByMalID(ctx, []int{n})
				if err != nil {
					return nil, err
				}
				if r, ok := found[n]; ok {
					return &r, nil
				}
				return nil, ErrNotFound
			})
	case detect.KindTV:
		steps = append(steps,
			func() (*Result, error) { return try(s.tvmazeBy("imdb"), ids["imdb"]) },
			func() (*Result, error) { return try(s.tvmazeBy("thetvdb"), ids["tvdb"]) })
	case detect.KindMovie:
		if s.cfg.TMDBKey != "" {
			steps = append(steps, func() (*Result, error) { return try(s.getTMDB, ids["tmdb"]) })
		}
		steps = append(steps, func() (*Result, error) { return try(s.getCinemeta, ids["imdb"]) })
	case detect.KindBook:
		steps = append(steps,
			func() (*Result, error) { return try(s.getOpenLibrary, ids["openlibrary"]) },
			func() (*Result, error) { return try(s.openLibraryByISBN, ids["isbn"]) })
	}
	for _, step := range steps {
		if r, err := step(); !errors.Is(err, ErrNotFound) {
			return r, err
		}
	}
	return nil, ErrNotFound
}

func (s *Service) findAnimeSeason(ctx context.Context, title string, season int, first *Result) (*Result, error) {
	want := fmt.Sprintf("%s season %d", title, season)
	if first.Match(want) >= 0.98 {
		return first, nil
	}
	results, err := s.searchAniList(ctx, want)
	if err != nil {
		return nil, err
	}
	for _, r := range results {
		if r.Match(want) >= 0.95 {
			return s.getAniList(ctx, r.ID)
		}
	}
	cur := first
	for n := 1; n < season; n++ {
		if cur.SequelID == "" {
			return nil, ErrNotFound
		}
		if cur, err = s.getAniList(ctx, cur.SequelID); err != nil {
			return nil, err
		}
	}
	return cur, nil
}

func countAired(eps []Episode, now time.Time) int {
	n := 0
	for _, e := range eps {
		if e.AirsAt != nil && !e.AirsAt.After(now) {
			n++
		}
	}
	return n
}

// Hurry removes the pauses between requests, for tests.
func (s *Service) Hurry() {
	for _, l := range s.limits {
		l.gap = 0
	}
}
