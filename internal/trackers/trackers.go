// Package trackers talks to other places that keep lists of what somebody
// watched or read. It knows their formats and logins, not the library.
package trackers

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

	"keeptrack/internal/meta"
)

// The services, by the names under which connections are stored.
const (
	AniList     = "anilist"
	MyAnimeList = "myanimelist"
	Trakt       = "trakt"
	Simkl       = "simkl"
	Letterboxd  = "letterboxd"
	Goodreads   = "goodreads"
)

// Statuses, as the library stores them.
const (
	Planned   = "planned"
	Watching  = "watching"
	Paused    = "paused"
	Completed = "completed"
	Dropped   = "dropped"
)

// ErrExpired means that the person has to connect the account again.
var ErrExpired = errors.New("the service no longer accepts this connection")

// UserError is a problem worded for the person who set up the connection.
type UserError string

func (e UserError) Error() string { return string(e) }

// ErrSpent marks a login that the service turned down for good, so that the person has to start again.
var ErrSpent = errors.New("the login can't be finished")

// ErrLate is the end of a login that the person brought back after its time.
var ErrLate = errors.Join(UserError("That took more than an hour. Start again."), ErrSpent)

// State is the part of an entry that is kept the same on both sides.
type State struct {
	Status  string `json:"status"`
	Season  int    `json:"season"`
	Episode int    `json:"episode"`
	Rating  int    `json:"rating"` // 0 means none
	// Rewatches counts how often the title was finished again after the first time.
	Rewatches int `json:"rewatches,omitempty"`
	// Rewatching means that the progress belongs to another round, and the title was finished before.
	Rewatching bool `json:"rewatching,omitempty"`
}

// Further reports whether s is at a later episode than o.
func (s State) Further(o State) bool {
	return s.Season > o.Season || (s.Season == o.Season && s.Episode > o.Episode)
}

// Entry is one title on another service, or in a file from one.
type Entry struct {
	// Key identifies the entry within its service.
	Key  string
	Kind string
	// IDs is keyed like meta.Result.IDs.
	IDs    map[string]string
	Title  string
	Author string
	Year   int
	State
	// Total is the number of episodes or pages, 0 when unknown.
	Total      int
	Notes      string
	Tags       []string
	Favorite   bool
	Cover      string
	URL        string
	FinishedAt *time.Time
	// Media is set when the service also delivered the full title details.
	Media *meta.Result
}

// Number is an episode's place in a show.
type Number struct{ Season, Episode int }

// Change is what the library wants a service to know about one title.
type Change struct {
	Kind        string
	IDs         map[string]string
	Title       string
	Year        int
	Now, Before State // Before is empty for a title that the service does not list
	SeenAt      *time.Time
	// Episodes were watched since Before, oldest first.
	Episodes []Number
}

// App is the application that a person registered with a service.
type App struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

