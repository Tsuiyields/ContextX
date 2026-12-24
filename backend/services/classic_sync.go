package services

import (
	"errors"
	"fmt"
	"strings"

	"golang.org/x/sys/windows/registry"

	"github.com/Tsuiyields/contextx/backend/models"
)

// Dual-menu registration: every program owns BOTH a dynamic package (new
// menu) and a classic static verb (classic menu), kept in sync. The classic
// verb key name is the program id (unique per program); the same key is
// created under each root the program's scopes cover.

var classicScopeRoots = []struct {
	scope string
	root  string // registry path under Classes
}{
	{"file", `*\shell`},
	{"directory", `Directory\shell`},
	{"background", `Directory\Background\shell`},
}

func userShellPathFor(rootPath string) string {
	return `Software\Classes\` + rootPath
}

// mapTemplateToClassic converts our {placeholder} template into classic
// command placeholders: %1 = file, %V = folder, %W = working dir, %* = all.
func mapTemplateToClassic(args string) string {
	pairs := [][2]string{
		{"{file}", `"%1"`}, {"{files}", "%*"}, {"{selection}", "%*"},
		{"{folder}", `"%V"`}, {"{directory}", `"%W"`}, {"{filename}", `"%n"`},
	}
	for _, pair := range pairs {
		args = strings.ReplaceAll(args, `"`+pair[0]+`"`, pair[1])
		args = strings.ReplaceAll(args, pair[0], pair[1])
	}
	return args
}

// classicCommand builds the classic registry command value.
func classicCommand(executable, argsTemplate string) string {
	exe := strings.TrimSpace(executable)
	if !strings.HasPrefix(exe, `"`) {
		exe = `"` + exe + `"`
	}
	args := mapTemplateToClassic(strings.TrimSpace(argsTemplate))
	if args == "" {
		args = `"%1"`
	}
	return exe + " " + args
}

const classicOwnerValue = "ContextX.Owner"

const managedVerbPrefix = "ContextX.Program."

func managedVerb(id string) string { return managedVerbPrefix + id }

func isContextXClassicVerb(verb, owner string) bool {
	return owner == "manual" || (owner == verb &&
		strings.HasPrefix(owner, managedVerbPrefix) && validVerbName(strings.TrimPrefix(owner, managedVerbPrefix)))
}

func validVerbName(name string) bool {
	return name != "" && strings.TrimSpace(name) == name && !strings.ContainsAny(name, "\\/\x00")
}

func classicOwner(path string) (string, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer key.Close()
	owner, _, err := key.GetStringValue(classicOwnerValue)
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	return owner, err
}

func removeOwnedVerb(path, owner string) error {
	actual, err := classicOwner(path)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if actual != owner {
		return nil
	}
	return deleteRegistryTree(registry.CURRENT_USER, path)
}

// WriteClassicVerbsFor syncs static executable verbs only. Legacy unmarked
// keys are intentionally not adopted or removed: HKCU is shared with other apps.
func WriteClassicVerbsFor(p *models.Program) error {
	verb := managedVerb(p.ID)
	if !validVerbName(verb) {
		return ErrInvalidInput
	}
	defer notifyShellChanged()
	for _, sr := range classicScopeRoots {
		covered := !p.IsGroup && !strings.HasPrefix(p.Executable, "shellex://") &&
			(sr.scope == "file" && p.Scopes.File || sr.scope == "directory" && p.Scopes.Directory ||
				sr.scope == "background" && p.Scopes.Background)
		path := userShellPathFor(sr.root) + `\` + verb
		if !covered {
			if err := removeOwnedVerb(path, verb); err != nil {
				return err
			}
			continue
		}
		args := p.Arguments
		if strings.TrimSpace(args) == "" && sr.scope == "background" {
			args = "{folder}"
		}
		if err := writeManagedVerb(path, verb, p, classicCommand(p.Executable, args)); err != nil {
			return fmt.Errorf("sync classic verb under %s: %w", sr.root, err)
		}
	}
	return nil
}

func writeManagedVerb(path, owner string, p *models.Program, command string) error {
	// Avoid shadowing an identically named HKLM registration.
	if key, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE); err == nil {
		key.Close()
		return fmt.Errorf("verb belongs to another application: %s", path)
	} else if !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	key, existed, err := registry.CreateKey(registry.CURRENT_USER, path, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if existed {
		actual, _, err := key.GetStringValue(classicOwnerValue)
		if err != nil || actual != owner {
			return fmt.Errorf("verb belongs to another application: %s", path)
		}
	} else if err := key.SetStringValue(classicOwnerValue, owner); err != nil {
		return err
	}

	if err := key.SetStringValue("MUIVerb", p.Name); err != nil {
		return err
	}
	if err := setOptionalVerbValue(key, "Icon", p.IconPath, p.IconPath != ""); err != nil {
		return err
	}
	if err := setOptionalVerbValue(key, "LegacyDisable", "", p.ClassicDisabled || wasRemoved(key, classicRemovedValue)); err != nil {
		return err
	}
	cmd, _, err := registry.CreateKey(registry.CURRENT_USER, path+`\command`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer cmd.Close()
	return cmd.SetStringValue("", command)
}

func setOptionalVerbValue(key registry.Key, name, value string, present bool) error {
	if present {
		return key.SetStringValue(name, value)
	}
	err := key.DeleteValue(name)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	return err
}

func RemoveClassicVerbsFor(p *models.Program) error {
	verb := managedVerb(p.ID)
	if !validVerbName(verb) {
		return ErrInvalidInput
	}
	defer notifyShellChanged()
	var err error
	for _, sr := range classicScopeRoots {
		err = errors.Join(err, removeOwnedVerb(userShellPathFor(sr.root)+`\`+verb, verb))
	}
	return err
}

func readRemovedProgram(p *models.Program) (RemovedProgram, error) {
	snapshot := RemovedProgram{Program: *p, ClassicRemovals: make(map[string]uint32)}
	verb := managedVerb(p.ID)
	if !validVerbName(verb) {
		return snapshot, ErrInvalidInput
	}
	for _, sr := range classicScopeRoots {
		key, err := registry.OpenKey(registry.CURRENT_USER, userShellPathFor(sr.root)+`\`+verb, registry.QUERY_VALUE)
		if errors.Is(err, registry.ErrNotExist) {
			continue
		}
		if err != nil {
			return snapshot, err
		}
		state, _, err := key.GetIntegerValue(classicRemovedValue)
		key.Close()
		if err == nil && (state == 1 || state == 2) {
			snapshot.ClassicRemovals[sr.scope] = uint32(state)
		}
	}
	return snapshot, nil
}

func (snapshot RemovedProgram) WriteClassicVerbs() error {
	p := &snapshot.Program
	if err := WriteClassicVerbsFor(p); err != nil {
		return err
	}
	defer notifyShellChanged()
	for _, sr := range classicScopeRoots {
		state, removed := snapshot.ClassicRemovals[sr.scope]
		if !removed {
			continue
		}
		key, err := registry.OpenKey(registry.CURRENT_USER, userShellPathFor(sr.root)+`\`+p.ClassicVerb, registry.SET_VALUE)
		if err != nil {
			return err
		}
		err = key.SetDWordValue(classicRemovedValue, state)
		if err == nil {
			err = key.SetStringValue("LegacyDisable", "")
		}
		key.Close()
		if err != nil {
			return err
		}
	}
	return nil
}
