package library

import (
	"context"
	"encoding/json"
	"testing"

	"keeptrack/internal/detect"
)

func animePage(title string) detect.Page {
	return detect.Page{URL: "https://anime.example/w/" + title, Title: title, HasVideo: true}
}

func byProvider(t *testing.T, l *Library) map[string]*Item {
	t.Helper()
	items, err := l.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]*Item{}
	for _, i := range items {
		out[i.ProviderID] = i
	}
	return out
}

func TestSiteCountsOnThroughSeasons(t *testing.T) {
	l, _ := setup(t)
	// Hero Story has 25 episodes, and its second part 12.
	for _, n := range []string{"24", "26", "30"} {
		capture(t, l, Capture{Mode: ModeAuto, Create: true, Position: 700, Duration: 1400, Page: animePage("Hero Story Episode " + n)})
	}
	settle(t, l)
	got := byProvider(t, l)
	first, second := got["4"], got["5"]
	if len(got) != 2 || first == nil || second == nil {
		t.Fatalf("%v", got)
	}
	if first.Status != Completed || first.ProgressEpisode != 25 || first.CurrentEpisode != 0 {
		t.Fatalf("%+v", first)
	}
	if second.ProgressEpisode != 4 || second.CurrentEpisode != 5 || second.PositionSeconds != 700 || second.ResumeURL == "" || second.LinkEpisode != 5 || second.Title != "Hero Story: The Long Arc" || second.Status != Watching {
		t.Fatalf("%+v", second)
	}
	if h := detail(t, l, second.ID).History; len(h) != 2 || h[0].Episode != 5 || h[1].Episode != 1 {
		t.Fatalf("%+v", h)
	}
	if h := detail(t, l, first.ID).History; len(h) != 1 || h[0].Episode != 24 {
		t.Fatalf("%+v", h)
	}
	// Now that both are known, the next one goes to the right place at once.
	it := capture(t, l, Capture{Mode: ModeAuto, Position: 1390, Duration: 1400, Page: animePage("Hero Story Episode 31")})
	if it.ID != second.ID || it.ProgressEpisode != 6 {
		t.Fatalf("%+v", it)
	}
	// An early one stays with the first part.
	if it = capture(t, l, Capture{Mode: ModeAuto, Position: 500, Duration: 1400, Page: animePage("Hero Story Episode 3")}); it.ID != first.ID || it.Status != Completed {
		t.Fatalf("%+v", it)
	}
	// The preview shows what saving will do, and sending it back changes nothing.
	p, err := l.Preview(context.Background(), animePage("Hero Story Episode 32"))
	if err != nil || p.Item == nil || p.Item.ID != second.ID || p.Detection.Episode != 7 {
		t.Fatalf("%+v %v", p, err)
	}
	it = capture(t, l, Capture{Mode: ModeSave, Episode: 7, Page: animePage("Hero Story Episode 32")})
	if it.ID != second.ID || it.CurrentEpisode != 7 || len(detail(t, l, it.ID).Numbering) != 0 {
		t.Fatalf("%+v", it)
	}
	// A number that no part has is left as the site says it.
	if it = capture(t, l, Capture{Mode: ModeSave, Page: animePage("Mushishi Episode 40")}); it.CurrentEpisode != 40 {
		t.Fatalf("%+v", it)
	}
	settle(t, l)
	if m := byProvider(t, l)["3"]; m.CurrentEpisode != 40 {
		t.Fatalf("%+v", m)
	}
}

func TestLaterPartJoinsTheLibraryByItself(t *testing.T) {
	l, _ := setup(t)
	it := capture(t, l, Capture{Mode: ModeWatched, Page: animePage("Hero Story Episode 25")})
	settle(t, l)
	it, _ = l.Get(context.Background(), it.ID)
	if it.Status != Completed {
		t.Fatalf("%+v", it)
	}
	next, created, err := l.Capture(context.Background(), Capture{Mode: ModeAuto, Position: 400, Duration: 1400, Page: animePage("Hero Story Episode 26")})
	if err != nil || !created || next.ID == it.ID || next.CurrentEpisode != 1 {
		t.Fatalf("%+v %v %v", next, created, err)
	}
	settle(t, l)
	if s := byProvider(t, l)["5"]; s == nil || s.CurrentEpisode != 1 || s.PositionSeconds != 400 || s.TotalEpisodes != 12 {
		t.Fatalf("%+v", s)
	}
}

