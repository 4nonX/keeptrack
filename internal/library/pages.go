package library

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Page is an entry in the menu of the web app: one that every library has, or
// one that the person made. Such a page shows the items tagged with its name.
type Page struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"` // only of a page the person made
}

const (
	maxPages    = 50
	maxPageName = 40
)

// errNoPage means that a page was already deleted, perhaps on another device.
const errNoPage = InputError("That page no longer exists.")

// builtInPages are the ids of the pages that every library has, in their usual order.
var builtInPages = []string{"watch", "library", "sites", "import", "settings"}

func (p Page) own() bool { return p.Name != "" }

// tidyPages drops what is unknown or doubled and adds the built-in pages that are missing.
func tidyPages(pages []Page) []Page {
	out := []Page{}
	for _, p := range pages {
		if p.own() == slices.Contains(builtInPages, p.ID) || p.ID == "" || slices.ContainsFunc(out, func(o Page) bool { return o.ID == p.ID }) {
			continue
		}
		out = append(out, p)
	}
	for _, id := range builtInPages {
		if !slices.ContainsFunc(out, func(o Page) bool { return o.ID == id }) {
			out = append(out, Page{ID: id})
		}
	}
	return out
}

// pageName checks a name for a page. other holds the pages it must differ from.
func pageName(name string, other []Page) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	switch {
	case name == "":
		return "", InputError("Give the page a name.")
	case utf8.RuneCountInString(name) > maxPageName:
		return "", InputError("The name of a page can have at most 40 characters.")
	case strings.Contains(name, ","):
		return "", InputError("The name of a page can't contain a comma, because it is also a tag.")
	case slices.ContainsFunc(other, func(p Page) bool { return sameTag(p.Name, name) }):
		return "", InputError("You already have a page with that name.")
	}
	return name, nil
}

// sameTag compares tags the way cleanTags does.
func sameTag(a, b string) bool { return strings.ToLower(a) == strings.ToLower(b) }

// Pages returns the pages in the person's order.
func (l *Library) Pages(ctx context.Context) ([]Page, error) {
	return l.readPages(ctx, l.db, "")
}

func (l *Library) readPages(ctx context.Context, q rowQuerier, lock string) (pages []Page, err error) {
	var data []byte
	err = q.QueryRow(ctx, `SELECT data FROM pages WHERE person_id=$1`+lock, l.person).Scan(&data)
	if errors.Is(err, pgx.ErrNoRows) {
		return tidyPages(nil), nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &pages); err != nil {
		return nil, err
	}
	return tidyPages(pages), nil
}

