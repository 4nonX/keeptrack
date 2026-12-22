package trackers

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"html"
	"maps"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/charset"

	"keeptrack/internal/detect"
)

// feed downloads an RSS feed.
func (s *Set) feed(ctx context.Context, service, addr string, out any) error {
	var data []byte
	if _, err := s.do(ctx, request{service: service, method: http.MethodGet, url: addr, header: map[string]string{"Accept": "application/rss+xml, application/xml;q=0.9"}}, &data); err != nil {
		switch statusOf(err) {
		case http.StatusNotFound:
			return UserError("There is no public profile with that name.")
		case http.StatusForbidden:
			return UserError("The site refused to hand out this profile. It may be private, or the site may block servers. Importing its export file still works.")
		}
		return err
	}
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	dec.Entity = xml.HTMLEntity
	dec.CharsetReader = charset.NewReaderLabel
	if err := dec.Decode(out); err != nil {
		return UserError("The site sent a page instead of the list. The profile may be private, or the site may block servers. Importing its export file still works.")
	}
	return nil
}

// ---- Letterboxd ----

type letterboxd struct{ *Set }

var (
	reLetterboxdUser = regexp.MustCompile(`^[A-Za-z0-9_]{1,40}$`)
	reGoodreadsUser  = regexp.MustCompile(`^\d{1,15}`)
	reFeedImage      = regexp.MustCompile(`<img src="(https://[^"]+)"`)
	reTag            = regexp.MustCompile(`<[^>]*>`)
	reBreak          = regexp.MustCompile(`(?i)<br\s*/?>|</p>`)
)

// PlainText removes the markup from a review.
func PlainText(s string) string {
	return strings.TrimSpace(html.UnescapeString(reTag.ReplaceAllString(reBreak.ReplaceAllString(s, "\n"), "")))
}

// Profile turns what a person typed, a name or an address, into the form that is stored.
func Profile(service, input string) (string, error) {
	input = strings.TrimSpace(input)
	path := input
	if u, err := url.Parse(input); err == nil && u.Host != "" {
		path = strings.Trim(u.Path, "/")
	}
	switch service {
	case Letterboxd:
		name, _, _ := strings.Cut(strings.TrimPrefix(path, "@"), "/")
		if !reLetterboxdUser.MatchString(name) {
			return "", UserError("Enter your Letterboxd user name or the address of your profile.")
		}
		return strings.ToLower(name), nil
	case Goodreads:
		last := path[strings.LastIndex(path, "/")+1:]
		id := reGoodreadsUser.FindString(last)
		if id == "" {
			return "", UserError("Enter the address of your Goodreads profile. It has a number in it.")
		}
		return id, nil
	}
	return "", UserError("This service has no public profiles.")
}

func (c letterboxd) Pull(ctx context.Context, a *Account, _ string) ([]Entry, string, error) {
	var doc struct {
		XMLName xml.Name `xml:"rss"`
		Items   []struct {
			Link    string `xml:"link"`
			Title   string `xml:"filmTitle"`
			Year    int    `xml:"filmYear"`
			Rating  string `xml:"memberRating"`
			Watched string `xml:"watchedDate"`
			TMDB    string `xml:"movieId"`
			Like    string `xml:"memberLike"`
			Text    string `xml:"description"`
		} `xml:"channel>item"`
	}
	if err := c.feed(ctx, Letterboxd, c.cfg.LetterboxdURL+"/"+url.PathEscape(a.Name)+"/rss/", &doc); err != nil {
		return nil, "", err
	}
	var out []Entry
	seen := map[string]bool{}
	for _, i := range doc.Items {
		key := i.TMDB
		if key == "" {
			key = i.Title + "/" + strconv.Itoa(i.Year)
		}
		if i.Title == "" || seen[key] {
			continue // a list, or an older viewing of the same film
		}
		seen[key] = true
		e := Entry{Key: key, Kind: detect.KindMovie, IDs: map[string]string{}, Title: i.Title, Year: i.Year, URL: i.Link, FinishedAt: day(i.Watched),
			State: State{Status: Completed, Season: 1, Rating: Stars(i.Rating)}}
		put(e.IDs, "tmdb", i.TMDB)
		e.Favorite = i.Like == "Yes"
		if img := reFeedImage.FindStringSubmatch(i.Text); img != nil {
			e.Cover = html.UnescapeString(img[1])
		}
		out = append(out, e)
	}
	return out, "", nil
}

// Stars turns a rating of up to five stars into one of up to ten points.
func Stars(s string) int {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || f <= 0 || f > 5 {
		return 0
	}
	return max(int(math.Round(f*2)), 1)
}

// ---- Goodreads ----

// ImportPage is where a site takes a file from a member who is signed in.
func (s *Set) ImportPage(service string, watchlist bool) string {
	switch {
	case service == Goodreads:
		return s.cfg.GoodreadsURL + "/review/import"
	case watchlist:
		return s.cfg.LetterboxdURL + "/watchlist/"
	}
	return s.cfg.LetterboxdURL + "/import/"
}

type goodreads struct{ *Set }

// Goodreads closed its API and, in October 2026, its feeds. What is left is the
// widget that members put on their own websites: a script that writes a shelf as HTML.
// It holds up to 100 books with title, author, cover and stars, but no dates.
// Goodreads keeps the first answer for each widget_id for a while, whatever shelf is
// asked for next, so every shelf has a number of its own and the answer is checked.

