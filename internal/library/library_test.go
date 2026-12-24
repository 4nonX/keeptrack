package library

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"keeptrack/internal/covers"
	"keeptrack/internal/detect"
	"keeptrack/internal/fakes"
	"keeptrack/internal/fetch"
	"keeptrack/internal/meta"
	"keeptrack/internal/store"
	"keeptrack/internal/trackers"
)

// setup needs a PostgreSQL database that the test may empty.
func setup(t *testing.T) (*Library, *fakes.Services) {
	t.Helper()
	dsn := os.Getenv("KEEPTRACK_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("KEEPTRACK_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	db, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if _, err := db.Exec(ctx, `TRUNCATE people CASCADE`); err != nil {
		t.Fatal(err)
	}
	art, err := covers.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := fakes.New()
	t.Cleanup(f.Close)
	m := meta.New(f.Config())
	m.Hurry()
	services := trackers.New(f.Trackers(), m)
	services.Hurry()
	return newcomer(t, New(db, m, fetch.New(true), art, services, func(string, string) {}), "sam"), f
}

// newcomer adds a person and returns their library.
func newcomer(t *testing.T, l *Library, name string) *Library {
	t.Helper()
	var id string
	if err := l.db.QueryRow(context.Background(), `INSERT INTO people (username, password_hash) VALUES ($1, '') RETURNING id::text`, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return l.For(id)
}

// settle runs all due background work, for everyone, as the server does.
func settle(t *testing.T, l *Library) {
	t.Helper()
	l = l.For("")
	ctx := context.Background()
	for range 100 {
		busy := false
		for _, kinds := range workerKinds {
			worked, err := l.enrichNext(ctx, kinds)
			if err != nil {
				t.Fatal(err)
			}
			busy = busy || worked
		}
		worked, err := l.artNext(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !busy && !worked {
			return
		}
	}
	t.Fatal("background work never settled")
}

func capture(t *testing.T, l *Library, c Capture) *Item {
	t.Helper()
	it, _, err := l.Capture(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	return it
}

func only(t *testing.T, l *Library) *Item {
	t.Helper()
	items, err := l.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		var names []string
		for _, i := range items {
			names = append(names, i.Title)
		}
		t.Fatalf("want one item, got %q", names)
	}
	return items[0]
}

func TestSameShowOnDifferentSites(t *testing.T) {
	l, _ := setup(t)
	capture(t, l, Capture{Mode: ModeAuto, Create: true, Position: 1300, Duration: 1440,
		Page: detect.Page{URL: "https://hianime.to/watch/frieren-18542?ep=1", Title: "Watch Frieren: Beyond Journey's End Episode 5 English Subbed - HiAnime", HasVideo: true}})
	settle(t, l)
	it := only(t, l)
	if it.Provider != meta.AniList || it.ProviderID != "1" || it.TotalEpisodes != 28 || it.Cover == "" || it.ProgressEpisode != 5 || it.NextEpisode != 6 {
		t.Fatalf("not matched or wrong progress: %+v", it)
	}
	// Another site uses the Japanese title.
	it = capture(t, l, Capture{Mode: ModeAuto, Create: true, Position: 100, Duration: 1440,
		Page: detect.Page{URL: "https://othersite-anime.example/sousou-no-frieren/episode-6", Title: "Sousou no Frieren Episode 6", HasVideo: true}})
	only(t, l)
	if it.ProgressEpisode != 5 || it.CurrentEpisode != 6 || it.PositionSeconds != 100 {
		t.Fatalf("resume point is wrong: %+v", it)
	}
	d, err := l.Detail(context.Background(), it.ID)
	if err != nil || len(d.Links) != 2 || len(d.History) != 2 {
		t.Fatalf("want two sites and two history entries: %+v %v", d, err)
	}
	if !slices.Equal(d.Sites, []string{"othersite-anime.example", "hianime.to"}) {
		t.Fatalf("the sites of the item are %q", d.Sites)
	}
	sites, err := l.Sites(context.Background())
	if err != nil || len(sites) != 2 || sites[0].Site != "othersite-anime.example" || sites[1].URL != "https://hianime.to/" || sites[1].Titles != 1 {
		t.Fatalf("the list of sites is %+v %v", sites, err)
	}
	// Watching an old episode again does not lose progress.
	it = capture(t, l, Capture{Mode: ModeAuto, Position: 1400, Duration: 1440,
		Page: detect.Page{URL: "https://othersite-anime.example/sousou-no-frieren/episode-2", Title: "Sousou no Frieren Episode 2", HasVideo: true}})
	if it.ProgressEpisode != 5 {
		t.Fatalf("progress went back to %d", it.ProgressEpisode)
	}
	// The last episode completes a finished show.
	it = capture(t, l, Capture{Mode: ModeWatched, Page: detect.Page{URL: "https://othersite-anime.example/sousou-no-frieren/episode-28", Title: "Sousou no Frieren Episode 28"}})
	if it.Status != Completed || it.CompletedAt == nil {
		t.Fatalf("want completed, got %s", it.Status)
	}
}

func TestAnimeSeasonsAreSeparate(t *testing.T) {
	l, _ := setup(t)
	page := func(title string) detect.Page {
		return detect.Page{URL: "https://anime.example/w/" + strings.ReplaceAll(title, " ", "-"), Title: title}
	}
	capture(t, l, Capture{Mode: ModeSave, Page: page("Sousou no Frieren Episode 20")})
	capture(t, l, Capture{Mode: ModeSave, Page: page("Sousou no Frieren Season 2 Episode 3")})
	capture(t, l, Capture{Mode: ModeSave, Page: page("Hero Story Season 2 Episode 4")}) // only reachable through the sequel relation
	settle(t, l)
	items, _ := l.List(context.Background())
	got := map[string]float64{}
	for _, i := range items {
		got[i.ProviderID] = i.CurrentEpisode
		if i.ProgressSeason != 1 {
			t.Errorf("%s: anime progress must stay in season 1", i.Title)
		}
	}
	if len(items) != 3 || got["1"] != 20 || got["2"] != 3 || got["5"] != 4 {
		t.Fatalf("got %v", got)
	}
	it := capture(t, l, Capture{Mode: ModeSave, Page: page("Sousou no Frieren Season 2 Episode 4")})
	if it.ProviderID != "2" || it.AiredCount != 6 || it.NextAirsAt == nil {
		t.Fatalf("season 2 not recognised: %+v", it)
	}
}

func TestTVSeasonsMerge(t *testing.T) {
	l, _ := setup(t)
	page := func(title string) detect.Page {
		return detect.Page{URL: "https://shows.example/" + strings.ReplaceAll(title, " ", "-"), Title: title}
	}
	capture(t, l, Capture{Mode: ModeSave, Page: page("Dark S01E03")})
	capture(t, l, Capture{Mode: ModeSave, Page: page("Dark S02E01")})
	settle(t, l)
	it := only(t, l)
	if it.Kind != detect.KindTV || it.CurrentSeason != 2 || it.CurrentEpisode != 1 || it.WatchedCount != 3 || it.TotalEpisodes != 5 {
		t.Fatalf("%+v", it)
	}
	ctx := context.Background()
	it, err := l.Advance(ctx, it.ID, 1)
	if err != nil || it.ProgressSeason != 2 || it.ProgressEpisode != 1 || it.NextEpisodeName != "Part 2.2" {
		t.Fatalf("%+v %v", it, err)
	}
	it, _ = l.Advance(ctx, it.ID, 1)
	if it.Status != Completed || it.WatchedCount != 5 {
		t.Fatalf("want completed: %+v", it)
	}
	if _, err := l.Advance(ctx, it.ID, 1); err == nil {
		t.Fatal("there is no episode after the last one")
	}
	for range 2 {
		it, _ = l.Advance(ctx, it.ID, -1)
	}
	if it.ProgressSeason != 1 || it.ProgressEpisode != 3 || it.Status != Watching {
		t.Fatalf("going back crosses the season: %+v", it)
	}
}

func TestMovieVideoAndBookmark(t *testing.T) {
	l, f := setup(t)
	ctx := context.Background()
	m := capture(t, l, Capture{Mode: ModeAuto, Create: true, Position: 3000, Duration: 8160, Page: detect.Page{URL: "https://films.example/movie/the-matrix", Title: "Watch The Matrix Online", HasVideo: true}})
	v, _, err := l.AddURL(ctx, Address{URL: "https://youtu.be/dQw4w9WgXcQ?si=1"})
	if err != nil {
		t.Fatal(err)
	}
	b := capture(t, l, Capture{Mode: ModeSave, Page: detect.Page{URL: "https://go.dev/blog/routing", Title: "Routing", OGImage: f.URL + "/img/go.png"}})
	settle(t, l)
	m, _ = l.Get(ctx, m.ID)
	v, _ = l.Get(ctx, v.ID)
	b, _ = l.Get(ctx, b.ID)
	if m.ProviderID != "tt0133093" || m.Status != Watching || m.PositionSeconds != 3000 || m.RuntimeMinutes != 136 {
		t.Errorf("movie: %+v", m)
	}
	if v.Kind != detect.KindVideo || v.Title != "A long talk" || v.OriginalTitle != "Some Channel" || v.Cover == "" {
		t.Errorf("video: %+v", v)
	}
	if b.Kind != detect.KindLink || b.Title != "Routing" || b.Cover == "" || b.MetaState != "none" {
		t.Errorf("bookmark: %+v", b)
	}
	m = capture(t, l, Capture{Mode: ModeAuto, Position: 7900, Duration: 8160, Page: detect.Page{URL: "https://films.example/movie/the-matrix", Title: "Watch The Matrix Online", HasVideo: true}})
	if m.Status != Completed {
		t.Errorf("want completed, got %s", m.Status)
	}
}

func TestTitleFromTheBrowserWins(t *testing.T) {
	l, f := setup(t)
	it, _, err := l.AddURL(context.Background(), Address{URL: f.URL + "/blocked", Title: "Mushishi Episode 8 - AnimeSite"})
	if err != nil || it.Title != "Mushishi" || it.CurrentEpisode != 8 {
		t.Fatalf("%+v %v", it, err)
	}
}

func TestResumeLinks(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	watch := func(url, title string, position int) *Item {
		return capture(t, l, Capture{Mode: ModeAuto, Create: true, Position: position, Duration: 1400, Page: detect.Page{URL: url, Title: title, HasVideo: true}})
	}
	it := watch("https://anime.example/w/5", "Mushishi Episode 5", 754)
	if want := "https://anime.example/w/5#keeptrack-t=754"; it.ResumeURL != want || it.PositionSeconds != 754 {
		t.Fatalf("got %q at %d", it.ResumeURL, it.PositionSeconds)
	}
	// Opening that link and stopping later is the same page.
	it = watch(it.ResumeURL, "Mushishi Episode 5", 801)
	if want := "https://anime.example/w/5#keeptrack-t=801"; it.ResumeURL != want || it.LinkURL != "https://anime.example/w/5" {
		t.Fatalf("got %q, link %q", it.ResumeURL, it.LinkURL)
	}
	// Past the credits mark the episode is done, but history still knows the place.
	it = watch("https://anime.example/w/5", "Mushishi Episode 5", 1250)
	d, err := l.Detail(ctx, it.ID)
	if err != nil || it.ResumeURL != "" || len(d.History) != 1 || d.History[0].ResumeURL != "https://anime.example/w/5#keeptrack-t=1250" {
		t.Fatalf("%q %+v %v", it.ResumeURL, d, err)
	}
	// Watching it again and stopping halfway offers that place, until the next episode is ticked off.
	it = watch("https://anime.example/w/5", "Mushishi Episode 5", 284)
	if want := "https://anime.example/w/5#keeptrack-t=284"; it.ResumeURL != want || it.ProgressEpisode != 5 {
		t.Fatalf("got %q at episode %d", it.ResumeURL, it.ProgressEpisode)
	}
	if it, err = l.Advance(ctx, it.ID, 1); err != nil || it.ResumeURL != "" || it.PositionSeconds != 0 {
		t.Fatalf("%+v %v", it, err)
	}
	video, _, err := l.AddURL(ctx, Address{URL: "https://youtu.be/dQw4w9WgXcQ?t=3", Position: 61, Duration: 212})
	if err != nil || video.ResumeURL != "https://youtu.be/dQw4w9WgXcQ?t=61s" {
		t.Fatalf("%+v %v", video, err)
	}
}

func TestAutoNeedsPermissionToAdd(t *testing.T) {
	l, _ := setup(t)
	_, _, err := l.Capture(context.Background(), Capture{Mode: ModeAuto, Position: 50, Duration: 600, Page: detect.Page{URL: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", Title: "x"}})
	if err != ErrNotTracked {
		t.Fatalf("got %v", err)
	}
}

func TestTrailersDoNotCount(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	page := detect.Page{URL: "https://films.example/the-matrix", Title: "The Matrix (1999)", OGType: "video.movie"}
	it := capture(t, l, Capture{Mode: ModeSave, Page: page})
	if _, _, err := l.Capture(ctx, Capture{Mode: ModeAuto, Page: page, Position: 140, Duration: 150}); err != ErrNotTracked {
		t.Fatalf("got %v", err)
	}
	settle(t, l) // from here on the running time is known
	if _, _, err := l.Capture(ctx, Capture{Mode: ModeAuto, Page: page, Position: 1500, Duration: 1600}); err != ErrNotTracked {
		t.Fatalf("got %v", err)
	}
	if got, err := l.Get(ctx, it.ID); err != nil || got.Status == Completed || got.PositionSeconds != 0 {
		t.Fatalf("%+v %v", got, err)
	}
	if got := capture(t, l, Capture{Mode: ModeAuto, Page: page, Position: 3000, Duration: 8160}); got.PositionSeconds != 3000 {
		t.Fatalf("%+v", got)
	}
}

func TestShortSpecialsCount(t *testing.T) {
	l, _ := setup(t)
	it := capture(t, l, Capture{Mode: ModeSave, Kind: detect.KindTV, Page: detect.Page{URL: "https://shows.example/dark/1", Title: "Dark S01E01"}})
	settle(t, l)
	auto := func(title string) (*Item, error) {
		got, _, err := l.Capture(context.Background(), Capture{Mode: ModeAuto, Position: 200, Duration: 300, Page: detect.Page{URL: "https://shows.example/dark/x", Title: title}})
		return got, err
	}
	if got, err := auto("Dark S00E01"); err != nil || got.ID != it.ID || got.CurrentSeason != 0 || got.PositionSeconds != 200 {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := auto("Dark S01E02"); err != ErrNotTracked {
		t.Fatalf("got %v", err)
	}
}

func TestOutageKeepsTheItemAndRetries(t *testing.T) {
	l, f := setup(t)
	f.Down.Store(true)
	it := capture(t, l, Capture{Mode: ModeSave, Page: detect.Page{URL: "https://anime.example/w/1", Title: "Mushishi Episode 2"}})
	settle(t, l)
	it, _ = l.Get(context.Background(), it.ID)
	if it.MetaState != "pending" || it.MetaError == "" || it.Title != "Mushishi" {
		t.Fatalf("%+v", it)
	}
	f.Down.Store(false)
	if _, err := l.Refresh(context.Background(), it.ID); err != nil {
		t.Fatal(err)
	}
	settle(t, l)
	if it, _ = l.Get(context.Background(), it.ID); it.MetaState != "matched" || it.MetaError != "" {
		t.Fatalf("%+v", it)
	}
}

func TestUnknownTitleStaysUsable(t *testing.T) {
	l, _ := setup(t)
	it := capture(t, l, Capture{Mode: ModeSave, Page: detect.Page{URL: "https://shows.example/x", Title: "Zzyzx Chronicles S01E02"}})
	settle(t, l)
	it, _ = l.Get(context.Background(), it.ID)
	if it.MetaState != "unmatched" || it.Title != "Zzyzx Chronicles" || it.CurrentEpisode != 2 {
		t.Fatalf("%+v", it)
	}
	it, err := l.Rematch(context.Background(), it.ID, meta.TVmaze, "17861")
	if err != nil || it.Title != "Dark" || it.TotalEpisodes != 5 {
		t.Fatalf("%+v %v", it, err)
	}
	// The site's own name now leads to the right show.
	it = capture(t, l, Capture{Mode: ModeSave, Page: detect.Page{URL: "https://shows.example/y", Title: "Zzyzx Chronicles S01E03"}})
	if it.Title != "Dark" || it.CurrentEpisode != 3 {
		t.Fatalf("%+v", it)
	}
}

func TestCorrectionIsRemembered(t *testing.T) {
	l, _ := setup(t)
	capture(t, l, Capture{Mode: ModeSave, Title: "Mushishi", Kind: detect.KindAnime, Episode: 3, Page: detect.Page{URL: "https://odd.example/p/1", Title: "Bug Master Episode 3"}})
	settle(t, l)
	it := capture(t, l, Capture{Mode: ModeSave, Page: detect.Page{URL: "https://odd.example/p/2", Title: "Bug Master Episode 4"}})
	if only(t, l); it.Title != "Mushishi" || it.CurrentEpisode != 4 {
		t.Fatalf("%+v", it)
	}
}

func TestImportTabs(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	text := `https://anime.example/w/1 | Mushishi Episode 7
https://anime.example/w/2 | Mushishi Episode 4
- [Dark S01E02](https://shows.example/dark)
https://anime.example/w/1 | duplicate`
	entries, err := l.ParseLinks(ctx, text)
	if err != nil || len(entries) != 3 {
		t.Fatalf("%+v %v", entries, err)
	}
	if entries[2].Detection.Title != "Dark" || entries[2].Detection.Episode != 2 {
		t.Fatalf("%+v", entries[2])
	}
	var list []Capture
	for _, e := range entries {
		list = append(list, Capture{Page: detect.Page{URL: e.URL, Title: e.PageTitle}})
	}
	sum, err := l.ImportList(ctx, list)
	if err != nil || sum.Added != 2 || sum.Updated != 1 {
		t.Fatalf("%+v %v", sum, err)
	}
	items, _ := l.List(ctx)
	for _, i := range items {
		if i.Title == "Mushishi" && (i.CurrentEpisode != 7 || i.LinkURL != "https://anime.example/w/1") {
			t.Fatalf("an older tab replaced the newer one: %+v", i)
		}
	}
	html, err := l.ParseLinks(ctx, `<!DOCTYPE NETSCAPE-Bookmark-file-1><DL><p><DT><A HREF="https://go.dev/doc/" ADD_DATE="1">Docs</A><DT><A HREF="javascript:alert(1)">bad</A></DL>`)
	if err != nil || len(html) != 1 || html[0].PageTitle != "Docs" {
		t.Fatalf("%+v %v", html, err)
	}
}

func TestImportFromTrackers(t *testing.T) {
	l, f := setup(t)
	ctx := context.Background()
	sum, err := l.ImportAniList(ctx, "sam")
	if err != nil || sum.Added != 2 {
		t.Fatalf("%+v %v", sum, err)
	}
	if _, err := l.ImportAniList(ctx, "nobody"); err == nil {
		t.Fatal("an unknown user must be reported")
	}
	xml := `<?xml version="1.0"?><myanimelist><myinfo/><anime><series_animedb_id>103</series_animedb_id><series_title><![CDATA[Mushishi]]></series_title><my_watched_episodes>12</my_watched_episodes><my_score>9</my_score><my_status>Watching</my_status><my_tags><![CDATA[calm, calm]]></my_tags></anime>
<anime><series_animedb_id>999</series_animedb_id><series_title><![CDATA[Lost Show]]></series_title><series_episodes>12</series_episodes><my_watched_episodes>12</my_watched_episodes><my_status>Completed</my_status></anime></myanimelist>`
	if sum, err = l.ImportFile(ctx, "animelist.xml", strings.NewReader(xml)); err != nil || sum.Added != 1 || sum.Updated != 1 {
		t.Fatalf("%+v %v", sum, err)
	}
	f.Down.Store(true) // the list still arrives while the lookup service is away
	if sum, err = l.ImportFile(ctx, "animelist.xml", strings.NewReader(strings.ReplaceAll(strings.ReplaceAll(xml, "103", "777"), "Mushishi", "Other Show"))); err != nil || sum.Added != 1 {
		t.Fatalf("%+v %v", sum, err)
	}
	items, _ := l.List(ctx)
	for _, i := range items {
		switch i.Title {
		case "Mushishi":
			if i.ProgressEpisode != 12 || i.Rating == nil || *i.Rating != 9 || len(i.Tags) != 1 {
				t.Errorf("%+v", i)
			}
		case "Lost Show":
			if i.Status != Completed || i.WatchedCount != 12 {
				t.Errorf("%+v", i)
			}
		}
	}
}

func TestBackupRoundTrip(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	it := capture(t, l, Capture{Mode: ModeWatched, Page: detect.Page{URL: "https://shows.example/dark", Title: "Dark S01E02"}})
	settle(t, l)
	png := "\x89PNG\r\n\x1a\n" + "own cover"
	if _, err := l.SetCover(ctx, it.ID, []byte(png), "png"); err != nil {
		t.Fatal(err)
	}
	b, err := l.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(b)
	if err := l.Delete(ctx, it.ID); err != nil {
		t.Fatal(err)
	}
	var back Backup
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	sum, err := l.Restore(ctx, &back)
	if err != nil || sum.Added != 1 {
		t.Fatalf("%+v %v", sum, err)
	}
	d, err := l.Detail(ctx, it.ID)
	if err != nil || d.WatchedCount != 2 || len(d.Links) != 1 || len(d.History) != 1 || len(d.Episodes) != 5 || !d.CoverEdited {
		t.Fatalf("%+v %v", d, err)
	}
	if sum, err = l.Restore(ctx, &back); err != nil || sum.Added != 0 || sum.Skipped != 1 {
		t.Fatalf("a second restore must change nothing: %+v %v", sum, err)
	}
}

func TestNextRefresh(t *testing.T) {
	now := time.Now()
	soon := now.Add(2 * time.Hour)
	if nextRefresh(meta.Result{AirStatus: meta.Ended}, now) != nil {
		t.Error("ended shows are left alone")
	}
	if at := nextRefresh(meta.Result{AirStatus: meta.Airing, NextAirsAt: &soon}, now); !at.Equal(soon.Add(time.Hour)) {
		t.Errorf("got %v", at)
	}
}
