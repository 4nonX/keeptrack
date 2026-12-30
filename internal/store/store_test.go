package store

import (
	"context"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// A library from 1.7.0, when a server had one account and no table said whose a row is.
const before = `
INSERT INTO owner (username, password_hash) VALUES ('Sam', 'hash');
INSERT INTO sessions (token_hash, expires_at) VALUES ('\x01', now() + interval '1 day');
INSERT INTO api_tokens (name, token_hash) VALUES ('laptop', '\x02');
INSERT INTO items (id, kind, title, provider, provider_id, cover) VALUES
  ('00000000-0000-0000-0000-000000000001', 'tv', 'Dark', 'tvmaze', '17861', 'a.jpg'), ('00000000-0000-0000-0000-000000000002', 'book', 'Dune', '', '', '');
INSERT INTO episodes (item_id, season, number) VALUES ('00000000-0000-0000-0000-000000000001', 1, 1);
INSERT INTO links (item_id, site, url, url_key) VALUES ('00000000-0000-0000-0000-000000000001', 'shows.example', 'https://shows.example/1', 'shows.example/1');
INSERT INTO aliases (title_key, season, item_id) VALUES ('dark', 0, '00000000-0000-0000-0000-000000000001'), ('dark', 2, '00000000-0000-0000-0000-000000000001');
INSERT INTO history (item_id, season, episode) VALUES ('00000000-0000-0000-0000-000000000001', 1, 1);
INSERT INTO site_rules (site, title_selector) VALUES ('shows.example', 'h1');
INSERT INTO look (data) VALUES ('{"mode": "dark"}');
INSERT INTO connections (service, state, account, tokens) VALUES ('trakt', 'active', 'sam', '{"access": "secret"}'), ('goodreads', 'active', '42', '{}');
INSERT INTO sync_state (service, remote_key, item_id) VALUES ('trakt', '1', '00000000-0000-0000-0000-000000000001'), ('trakt', '2', NULL);
INSERT INTO handoffs (service, list, item_id, state, sent_at) VALUES ('goodreads', 'books', '00000000-0000-0000-0000-000000000002', 'x', now());
`

// upgrade fills a database as it was before a migration, and opens it with this version.
func upgrade(t *testing.T, until, rows string) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("KEEPTRACK_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("KEEPTRACK_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	base, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer base.Close(ctx)
	if _, err := base.Exec(ctx, `DROP SCHEMA IF EXISTS store_test CASCADE; CREATE SCHEMA store_test; SET search_path = store_test;
		CREATE TABLE schema_migrations (name text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		t.Fatal(err)
	}
	files, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.Contains(f, until) {
			break
		}
		sql, err := migrations.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := base.Exec(ctx, string(sql)); err != nil {
			t.Fatal(err)
		}
		if _, err := base.Exec(ctx, `INSERT INTO schema_migrations (name) VALUES ($1)`, f); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := base.Exec(ctx, rows); err != nil {
		t.Fatal(err)
	}
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	db, err := Open(ctx, dsn+sep+"search_path=store_test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

func TestUpgradeGivesEverythingToTheOwner(t *testing.T) {
	ctx := context.Background()
	db := upgrade(t, "006_", before)
	var owner string
	if err := db.QueryRow(ctx, `SELECT id::text FROM people WHERE username='Sam' AND password_hash='hash' AND is_owner`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	for table, want := range map[string]int{"sessions": 1, "api_tokens": 1, "items": 2, "aliases": 2, "site_rules": 1, "look": 1, "connections": 2, "sync_state": 2, "handoffs": 1} {
		var all, theirs int
		if err := db.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE person_id=$1) FROM `+table, owner).Scan(&all, &theirs); err != nil {
			t.Fatal(err)
		}
		if all != want || theirs != want {
			t.Errorf("%s: %d rows, %d of them the owner's, want %d", table, all, theirs, want)
		}
	}
	for table, want := range map[string]int{"episodes": 1, "links": 1, "history": 1} {
		var n int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&n); err != nil || n != want {
			t.Errorf("%s: %d rows, want %d (%v)", table, n, want, err)
		}
	}

	// The database itself refuses to mix two people.
	var other string
	if err := db.QueryRow(ctx, `INSERT INTO people (username, password_hash) VALUES ('Alex', '') RETURNING id::text`).Scan(&other); err != nil {
		t.Fatal(err)
	}
	for name, sql := range map[string]string{
		"a second owner":         `UPDATE people SET is_owner=true WHERE id=$1`,
		"the same name":          `INSERT INTO people (id, username, password_hash) SELECT gen_random_uuid(), 'sAM', '' WHERE $1::uuid IS NOT NULL`,
		"an alias of Sam's item": `INSERT INTO aliases (person_id, title_key, item_id) VALUES ($1, 'x', '00000000-0000-0000-0000-000000000001')`,
		"state without account":  `INSERT INTO sync_state (person_id, service, remote_key) VALUES ($1, 'trakt', '1')`,
	} {
		if _, err := db.Exec(ctx, sql, other); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	// Removing a person leaves nothing of theirs behind.
	if _, err := db.Exec(ctx, `DELETE FROM people WHERE id=$1`, owner); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"sessions", "api_tokens", "items", "episodes", "links", "history", "aliases", "site_rules", "look", "pages", "connections", "sync_state", "handoffs"} {
		var n int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: %d rows are left (%v)", table, n, err)
		}
	}
}

