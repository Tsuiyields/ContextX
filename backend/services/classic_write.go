package services

import (
	"fmt"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Write operations for the classic menu. Everything lands in
// HKCU\Software\Classes — no elevation, and Explorer picks the changes up
// after SHChangeNotify.

var shell32DLL = windows.NewLazySystemDLL("shell32.dll")
var procSHChangeNotify = shell32DLL.NewProc("SHChangeNotify")

const shcneAssocChanged = 0x08000000
const shcnfIDList = 0x0000

// notifyShellChanged tells Explorer the context menu namespace changed.
func notifyShellChanged() {
	procSHChangeNotify.Call(shcneAssocChanged, shcnfIDList, 0, 0)
}

// DeleteClassicVerbSystem is retained for existing bindings; system menus cannot be deleted.
func DeleteClassicVerbSystem(root, verb string) error {
	return fmt.Errorf("%w: 系统或其他软件的菜单项只能停用", ErrInvalidInput)
}

var validRoots = map[string]string{
	`*`:                    `*\shell`,
	`AllFilesystemObjects`: `AllFilesystemObjects\shell`,
	`Directory`:            `Directory\shell`,
	`Directory\Background`: `Directory\Background\shell`,
}

// AddClassicVerb creates a classic static verb in the user's classes.
func AddClassicVerb(root, verb, display, command, icon string) error {
	shellPath, ok := validRoots[root]
	if !ok {
		return fmt.Errorf("%w: 未知的适用位置 %q", ErrInvalidInput, root)
	}
	if strings.TrimSpace(display) == "" {
		return fmt.Errorf("%w: 菜单名称不能为空", ErrInvalidInput)
	}
	if strings.TrimSpace(command) == "" {
		return fmt.Errorf("%w: 命令不能为空", ErrInvalidInput)
	}
	verb = strings.TrimSpace(verb)
	if verb == "" {
		verb = deriveVerbKey(display)
	}
	verb = strings.NewReplacer("\\", "", "/", "", " ", "").Replace(verb)
	if verb == "" {
		return fmt.Errorf("%w: 无法从名称派生有效的键名", ErrInvalidInput)
	}

	userShell := `Software\Classes\` + shellPath
	if merged, err := registry.OpenKey(registry.CLASSES_ROOT, shellPath+`\`+verb, registry.QUERY_VALUE); err == nil {
		merged.Close()
		return fmt.Errorf("%w: 同名菜单项已存在(%s)", ErrInvalidInput, verb)
	} else if err != registry.ErrNotExist {
		return err
	}
	if !validVerbName(verb) {
		return ErrInvalidInput
	}
	if keyExistsHKCU(shellPath + `\` + verb) {
		return fmt.Errorf("%w: 同名菜单项已存在(%s)", ErrInvalidInput, verb)
	}

	verbKey, existed, err := registry.CreateKey(registry.CURRENT_USER,
		userShell+`\`+verb, registry.SET_VALUE|registry.CREATE_SUB_KEY)
	if err != nil {
		return fmt.Errorf("create verb key: %w", err)
	}
	defer verbKey.Close()
	if existed {
		return fmt.Errorf("%w: menu already exists", ErrInvalidInput)
	}
	if err := verbKey.SetStringValue(classicOwnerValue, "manual"); err != nil {
		return err
	}

	if err := verbKey.SetStringValue("MUIVerb", display); err != nil {
		return fmt.Errorf("write MUIVerb: %w", err)
	}
	if strings.TrimSpace(icon) != "" {
		if err := verbKey.SetStringValue("Icon", icon); err != nil {
			return fmt.Errorf("write Icon: %w", err)
		}
	}
	cmdKey, _, err := registry.CreateKey(registry.CURRENT_USER,
		userShell+`\`+verb+`\command`, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("create command key: %w", err)
	}
	defer cmdKey.Close()
	if err := cmdKey.SetStringValue("", command); err != nil {
		return fmt.Errorf("write command: %w", err)
	}

	notifyShellChanged()
	return nil
}

// SetClassicVerbDisabled toggles LegacyDisable on the HKCU copy of the verb
// (对系统项,以 HKCU 副本遮蔽原键 = 从菜单隐藏;原键保持不动).
func SetClassicVerbDisabled(root, verb string, disabled bool) error {
	shellPath, ok := validRoots[root]
	if !ok {
		return fmt.Errorf("%w: 未知的适用位置 %q", ErrInvalidInput, root)
	}
	if !validVerbName(verb) {
		return ErrInvalidInput
	}
	userVerb := `Software\Classes\` + shellPath + `\` + verb
	verbKey, _, err := registry.CreateKey(registry.CURRENT_USER, userVerb, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("open verb key: %w", err)
	}
	defer verbKey.Close()
	if disabled {
		if err := verbKey.SetStringValue("LegacyDisable", ""); err != nil {
			return fmt.Errorf("write LegacyDisable: %w", err)
		}
	} else {
		if err := verbKey.DeleteValue("LegacyDisable"); err != nil && err != registry.ErrNotExist {
			return fmt.Errorf("delete LegacyDisable: %w", err)
		}
	}
	notifyShellChanged()
	return nil
}

// DeleteClassicVerbFromHKCU removes a user-created verb entirely (系统项不可删,
// 只能通过启停隐藏).
func DeleteClassicVerbFromHKCU(root, verb string) error {
	shellPath, ok := validRoots[root]
	if !ok {
		return fmt.Errorf("%w: 未知的适用位置 %q", ErrInvalidInput, root)
	}
	if !validVerbName(verb) {
		return ErrInvalidInput
	}
	userVerb := `Software\Classes\` + shellPath + `\` + verb
	if owner, err := classicOwner(userVerb); err != nil || owner != "manual" {
		return fmt.Errorf("%w: 该项属于系统/其他软件,只能停用,不能删除", ErrInvalidInput)
	}
	if err := deleteRegistryTree(registry.CURRENT_USER, userVerb); err != nil {
		return fmt.Errorf("delete verb: %w", err)
	}
	notifyShellChanged()
	return nil
}

// notifyShellChanged tells Explorer the context menu namespace changed (the
// heavy ASSOCCHANGED refresh; reliable for verb additions/removals).
var _ = time.Now

func deleteRegistryTree(root registry.Key, path string) error {
	k, err := registry.OpenKey(root, path, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		if err == registry.ErrNotExist {
			return nil
		}
		return err
	}
	subs, err := k.ReadSubKeyNames(-1)
	k.Close()
	if err != nil {
		return err
	}
	for _, s := range subs {
		if err := deleteRegistryTree(root, path+`\`+s); err != nil {
			return err
		}
	}
	return registry.DeleteKey(root, path)
}

func deriveVerbKey(display string) string {
	base := strings.ToLower(strings.TrimSpace(display))
	var b strings.Builder
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ', r == '-', r == '_', r == '.':
			b.WriteRune('-')
		}
	}
	key := strings.Trim(b.String(), "-")
	if key == "" {
		key = "menu"
	}
	// 保证 HKCU 命名空间内唯一
	prefix := `Software\Classes\` + validRoots[`*`]
	if _, err := registry.OpenKey(registry.CURRENT_USER, prefix+`\`+key, registry.QUERY_VALUE); err != nil {
		return key
	}
	for n := 2; n < 100; n++ {
		candidate := fmt.Sprintf("%s-%d", key, n)
		if _, err := registry.OpenKey(registry.CURRENT_USER, prefix+`\`+candidate, registry.QUERY_VALUE); err != nil {
			return candidate
		}
	}
	return fmt.Sprintf("%s-%d", key, time.Now().Unix())
}
