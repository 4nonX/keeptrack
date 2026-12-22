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
		SELECT site, (array_agg(url ORDER BY visited_at DESC, id))[1] AS url, count(*)::int AS titles, max(visited_at) AS visited_at
		FROM links WHERE site <> '' GROUP BY site ORDER BY max(visited_at) DESC, site`)
	if err != nil {
		return nil, err
	}
	sites, err := pgx.CollectRows(rows, pgx.RowToStructByName[Site])
	for i := range sites {
		sites[i].URL = detect.HomeURL(sites[i].URL)
	}
	return sites, err
}
