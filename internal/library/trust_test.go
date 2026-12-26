package library

import (
	"context"
	"fmt"
	"testing"
	"time"

	"keeptrack/internal/detect"
	"keeptrack/internal/meta"
)

func showPage(title string) detect.Page {
	return detect.Page{URL: "https://shows.example/" + title, Title: title, HasVideo: true}
}

func TestMisreadEpisodeDoesNotFinishAShow(t *testing.T) {
	l, _ := setup(t)
	// Dark has ended, with 3 episodes and then 2.
	capture(t, l, Capture{Mode: ModeAuto, Create: true, Position: 2600, Duration: 2700, Page: showPage("Dark S02E01")})
	settle(t, l)
	for _, title := range []string{"Dark S03E99", "Dark S03E01", "Dark S02E03", "Dark S02E99.5"} {
		for _, c := range []Capture{{Mode: ModeAuto, Position: 2600, Duration: 2700}, {Mode: ModeSave}} {
			c.Page = showPage(title)
			it := capture(t, l, c)
			if it.ProgressSeason != 2 || it.ProgressEpisode != 1 || it.Status != Watching {
				t.Fatalf("%s, %s: S%dE%d, %s", title, c.Mode, it.ProgressSeason, it.ProgressEpisode, it.Status)
			}
		}
	}
	it := capture(t, l, Capture{Mode: ModeAuto, Position: 900, Duration: 2700, Page: showPage("Dark S02E02")})
	if it.CurrentSeason != 2 || it.CurrentEpisode != 2 || it.Status != Watching {
		t.Fatalf("the right page doesn't count any more: %+v", it)
	}
	// A person who says so is believed.
	if it = capture(t, l, Capture{Mode: ModeWatched, Page: showPage("Dark S03E01")}); it.ProgressSeason != 3 || it.ProgressEpisode != 1 {
		t.Fatalf("%+v", it)
	}
}

func TestMisreadEpisodeOfAnAnime(t *testing.T) {
	l, _ := setup(t)
	page := func(n int) detect.Page { return animePage(fmt.Sprintf("Mushishi Episode %d", n)) }
	capture(t, l, Capture{Mode: ModeAuto, Create: true, Position: 700, Duration: 1400, Page: page(2)})
	settle(t, l)
	// Titles from before 1.9.0 may not know yet whether a sequel exists.
	if _, err := l.db.Exec(context.Background(), `UPDATE items SET sequel_id=NULL`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		it := capture(t, l, Capture{Mode: ModeAuto, Position: 700, Duration: 1400, Page: page(99)})
		if it.ProgressEpisode != 1 || it.Status != Watching {
			t.Fatalf("%+v", it)
		}
		settle(t, l)
	}
}

func TestRunningShowMayBeAheadOfItsList(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	capture(t, l, Capture{Mode: ModeAuto, Create: true, Position: 2600, Duration: 2700, Page: showPage("Dark S02E02")})
	settle(t, l)
	if _, err := l.db.Exec(ctx, `UPDATE items SET air_status=$1, status='watching'`, meta.Airing); err != nil {
		t.Fatal(err)
	}
	for _, s := range []struct {
		title           string
		season, episode int
	}{{"Dark S02E99", 2, 2}, {"Dark S04E01", 2, 2}, {"Dark S02E03", 2, 3}, {"Dark S03E01", 3, 1}, {"Dark S03E50", 3, 1}} {
		it := capture(t, l, Capture{Mode: ModeAuto, Position: 2600, Duration: 2700, Page: showPage(s.title)})
		if it.ProgressSeason != s.season || it.ProgressEpisode != s.episode {
			t.Fatalf("%s: S%dE%d, want S%dE%d", s.title, it.ProgressSeason, it.ProgressEpisode, s.season, s.episode)
		}
	}
}

func TestLateReportsTakeNothingBack(t *testing.T) {
	l, _ := setup(t)
	const hour = 3600
	capture(t, l, Capture{Mode: ModeAuto, Create: true, Position: 2600, Duration: 2700, Page: showPage("Severance S01E07")})
	live := capture(t, l, Capture{Mode: ModeAuto, Position: 900, Duration: 2700, Page: showPage("Severance S01E08")})

	same := func(it *Item) {
		t.Helper()
		if it.CurrentEpisode != 8 || it.PositionSeconds != 900 || it.ResumeURL != live.ResumeURL || it.LinkURL != live.LinkURL || !it.LastWatchedAt.Equal(*live.LastWatchedAt) {
			t.Fatalf("a late report replaced newer progress: %+v", it)
		}
	}
	// An earlier episode, and an earlier place in the same one.
	same(capture(t, l, Capture{Mode: ModeAuto, Position: 600, Duration: 2700, Age: hour, Page: showPage("Severance S01E05")}))
	same(capture(t, l, Capture{Mode: ModeAuto, Position: 300, Duration: 2700, Age: hour, Page: showPage("Severance S01E08")}))
	h := detail(t, l, live.ID).History
	if h[0].Episode != 8 || h[0].PositionSeconds != 900 {
		t.Fatalf("%+v", h)
	}
	for _, w := range h {
		if w.Episode == 5 && time.Since(w.LastAt) < 50*time.Minute {
			t.Fatalf("it counts as watched just now: %+v", w)
		}
	}
	// What it adds is kept.
	it := capture(t, l, Capture{Mode: ModeAuto, Position: 2600, Duration: 2700, Age: hour, Page: showPage("Severance S01E09")})
	same(it)
	if it.ProgressEpisode != 9 {
		t.Fatalf("%+v", it)
	}
	// So is a late one with nothing after it, under the time when it was watched.
	it = capture(t, l, Capture{Mode: ModeAuto, Create: true, Position: 700, Duration: 2700, Age: hour, Page: showPage("Silo S01E03")})
	if it.CurrentEpisode != 3 || it.PositionSeconds != 700 || time.Since(*it.LastWatchedAt) < 50*time.Minute {
		t.Fatalf("%+v", it)
	}
}

func TestLateReportStaysInItsRound(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	it := capture(t, l, Capture{Mode: ModeWatched, Page: showPage("Dark S02E02")})
	settle(t, l)
	if _, err := l.Rewatch(ctx, it.ID); err != nil {
		t.Fatal(err)
	}
	it = capture(t, l, Capture{Mode: ModeAuto, Position: 2600, Duration: 2700, Age: 3600, Page: showPage("Dark S02E02")})
	if it.ProgressSeason != 1 || it.ProgressEpisode != 0 || !it.Rewatching || it.CurrentEpisode != 0 {
		t.Fatalf("%+v", it)
	}
}
