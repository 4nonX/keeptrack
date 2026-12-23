// Package detect turns what a browser knows about a page (URL, title, metadata)
// into "which title is this, and which episode".
package detect

import (
	"encoding/json"
	"html"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/publicsuffix"
	"golang.org/x/text/unicode/norm"
)

// Item kinds.
const (
	KindAnime = "anime"
	KindTV    = "tv"
	KindMovie = "movie"
	KindBook  = "book"
	KindVideo = "video"
	KindLink  = "link"
)

// Page is the raw information collected from a web page.
type Page struct {
	URL           string            `json:"url"`
	Title         string            `json:"title"`
	Heading       string            `json:"heading"`
	OGTitle       string            `json:"og_title"`
	OGType        string            `json:"og_type"`
	OGImage       string            `json:"og_image"`
	OGDescription string            `json:"og_description"`
	SiteName      string            `json:"site_name"`
	JSONLD        []json.RawMessage `json:"json_ld"`
	// EpisodeHints are short texts from the page that point at the current episode.
	EpisodeHints []string `json:"episode_hints"`
	// PickedTitle, PickedSeason and PickedEpisode are texts from elements the user taught us.
	PickedTitle   string `json:"picked_title"`
	PickedSeason  string `json:"picked_season"`
	PickedEpisode string `json:"picked_episode"`
	// HasVideo reports that the page has a video of at least feature or episode length.
	HasVideo bool `json:"has_video"`
}

// Detection is the parsed result. Season and Episode are 0 when unknown.
type Detection struct {
	Title  string `json:"title"`
	Season int    `json:"season"`
	// Episode can lie between two regular ones, such as 12.5.
	Episode float64 `json:"episode"`
	// Special means that the site counts the episode in season 0, outside the regular seasons.
	Special bool `json:"special"`
	// Version names a cut of a film other than the usual one, such as "Director's Cut".
	Version     string `json:"version"`
	Kind        string `json:"kind"`
	KindSure    bool   `json:"kind_sure"`
	Site        string `json:"site"`
	Image       string `json:"image"`
	Description string `json:"description"`
}

const (
	seasonWord  = `(?:season|staffel|saison|temporada|stagione|seizoen|sezon)`
	episodeWord = `(?:episode|episodes|épisode|episodio|episódio|folge|aflevering|odcinek|epizod|ep\.?)`
	// episodeNumber also takes the half episodes that sites put between two regular ones.
	episodeNumber = `(\d{1,4}(?:\.\d)?)`
)

