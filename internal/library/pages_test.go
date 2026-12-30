package library

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// menu shows pages by name, and the built-in ones by id.
func menu(pages []Page) string {
	names := []string{}
	for _, p := range pages {
		names = append(names, or(p.Name, p.ID))
	}
	return strings.Join(names, " ")
}

func TestPages(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	want := func(pages []Page, err error, names string) []Page {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		saved, err := l.Pages(ctx)
		if err != nil || menu(pages) != names || !slices.Equal(saved, pages) {
			t.Fatalf("got %q, saved %q, want %q (%v)", menu(pages), menu(saved), names, err)
		}
		return pages
	}
	pages, err := l.Pages(ctx)
	want(pages, err, "watch library sites import settings")
	pages, err = l.AddPage(ctx, "  Recipes ")
	want(pages, err, "watch library Recipes sites import settings")
	pages, err = l.AddPage(ctx, "Work")
	pages = want(pages, err, "watch library Recipes Work sites import settings")
	recipes, work := pages[2].ID, pages[3].ID
	for _, bad := range []string{"", "  ", "a,b", "RECIPES", strings.Repeat("x", 41)} {
		if _, err := l.AddPage(ctx, bad); !errors.As(err, new(InputError)) {
			t.Errorf("the name %q was accepted: %v", bad, err)
		}
	}

	// The order holds, whatever another device didn't know about.
	pages, err = l.OrderPages(ctx, []string{recipes, "settings", "nope", "watch", "library", "sites", "import"})
	want(pages, err, "Recipes settings watch library sites import Work")

	// A page shows what is tagged with its name, in any case, so a new name goes to the items too.
	add := func(l *Library, url string, tags ...string) string {
		t.Helper()
		it, _, err := l.AddURL(ctx, Address{URL: url})
		if err != nil {
			t.Fatal(err)
		}
		if it, err = l.AddTags(ctx, it.ID, tags); err != nil {
			t.Fatal(err)
		}
		return it.ID
	}
	soup, other := add(l, "http://127.0.0.1:1/soup", "quick", "recipes"), add(l, "http://127.0.0.1:1/other", "quick")
	alex := newcomer(t, l, "alex")
	theirs := add(alex, "http://127.0.0.1:1/soup", "Recipes")
	tags := func(l *Library, id, names string) {
		t.Helper()
		it, err := l.Get(ctx, id)
		if err != nil || strings.Join(it.Tags, " ") != names {
			t.Fatalf("got tags %v, want %q (%v)", it.Tags, names, err)
		}
	}
	if _, err := l.RenamePage(ctx, recipes, "work"); err == nil {
		t.Error("two pages got the same name")
	}
	pages, err = l.RenamePage(ctx, recipes, "Cooking")
	want(pages, err, "Cooking settings watch library sites import Work")
	tags(l, soup, "quick Cooking")
	tags(l, other, "quick")
	tags(alex, theirs, "Recipes")
	if _, err := l.AddTags(ctx, soup, []string{"cooking", "soup"}); err != nil {
		t.Fatal(err)
	}
	tags(l, soup, "quick Cooking soup")

	// Built-in pages stay, and nobody reaches the pages of somebody else.
	for _, id := range []string{"watch", "nope", ""} {
		if _, err := l.DeletePage(ctx, id); !errors.Is(err, errNoPage) {
			t.Errorf("deleting %q: %v", id, err)
		}
		if _, err := l.RenamePage(ctx, id, "New"); !errors.Is(err, errNoPage) {
			t.Errorf("renaming %q: %v", id, err)
		}
	}
	if _, err := alex.DeletePage(ctx, work); !errors.Is(err, errNoPage) {
		t.Errorf("deleted a page of somebody else: %v", err)
	}

	b, err := l.Export(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pages, err = l.DeletePage(ctx, work)
	want(pages, err, "Cooking settings watch library sites import")
	pages, err = l.DeletePage(ctx, recipes)
	want(pages, err, "settings watch library sites import")
	tags(l, soup, "quick Cooking soup")

	// A restore adds the pages that are missing, and takes the order only where none was chosen.
	for range 2 {
		if _, err := l.Restore(ctx, b); err != nil {
			t.Fatal(err)
		}
		pages, err = l.Pages(ctx)
		want(pages, err, "settings watch library sites import Cooking Work")
	}
	sam := newcomer(t, l, "sam2")
	if _, err := sam.Restore(ctx, b); err != nil {
		t.Fatal(err)
	}
	if pages, err = sam.Pages(ctx); err != nil || menu(pages) != "Cooking settings watch library sites import Work" {
		t.Fatalf("got %q (%v)", menu(pages), err)
	}
}

// A restore that brings the first pages must not write over one that another device just made.
func TestRestoreKeepsAPageMadeMeanwhile(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	tx, err := l.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if err := l.restorePages(ctx, tx, []Page{{ID: "x", Name: "Old"}}); err != nil {
		t.Fatal(err)
	}
	made := make(chan error, 1)
	go func() {
		_, err := l.AddPage(ctx, "New")
		made <- err
	}()
	select {
	case err := <-made:
		t.Fatalf("the page was made in the middle of the restore (%v)", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-made; err != nil {
		t.Fatal(err)
	}
	pages, err := l.Pages(ctx)
	if err != nil || !strings.Contains(menu(pages), "Old") || !strings.Contains(menu(pages), "New") {
		t.Fatalf("got %q (%v)", menu(pages), err)
	}
}
