package store

import (
	"context"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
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

func TestUpgradeGivesEverythingToTheOwner(t *testing.T) {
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
		if strings.Contains(f, "006_") {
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
	if _, err := base.Exec(ctx, before); err != nil {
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
	defer db.Close()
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
	for _, table := range []string{"sessions", "api_tokens", "items", "episodes", "links", "history", "aliases", "site_rules", "look", "connections", "sync_state", "handoffs"} {
		var n int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: %d rows are left (%v)", table, n, err)
		}
	}
}
