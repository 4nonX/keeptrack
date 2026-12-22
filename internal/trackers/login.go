package trackers

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Pending is a login that the person has started and not finished.
type Pending struct {
	// OpenURL is the page where the person approves the connection.
	OpenURL string `json:"open_url"`
	// UserCode is what the person types there, for services that work with codes.
	UserCode  string    `json:"user_code"`
	ExpiresAt time.Time `json:"expires_at"`

	Secret      string    `json:"secret"` // device code, or the PKCE verifier
	State       string    `json:"state"`
	RedirectURI string    `json:"redirect_uri"`
	Interval    int       `json:"interval"`
	NextPollAt  time.Time `json:"next_poll_at"`
}

// Waiting reports whether the server has to keep asking the service for the outcome.
func (p Pending) Waiting() bool { return p.UserCode != "" }

// ErrPending means that the person has not approved the connection yet.
var ErrPending = errors.New("not approved yet")

func random(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// RedirectPath is the page of the web app to which MyAnimeList sends the person back.
const RedirectPath = "/connect/myanimelist"

// Start begins a login. origin is the address of the web app, such as "http://nas:8080".
func (s *Set) Start(ctx context.Context, service string, app App, origin string) (Pending, error) {
	switch service {
	case AniList:
		q := url.Values{"client_id": {app.ClientID}, "response_type": {"token"}}
		return Pending{OpenURL: s.cfg.AniListURL + "/api/v2/oauth/authorize?" + q.Encode(), ExpiresAt: time.Now().Add(time.Hour)}, nil
	case MyAnimeList:
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return Pending{}, UserError("Open KeepTrack under its http or https address and try again.")
		}
		p := Pending{Secret: random(64), State: random(16), RedirectURI: u.Scheme + "://" + u.Host + RedirectPath, ExpiresAt: time.Now().Add(time.Hour)}
		// MyAnimeList supports only the plain method, where the challenge is the verifier.
		q := url.Values{"response_type": {"code"}, "client_id": {app.ClientID}, "code_challenge": {p.Secret}, "code_challenge_method": {"plain"},
			"state": {p.State}, "redirect_uri": {p.RedirectURI}}
		p.OpenURL = s.cfg.MALAuthURL + "/v1/oauth2/authorize?" + q.Encode()
		return p, nil
	case Trakt:
		return s.startDevice(ctx, request{service: Trakt, method: http.MethodPost, url: s.cfg.TraktAuthURL + "/oauth/device/code",
			header: traktHeader(app), json: map[string]string{"client_id": app.ClientID}})
	case Simkl:
		return s.startDevice(ctx, request{service: Simkl, method: http.MethodPost, url: s.simklURL(app, "/oauth2/device", nil),
			form: url.Values{"client_id": {app.ClientID}, "scope": {"media:read media:write"}}})
	}
	return Pending{}, UserError("This service has no login.")
}

func (s *Set) startDevice(ctx context.Context, r request) (Pending, error) {
	var out struct {
		DeviceCode              string `json:"device_code"`
		UserCode                string `json:"user_code"`
		VerificationURL         string `json:"verification_url"`
		VerificationURI         string `json:"verification_uri"`
		VerificationURIComplete string `json:"verification_uri_complete"`
		ExpiresIn               int    `json:"expires_in"`
		Interval                int    `json:"interval"`
	}
	if _, err := s.do(ctx, r, &out); err != nil {
		if c := statusOf(err); c >= 400 && c < 500 && c != http.StatusTooManyRequests {
			return Pending{}, UserError("The service did not accept that client ID. Copy it again from the page of your app there.")
		}
		return Pending{}, err
	}
	open := out.VerificationURIComplete
	if open == "" {
		open = out.VerificationURL + out.VerificationURI
	}
	if u, err := url.Parse(open); err != nil || (u.Scheme != "https" && u.Scheme != "http") || out.DeviceCode == "" || out.UserCode == "" {
		return Pending{}, errors.New(r.service + " sent an incomplete login")
	}
	p := Pending{OpenURL: open, UserCode: out.UserCode, Secret: out.DeviceCode, Interval: max(out.Interval, 1), ExpiresAt: time.Now().Add(time.Duration(max(out.ExpiresIn, 60)) * time.Second)}
	p.NextPollAt = time.Now().Add(time.Duration(p.Interval) * time.Second)
	return p, nil
}

