package library

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"strings"
	"testing"

	"keeptrack/internal/detect"
)

func byTitle(t *testing.T, l *Library) map[string]*Item {
	t.Helper()
	items, err := l.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]*Item{}
	for _, i := range items {
		m[i.Title] = i
	}
	return m
}

const goodreadsFile = `Book Id,Title,Author,Author l-f,Additional Authors,ISBN,ISBN13,My Rating,Average Rating,Publisher,Binding,Number of Pages,Year Published,Original Publication Year,Date Read,Date Added,Bookshelves,Bookshelves with positions,Exclusive Shelf,My Review,Spoiler,Private Notes,Read Count,Owned Copies
44767458,"Dune (Dune, #1)",Frank Herbert,"Herbert, Frank",,"=""0441013597""","=""9780441013593""",5,4.27,Ace,Paperback,658,2019,1965,2024/03/10,2024/01/02,"favourites, scifi","favourites (#1), scifi (#2)",read,"Great.<br/>Really.",,,1,0
44492285,"Dune Messiah (Dune, #2)",Frank  Herbert,"Herbert, Frank",,"=""""","=""""",0,3.90,Ace,Paperback,,2019,1969,,2024/03/11,currently-reading,currently-reading (#1),currently-reading,,,,1,0
1,"Unknown Book",Nobody Known,"Known, Nobody",,"=""""","=""""",0,3.90,Ace,Paperback,100,2019,1969,,2024/03/11,to-read,to-read (#1),to-read,,,,0,0
`

func TestGoodreadsFile(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	sum, err := l.ImportFile(ctx, "goodreads_library_export.csv", strings.NewReader(goodreadsFile))
	if err != nil || sum.Added != 3 || sum.Source != "Goodreads" {
		t.Fatalf("%+v %v", sum, err)
	}
	settle(t, l)
	got := byTitle(t, l)
	dune := got["Dune"]
	if dune == nil || dune.Kind != detect.KindBook || dune.OriginalTitle != "Frank Herbert" || dune.ProviderID != "OL893415W" || dune.Status != Completed ||
		*dune.Rating != 10 || dune.ProgressEpisode != 658 || dune.TotalEpisodes != 658 || dune.Notes != "Great.\nReally." || len(dune.Tags) != 2 ||
		dune.CompletedAt.Format("2006-01-02") != "2024-03-10" || dune.Cover == "" || dune.Description != "A desert planet." || len(dune.Genres) != 2 {
		t.Errorf("dune: %+v", dune)
	}
	if m := got["Dune Messiah"]; m == nil || m.Status != Watching || m.ProviderID != "OL893526W" || m.TotalEpisodes != 256 {
		t.Errorf("messiah: %+v", m)
	}
	if u := got["Unknown Book"]; u == nil || u.Status != Planned || u.MetaState != "unmatched" {
		t.Errorf("unknown: %+v", u)
	}
	// The same file again changes nothing.
	if sum, err = l.ImportFile(ctx, "x.csv", strings.NewReader(goodreadsFile)); err != nil || sum.Added != 0 || len(byTitle(t, l)) != 3 {
		t.Fatalf("%+v %v", sum, err)
	}
	// Pages count like episodes, and the last page finishes the book.
	id, page := got["Dune Messiah"].ID, 100
	it, err := l.Update(ctx, id, Patch{ProgressEpisode: &page})
	if err != nil || it.Status != Watching || it.WatchedCount != 100 {
		t.Fatalf("%+v %v", it, err)
	}
	page = 256
	if it, err = l.Update(ctx, id, Patch{ProgressEpisode: &page}); err != nil || it.Status != Completed {
		t.Fatalf("%+v %v", it, err)
	}
	again := Watching
	if it, err = l.Update(ctx, id, Patch{Status: &again}); err != nil || it.ProgressEpisode != 0 {
		t.Fatalf("%+v %v", it, err)
	}
	out, err := l.ExportCSV(ctx, "goodreads", false)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(bytes.NewReader(out)).ReadAll()
	if err != nil || len(rows) != 4 || strings.Contains(string(out), "Great") {
		t.Fatalf("%v %v", rows, err)
	}
	for _, r := range rows[1:] {
		if r[0] == "Dune" && (r[2] != "9780441013593" || r[3] != "5" || r[9] != "2024/03/10" || r[11] != "read") {
			t.Errorf("%v", r)
		}
	}
}

// A film and a book of the same name are two items, and so are remakes.
func TestSameNameStaysApart(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	for range 2 {
		for name, text := range map[string]string{
			"goodreads.csv": goodreadsFile,
			"watched.csv":   "Date,Name,Year,Letterboxd URI\n2024-01-01,Dune,1984,https://boxd.it/a\n2024-01-02,Dune,2021,https://boxd.it/b\n",
		} {
			if _, err := l.ImportFile(ctx, name, strings.NewReader(text)); err != nil {
				t.Fatal(err)
			}
		}
	}
	items, _ := l.List(ctx)
	n := map[string]int{}
	for _, i := range items {
		if i.Title == "Dune" {
			n[i.Kind]++
		}
	}
	if n[detect.KindMovie] != 2 || n[detect.KindBook] != 1 {
		t.Fatalf("%v", n)
	}
}

