package services

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestClassicConfirmationMigratesOnlySelectedChildren(t *testing.T) {
	programs, config := newTestServices(t)
	m := &ClassicMigrator{db: programs.db, programs: programs, config: config}
	entries := []ClassicVerbInfo{
		{Root: "*", Verb: "tools", SubVerb: "one", Display: "First", ParentDisplay: "Tools",
			Command: `"C:\Windows\System32\notepad.exe" --first "%1"`},
		{Root: "*", Verb: "tools", SubVerb: "two", Display: "Second", ParentDisplay: "Tools",
			Command: `"C:\Windows\System32\notepad.exe" --second "%1"`},
	}

	for _, selection := range [][]string{{}, {"stale"}} {
		if _, err := m.migrateListedClassicVerb("*", "tools", selection, entries, nil, nil); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("selection %v should fail, got %v", selection, err)
		}
	}
	if all, err := programs.List(); err != nil || len(all) != 0 {
		t.Fatalf("invalid selections changed the configuration: %+v, err=%v", all, err)
	}

	report, err := m.migrateListedClassicVerb("*", "tools", []string{"two"}, entries, nil, nil)
	if err != nil || len(report.Imported) != 1 || len(report.Failed) != 0 {
		t.Fatalf("expected successful migration, report=%+v err=%v", report, err)
	}
	all, err := programs.List()
	if err != nil || len(all) != 1 || len(all[0].Children) != 1 || all[0].Children[0].Name != "Second" {
		t.Fatalf("only the checked command should be saved: %+v, err=%v", all, err)
	}
	target, err := config.exportPath()
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := os.ReadFile(target)
	if err != nil || strings.Contains(string(snapshot), "--first") || !strings.Contains(string(snapshot), "--second") {
		t.Fatalf("wrong published snapshot: %s, err=%v", snapshot, err)
	}
}

func TestBatchAndSingleMigrationShareIdentityAndHideClassicCopy(t *testing.T) {
	programs, config := newTestServices(t)
	m := &ClassicMigrator{db: programs.db, programs: programs, config: config}
	const cmd = `"C:\Windows\System32\notepad.exe" "%1"`
	entries := []ClassicVerbInfo{
		{Root: "*", Verb: "edit", Display: "Edit", Command: cmd},
		{Root: "Directory", Verb: "edit", Display: "Edit", Command: cmd},
		{Root: "*", Verb: "another", Display: "Edit", Command: `"C:\Windows\System32\notepad.exe" /A "%1"`},
	}
	report, err := m.migrateScannedRefs([]MigrationRef{
		{Root: "*", Verb: "edit"}, {Root: "Directory", Verb: "edit"}, {Root: "*", Verb: "another"},
	}, classicMigrationSnapshot(entries, nil), nil)
	if err != nil || len(report.Imported) != 3 || len(report.Duplicate) != 0 || len(report.Failed) != 0 {
		t.Fatalf("different scopes or arguments must not be collapsed: report=%+v err=%v", report, err)
	}
	report, err = m.migrateListedClassicVerb("*", "edit", []string{}, entries, nil, nil)
	if err != nil || len(report.Duplicate) != 1 || len(report.Imported) != 0 {
		t.Fatalf("single migration did not recognize bulk import: report=%+v err=%v", report, err)
	}
	all, err := programs.List()
	if err != nil || len(all) != 3 {
		t.Fatalf("expected three active programs: %+v, %v", all, err)
	}
	for _, p := range all {
		if !p.ClassicDisabled {
			t.Fatalf("migrated program %s would duplicate the original classic entry", p.ID)
		}
	}
}

func TestShellexConfirmationRejectsMissingSelection(t *testing.T) {
	programs, config := newTestServices(t)
	m := &ClassicMigrator{
		db: programs.db, programs: programs, config: config,
		scanShellex: func(string, string) ([]ShellexItem, error) {
			return []ShellexItem{{Verb: "first", Display: "First"}, {Verb: "second", Display: "Second"}}, nil
		},
	}
	if _, err := m.MigrateShellexHandler("*", sevenZipCLSID, "Tools", []string{}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("explicit empty selection should fail, got %v", err)
	}
	ref := MigrationRef{Kind: "shellex", Root: "*", CLSID: sevenZipCLSID, DisplayName: "Tools", Verbs: []string{"second", "stale"}}
	report := &MigrationReport{}
	m.migrateShellexGroup(ref, report, nil)
	if len(report.Imported) != 0 || len(report.Failed) != 1 {
		t.Fatalf("stale choices must not import, report=%+v", report)
	}
	ref.Verbs = []string{"second"}
	report = &MigrationReport{}
	m.migrateShellexGroup(ref, report, nil)
	if len(report.Imported) != 1 || len(report.Failed) != 0 {
		t.Fatalf("single choice should migrate, report=%+v", report)
	}
	all, err := programs.List()
	if err != nil || len(all) != 1 || len(all[0].Children) != 1 ||
		!strings.HasSuffix(all[0].Children[0].Executable, "?verb=second") {
		t.Fatalf("only the checked shell verb should be saved: %+v, err=%v", all, err)
	}
}