var (
	reSxE          = regexp.MustCompile(`(?i)\bS(\d{1,2})\s*[:.,\-–]?\s*(?:E|EP|F)\.?\s*` + episodeNumber + `\b`)
	reSeasonEp     = regexp.MustCompile(`(?i)\b` + seasonWord + `\s*(\d{1,2})\s*[\s,:|\-–—/·•(]*\s*` + episodeWord + `\s*#?\s*` + episodeNumber + `\b`)
	reEpSeason     = regexp.MustCompile(`(?i)\b` + episodeWord + `\s*#?\s*` + episodeNumber + `\s*[\s,:|\-–—/·•(]*\s*` + seasonWord + `\s*(\d{1,2})\b`)
	reCross        = regexp.MustCompile(`\b(\d{1,2})x(\d{2,3}(?:\.\d)?)\b`)
	reEpisode      = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])` + episodeWord + `\s*#?\s*` + episodeNumber + `\b`)
	reShortEpisode = regexp.MustCompile(`(?:^|[\s\-–|:(\[])E` + episodeNumber + `\b`)
	reJapanese     = regexp.MustCompile(`第\s*` + episodeNumber + `\s*[話话集回]`)
	reSeasonOnly   = regexp.MustCompile(`(?i)[\s,:\-–(]*\b` + seasonWord + `\s*(\d{1,2})\b\)?`)
	reOrdinal      = regexp.MustCompile(`(?i)[\s,:\-–(]*\b(\d{1,2})(?:st|nd|rd|th)\s+season\b\)?`)

	reURLSeasonEp = regexp.MustCompile(`(?i)(?:season|staffel|saison|temporada|s)[-_/]?(\d{1,2})[-_/]+(?:episode|folge|ep|e)[-_/]?` + episodeNumber + `(?:[-_/.]|$)`)
	reURLSxE      = regexp.MustCompile(`(?i)(?:^|[-_/.])s(\d{1,2})[-_.]?e` + episodeNumber + `(?:[-_/.]|$)`)
	reURLCross    = regexp.MustCompile(`(?i)(?:^|[-_/])(\d{1,2})x(\d{1,3}(?:\.\d)?)(?:[-_/.]|$)`)
	reURLEpisode  = regexp.MustCompile(`(?i)(?:^|[-_/])(?:episode|folge|ep)[-_/]?` + episodeNumber + `(?:[-_/.]|$)`)

	reLeadNoise = regexp.MustCompile(`(?i)^(?:(?:watch|stream|streaming|schaue?|anschauen|ver|regarder|▶|►|\(\d+\+?\))\s+)+`)
	reTailNoise = regexp.MustCompile(`(?i)[\s,\-–|:(\[]*\b(?:english|eng|german|deutsch|ger|japanese|multi|raw)?[\s\-/]*(?:sub(?:bed|s|titles?)?|dub(?:bed)?|sub\s*(?:/|and|&)\s*dub|omu|omdu)\b[\s\-/|&]*(?:dub(?:bed)?|sub(?:bed)?)?\)?\]?$`)
	reTailWords = regexp.MustCompile(`(?i)[\s,\-–|:(\[]+(?:online|for free|free|kostenlos|in hd|full hd|hd|1080p|720p|4k|streaming|stream|full episodes?|full movie|ansehen|anschauen|english|anime)\)?\]?$`)
	reTailOn    = regexp.MustCompile(`(?i)\s+(?:on|at|auf|bei)\s+[\p{L}\p{N}.+]+$`)
	reSpaces    = regexp.MustCompile(`\s+`)
	reLeadPunct = regexp.MustCompile(`^[\s\-–—|:•·,.)\]]+`)
	reTailPunct = regexp.MustCompile(`[\s\-–—|:•·,(\[]+$`)
	reSplit     = regexp.MustCompile(`\s+[|\-–—•·»«]+\s+|\s*\|\s*`)
	reNumber    = regexp.MustCompile(`\d{1,4}`)
	reEpisodeNo = regexp.MustCompile(episodeNumber)
	reSpecials  = regexp.MustCompile(`(?i)[\s,:\-–(]+specials\)?$`)
	reSpecial   = regexp.MustCompile(`(?i)\bspecials?\b`)
	reLinkWord  = regexp.MustCompile(`(?i)^(?:von|of|de|from|aus)\s+`)
	reSlugID    = regexp.MustCompile(`(?i)[-_](?:\d+|[a-z]*\d+[a-z0-9]*)$`)

	reAnimeHost = regexp.MustCompile(`(?i)(anime|aniwatch|aniwave|aniworld|anikai|aniplay|anilist|anix|anicrush|hianime|crunchyroll|hidive|wakanim|kaido|kickass|miruro|gogo|zoro|myanimelist|animationdigitalnetwork|9ani)`)
	// Miruro moves between domains, such as miruro.tv and miruro.to, and names the episode nowhere else in its metadata.
	reEpisodeInEP = regexp.MustCompile(`^miruro\.`)
	reVideoHost   = regexp.MustCompile(`(?i)^(youtube\.com|youtu\.be|vimeo\.com|dailymotion\.com|twitch\.tv|nebula\.tv|bilibili\.com|odysee\.com|rumble\.com|peertube\..+)$`)
	reMoviePath   = regexp.MustCompile(`(?i)/(?:movies?|films?|filme?|pelicula|pelicule)(?:[-/]|$)`)
	reTVPath      = regexp.MustCompile(`(?i)/(?:tv|tv-shows?|shows?|series?|serien?|serie)(?:[-/]|$)`)
)