var (
	reWidget     = regexp.MustCompile(`(?s)var widget_code = '((?:[^'\\]|\\.)*)'`)
	reEscape     = regexp.MustCompile(`(?s)\\(u[0-9a-fA-F]{4}|.)`)
	reReview     = regexp.MustCompile(`/review/show/(\d+)`)
	reBookImage  = regexp.MustCompile(`^(https://[^/]+/.*/(\d+))\._S[XY]\d+_\.(?:jpg|png)$`)
	widgetFields = url.Values{"num_books": {"100"}, "order": {"d"}, "sort": {"date_added"}, "cover_size": {"medium"}, "cover_position": {"left"}, "show_author": {"1"},
		"show_cover": {"1"}, "show_rating": {"1"}, "show_title": {"1"}, "show_review": {"0"}, "show_tags": {"0"}}
)

func (c goodreads) Pull(ctx context.Context, a *Account, _ string) ([]Entry, string, error) {
	var out []Entry
	seen := map[string]bool{}
	for _, shelf := range []struct{ name, status, widget string }{
		{"currently-reading", Watching, "1401"}, {"read", Completed, "1402"}, {"to-read", Planned, "1403"},
	} {
		q := maps.Clone(widgetFields)
		q.Set("shelf", shelf.name)
		q.Set("widget_id", shelf.widget)
		var data []byte
		if _, err := c.do(ctx, request{service: Goodreads, method: http.MethodGet, url: c.cfg.GoodreadsURL + "/review/custom_widget/" + url.PathEscape(a.Name) + "?" + q.Encode()}, &data); err != nil {
			return nil, "", err
		}
		books, err := parseWidget(data, shelf.name)
		if err != nil {
			return nil, "", err
		}
		for _, e := range books {
			if !seen[e.Key] {
				seen[e.Key] = true
				e.Status = shelf.status
				out = append(out, e)
			}
		}
	}
	return out, "", nil
}

func parseWidget(script []byte, shelf string) ([]Entry, error) {
	m := reWidget.FindSubmatch(script)
	if m == nil {
		return nil, UserError("Goodreads sent something else than the shelf. Importing its export file still works.")
	}
	code := reEscape.ReplaceAllStringFunc(string(m[1]), func(s string) string {
		switch s[1] {
		case 'n', 'r', 't':
			return " "
		case 'u':
			if n, err := strconv.ParseUint(s[2:], 16, 16); err == nil && len(s) == 6 {
				return string(rune(n))
			}
		}
		return s[1:]
	})
	root, err := xhtml.Parse(strings.NewReader(code))
	if err != nil {
		return nil, err
	}
	var out []Entry
	known, answered := false, ""
	for n := range root.Descendants() {
		class := attr(n, "class")
		known = known || strings.HasPrefix(class, "gr_custom_container")
		if u, err := url.Parse(attr(n, "href")); err == nil && strings.Contains(u.Path, "/review/list/") && answered == "" {
			answered = u.Query().Get("shelf")
		}
		if !strings.HasPrefix(class, "gr_custom_each_container") {
			continue
		}
		e := Entry{Kind: detect.KindBook, IDs: map[string]string{}, State: State{Season: 1}}
		for d := range n.Descendants() {
			switch class := attr(d, "class"); {
			case strings.HasPrefix(class, "gr_custom_title"):
				e.Title = detect.BookTitle(nodeText(d))
			case strings.HasPrefix(class, "gr_custom_author"):
				e.Author = strings.TrimPrefix(nodeText(d), "by ")
			}
			if id := reReview.FindStringSubmatch(attr(d, "href")); id != nil && e.Key == "" {
				e.Key, e.URL = id[1], "https://www.goodreads.com/review/show/"+id[1]
			}
			src := attr(d, "src")
			if strings.HasSuffix(src, "_star_active.png") {
				e.Rating += 2
			}
			// The number in a cover's address is the book's own, and without the size it is the full picture.
			if img := reBookImage.FindStringSubmatch(src); img != nil {
				e.Cover, e.IDs["goodreads"] = img[1]+src[strings.LastIndex(src, "."):], img[2]
				e.URL = "https://www.goodreads.com/book/show/" + img[2]
			}
		}
		e.Rating = min(e.Rating, 10)
		if e.Key != "" && e.Title != "" {
			out = append(out, e)
		}
	}
	if !known {
		return nil, UserError("Goodreads does not show this profile. Check the address, and that the profile is open to anyone in its settings. Importing its export file works either way.")
	}
	if answered != shelf {
		return nil, fmt.Errorf("goodreads answered with the shelf %q instead of %q", answered, shelf)
	}
	return out, nil
}

func attr(n *xhtml.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val
		}
	}
	return ""
}

func nodeText(n *xhtml.Node) string {
	var b strings.Builder
	for d := range n.Descendants() {
		if d.Type == xhtml.TextNode {
			b.WriteString(d.Data)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// Shelves lists the shelves that say more than how far a book was read.
func Shelves(s string) []string {
	var out []string
	for one := range strings.SplitSeq(s, ",") {
		switch one = strings.TrimSpace(one); one {
		case "", "read", "to-read", "currently-reading", "did-not-finish", "dnf", "abandoned", "paused", "on-hold":
		default:
			out = append(out, one)
		}
	}
	return out
}

var reISBN = regexp.MustCompile(`^(?:\d{9}[\dX]|\d{13})$`)

// ISBN cleans a book number, also from the ="..." form in Goodreads files. Anything else becomes "".
func ISBN(s string) string {
	s = strings.ToUpper(strings.NewReplacer("=", "", `"`, "", "-", "", " ", "").Replace(s))
	if !reISBN.MatchString(s) {
		return ""
	}
	return s
}
