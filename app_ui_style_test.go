package main

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/Tsuiyields/contextx/backend/database"
	"github.com/Tsuiyields/contextx/backend/services"
)

func TestUIStylePersistsAcrossDatabaseReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "context.db")
	db, err := database.OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	app := &App{db: db}
	if style, err := app.GetUIStyle(); err != nil || style != "blue" {
		t.Fatalf("default style = %q, %v; want blue", style, err)
	}
	if err := app.SetUIStyle("graphite"); err != nil {
		t.Fatal(err)
	}
	if err := app.SetUIStyle("unknown"); !errors.Is(err, services.ErrInvalidInput) {
		t.Fatalf("unknown style accepted: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := database.OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	app = &App{db: reopened}
	if style, err := app.GetUIStyle(); err != nil || style != "graphite" {
		t.Fatalf("saved style = %q, %v; want graphite", style, err)
	}
}