func TestSeasonNamedButCountedFromTheFirst(t *testing.T) {
	l, _ := setup(t)
	capture(t, l, Capture{Mode: ModeSave, Page: animePage("Hero Story Episode 2")})
	capture(t, l, Capture{Mode: ModeSave, Page: animePage("Hero Story Season 2 Episode 1")})
	settle(t, l)
	it := capture(t, l, Capture{Mode: ModeSave, Page: animePage("Hero Story Season 2 Episode 30")})
	if it.ProviderID != "5" || it.CurrentEpisode != 5 {
		t.Fatalf("%+v", it)
	}
	it = capture(t, l, Capture{Mode: ModeSave, Page: animePage("Hero Story Season 2 Episode 6")})
	if it.ProviderID != "5" || it.CurrentEpisode != 6 {
		t.Fatalf("%+v", it)
	}
}

func TestShowCountedThroughSeasons(t *testing.T) {
	l, _ := setup(t)
	page := func(title string) detect.Page {
		return detect.Page{URL: "https://shows.example/" + title, Title: title}
	}
	// Dark has 3 episodes in its first season here, and 2 in the second. Saved before anybody knew that:
	capture(t, l, Capture{Mode: ModeWatched, Page: page("Dark Episode 4")})
	settle(t, l)
	it := only(t, l)
	if it.ProgressSeason != 2 || it.ProgressEpisode != 1 || it.WatchedCount != 4 {
		t.Fatalf("%+v", it)
	}
	if h := detail(t, l, it.ID).History; len(h) != 1 || h[0].Season != 2 || h[0].Episode != 1 {
		t.Fatalf("%+v", h)
	}
	// And afterwards.
	if it = capture(t, l, Capture{Mode: ModeSave, Page: page("Dark Episode 5")}); it.CurrentSeason != 2 || it.CurrentEpisode != 2 {
		t.Fatalf("%+v", it)
	}
	if it = capture(t, l, Capture{Mode: ModeSave, Page: page("Dark S02E05")}); it.CurrentSeason != 2 || it.CurrentEpisode != 2 {
		t.Fatalf("%+v", it)
	}
	if it = capture(t, l, Capture{Mode: ModeAuto, Position: 10, Duration: 3300, Page: page("Dark Episode 2")}); it.CurrentSeason != 1 || it.CurrentEpisode != 2 {
		t.Fatalf("%+v", it)
	}
}

func TestCorrectedNumbersAreRemembered(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	page := func(title string) detect.Page {
		return detect.Page{URL: "https://shows.example/" + title, Title: title}
	}
	capture(t, l, Capture{Mode: ModeSave, Page: page("Dark S01E01")})
	settle(t, l)
	// This site calls the second season its fourth, and counts from 11.
	it := capture(t, l, Capture{Mode: ModeSave, Corrected: true, Season: 2, Episode: 1, Page: page("Dark S04E11")})
	if it.CurrentSeason != 2 || it.CurrentEpisode != 1 {
		t.Fatalf("%+v", it)
	}
	it = capture(t, l, Capture{Mode: ModeAuto, Position: 1390, Duration: 1400, Page: page("Dark S04E12")})
	if it.ProgressSeason != 2 || it.ProgressEpisode != 2 || it.Status != Completed {
		t.Fatalf("%+v", it)
	}
	p, err := l.Preview(ctx, page("Dark S04E12"))
	if err != nil || p.Detection.Season != 2 || p.Detection.Episode != 2 {
		t.Fatalf("%+v %v", p, err)
	}
	rules := detail(t, l, it.ID).Numbering
	if len(rules) != 1 || rules[0].Site != "shows.example" || rules[0].Season != 4 || rules[0].From != 11 || rules[0].ToSeason != 2 || rules[0].Shift != -10 {
		t.Fatalf("%+v", rules)
	}
	// Other seasons and other sites keep their numbers.
	if p, _ = l.Preview(ctx, page("Dark S01E12")); p.Detection.Episode != 12 {
		t.Fatalf("%+v", p)
	}
	if p, _ = l.Preview(ctx, detect.Page{URL: "https://other.example/x", Title: "Dark S04E12"}); p.Detection.Season != 4 {
		t.Fatalf("%+v", p)
	}
	// It is part of a backup.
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
	if _, err := l.Restore(ctx, &back); err != nil {
		t.Fatal(err)
	}
	if rules = detail(t, l, it.ID).Numbering; len(rules) != 1 {
		t.Fatalf("%+v", rules)
	}
	if err := l.ForgetNumbering(ctx, it.ID, rules[0].ID); err != nil {
		t.Fatal(err)
	}
	if p, _ = l.Preview(ctx, page("Dark S04E12")); p.Detection.Season != 4 || p.Detection.Episode != 12 {
		t.Fatalf("%+v", p)
	}
}

