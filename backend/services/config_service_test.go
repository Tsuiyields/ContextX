package services

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Tsuiyields/contextx/backend/models"
)

func TestExportToAtomicallyReplaces(t *testing.T) {
	ps, cs := newTestServices(t)
	exe := `C:\Windows\System32\notepad.exe`
	if _, err := ps.Create(sampleInput("Notepad", exe)); err != nil {
		t.Fatalf("create: %v", err)
	}

	target := filepath.Join(t.TempDir(), "config", "shell.json")
	if err := cs.ExportTo(target); err != nil {
		t.Fatalf("export 1: %v", err)
	}

	// The replaced file must be valid JSON with revision 1.
	first, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read exported: %v", err)
	}
	var doc struct {
		Version  int   `json:"version"`
		Revision int64 `json:"revision"`
		Programs []struct {
			SlotID int    `json:"slot_id"`
			Name   string `json:"name"`
			Scopes struct {
				File bool `json:"file"`
			} `json:"scopes"`
			Extensions struct {
				MatchAll bool     `json:"match_all"`
				Items    []string `json:"items"`
			} `json:"extensions"`
		} `json:"programs"`
	}
	if err := json.Unmarshal(first, &doc); err != nil {
		t.Fatalf("parse exported: %v\n%s", err, first)
	}
	if doc.Revision != 1 || len(doc.Programs) != 1 || doc.Programs[0].SlotID != 0 {
		t.Fatalf("unexpected doc: rev=%d programs=%d", doc.Revision, len(doc.Programs))
	}
	if doc.Programs[0].Extensions.MatchAll {
		t.Fatal("sample has extensions; match_all must be false")
	}

	// A second export bumps revision and leaves a .bak of the first.
	if _, err := ps.Create(sampleInput("Second", exe)); err != nil {
		t.Fatalf("create second: %v", err)
	}
	if err := cs.ExportTo(target); err != nil {
		t.Fatalf("export 2: %v", err)
	}
	second, _ := os.ReadFile(target)
	var doc2 struct {
		Revision int64 `json:"revision"`
		Programs []struct {
			SlotID int `json:"slot_id"`
		} `json:"programs"`
	}
	if err := json.Unmarshal(second, &doc2); err != nil {
		t.Fatalf("parse second: %v", err)
	}
	if doc2.Revision != 2 || len(doc2.Programs) != 2 {
		t.Fatalf("second export: rev=%d programs=%d", doc2.Revision, len(doc2.Programs))
	}
	if bak, err := os.ReadFile(target + ".bak"); err != nil || len(bak) != len(first) {
		t.Fatalf("bak missing or not the previous snapshot (err=%v)", err)
	}

	// Empty programs export a valid empty list, not garbage.
	db := testDB(t)
	empty := NewConfigService(db)
	emptyTarget := filepath.Join(t.TempDir(), "empty.json")
	if err := empty.ExportTo(emptyTarget); err != nil {
		t.Fatalf("empty export: %v", err)
	}
	raw, _ := os.ReadFile(emptyTarget)
	var doc3 struct {
		Programs []any `json:"programs"`
	}
	if err := json.Unmarshal(raw, &doc3); err != nil || len(doc3.Programs) != 0 {
		t.Fatalf("empty export invalid: err=%v raw=%s", err, raw)
	}
}

func TestValidateExecutable(t *testing.T) {
	ls := NewLauncherService()
	if err := ls.ValidateExecutable(`C:\Windows\System32\notepad.exe`); err != nil {
		t.Fatalf("notepad should validate: %v", err)
	}
	if err := ls.ValidateExecutable(`C:\Windows\System32`); err == nil {
		t.Fatal("directory must not validate")
	}
	if err := ls.ValidateExecutable(`C:\definitely\missing.exe`); err == nil {
		t.Fatal("missing file must not validate")
	}
	if err := ls.ValidateExecutable("   "); err == nil {
		t.Fatal("empty path must not validate")
	}
}

var _ = models.Scopes{} // keep models import for future input helpers
