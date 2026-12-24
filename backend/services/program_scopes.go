package services

import (
	"database/sql"
	"fmt"

	"github.com/Tsuiyields/contextx/backend/models"
)

// Scope rows are upserted so Create and Update share one code path.
func writeScopes(tx *sql.Tx, programID string, scopes models.Scopes) error {
	states := []struct {
		kind    string
		enabled bool
	}{
		{"file", scopes.File},
		{"directory", scopes.Directory},
		{"background", scopes.Background},
	}
	for _, s := range states {
		if _, err := tx.Exec(`
			INSERT INTO context_program_scopes (program_id, scope_type, enabled)
			VALUES (?, ?, ?)
			ON CONFLICT (program_id, scope_type) DO UPDATE SET enabled = excluded.enabled`,
			programID, s.kind, boolToInt(s.enabled)); err != nil {
			return fmt.Errorf("upsert scope %s: %w", s.kind, err)
		}
	}
	return nil
}

func writeExtensions(tx *sql.Tx, programID string, exts []string) error {
	for _, e := range exts {
		if _, err := tx.Exec(`
			INSERT INTO context_program_extensions (program_id, extension)
			VALUES (?, ?)
			ON CONFLICT (program_id, extension) DO NOTHING`,
			programID, e); err != nil {
			return fmt.Errorf("insert extension %s: %w", e, err)
		}
	}
	return nil
}

func readScopes(db *sql.DB, p *models.Program) error {
	rows, err := db.Query(
		`SELECT scope_type, enabled FROM context_program_scopes WHERE program_id = ?`, p.ID)
	if err != nil {
		return fmt.Errorf("query scopes: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var kind string
		var enabled int
		if err := rows.Scan(&kind, &enabled); err != nil {
			return fmt.Errorf("scan scope: %w", err)
		}
		switch kind {
		case "file":
			p.Scopes.File = enabled != 0
		case "directory":
			p.Scopes.Directory = enabled != 0
		case "background":
			p.Scopes.Background = enabled != 0
		}
	}
	return rows.Err()
}

func readExtensions(db *sql.DB, p *models.Program) error {
	rows, err := db.Query(
		`SELECT extension FROM context_program_extensions WHERE program_id = ? ORDER BY extension`, p.ID)
	if err != nil {
		return fmt.Errorf("query extensions: %w", err)
	}
	defer rows.Close()
	p.Extensions = []string{}
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			return fmt.Errorf("scan extension: %w", err)
		}
		p.Extensions = append(p.Extensions, e)
	}
	return rows.Err()
}
