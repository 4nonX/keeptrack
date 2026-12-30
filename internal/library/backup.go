package library

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/jackc/pgx/v5"

	"bytes"

	"keeptrack/internal/fetch"
)

// backupVersion went to 2 when history began to keep every viewing.
const backupVersion = 2

// backupDefaults fill in what older backups lack.
var backupDefaults = map[string]string{
	"items":   `{"ids": {}, "version": "", "rewatches": 0, "rewatching": false}`,
	"aliases": `{"version": ""}`,
	"links":   `{"said": false}`,
}

// Tables in an order that satisfies their references.
var backupTables = []string{"items", "episodes", "links", "aliases", "history", "numbering", "site_rules"}

// backupOwner is the condition for the rows t of a table that belong to the person $1.
func backupOwner(table string) string {
	switch table {
	case "episodes", "links", "history":
		return `t.item_id IN (SELECT id FROM items WHERE person_id=$1)`
	}
	return `t.person_id=$1`
}

// Backup is a complete copy of one person's library. Downloaded artwork is fetched
// again after a restore, so only covers the person chose are included.
type Backup struct {
	App        string                     `json:"app"`
	Version    int                        `json:"version"`
	ExportedAt time.Time                  `json:"exported_at"`
	Tables     map[string]json.RawMessage `json:"tables"`
	Covers     map[string]string          `json:"covers"`
	Look       *Look                      `json:"look,omitempty"`
	Pages      []Page                     `json:"pages,omitempty"`
}