// Detect parses a page.
func Detect(p Page) Detection {
	d := Detection{Image: strings.TrimSpace(p.OGImage), Description: clean(p.OGDescription), Site: Site(p.URL)}
	u, err := url.Parse(p.URL)
	if err != nil {
		u = &url.URL{}
	}
	ld := parseJSONLD(p.JSONLD)

	if reVideoHost.MatchString(d.Site) {
		d.Kind, d.KindSure = KindVideo, true
		d.Title = firstNonEmpty(clean(p.PickedTitle), stripSite(clean(p.OGTitle), d.Site, p.SiteName),
			ld.name, stripSite(reLeadCount.ReplaceAllString(clean(p.Title), ""), d.Site, p.SiteName), d.Site)
		return d
	}

	if isBookPage(p, u, d.Site, ld) {
		d.Kind, d.KindSure = KindBook, true
		if t := clean(p.PickedTitle); t != "" {
			d.Title = t
			return d
		}
		d.Title = BookTitle(firstNonEmpty(ld.name, stripSite(clean(p.OGTitle), d.Site, p.SiteName), clean(p.Heading),
			reBookAuthor.ReplaceAllString(stripSite(clean(p.Title), d.Site, p.SiteName), ""), d.Site))
		return d
	}

	// Episode and season: taught element, structured data, texts, URL, then hints.
	var titleFromText string
	texts := []string{p.OGTitle, p.Title, p.Heading}
	for _, t := range texts {
		t = stripSite(clean(t), d.Site, p.SiteName)
		title, s, e, special := splitEpisode(t)
		if e > 0 {
			d.Season, d.Episode, d.Special = s, e, special
			titleFromText = title
			break
		}
	}
	us, ue, uspecial := episodeFromPath(u)
	if d.Episode == 0 {
		d.Episode = ue
	}
	if d.Season == 0 && !d.Special && (ue == d.Episode || ue == 0) {
		d.Season, d.Special = us, uspecial
	}
	if d.Episode == 0 {
		for _, h := range p.EpisodeHints {
			_, s, e, special := splitEpisode(clean(h))
			if e == 0 {
				if bare := strings.TrimSpace(h); reEpisodeNo.FindString(bare) == bare {
					if n := number(bare); n < 5000 {
						e = n
					}
				}
			}
			if e > 0 {
				d.Episode = e
				if d.Season == 0 && !d.Special {
					d.Season, d.Special = s, special
				}
				break
			}
		}
	}
	if ld.episode > 0 {
		d.Episode = ld.episode
		if ld.season > 0 || ld.special {
			d.Season, d.Special = ld.season, ld.special
		}
	}
	if n := number(reEpisodeNo.FindString(p.PickedEpisode)); n > 0 {
		d.Episode = n
		if _, s, e, special := splitEpisode(clean(p.PickedEpisode)); e > 0 {
			d.Episode = e
			if s > 0 || special {
				d.Season, d.Special = s, special
			}
		}
	}
	if season := reNumber.FindString(p.PickedSeason); season != "" {
		d.Season, d.Special = atoi(season), atoi(season) == 0
	} else if reSpecial.MatchString(p.PickedSeason) {
		d.Season, d.Special = 0, true
	}

	// Title.
	candidates := []string{clean(p.PickedTitle), ld.series}
	if ld.kind == KindMovie || (d.Episode == 0 && ld.kind != "") {
		candidates = append(candidates, ld.name)
	}
	candidates = append(candidates, titleFromText)
	if d.Episode > 0 {
		// The text that has no episode number is the site's own title for the show.
		candidates = append(candidates, titleFromSlug(u, true))
	}
	candidates = append(candidates,
		stripSite(clean(p.OGTitle), d.Site, p.SiteName),
		stripSite(clean(p.Title), d.Site, p.SiteName),
		clean(p.Heading), titleFromSlug(u, false), d.Site)
	for i, c := range candidates {
		if i > 0 {
			c = tidyTitle(c)
		}
		c, season := cutSeason(c)
		if c == "" {
			continue
		}
		d.Title = c
		if d.Season == 0 && !d.Special {
			d.Season = season
		}
		break
	}

	d.Kind, d.KindSure = guessKind(p, u, d, ld)
	if _, kind := TitlePage(p.URL); kind != "" {
		d.Kind, d.KindSure = kind, true
	}
	if d.Kind == KindLink {
		// A plain bookmark keeps the page's own wording.
		d.Title = firstNonEmpty(clean(p.PickedTitle), stripSite(clean(p.OGTitle), d.Site, p.SiteName),
			stripSite(clean(p.Title), d.Site, p.SiteName), d.Title)
		d.Season, d.Episode, d.Special = 0, 0, false
		_, d.Version = CutVersion(d.Title) // counts if the person says that it is a film
	}
	if d.Kind == KindMovie {
		d.Season, d.Episode, d.Special = 0, 0, false
		d.Title, d.Version = CutVersion(d.Title)
	}
	// "Sherlock: Specials, episode 2". The anime database has entries of their own for these.
	if at := reSpecials.FindStringIndex(d.Title); at != nil && at[0] > 0 && d.Kind == KindTV && d.Episode > 0 && d.Season == 0 {
		d.Title, d.Special = d.Title[:at[0]], true
	}
	d.Special = d.Special && d.Episode > 0
	return d
}

