package services

import (
	"errors"
	"fmt"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Keep the removal separate from the normal enable/disable setting so the
// original state can be restored. The marker never changes the machine hive.
const classicRemovedValue = "ContextX.ClassicRemoved"
const removedShellexPath = `Software\ContextX\RemovedClassicShellExtensions`

func wasRemoved(key registry.Key, name string) bool {
	value, _, err := key.GetIntegerValue(name)
	return err == nil && (value == 1 || value == 2)
}

func classicVerbRemoved(classPath string) bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, userShellPathFor(classPath), registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	return wasRemoved(key, classicRemovedValue)
}

func classicShellexRemoved(clsid string) bool {
	name, err := classicRemovalGUID(clsid)
	if err != nil {
		return false
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, removedShellexPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	return wasRemoved(key, name)
}

type removalStore interface {
	GetIntegerValue(name string) (uint64, uint32, error)
	SetDWordValue(name string, value uint32) error
	DeleteValue(name string) error
}

// updateRemoval stores the pre-removal state (1 = visible, 2 = hidden) once,
// then toggles only the visibility controlled by this user.
func updateRemoval(key removalStore, marker string, remove, hidden bool, hide func(bool) error) error {
	saved, _, err := key.GetIntegerValue(marker)
	switch {
	case errors.Is(err, registry.ErrNotExist):
		if !remove {
			return nil
		}
	case err != nil:
		return err
	case saved != 1 && saved != 2:
		return fmt.Errorf("invalid removal state for %s", marker)
	}

	if !remove {
		if err := hide(saved == 2); err != nil {
			return err
		}
		return key.DeleteValue(marker)
	}
	if saved != 0 {
		return hide(true)
	}
	state := uint32(1)
	if hidden {
		state = 2
	}
	if err := key.SetDWordValue(marker, state); err != nil {
		return err
	}
	if err := hide(true); err != nil {
		return errors.Join(err, key.DeleteValue(marker))
	}
	return nil
}

func SetClassicVerbRemoved(root, verb, subVerb string, removed bool) error {
	shellPath, ok := validRoots[root]
	if !ok || !validVerbName(verb) || (subVerb != "" && !validVerbName(subVerb)) {
		return fmt.Errorf("%w: 无效的经典菜单位置", ErrInvalidInput)
	}
	classPath := shellPath + `\` + verb
	if subVerb != "" {
		classPath += `\shell\` + subVerb
	}
	// Verify the target before writing a user override.
	original, err := registry.OpenKey(registry.CLASSES_ROOT, classPath, registry.QUERY_VALUE)
	if err != nil {
		return fmt.Errorf("未找到经典菜单项: %w", err)
	}
	original.Close()

	key, _, err := registry.CreateKey(registry.CURRENT_USER, userShellPathFor(classPath), registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	values, err := key.ReadValueNames(-1)
	if err != nil {
		return err
	}
	hidden := false
	for _, value := range values {
		if strings.EqualFold(value, "LegacyDisable") {
			hidden = true
			break
		}
	}
	if err := updateRemoval(key, classicRemovedValue, removed, hidden, func(wantHidden bool) error {
		if wantHidden == hidden {
			return nil
		}
		return setOptionalVerbValue(key, "LegacyDisable", "", wantHidden)
	}); err != nil {
		return err
	}
	notifyShellChanged()
	return nil
}

// Explorer's per-user block list is keyed by CLSID, not by menu position.
func SetClassicShellexRemoved(clsid string, removed bool) error {
	name, err := classicRemovalGUID(clsid)
	if err != nil {
		return fmt.Errorf("%w: 无效的 Shell 扩展标识", ErrInvalidInput)
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, removedShellexPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	blocked := shellexBlocked(name)
	if err := updateRemoval(key, name, removed, blocked, func(wantBlocked bool) error {
		if wantBlocked == blocked {
			return nil
		}
		return SetShellexBlocked(name, wantBlocked)
	}); err != nil {
		return err
	}
	notifyShellChanged()
	return nil
}

func classicRemovalGUID(clsid string) (string, error) {
	guid, err := windows.GUIDFromString("{" + strings.Trim(strings.TrimSpace(clsid), "{}") + "}")
	if err != nil {
		return "", err
	}
	return guid.String(), nil
}
