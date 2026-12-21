package library

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"log/slog"
	"math"
	"regexp"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"keeptrack/internal/detect"
	"keeptrack/internal/fetch"
	"keeptrack/internal/meta"
)

const maxImport = 2000

// ImportEntry is one page of a tab or bookmark import.
type ImportEntry struct {
	URL       string           `json:"url"`
	PageTitle string           `json:"page_title"`
	Detection detect.Detection `json:"detection"`
	// Known is set when the page already belongs to an item.
	Known *Item `json:"known"`
}

var (
	reLinkInText = regexp.MustCompile(`https?://[^\s<>"'|\])]+`)
	reLineNoise  = regexp.MustCompile(`^[\s\-*•|,;\[\]()"']+|[\s\-•|,;\[\]()"']+$`)
)

// ParseLinks reads addresses from pasted text, lists such as OneTab's, or a bookmarks file.
func (l *Library) ParseLinks(ctx context.Context, text string) ([]ImportEntry, error) {
	var pages []detect.Page
	seen := map[string]bool{}
	add := func(raw, title string) {
		if _, err := fetch.ValidURL(raw); err != nil || seen[detect.URLKey(raw)] {
			return
		}
		seen[detect.URLKey(raw)] = true
		pages = append(pages, detect.Page{URL: raw, Title: title})
	}
	if lower := strings.ToLower(text); strings.Contains(lower, "<a ") && strings.Contains(lower, "href=") {
		root, err := html.Parse(strings.NewReader(text))
		if err != nil {
			return nil, InputError("That bookmarks file could not be read.")
		}
		for n := range root.Descendants() {
			if n.Type != html.ElementNode || n.DataAtom != atom.A {
				continue
			}
			var b strings.Builder
			for d := range n.Descendants() {
				if d.Type == html.TextNode {
					b.WriteString(d.Data)
				}
			}
			for _, a := range n.Attr {
				if a.Key == "href" {
					add(a.Val, strings.TrimSpace(b.String()))
				}
			}
		}
	} else {
		sc := bufio.NewScanner(strings.NewReader(text))
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			links := reLinkInText.FindAllString(sc.Text(), -1)
			title := ""
			if len(links) == 1 {
				title = reLineNoise.ReplaceAllString(strings.Replace(sc.Text(), links[0], "", 1), "")
			}
			for _, u := range links {
				add(u, title)
			}
		}
		if err := sc.Err(); err != nil {
			return nil, InputError("One of the lines is too long to read.")
		}
	}
	if len(pages) == 0 {
		return nil, InputError("There are no web addresses in that text.")
	}
	return l.PreviewPages(ctx, pages)
}

// PreviewPages works out what each page is, reading the ones that came without a title.
func (l *Library) PreviewPages(ctx context.Context, pages []detect.Page) ([]ImportEntry, error) {
	if len(pages) > maxImport {
		return nil, InputError("That is more than 2000 links. Import them in smaller parts.")
	}

	// Pages without a title are read, a few at a time.
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for i := range pages {
		if pages[i].Title != "" {
			continue
		}
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			pages[i] = l.readPage(ctx, pages[i].URL)
		})
	}
	wg.Wait()

	out := make([]ImportEntry, 0, len(pages))
	for _, p := range pages {
		pv, err := l.Preview(ctx, p)
		if err != nil {
			return nil, err
		}
		title := p.Title
		if title == "" {
			title = p.OGTitle
		}
		out = append(out, ImportEntry{URL: p.URL, PageTitle: title, Detection: pv.Detection, Known: pv.Item})
	}
	return out, nil
}

// ImportSummary says what an import did.
type ImportSummary struct {
	Added   int `json:"added"`
	Updated int `json:"updated"`
	Skipped int `json:"skipped"`
}

// ImportList saves reviewed entries.
func (l *Library) ImportList(ctx context.Context, entries []Capture) (ImportSummary, error) {
	var sum ImportSummary
	if len(entries) > maxImport {
		return sum, InputError("That is more than 2000 links. Import them in smaller parts.")
	}
	for _, c := range entries {
		c.Mode = ModeSave
		_, created, err := l.Capture(ctx, c)
		var bad InputError
		switch {
		case errors.As(err, &bad):
			sum.Skipped++
		case err != nil:
			return sum, err
		case created:
			sum.Added++
		default:
			sum.Updated++
		}
	}
	return sum, nil
}

type listed struct {
	status   string
	progress int
	rating   int
	notes    string
	tags     []string
}

// mergeListed brings an entry from another service in without losing newer progress here.
func (l *Library) mergeListed(ctx context.Context, r meta.Result, e listed) (created bool, err error) {
	id, created, err := l.upsertResult(ctx, r, func(tx pgx.Tx, it *Item, created bool) error {
		if created {
			if err := l.setStatus(ctx, tx, it, e.status); err != nil {
				return err
			}
		}
		if e.progress > it.ProgressEpisode {
			it.ProgressSeason, it.ProgressEpisode = 1, e.progress
			if err := l.settleCompletion(ctx, tx, it, false); err != nil {
				return err
			}
		}
		if it.Rating == nil && e.rating > 0 && e.rating <= 10 {
			it.Rating = &e.rating
		}
		if it.Notes == "" {
			it.Notes = e.notes
		}
		it.Tags = cleanTags(append(it.Tags, e.tags...))
		return nil
	})
	if err == nil {
		l.notify(id)
	}
	return created, err
}

