package library

import (
	"bufio"
	"context"
	"errors"
	"regexp"
	"strings"
	"sync"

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
	// Source names the service that a file came from.
	Source  string `json:"source"`
	Added   int    `json:"added"`
	Updated int    `json:"updated"`
	Skipped int    `json:"skipped"`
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

// ImportAniList copies a public AniList profile.
func (l *Library) ImportAniList(ctx context.Context, user string) (ImportSummary, error) {
	user = strings.TrimSpace(user)
	if user == "" {
		return ImportSummary{}, InputError("Enter an AniList user name.")
	}
	entries, err := l.remote.AniListEntries(ctx, "", user)
	if errors.Is(err, meta.ErrNotFound) {
		return ImportSummary{}, InputError("AniList has no public list for that user name.")
	}
	if err != nil {
		return ImportSummary{}, err
	}
	return l.importEntries(ctx, entries)
}