// Tokens are what a service hands out after a login.
type Tokens struct {
	Access    string    `json:"access"`
	Refresh   string    `json:"refresh"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Account is one connected account or followed profile.
type Account struct {
	Name   string
	App    App
	Tokens Tokens
	// Save keeps renewed tokens. Some services accept each refresh token only once.
	Save func(context.Context, Tokens) error
}

// Reader reads what a service lists.
type Reader interface {
	// Pull returns entries that are new or changed since cursor, or all of them.
	Pull(ctx context.Context, a *Account, cursor string) (entries []Entry, next string, err error)
}

// Writer also accepts changes.
type Writer interface {
	Reader
	// Key returns the entry key of a title, which is empty when only the service
	// knows it. ok is false when the service has no place for the title.
	Key(kind string, ids map[string]string) (key string, ok bool)
	// Push sends a change and returns what the service lists afterwards.
	Push(ctx context.Context, a *Account, c Change) (State, error)
	// GoesBack reports whether a lower progress or an earlier status on the service
	// is a decision. Services that only collect plays never mean it.
	GoesBack() bool
}

// Config holds the services' addresses, which tests replace.
type Config struct {
	AniListURL, MALAuthURL, MALURL, TraktAuthURL, TraktURL, SimklURL, LetterboxdURL, GoodreadsURL string
	Version                                                                                       string
}

// DefaultConfig points at the public services.
func DefaultConfig() Config {
	return Config{AniListURL: "https://anilist.co", MALAuthURL: "https://myanimelist.net", MALURL: "https://api.myanimelist.net",
		TraktAuthURL: "https://auth.trakt.tv", TraktURL: "https://api.trakt.tv", SimklURL: "https://api.simkl.com",
		LetterboxdURL: "https://letterboxd.com", GoodreadsURL: "https://www.goodreads.com", Version: "1"}
}

// At points every service at one address, for tests.
func (c Config) At(base string) Config {
	base = strings.TrimSuffix(base, "/")
	return Config{AniListURL: base + "/anilist-site", MALAuthURL: base + "/mal-site", MALURL: base + "/mal", TraktAuthURL: base + "/trakt-auth", TraktURL: base + "/trakt",
		SimklURL: base + "/simkl", LetterboxdURL: base + "/letterboxd", GoodreadsURL: base + "/goodreads", Version: c.Version}
}

// Set holds a client for each service.
type Set struct {
	cfg  Config
	meta *meta.Service
	http *http.Client
	// stay is like http, but shows redirects instead of following them.
	stay *http.Client
	gaps map[string]*gap
}

// New returns the clients. AniList requests share the limit of the title lookups.
func New(cfg Config, m *meta.Service) *Set {
	stay := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &Set{cfg: cfg, meta: m, http: &http.Client{Timeout: 40 * time.Second}, stay: stay, gaps: map[string]*gap{
		MyAnimeList: {every: 500 * time.Millisecond}, Trakt: {every: 1100 * time.Millisecond}, Simkl: {every: 1100 * time.Millisecond},
		Letterboxd: {every: 2 * time.Second}, Goodreads: {every: 2 * time.Second},
	}}
}

// Hurry removes the pauses between requests, for tests.
func (s *Set) Hurry() {
	for _, g := range s.gaps {
		g.every = 0
	}
}

// Reader returns the client of a service, or nil for an unknown one.
func (s *Set) Reader(service string) Reader {
	switch service {
	case Letterboxd:
		return letterboxd{s}
	case Goodreads:
		return goodreads{s}
	}
	if w := s.Writer(service); w != nil {
		return w
	}
	return nil
}

// Writer returns the client of a service that accepts changes, or nil.
func (s *Set) Writer(service string) Writer {
	switch service {
	case AniList:
		return aniList{s}
	case MyAnimeList:
		return myAnimeList{s}
	case Trakt:
		return trakt{s}
	case Simkl:
		return simkl{s}
	}
	return nil
}

// gap keeps requests to one service apart.
type gap struct {
	mu    sync.Mutex
	every time.Duration
	next  time.Time
}

func (g *gap) wait(ctx context.Context) error {
	g.mu.Lock()
	now := time.Now()
	at := now
	if g.next.After(now) {
		at = g.next
	}
	g.next = at.Add(g.every)
	g.mu.Unlock()
	t := time.NewTimer(at.Sub(now))
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// statusError is an answer other than success.
type statusError struct {
	service string
	code    int
	body    []byte
}

func (e *statusError) Error() string {
	return fmt.Sprintf("%s answered %d %s", e.service, e.code, http.StatusText(e.code))
}

func statusOf(err error) int {
	var e *statusError
	if errors.As(err, &e) {
		return e.code
	}
	return 0
}

type request struct {
	service, method, url string
	header               map[string]string
	form                 url.Values
	json                 any
	stay                 bool // a redirect is the answer, and arrives as a statusError
}

const maxAnswer = 64 << 20

// do sends a request. out may be nil, a *[]byte for the raw answer, or a JSON target.
func (s *Set) do(ctx context.Context, r request, out any) (http.Header, error) {
	if err := s.gaps[r.service].wait(ctx); err != nil {
		return nil, err
	}
	var body io.Reader
	contentType := ""
	switch {
	case r.form != nil:
		body, contentType = strings.NewReader(r.form.Encode()), "application/x-www-form-urlencoded"
	case r.json != nil:
		b, err := json.Marshal(r.json)
		if err != nil {
			return nil, err
		}
		body, contentType = bytes.NewReader(b), "application/json"
	}
	req, err := http.NewRequestWithContext(ctx, r.method, r.url, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "KeepTrack/"+s.cfg.Version)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range r.header {
		req.Header.Set(k, v)
	}
	client := s.http
	if r.stay {
		client = s.stay
	}
	resp, err := client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // addresses can carry keys, which don't belong in a log
		}
		return nil, fmt.Errorf("%s: %w", r.service, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", r.service, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return resp.Header, &statusError{r.service, resp.StatusCode, data}
	}
	switch out := out.(type) {
	case nil:
	case *[]byte:
		*out = data
	default:
		if len(bytes.TrimSpace(data)) == 0 {
			return resp.Header, nil
		}
		if err := json.Unmarshal(data, out); err != nil {
			return nil, fmt.Errorf("%s sent something unreadable: %w", r.service, err)
		}
	}
	return resp.Header, nil
}

// authorized sends a request with the account's token, renewing it when needed.
func (s *Set) authorized(ctx context.Context, a *Account, r request, renew func(context.Context, *Account) error, out any) (http.Header, error) {
	refresh := func() error {
		if a.Tokens.Refresh == "" {
			return ErrExpired
		}
		err := renew(ctx, a)
		if c := statusOf(err); c == http.StatusBadRequest || c == http.StatusUnauthorized || c == http.StatusForbidden {
			return ErrExpired
		}
		return err
	}
	fresh := false
	if !a.Tokens.ExpiresAt.IsZero() && time.Until(a.Tokens.ExpiresAt) < 5*time.Minute {
		if err := refresh(); err != nil {
			return nil, err
		}
		fresh = true
	}
	if r.header == nil {
		r.header = map[string]string{}
	}
	r.header["Authorization"] = "Bearer " + a.Tokens.Access
	h, err := s.do(ctx, r, out)
	if statusOf(err) == http.StatusUnauthorized && !fresh {
		if err := refresh(); err != nil {
			return nil, err
		}
		r.header["Authorization"] = "Bearer " + a.Tokens.Access
		h, err = s.do(ctx, r, out)
	}
	if statusOf(err) == http.StatusUnauthorized {
		return nil, ErrExpired
	}
	return h, err
}

// tokenAnswer is the common shape of an OAuth token response.
type tokenAnswer struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
}

func (t tokenAnswer) tokens(old Tokens) (Tokens, error) {
	if t.AccessToken == "" {
		return old, errors.New("the service sent no token")
	}
	n := Tokens{Access: t.AccessToken, Refresh: t.RefreshToken}
	if n.Refresh == "" {
		n.Refresh = old.Refresh
	}
	if t.ExpiresIn > 0 {
		n.ExpiresAt = time.Now().Add(time.Duration(t.ExpiresIn) * time.Second)
	}
	return n, nil
}

func (a *Account) renewed(ctx context.Context, t tokenAnswer) error {
	n, err := t.tokens(a.Tokens)
	if err != nil {
		return err
	}
	a.Tokens = n
	return a.Save(ctx, n)
}

// flexID reads an id that a service may send as a number or as a text.
type flexID string

func (f *flexID) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "null" || s == "0" {
		s = ""
	}
	*f = flexID(s)
	return nil
}

func number(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

// put stores an id unless it is empty.
func put(ids map[string]string, key, value string) {
	if value != "" {
		ids[key] = value
	}
}

// Refused reports whether a service turned down one title in a way that asking again won't change.
func Refused(err error) bool {
	c := statusOf(err)
	return errors.Is(err, ErrUnknownTitle) || errors.Is(err, meta.ErrNotFound) || errors.Is(err, meta.ErrRejected) || c == http.StatusBadRequest || c == http.StatusNotFound || c == http.StatusUnprocessableEntity
}
