package services

import (
	"bytes"
	"github.com/Tsuiyields/contextx/backend/models"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Reorder records the display sequence (sort_order). Dynamic packages are
// ordered by the OS; sort_order stays as the app-side ordering hint.
func TestReorderRecordsSequence(t *testing.T) {
	ps, _ := newTestServices(t)
	exe := `C:\Windows\System32\notepad.exe`
	a, err := ps.Create(sampleInput("Alpha", exe))
	if err != nil {
		t.Fatalf("create alpha: %v", err)
	}
	b, err := ps.Create(sampleInput("Beta", exe))
	if err != nil {
		t.Fatalf("create beta: %v", err)
	}
	c, err := ps.Create(sampleInput("Gamma", exe))
	if err != nil {
		t.Fatalf("create gamma: %v", err)
	}

	// Move Gamma to the front.
	if err := ps.Reorder([]string{c.ID, a.ID, b.ID}); err != nil {
		t.Fatalf("reorder: %v", err)
	}
	g2, _ := ps.Get(c.ID)
	a2, _ := ps.Get(a.ID)
	b2, _ := ps.Get(b.ID)
	if g2.SortOrder != 0 || a2.SortOrder != 1 || b2.SortOrder != 2 {
		t.Fatalf("after reorder: gamma=%d alpha=%d beta=%d, want 0 1 2", g2.SortOrder, a2.SortOrder, b2.SortOrder)
	}

	// Partial id lists are rejected — the UI must send the full sequence.
	if err := ps.Reorder([]string{a.ID}); err == nil {
		t.Fatal("partial reorder must fail")
	}
}

func TestBackupRoundtrip(t *testing.T) {
	ps, cs := newTestServices(t)
	bs := NewBackupService(ps.db)
	bs.config = cs
	bs.SetBackupDir(filepath.Join(t.TempDir(), "backups"))
	one := sampleInput("One", `C:\Windows\System32\notepad.exe`)
	one.Description = "保存的说明"
	original, err := ps.Create(one)
	if err != nil {
		t.Fatal(err)
	}
	if err := ps.UpdatePackageInfo(original.ID, original.PackageName, "1.0.0.7"); err != nil {
		t.Fatal(err)
	}
	group, err := ps.Create(models.CreateProgramInput{
		Name: "Group", IsGroup: true, Scopes: models.Scopes{File: true},
		Children: []models.ProgramChild{{Name: "One", Executable: one.Executable, IconPath: one.Executable}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// No live shell.json is required: backup is based on the current database.
	path, err := bs.Create()
	if err != nil {
		t.Fatalf("backup create: %v", err)
	}
	infos, err := bs.ListBackups()
	if err != nil || len(infos) != 1 {
		t.Fatalf("backup list = %v (%d)", err, len(infos))
	}

	// Wipe the live state, then restore from the backup.
	if err := ps.Delete("one"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if err := ps.Delete(group.ID); err != nil {
		t.Fatal(err)
	}
	if left, _ := ps.List(); len(left) != 0 {
		t.Fatalf("expected empty state, got %d programs", len(left))
	}

	count, err := bs.Restore(path)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if count != 2 {
		t.Fatalf("restored %d programs, want 2", count)
	}
	back, err := ps.Get("one")
	if err != nil {
		t.Fatalf("get restored: %v", err)
	}
	if back.Name != "One" || !back.Enabled {
		t.Fatalf("restored program drifted: %+v", back)
	}
	if len(back.Extensions) != 3 { // .log .md .txt from sampleInput
		t.Fatalf("restored extensions = %v", back.Extensions)
	}
	if back.CLSID != original.CLSID || back.PackageName != original.PackageName ||
		back.PackageVersion != "1.0.0.7" || back.Description != one.Description || back.SlotID != 0 {
		t.Fatalf("lost program identity or metadata: %+v", back)
	}
	restoredGroup, err := ps.Get(group.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !restoredGroup.IsGroup || len(restoredGroup.Children) != 1 || restoredGroup.Children[0] != group.Children[0] {
		t.Fatalf("group was not restored: %+v", restoredGroup)
	}

}

func TestExtractIconData(t *testing.T) {
	data, err := ExtractIconData(`C:\Windows\System32\notepad.exe`)
	if err != nil {
		t.Fatalf("extract notepad icon: %v", err)
	}
	if !strings.HasPrefix(data, "data:image/png;base64,") {
		t.Fatalf("not a png data url: %.40s", data)
	}
	if len(data) < 200 {
		t.Fatalf("png suspiciously small: %d bytes", len(data))
	}
	// 提取失败 = 无图标:返回空数据而非错误(绑定层不再产生 ERR 日志)。
	if data, err := ExtractIconData(`C:\definitely\not\here.exe`); err != nil || data != "" {
		t.Fatalf("missing file: data=%q err=%v; want empty+nil", data, err)
	}
	if _, err := ExtractIconData("  "); err == nil {
		t.Fatal("empty path must fail")
	}
}

func TestInvalidBackupPreservesPrograms(t *testing.T) {
	ps, cs := newTestServices(t)
	if _, err := ps.Create(sampleInput("Keep", `C:\Windows\System32\notepad.exe`)); err != nil {
		t.Fatal(err)
	}
	for _, payload := range []string{`{}`, `{"version":1,"programs":null}`, `{"version":2,"programs":[]}`} {
		if _, err := cs.ImportPrograms([]byte(payload)); err == nil {
			t.Errorf("accepted %s", payload)
		}
	}
	if _, err := ps.Get("keep"); err != nil {
		t.Fatal(err)
	}
}

func TestExportKeepsLastValidBackup(t *testing.T) {
	_, cs := newTestServices(t)
	target, _ := cs.exportPath()
	for i := 0; i < 2; i++ {
		if err := cs.ExportTo(target); err != nil {
			t.Fatal(err)
		}
	}
	original, err := os.ReadFile(target + ".bak")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := cs.ExportTo(target); err != nil {
		t.Fatal(err)
	}
	backup, err := os.ReadFile(target + ".bak")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original, backup) {
		t.Fatal("valid backup overwritten by corrupt config")
	}
}
