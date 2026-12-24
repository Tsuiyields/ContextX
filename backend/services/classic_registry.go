package services

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// Classic (legacy, shift+right-click) context menu management: full listing
// of static verbs + shellex handlers across the four roots, with create /
// enable-disable / delete. All writes go to HKCU\Software\Classes (no
// elevation needed); an HKCU copy of an HKLM verb key shadows the original,
// which is how disable works for system-owned entries.

var classicRootPaths = []struct {
	path string // registry path under Classes
	root string // canonical root name
}{
	{`*\shell`, `*`},
	{`AllFilesystemObjects\shell`, `AllFilesystemObjects`},
	{`Directory\shell`, `Directory`},
	{`Directory\Background\shell`, `Directory\Background`},
}

// ClassicVerbInfo is one static verb entry of the classic menu. SubCommands
// children are flattened into their own entries (SubVerb non-empty) so the
// UI can manage them individually; ParentDisplay keeps the hierarchy label.
type ClassicVerbInfo struct {
	Root          string   `json:"root"`
	Verb          string   `json:"verb"`
	SubVerb       string   `json:"subVerb,omitempty"`
	ParentDisplay string   `json:"parentDisplay,omitempty"`
	Display       string   `json:"display"`
	Command       string   `json:"command"`
	Icon          string   `json:"icon"`
	Extended      bool     `json:"extended"`
	SubCommands   []string `json:"subCommands,omitempty"`
	Source        string   `json:"source"` // HKCU | 系统
	CanDelete     bool     `json:"canDelete"`
	IsContextX    bool     `json:"isContextX"`
	Removed       bool     `json:"removed"`
	Disabled      bool     `json:"disabled"` // LegacyDisable 标记
}

// ListClassicMenuItems returns every static verb and shellex handler of the
// classic menu (merged HKCR view; Source says where it lives).
func ListClassicMenuItems() ([]ClassicVerbInfo, []ClassicShellex, error) {
	verbs, shellex, err := scanClassicMenuItems()
	return slices.DeleteFunc(verbs, func(v ClassicVerbInfo) bool { return v.Removed }),
		slices.DeleteFunc(shellex, func(s ClassicShellex) bool { return s.Removed }), err
}

