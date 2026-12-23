package library

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"keeptrack/internal/detect"
)

// Site is a website that the library has pages of.
type Site struct {
	Site string `json:"site" db:"site"`
	// URL is the site's front page.
	URL       string    `json:"url" db:"url"`
	Titles    int       `json:"titles" db:"titles"`
	VisitedAt time.Time `json:"visited_at" db:"visited_at"`
}

// Sites lists every website with a page in the library, most recently visited first.
// The front page is that of the latest page, as a site may live on a subdomain.
func (l *Library) Sites(ctx context.Context) ([]Site, error) {
	rows, err := l.db.Query(ctx, `
		SELECT l.site, (array_agg(l.url ORDER BY l.visited_at DESC, l.id))[1] AS url, count(*)::int AS titles, max(l.visited_at) AS visited_at
		FROM links l JOIN items i ON i.id=l.item_id WHERE i.person_id=$1 AND l.site <> '' GROUP BY l.site ORDER BY max(l.visited_at) DESC, l.site`, l.person)
	if err != nil {
		return nil, err
	}
	sites, err := pgx.CollectRows(rows, pgx.RowToStructByName[Site])
	for i := range sites {
		sites[i].URL = detect.HomeURL(sites[i].URL)
	}
	return sites, err
}
