package library

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"keeptrack/internal/detect"
)

// Look is how the web app presents itself.
type Look struct {
	Mode     string   `json:"mode"`
	Palette  string   `json:"palette"`
	Accent   string   `json:"accent"` // "#rrggbb", or "" for the palette's own
	Corners  string   `json:"corners"`
	Font     string   `json:"font"`
	Text     string   `json:"text"`
	Covers   string   `json:"covers"`
	Captions string   `json:"captions"`
	View     string   `json:"view"`
	Sort     string   `json:"sort"`
	Home     []string `json:"home"` // sections of the Watch page, in order
	Groups   []Group  `json:"groups"`
	CSS      string   `json:"css"`
}

// Group is what the library and the Watch page are divided into. An item belongs
// to the first group with one of its tags, or else to the one with its type.
// Items without a group are shown under "Other".
type Group struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Kinds []string `json:"kinds"`
	Tag   string   `json:"tag"`
}

const (
	maxCSS       = 50_000
	maxGroups    = 40
	maxGroupText = 40
	otherGroup   = "other" // the id that the web app uses for items without a group
)

var (
	reAccent = regexp.MustCompile(`^#[0-9a-f]{6}$`)
	// The first choice is the default.
	lookChoices = map[string][]string{
		"mode":     {"auto", "light", "dark"},
		"palette":  {"sea", "slate", "black", "moss", "plum", "rust"},
		"corners":  {"soft", "square", "round"},
		"font":     {"archivo", "system", "serif", "mono"},
		"text":     {"normal", "small", "large", "larger"},
		"covers":   {"normal", "small", "large"},
		"captions": {"full", "title", "none"},
		"view":     {"covers", "list"},
		"sort":     {"recent", "added", "title", "rating", "score", "year"},
	}
	homeSections = []string{"continue", "waiting", "planned", "favorites", "added", "paused", "completed"}
	defaultHome  = homeSections[:3]
)

// defaultGroups has one group for each type.
func defaultGroups() []Group {
	groups := []Group{}
	for _, g := range [][2]string{
		{detect.KindAnime, "Anime"}, {detect.KindTV, "TV shows"}, {detect.KindMovie, "Movies"},
		{detect.KindBook, "Books"}, {detect.KindVideo, "Videos"}, {detect.KindLink, "Bookmarks"},
	} {
		groups = append(groups, Group{ID: g[0], Name: g[1], Kinds: []string{g[0]}})
	}
	return groups
}

// tidyGroups drops groups and types that are unknown, doubled or empty, and reports whether there were any.
func tidyGroups(groups []Group) (out []Group, known bool) {
	if groups == nil {
		return defaultGroups(), true
	}
	out, known = []Group{}, true
	ids, taken := map[string]bool{otherGroup: true, "": true}, map[string]bool{}
	for _, g := range groups {
		g.Name, g.Tag = strings.Join(strings.Fields(g.Name), " "), strings.TrimSpace(g.Tag)
		kinds := []string{}
		for _, k := range g.Kinds {
			if !validKind(k) || taken[k] {
				known = false
				continue
			}
			taken[k] = true
			kinds = append(kinds, k)
		}
		g.Kinds = kinds
		if ids[g.ID] || len(g.ID) > maxGroupText || g.Name == "" || utf8.RuneCountInString(g.Name) > maxGroupText ||
			utf8.RuneCountInString(g.Tag) > maxGroupText || strings.Contains(g.Tag, ",") || (g.Tag == "" && len(kinds) == 0) || len(out) == maxGroups {
			known = false
			for _, k := range kinds {
				delete(taken, k)
			}
			continue
		}
		ids[g.ID] = true
		out = append(out, g)
	}
	return out, known
}

// tidy replaces what is missing or unknown with defaults and reports whether anything was unknown.
func (k *Look) tidy() (known bool) {
	known = true
	for name, field := range map[string]*string{
		"mode": &k.Mode, "palette": &k.Palette, "corners": &k.Corners, "font": &k.Font, "text": &k.Text,
		"covers": &k.Covers, "captions": &k.Captions, "view": &k.View, "sort": &k.Sort,
	} {
		if !slices.Contains(lookChoices[name], *field) {
			known = known && *field == ""
			*field = lookChoices[name][0]
		}
	}
	if k.Accent != "" && !reAccent.MatchString(k.Accent) {
		k.Accent, known = "", false
	}
	if len(k.CSS) > maxCSS {
		k.CSS, known = "", false
	}
	if k.Home == nil {
		k.Home = slices.Clone(defaultHome)
	}
	home := []string{}
	for _, s := range k.Home {
		if !slices.Contains(homeSections, s) || slices.Contains(home, s) {
			known = false
			continue
		}
		home = append(home, s)
	}
	k.Home = home
	groups, fine := tidyGroups(k.Groups)
	k.Groups = groups
	return known && fine
}

// Look returns the saved look, or the default one.
func (l *Library) Look(ctx context.Context) (*Look, error) { return l.readLook(ctx, l.db) }

func (l *Library) readLook(ctx context.Context, q rowQuerier) (*Look, error) {
	var data []byte
	k := &Look{}
	err := q.QueryRow(ctx, `SELECT data FROM look WHERE person_id=$1`, l.person).Scan(&data)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if err == nil {
		if err := json.Unmarshal(data, k); err != nil {
			return nil, err
		}
	}
	k.tidy()
	return k, nil
}

// SaveLook stores a look and tells the other devices.
func (l *Library) SaveLook(ctx context.Context, k Look) (*Look, error) {
	if len(k.CSS) > maxCSS {
		return nil, InputError("Your own CSS can have at most 50,000 characters.")
	}
	if !k.tidy() {
		return nil, InputError("That look has a setting that KeepTrack does not know.")
	}
	data, err := json.Marshal(k)
	if err != nil {
		return nil, err
	}
	if _, err := l.db.Exec(ctx, `INSERT INTO look (person_id, data) VALUES ($1,$2) ON CONFLICT (person_id) DO UPDATE SET data=excluded.data`, l.person, data); err != nil {
		return nil, err
	}
	l.notify("")
	return &k, nil
}
