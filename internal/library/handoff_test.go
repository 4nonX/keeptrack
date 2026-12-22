package library

import (
	"context"
	"strings"
	"testing"

	"keeptrack/internal/detect"
)

func TestHandoffs(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	for service, profile := range map[string]string{"letterboxd": "sam", "goodreads": "42"} {
		if err := l.Connect(ctx, service, ConnectRequest{Profile: profile, Push: true}); err != nil {
			t.Fatal(err)
		}
		round(t, l, service)
	}
	waiting := func() map[string]int {
		t.Helper()
		all, err := l.Handoffs(ctx)
		if err != nil {
			t.Fatal(err)
		}
		n := map[string]int{}
		for _, h := range all {
			n[h.List] = h.Titles
		}
		return n
	}
	if n := waiting(); len(n) != 3 || n["films"]+n["watchlist"]+n["books"] != 0 {
		t.Fatalf("what came from the profiles would be sent back: %v", n)
	}

	six := 6
	if _, err := l.Update(ctx, byTitle(t, l)["The Matrix"].ID, Patch{Rating: &six}); err != nil {
		t.Fatal(err)
	}
	film := capture(t, l, Capture{Mode: ModeSave, Status: Planned, Kind: detect.KindMovie, Title: `The "Other" Film`, Page: detect.Page{URL: "https://films.example/other", Title: "x"}})
	seven := 7
	if _, err := l.Update(ctx, byTitle(t, l)["Dune"].ID, Patch{Rating: &seven}); err != nil {
		t.Fatal(err)
	}
	if n := waiting(); n["films"] != 1 || n["watchlist"] != 1 || n["books"] != 1 {
		t.Fatalf("%v", n)
	}
	f, err := l.HandoffFile(ctx, "letterboxd", "films")
	if err != nil || f.Titles != 1 || !strings.HasSuffix(f.URL, "/letterboxd/import/") || !strings.Contains(f.CSV, "603,tt0133093,The Matrix,1999,6,2026-12-01,") {
		t.Fatalf("%+v %v", f, err)
	}
	// A change made while the file was under way is still new afterwards.
	five := 5
	if _, err := l.Update(ctx, byTitle(t, l)["The Matrix"].ID, Patch{Rating: &five}); err != nil {
		t.Fatal(err)
	}
	if err := l.HandedOver(ctx, "letterboxd", "films", f.Entries); err != nil {
		t.Fatal(err)
	}
	if n := waiting(); n["films"] != 1 {
		t.Fatalf("%v", n)
	}
	if f, err = l.HandoffFile(ctx, "letterboxd", "films"); err != nil {
		t.Fatal(err)
	}
	if err := l.HandedOver(ctx, "letterboxd", "films", f.Entries); err != nil {
		t.Fatal(err)
	}
	if n := waiting(); n["films"] != 0 {
		t.Fatalf("%v", n)
	}
	if _, err := l.HandoffFile(ctx, "letterboxd", "films"); err == nil {
		t.Fatal("an empty file was offered")
	}
	if err := l.OfferAgain(ctx, "letterboxd", "films"); err != nil {
		t.Fatal(err)
	}
	if n := waiting(); n["films"] != 1 {
		t.Fatalf("%v", n)
	}

	if f, err = l.HandoffFile(ctx, "letterboxd", "watchlist"); err != nil || !strings.Contains(f.CSV, "The 'Other' Film") {
		t.Fatalf("%+v %v", f, err)
	}
	if f, err = l.HandoffFile(ctx, "goodreads", "books"); err != nil || !strings.Contains(f.CSV, ",4,") {
		t.Fatalf("7 of 10 are 4 stars: %+v %v", f, err)
	}
	// Titles that are gone, and ids that never were, do no harm.
	if err := l.Delete(ctx, film.ID); err != nil {
		t.Fatal(err)
	}
	if err := l.HandedOver(ctx, "letterboxd", "watchlist", map[string]string{film.ID: "planned", "x": "y"}); err != nil {
		t.Fatal(err)
	}

	if err := l.SetPush(ctx, "goodreads", false); err != nil {
		t.Fatal(err)
	}
	if _, err := l.HandoffFile(ctx, "goodreads", "books"); err == nil || len(waiting()) != 2 {
		t.Fatal("sending was turned off")
	}
}