// Export writes the library to a Backup.
func (l *Library) Export(ctx context.Context) (*Backup, error) {
	b := &Backup{App: "keeptrack", Version: backupVersion, ExportedAt: time.Now().UTC(), Tables: map[string]json.RawMessage{}, Covers: map[string]string{}}
	err := pgx.BeginTxFunc(ctx, l.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		for _, t := range backupTables {
			var data string
			if err := tx.QueryRow(ctx, `SELECT coalesce(json_agg(to_jsonb(t) - 'person_id'), '[]')::text FROM `+pgx.Identifier{t}.Sanitize()+` t WHERE `+backupOwner(t), l.person).Scan(&data); err != nil {
				return err
			}
			b.Tables[t] = json.RawMessage(data)
		}
		var err error
		if b.Look, err = l.readLook(ctx, tx); err != nil {
			return err
		}
		if b.Pages, _, err = l.readPages(ctx, tx, ""); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT DISTINCT cover FROM items WHERE person_id=$1 AND cover_edited AND cover<>''`, l.person)
		if err != nil {
			return err
		}
		names, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, n := range names {
			path, ok := l.covers.Path(n)
			if !ok {
				continue
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return fmt.Errorf("read a cover for the backup: %w", err)
			}
			b.Covers[n] = base64.StdEncoding.EncodeToString(data)
		}
		return nil
	})
	return b, err
}

// Restore adds a backup to the library. Items that already exist are left alone.
func (l *Library) Restore(ctx context.Context, b *Backup) (ImportSummary, error) {
	var sum ImportSummary
	if b.App != "keeptrack" || b.Version < 1 || b.Tables["items"] == nil {
		return sum, InputError("That is not a KeepTrack backup.")
	}
	if b.Version > backupVersion {
		return sum, InputError("That backup comes from a newer KeepTrack. Update this one first.")
	}
	for name, enc := range b.Covers {
		data, err := base64.StdEncoding.DecodeString(enc)
		if err != nil {
			return sum, InputError("A cover in that backup is damaged.")
		}
		img, ext, err := fetch.ReadImage(bytes.NewReader(data))
		if err != nil {
			return sum, InputError("A cover in that backup is damaged.")
		}
		if got, err := l.covers.Put(img, ext); err != nil {
			return sum, err
		} else if got != name {
			return sum, InputError("A cover in that backup is damaged.")
		}
	}
	l.addMu.Lock()
	defer l.addMu.Unlock()
	err := pgx.BeginFunc(ctx, l.db, func(tx pgx.Tx) error {
		// Attachments follow only the items that this restore really adds.
		if _, err := tx.Exec(ctx, `CREATE TEMP TABLE restored (old_id uuid PRIMARY KEY, id uuid NOT NULL) ON COMMIT DROP`); err != nil {
			return err
		}
		// Whose items these are is decided here and never by the file. An id that belongs to somebody
		// else on this server is replaced with one worked out from the person and the old id, so that
		// restoring the same file twice still adds nothing the second time.
		tag, err := tx.Exec(ctx, `WITH file AS (
				SELECT e, (e->>'id')::uuid AS old_id, md5($2::text || (e->>'id'))::uuid AS own_id FROM jsonb_array_elements($1::jsonb) e
			), named AS (
				SELECT e, old_id, CASE WHEN EXISTS (SELECT 1 FROM items WHERE id=own_id) OR EXISTS (SELECT 1 FROM items WHERE id=old_id AND person_id<>$2::uuid)
					THEN own_id ELSE old_id END AS id FROM file
			), added AS (
				INSERT INTO items SELECT r.* FROM named n, jsonb_populate_record(NULL::items, $3::jsonb || n.e || jsonb_build_object('id', n.id, 'person_id', $2::uuid)) r
				ON CONFLICT DO NOTHING RETURNING id
			)
			INSERT INTO restored SELECT n.old_id, a.id FROM added a JOIN named n USING (id) ON CONFLICT DO NOTHING`, string(b.Tables["items"]), l.person, backupDefaults["items"])
		if err != nil {
			return InputError("The items in that backup could not be read.")
		}
		sum.Added = int(tag.RowsAffected())
		var total int
		if err := tx.QueryRow(ctx, `SELECT json_array_length($1::json)`, string(b.Tables["items"])).Scan(&total); err != nil {
			return err
		}
		sum.Skipped = total - sum.Added
		for _, t := range backupTables[1:] {
			if b.Tables[t] == nil {
				continue
			}
			ident := pgx.Identifier{t}.Sanitize()
			from, set := `jsonb_array_elements($1::jsonb) e`, `jsonb_build_object('person_id', $2::uuid)`
			if t != "site_rules" {
				from += ` JOIN restored m ON m.old_id = (e->>'item_id')::uuid`
				set = `jsonb_build_object('person_id', $2::uuid, 'item_id', m.id)`
			}
			if t == "links" || t == "history" || t == "numbering" {
				set += ` || jsonb_build_object('id', gen_random_uuid())` // nothing refers to these ids
			}
			if _, err := tx.Exec(ctx, `INSERT INTO `+ident+` SELECT r.* FROM `+from+`, jsonb_populate_record(NULL::`+ident+`, $3::jsonb || e || `+set+`) r ON CONFLICT DO NOTHING`,
				string(b.Tables[t]), l.person, or(backupDefaults[t], "{}")); err != nil {
				return InputError("The " + t + " in that backup could not be read.")
			}
		}
		if b.Look != nil {
			// A look that was already chosen here stays.
			b.Look.tidy()
			data, err := json.Marshal(b.Look)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO look (person_id, data) VALUES ($1,$2) ON CONFLICT DO NOTHING`, l.person, data); err != nil {
				return err
			}
		}
		if b.Pages != nil {
			if err := l.restorePages(ctx, tx, b.Pages); err != nil {
				return err
			}
		}
		if b.Version < 2 {
			// Season 0 stood for an unknown one then, and means a special now.
			if _, err := tx.Exec(ctx, `UPDATE links SET season=1 WHERE item_id IN (SELECT id FROM restored) AND season=0 AND episode>0`); err != nil {
				return err
			}
		}
		// Backups from before 1.4 lack the ids that other services use.
		if _, err := tx.Exec(ctx, `UPDATE items SET meta_due_at=now() WHERE id IN (SELECT id FROM restored) AND ids='{}' AND provider NOT IN ('', 'youtube')`); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE items SET art_attempts=0, art_due_at=now() WHERE id IN (SELECT id FROM restored) AND (cover_source<>'' OR banner_source<>'')`)
		return err
	})
	if err != nil {
		return ImportSummary{}, err
	}
	l.notify("")
	l.wakeAll()
	return sum, nil
}

// SiteRule tells the browser extension where a site shows its title and episode.
type SiteRule struct {
	Site            string `json:"site" db:"site"`
	TitleSelector   string `json:"title_selector" db:"title_selector"`
	SeasonSelector  string `json:"season_selector" db:"season_selector"`
	EpisodeSelector string `json:"episode_selector" db:"episode_selector"`
}

// SiteRules lists all taught sites.
func (l *Library) SiteRules(ctx context.Context) ([]SiteRule, error) {
	rows, err := l.db.Query(ctx, `SELECT site, title_selector, season_selector, episode_selector FROM site_rules WHERE person_id=$1 ORDER BY site`, l.person)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByName[SiteRule])
}

// SaveSiteRule stores where a site shows things.
func (l *Library) SaveSiteRule(ctx context.Context, r SiteRule) error {
	if r.Site == "" || len(r.Site) > 255 || len(r.TitleSelector)+len(r.SeasonSelector)+len(r.EpisodeSelector) > 6000 {
		return InputError("That site rule is not valid.")
	}
	_, err := l.db.Exec(ctx, `INSERT INTO site_rules (person_id, site, title_selector, season_selector, episode_selector) VALUES ($5,$1,$2,$3,$4)
		ON CONFLICT (person_id, site) DO UPDATE SET title_selector=excluded.title_selector, season_selector=excluded.season_selector, episode_selector=excluded.episode_selector, updated_at=now()`,
		r.Site, r.TitleSelector, r.SeasonSelector, r.EpisodeSelector, l.person)
	return err
}

// DeleteSiteRule forgets a taught site.
func (l *Library) DeleteSiteRule(ctx context.Context, site string) error {
	tag, err := l.db.Exec(ctx, `DELETE FROM site_rules WHERE person_id=$1 AND site=$2`, l.person, site)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