func TestCorrectionWinsOverTheCount(t *testing.T) {
	l, _ := setup(t)
	capture(t, l, Capture{Mode: ModeSave, Page: animePage("Hero Story Episode 26")})
	settle(t, l)
	// The site counts a special as 26, so the person says that it belongs to the first part.
	first := byProvider(t, l)["4"]
	it := capture(t, l, Capture{Mode: ModeSave, ItemID: first.ID, Corrected: true, Episode: 26, Page: animePage("Hero Story Episode 26")})
	if it.ID != first.ID {
		t.Fatalf("%+v", it)
	}
	if it = capture(t, l, Capture{Mode: ModeSave, Page: animePage("Hero Story Episode 26")}); it.ID != first.ID {
		t.Fatalf("the correction was forgotten: %+v", it)
	}
	// A title that names another part counts from then on, even though the first part has the name.
	capture(t, l, Capture{Mode: ModeSave, Title: "Hero Story: The Long Arc", Page: detect.Page{URL: "https://second.example/w/3", Title: "Hero Story Episode 3", HasVideo: true}, Kind: detect.KindAnime})
	settle(t, l)
	if it = capture(t, l, Capture{Mode: ModeSave, Page: detect.Page{URL: "https://second.example/w/4", Title: "Hero Story Episode 4", HasVideo: true}}); it.ProviderID != "5" || it.CurrentEpisode != 4 {
		t.Fatalf("%+v", it)
	}
}

func TestBackupFromBefore(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	// As 1.8.2 wrote it, shortened to the columns that matter.
	raw := `{"app":"keeptrack","version":1,"covers":{},"tables":{
		"items":[{"id":"00000000-0000-0000-0000-0000000000a1","ids":{},"kind":"tv","kind_sure":true,"title":"Dark","title_edited":false,"original_title":"","status":"watching","favorite":false,"rating":null,"notes":"","tags":[],"genres":[],"description":"","year":2017,"score":0,"cover":"","cover_source":"","cover_edited":false,"banner":"","banner_source":"","provider":"tvmaze","provider_id":"17861","provider_url":"","air_status":"ended","runtime_minutes":0,"total_episodes":5,"aired_episodes":0,"next_airs_at":null,"next_air_episode":0,"progress_season":1,"progress_episode":2,"current_season":1,"current_episode":3,"position_seconds":60,"duration_seconds":600,"season_hint":0,"meta_state":"matched","meta_error":"","meta_attempts":0,"meta_due_at":null,"art_due_at":null,"art_attempts":0,"created_at":"2026-12-22T10:00:00+00:00","updated_at":"2026-12-22T10:00:00+00:00","last_watched_at":null,"completed_at":null}],
		"links":[{"id":"00000000-0000-0000-0000-0000000000b1","item_id":"00000000-0000-0000-0000-0000000000a1","site":"shows.example","url":"https://shows.example/dark","url_key":"shows.example/dark","page_title":"","season":0,"episode":3,"visited_at":"2026-12-22T10:00:00+00:00"}],
		"aliases":[{"title_key":"dark","season":0,"item_id":"00000000-0000-0000-0000-0000000000a1"}],
		"history":[{"item_id":"00000000-0000-0000-0000-0000000000a1","season":1,"episode":2,"site":"","url":"","position_seconds":0,"duration_seconds":0,"finished":true,"first_at":"2026-12-22T10:00:00+00:00","last_at":"2026-12-22T10:00:00+00:00"},{"item_id":"00000000-0000-0000-0000-0000000000a1","season":1,"episode":3,"site":"shows.example","url":"https://shows.example/dark","position_seconds":60,"duration_seconds":600,"finished":false,"first_at":"2026-12-22T10:00:00+00:00","last_at":"2026-12-22T10:00:00+00:00"}]}}`
	var b Backup
	if err := json.Unmarshal([]byte(raw), &b); err != nil {
		t.Fatal(err)
	}
	if sum, err := l.Restore(ctx, &b); err != nil || sum.Added != 1 {
		t.Fatalf("%+v %v", sum, err)
	}
	it := only(t, l)
	d := detail(t, l, it.ID)
	if it.ResumeURL == "" || it.CurrentEpisode != 3 || len(d.History) != 2 || len(d.Links) != 1 || d.Links[0].Season != 1 {
		t.Fatalf("%+v %+v", it, d)
	}
	if it = capture(t, l, Capture{Mode: ModeSave, Page: detect.Page{URL: "https://shows.example/4", Title: "Dark S02E01"}}); it.ID != d.ID {
		t.Fatal("the name was not restored")
	}
}
