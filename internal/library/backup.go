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

const backupVersion = 1

// Tables in an order that satisfies their references.
var backupTables = []string{"items", "episodes", "links", "aliases", "history", "site_rules"}

// Backup is a complete copy of the library. Downloaded artwork is fetched
// again after a restore, so only covers the person chose are included.
type Backup struct {
	App        string                     `json:"app"`
	Version    int                        `json:"version"`
	ExportedAt time.Time                  `json:"exported_at"`
	Tables     map[string]json.RawMessage `json:"tables"`
	Covers     map[string]string          `json:"covers"`
	Look       *Look                      `json:"look,omitempty"`
}

// Export writes the library to a Backup.
func (l *Library) Export(ctx context.Context) (*Backup, error) {
	b := &Backup{App: "keeptrack", Version: backupVersion, ExportedAt: time.Now().UTC(), Tables: map[string]json.RawMessage{}, Covers: map[string]string{}}
	err := pgx.BeginTxFunc(ctx, l.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		for _, t := range backupTables {
			var data string
			if err := tx.QueryRow(ctx, `SELECT coalesce(json_agg(t), '[]')::text FROM `+pgx.Identifier{t}.Sanitize()+` t`).Scan(&data); err != nil {
				return err
			}
			b.Tables[t] = json.RawMessage(data)
		}
		var err error
		if b.Look, err = readLook(ctx, tx); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT DISTINCT cover FROM items WHERE cover_edited AND cover<>''`)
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
		if _, err := tx.Exec(ctx, `CREATE TEMP TABLE restored (id uuid PRIMARY KEY) ON COMMIT DROP`); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `WITH added AS (INSERT INTO items SELECT r.* FROM jsonb_array_elements($1::jsonb) e, jsonb_populate_record(NULL::items, '{"ids": {}}'::jsonb || e) r ON CONFLICT DO NOTHING RETURNING id)
			INSERT INTO restored SELECT id FROM added`, string(b.Tables["items"]))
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
			q := `INSERT INTO ` + ident + ` SELECT r.* FROM json_populate_recordset(NULL::` + ident + `, $1::json) r`
			if t != "site_rules" {
				q += ` WHERE r.item_id IN (SELECT id FROM restored)`
			}
			if _, err := tx.Exec(ctx, q+` ON CONFLICT DO NOTHING`, string(b.Tables[t])); err != nil {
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
			if _, err := tx.Exec(ctx, `INSERT INTO look (data) VALUES ($1) ON CONFLICT DO NOTHING`, data); err != nil {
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
	rows, err := l.db.Query(ctx, `SELECT site, title_selector, season_selector, episode_selector FROM site_rules ORDER BY site`)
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
	_, err := l.db.Exec(ctx, `INSERT INTO site_rules (site, title_selector, season_selector, episode_selector) VALUES ($1,$2,$3,$4)
		ON CONFLICT (site) DO UPDATE SET title_selector=excluded.title_selector, season_selector=excluded.season_selector, episode_selector=excluded.episode_selector, updated_at=now()`,
		r.Site, r.TitleSelector, r.SeasonSelector, r.EpisodeSelector)
	return err
}

// DeleteSiteRule forgets a taught site.
func (l *Library) DeleteSiteRule(ctx context.Context, site string) error {
	tag, err := l.db.Exec(ctx, `DELETE FROM site_rules WHERE site=$1`, site)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