// Poll asks whether a login with a code was approved. It returns ErrPending
// while it wasn't, after moving p.NextPollAt.
func (s *Set) Poll(ctx context.Context, service string, app App, p *Pending) (Tokens, error) {
	if time.Now().After(p.ExpiresAt) {
		return Tokens{}, UserError("The code ran out. Start again for a new one.")
	}
	var out tokenAnswer
	var err error
	if service == Trakt {
		_, err = s.do(ctx, request{service: Trakt, method: http.MethodPost, url: s.cfg.TraktAuthURL + "/oauth/device/token", header: traktHeader(app),
			json: map[string]string{"code": p.Secret, "client_id": app.ClientID, "client_secret": app.ClientSecret}}, &out)
	} else {
		form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "client_id": {app.ClientID}, "device_code": {p.Secret}}
		if app.ClientSecret != "" {
			form.Set("client_secret", app.ClientSecret)
		}
		_, err = s.do(ctx, request{service: Simkl, method: http.MethodPost, url: s.simklURL(app, "/oauth2/token", nil), form: form}, &out)
	}
	if err == nil {
		return out.tokens(Tokens{})
	}
	defer func() { p.NextPollAt = time.Now().Add(time.Duration(p.Interval) * time.Second) }()
	var se *statusError
	if !errors.As(err, &se) || se.code >= 500 {
		return Tokens{}, ErrPending // an outage; the code stays valid
	}
	var named struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(se.body, &named) // Trakt sends no body, its status codes say it all
	switch {
	case named.Error == "slow_down" || se.code == http.StatusTooManyRequests:
		p.Interval += 5
		return Tokens{}, ErrPending
	case named.Error == "authorization_pending" || (service == Trakt && se.code == http.StatusBadRequest):
		return Tokens{}, ErrPending
	case named.Error == "access_denied" || se.code == http.StatusTeapot:
		return Tokens{}, UserError("The connection was declined on the service's page.")
	case named.Error == "expired_token" || se.code == http.StatusGone:
		return Tokens{}, UserError("The code ran out. Start again for a new one.")
	case se.code == http.StatusUnauthorized || se.code == http.StatusForbidden:
		return Tokens{}, UserError("The service did not accept the client ID or secret. Copy them again from the page of your app there.")
	}
	return Tokens{}, UserError("The service refused the code. Start again for a new one.")
}

// Finish ends a login with what the person brought back: the token that AniList
// shows, or the address to which MyAnimeList led.
func (s *Set) Finish(ctx context.Context, service string, app App, p Pending, answer string) (Tokens, error) {
	answer = strings.TrimSpace(answer)
	if time.Now().After(p.ExpiresAt) {
		return Tokens{}, UserError("That took more than an hour. Start again.")
	}
	switch service {
	case AniList:
		// Some people copy the whole address, which holds the token too.
		if _, frag, ok := strings.Cut(answer, "#"); ok {
			if q, err := url.ParseQuery(frag); err == nil && q.Get("access_token") != "" {
				answer = q.Get("access_token")
			}
		}
		if answer == "" || strings.ContainsAny(answer, " \n\t") {
			return Tokens{}, UserError("Paste the token that AniList shows after you approve.")
		}
		return Tokens{Access: answer}, nil
	case MyAnimeList:
		u, err := url.Parse(answer)
		if err != nil {
			return Tokens{}, UserError("That is not the address MyAnimeList led to.")
		}
		q := u.Query()
		if q.Get("error") != "" {
			return Tokens{}, UserError("The connection was declined on MyAnimeList.")
		}
		if q.Get("code") == "" || q.Get("state") != p.State {
			return Tokens{}, UserError("That address does not belong to this login. Start again.")
		}
		form := url.Values{"client_id": {app.ClientID}, "grant_type": {"authorization_code"}, "code": {q.Get("code")}, "redirect_uri": {p.RedirectURI}, "code_verifier": {p.Secret}}
		if app.ClientSecret != "" {
			form.Set("client_secret", app.ClientSecret)
		}
		var out tokenAnswer
		if _, err := s.do(ctx, request{service: MyAnimeList, method: http.MethodPost, url: s.cfg.MALAuthURL + "/v1/oauth2/token", form: form}, &out); err != nil {
			if c := statusOf(err); c >= 400 && c < 500 && c != http.StatusTooManyRequests {
				return Tokens{}, UserError("MyAnimeList did not accept the login. Check the client ID, the secret and the redirect address of your app there.")
			}
			return Tokens{}, err
		}
		return out.tokens(Tokens{})
	}
	return Tokens{}, UserError("This service has no such step.")
}

// Who returns the account name behind a new login, which also proves that it works.
func (s *Set) Who(ctx context.Context, service string, a *Account) (string, error) {
	switch service {
	case AniList:
		return aniList{s}.who(ctx, a)
	case MyAnimeList:
		return myAnimeList{s}.who(ctx, a)
	case Trakt:
		return trakt{s}.who(ctx, a)
	case Simkl:
		return simkl{s}.who(ctx, a)
	}
	return "", UserError("This service has no login.")
}
