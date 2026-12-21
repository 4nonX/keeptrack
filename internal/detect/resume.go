package detect

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// resumeMark tells the browser extension where to continue. It sits in the
// fragment, which browsers keep to themselves, so the site never receives it.
const resumeMark = "keeptrack-t="

var reResumeMark = regexp.MustCompile(`[#?&]` + resumeMark + `\d*$`)

// startsIn returns how a site takes a start time in its own addresses:
// the name of a query parameter, or "#" plus a name for the fragment.
func startsIn(u *url.URL) string {
	host := strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(u.Hostname()), "www."), "m.")
	switch {
	case YouTubeID(u.String()) != "" && !strings.HasPrefix(u.Path, "/shorts/"):
		if strings.HasPrefix(u.Path, "/embed/") {
			return "start"
		}
		return "t"
	case host == "twitch.tv" && strings.HasPrefix(u.Path, "/videos/"),
		host == "netflix.com" && strings.HasPrefix(u.Path, "/watch/"):
		return "t"
	case host == "vimeo.com":
		return "#t"
	}
	return ""
}

// CleanURL removes the start time that ResumeURL adds.
func CleanURL(raw string) string {
	raw = reResumeMark.ReplaceAllString(strings.TrimSpace(raw), "")
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	name := startsIn(u)
	switch {
	case name == "":
		return raw
	case strings.HasPrefix(name, "#"):
		if !strings.HasPrefix(u.Fragment, name[1:]+"=") {
			return raw
		}
		u.Fragment, u.RawFragment = "", ""
	default:
		q := u.Query()
		if !q.Has(name) {
			return raw
		}
		q.Del(name)
		u.RawQuery = q.Encode()
	}
	return u.String()
}

// ResumeURL returns an address that continues a video after the given number of
// seconds. Sites with start times of their own get those. Everywhere else the
// extension reads the mark and moves the player.
func ResumeURL(raw string, seconds int) string {
	raw = CleanURL(raw)
	u, err := url.Parse(raw)
	if err != nil || raw == "" || seconds <= 0 {
		return raw
	}
	at := strconv.Itoa(seconds)
	switch name := startsIn(u); {
	case strings.HasPrefix(name, "#"):
		u.Fragment, u.RawFragment = name[1:]+"="+at+"s", ""
		return u.String()
	case name != "":
		if name == "t" && !strings.HasSuffix(strings.ToLower(u.Hostname()), "netflix.com") {
			at += "s"
		}
		q := u.Query()
		q.Set(name, at)
		u.RawQuery = q.Encode()
		return u.String()
	}
	page, fragment, _ := strings.Cut(raw, "#")
	// Some apps keep their route in the fragment, so it has to stay.
	if strings.HasPrefix(fragment, "/") || strings.HasPrefix(fragment, "!") {
		sep := "?"
		if strings.Contains(fragment, "?") {
			sep = "&"
		}
		return raw + sep + resumeMark + at
	}
	return page + "#" + resumeMark + at
}