func scanClassicMenuItems() ([]ClassicVerbInfo, []ClassicShellex, error) {
	verbs := []ClassicVerbInfo{}
	shellex := []ClassicShellex{}

	for _, r := range classicRootPaths {
		k, err := registry.OpenKey(registry.CLASSES_ROOT, r.path, registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			continue
		}
		names, _ := k.ReadSubKeyNames(-1)
		k.Close()
		sort.Strings(names)

		for _, verb := range names {
			verbPath := r.path + `\` + verb
			vk, err := registry.OpenKey(registry.CLASSES_ROOT, verbPath,
				registry.QUERY_VALUE|registry.ENUMERATE_SUB_KEYS)
			if err != nil {
				continue
			}
			display, icon, extended, hasCommand, subCommands, disabled := readVerbFull(vk)
			vk.Close()
			owner, _ := classicOwner(userShellPathFor(verbPath))
			isContextX := isContextXClassicVerb(verb, owner)
			removed := classicVerbRemoved(verbPath)

			if strings.TrimSpace(subCommands) != "" {
				parentDisplay := resolveIndirectString(stripAccelerator(display))
				if removed {
					verbs = append(verbs, ClassicVerbInfo{
						Root: r.root, Verb: verb, Display: parentDisplay, Source: sourceOfHKCU(verbPath),
						IsContextX: isContextX, Disabled: disabled, Removed: true,
					})
					continue
				}
				for _, sub := range subNames(subCommands) {
					childPath := verbPath + `\shell\` + sub
					ck, err := registry.OpenKey(registry.CLASSES_ROOT, childPath, registry.QUERY_VALUE)
					if err != nil {
						continue
					}
					cDisplay, _, _ := ck.GetStringValue("MUIVerb")
					if cDisplay == "" {
						cDisplay, _, _ = ck.GetStringValue("")
					}
					cIcon, _, _ := ck.GetStringValue("Icon")
					ck.Close()
					command := readCommand(childPath)
					if command == "" {
						continue
					}
					source := sourceOfHKCU(childPath)
					verbs = append(verbs, ClassicVerbInfo{
						Root: r.root, Verb: verb, SubVerb: sub, ParentDisplay: parentDisplay,
						Display: resolveIndirectString(stripAccelerator(cDisplay)),
						Command: command, Icon: cIcon, Extended: extended,
						Source: source, Disabled: verbDisabled(childPath), Removed: classicVerbRemoved(childPath),
						IsContextX: isContextX && source == "HKCU",
					})
				}
				continue
			}

			if strings.TrimSpace(display) == "" {
				continue
			}
			command := ""
			if hasCommand {
				command = readCommand(verbPath)
			}
			verbs = append(verbs, ClassicVerbInfo{
				CanDelete:  owner == "manual",
				IsContextX: isContextX,
				Removed:    removed,
				Root:       r.root, Verb: verb,
				Display: resolveIndirectString(display), Command: command, Icon: icon,
				Extended: extended, SubCommands: subNames(subCommands),
				Source:   sourceOfHKCU(verbPath),
				Disabled: disabled,
			})
		}

		// shellex handlers(逐个列出,可屏蔽)
		shPath := rootShellexPath(r.root)
		sk, err := registry.OpenKey(registry.CLASSES_ROOT, shPath, registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			continue
		}
		snames, _ := sk.ReadSubKeyNames(-1)
		sk.Close()
		for _, handler := range snames {
			hk, err := registry.OpenKey(registry.CLASSES_ROOT, shPath+`\`+handler, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			clsid, _, _ := hk.GetStringValue("")
			hk.Close()
			if clsid == "" {
				continue
			}
			name, dll := resolveCLSID(clsid)
			shellex = append(shellex, ClassicShellex{
				Root: r.root, Name: name, CLSID: clsid, DLL: dll,
				Handler: handler,
				Blocked: shellexBlocked(clsid),
				Removed: classicShellexRemoved(clsid),
			})
		}
	}
	return verbs, shellex, nil
}

// rootShellexPath maps a canonical root to its shellex handler path.
func rootShellexPath(root string) string {
	switch root {
	case `*`:
		return `*\shellex\ContextMenuHandlers`
	case `AllFilesystemObjects`:
		return `AllFilesystemObjects\shellex\ContextMenuHandlers`
	case `Directory`:
		return `Directory\shellex\ContextMenuHandlers`
	default:
		return `Directory\Background\shellex\ContextMenuHandlers`
	}
}

func shellexBlocked(clsid string) bool {
	bk, err := registry.OpenKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Shell Extensions\Blocked`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer bk.Close()
	names, _ := bk.ReadValueNames(-1)
	for _, name := range names {
		if strings.EqualFold(strings.Trim(name, "{}"), strings.Trim(strings.TrimSpace(clsid), "{}")) {
			return true
		}
	}
	return false
}

// SetShellexBlocked blocks / unblocks a COM handler for the current user
// (Blocked 值按 CLSID 记录;注销该值即可恢复).
func SetShellexBlocked(clsid string, blocked bool) error {
	clsid = strings.TrimSpace(clsid)
	if clsid == "" {
		return fmt.Errorf("%w: CLSID 为空", ErrInvalidInput)
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER,
		`Software\Microsoft\Windows\CurrentVersion\Shell Extensions\Blocked`, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("open Blocked key: %w", err)
	}
	defer key.Close()
	bare := strings.Trim(strings.TrimSpace(clsid), "{}")
	if blocked {
		return key.SetStringValue("{"+bare+"}", "")
	}
	// 恢复:删除任意匹配的值(带/不带花括号都可能)
	names, err := key.ReadValueNames(-1)
	if err != nil {
		return err
	}
	for _, name := range names {
		if strings.EqualFold(strings.Trim(strings.TrimSpace(name), "{}"), bare) {
			if err := key.DeleteValue(name); err != nil && err != registry.ErrNotExist {
				return err
			}
		}
	}
	return nil
}

func subNames(subCommands string) []string {
	if strings.TrimSpace(subCommands) == "" {
		return nil
	}
	var out []string
	for _, s := range strings.Split(subCommands, ";") {
		s = strings.TrimSpace(s)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// readVerbFull extracts everything the management UI shows.
func readVerbFull(k registry.Key) (display, icon string, extended, hasCommand bool, subCommands string, disabled bool) {
	if v, _, err := k.GetStringValue("MUIVerb"); err == nil && v != "" {
		display = v
	} else if v, _, err := k.GetStringValue(""); err == nil {
		display = v
	}
	display = stripAccelerator(display)
	if v, _, err := k.GetStringValue("Icon"); err == nil {
		icon = v
	}
	valueNames, _ := k.ReadValueNames(-1)
	for _, name := range valueNames {
		if strings.EqualFold(name, "Extended") {
			extended = true
		}
		if strings.EqualFold(name, "LegacyDisable") {
			disabled = true
		}
		if strings.EqualFold(name, "SubCommands") {
			if v, _, err := k.GetStringValue("SubCommands"); err == nil {
				subCommands = v
			}
		}
	}
	if subKeyHasCommand(k) {
		hasCommand = true
	}
	return display, icon, extended, hasCommand, subCommands, disabled
}

// sourceOfHKCU: HKCU 当该键在用户类中真实存在,否则视为系统项。
func sourceOfHKCU(path string) string {
	if keyExistsHKCU(path) {
		return "HKCU"
	}
	return "系统"
}

func keyExistsHKCU(path string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Classes\`+path, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	k.Close()
	return true
}

func verbDisabled(verbPath string) bool {
	k, err := registry.OpenKey(registry.CLASSES_ROOT, verbPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	names, _ := k.ReadValueNames(-1)
	for _, n := range names {
		if strings.EqualFold(n, "LegacyDisable") {
			return true
		}
	}
	return false
}

// resolveCLSID reads the friendly name + InprocServer32 DLL of a CLSID.

// stripAccelerator removes "&" menu accelerators ("Se&ttings" → "Settings").