const (
	directorsCut = "Director's Cut"
	theatrical   = "Theatrical"
)

// versions are the cuts that sites and discs name, by the words they use.
var versions = []struct {
	name string
	re   *regexp.Regexp
}{
	{directorsCut, versionWords(`director['’]?s\s+(?:cut|edition|version)`)},
	{"Final Cut", versionWords(`final\s+cut`)},
	{"Extended", versionWords(`extended(?:\s+(?:cut|edition|version))?|langfassung`)},
	{"Ultimate Edition", versionWords(`ultimate\s+(?:cut|edition)`)},
	{"Special Edition", versionWords(`special\s+edition`)},
	{"Unrated", versionWords(`unrated(?:\s+(?:cut|edition|version))?`)},
	{"Uncut", versionWords(`uncut(?:\s+(?:edition|version))?`)},
	{theatrical, versionWords(`theatrical(?:\s+(?:cut|edition|version|release))?|kinofassung`)},
}

func versionWords(words string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)(?:^|[\s,:\-–—(\[]+)(?:the\s+)?(?:` + words + `)[)\]]?(\s*[(\[](?:19|20)\d{2}[)\]])?$`)
}

// CutVersion removes the name of a cut from the end of a film's title.
// Films that are called that themselves, such as "The Final Cut", stay whole.
func CutVersion(title string) (rest, version string) {
	for _, v := range versions {
		at := v.re.FindStringSubmatchIndex(title)
		if at == nil {
			continue
		}
		rest = tidyTitle(title[:at[0]])
		if n := NormTitle(rest); n == "" || n == "the" || n == "a" {
			return title, ""
		}
		if at[2] >= 0 {
			rest += " " + strings.TrimSpace(title[at[2]:at[3]])
		}
		return rest, Version(v.name)
	}
	return title, ""
}

// Version brings the name of a cut into one form, so that "extended edition" and
// "Extended" are the same. The cut that ran in cinemas is the usual one, which has no name.
func Version(name string) string {
	name = clean(name)
	for _, v := range versions {
		if at := v.re.FindStringIndex(name); at != nil && at[0] == 0 {
			if v.name == theatrical {
				return ""
			}
			return v.name
		}
	}
	return name
}

var reLeadCount = regexp.MustCompile(`^\(\d+\+?\)\s*`)

func guessKind(p Page, u *url.URL, d Detection, ld ldInfo) (string, bool) {
	animeHost := reAnimeHost.MatchString(d.Site)
	switch {
	case ld.kind == KindMovie || strings.EqualFold(p.OGType, "video.movie"):
		return KindMovie, !animeHost
	case animeHost && (d.Episode > 0 || p.HasVideo || ld.kind != "" || hasPathWord(u, "watch", "anime", "series", "stream")):
		return KindAnime, true
	case d.Episode > 0:
		return KindTV, false
	case ld.kind == KindTV || strings.EqualFold(p.OGType, "video.tv_show") || strings.EqualFold(p.OGType, "video.episode"):
		return KindTV, false
	case reMoviePath.MatchString(u.Path) && (p.HasVideo || len(strings.Split(strings.Trim(u.Path, "/"), "/")) > 1):
		return KindMovie, false
	case p.HasVideo && reTVPath.MatchString(u.Path):
		return KindTV, false
	case p.HasVideo:
		return KindMovie, false
	}
	return KindLink, true
}

func hasPathWord(u *url.URL, words ...string) bool {
	for _, seg := range strings.Split(strings.ToLower(u.Path), "/") {
		for _, w := range words {
			if seg == w {
				return true
			}
		}
	}
	return false
}

// splitEpisode finds a season/episode marker and returns the show title around it.
func splitEpisode(t string) (title string, season int, episode float64, special bool) {
	type rule struct {
		re           *regexp.Regexp
		season, epis int
	}
	for _, r := range []rule{{reSxE, 1, 2}, {reSeasonEp, 1, 2}, {reEpSeason, 2, 1}, {reCross, 1, 2}, {reEpisode, 0, 1}, {reJapanese, 0, 1}, {reShortEpisode, 0, 1}} {
		m := r.re.FindStringSubmatchIndex(t)
		if m == nil {
			continue
		}
		episode = number(t[m[2*r.epis]:m[2*r.epis+1]])
		if r.season > 0 {
			season = atoi(t[m[2*r.season]:m[2*r.season+1]])
		}
		if episode == 0 {
			continue
		}
		special = r.season > 0 && season == 0
		before, after := tidyTitle(t[:m[0]]), tidyTitle(t[m[1]:])
		title = before
		if len([]rune(title)) < 2 {
			// "Episode 3 of Show | Site": keep the first part after the marker.
			title = tidyTitle(reSplit.Split(after, 2)[0])
			title = reLinkWord.ReplaceAllString(title, "")
		}
		if season == 0 && !special {
			title, season = cutSeason(title)
		}
		return title, season, episode, special
	}
	return "", 0, 0, false
}

// cutSeason removes a trailing "Season 2" or "2nd Season" and returns its number.
func cutSeason(t string) (string, int) {
	for _, re := range []*regexp.Regexp{reSeasonOnly, reOrdinal} {
		if m := re.FindStringSubmatchIndex(t); m != nil && m[0] > 0 {
			rest := strings.TrimSpace(t[m[1]:])
			if rest == "" {
				return tidyTitle(t[:m[0]]), atoi(t[m[2]:m[3]])
			}
		}
	}
	return t, 0
}

func episodeFromPath(u *url.URL) (season int, episode float64, special bool) {
	path := u.Path
	for _, re := range []*regexp.Regexp{reURLSxE, reURLSeasonEp, reURLCross} {
		if m := re.FindStringSubmatch(path); m != nil {
			return atoi(m[1]), number(m[2]), atoi(m[1]) == 0
		}
	}
	if m := reURLEpisode.FindStringSubmatch(path); m != nil {
		return 0, number(m[1]), false
	}
	// "ep" only counts on sites known to put the episode there: several others use it for an internal id.
	q := u.Query()
	if n := number(q.Get("episode")); n > 0 && n < 5000 {
		return atoi(q.Get("season")), n, q.Get("season") == "0"
	}
	if n := number(q.Get("ep")); n > 0 && n < 5000 && reEpisodeInEP.MatchString(Site(u.String())) {
		return 0, n, false
	}
	return 0, 0, false
}

func titleFromSlug(u *url.URL, needWords bool) string {
	best := ""
	for _, seg := range strings.Split(strings.Trim(u.Path, "/"), "/") {
		s := strings.ToLower(seg)
		for _, re := range []*regexp.Regexp{reURLSxE, reURLSeasonEp, reURLCross, reURLEpisode} {
			if loc := re.FindStringIndex(s); loc != nil {
				s = s[:loc[0]]
			}
		}
		s = strings.TrimSuffix(strings.TrimSuffix(s, ".html"), ".php")
		if strings.Count(s, "-")+strings.Count(s, "_") > 0 {
			s = reSlugID.ReplaceAllString(s, "")
		}
		words := strings.FieldsFunc(s, func(r rune) bool { return r == '-' || r == '_' || r == '+' })
		if len(words) == 0 || slugNoise[strings.Join(words, "-")] {
			continue
		}
		letters := 0
		for _, r := range s {
			if unicode.IsLetter(r) {
				letters++
			}
		}
		if letters < 3 || (needWords && len(words) == 1 && strings.IndexFunc(s, unicode.IsDigit) >= 0) {
			continue
		}
		for i, w := range words {
			r := []rune(w)
			r[0] = unicode.ToUpper(r[0])
			words[i] = string(r)
		}
		if t := strings.Join(words, " "); len(t) > len(best) {
			best = t
		}
	}
	return best
}

var slugNoise = map[string]bool{
	"watch": true, "anime": true, "series": true, "serie": true, "tv": true, "show": true, "shows": true, "movie": true,
	"movies": true, "film": true, "films": true, "stream": true, "episode": true, "episodes": true, "video": true, "videos": true,
	"title": true, "play": true, "player": true, "browse": true, "home": true, "index": true, "de": true, "en": true, "us": true,
	"season": true, "staffel": true, "tv-shows": true, "tv-show": true, "en-us": true, "de-de": true,
}

// stripSite removes the site's own name from the ends of a page title.
func stripSite(t, site, siteName string) string {
	label := site
	if i := strings.Index(site, "."); i > 0 {
		label = site[:i]
	}
	names := map[string]bool{squash(site): true, squash(label): true}
	if siteName != "" {
		names[squash(siteName)] = true
	}
	isSite := func(s string) bool {
		s = squash(s)
		if s == "" {
			return true
		}
		if names[s] {
			return true
		}
		// "Watch on Crunchyroll", "Free on HiAnime.to"
		return label != "" && len(label) > 3 && strings.HasSuffix(s, squash(label)) && len(s) <= len(label)+12
	}
	for range 3 {
		locs := reSplit.FindAllStringIndex(t, -1)
		if len(locs) == 0 {
			break
		}
		last, first := locs[len(locs)-1], locs[0]
		if isSite(t[last[1]:]) {
			t = strings.TrimSpace(t[:last[0]])
			continue
		}
		if isSite(t[:first[0]]) {
			t = strings.TrimSpace(t[first[1]:])
			continue
		}
		break
	}
	if m := reTailOn.FindStringIndex(t); m != nil && m[0] > 0 && isSite(t[m[0]:]) {
		t = strings.TrimSpace(t[:m[0]])
	}
	return t
}

func tidyTitle(t string) string {
	t = clean(t)
	for {
		before := t
		t = reLeadPunct.ReplaceAllString(t, "")
		t = reTailPunct.ReplaceAllString(t, "")
		t = reLeadNoise.ReplaceAllString(t, "")
		for _, re := range []*regexp.Regexp{reTailNoise, reTailWords} {
			if s := re.ReplaceAllString(t, ""); strings.TrimSpace(s) != "" {
				t = s
			}
		}
		if t == before {
			return t
		}
	}
}

type ldInfo struct {
	series, name, kind string
	season             int
	episode            float64
	special            bool
}

func parseJSONLD(blocks []json.RawMessage) ldInfo {
	var info ldInfo
	var walk func(v any, depth int)
	walk = func(v any, depth int) {
		if depth > 6 {
			return
		}
		switch x := v.(type) {
		case []any:
			for _, e := range x {
				walk(e, depth+1)
			}
		case map[string]any:
			switch ldType(x) {
			case "TVEpisode", "Episode":
				if info.episode == 0 {
					info.kind = KindTV
					info.episode = ldNumber(x["episodeNumber"])
					info.name = ldName(x["name"])
					if s, ok := x["partOfSeason"].(map[string]any); ok {
						info.season = int(ldNumber(s["seasonNumber"]))
						info.special = s["seasonNumber"] != nil && ldText(s["seasonNumber"]) == "0"
						if info.series == "" {
							info.series = ldName(s["partOfSeries"])
						}
					}
					if n := ldName(x["partOfSeries"]); n != "" {
						info.series = n
					}
				}
			case "TVSeries", "TVSeason":
				if info.kind == "" {
					info.kind, info.name = KindTV, ldName(x["name"])
				}
				if info.series == "" && info.episode > 0 {
					info.series = ldName(x["name"])
				}
			case "Movie":
				if info.kind == "" {
					info.kind, info.name = KindMovie, ldName(x["name"])
				}
			case "Book":
				if info.kind == "" {
					info.kind, info.name = KindBook, ldName(x["name"])
				}
			}
			if g, ok := x["@graph"]; ok {
				walk(g, depth+1)
			}
			if m, ok := x["mainEntity"]; ok {
				walk(m, depth+1)
			}
		}
	}
	for _, b := range blocks {
		var v any
		if json.Unmarshal(b, &v) == nil {
			walk(v, 0)
		}
	}
	return info
}

func ldType(m map[string]any) string {
	known := func(s string) string {
		return strings.TrimPrefix(strings.TrimPrefix(s, "http://schema.org/"), "https://schema.org/")
	}
	switch t := m["@type"].(type) {
	case string:
		return known(t)
	case []any:
		for _, e := range t {
			if s, ok := e.(string); ok {
				switch k := known(s); k {
				case "TVEpisode", "Episode", "TVSeries", "TVSeason", "Movie", "Book":
					return k
				}
			}
		}
	}
	return ""
}

func ldName(v any) string {
	switch x := v.(type) {
	case string:
		return clean(x)
	case map[string]any:
		return ldName(x["name"])
	case []any:
		if len(x) > 0 {
			return ldName(x[0])
		}
	}
	return ""
}

func ldText(v any) string {
	switch x := v.(type) {
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case string:
		return strings.TrimSpace(x)
	}
	return ""
}

func ldNumber(v any) float64 { return number(reEpisodeNo.FindString(ldText(v))) }

// Site returns the registrable domain of a URL, such as "crunchyroll.com".
func Site(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "youtu.be" {
		return youTube
	}
	if s, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return s
	}
	return host
}

const youTube = "youtube.com"

// HomeURL returns the front page of the site that a web address belongs to, or "".
func HomeURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	if Site(raw) == youTube && u.Hostname() != "music.youtube.com" { // short and mobile links lead to the same place
		return "https://www.youtube.com/"
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/"}).String()
}

var trackingParams = regexp.MustCompile(`(?i)^(utm_.*|fbclid|gclid|si|feature|pp|ref|ref_src|igshid|mc_cid|mc_eid|spm|t|start|time_continue)$`)

// URLKey reduces a URL to a stable identity, without tracking parameters or fragments.
func URLKey(raw string) string {
	raw = CleanURL(raw)
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return raw
	}
	host := strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(u.Host), "www."), "m.")
	if id := YouTubeID(raw); id != "" {
		return "youtube.com/watch?v=" + id
	}
	q := u.Query()
	for k := range q {
		if trackingParams.MatchString(k) {
			q.Del(k)
		}
	}
	key := host + strings.TrimSuffix(u.EscapedPath(), "/")
	if len(q) > 0 {
		key += "?" + q.Encode()
	}
	if strings.HasPrefix(u.Fragment, "/") || strings.HasPrefix(u.Fragment, "!/") {
		key += "#" + u.Fragment // single-page apps with hash routes
	}
	return key
}

var reYouTubeID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// YouTubeID returns the video id of a YouTube link, or "".
func YouTubeID(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	id := ""
	switch strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(u.Hostname()), "www."), "m.") {
	case "youtu.be":
		id = strings.Trim(u.Path, "/")
	case "youtube.com", "music.youtube.com", "youtube-nocookie.com":
		if u.Path == "/watch" {
			id = u.Query().Get("v")
		} else {
			for _, p := range []string{"/shorts/", "/live/", "/embed/"} {
				if rest, ok := strings.CutPrefix(u.Path, p); ok {
					id, _, _ = strings.Cut(rest, "/")
				}
			}
		}
	}
	if reYouTubeID.MatchString(id) {
		return id
	}
	return ""
}

var reNextEpisode = regexp.MustCompile(`(?i)((?:episode|folge|ep)[-_/])(\d{1,4})/?$`)

// NextEpisodeURL returns the address of the following episode when the address
// itself counts episodes, such as ".../episode-5". It returns "" when unsure.
func NextEpisodeURL(raw string, episode int) string {
	u, err := url.Parse(raw)
	if err != nil || episode < 1 || u.RawQuery != "" {
		return ""
	}
	m := reNextEpisode.FindStringSubmatchIndex(u.Path)
	if m == nil || atoi(u.Path[m[4]:m[5]]) != episode {
		return ""
	}
	digits := u.Path[m[4]:m[5]]
	next := strconv.Itoa(episode + 1)
	for len(next) < len(digits) {
		next = "0" + next
	}
	u.Path = u.Path[:m[4]] + next + u.Path[m[5]:]
	u.RawPath = ""
	u.Fragment = ""
	return u.String()
}

var (
	reNormOrdinal = regexp.MustCompile(`\b(\d{1,2})(?:st|nd|rd|th) season\b`)
	reNormSeason  = regexp.MustCompile(`\b(?:staffel|saison|temporada) (\d{1,2})\b`)
)

// NormTitle makes titles from different sites comparable.
func NormTitle(t string) string {
	var b strings.Builder
	for _, r := range norm.NFKD.String(strings.ToLower(t)) {
		switch {
		case unicode.Is(unicode.Mn, r) && r < 0x3000:
		case r == '\'' || r == '’' || r == '`':
		case unicode.IsLetter(r) || unicode.IsNumber(r):
			b.WriteRune(r)
		default:
			b.WriteByte(' ')
		}
	}
	s := strings.TrimSpace(reSpaces.ReplaceAllString(b.String(), " "))
	s = reNormOrdinal.ReplaceAllString(s, "season $1")
	return reNormSeason.ReplaceAllString(s, "season $1")
}

