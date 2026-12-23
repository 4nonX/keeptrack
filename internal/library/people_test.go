package library

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"keeptrack/internal/detect"
	"keeptrack/internal/fakes"
	"keeptrack/internal/meta"
	"keeptrack/internal/trackers"
)

// everything returns all that a person has, to see whether it changed.
func everything(t *testing.T, l *Library) string {
	t.Helper()
	ctx := context.Background()
	b, err := l.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// A backup lists rows as PostgreSQL returns them, and that order can change by itself.
	tables := map[string][]string{}
	for name, data := range b.Tables {
		var rows []json.RawMessage
		if err := json.Unmarshal(data, &rows); err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			tables[name] = append(tables[name], string(row))
		}
		slices.Sort(tables[name])
	}
	connections, err := l.Connections(ctx)
	if err != nil {
		t.Fatal(err)
	}
	handoffs, err := l.Handoffs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var state string
	if err := l.db.QueryRow(ctx, `SELECT coalesce(json_agg(s ORDER BY service, remote_key), '[]')::text FROM sync_state s WHERE person_id=$1`, l.person).Scan(&state); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal([]any{tables, b.Covers, b.Look, connections, handoffs, state})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestPeopleAreSeparate(t *testing.T) {
	sam, _ := setup(t)
	alex := newcomer(t, sam, "alex")
	ctx := context.Background()
	announced := map[string]int{}
	sam.announce = func(person, _ string) { announced[person]++ }

	dark := Capture{Mode: ModeWatched, Page: detect.Page{URL: "https://shows.example/dark", Title: "Dark S01E02"}}
	samsDark := capture(t, sam, dark)
	settle(t, sam)
	if announced[sam.person] == 0 || announced[alex.person] != 0 {
		t.Fatalf("the wrong devices were told: %v", announced)
	}
	samsDark = byTitle(t, sam)["Dark"]
	eight, note := 8, "sam's own note"
	if _, err := sam.Update(ctx, samsDark.ID, Patch{Rating: &eight, Notes: &note}); err != nil {
		t.Fatal(err)
	}
	if err := sam.SaveSiteRule(ctx, SiteRule{Site: "shows.example", TitleSelector: "h1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := sam.SaveLook(ctx, Look{Mode: "dark"}); err != nil {
		t.Fatal(err)
	}
	link := func(l *Library, id string) string {
		d, err := l.Detail(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return d.Links[0].ID
	}(sam, samsDark.ID)
	if err := sam.Connect(ctx, trackers.Goodreads, ConnectRequest{Profile: "42", Push: true}); err != nil {
		t.Fatal(err)
	}
	round(t, sam, trackers.Goodreads)
	before := everything(t, sam)

	// Alex sees none of it, not even when looking for the same page or title.
	if items, err := alex.List(ctx); err != nil || len(items) != 0 {
		t.Fatalf("%v %v", items, err)
	}
	if sites, err := alex.Sites(ctx); err != nil || len(sites) != 0 {
		t.Fatalf("%v %v", sites, err)
	}
	if rules, err := alex.SiteRules(ctx); err != nil || len(rules) != 0 {
		t.Fatalf("%v %v", rules, err)
	}
	if k, err := alex.Look(ctx); err != nil || k.Mode != "auto" {
		t.Fatalf("%+v %v", k, err)
	}
	if all, err := alex.Connections(ctx); err != nil || len(all) != 0 {
		t.Fatalf("%v %v", all, err)
	}
	if p, err := alex.Preview(ctx, dark.Page); err != nil || p.Item != nil {
		t.Fatalf("%+v %v", p, err)
	}
	if b, err := alex.Export(ctx); err != nil || strings.Contains(string(b.Tables["items"]), "Dark") || len(b.Covers) != 0 {
		t.Fatalf("%+v %v", b, err)
	}
	if has, err := alex.HasArtwork(ctx, samsDark.Cover); err != nil || has {
		t.Fatalf("the cover is open to alex: %v", err)
	}
	if has, err := sam.HasArtwork(ctx, samsDark.Cover); err != nil || !has {
		t.Fatalf("the cover is closed to sam: %v", err)
	}

	// Knowing an id does not help either.
	own := capture(t, alex, Capture{Mode: ModeSave, Page: detect.Page{URL: "https://go.dev/blog/x", Title: "Post"}})
	png := []byte("\x89PNG\r\n\x1a\nx")
	for name, try := range map[string]func() error{
		"get":         func() error { _, err := alex.Get(ctx, samsDark.ID); return err },
		"detail":      func() error { _, err := alex.Detail(ctx, samsDark.ID); return err },
		"update":      func() error { _, err := alex.Update(ctx, samsDark.ID, Patch{Rating: &eight}); return err },
		"advance":     func() error { _, err := alex.Advance(ctx, samsDark.ID, 1); return err },
		"delete":      func() error { return alex.Delete(ctx, samsDark.ID) },
		"rematch":     func() error { _, err := alex.Rematch(ctx, samsDark.ID, meta.TVmaze, "17861"); return err },
		"refresh":     func() error { _, err := alex.Refresh(ctx, samsDark.ID); return err },
		"merge from":  func() error { _, err := alex.Merge(ctx, samsDark.ID, own.ID); return err },
		"merge into":  func() error { _, err := alex.Merge(ctx, own.ID, samsDark.ID); return err },
		"cover":       func() error { _, err := alex.SetCover(ctx, samsDark.ID, png, "png"); return err },
		"add link":    func() error { return alex.AddLink(ctx, samsDark.ID, "https://other.example/") },
		"delete link": func() error { return alex.DeleteLink(ctx, samsDark.ID, link) },
		"own link":    func() error { return alex.DeleteLink(ctx, own.ID, link) },
		"capture": func() error {
			_, _, err := alex.Capture(ctx, Capture{Mode: ModeSave, ItemID: samsDark.ID, Page: dark.Page})
			return err
		},
		"site rule":  func() error { return alex.DeleteSiteRule(ctx, "shows.example") },
		"push":       func() error { return alex.SetPush(ctx, trackers.Goodreads, false) },
		"sync":       func() error { return alex.SyncNow(ctx, trackers.Goodreads) },
		"disconnect": func() error { return alex.Disconnect(ctx, trackers.Goodreads) },
		"hand-off":   func() error { _, err := alex.HandoffFile(ctx, trackers.Goodreads, "books"); return err },
	} {
		if err := try(); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: got %v", name, err)
		}
	}

	// The same titles, sites and services side by side.
	alexDark := capture(t, alex, dark)
	settle(t, alex)
	alexDark = byTitle(t, alex)["Dark"]
	if alexDark.ID == samsDark.ID || alexDark.ProviderID != samsDark.ProviderID || alexDark.Rating != nil || alexDark.Notes != "" {
		t.Fatalf("%+v", alexDark)
	}
	if err := alex.SaveSiteRule(ctx, SiteRule{Site: "shows.example", TitleSelector: "h2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := alex.SaveLook(ctx, Look{Mode: "light"}); err != nil {
		t.Fatal(err)
	}
	if err := alex.Connect(ctx, trackers.Goodreads, ConnectRequest{Profile: "42", Push: true}); err != nil {
		t.Fatal(err)
	}
	if c := round(t, alex, trackers.Goodreads); c.Received != 3 {
		t.Fatalf("%+v", c)
	}
	// Reporting a hand-off with the id of somebody else's book is ignored.
	if err := alex.HandedOver(ctx, trackers.Goodreads, "books", map[string]string{byTitle(t, sam)["Dune"].ID: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := alex.Disconnect(ctx, trackers.Goodreads); err != nil {
		t.Fatal(err)
	}
	if err := alex.Delete(ctx, alexDark.ID); err != nil {
		t.Fatal(err)
	}
	if after := everything(t, sam); after != before {
		t.Fatalf("sam's library changed:\n%s\n%s", before, after)
	}

	// Without a person nothing is reachable at all.
	nobody := sam.For("")
	if items, err := nobody.List(ctx); err == nil {
		t.Fatalf("a library without a person listed %d items", len(items))
	}
	if _, _, err := nobody.Capture(ctx, dark); err == nil {
		t.Fatal("a library without a person took a page")
	}

	// Somebody who is removed takes everything along, and only their own.
	if _, err := sam.db.Exec(ctx, `DELETE FROM people WHERE id=$1`, alex.person); err != nil {
		t.Fatal(err)
	}
	if after := everything(t, sam); after != before {
		t.Fatal("removing alex changed sam's library")
	}
}

// Two people with an account each on the same service.
func TestAccountsOfTwoPeople(t *testing.T) {
	sam, f := setup(t)
	alex := newcomer(t, sam, "alex")
	ctx := context.Background()
	f.Accounts.AniList[3] = &fakes.Listed{Status: fakes.Watching, Progress: 9}
	login(t, sam, f, trackers.AniList)
	round(t, sam, trackers.AniList)
	capture(t, alex, Capture{Mode: ModeWatched, Page: detect.Page{URL: "https://anime.example/f/10", Title: "Sousou no Frieren Episode 10"}})
	settle(t, alex)

	// Alex's titles stay out of Sam's account, and Sam's out of Alex's library.
	round(t, sam, trackers.AniList)
	if f.Accounts.AniList[1] != nil || byTitle(t, alex)["Mushishi"] != nil || len(byTitle(t, sam)) != 1 {
		t.Fatalf("%+v", f.Accounts.AniList)
	}
	// A login that Alex starts leaves Sam's alone, and the token that Sam has is not used for it.
	if err := alex.Connect(ctx, trackers.AniList, ConnectRequest{App: trackers.App{ClientID: "123"}}); err != nil {
		t.Fatal(err)
	}
	if c := conn(t, sam, trackers.AniList); c.State != connActive || c.Account != "sam-ani" {
		t.Fatalf("%+v", c)
	}
	raw, err := alex.loadConnection(ctx, trackers.AniList)
	if err != nil || raw.State != connPending || raw.Tokens.Access != "" {
		t.Fatalf("%+v %v", raw, err)
	}
	// The secret of Sam's app is not filled in for Alex either.
	if err := sam.Connect(ctx, trackers.Trakt, ConnectRequest{App: trackers.App{ClientID: "trakt-client", ClientSecret: "trakt-secret"}}); err != nil {
		t.Fatal(err)
	}
	if err := alex.Connect(ctx, trackers.Trakt, ConnectRequest{App: trackers.App{ClientID: "trakt-client"}}); err == nil {
		t.Fatal("alex connected with the secret of sam's app")
	}
	all, err := sam.For("").everyConnection(ctx)
	if err != nil || len(all) != 3 {
		t.Fatalf("the background work sees %d connections: %v", len(all), err)
	}
}

func TestRestoreIntoAnotherLibrary(t *testing.T) {
	sam, _ := setup(t)
	alex := newcomer(t, sam, "alex")
	ctx := context.Background()
	it := capture(t, sam, Capture{Mode: ModeWatched, Page: detect.Page{URL: "https://shows.example/dark", Title: "Dark S01E02"}})
	capture(t, sam, Capture{Mode: ModeSave, Page: detect.Page{URL: "https://go.dev/blog/routing", Title: "Routing"}})
	if err := sam.SaveSiteRule(ctx, SiteRule{Site: "shows.example", TitleSelector: "h1"}); err != nil {
		t.Fatal(err)
	}
	settle(t, sam)
	b, err := sam.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := json.Marshal(b); strings.Contains(string(raw), "person_id") || strings.Contains(string(raw), sam.person) {
		t.Fatalf("the backup names the person: %s", raw)
	}
	// A file that claims to be Sam's still goes to the person who restores it.
	for name, rows := range b.Tables {
		b.Tables[name] = json.RawMessage(strings.ReplaceAll(string(rows), `{"`, `{"person_id": "`+sam.person+`", "`))
	}
	before := everything(t, sam)
	for i, want := range []ImportSummary{{Added: 2}, {Skipped: 2}} {
		if sum, err := alex.Restore(ctx, b); err != nil || sum != want {
			t.Fatalf("restore %d: %+v %v", i+1, sum, err)
		}
	}
	got := byTitle(t, alex)
	d, err := alex.Detail(ctx, got["Dark"].ID)
	if err != nil || len(got) != 2 || d.ID == it.ID || len(d.Links) != 1 || len(d.History) != 1 || len(d.Episodes) != 5 || d.WatchedCount != 2 {
		t.Fatalf("%+v %v", d, err)
	}
	if rules, err := alex.SiteRules(ctx); err != nil || len(rules) != 1 {
		t.Fatalf("%v %v", rules, err)
	}
	// The names came along: the next episode is recognised.
	if next := capture(t, alex, Capture{Mode: ModeWatched, Page: detect.Page{URL: "https://other.example/3", Title: "Dark S01E03"}}); next.ID != d.ID {
		t.Fatalf("%+v", next)
	}
	if after := everything(t, sam); after != before {
		t.Fatal("restoring for alex changed sam's library")
	}
	// Once Sam's items are gone their ids are free, and restoring still adds nothing twice.
	if _, err := sam.db.Exec(ctx, `DELETE FROM people WHERE id=$1`, sam.person); err != nil {
		t.Fatal(err)
	}
	if sum, err := alex.Restore(ctx, b); err != nil || sum.Added != 0 {
		t.Fatalf("%+v %v", sum, err)
	}
}
