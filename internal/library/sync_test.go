package library

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"keeptrack/internal/detect"
	"keeptrack/internal/fakes"
	"keeptrack/internal/trackers"
)

func conn(t *testing.T, l *Library, service string) Connection {
	t.Helper()
	all, err := l.Connections(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range all {
		if c.Service == service {
			return c
		}
	}
	t.Fatalf("%s is not connected", service)
	return Connection{}
}

// round runs one full sync the way the background loop does.
func round(t *testing.T, l *Library, service string) Connection {
	t.Helper()
	ctx := context.Background()
	settle(t, l)
	if err := l.SyncNow(ctx, service); err != nil {
		t.Fatal(err)
	}
	c, err := l.loadConnection(ctx, service)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.serveConnection(ctx, c); err != nil {
		t.Fatal(err)
	}
	settle(t, l)
	return conn(t, l, service)
}

// login connects a service the way a person would.
func login(t *testing.T, l *Library, f *fakes.Services, service string) {
	t.Helper()
	ctx := context.Background()
	in := ConnectRequest{Push: true, Origin: "http://nas:8080"}
	in.ClientID = map[string]string{"anilist": "123", "myanimelist": "mal-client", "trakt": "trakt-client", "simkl": "simkl-client"}[service]
	if service == trackers.Trakt {
		in.ClientSecret = "trakt-secret"
	}
	if err := l.Connect(ctx, service, in); err != nil {
		t.Fatal(err)
	}
	c := conn(t, l, service)
	if c.State != connPending || c.OpenURL == "" {
		t.Fatalf("%+v", c)
	}
	switch service {
	case trackers.AniList:
		if err := l.FinishConnect(ctx, service, "wrong"); err == nil {
			t.Fatal("a wrong token was accepted")
		}
		if err := l.FinishConnect(ctx, service, "https://anilist.co/api/v2/oauth/pin#access_token=access-0&token_type=Bearer"); err != nil {
			t.Fatal(err)
		}
	case trackers.MyAnimeList:
		stay := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		resp, err := stay.Get(c.OpenURL)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		back := resp.Header.Get("Location")
		if !strings.HasPrefix(back, "http://nas:8080/connect/myanimelist?") {
			t.Fatalf("sent to %q", back)
		}
		u, _ := url.Parse(back)
		q := u.Query()
		q.Set("state", "forged")
		if err := l.FinishConnect(ctx, service, "http://nas:8080/connect/myanimelist?"+q.Encode()); err == nil {
			t.Fatal("a forged state was accepted")
		}
		if err := l.FinishConnect(ctx, service, back); err != nil {
			t.Fatal(err)
		}
	default:
		if c.UserCode != "ABCD-1234" {
			t.Fatalf("%+v", c)
		}
		for range 2 {
			raw, err := l.loadConnection(ctx, service)
			if err != nil {
				t.Fatal(err)
			}
			raw.Pending.NextPollAt = time.Time{}
			if err := l.pollLogin(ctx, raw); err != nil {
				t.Fatal(err)
			}
		}
	}
	if c := conn(t, l, service); c.State != connActive {
		t.Fatalf("not connected: %+v", c)
	}
}

func TestAniListBothWays(t *testing.T) {
	l, f := setup(t)
	ctx := context.Background()
	a := f.Accounts
	a.AniList[3] = &fakes.Listed{Status: fakes.Watching, Progress: 9, Rating: 8}
	a.AniList[1] = &fakes.Listed{Status: fakes.Watching, Progress: 4}
	// Further along here than there, and one title that only exists here.
	capture(t, l, Capture{Mode: ModeWatched, Page: detect.Page{URL: "https://anime.example/f/10", Title: "Sousou no Frieren Episode 10"}})
	capture(t, l, Capture{Mode: ModeWatched, Page: detect.Page{URL: "https://anime.example/h/2", Title: "Hero Story Episode 2"}})
	settle(t, l)
	login(t, l, f, "anilist")
	c := round(t, l, "anilist")
	if c.Account != "sam-ani" || c.LastError != "" || c.LastSyncAt == nil || c.Sent != 2 {
		t.Fatalf("%+v", c)
	}
	got := byTitle(t, l)
	if m := got["Mushishi"]; m == nil || m.ProgressEpisode != 9 || *m.Rating != 8 || m.Status != Watching {
		t.Fatalf("%+v", m)
	}
	if a.AniList[1].Progress != 10 || a.AniList[4] == nil || a.AniList[4].Progress != 2 {
		t.Fatalf("%+v %+v", a.AniList[1], a.AniList[4])
	}

	// A quiet round sends nothing.
	before := a.Writes["anilist"]
	if c = round(t, l, "anilist"); a.Writes["anilist"] != before {
		t.Fatal("unchanged titles were sent again")
	}

	// A change there arrives here, in both directions of progress.
	a.AniList[3].Progress, a.AniList[3].Rating, a.AniList[3].Status = 7, 6, fakes.Paused
	round(t, l, "anilist")
	if m := byTitle(t, l)["Mushishi"]; m.ProgressEpisode != 7 || *m.Rating != 6 || m.Status != Paused {
		t.Fatalf("%+v", m)
	}
	if a.Writes["anilist"] != before {
		t.Fatal("a received change was sent back")
	}

	// Changes on both sides: the further progress wins, and so does the rating given here.
	a.AniList[3].Progress, a.AniList[3].Rating = 12, 5
	eight, nine := 8, 9
	if _, err := l.Update(ctx, got["Mushishi"].ID, Patch{ProgressEpisode: &eight, Rating: &nine}); err != nil {
		t.Fatal(err)
	}
	round(t, l, "anilist")
	if m := byTitle(t, l)["Mushishi"]; m.ProgressEpisode != 12 || *m.Rating != 9 || a.AniList[3].Progress != 12 || a.AniList[3].Rating != 9 {
		t.Fatalf("%+v %+v", m, a.AniList[3])
	}

	// Deleting here deletes nothing there and does not come back.
	if err := l.Delete(ctx, got["Mushishi"].ID); err != nil {
		t.Fatal(err)
	}
	a.AniList[3].Progress = 13
	round(t, l, "anilist")
	if byTitle(t, l)["Mushishi"] != nil || a.AniList[3] == nil {
		t.Fatal("a deleted title came back")
	}

	// An expired token asks for a new login, which picks up where it stopped.
	a.Expire = true
	if c = round(t, l, "anilist"); c.State != connExpired || c.LastError == "" {
		t.Fatalf("%+v", c)
	}
	if err := l.Connect(ctx, "anilist", ConnectRequest{App: trackers.App{ClientID: "123"}, Push: true}); err != nil {
		t.Fatal(err)
	}
	if err := l.FinishConnect(ctx, "anilist", "access-1"); err != nil {
		t.Fatal(err)
	}
	if round(t, l, "anilist"); byTitle(t, l)["Mushishi"] != nil {
		t.Fatal("a deleted title came back after a new login")
	}
}

func TestMyAnimeList(t *testing.T) {
	l, f := setup(t)
	a := f.Accounts
	a.MAL[103] = &fakes.Listed{Title: "Mushishi", Status: fakes.Completed, Progress: 26, Rating: 10}
	a.MAL[777] = &fakes.Listed{Title: "Unlisted Anime", Status: fakes.Planned}
	capture(t, l, Capture{Mode: ModeWatched, Page: detect.Page{URL: "https://anime.example/f/3", Title: "Sousou no Frieren Episode 3"}})
	settle(t, l)
	login(t, l, f, "myanimelist")
	a.Expire = true // the login is renewed on the way
	c := round(t, l, "myanimelist")
	if c.State != connActive || c.Account != "sam-mal" || a.Refreshes != 1 || a.MAL[101] == nil || a.MAL[101].Progress != 3 || a.MAL[101].Status != fakes.Watching {
		t.Fatalf("%+v refreshes %d list %+v", c, a.Refreshes, a.MAL[101])
	}
	got := byTitle(t, l)
	if m := got["Mushishi"]; m == nil || m.Status != Completed || m.ProviderID != "3" || got["Unlisted Anime"] == nil {
		t.Fatalf("%v", got)
	}
	// Without permission to send, changes stay here.
	if err := l.SetPush(context.Background(), "myanimelist", false); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Advance(context.Background(), got["Frieren: Beyond Journey's End"].ID, 1); err != nil {
		t.Fatal(err)
	}
	if round(t, l, "myanimelist"); a.MAL[101].Progress != 3 {
		t.Fatal("sent although sending is off")
	}
}

func TestTraktAndSimkl(t *testing.T) {
	for _, service := range []string{"trakt", "simkl"} {
		t.Run(service, func(t *testing.T) {
			l, f := setup(t)
			ctx := context.Background()
			a := f.Accounts
			list := a.Trakt
			if service == "simkl" {
				list = a.Simkl
			}
			list[1] = &fakes.Listed{Kind: "shows", Title: "Dark", Year: 2017, Status: fakes.Watching, IDs: map[string]any{"tvdb": 334824, "imdb": "tt5753856"}, Seen: map[[2]int]int{{1, 1}: 1, {1, 2}: 1}}
			capture(t, l, Capture{Mode: ModeWatched, Page: detect.Page{URL: "https://films.example/movie/the-matrix", Title: "The Matrix (1999)", OGType: "video.movie"}})
			settle(t, l)
			login(t, l, f, service)
			c := round(t, l, service)
			dark, matrix := byTitle(t, l)["Dark"], (*fakes.Listed)(nil)
			for _, e := range list {
				if e.Kind == "movies" {
					matrix = e
				}
			}
			if c.LastError != "" || dark == nil || dark.ProgressEpisode != 2 || dark.Provider != "tvmaze" || matrix == nil || matrix.Status != fakes.Completed {
				t.Fatalf("%+v dark %+v matrix %+v", c, dark, matrix)
			}
			page := map[string]string{"simkl": "https://simkl.com/tv/1"}[service]
			if d, err := l.Detail(ctx, dark.ID); err != nil || d.SimklURL != page {
				t.Fatalf("%v: %q, want %q", err, d.SimklURL, page)
			}

			// Two more episodes, over the end of a season, and a rating.
			one, two, seven := 1, 2, 7
			if _, err := l.Update(ctx, dark.ID, Patch{ProgressSeason: &two, ProgressEpisode: &one, Rating: &seven}); err != nil {
				t.Fatal(err)
			}
			round(t, l, service)
			seen := list[1].Seen
			if len(seen) != 4 || seen[[2]int{1, 3}] != 1 || seen[[2]int{2, 1}] != 1 || seen[[2]int{1, 1}] != 1 || list[1].Rating != 7 {
				t.Fatalf("%+v", list[1])
			}
			writes := a.Writes[service]
			round(t, l, service)
			round(t, l, service)
			if a.Writes[service] != writes {
				t.Fatal("the same plays were sent again")
			}
			// Going back here is not sent, and what the service has does not undo it.
			if _, err := l.Update(ctx, dark.ID, Patch{ProgressSeason: &one, ProgressEpisode: &one}); err != nil {
				t.Fatal(err)
			}
			round(t, l, service)
			round(t, l, service)
			if it, _ := l.Get(ctx, dark.ID); it.ProgressSeason != 1 || it.ProgressEpisode != 1 || len(list[1].Seen) != 4 {
				t.Fatalf("%+v %+v", it, list[1])
			}
			// Deleted and added again: old plays are not doubled.
			if err := l.Delete(ctx, dark.ID); err != nil {
				t.Fatal(err)
			}
			round(t, l, service)
			if byTitle(t, l)["Dark"] != nil {
				t.Fatal("a deleted show came back")
			}
			it, err := l.Add(ctx, "tvmaze", "17861", Completed)
			if err != nil {
				t.Fatal(err)
			}
			round(t, l, service)
			for ep, plays := range list[1].Seen {
				if plays != 1 {
					t.Fatalf("episode %v counted %d times", ep, plays)
				}
			}
			if service == "trakt" && len(list[1].Seen) != 5 {
				t.Fatalf("%+v", list[1])
			}
			// Further plays there arrive here.
			if err := l.Delete(ctx, it.ID); err != nil {
				t.Fatal(err)
			}
			// Tokens stay out of everything a browser or a backup gets.
			b, err := l.Export(ctx)
			if err != nil {
				t.Fatal(err)
			}
			all, _ := l.Connections(ctx)
			for _, v := range []any{b, all} {
				if raw, _ := json.Marshal(v); strings.Contains(string(raw), "access-") || strings.Contains(string(raw), "-secret") {
					t.Fatalf("a token leaked: %s", raw)
				}
			}
			if err := l.Disconnect(ctx, service); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSimklAnime(t *testing.T) {
	l, f := setup(t)
	a := f.Accounts
	a.Simkl[5] = &fakes.Listed{Kind: "shows", Title: "Mushishi", Status: fakes.Paused, Rating: 9, IDs: map[string]any{"mal": "103", "tvdb": 1}, Seen: map[[2]int]int{{1, 1}: 1, {1, 2}: 1}}
	capture(t, l, Capture{Mode: ModeWatched, Page: detect.Page{URL: "https://anime.example/f/3", Title: "Sousou no Frieren Episode 3"}})
	settle(t, l)
	login(t, l, f, "simkl")
	round(t, l, "simkl")
	got := byTitle(t, l)
	if m := got["Mushishi"]; m == nil || m.Kind != detect.KindAnime || m.ProgressEpisode != 2 || m.Status != Paused || m.ProviderID != "3" {
		t.Fatalf("%+v", m)
	} else if d, err := l.Detail(context.Background(), m.ID); err != nil || d.SimklURL != "https://simkl.com/anime/5" {
		t.Fatalf("%v: %+v", err, d)
	}
	var sent *fakes.Listed
	for id, e := range a.Simkl {
		if id != 5 {
			sent = e
		}
	}
	if sent == nil || len(sent.Seen) != 3 || sent.Seen[[2]int{1, 3}] != 1 || sent.Status != fakes.Watching {
		t.Fatalf("%+v", sent)
	}
}

func TestFollowedProfiles(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	if err := l.Connect(ctx, "letterboxd", ConnectRequest{Profile: "https://letterboxd.com/Sam/films/"}); err != nil {
		t.Fatal(err)
	}
	if err := l.Connect(ctx, "goodreads", ConnectRequest{Profile: "https://www.goodreads.com/user/show/42-sam"}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		round(t, l, "letterboxd")
		round(t, l, "goodreads")
	}
	items, _ := l.List(ctx)
	got := byTitle(t, l)
	if m := got["The Matrix"]; len(items) != 4 || m == nil || m.Status != Completed || *m.Rating != 9 || m.ProviderID != "tt0133093" {
		t.Fatalf("%d %+v", len(items), m)
	}
	if d := got["Dune"]; d == nil || *d.Rating != 10 || d.TotalEpisodes != 592 || d.CompletedAt != nil || d.IDs["goodreads"] != "44767458" || got["The World's Own"] == nil || got["Dune Messiah"].Status != Planned {
		t.Fatalf("%+v", d)
	}
	if c := conn(t, l, "goodreads"); c.Account != "42" || c.LastError != "" {
		t.Fatalf("%+v", c)
	}
	// A profile that is private or gone is reported in words.
	for service, profile := range map[string]string{"letterboxd": "nobody", "goodreads": "99"} {
		if err := l.Connect(ctx, service, ConnectRequest{Profile: profile}); err != nil {
			t.Fatal(err)
		}
		if c := round(t, l, service); c.LastError == "" || c.State != connActive {
			t.Fatalf("%+v", c)
		}
	}
	for _, bad := range []string{"", "https://evil.example/../x y", "a/b?c"} {
		if err := l.Connect(ctx, "goodreads", ConnectRequest{Profile: bad}); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestMyAnimeListLoginMistakes(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	start := func(id, secret, origin string) error {
		return l.Connect(ctx, trackers.MyAnimeList, ConnectRequest{App: trackers.App{ClientID: id, ClientSecret: secret}, Origin: origin})
	}
	for name, c := range map[string]struct{ id, origin, says string }{
		"user name instead of the ID": {"sam", "http://nas:8080", "does not know this client ID"},
		"other redirect address":      {"mal-client", "http://unregistered:8080", "exactly http://unregistered:8080/connect/myanimelist and"},
	} {
		if err := start(c.id, "", c.origin); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
		}
		if all, err := l.Connections(ctx); err != nil || len(all) != 0 {
			t.Errorf("%s: %+v %v", name, all, err)
		}
	}
	if err := l.FinishConnect(ctx, trackers.MyAnimeList, "http://nas:8080/connect/myanimelist?code=x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("finished nothing: %v", err)
	}

	finish := func(secret string) error {
		t.Helper()
		if err := start("mal-client", secret, "http://nas:8080"); err != nil {
			t.Fatal(err)
		}
		c, err := l.loadConnection(ctx, trackers.MyAnimeList)
		if err != nil {
			t.Fatal(err)
		}
		back := url.Values{"code": {"code:" + c.Pending.Secret + "|" + c.Pending.RedirectURI}, "state": {c.Pending.State}}
		return l.FinishConnect(ctx, trackers.MyAnimeList, "http://nas:8080/connect/myanimelist?"+back.Encode())
	}
	// A wrong secret shows only at the end. The form comes back with the reason, and a corrected one works.
	if err := finish("wrong"); err == nil || !strings.Contains(err.Error(), "client secret") {
		t.Fatalf("wrong secret: %v", err)
	}
	if got := conn(t, l, trackers.MyAnimeList); got.State != connExpired || !strings.Contains(got.LastError, "client secret") || got.ClientID != "mal-client" {
		t.Fatalf("%+v", got)
	}
	if err := finish("right"); err != nil {
		t.Fatal(err)
	}
	if got := conn(t, l, trackers.MyAnimeList); got.State != connActive || got.LastError != "" {
		t.Fatalf("%+v", got)
	}
}

func TestLateLogin(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	start := func() {
		t.Helper()
		if err := l.Connect(ctx, trackers.MyAnimeList, ConnectRequest{App: trackers.App{ClientID: "mal-client"}, Origin: "http://nas:8080"}); err != nil {
			t.Fatal(err)
		}
	}
	start()
	if got := conn(t, l, trackers.MyAnimeList); got.State != connPending || got.OpenURL == "" {
		t.Fatalf("%+v", got)
	}
	if _, err := l.db.Exec(ctx, `UPDATE connections SET pending=jsonb_set(pending, '{expires_at}', to_jsonb(now() - interval '1 minute'))`); err != nil {
		t.Fatal(err)
	}
	// The old way to the service is gone before anyone takes it, and the form keeps the client ID.
	late := func() {
		t.Helper()
		if got := conn(t, l, trackers.MyAnimeList); got.State != connExpired || got.OpenURL != "" || got.ClientID != "mal-client" || !strings.Contains(got.LastError, "more than an hour") {
			t.Fatalf("%+v", got)
		}
	}
	late()
	if err := l.FinishConnect(ctx, trackers.MyAnimeList, "http://nas:8080/connect/myanimelist?code=x"); err == nil || !strings.Contains(err.Error(), "more than an hour") {
		t.Fatalf("%v", err)
	}
	late()
	start()
	if got := conn(t, l, trackers.MyAnimeList); got.State != connPending || got.OpenURL == "" || got.LastError != "" {
		t.Fatalf("%+v", got)
	}
}

func TestAniListNeedsANumber(t *testing.T) {
	l, _ := setup(t)
	if err := l.Connect(context.Background(), trackers.AniList, ConnectRequest{App: trackers.App{ClientID: "sam"}}); err == nil || !strings.Contains(err.Error(), "is a number") {
		t.Fatalf("%v", err)
	}
}