// Similarity compares two titles from 0 (different) to 1 (same).
func Similarity(a, b string) float64 {
	a, b = NormTitle(a), NormTitle(b)
	if a == "" || b == "" {
		return 0
	}
	if a == b {
		return 1
	}
	// Numbers carry meaning: "Season 2" and "Season 3" are never the same title.
	na, nb := reNumber.FindAllString(a, -1), reNumber.FindAllString(b, -1)
	penalty := 1.0
	if strings.Join(na, ",") != strings.Join(nb, ",") {
		penalty = 0.75
	}
	ga, gb := bigrams(a), bigrams(b)
	total, shared := 0, 0
	for g, n := range ga {
		total += n
		shared += min(n, gb[g])
	}
	for _, n := range gb {
		total += n
	}
	if total == 0 {
		return 0
	}
	return penalty * 2 * float64(shared) / float64(total)
}

func bigrams(s string) map[string]int {
	out := map[string]int{}
	r := []rune(s)
	for i := 0; i+1 < len(r); i++ {
		out[string(r[i:i+2])]++
	}
	return out
}

func clean(s string) string {
	return strings.TrimSpace(reSpaces.ReplaceAllString(html.UnescapeString(s), " "))
}

func squash(s string) string {
	return strings.ReplaceAll(NormTitle(s), " ", "")
}

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// number reads an episode number, which can be one such as 12.5. It returns 0 for anything else.
func number(s string) float64 {
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || n < 0 || n > 1e6 {
		return 0
	}
	return math.Round(n*10) / 10
}

func atoi(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}
