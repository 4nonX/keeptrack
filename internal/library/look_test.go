package library

import (
	"context"
	"slices"
	"strings"
	"testing"
)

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
