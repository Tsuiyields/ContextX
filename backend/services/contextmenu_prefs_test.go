package services

import (
	"os"
	"strings"
	"testing"
)

// Live registry checks (HKCU only, user-writable). They exercise the real
// key layout Windows 11 build 26300 uses.
func TestExtensionPreferenceRoundtrip(t *testing.T) {
	if os.Getenv("CONTEXTX_LIVE_REGISTRY_TEST") != "1" {
		t.Skip("requires explicit opt-in to live registry tests")
	}
	family := "ContextX.Test_" + strings.ToLower(newTestSuffix(t))
	defer registryDeletePreference(family)

	// Never toggled → no recorded state.
	if _, recorded, err := GetExtensionPreference(family); err != nil || recorded {
		t.Fatalf("fresh family should have no record: recorded=%v err=%v", recorded, err)
	}

	if err := SetExtensionPreference(family, true); err != nil {
		t.Fatalf("set on: %v", err)
	}
	on, recorded, err := GetExtensionPreference(family)
	if err != nil || !recorded || !on {
		t.Fatalf("after set on: on=%v recorded=%v err=%v", on, recorded, err)
	}
	if err := SetExtensionPreference(family, false); err != nil {
		t.Fatalf("set off: %v", err)
	}
	off, recorded, err := GetExtensionPreference(family)
	if err != nil || !recorded || off {
		t.Fatalf("after set off: on=%v recorded=%v err=%v", off, recorded, err)
	}
}

func TestListExtensionPreferencesIncludesWritten(t *testing.T) {
	if os.Getenv("CONTEXTX_LIVE_REGISTRY_TEST") != "1" {
		t.Skip("requires explicit opt-in to live registry tests")
	}
	family := "ContextX.Test_" + strings.ToLower(newTestSuffix(t)) + "b"
	defer registryDeletePreference(family)
	if err := SetExtensionPreference(family, true); err != nil {
		t.Fatalf("set: %v", err)
	}
	prefs, err := ListExtensionPreferences()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	found := false
	for _, p := range prefs {
		if p.PackageFamilyName == family {
			found = p.Enabled
		}
	}
	if !found {
		t.Fatalf("written preference not listed: %+v", prefs)
	}
}

func TestSetExtensionPreferenceRejectsEmpty(t *testing.T) {
	if err := SetExtensionPreference("  ", true); err == nil {
		t.Fatal("empty family must fail")
	}
}

func newTestSuffix(t *testing.T) string {
	t.Helper()
	id, err := newCLSID()
	if err != nil {
		t.Fatalf("guid: %v", err)
	}
	return strings.Trim(id, "{}")[:8]
}
