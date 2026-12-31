package library

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestGroups(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	names := func(k *Look) string {
		out := []string{}
		for _, g := range k.Groups {
			out = append(out, g.Name+"="+strings.Join(g.Kinds, "+")+"#"+g.Tag)
		}
		return strings.Join(out, " ")
	}
	const usual = "Anime=anime# TV shows=tv# Movies=movie# Books=book# Videos=video# Bookmarks=link#"
	// A look from before there were groups gets the usual ones.
	if _, err := l.db.Exec(ctx, `INSERT INTO look (person_id, data) VALUES ($1,'{"mode":"dark"}')`, l.person); err != nil {
		t.Fatal(err)
	}
	k, err := l.Look(ctx)
	if err != nil || k.Mode != "dark" || names(k) != usual {
		t.Fatalf("%+v %v", k, err)
	}
	for name, bad := range map[string][]Group{
		"no name":        {{ID: "a", Kinds: []string{"tv"}}},
		"long name":      {{ID: "a", Name: strings.Repeat("x", 41), Kinds: []string{"tv"}}},
		"no id":          {{Name: "A", Kinds: []string{"tv"}}},
		"reserved id":    {{ID: "other", Name: "A", Kinds: []string{"tv"}}},
		"same id":        {{ID: "a", Name: "A", Tag: "a"}, {ID: "a", Name: "B", Tag: "b"}},
		"nothing in it":  {{ID: "a", Name: "A"}},
		"unknown type":   {{ID: "a", Name: "A", Tag: "a", Kinds: []string{"nope"}}},
		"type twice":     {{ID: "a", Name: "A", Kinds: []string{"tv"}}, {ID: "b", Name: "B", Tag: "b", Kinds: []string{"tv"}}},
		"comma in a tag": {{ID: "a", Name: "A", Tag: "a,b"}},
	} {
		if _, err := l.SaveLook(ctx, Look{Groups: bad}); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := l.SaveLook(ctx, Look{Groups: []Group{{ID: "m", Name: " Manga  time ", Tag: " manga "}, {ID: "tv", Name: "Shows", Kinds: []string{"tv", "anime"}}}}); err != nil {
		t.Fatal(err)
	}
	if k, err = l.Look(ctx); err != nil || names(k) != "Manga time=#manga Shows=tv+anime#" {
		t.Fatalf("%q %v", names(k), err)
	}
	// Having none is a choice too.
	if _, err := l.SaveLook(ctx, Look{Groups: []Group{}}); err != nil {
		t.Fatal(err)
	}
	if k, err = l.Look(ctx); err != nil || len(k.Groups) != 0 {
		t.Fatalf("%q %v", names(k), err)
	}
}

func TestLook(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	k, err := l.Look(ctx)
	if err != nil || k.Mode != "auto" || k.Palette != "sea" || !slices.Equal(k.Home, defaultHome) {
		t.Fatalf("%+v %v", k, err)
	}
	for name, bad := range map[string]Look{
		"palette": {Palette: "nope"}, "accent": {Accent: "red;}"}, "section": {Home: []string{"nope"}},
		"twice": {Home: []string{"planned", "planned"}}, "css": {CSS: strings.Repeat("x", maxCSS+1)},
	} {
		if _, err := l.SaveLook(ctx, bad); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := l.SaveLook(ctx, Look{Mode: "dark", Accent: "#ff0088", Home: []string{}, CSS: "a{}"}); err != nil {
		t.Fatal(err)
	}
	if k, err = l.Look(ctx); err != nil || k.Mode != "dark" || k.Accent != "#ff0088" || len(k.Home) != 0 || k.Corners != "soft" {
		t.Fatalf("%+v %v", k, err)
	}

	// Backups carry the look, but a restore does not replace a chosen one.
	b, err := l.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.SaveLook(ctx, Look{Mode: "light"}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"light", "dark"} {
		if _, err := l.Restore(ctx, b); err != nil {
			t.Fatal(err)
		}
		if k, err = l.Look(ctx); err != nil || k.Mode != want {
			t.Fatalf("want %s, got %+v %v", want, k, err)
		}
		if _, err := l.db.Exec(ctx, `DELETE FROM look`); err != nil {
			t.Fatal(err)
		}
	}
}
