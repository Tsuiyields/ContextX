package services

import (
	"fmt"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// Windows 11 (25H2+) stores the per-package "show in main context menu"
// toggle — Settings → 个性化 → 上下文菜单 → 应用扩展 — at
//
//	HKCU\Software\Microsoft\Windows\CurrentVersion\Explorer\ContextMenu\Preferences
//
// with one DWORD "Enabled" per package under "extensions\<PackageFamilyName>",
// plus a "ShowExtensions\Enabled" master switch for the flyout submenu.
// Subkeys only exist after a toggle in Settings; creating one for a package
// that was never toggled works (verified live on build 26300).

const contextMenuPrefsPath = `Software\Microsoft\Windows\CurrentVersion\Explorer\ContextMenu\Preferences`

// ExtensionPreference is one package's recorded toggle state.
type ExtensionPreference struct {
	PackageFamilyName string `json:"packageFamilyName"`
	Enabled           bool   `json:"enabled"`
}

// ListExtensionPreferences reads every recorded per-package toggle.
func ListExtensionPreferences() ([]ExtensionPreference, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER,
		contextMenuPrefsPath+`\extensions`, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
	if err != nil {
		if err == registry.ErrNotExist {
			return []ExtensionPreference{}, nil
		}
		return nil, fmt.Errorf("open extensions preferences: %w", err)
	}
	defer key.Close()

	names, err := key.ReadSubKeyNames(-1)
	if err != nil {
		return nil, fmt.Errorf("enumerate extension preferences: %w", err)
	}
	out := make([]ExtensionPreference, 0, len(names))
	for _, name := range names {
		enabled := false
		if sub, err := registry.OpenKey(registry.CURRENT_USER,
			contextMenuPrefsPath+`\extensions\`+name, registry.QUERY_VALUE); err == nil {
			if v, _, err := sub.GetIntegerValue("Enabled"); err == nil {
				enabled = v != 0
			}
			sub.Close()
		}
		out = append(out, ExtensionPreference{PackageFamilyName: name, Enabled: enabled})
	}
	return out, nil
}

// GetExtensionPreference reports the recorded state for one package.
// second return is false when no preference has been recorded yet.
func GetExtensionPreference(packageFamilyName string) (bool, bool, error) {
	packageFamilyName = strings.TrimSpace(packageFamilyName)
	if packageFamilyName == "" {
		return false, false, fmt.Errorf("%w: package family name is empty", ErrInvalidInput)
	}
	key, err := registry.OpenKey(registry.CURRENT_USER,
		contextMenuPrefsPath+`\extensions\`+packageFamilyName, registry.QUERY_VALUE)
	if err != nil {
		if err == registry.ErrNotExist {
			return false, false, nil
		}
		return false, false, fmt.Errorf("open preference for %s: %w", packageFamilyName, err)
	}
	defer key.Close()
	v, _, err := key.GetIntegerValue("Enabled")
	if err != nil {
		return false, true, nil // key exists, value missing → treat as off
	}
	return v != 0, true, nil
}

// SetExtensionPreference writes the per-package toggle. Creating the key for
// a package that was never toggled in Settings is supported.
func SetExtensionPreference(packageFamilyName string, enabled bool) error {
	packageFamilyName = strings.TrimSpace(packageFamilyName)
	if packageFamilyName == "" {
		return fmt.Errorf("%w: package family name is empty", ErrInvalidInput)
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER,
		contextMenuPrefsPath+`\extensions\`+packageFamilyName, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("create preference key for %s: %w", packageFamilyName, err)
	}
	defer key.Close()
	value := uint32(0)
	if enabled {
		value = 1
	}
	if err := key.SetDWordValue("Enabled", value); err != nil {
		return fmt.Errorf("write Enabled for %s: %w", packageFamilyName, err)
	}
	return nil
}

// GetExtensionsSubmenu reports the master "show app extensions flyout" state.
func GetExtensionsSubmenu() (bool, bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER,
		contextMenuPrefsPath+`\ShowExtensions`, registry.QUERY_VALUE)
	if err != nil {
		if err == registry.ErrNotExist {
			return false, false, nil
		}
		return false, false, fmt.Errorf("open ShowExtensions: %w", err)
	}
	defer key.Close()
	v, _, err := key.GetIntegerValue("Enabled")
	if err != nil {
		return false, true, nil
	}
	return v != 0, true, nil
}

// SetExtensionsSubmenu toggles the whole app-extensions flyout.
func SetExtensionsSubmenu(enabled bool) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER,
		contextMenuPrefsPath+`\ShowExtensions`, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("create ShowExtensions: %w", err)
	}
	defer key.Close()
	value := uint32(0)
	if enabled {
		value = 1
	}
	return key.SetDWordValue("Enabled", value)
}
