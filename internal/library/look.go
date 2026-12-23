package library

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"

	"github.com/jackc/pgx/v5"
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
	CSS      string   `json:"css"`
}

const maxCSS = 50_000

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
	return known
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