func TestClassicMigrationKeepsValidGroupChildren(t *testing.T) {
	programs, config := newTestServices(t)
	migrator := &ClassicMigrator{db: programs.db, programs: programs, config: config}
	entries := []ClassicEntry{
		{Root: "*", Verb: "SevenZip", SubVerb: "extract", Display: "Extract", ParentDisplay: "7-Zip",
			Command: `"C:\Windows\System32\notepad.exe" x "%1"`},
		{Root: "*", Verb: "SevenZip", SubVerb: "missing", Display: "Missing", ParentDisplay: "7-Zip",
			Command: `"" x "%1"`},
		{Root: "*", Verb: "SevenZip", SubVerb: "short", Display: "Short", ParentDisplay: "7-Zip",
			Command: `7z t "%1"`},
		{Root: "*", Verb: "SevenZip", SubVerb: "test", Display: "Test", ParentDisplay: "7-Zip",
			Command: `"C:\Windows\System32\notepad.exe" t "%1"`},
	}
	refs := make([]MigrationRef, 0, len(entries))
	index := make(map[string]ClassicEntry, len(entries))
	for _, entry := range entries {
		refs = append(refs, MigrationRef{Root: entry.Root, Verb: entry.Verb, SubVerb: entry.SubVerb, AsGroup: true})
		index[entry.Key()] = entry
	}

	units := groupMigrationRefs(refs)
	if len(units) != 1 || len(units[0].groupRefs) != len(entries) {
		t.Fatalf("expected every selected child in one group, got %+v", units)
	}
	report := &MigrationReport{}
	migrator.migrateStaticGroup(units[0].ref, units[0].groupRefs, index, report, nil)
	if len(report.Imported) != 1 || len(report.Failed) != 2 ||
		!strings.Contains(report.Failed[0], "Missing") || !strings.Contains(report.Failed[1], "Short") {
		t.Fatalf("expected one group with two individually reported failures, got %+v", report)
	}
	all, err := programs.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || !all[0].IsGroup || len(all[0].Children) != 2 {
		t.Fatalf("expected group containing the two valid commands, got %+v", all)
	}
	extract, test := all[0].Children[0], all[0].Children[1]
	if extract.Name != "Extract" || extract.Arguments != "x {file}" ||
		test.Name != "Test" || test.Arguments != "t {file}" {
		t.Fatalf("valid children or their order changed: %+v", all[0].Children)
	}
}

func TestClassicMigrationRecoversLegacySevenZipAliases(t *testing.T) {
	programs, config := newTestServices(t)
	scans := 0
	migrator := &ClassicMigrator{
		db: programs.db, programs: programs, config: config,
		scanShellex: func(clsid, root string) ([]ShellexItem, error) {
			scans++
			if clsid != sevenZipCLSID || root != "*" {
				t.Fatalf("unexpected handler: %s, root %s", clsid, root)
			}
			return []ShellexItem{
				{Display: "7z", Verb: "SevenZip.Open.7z"},
				{Display: "Extract here", Verb: "SevenZipExtractHere"},
			}, nil
		},
	}
	scan := &ClassicScanResult{
		Entries: []ClassicEntry{
			{Root: "*", Verb: "7-zip-shell-extension-2", Display: "7-Zip Shell Extension", Command: `"" "%1"`},
			{Root: "*", Verb: "7z", Display: "7z", Command: `"" "%1"`},
			{Root: "*", Verb: "unrelated", Display: "Unrelated", Command: `"" "%1"`},
		},
		Shellex: []ClassicShellex{
			{Root: "*", Name: "7-Zip", Handler: "7-Zip", CLSID: sevenZipCLSID, DLL: `C:\Program Files\7-Zip\7-zip.dll`},
		},
	}
	report, err := migrator.migrateScannedRefs([]MigrationRef{
		{Root: "*", Verb: "7-zip-shell-extension-2"},
		{Root: "*", Verb: "7z"},
		{Root: "*", Verb: "unrelated"},
	}, scan, nil)
	if err != nil || len(report.Imported) != 1 || len(report.Failed) != 1 ||
		!strings.Contains(report.Failed[0], "Unrelated") || scans != 1 {
		t.Fatalf("wanted one shared handler group and one unrelated error; report=%+v scans=%d err=%v", report, scans, err)
	}
	all, err := programs.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || !all[0].IsGroup || !all[0].Scopes.File || len(all[0].Children) != 2 ||
		all[0].Children[0].Executable != "shellex://"+sevenZipCLSID+"?verb=SevenZip.Open.7z" {
		t.Fatalf("migration did not retain the original 7-Zip verbs: %+v", all)
	}
	report, err = migrator.migrateScannedRefs([]MigrationRef{{Root: "*", Verb: "7z"}}, scan, nil)
	if err != nil || len(report.Duplicate) != 1 || len(report.Imported) != 0 {
		t.Fatalf("same handler should not be imported twice: %+v err=%v", report, err)
	}
}

func TestLegacySevenZipAliasRequiresMatchingRegistration(t *testing.T) {
	handlers := []ClassicShellex{{Root: "Directory", CLSID: sevenZipCLSID, DLL: "7-zip.dll"}}
	if _, matched, err := resolveLegacySevenZip("*", "7z", "7z", `"" "%1"`, handlers); !matched || err == nil {
		t.Fatal("folder-only handler must not be used for file menus")
	}
	if _, matched, err := resolveLegacySevenZip("Directory", "7z", "7z", `"C:\7zG.exe" x "%1"`, handlers); matched || err != nil {
		t.Fatal("an actual EXE command must not be replaced with a COM proxy")
	}
}
