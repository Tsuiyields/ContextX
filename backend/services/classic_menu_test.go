package services

import (
	"errors"
	"testing"
)

func TestParseClassicCommand(t *testing.T) {
	cases := []struct {
		name string
		in   string
		exe  string
		args string
	}{
		{
			"quoted exe + quoted %1 (7z x keeps its subcommand)",
			`"C:\Program Files\7-Zip\7zG.exe" x "%1"`,
			`C:\Program Files\7-Zip\7zG.exe`, `x {file}`,
		},
		{
			"unquoted system exe",
			`C:\Windows\System32\notepad.exe "%1"`,
			`C:\Windows\System32\notepad.exe`, `{file}`,
		},
		{
			"unquoted path with spaces (probed to existing)",
			`C:\Program Files\Git\git-bash.exe --no-cd`,
			`C:\Program Files\Git\git-bash.exe`, `--no-cd`,
		},
		{
			"folder placeholder",
			`"C:\tools\openhere.exe" /d "%V"`,
			`C:\tools\openhere.exe`, `/d {folder}`,
		},
		{
			"multi file",
			`"C:\app.exe" "%*"`,
			`C:\app.exe`, `{files}`,
		},
		{
			"no placeholders appends verbatim",
			`"C:\app.exe" --flag value`,
			`C:\app.exe`, `--flag value`,
		},
		{
			"word boundary: %10 is not %1",
			`"C:\app.exe" %10`,
			`C:\app.exe`, `%10`,
		},
		{
			"short program name is left for executable validation",
			`7z x "%1"`,
			"7z", "x {file}",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseClassicCommand(tc.in)
			if err != nil {
				t.Fatalf("parse(%q): %v", tc.in, err)
			}
			if got.Executable != tc.exe || got.Arguments != tc.args {
				t.Fatalf("got exe=%q args=%q, want exe=%q args=%q", got.Executable, got.Arguments, tc.exe, tc.args)
			}
		})
	}

	for _, bad := range []string{"", `"`, `""`, `"" x "%1"`, `"  " "%1"`} {
		if _, err := ParseClassicCommand(bad); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("ParseClassicCommand(%q) = %v, want ErrInvalidInput", bad, err)
		}
	}
}

func TestContextXClassicOwnership(t *testing.T) {
	for _, tt := range []struct {
		name  string
		verb  string
		owner string
		want  bool
	}{
		{"manual", "my-command", "manual", true},
		{"managed", managedVerb("code"), managedVerb("code"), true},
		{"unmarked", managedVerb("code"), "", false},
		{"mismatched", managedVerb("code"), managedVerb("other"), false},
		{"non-ContextX marker", "external", "external", false},
		{"empty managed id", managedVerb(""), managedVerb(""), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := isContextXClassicVerb(tt.verb, tt.owner); got != tt.want {
				t.Fatalf("ownership = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestStripAccelerator(t *testing.T) {
	if got := stripAccelerator("Se&&ttings &X"); got != "Settings X" {
		// "Se&&ttings" → first & doubles an & literal in menus; strip both.
		t.Fatalf("got %q", got)
	}
	if got := stripAccelerator("通过 Code 打开"); got != "通过 Code 打开" {
		t.Fatalf("got %q", got)
	}
}

// Machine-dependent smoke: the scanner must run and return something on a
// normal desktop (at minimum no error). Content assertions stay loose.
func TestScanClassicMenusRuns(t *testing.T) {
	result, err := ScanClassicMenus()
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	if result.Entries == nil || result.Shellex == nil {
		t.Fatal("scan result slices must be non-nil")
	}
	t.Logf("scanned %d static entries, %d shellex handlers", len(result.Entries), len(result.Shellex))
	for i, e := range result.Entries {
		if i >= 5 {
			break
		}
		t.Logf("  entry: [%s] %s%s -> %s", e.Root, e.Display, childSuffix(e), e.Command)
	}
}

func childSuffix(e ClassicEntry) string {
	if e.SubVerb != "" {
		return "/" + e.SubVerb
	}
	return ""
}
