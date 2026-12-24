package database

import (
	"database/sql"
	"fmt"
)

// migrations lists every schema version in order. Index 0 = version 1.
var migrations = []string{
	// 001_init.sql — DEVELOPMENT.md §5 schema + slot/settings seeds.
	mustEmbed("001_init.sql"),
	// 002_group_children.sql — group programs with submenu children.
	mustEmbed("002_group_children.sql"),
	// 003_dynamic_packages.sql — per-program package identity columns.
	mustEmbed("003_dynamic_packages.sql"),
	// 004_classic_verbs.sql — dual-menu registration (classic static verbs).
	mustEmbed("004_classic_verbs.sql"),
	mustEmbed("005_removed_menu_items.sql"),
	mustEmbed("006_removed_menu_expiry.sql"),
}

func mustEmbed(name string) string {
	data, err := migrationFS.ReadFile("migrations/" + name)
	if err != nil {
		panic(fmt.Sprintf("database: embedded migration %s missing: %v", name, err))
	}
	return string(data)
}

// Migrate applies pending migrations inside a transaction per step.
func Migrate(db *sql.DB) error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		applied_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	var current int
	if err := db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&current); err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}

	for i, script := range migrations {
		version := i + 1
		if version <= current {
			continue
		}
		tx, err := db.Begin()
		if err != nil {
			return fmt.Errorf("begin migration %d: %w", version, err)
		}
		if _, err := tx.Exec(script); err != nil {
			tx.Rollback()
			return fmt.Errorf("apply migration %d: %w", version, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations (version) VALUES (?)`, version); err != nil {
			tx.Rollback()
			return fmt.Errorf("record migration %d: %w", version, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %d: %w", version, err)
		}
	}
	return nil
}
