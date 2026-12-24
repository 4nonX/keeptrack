package library

import (
	"context"
	"testing"
	"time"

	"keeptrack/internal/detect"
	"keeptrack/internal/fakes"
	"keeptrack/internal/trackers"
)

func detail(t *testing.T, l *Library, id string) *Detail {
	t.Helper()
	d, err := l.Detail(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// longAgo moves everything that happened to an item back by some days.
func longAgo(t *testing.T, l *Library, id string, days int) {
	t.Helper()
	for _, sql := range []string{
		`UPDATE history SET first_at=first_at-make_interval(days=>$2), last_at=last_at-make_interval(days=>$2) WHERE item_id=$1`,
		`UPDATE items SET completed_at=completed_at-make_interval(days=>$2), last_watched_at=last_watched_at-make_interval(days=>$2), round_since=round_since-make_interval(days=>$2) WHERE id=$1`,
	} {
		if _, err := l.db.Exec(context.Background(), sql, id, days); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEpisodeWatchedAgain(t *testing.T) {
	l, _ := setup(t)
	watch := func(position int) *Item {
		return capture(t, l, Capture{Mode: ModeAuto, Create: true, Position: position, Duration: 1400, Page: detect.Page{URL: "https://anime.example/w/5", Title: "Mushishi Episode 5", HasVideo: true}})
	}
	it := watch(700)
	watch(1250)
	watch(1390) // the credits
	if h := detail(t, l, it.ID).History; len(h) != 1 || h[0].Times != 1 || !h[0].Finished {
		t.Fatalf("one viewing became %+v", h)
	}
	watch(1000) // looking something up right after is not another viewing
	if h := detail(t, l, it.ID).History; len(h) != 1 {
		t.Fatalf("%+v", h)
	}
	watch(40) // starting over is
	watch(600)
	h := detail(t, l, it.ID).History
	if len(h) != 2 || h[0].Finished || h[0].PositionSeconds != 600 || !h[1].Finished {
		t.Fatalf("%+v", h)
	}
	watch(1300)
	longAgo(t, l, it.ID, 3)
	watch(1395) // the same page, still open at its end
	if h = detail(t, l, it.ID).History; len(h) != 2 || h[0].Times != 2 || h[1].Times != 1 {
		t.Fatalf("%+v", h)
	}
	longAgo(t, l, it.ID, 3)
	it = watch(500) // days later any place is a new viewing
	if h = detail(t, l, it.ID).History; len(h) != 3 || h[0].Times != 2 || it.ProgressEpisode != 5 || it.PositionSeconds != 500 || it.ResumeURL == "" {
		t.Fatalf("%+v %+v", it, h)
	}
	if items, _ := l.List(context.Background()); len(items) != 1 {
		t.Fatalf("the item is listed %d times", len(items))
	}
	if _, err := l.DeleteViewing(context.Background(), it.ID, h[0].ID); err != nil {
		t.Fatal(err)
	}
	if h = detail(t, l, it.ID).History; len(h) != 2 {
		t.Fatalf("%+v", h)
	}
}

func TestFilmWatchedAgain(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	watch := func(position int) *Item {
		return capture(t, l, Capture{Mode: ModeAuto, Create: true, Position: position, Duration: 8000, Page: detect.Page{URL: "https://films.example/movie/the-matrix", Title: "Watch The Matrix Online", HasVideo: true}})
	}
	watch(4000)
	it := watch(7900)
	if it.Status != Completed || it.Rewatches != 0 {
		t.Fatalf("%+v", it)
	}
	longAgo(t, l, it.ID, 400)
	watch(100)
	if it = watch(3000); it.Rewatches != 0 || it.Status != Completed || it.ResumeURL == "" {
		t.Fatalf("half a film was counted: %+v", it)
	}
	watch(7500)
	if it = watch(7990); it.Rewatches != 1 || it.CompletedAt == nil || time.Since(*it.CompletedAt) > time.Hour {
		t.Fatalf("%+v", it)
	}
	// By hand, for a day long ago.
	day := time.Now().AddDate(-5, 0, 0)
	it, err := l.AddViewing(ctx, it.ID, Viewing{At: day})
	if err != nil || it.Rewatches != 2 || time.Since(*it.CompletedAt) > time.Hour {
		t.Fatalf("%+v %v", it, err)
	}
	h := detail(t, l, it.ID).History
	if len(h) != 3 || h[2].Times != 1 || h[0].Times != 3 {
		t.Fatalf("%+v", h)
	}
	if it, err = l.DeleteViewing(ctx, it.ID, h[2].ID); err != nil || it.Rewatches != 1 {
		t.Fatalf("%+v %v", it, err)
	}
	if _, err := l.AddViewing(ctx, it.ID, Viewing{At: time.Now().AddDate(0, 0, 3)}); err == nil {
		t.Fatal("a viewing in the future was accepted")
	}
}

func TestShowWatchedAgain(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	it, err := l.Add(ctx, "tvmaze", "17861", Planned)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Rewatch(ctx, it.ID); err == nil {
		t.Fatal("a show that was never finished can't start over")
	}
	for range 5 {
		if it, err = l.Advance(ctx, it.ID, 1); err != nil {
			t.Fatal(err)
		}
	}
	longAgo(t, l, it.ID, 100)
	it, _ = l.Get(ctx, it.ID)
	finished := *it.CompletedAt
	if it, err = l.Rewatch(ctx, it.ID); err != nil || it.Status != Watching || !it.Rewatching || it.WatchedCount != 0 || it.CompletedAt != nil {
		t.Fatalf("%+v %v", it, err)
	}
	it, _ = l.Advance(ctx, it.ID, 1)
	it, _ = l.Advance(ctx, it.ID, 1)
	it, _ = l.Advance(ctx, it.ID, -1) // takes back only this round's episode
	done := 0
	for _, w := range detail(t, l, it.ID).History {
		if w.Finished {
			done++
		}
	}
	if done != 7 { // five, the day it was finished, and one of this round
		t.Fatalf("%d finished entries: %+v", done, detail(t, l, it.ID).History)
	}
	// Giving up brings back what was.
	if it, err = l.StopRewatch(ctx, it.ID); err != nil || it.Status != Completed || it.Rewatches != 0 || it.Rewatching || it.WatchedCount != 5 || !it.CompletedAt.Equal(finished) {
		t.Fatalf("%+v %v", it, err)
	}
	if _, err := l.StopRewatch(ctx, it.ID); err == nil {
		t.Fatal("there is nothing to stop")
	}
	// And through to the end.
	it, _ = l.Rewatch(ctx, it.ID)
	for range 5 {
		if it, err = l.Advance(ctx, it.ID, 1); err != nil {
			t.Fatal(err)
		}
	}
	if it.Status != Completed || it.Rewatches != 1 || it.Rewatching {
		t.Fatalf("%+v", it)
	}
	// Seeing one favourite again doesn't start the show over.
	longAgo(t, l, it.ID, 10)
	it = capture(t, l, Capture{Mode: ModeWatched, Page: detect.Page{URL: "https://shows.example/dark", Title: "Dark S01E02"}})
	if it.Status != Completed || it.WatchedCount != 5 || it.Rewatches != 1 {
		t.Fatalf("%+v", it)
	}
	if h := detail(t, l, it.ID).History; h[0].Episode != 2 || h[0].Times != 3 {
		t.Fatalf("%+v", h[0])
	}
}

func TestRewatchReachesTheServices(t *testing.T) {
	for _, service := range []string{"anilist", "myanimelist"} {
		t.Run(service, func(t *testing.T) {
			l, f := setup(t)
			ctx := context.Background()
			list, id := f.Accounts.AniList, 3
			if service == trackers.MyAnimeList {
				list, id = f.Accounts.MAL, 103
			}
			list[id] = &fakes.Listed{Title: "Mushishi", Status: fakes.Completed, Progress: 26, Rating: 8, Repeat: 2}
			login(t, l, f, service)
			round(t, l, service)
			it := only(t, l)
			if it.Status != Completed || it.Rewatches != 2 {
				t.Fatalf("%+v", it)
			}
			if _, err := l.Rewatch(ctx, it.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := l.Advance(ctx, it.ID, 1); err != nil {
				t.Fatal(err)
			}
			c := round(t, l, service)
			if e := list[id]; c.LastError != "" || !e.Again || e.Progress != 1 || e.Repeat != 2 {
				t.Fatalf("%+v %+v", c, e)
			}
			writes := f.Accounts.Writes[service]
			round(t, l, service)
			if it = only(t, l); f.Accounts.Writes[service] != writes || !it.Rewatching || it.ProgressEpisode != 1 {
				t.Fatalf("a quiet round changed something: %+v", it)
			}
			// It goes on over there, to the end.
			list[id].Progress = 7
			round(t, l, service)
			if it = only(t, l); it.ProgressEpisode != 7 || !it.Rewatching {
				t.Fatalf("%+v", it)
			}
			list[id].Progress, list[id].Status, list[id].Again, list[id].Repeat = 26, fakes.Completed, false, 3
			round(t, l, service)
			if it = only(t, l); it.Status != Completed || it.Rewatches != 3 || it.Rewatching || list[id].Repeat != 3 {
				t.Fatalf("%+v %+v", it, list[id])
			}
			// Started over there.
			list[id].Progress, list[id].Status, list[id].Again = 2, fakes.Completed, true
			if service == trackers.AniList {
				list[id].Status = fakes.Watching
			}
			round(t, l, service)
			if it = only(t, l); !it.Rewatching || it.ProgressEpisode != 2 || it.Status != Watching {
				t.Fatalf("%+v", it)
			}
			// Finished here.
			end := 26
			if _, err := l.Update(ctx, it.ID, Patch{ProgressEpisode: &end}); err != nil {
				t.Fatal(err)
			}
			round(t, l, service)
			if it = only(t, l); it.Status != Completed || it.Rewatches != 4 || list[id].Repeat != 4 || list[id].Again || list[id].Status != fakes.Completed {
				t.Fatalf("%+v %+v", it, list[id])
			}
		})
	}
}

func TestRewatchSurvivesCollectedPlays(t *testing.T) {
	for _, service := range []string{"trakt", "simkl"} {
		t.Run(service, func(t *testing.T) {
			l, f := setup(t)
			ctx := context.Background()
			list := f.Accounts.Trakt
			if service == "simkl" {
				list = f.Accounts.Simkl
			}
			it, err := l.Add(ctx, "tvmaze", "17861", Completed)
			if err != nil {
				t.Fatal(err)
			}
			login(t, l, f, service)
			round(t, l, service)
			if _, err := l.Rewatch(ctx, it.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := l.Advance(ctx, it.ID, 1); err != nil {
				t.Fatal(err)
			}
			round(t, l, service)
			var there *fakes.Listed
			for _, e := range list {
				there = e
			}
			there.Rating = 9
			f.Accounts.Version++
			c := round(t, l, service)
			if it = only(t, l); c.LastError != "" || !it.Rewatching || it.WatchedCount != 1 || len(there.Seen) != 5 || *it.Rating != 9 {
				t.Fatalf("%+v %+v %+v", c, it, there)
			}
			if service == "simkl" && there.Status != fakes.Completed {
				t.Fatalf("no longer finished there: %+v", there)
			}
		})
	}
}

func TestSpecialsAndHalves(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	watch := func(title string, position int) *Item {
		return capture(t, l, Capture{Mode: ModeAuto, Create: true, Position: position, Duration: 1400, Page: detect.Page{URL: "https://anime.example/w/" + title, Title: title, HasVideo: true}})
	}
	watch("Mushishi Episode 12", 1400)
	it := watch("Mushishi Episode 12.5", 500)
	if it.ProgressEpisode != 12 || it.CurrentEpisode != 12.5 || it.PositionSeconds != 500 || it.ResumeURL == "" || it.LinkEpisode != 12 {
		t.Fatalf("%+v", it)
	}
	it = watch("Mushishi Episode 12.5", 1390)
	if it.ProgressEpisode != 12 || it.CurrentEpisode != 0 || it.ResumeURL != "" || it.NextEpisode != 13 {
		t.Fatalf("%+v", it)
	}
	if h := detail(t, l, it.ID).History; len(h) != 2 || h[0].Episode != 12.5 || !h[0].Finished || h[1].PositionSeconds != 1400 {
		t.Fatalf("%+v", h)
	}

	capture(t, l, Capture{Mode: ModeWatched, Page: detect.Page{URL: "https://shows.example/dark/2", Title: "Dark S01E02"}})
	settle(t, l)
	it = watch("Dark S00E03", 600)
	if it.Title != "Dark" || it.ProgressSeason != 1 || it.ProgressEpisode != 2 || it.CurrentSeason != 0 || it.CurrentEpisode != 3 || it.ResumeURL == "" || it.WatchedCount != 2 {
		t.Fatalf("%+v", it)
	}
	if it = watch("Dark S00E03", 1390); it.WatchedCount != 2 || it.ResumeURL != "" || it.NextEpisode != 3 {
		t.Fatalf("%+v", it)
	}
	if it, err := l.Advance(ctx, it.ID, 1); err != nil || it.ProgressSeason != 1 || it.ProgressEpisode != 3 {
		t.Fatalf("%+v %v", it, err)
	}
	// By hand: a special, and an episode further on.
	if it, err := l.AddViewing(ctx, it.ID, Viewing{Season: 0, Episode: 1}); err != nil || it.WatchedCount != 3 {
		t.Fatalf("%+v %v", it, err)
	}
	if it, err := l.AddViewing(ctx, it.ID, Viewing{Season: 2, Episode: 2}); err != nil || it.Status != Completed || it.WatchedCount != 5 {
		t.Fatalf("%+v %v", it, err)
	}
	if _, err := l.AddViewing(ctx, it.ID, Viewing{Season: 1}); err == nil {
		t.Fatal("a viewing without an episode was accepted")
	}
	// Specials don't open a finished show again.
	if it = watch("Dark S00E04", 100); it.Status != Completed {
		t.Fatalf("%+v", it)
	}
	// The popup can say that a page is a special.
	page := detect.Page{URL: "https://shows.example/dark/x", Title: "Dark Episode 2"}
	it = capture(t, l, Capture{Mode: ModeWatched, Corrected: true, Special: true, Episode: 5, Page: page})
	if h := detail(t, l, it.ID).History; h[0].Season != 0 || h[0].Episode != 5 {
		t.Fatalf("%+v", h[0])
	}
}

func TestVersionsOfAFilm(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	watch := func(url, title string, position int) *Item {
		return capture(t, l, Capture{Mode: ModeAuto, Create: true, Position: position, Duration: 8000, Page: detect.Page{URL: url, Title: title, OGType: "video.movie", HasVideo: true}})
	}
	usual := watch("https://films.example/matrix", "The Matrix", 7900)
	cut := watch("https://films.example/matrix-dc", "The Matrix (Director's Cut)", 2000)
	settle(t, l)
	usual, _ = l.Get(ctx, usual.ID)
	cut, _ = l.Get(ctx, cut.ID)
	if usual.ID == cut.ID || usual.Provider == "" || cut.ProviderID != usual.ProviderID || cut.Version != "Director's Cut" || usual.Version != "" ||
		usual.Status != Completed || cut.Status != Watching || cut.PositionSeconds != 2000 {
		t.Fatalf("%+v\n%+v", usual, cut)
	}
	// Another site, each time the right one.
	if it := watch("https://other.example/1", "The Matrix: Directors Cut", 2500); it.ID != cut.ID {
		t.Fatalf("%+v", it)
	}
	if it := watch("https://other.example/2", "The Matrix (Theatrical Cut)", 100); it.ID != usual.ID {
		t.Fatalf("%+v", it)
	}
	// A page that looks like any other until the person says that it is a film.
	plain := detect.Page{URL: "https://blog.example/m", Title: "The Matrix (Director's Cut)"}
	if p, err := l.Preview(ctx, plain); err != nil || p.Detection.Kind != detect.KindLink || p.Detection.Version != "Director's Cut" {
		t.Fatalf("%+v %v", p, err)
	}
	if it := capture(t, l, Capture{Mode: ModeSave, Kind: detect.KindMovie, Page: plain}); it.ID != cut.ID {
		t.Fatalf("%+v", it)
	}
	// The page was saved for the usual film before it named the cut. It is the cut's page all the same.
	named := detect.Page{URL: "https://films.example/matrix", Title: "The Matrix (Director's Cut)", OGType: "video.movie"}
	if it := capture(t, l, Capture{Mode: ModeSave, Page: named}); it.ID != cut.ID {
		t.Fatalf("%+v", it)
	}
	// Unless the person says otherwise.
	if it := capture(t, l, Capture{Mode: ModeSave, Version: "Theatrical", Page: named}); it.ID != usual.ID {
		t.Fatalf("%+v", it)
	}
	if it := capture(t, l, Capture{Mode: ModeAuto, Position: 10, Duration: 8000, Page: named}); it.ID != usual.ID {
		t.Fatalf("%+v", it)
	}
	// By hand, and a page that doesn't say which cut it is.
	long, err := l.AddVersion(ctx, usual.ID, "extended edition")
	if err != nil || long.Version != "Extended" || long.Status != Planned || long.Title != usual.Title || long.Cover != usual.Cover {
		t.Fatalf("%+v %v", long, err)
	}
	if _, err := l.AddVersion(ctx, usual.ID, "Extended Cut"); err == nil {
		t.Fatal("the same version was added twice")
	}
	page := detect.Page{URL: "https://films.example/long", Title: "The Matrix", OGType: "video.movie"}
	if it := capture(t, l, Capture{Mode: ModeSave, Version: "Extended", Page: page}); it.ID != long.ID {
		t.Fatalf("%+v", it)
	}
	if it := watch(page.URL, page.Title, 900); it.ID != long.ID {
		t.Fatalf("the page was forgotten: %+v", it)
	}
	// Clearing the version in the popup puts the page back to the usual film, for good.
	if it := capture(t, l, Capture{Mode: ModeSave, Version: "Theatrical", Page: page}); it.ID != usual.ID {
		t.Fatalf("%+v", it)
	}
	if it := capture(t, l, Capture{Mode: ModeSave, Page: page}); it.ID != usual.ID {
		t.Fatalf("%+v", it)
	}
	if it := capture(t, l, Capture{Mode: ModeSave, Version: "Black and White", Page: page}); it.ID == usual.ID || it.Version != "Black and White" {
		t.Fatalf("%+v", it)
	} else if err := l.Delete(ctx, it.ID); err != nil {
		t.Fatal(err)
	}
	name := "Extended"
	if _, err := l.Update(ctx, cut.ID, Patch{Version: &name}); err == nil {
		t.Fatal("two items became the same version")
	}
	// Without permission to add, a cut counts for the film that is here.
	if err := l.Delete(ctx, cut.ID); err != nil {
		t.Fatal(err)
	}
	it := capture(t, l, Capture{Mode: ModeAuto, Position: 300, Duration: 8000, Page: detect.Page{URL: "https://films.example/new", Title: "The Matrix - Director's Cut", OGType: "video.movie"}})
	if it.ID != usual.ID {
		t.Fatalf("%+v", it)
	}
	// That must not teach the usual film the name of the cut.
	it = capture(t, l, Capture{Mode: ModeSave, Page: detect.Page{URL: "https://films.example/new", Title: "The Matrix - Director's Cut", OGType: "video.movie"}})
	if it.ID == usual.ID || it.Version != "Director's Cut" {
		t.Fatalf("%+v", it)
	}
	if err := l.Delete(ctx, it.ID); err != nil {
		t.Fatal(err)
	}
	// Services know one film, so only the usual one is sent.
	items, _ := l.List(ctx)
	if leads := leading(items); len(items) != 2 || len(leads) != 1 || !leads[usual.ID] {
		t.Fatalf("%v", leads)
	}
	if _, err := l.Merge(ctx, long.ID, usual.ID); err != nil {
		t.Fatal(err)
	}
	if it := watch("https://third.example/x", "The Matrix Extended", 500); it.ID != usual.ID {
		t.Fatal("merged versions came apart again")
	}
}
