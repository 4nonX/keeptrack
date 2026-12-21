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
)

// Airing states.
const (
	Upcoming = "upcoming"
	Airing   = "airing"
	Ended    = "ended"
)

// ErrNotFound means that the provider answered and has no such title.
var ErrNotFound = errors.New("title not found")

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
	MalID          int        `json:"-"`
	SequelID       string     `json:"-"`
	// Anime marks a TV entry that an anime of the same name should win against,
	// such as a live-action remake.
	Anime bool `json:"-"`
}

// Match scores how well the result fits a title, from 0 to 1.
func (r Result) Match(title string) float64 {
	best := max(detect.Similarity(title, r.Title), detect.Similarity(title, r.OriginalTitle))
	for _, a := range r.AltTitles {
		best = max(best, detect.Similarity(title, a))
	}
	return best
}

// Config holds provider addresses, which tests replace, and the optional TMDB key.
type Config struct {
	AniListURL, TVmazeURL, CinemetaURL, TMDBURL, YouTubeURL string
	TMDBKey                                                 string
}

// DefaultConfig points at the public services.
func DefaultConfig() Config {
	return Config{
		AniListURL: "https://graphql.anilist.co", TVmazeURL: "https://api.tvmaze.com",
		CinemetaURL: "https://v3-cinemeta.strem.io", TMDBURL: "https://api.themoviedb.org", YouTubeURL: "https://www.youtube.com",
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
	}
	return nil, fmt.Errorf("unknown provider %q", provider)
}

const acceptScore = 0.72

// Find picks the title that a site most likely means. When sure is false, kind is
// only a guess and other kinds are searched too.
func (s *Service) Find(ctx context.Context, kind string, sure bool, title string, season int) (*Result, error) {
	kinds := []string{kind}
	if !sure {
		switch kind {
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
		results, err := s.Search(ctx, k, title)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		answered = true
		for i, r := range results {
			score := r.Match(title) - float64(i)*0.005
			if k == kind {
				score += 0.01
			}
			if k == detect.KindTV && r.Anime && !sure {
				score -= 0.05 // the anime database has better art and per-season entries
			}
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
	if full.Provider == AniList && season > 1 {
		return s.findAnimeSeason(ctx, title, season, full)
	}
	return full, nil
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
