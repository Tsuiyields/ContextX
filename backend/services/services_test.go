package services

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tsuiyields/contextx/backend/database"
	"github.com/Tsuiyields/contextx/backend/models"
)

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	dir := t.TempDir()
	db, err := database.OpenPath(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func newTestServices(t *testing.T) (*ProgramService, *ConfigService) {
	t.Helper()
	db := testDB(t)
	ps := NewProgramService(db)
	ps.writeClassic = func(*models.Program) error { return nil }
	ps.removeClassic = func(*models.Program) error { return nil }
	cs := NewConfigService(db)
	cs.SetExportTarget(filepath.Join(t.TempDir(), "shell.json"))
	return ps, cs
}

func sampleInput(name string, exe string) models.CreateProgramInput {
	return models.CreateProgramInput{
		Name:       name,
		Executable: exe,
		Scopes:     models.Scopes{File: true, Directory: true, Background: true},
		Extensions: []string{".txt", ".md", " .LOG "},
	}
}

func strptr(s string) *string { return &s }

// Dynamic architecture: no slots; every program carries its own CLSID and
// sparse package identity.
func TestCreateGeneratesDynamicIdentity(t *testing.T) {
	ps, _ := newTestServices(t)
	exe := `C:\Windows\System32\notepad.exe`

	p1, err := ps.Create(sampleInput("Notepad", exe))
	if err != nil {
		t.Fatalf("create p1: %v", err)
	}
	p2, err := ps.Create(sampleInput("Notepad two", exe))
	if err != nil {
		t.Fatalf("create p2: %v", err)
	}
	if p1.SlotID != 0 || p2.SlotID != 0 {
		t.Fatalf("slots = %d, %d; want 0, 0 (slot era is over)", p1.SlotID, p2.SlotID)
	}
	if p1.CLSID == "" || p2.CLSID == "" || p1.CLSID == p2.CLSID {
		t.Fatalf("clsids must be unique non-empty: %q %q", p1.CLSID, p2.CLSID)
	}
	if !strings.HasPrefix(p1.CLSID, "{") || !strings.HasSuffix(p1.CLSID, "}") {
		t.Fatalf("clsid must be braces form: %q", p1.CLSID)
	}
	if !strings.HasPrefix(p1.PackageName, "ContextX.Custom.") {
		t.Fatalf("package name = %q", p1.PackageName)
	}
	if p1.PackageVersion != "1.0.0.0" {
		t.Fatalf("package version = %q", p1.PackageVersion)
	}
	if p1.ID != "notepad" || p2.ID != "notepad-two" {
		t.Fatalf("derived ids %q %q", p1.ID, p2.ID)
	}
}

func TestCreateRejectsMissingExecutable(t *testing.T) {
	ps, _ := newTestServices(t)
	in := sampleInput("Ghost", `C:\definitely\not\here.exe`)
	if _, err := ps.Create(in); err == nil {
		t.Fatal("create with missing exe must fail")
	}
}

// Migrated shellex items carry a scheme executable (no file); they must not
// be rejected by the existence validation.
func TestCreateAcceptsShellexScheme(t *testing.T) {
	ps, _ := newTestServices(t)
	in := sampleInput("7-Zip checksum", `shellex://{23170F69-40C1-278A-1000-000100020000}?verb=SevenZip.Checksum.Calc.CRC32`)
	in.Scopes = models.Scopes{File: true}
	p, err := ps.Create(in)
	if err != nil {
		t.Fatalf("create shellex program: %v", err)
	}
	if !strings.HasPrefix(p.Executable, "shellex://") {
		t.Fatalf("executable = %q", p.Executable)
	}
}

func TestCreateGroupProgram(t *testing.T) {
	ps, cs := newTestServices(t)
	in := models.CreateProgramInput{
		Name:    "7-Zip Shell Extension",
		IsGroup: true,
		Children: []models.ProgramChild{
			{Name: "添加到压缩包", Executable: `shellex://{AA}?verb=SevenZipCompress`},
			{Name: "CRC-32", Executable: `shellex://{AA}?verb=SevenZip.Checksum.Calc.CRC32`},
		},
		Scopes: models.Scopes{File: true},
	}
	p, err := ps.Create(in)
	if err != nil {
		t.Fatalf("create group: %v", err)
	}
	if !p.IsGroup || len(p.Children) != 2 {
		t.Fatalf("group drifted: isGroup=%v children=%d", p.IsGroup, len(p.Children))
	}
	if _, err := cs.Export(); err != nil {
		t.Fatalf("export group: %v", err)
	}
}

func TestDeleteRemovesProgram(t *testing.T) {
	ps, _ := newTestServices(t)
	exe := `C:\Windows\System32\notepad.exe`

	first, err := ps.Create(sampleInput("One", exe))
	if err != nil {
		t.Fatalf("create one: %v", err)
	}
	if _, err := ps.Create(sampleInput("Two", exe)); err != nil {
		t.Fatalf("create two: %v", err)
	}
	if err := ps.Delete(first.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := ps.Get(first.ID); err != ErrNotFound {
		t.Fatalf("get deleted = %v, want ErrNotFound", err)
	}
	left, _ := ps.List()
	if len(left) != 1 {
		t.Fatalf("after delete %d programs remain, want 1", len(left))
	}
}

func TestExtensionsNormalized(t *testing.T) {
	ps, _ := newTestServices(t)
	p, err := ps.Create(sampleInput("ExtTest", `C:\Windows\System32\notepad.exe`))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	want := []string{".log", ".md", ".txt"}
	if len(p.Extensions) != len(want) {
		t.Fatalf("extensions = %v, want %v", p.Extensions, want)
	}
	for i := range want {
		if p.Extensions[i] != want[i] {
			t.Fatalf("extensions[%d] = %s, want %s", i, p.Extensions[i], want[i])
		}
	}
}

func TestUpdateAndToggle(t *testing.T) {
	ps, _ := newTestServices(t)
	exe := `C:\Windows\System32\notepad.exe`
	p, err := ps.Create(sampleInput("Toggle me", exe))
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	off, err := ps.Toggle(p.ID, false)
	if err != nil {
		t.Fatalf("toggle off: %v", err)
	}
	if off.Enabled {
		t.Fatal("program should be disabled")
	}
	renamed, err := ps.Update(p.ID, models.UpdateProgramInput{Name: strptr("Renamed")})
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if renamed.Name != "Renamed" {
		t.Fatalf("name = %q", renamed.Name)
	}
	bad := `C:\definitely\not\here.exe`
	if _, err := ps.Update(p.ID, models.UpdateProgramInput{Executable: &bad}); err == nil {
		t.Fatal("update to missing exe must fail")
	}
}