func TestLetterboxdArchive(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, text := range map[string]string{
		"profile.csv":       "Date Joined,Username\n2020-01-01,sam\n",
		"watched.csv":       "Date,Name,Year,Letterboxd URI\n2024-05-02,The Matrix,1999,https://boxd.it/2a\n",
		"ratings.csv":       "Date,Name,Year,Letterboxd URI,Rating\n2024-05-02,The Matrix,1999,https://boxd.it/2a,4.5\n",
		"diary.csv":         "Date,Name,Year,Letterboxd URI,Rating,Rewatch,Tags,Watched Date\n2024-05-02,The Matrix,1999,https://boxd.it/x1,4.5,,\"cinema, friends\",2024-05-01\n",
		"reviews.csv":       "Date,Name,Year,Letterboxd URI,Rating,Rewatch,Review,Tags,Watched Date\n2024-05-02,The Matrix,1999,https://boxd.it/x1,4.5,,\"Whoa.\nTwice.\",,2024-05-01\n",
		"watchlist.csv":     "Date,Name,Year,Letterboxd URI\n2024-06-01,Some Later Film,2023,https://boxd.it/3b\n",
		"likes/films.csv":   "Date,Name,Year,Letterboxd URI\n2024-05-02,The Matrix,1999,https://boxd.it/2a\n",
		"deleted/diary.csv": "Date,Name,Year,Letterboxd URI,Rating,Rewatch,Tags,Watched Date\n2024-05-02,Removed Film,1999,https://boxd.it/x9,1,,,2024-05-01\n",
	} {
		f, _ := w.Create(name)
		f.Write([]byte(text))
	}
	w.Close()
	sum, err := l.ImportFile(ctx, "letterboxd-sam.zip", bytes.NewReader(b.Bytes()))
	if err != nil || sum.Added != 2 || sum.Source != "Letterboxd" {
		t.Fatalf("%+v %v", sum, err)
	}
	settle(t, l)
	got := byTitle(t, l)
	m := got["The Matrix"]
	if m == nil || m.Status != Completed || *m.Rating != 9 || !m.Favorite || m.ProviderID != "tt0133093" || m.IDs["tmdb"] != "603" || m.CompletedAt.Format("2006-01-02") != "2024-05-01" ||
		m.Notes != "Whoa.\nTwice." || len(m.Tags) != 2 {
		t.Errorf("%+v", m)
	}
	if p := got["Some Later Film"]; p == nil || p.Status != Planned || p.Year != 2023 {
		t.Errorf("%+v", p)
	}
	out, err := l.ExportCSV(ctx, "letterboxd", false)
	if err != nil || !strings.Contains(string(out), "603,tt0133093,The Matrix,1999,9,2024-05-01,") || strings.Contains(string(out), "Whoa") {
		t.Fatalf("%s %v", out, err)
	}
}

func TestOtherFiles(t *testing.T) {
	l, _ := setup(t)
	ctx := context.Background()
	imdb := "Const,Your Rating,Date Rated,Title,Original Title,URL,Title Type,IMDb Rating,Runtime (mins),Year,Genres,Num Votes,Release Date,Directors\n" +
		"tt0133093,9,2024-02-03,The Matrix,The Matrix,https://www.imdb.com/title/tt0133093,Movie,8.7,136,1999,Action,1,1999-03-31,X\n" +
		"tt5753856,8,2024-02-04,Dark,Dark,https://www.imdb.com/title/tt5753856,TV Series,8.7,60,2017,Drama,1,2017-12-01,\n" +
		"tt1,8,2024-02-04,An episode,An episode,https://www.imdb.com/title/tt1,TV Episode,8.7,60,2017,Drama,1,2017-12-01,\n"
	sum, err := l.ImportFile(ctx, "ratings.csv", strings.NewReader(imdb))
	if err != nil || sum.Added != 2 || sum.Skipped != 1 || sum.Source != "IMDb" {
		t.Fatalf("%+v %v", sum, err)
	}
	story := "Title,Authors,Contributors,ISBN/UID,Format,Read Status,Date Added,Last Date Read,Dates Read,Read Count,Star Rating,Review,Tags,Owned?\n" +
		"Dune,Frank Herbert,,9780441013593,paperback,did-not-finish,2024/01/01,,,0,2.25,,desert,No\n"
	if sum, err = l.ImportFile(ctx, "storygraph.csv", strings.NewReader(story)); err != nil || sum.Added != 1 || sum.Source != "StoryGraph" {
		t.Fatalf("%+v %v", sum, err)
	}
	settle(t, l)
	got := byTitle(t, l)
	if d := got["Dark"]; d == nil || d.Provider != "tvmaze" || d.Status != Completed || d.WatchedCount != 5 || d.IDs["tvdb"] != "334824" {
		t.Errorf("dark: %+v", d)
	}
	if d := got["Dune"]; d == nil || d.Status != Dropped || *d.Rating != 5 || d.ProviderID != "OL893415W" {
		t.Errorf("dune: %+v", d)
	}
	for _, bad := range []string{"", "hello", "a,b\n1,2\n", "<html></html>", "PK\x03\x04broken", "\x1f\x8bbroken"} {
		if _, err := l.ImportFile(ctx, "x", strings.NewReader(bad)); err == nil {
			t.Errorf("%q was accepted", bad)
		} else if _, ok := err.(InputError); !ok {
			t.Errorf("%q: %v is not worded for the person", bad, err)
		}
	}
}
