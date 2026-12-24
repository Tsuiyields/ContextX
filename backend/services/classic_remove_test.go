package services

import (
	"errors"
	"testing"

	"golang.org/x/sys/windows/registry"
)

type memoryRemovals map[string]uint32

func (m memoryRemovals) GetIntegerValue(name string) (uint64, uint32, error) {
	value, ok := m[name]
	if !ok {
		return 0, 0, registry.ErrNotExist
	}
	return uint64(value), registry.DWORD, nil
}

func (m memoryRemovals) SetDWordValue(name string, value uint32) error {
	m[name] = value
	return nil
}

func (m memoryRemovals) DeleteValue(name string) error {
	delete(m, name)
	return nil
}

func TestUpdateRemovalRestoresOriginalVisibility(t *testing.T) {
	for _, originallyHidden := range []bool{false, true} {
		store := memoryRemovals{}
		hidden := originallyHidden
		hide := func(value bool) error { hidden = value; return nil }
		for i := 0; i < 2; i++ {
			if err := updateRemoval(store, "verb", true, hidden, hide); err != nil || !hidden {
				t.Fatalf("remove: hidden=%v err=%v", hidden, err)
			}
		}
		if err := updateRemoval(store, "verb", false, hidden, hide); err != nil {
			t.Fatal(err)
		}
		if hidden != originallyHidden || len(store) != 0 {
			t.Fatalf("restore: hidden=%v, want %v; markers=%v", hidden, originallyHidden, store)
		}
	}
}

func TestUpdateRemovalRollsBackMarkerWhenHideFails(t *testing.T) {
	store := memoryRemovals{}
	want := errors.New("permission denied")
	err := updateRemoval(store, "verb", true, false, func(bool) error { return want })
	if !errors.Is(err, want) || len(store) != 0 {
		t.Fatalf("failed removal left state: markers=%v err=%v", store, err)
	}
}

func TestClassicRemovalNormalizesShellexIDs(t *testing.T) {
	const bare = "23170f69-40c1-278a-1000-000100020000"
	a, err := classicRemovalGUID(bare)
	if err != nil {
		t.Fatal(err)
	}
	b, err := classicRemovalGUID(" {" + bare + "} ")
	if err != nil || a != b {
		t.Fatalf("same handler has different keys %q and %q, err %v", a, b, err)
	}
}
