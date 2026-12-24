package services

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Resolve "@dll,-resourceID" indirect display strings into real text.
var procSHLoadIndirectString = windows.NewLazySystemDLL("shlwapi.dll").NewProc("SHLoadIndirectString")

func resolveIndirectString(indirect string) string {
	if !strings.HasPrefix(indirect, "@") {
		return indirect
	}
	src, err := windows.UTF16PtrFromString(indirect)
	if err != nil {
		return ""
	}
	buf := make([]uint16, 512)
	ret, _, _ := procSHLoadIndirectString.Call(
		uintptr(unsafe.Pointer(src)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
		0,
	)
	if ret != 0 {
		return ""
	}
	return strings.TrimSpace(windows.UTF16ToString(buf))
}

// Classic roots: `*` (files), AllFilesystemObjects (files+folders),
// Directory (folders), Directory\Background (folder background).
func scopeForRoot(root string) (s [3]bool) {
	switch root {
	case `*`:
		s[0] = true // file
	case `AllFilesystemObjects`:
		s[0], s[1] = true, true // files + folders
	case `Directory`:
		s[1] = true
	case `Directory\Background`:
		s[2] = true
	}
	return s
}

// ClassicEntry is one migratable static verb (top-level or SubCommands child).
type ClassicEntry struct {
	Root          string  `json:"root"`
	Verb          string  `json:"verb"`
	SubVerb       string  `json:"subVerb"`
	Display       string  `json:"display"`
	Command       string  `json:"command"`
	Icon          string  `json:"icon"`
	Extended      bool    `json:"extended"`
	Scopes        [3]bool `json:"scopes"`
	IsChild       bool    `json:"isChild"`
	IsContextX    bool    `json:"isContextX"`
	ParentDisplay string  `json:"parentDisplay,omitempty"`
}

// Key identifies an entry for migration selection.
func (e ClassicEntry) Key() string {
	return e.Root + "\x00" + e.Verb + "\x00" + e.SubVerb
}

// ClassicShellex identifies a COM context-menu handler whose children are enumerated on demand.
type ClassicShellex struct {
	Root    string `json:"root"`
	Handler string `json:"handler"` // 注册表键名(删除/迁移定位用)
	Name    string `json:"name"`
	CLSID   string `json:"clsid"`
	DLL     string `json:"dll"`
	Blocked bool   `json:"blocked"` // 按用户屏蔽(Shell Extensions\Blocked)
	Removed bool   `json:"removed"`
}

// ClassicScanResult is the preview payload.
type ClassicScanResult struct {
	Entries []ClassicEntry   `json:"entries"`
	Shellex []ClassicShellex `json:"shellex"`
}

// System verbs that operate on the item itself and make no sense as
// standalone "open with program" entries.
var systemVerbs = map[string]bool{
	"open": true, "openas": true, "opennew": true, "openwith": true,
	"print": true, "printto": true, "runas": true, "runasuser": true,
	"play": true, "preview": true, "find": true, "burn": true, "mount": true,
	"delete": true, "rename": true, "copyto": true, "moveto": true,
	"properties": true, "details": true, "sharing": true, "pintohome": true,
	"refreshsyncstate": true, "makeavailableoffline": true, "makeavailableonline": true,
	"pauseyncstate": true, "unpauseyncstate": true, "errorresolution": true,
}

// ScanClassicMenus lists bulk migration candidates from the same registry
// snapshot as the classic menu page. System verbs and our generated copies
// are omitted from the bulk picker, but the per-item preview remains available.
func ScanClassicMenus() (*ClassicScanResult, error) {
	items, handlers, err := ListClassicMenuItems()
	if err != nil {
		return nil, err
	}
	result := classicMigrationSnapshot(items, handlers)
	result.Entries = slices.DeleteFunc(result.Entries, func(entry ClassicEntry) bool {
		key := strings.ToLower(entry.Verb)
		return systemVerbs[key] || strings.HasPrefix(key, "contextx")
	})
	return result, nil
}

func classicMigrationSnapshot(items []ClassicVerbInfo, handlers []ClassicShellex) *ClassicScanResult {
	result := &ClassicScanResult{Entries: []ClassicEntry{}, Shellex: handlers}
	for _, item := range items {
		if item.Removed || strings.TrimSpace(item.Command) == "" {
			continue
		}
		display := item.Display
		if display == "" {
			display = item.Verb
			if item.SubVerb != "" {
				display = item.SubVerb
			}
		}
		result.Entries = append(result.Entries, ClassicEntry{
			Root: item.Root, Verb: item.Verb, SubVerb: item.SubVerb, Display: display,
			Command: item.Command, Icon: item.Icon, Extended: item.Extended,
			Scopes: scopeForRoot(item.Root), IsChild: item.SubVerb != "",
			IsContextX: item.IsContextX, ParentDisplay: item.ParentDisplay,
		})
	}
	return result
}

// subKeyHasCommand reports whether the key has a `command` subkey with data.
// The key must have been opened with ENUMERATE_SUB_KEYS; we reopen by name is
// not possible here, so this walks via GetKeys? Simpler: the caller passes the
// path — use the dedicated helper instead.
func subKeyHasCommand(k registry.Key) bool {
	names, err := k.ReadSubKeyNames(-1)
	if err != nil {
		return false
	}
	for _, n := range names {
		if strings.EqualFold(n, "command") {
			return true
		}
	}
	return false
}

func readCommand(verbPath string) string {
	ck, err := registry.OpenKey(registry.CLASSES_ROOT, verbPath+`\command`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer ck.Close()
	v, _, err := ck.GetStringValue("")
	if err != nil || strings.TrimSpace(v) == "" {
		return ""
	}
	return strings.TrimSpace(v)
}

func resolveCLSID(clsid string) (name, dll string) {
	if !strings.HasPrefix(clsid, "{") {
		clsid = "{" + clsid + "}"
	}
	k, err := registry.OpenKey(registry.CLASSES_ROOT, `CLSID\`+clsid, registry.QUERY_VALUE)
	if err == nil {
		name, _, _ = k.GetStringValue("")
		k.Close()
	}
	sk, err := registry.OpenKey(registry.CLASSES_ROOT, `CLSID\`+clsid+`\InprocServer32`, registry.QUERY_VALUE)
	if err == nil {
		dll, _, _ = sk.GetStringValue("")
		sk.Close()
	}
	return name, dll
}

// stripAccelerator removes "&" menu accelerators ("Se&ttings" → "Settings").
func stripAccelerator(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '&' && i+1 < len(s) {
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// --- Migration -------------------------------------------------------------

var errClassicCommandNoExecutable = errors.New("classic command has no executable")

// ParsedCommand splits a classic command line into exe + ContextX template.
type ParsedCommand struct {
	Executable string
	Arguments  string
}

// ParseClassicCommand converts e.g. `"C:\Program Files\7-Zip\7zG.exe" x "%1"`
// into an executable plus our argument template. Placeholders: %1/%L → {file},
// %V/%W → {folder}, %* → {files}, %D → {directory}.
func ParseClassicCommand(cmd string) (*ParsedCommand, error) {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return nil, fmt.Errorf("%w: %w", ErrInvalidInput, errClassicCommandNoExecutable)
	}

	rest := cmd
	var exe string
	if strings.HasPrefix(rest, `"`) {
		end := strings.Index(rest[1:], `"`)
		if end < 0 {
			return nil, fmt.Errorf("%w: unterminated quote in %q", ErrInvalidInput, cmd)
		}
		exe = rest[1 : 1+end]
		rest = strings.TrimSpace(rest[1+end+1:])
	} else {
		// Unquoted path with spaces: extend token by token until it exists.
		tokens := strings.Fields(rest)
		for n := 1; n <= len(tokens); n++ {
			candidate := strings.Join(tokens[:n], " ")
			if _, err := os.Stat(candidate); err == nil {
				exe = candidate
				rest = strings.TrimSpace(strings.Join(tokens[n:], " "))
				break
			}
		}
		if exe == "" {
			if len(tokens) == 0 {
				return nil, fmt.Errorf("%w: no command tokens", ErrInvalidInput)
			}
			exe = tokens[0]
			rest = strings.TrimSpace(strings.Join(tokens[1:], " "))
		}
	}

	if strings.TrimSpace(exe) == "" {
		return nil, fmt.Errorf("%w: %w", ErrInvalidInput, errClassicCommandNoExecutable)
	}

	// ProgramService validates the target when importing it.
	return &ParsedCommand{Executable: exe, Arguments: mapPlaceholders(rest)}, nil
}

// mapPlaceholders converts classic %n placeholders into ContextX templates.
func mapPlaceholders(args string) string {
	if args == "" {
		return ""
	}
	out := args
	// Quoted forms first so the template engine does the quoting.
	for _, pair := range [][2]string{
		{`"%1"`, `{file}`}, {`"%L"`, `{file}`}, {`"%l"`, `{file}`},
		{`"%V"`, `{folder}`}, {`"%v"`, `{folder}`},
		{`"%W"`, `{folder}`}, {`"%w"`, `{folder}`},
		{`"%D"`, `{directory}`}, {`"%d"`, `{directory}`},
		{`"%*"`, `{files}`},
	} {
		out = strings.ReplaceAll(out, pair[0], pair[1])
	}
	for _, ph := range []struct{ from, to string }{
		{"%1", `{file}`}, {"%L", `{file}`}, {"%l", `{file}`},
		{"%V", `{folder}`}, {"%v", `{folder}`},
		{"%W", `{folder}`}, {"%w", `{folder}`},
		{"%D", `{directory}`}, {"%d", `{directory}`},
		{"%*", `{files}`},
	} {
		out = replaceAllPlaceholder(out, ph.from, ph.to)
	}
	return out
}

// replaceAllPlaceholder replaces whole-word occurrences only (a "%1x" token
// is not the placeholder).
func replaceAllPlaceholder(s, from, to string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if strings.HasPrefix(s[i:], from) {
			after := i + len(from)
			if after >= len(s) || !isWordByte(s[after]) {
				b.WriteString(to)
				i = after
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func isWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
