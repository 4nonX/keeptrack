package library

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/csv"
	"encoding/xml"
	"errors"
	"io"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"keeptrack/internal/detect"
	"keeptrack/internal/trackers"
)

const (
	maxFile     = 32 << 20
	maxUnpacked = 64 << 20
)

const errDamaged = InputError("That file is damaged.")

// ImportFile reads an export of another service. The content decides which one
// it is; the name only tells Letterboxd's watchlist from its list of seen films.
func (l *Library) ImportFile(ctx context.Context, name string, r io.Reader) (ImportSummary, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return ImportSummary{}, InputError("That file is too large.")
	}
	source, entries, err := parseFile(name, data)
	if err != nil {
		return ImportSummary{}, err
	}
	sum, err := l.importEntries(ctx, entries)
	sum.Source = source
	return sum, err
}

func parseFile(name string, data []byte) (string, []trackers.Entry, error) {
	name = strings.ToLower(path.Base(strings.ReplaceAll(name, `\`, "/")))
	switch {
	case bytes.HasPrefix(data, []byte{0x1f, 0x8b}):
		zr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return "", nil, errDamaged
		}
		if data, err = readLimited(zr); err != nil {
			return "", nil, err
		}
		return parseFile(strings.TrimSuffix(name, ".gz"), data)
	case bytes.HasPrefix(data, []byte("PK\x03\x04")):
		return parseZip(data)
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if head := bytes.TrimSpace(data[:min(len(data), 2000)]); bytes.HasPrefix(head, []byte("<")) {
		entries, err := parseMAL(data)
		return "MyAnimeList", entries, err
	}
	t, err := readTable(data)
	if err != nil {
		return "", nil, err
	}
	switch {
	case t.has("Book Id", "Exclusive Shelf"):
		return "Goodreads", parseGoodreads(t), nil
	case t.has("Title", "Read Status", "Star Rating"):
		return "StoryGraph", parseStoryGraph(t), nil
	case t.has("Name", "Letterboxd URI"):
		films := newFilms()
		films.read(name, t)
		return "Letterboxd", films.list, nil
	case t.has("Const", "Title Type"):
		return "IMDb", parseIMDb(t), nil
	}
	return "", nil, InputError("KeepTrack does not know this file. It reads exports from Goodreads, StoryGraph, Letterboxd, IMDb and MyAnimeList. A KeepTrack backup is restored in the settings.")
}

func readLimited(r io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxUnpacked+1))
	if err != nil {
		return nil, errDamaged
	}
	if len(data) > maxUnpacked {
		return nil, InputError("That file is too large.")
	}
	return data, nil
}

// parseZip reads the archive that Letterboxd makes, or a zipped export of another service.
func parseZip(data []byte) (string, []trackers.Entry, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", nil, errDamaged
	}
	films, left := newFilms(), int64(maxUnpacked)
	var single []*zip.File
	for _, f := range zr.File {
		ext := path.Ext(strings.ToLower(f.Name))
		if f.FileInfo().IsDir() || (ext != ".csv" && ext != ".xml") {
			continue
		}
		single = append(single, f)
	}
	read := func(f *zip.File) ([]byte, error) {
		if left -= int64(f.UncompressedSize64); left < 0 {
			return nil, InputError("That file is too large.")
		}
		rc, err := f.Open()
		if err != nil {
			return nil, errDamaged
		}
		defer rc.Close()
		return readLimited(rc)
	}
	if len(single) == 1 {
		content, err := read(single[0])
		if err != nil {
			return "", nil, err
		}
		return parseFile(single[0].Name, content)
	}
	for _, f := range single {
		// Lists and deleted entries sit in folders of their own.
		if n := strings.ToLower(f.Name); strings.Contains(n, "/") && n != "likes/films.csv" {
			continue
		}
		content, err := read(f)
		if err != nil {
			return "", nil, err
		}
		t, err := readTable(bytes.TrimPrefix(content, []byte("\xef\xbb\xbf")))
		if err == nil && t.has("Name", "Letterboxd URI") {
			films.read(strings.ToLower(f.Name), t)
		}
	}
	if len(films.list) == 0 {
		return "", nil, InputError("There are no films in that archive. KeepTrack reads the .zip that Letterboxd makes under Settings, Data.")
	}
	return "Letterboxd", films.list, nil
}

// table is a CSV file whose columns are found by name.
type table struct {
	columns map[string]int
	rows    [][]string
}

func readTable(data []byte) (*table, error) {
	if !utf8.Valid(data) {
		// Older spreadsheet programs save Western European text one byte per letter.
		var b strings.Builder
		for _, c := range data {
			b.WriteRune(rune(c))
		}
		data = []byte(b.String())
	}
	head, _, _ := bytes.Cut(data, []byte("\n"))
	r := csv.NewReader(bytes.NewReader(data))
	r.LazyQuotes, r.FieldsPerRecord = true, -1
	if bytes.Count(head, []byte(";")) > bytes.Count(head, []byte(",")) {
		r.Comma = ';'
	}
	rows, err := r.ReadAll()
	if err != nil || len(rows) == 0 {
		return nil, InputError("That file could not be read as a table.")
	}
	t := &table{columns: map[string]int{}, rows: rows[1:]}
	for i, c := range rows[0] {
		if c = columnKey(c); c != "" {
			if _, taken := t.columns[c]; !taken {
				t.columns[c] = i
			}
		}
	}
	return t, nil
}

func columnKey(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func (t *table) has(names ...string) bool {
	for _, n := range names {
		if _, ok := t.columns[columnKey(n)]; !ok {
			return false
		}
	}
	return true
}

// each calls fn with a function that returns a row's cells by column name.
func (t *table) each(fn func(cell func(string) string)) {
	for _, row := range t.rows {
		fn(func(name string) string {
			if i, ok := t.columns[columnKey(name)]; ok && i < len(row) {
				return strings.TrimSpace(row[i])
			}
			return ""
		})
	}
}

func toNumber(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func ids(pairs ...string) map[string]string {
	m := map[string]string{}
	for i := 0; i < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			m[pairs[i]] = pairs[i+1]
		}
	}
	return m
}

func or(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func readStatus(s string) string {
	switch strings.ToLower(strings.ReplaceAll(s, " ", "-")) {
	case "read":
		return Completed
	case "currently-reading", "reading":
		return Watching
	case "did-not-finish", "dnf", "abandoned", "gave-up", "unfinished":
		return Dropped
	case "paused", "on-hold", "on-pause":
		return Paused
	}
	return Planned
}

func authors(first, more string) string {
	out := []string{}
	for one := range strings.SplitSeq(first+","+more, ",") {
		if one = strings.Join(strings.Fields(one), " "); one != "" && len(out) < 3 {
			out = append(out, one)
		}
	}
	return strings.Join(out, ", ")
}

func parseGoodreads(t *table) []trackers.Entry {
	var out []trackers.Entry
	t.each(func(cell func(string) string) {
		id := cell("Book Id")
		e := trackers.Entry{Key: id, Kind: detect.KindBook, Title: detect.BookTitle(cell("Title")), Author: authors(cell("Author"), cell("Additional Authors")),
			IDs:  ids("goodreads", id, "isbn", or(trackers.ISBN(cell("ISBN13")), trackers.ISBN(cell("ISBN")))),
			Year: toNumber(or(cell("Original Publication Year"), cell("Year Published"))), Total: toNumber(cell("Number of Pages")),
			Notes: or(trackers.PlainText(cell("My Review")), cell("Private Notes")), Tags: trackers.Shelves(cell("Bookshelves")),
			State: trackers.State{Status: readStatus(cell("Exclusive Shelf")), Season: 1, Rating: min(max(toNumber(cell("My Rating")), 0), 5) * 2}}
		if toNumber(id) > 0 {
			e.URL = "https://www.goodreads.com/book/show/" + id
		}
		if e.Status == Completed {
			e.FinishedAt = firstDay(cell("Date Read"), cell("Date Added"))
		}
		out = append(out, e)
	})
	return out
}

func firstDay(dates ...string) *time.Time {
	for _, d := range dates {
		if t := trackers.Day(d); t != nil {
			return t
		}
	}
	return nil
}

func parseStoryGraph(t *table) []trackers.Entry {
	var out []trackers.Entry
	t.each(func(cell func(string) string) {
		e := trackers.Entry{Kind: detect.KindBook, Title: detect.BookTitle(cell("Title")), Author: authors(cell("Authors"), ""),
			IDs: ids("isbn", trackers.ISBN(cell("ISBN/UID"))), Notes: trackers.PlainText(cell("Review")), Tags: strings.Split(cell("Tags"), ","),
			State: trackers.State{Status: readStatus(cell("Read Status")), Season: 1, Rating: trackers.Stars(cell("Star Rating"))}}
		if e.Status == Completed {
			e.FinishedAt = firstDay(cell("Last Date Read"), cell("Date Added"))
		}
		out = append(out, e)
	})
	return out
}

func parseIMDb(t *table) []trackers.Entry {
	var out []trackers.Entry
	t.each(func(cell func(string) string) {
		kind := ""
		switch strings.ReplaceAll(strings.ToLower(cell("Title Type")), " ", "") {
		case "movie", "tvmovie", "short", "video", "tvspecial", "tvshort":
			kind = detect.KindMovie
		case "tvseries", "tvminiseries":
			kind = detect.KindTV
		default:
			out = append(out, trackers.Entry{}) // an episode or a game; counted as skipped
			return
		}
		id := cell("Const")
		e := trackers.Entry{Key: id, Kind: kind, IDs: ids("imdb", id), Title: cell("Title"), Year: toNumber(cell("Year")),
			State: trackers.State{Status: Planned, Season: 1, Rating: min(max(toNumber(cell("Your Rating")), 0), 10)}}
		if e.Rating > 0 {
			e.Status, e.FinishedAt = Completed, trackers.Day(cell("Date Rated"))
		}
		out = append(out, e)
	})
	return out
}

// films joins the files of a Letterboxd archive, which each know something else about a film.
type films struct {
	list []trackers.Entry
	at   map[string]int
	// dated holds the films whose viewing day is known, not only the day of logging.
	dated map[string]bool
}

func newFilms() *films { return &films{at: map[string]int{}, dated: map[string]bool{}} }

func (f *films) read(file string, t *table) {
	watchlist, likes := strings.Contains(file, "watchlist"), strings.HasPrefix(file, "likes/")
	t.each(func(cell func(string) string) {
		title, year := cell("Name"), toNumber(cell("Year"))
		if title == "" {
			return
		}
		key := strings.ToLower(title) + "/" + strconv.Itoa(year)
		i, ok := f.at[key]
		if !ok {
			i = len(f.list)
			f.at[key] = i
			f.list = append(f.list, trackers.Entry{Key: key, Kind: detect.KindMovie, Title: title, Year: year, State: trackers.State{Status: Planned, Season: 1}})
		}
		e := &f.list[i]
		if likes {
			e.Favorite = true
		}
		if watchlist {
			return
		}
		e.Status = Completed
		// The diary comes with the day a film was seen, the other files with the day it was logged.
		if at := trackers.Day(cell("Watched Date")); at != nil {
			if !f.dated[key] || at.After(*e.FinishedAt) {
				e.FinishedAt, f.dated[key] = at, true
			}
		} else if at := trackers.Day(cell("Date")); at != nil && e.FinishedAt == nil {
			e.FinishedAt = at
		}
		if r := trackers.Stars(cell("Rating")); r > 0 {
			e.Rating = r
		}
		if note := trackers.PlainText(cell("Review")); note != "" {
			e.Notes = note
		}
		e.Tags = append(e.Tags, strings.Split(cell("Tags"), ",")...)
	})
}

// parseMAL reads a MyAnimeList export. Many anime sites write the same format.
func parseMAL(data []byte) ([]trackers.Entry, error) {
	var doc struct {
		XMLName xml.Name `xml:"myanimelist"`
		Anime   []struct {
			ID       int    `xml:"series_animedb_id"`
			Title    string `xml:"series_title"`
			Episodes int    `xml:"series_episodes"`
			Watched  int    `xml:"my_watched_episodes"`
			Score    int    `xml:"my_score"`
			Status   string `xml:"my_status"`
			Finished string `xml:"my_finish_date"`
			Comments string `xml:"my_comments"`
			Tags     string `xml:"my_tags"`
		} `xml:"anime"`
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	if err := dec.Decode(&doc); err != nil || len(doc.Anime) == 0 {
		return nil, InputError("That is not a MyAnimeList export with anime in it.")
	}
	out := make([]trackers.Entry, 0, len(doc.Anime))
	for _, a := range doc.Anime {
		id := ""
		if a.ID > 0 {
			id = strconv.Itoa(a.ID)
		}
		out = append(out, trackers.Entry{Key: id, Kind: detect.KindAnime, IDs: ids("mal", id), Title: a.Title, Total: a.Episodes, Notes: a.Comments,
			Tags: strings.Split(a.Tags, ","), FinishedAt: trackers.Day(a.Finished),
			State: trackers.State{Status: trackers.MALStatus(strings.TrimSpace(a.Status)), Season: 1, Episode: a.Watched, Rating: a.Score}})
	}
	return out, nil
}

// ExportCSV writes the films or books that were finished, or are still planned,
// in the format that Letterboxd or Goodreads imports. Notes stay here, because
// both sites would publish them as reviews.
func (l *Library) ExportCSV(ctx context.Context, service string, planned bool) ([]byte, error) {
	kind, status := detect.KindMovie, Completed
	if service == trackers.Goodreads {
		kind = detect.KindBook
	}
	if planned {
		status = Planned
	}
	where := `WHERE i.kind=$1 AND i.status=$2 ORDER BY i.completed_at, i.created_at`
	args := []any{kind, status}
	if service == trackers.Goodreads {
		// Goodreads takes all shelves in one file.
		where, args = `WHERE i.kind=$1 ORDER BY i.completed_at, i.created_at`, args[:1]
	}
	items, err := queryItems(ctx, l.db, where, args...)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, InputError("There is nothing to export yet.")
	}
	return writeCSV(service, items)
}

func writeCSV(service string, items []*Item) ([]byte, error) {
	var err error
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	write := func(cells ...string) error { return w.Write(cells) }
	year := func(n int) string {
		if n == 0 {
			return ""
		}
		return strconv.Itoa(n)
	}
	rating := func(it *Item, div int) string {
		if it.Rating == nil {
			return ""
		}
		return strconv.Itoa((*it.Rating + div - 1) / div)
	}
	finished := func(it *Item, layout string) string {
		if it.CompletedAt == nil {
			return ""
		}
		return it.CompletedAt.Format(layout)
	}
	if service == trackers.Goodreads {
		err = write("Title", "Author", "ISBN", "My Rating", "Average Rating", "Publisher", "Binding", "Year Published", "Original Publication Year", "Date Read", "Date Added", "Bookshelves", "My Review")
	} else {
		err = write("tmdbID", "imdbID", "Title", "Year", "Rating10", "WatchedDate", "Tags")
	}
	for _, it := range items {
		if err != nil {
			return nil, err
		}
		if service == trackers.Goodreads {
			shelf := map[string]string{Completed: "read", Watching: "currently-reading"}[it.Status]
			err = write(it.Title, it.OriginalTitle, it.IDs["isbn"], rating(it, 2), "", "", "", "", year(it.Year), finished(it, "2006/01/02"), it.CreatedAt.Format("2006/01/02"), or(shelf, "to-read"), "")
		} else {
			// Letterboxd wants quotes inside a cell written in a way of its own, so there are none.
			plain := strings.NewReplacer(`"`, "'").Replace
			err = write(it.IDs["tmdb"], it.IDs["imdb"], plain(it.Title), year(it.Year), rating(it, 1), finished(it, time.DateOnly), plain(strings.Join(it.Tags, ", ")))
		}
	}
	if err != nil {
		return nil, err
	}
	w.Flush()
	return b.Bytes(), w.Error()
}

// gone reports whether an error only says that a row is missing.
func gone(err error) bool { return errors.Is(err, pgx.ErrNoRows) || errors.Is(err, ErrNotFound) }