// ImportAniList copies a public AniList profile.
func (l *Library) ImportAniList(ctx context.Context, user string) (ImportSummary, error) {
	var sum ImportSummary
	user = strings.TrimSpace(user)
	if user == "" {
		return sum, InputError("Enter an AniList user name.")
	}
	entries, err := l.meta.AniListProfile(ctx, user)
	if errors.Is(err, meta.ErrNotFound) {
		return sum, InputError("AniList has no public list for that user name.")
	}
	if err != nil {
		return sum, err
	}
	status := map[string]string{"CURRENT": Watching, "REPEATING": Watching, "PLANNING": Planned, "COMPLETED": Completed, "PAUSED": Paused, "DROPPED": Dropped}
	for _, e := range entries {
		st := status[e.Status]
		if st == "" {
			st = Planned
		}
		created, err := l.mergeListed(ctx, e.Media, listed{status: st, progress: e.Progress, rating: int(math.Round(e.Score)), notes: e.Notes})
		if err != nil {
			return sum, err
		}
		if created {
			sum.Added++
		} else {
			sum.Updated++
		}
	}
	l.wakeAll()
	return sum, nil
}

type malAnime struct {
	ID       int    `xml:"series_animedb_id"`
	Title    string `xml:"series_title"`
	Episodes int    `xml:"series_episodes"`
	Watched  int    `xml:"my_watched_episodes"`
	Score    int    `xml:"my_score"`
	Status   string `xml:"my_status"`
	Comments string `xml:"my_comments"`
	Tags     string `xml:"my_tags"`
}

// ImportMAL reads a MyAnimeList export, plain or gzipped. Many anime sites write the same format.
func (l *Library) ImportMAL(ctx context.Context, r io.Reader) (ImportSummary, error) {
	var sum ImportSummary
	data, err := io.ReadAll(io.LimitReader(r, 32<<20))
	if err != nil {
		return sum, err
	}
	if bytes.HasPrefix(data, []byte{0x1f, 0x8b}) {
		zr, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			return sum, InputError("That file is damaged.")
		}
		if data, err = io.ReadAll(io.LimitReader(zr, 64<<20)); err != nil {
			return sum, InputError("That file is damaged.")
		}
	}
	var doc struct {
		XMLName xml.Name   `xml:"myanimelist"`
		Anime   []malAnime `xml:"anime"`
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	if err := dec.Decode(&doc); err != nil || len(doc.Anime) == 0 {
		return sum, InputError("That is not a MyAnimeList export with anime in it.")
	}
	var ids []int
	for _, a := range doc.Anime {
		if a.ID > 0 {
			ids = append(ids, a.ID)
		}
	}
	known, err := l.meta.AnimeByMalID(ctx, ids)
	if err != nil {
		// The background lookup finds the rest by title.
		slog.Warn("could not look up the whole list at once", "error", err)
	}
	for _, a := range doc.Anime {
		e := listed{status: malStatus(a.Status), progress: a.Watched, rating: a.Score, notes: strings.TrimSpace(a.Comments), tags: strings.Split(a.Tags, ",")}
		var created bool
		var err error
		if res, ok := known[a.ID]; ok {
			created, err = l.mergeListed(ctx, res, e)
		} else if strings.TrimSpace(a.Title) == "" {
			sum.Skipped++
			continue
		} else {
			created, err = l.addListedByTitle(ctx, a, e)
		}
		if err != nil {
			return sum, err
		}
		if created {
			sum.Added++
		} else {
			sum.Updated++
		}
	}
	l.wakeAll()
	return sum, nil
}

func malStatus(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "watching", "1":
		return Watching
	case "completed", "2":
		return Completed
	case "on-hold", "on hold", "3":
		return Paused
	case "dropped", "4":
		return Dropped
	}
	return Planned
}

func (l *Library) addListedByTitle(ctx context.Context, a malAnime, e listed) (bool, error) {
	l.addMu.Lock()
	defer l.addMu.Unlock()
	d := detect.Detection{Title: strings.TrimSpace(a.Title), Kind: detect.KindAnime, KindSure: true}
	created := false
	err := pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		id, err := l.resolve(ctx, tx, "", d)
		if err != nil {
			return err
		}
		if id == "" {
			created = true
			if id, err = create(ctx, tx, d); err != nil {
				return err
			}
		}
		it, err := getItem(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if err := teach(ctx, tx, it, d); err != nil {
			return err
		}
		if created {
			it.TotalEpisodes = a.Episodes
			if err := l.setStatus(ctx, tx, it, e.status); err != nil {
				return err
			}
		}
		it.ProgressEpisode = max(it.ProgressEpisode, e.progress)
		if it.Rating == nil && e.rating > 0 && e.rating <= 10 {
			it.Rating = &e.rating
		}
		if it.Notes == "" {
			it.Notes = e.notes
		}
		it.Tags = cleanTags(append(it.Tags, e.tags...))
		return save(ctx, tx, it)
	})
	return created, err
}
