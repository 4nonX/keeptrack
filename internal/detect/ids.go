package detect

import (
	"net/url"
	"regexp"
	"strings"
)

// titlePages are the addresses under which the big databases and services keep a title.
var titlePages = []struct {
	site, id, kind string
	path           *regexp.Regexp
}{
	{"anilist.co", "anilist", KindAnime, regexp.MustCompile(`^/anime/(\d+)`)},
	{"myanimelist.net", "mal", KindAnime, regexp.MustCompile(`^/anime/(\d+)`)},
	{"imdb.com", "imdb", "", regexp.MustCompile(`^/(?:[a-z]{2}/)?title/(tt\d+)`)},
	{"themoviedb.org", "tmdb", KindMovie, regexp.MustCompile(`^/movie/(\d+)`)},
	{"themoviedb.org", "tmdb", KindTV, regexp.MustCompile(`^/tv/(\d+)`)},
	{"goodreads.com", "goodreads", KindBook, regexp.MustCompile(`^/(?:[a-z]{2}/)?book/show/(\d+)`)},
	{"openlibrary.org", "openlibrary", KindBook, regexp.MustCompile(`^/works/(OL\d+W)`)},
}

// TitlePage recognises the page of a title on a database or service. It returns
// what that service calls the title, and its kind when the address tells.
func TitlePage(raw string) (ids map[string]string, kind string) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, ""
	}
	site := Site(raw)
	for _, p := range titlePages {
		if p.site == site {
			if m := p.path.FindStringSubmatch(u.Path); m != nil {
				return map[string]string{p.id: m[1]}, p.kind
			}
		}
	}
	return nil, ""
}

var (
	reBookPath   = regexp.MustCompile(`(?i)^/(?:[a-z]{2}/)?(?:books?|works)/`)
	reBookHost   = regexp.MustCompile(`(?i)^(goodreads\.com|openlibrary\.org|thestorygraph\.com|librarything\.com|hardcover\.app|literal\.club)$`)
	reBookSeries = regexp.MustCompile(`\s*\([^()]*#\s*\d[^()]*\)`)
	reBookAuthor = regexp.MustCompile(`(?i)\s+(?:by|von)\s+\p{Lu}[^|]*$`)
)

// BookTitle removes the series that Goodreads writes behind a title, as in "Dune (Dune, #1)".
func BookTitle(s string) string {
	return firstNonEmpty(clean(reBookSeries.ReplaceAllString(s, "")), clean(s))
}

func isBookPage(p Page, u *url.URL, site string, ld ldInfo) bool {
	og := strings.ToLower(p.OGType)
	return ld.kind == KindBook || og == "book" || og == "books.book" || (reBookHost.MatchString(site) && reBookPath.MatchString(u.Path))
}