func (l *Library) writePages(ctx context.Context, tx pgx.Tx, pages []Page) error {
	data, err := json.Marshal(pages)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO pages (person_id, data) VALUES ($1,$2) ON CONFLICT (person_id) DO UPDATE SET data=excluded.data`, l.person, data)
	return err
}

// changePages lets fn work on the pages while no other device can.
func (l *Library) changePages(ctx context.Context, fn func(pgx.Tx, []Page) ([]Page, error)) ([]Page, error) {
	var out []Page
	err := pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		// There may be no row to lock yet.
		if _, err := tx.Exec(ctx, `INSERT INTO pages (person_id, data) VALUES ($1,'[]') ON CONFLICT DO NOTHING`, l.person); err != nil {
			return err
		}
		pages, err := l.readPages(ctx, tx, ` FOR UPDATE`)
		if err != nil {
			return err
		}
		if out, err = fn(tx, pages); err != nil {
			return err
		}
		return l.writePages(ctx, tx, out)
	})
	if err != nil {
		return nil, err
	}
	l.notify("")
	return out, nil
}

// AddPage makes a page. It comes after the other ones the person made, or after the library.
func (l *Library) AddPage(ctx context.Context, name string) ([]Page, error) {
	return l.changePages(ctx, func(_ pgx.Tx, pages []Page) ([]Page, error) {
		name, err := pageName(name, pages)
		if err != nil {
			return nil, err
		}
		if len(pages) >= maxPages {
			return nil, InputError("You can have at most 45 pages of your own.")
		}
		after := slices.Index(pages, Page{ID: "library"})
		for i, p := range pages {
			if p.own() {
				after = i
			}
		}
		return slices.Insert(pages, after+1, Page{ID: rand.Text(), Name: name}), nil
	})
}

// RenamePage renames a page the person made, and the tag of everything on it.
func (l *Library) RenamePage(ctx context.Context, id, name string) ([]Page, error) {
	return l.changePages(ctx, func(tx pgx.Tx, pages []Page) ([]Page, error) {
		at := slices.IndexFunc(pages, func(p Page) bool { return p.ID == id && p.own() })
		if at < 0 {
			return nil, errNoPage
		}
		name, err := pageName(name, slices.Delete(slices.Clone(pages), at, at+1))
		if err != nil {
			return nil, err
		}
		if err := l.renameTag(ctx, tx, pages[at].Name, name); err != nil {
			return nil, err
		}
		pages[at].Name = name
		return pages, nil
	})
}

// DeletePage removes a page the person made. Its items stay and keep the tag.
func (l *Library) DeletePage(ctx context.Context, id string) ([]Page, error) {
	return l.changePages(ctx, func(_ pgx.Tx, pages []Page) ([]Page, error) {
		left := slices.DeleteFunc(slices.Clone(pages), func(p Page) bool { return p.ID == id && p.own() })
		if len(left) == len(pages) {
			return nil, errNoPage
		}
		return left, nil
	})
}

// OrderPages puts the pages in the order of ids. A page that ids lacks, because
// another device just added it, goes to the end.
func (l *Library) OrderPages(ctx context.Context, ids []string) ([]Page, error) {
	return l.changePages(ctx, func(_ pgx.Tx, pages []Page) ([]Page, error) {
		place := func(p Page) int {
			if i := slices.Index(ids, p.ID); i >= 0 {
				return i
			}
			return len(ids)
		}
		slices.SortStableFunc(pages, func(a, b Page) int { return place(a) - place(b) })
		return pages, nil
	})
}

// renameTag replaces a tag on all of the person's items.
func (l *Library) renameTag(ctx context.Context, tx pgx.Tx, from, to string) error {
	rows, err := tx.Query(ctx, `SELECT id::text, tags FROM items WHERE person_id=$1 AND cardinality(tags)>0 FOR UPDATE`, l.person)
	if err != nil {
		return err
	}
	type tagged struct {
		ID   string   `db:"id"`
		Tags []string `db:"tags"`
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByName[tagged])
	if err != nil {
		return err
	}
	for _, it := range items {
		at := slices.IndexFunc(it.Tags, func(t string) bool { return sameTag(t, from) })
		if at < 0 {
			continue
		}
		it.Tags[at] = to
		if _, err := tx.Exec(ctx, `UPDATE items SET tags=$2, updated_at=now() WHERE id=$1`, it.ID, cleanTags(it.Tags)); err != nil {
			return err
		}
	}
	return nil
}

// AddTags adds tags to an item, next to the ones it has.
func (l *Library) AddTags(ctx context.Context, id string, tags []string) (*Item, error) {
	return l.change(ctx, id, func(_ pgx.Tx, it *Item) error {
		it.Tags = cleanTags(append(it.Tags, tags...))
		return nil
	})
}

// restorePages brings back the pages of a backup. The ones that are here stay, and so does their order.
func (l *Library) restorePages(ctx context.Context, tx pgx.Tx, backup []Page) error {
	// A row of our own keeps another device from making its first page meanwhile.
	tag, err := tx.Exec(ctx, `INSERT INTO pages (person_id, data) VALUES ($1,'[]') ON CONFLICT DO NOTHING`, l.person)
	if err != nil {
		return err
	}
	saved := tag.RowsAffected() == 0
	pages, err := l.readPages(ctx, tx, ` FOR UPDATE`)
	if err != nil {
		return err
	}
	if !saved {
		pages = []Page{}
	}
	for _, p := range backup {
		if !p.own() {
			if !saved {
				pages = append(pages, p)
			}
			continue
		}
		if name, err := pageName(p.Name, pages); err == nil && len(pages) < maxPages {
			pages = append(pages, Page{ID: rand.Text(), Name: name})
		}
	}
	return l.writePages(ctx, tx, tidyPages(pages))
}