// A library from 1.8.2, which kept one entry per episode and wrote 0 for a season it did not know.
const single = `
INSERT INTO people (id, username, password_hash, is_owner) VALUES ('00000000-0000-0000-0000-0000000000aa', 'Sam', 'hash', true);
INSERT INTO items (id, person_id, kind, title, status, provider, provider_id, progress_season, progress_episode, current_season, current_episode, position_seconds, duration_seconds, completed_at) VALUES
  ('00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-0000000000aa', 'anime', 'Mushishi', 'watching', 'anilist', '3', 1, 6, 1, 7, 284, 1400, NULL),
  ('00000000-0000-0000-0000-000000000002', '00000000-0000-0000-0000-0000000000aa', 'movie', 'The Matrix', 'completed', 'cinemeta', 'tt0133093', 1, 0, 0, 0, 0, 0, '2026-12-01T20:00:00Z'),
  ('00000000-0000-0000-0000-000000000003', '00000000-0000-0000-0000-0000000000aa', 'book', 'Dune', 'watching', '', '', 1, 120, 0, 0, 0, 0, NULL);
INSERT INTO history (item_id, season, episode, site, url, position_seconds, duration_seconds, finished, first_at, last_at) VALUES
  ('00000000-0000-0000-0000-000000000001', 1, 6, 'anime.example', 'https://anime.example/6', 1390, 1400, true, '2026-12-20T18:00:00Z', '2026-12-20T18:24:00Z'),
  ('00000000-0000-0000-0000-000000000001', 0, 7, 'anime.example', 'https://anime.example/7', 284, 1400, false, '2026-12-21T18:00:00Z', '2026-12-21T18:05:00Z'),
  ('00000000-0000-0000-0000-000000000002', 0, 0, 'films.example', 'https://films.example/m', 8000, 8100, true, '2026-12-01T18:00:00Z', '2026-12-01T20:00:00Z');
INSERT INTO links (item_id, site, url, url_key, season, episode) VALUES
  ('00000000-0000-0000-0000-000000000001', 'anime.example', 'https://anime.example/7', 'anime.example/7', 0, 7),
  ('00000000-0000-0000-0000-000000000001', 'site.example', 'https://site.example/m', 'site.example/m', 0, 0),
  ('00000000-0000-0000-0000-000000000002', 'films.example', 'https://films.example/m', 'films.example/m', 0, 0);
INSERT INTO aliases (person_id, title_key, season, item_id) VALUES ('00000000-0000-0000-0000-0000000000aa', 'the matrix', 0, '00000000-0000-0000-0000-000000000002');
`

func TestUpgradeKeepsProgressAndHistory(t *testing.T) {
	ctx := context.Background()
	db := upgrade(t, "007_", single)
	for what, sql := range map[string]string{
		"three items, as they were": `SELECT count(*)=3 AND bool_and(rewatches=0 AND NOT rewatching AND version='' AND sequel_id IS NULL) FROM items`,
		"the paused episode":        `SELECT progress_season=1 AND progress_episode=6 AND current_season=1 AND current_episode=7 AND position_seconds=284 FROM items WHERE title='Mushishi'`,
		"the pages":                 `SELECT progress_episode=120 FROM items WHERE title='Dune'`,
		"the day of the film":       `SELECT status='completed' AND completed_at='2026-12-01T20:00:00Z' FROM items WHERE title='The Matrix'`,
		"every viewing":             `SELECT count(*)=3 AND count(DISTINCT id)=3 FROM history`,
		"a known season":            `SELECT finished AND season=1 AND first_at='2026-12-20T18:00:00Z' AND last_at='2026-12-20T18:24:00Z' FROM history WHERE episode=6`,
		"an unknown season":         `SELECT season=1 AND position_seconds=284 FROM history WHERE episode=7`,
		"a film's viewing":          `SELECT season=0 AND finished FROM history WHERE episode=0`,
		"the links":                 `SELECT count(*)=3 AND count(*) FILTER (WHERE season=1)=1 FROM links`,
		"the names":                 `SELECT count(*)=1 AND bool_and(version='') FROM aliases`,
	} {
		var ok bool
		if err := db.QueryRow(ctx, sql).Scan(&ok); err != nil || !ok {
			t.Errorf("%s did not survive (%v)", what, err)
		}
	}
	// What the old version had no room for.
	for what, sql := range map[string]string{
		"a second viewing": `INSERT INTO history (item_id, season, episode) VALUES ('00000000-0000-0000-0000-000000000001', 1, 6)`,
		"half an episode":  `INSERT INTO history (item_id, season, episode) VALUES ('00000000-0000-0000-0000-000000000001', 1, 6.5)`,
		"another cut": `INSERT INTO items (person_id, kind, title, provider, provider_id, version)
			SELECT person_id, kind, title, provider, provider_id, 'Extended' FROM items WHERE title='The Matrix'`,
	} {
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Errorf("%s was refused: %v", what, err)
		}
	}
	if _, err := db.Exec(ctx, `INSERT INTO items (person_id, kind, title, provider, provider_id) SELECT person_id, kind, title, provider, provider_id FROM items WHERE title='Mushishi'`); err == nil {
		t.Error("the same title was added twice")
	}
}
