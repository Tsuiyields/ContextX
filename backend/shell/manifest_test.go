package shell

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The Go CLSID table and the C++ slots.h table must never drift apart.
func TestSlotCLSIDsMatchSlotsHeader(t *testing.T) {
	header := "../../shell-extension/include/slots.h"
	data, err := os.ReadFile(header)
	if err != nil {
		t.Skipf("slots.h not found from this working dir (%v); run via repo-rooted go test", err)
	}
	src := string(data)

	// Only the kClsids table (kCommandNames holds 8 more GUIDs we skip).
	tableStart := strings.Index(src, "kClsids")
	if tableStart < 0 {
		t.Fatalf("kClsids table not found in %s", header)
	}
	tableEnd := strings.Index(src[tableStart:], "\n};")
	if tableEnd < 0 {
		t.Fatalf("kClsids table terminator not found")
	}
	table := src[tableStart : tableStart+tableEnd]

	// kClsids entries look like {0x71c87acd, 0x0649, 0x4224, {0x82, 0x7e, ...}}
	re := regexp.MustCompile(`\{0x([0-9a-f]{8}), 0x([0-9a-f]{4}), 0x([0-9a-f]{4}), \{([^}]*)\}\}`)
	matches := re.FindAllStringSubmatch(table, -1)
	if len(matches) != len(SlotCLSIDs) {
		t.Fatalf("slots.h has %d GUIDs, Go table has %d", len(matches), len(SlotCLSIDs))
	}

	for i, m := range matches {
		// Normalise both sides into: d1-d2-d3 + eight single bytes.
		head := strings.ToLower(m[1] + "-" + m[2] + "-" + m[3])
		var gotTail []string
		for _, part := range strings.Split(m[4], ",") {
			b := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(part), "0x")))
			gotTail = append(gotTail, b)
		}

		parts := strings.Split(strings.ToLower(SlotCLSIDs[i]), "-")
		if len(parts) != 5 {
			t.Fatalf("Go slot %d GUID malformed: %s", i+1, SlotCLSIDs[i])
		}
		blob := parts[3] + parts[4]
		var wantTail []string
		for j := 0; j+1 < len(blob); j += 2 {
			wantTail = append(wantTail, blob[j:j+2])
		}

		if head != strings.ToLower(parts[0]+"-"+parts[1]+"-"+parts[2]) ||
			strings.Join(gotTail, "-") != strings.Join(wantTail, "-") {
			t.Errorf("slot %d drifted:\n  slots.h = %s-%s\n  go      = %s", i+1, head, strings.Join(gotTail, "-"), SlotCLSIDs[i])
		}
	}
}

func TestGenerateManifestShape(t *testing.T) {
	xml, err := GenerateManifest(ManifestOptions{
		Slot:        2,
		Version:     "1.0.2.0",
		DisplayName: "ContextX 2",
		PackageName: "ContextX.Menu2",
		Publisher:   "CN=ContextX Local",
	})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	for _, want := range []string{
		`Identity Name="ContextX.Menu2"`,
		`Version="1.0.2.0"`,
		`uap10:AllowExternalContent>true`,
		`Verb Id="CtxSlot2" Clsid="999F6ED9-0BB6-4945-8DD2-85BDE179F1FC"`,
		`Verb Id="CtxSlot2Dir"`,
		`Verb Id="CtxSlot2Bg"`,
		`Type="Directory\Background"`,
		`com:Class Id="999F6ED9-0BB6-4945-8DD2-85BDE179F1FC" Path="ContextMenu.dll"`,
	} {
		if !strings.Contains(xml, want) {
			t.Errorf("manifest missing %q", want)
		}
	}
	if strings.Contains(xml, "{999F6ED9") {
		t.Errorf("CLSIDs must not use braces (proven registration shape)")
	}
	if _, err := GenerateManifest(ManifestOptions{Slot: 9, Version: "1", PackageName: "x", Publisher: "y", DisplayName: "z"}); err == nil {
		t.Error("slot out of range must fail")
	}
}

// Dynamic packages pass a braced CLSID (config form); the manifest must
// carry the bare form — the AppX schema rejects braces (0xC00CE169).
func TestGenerateManifestStripsClsidBraces(t *testing.T) {
	xml, err := GenerateManifest(ManifestOptions{
		CLSID:       "{A42BD9B3-C914-4346-82B6-5C2164C29651}",
		Version:     "1.0.0.0",
		DisplayName: "Notepad",
		PackageName: "ContextX.Custom.notepad-deadbeef",
		Publisher:   "CN=ContextX Local",
	})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	for _, want := range []string{
		`Verb Id="CtxMain" Clsid="A42BD9B3-C914-4346-82B6-5C2164C29651"`,
		`com:Class Id="A42BD9B3-C914-4346-82B6-5C2164C29651"`,
	} {
		if !strings.Contains(xml, want) {
			t.Errorf("manifest missing %q", want)
		}
	}
	if strings.Contains(xml, "{A42BD9B3") {
		t.Error("braced CLSID leaked into manifest")
	}
}

func TestScopedManifestUsesSeparateHandlers(t *testing.T) {
	manifest, err := GenerateManifest(ManifestOptions{CLSID: "{A42BD9B3-C914-4346-82B6-5C2164C29651}",
		ScopedClasses: true, PackageName: "ContextX.Custom.example", DisplayName: `A & "B"`,
		Version: "1.0.0.0", Publisher: "CN=ContextX Local"})
	if err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"CtxMain", "CtxMainDir", "CtxMainBg"} {
		guid := "A42BD9B3-C914-" + string("CDE"[i]) + "346-82B6-5C2164C29651"
		if !strings.Contains(manifest, `Id="`+id+`" Clsid="`+guid+`"`) ||
			!strings.Contains(manifest, `com:Class Id="`+guid+`"`) {
			t.Errorf("missing registered class for %s", id)
		}
	}
	if !strings.Contains(manifest, "A &amp;") {
		t.Error("display name must be XML escaped")
	}
}
