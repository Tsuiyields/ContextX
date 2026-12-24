package services

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/Tsuiyields/contextx/backend/models"
)

// ClassicMigrator runs the user-selected migration: re-reads the referenced
// registry entries live (never trusts stale frontend data), parses commands,
// creates ContextX programs, and exports the updated configuration once.
type ClassicMigrator struct {
	db          *sql.DB
	programs    *ProgramService
	config      *ConfigService
	scanShellex func(clsid, root string) ([]ShellexItem, error)
}

func NewClassicMigrator(db *sql.DB) *ClassicMigrator {
	return &ClassicMigrator{
		db:          db,
		programs:    NewProgramService(db),
		config:      NewConfigService(db),
		scanShellex: ScanShellexItemsForRoot,
	}
}

// MigrationRef identifies one selected classic entry. Kind switches between
// static registry verbs and shellex handler items (proxy-invoked). AsGroup
// keeps the original hierarchy: shellex handlers become ONE group program
// with a native submenu; static SubCommands children group under their parent.
type MigrationRef struct {
	Kind        string   `json:"kind"` // "static" (default) | "shellex"
	Root        string   `json:"root"`
	Verb        string   `json:"verb"`
	SubVerb     string   `json:"subVerb"`
	CLSID       string   `json:"clsid"`
	AsGroup     bool     `json:"asGroup"`
	DisplayName string   `json:"displayName,omitempty"` // handler/parent display for groups
	Verbs       []string `json:"verbs,omitempty"`       // shellex group: selected child verbs
}

// MigrationReport summarises one migration run.
type MigrationReport struct {
	Imported  []string `json:"imported"`
	Duplicate []string `json:"duplicate"`
	Failed    []string `json:"failed"`
}

// migrationUnit is one SLOT-sized unit: a flat item or a whole group.
type migrationUnit struct {
	kind      string // "static" | "static-group" | "shellex-flat" | "shellex-group"
	ref       MigrationRef
	groupRefs []MigrationRef // children of a *-group unit, in selection order
}

// Migrate imports a selection from the bulk picker.
func (m *ClassicMigrator) Migrate(refs []MigrationRef) (*MigrationReport, error) {
	if len(refs) == 0 {
		return nil, fmt.Errorf("%w: no entries selected", ErrInvalidInput)
	}

	// Pre-resolve static entries from a live scan.
	scan, err := ScanClassicMenus()
	if err != nil {
		return nil, fmt.Errorf("scan classic menus: %w", err)
	}
	return m.migrateScannedRefs(refs, scan, NewPackageRegistry(m.db))
}

func (m *ClassicMigrator) migrateScannedRefs(refs []MigrationRef, scan *ClassicScanResult, registry *PackageRegistry) (*MigrationReport, error) {
	staticIndex := make(map[string]ClassicEntry, len(scan.Entries))
	for _, e := range scan.Entries {
		staticIndex[e.Key()] = e
	}

	report := &MigrationReport{Imported: []string{}, Duplicate: []string{}, Failed: []string{}}
	resolved := make([]MigrationRef, 0, len(refs))
	for _, ref := range refs {
		if !strings.EqualFold(ref.Kind, "shellex") && ref.SubVerb == "" {
			if entry, ok := staticIndex[ref.staticKey()]; ok {
				handler, recoverable, err := resolveLegacySevenZip(entry.Root, entry.Verb, entry.Display, entry.Command, scan.Shellex)
				if err != nil {
					report.Failed = append(report.Failed, fmt.Sprintf("%s: %v", entry.Display, err))
					continue
				}
				if recoverable {
					ref = handler
				}
			}
		}
		resolved = append(resolved, ref)
	}
	units := groupMigrationRefs(resolved)
	for _, u := range units {
		switch u.kind {
		case "shellex-group":
			m.migrateShellexGroup(u.ref, report, registry)
		case "shellex-flat":
			m.migrateShellexFlat(u.ref, report, registry)
		case "static-group":
			m.migrateStaticGroup(u.ref, u.groupRefs, staticIndex, report, registry)
		default:
			m.migrateStatic(u.ref, staticIndex, report, registry)
		}
	}

	if _, err := m.config.Export(); err != nil {
		return report, fmt.Errorf("imported %d programs but export failed: %w", len(report.Imported), err)
	}
	return report, nil
}

func (ref MigrationRef) staticKey() string {
	return ClassicEntry{Root: ref.Root, Verb: ref.Verb, SubVerb: ref.SubVerb}.Key()
}

// groupMigrationRefs preserves the first occurrence of each group and the
// original order of its selected children.
func groupMigrationRefs(refs []MigrationRef) []migrationUnit {
	units := make([]migrationUnit, 0, len(refs))
	staticGroupIndex := make(map[string]int)
	shellexGroupIndex := make(map[string]int)
	for _, ref := range refs {
		isShellex := strings.EqualFold(ref.Kind, "shellex")
		switch {
		case isShellex && ref.Verb == "":
			// Older aliases and the real handler can be selected together.
			key := ref.Root + "|" + strings.ToLower(strings.Trim(strings.TrimSpace(ref.CLSID), "{}"))
			if index, ok := shellexGroupIndex[key]; ok {
				group := &units[index].ref
				if len(ref.Verbs) == 0 || len(group.Verbs) == 0 {
					group.Verbs = nil // whole-handler selection takes precedence
				} else {
					group.Verbs = append(slices.Clone(group.Verbs), ref.Verbs...)
				}
			} else {
				shellexGroupIndex[key] = len(units)
				units = append(units, migrationUnit{kind: "shellex-group", ref: ref})
			}
		case isShellex:
			units = append(units, migrationUnit{kind: "shellex-flat", ref: ref})
		case ref.AsGroup && ref.SubVerb != "":
			// Static SubCommands children merge into their parent group.
			key := ref.Root + "|" + ref.Verb
			index, ok := staticGroupIndex[key]
			if !ok {
				index = len(units)
				staticGroupIndex[key] = index
				units = append(units, migrationUnit{kind: "static-group", ref: ref})
			}
			units[index].groupRefs = append(units[index].groupRefs, ref)
		default:
			units = append(units, migrationUnit{kind: "static", ref: ref})
		}
	}

	return units
}

// Old ContextX versions wrote a static verb with an empty EXE for grouped
// 7-Zip entries. Recover that alias only when the real 7-Zip COM handler is
// registered for the same context. Never guess an EXE or invent its arguments.
func resolveLegacySevenZip(root, verb, display, command string, handlers []ClassicShellex) (MigrationRef, bool, error) {
	verb = strings.TrimPrefix(strings.ToLower(verb), "contextx.program.")
	if lastDash := strings.LastIndexByte(verb, '-'); lastDash >= 0 {
		if n, err := strconv.Atoi(verb[lastDash+1:]); err == nil && n >= 2 {
			verb = verb[:lastDash]
		}
	}
	if !isSevenZipAlias(verb) || !isSevenZipAlias(display) {
		return MigrationRef{}, false, nil
	}
	if _, err := ParseClassicCommand(command); !errors.Is(err, errClassicCommandNoExecutable) {
		return MigrationRef{}, false, nil
	}

	want := scopeForRoot(root)
	if want == ([3]bool{}) {
		return MigrationRef{}, true, fmt.Errorf("%w: 此处没有可用的 7-Zip 处理器", ErrInvalidInput)
	}
	var registered [3]bool
	var name string
	for _, handler := range handlers {
		if !strings.EqualFold(handler.CLSID, sevenZipCLSID) || strings.TrimSpace(handler.DLL) == "" {
			continue
		}
		for i, scope := range scopeForRoot(handler.Root) {
			registered[i] = registered[i] || scope
		}
		if name == "" || handler.Root == root {
			name = handler.Name
		}
	}
	for i, required := range want {
		if required && !registered[i] {
			return MigrationRef{}, true, fmt.Errorf("%w: 这个旧菜单没有可执行程序，且当前作用域未注册 7-Zip Shell 扩展", ErrInvalidInput)
		}
	}
	if name == "" {
		name = "7-Zip"
	}
	return MigrationRef{Kind: "shellex", Root: root, CLSID: sevenZipCLSID, DisplayName: name, AsGroup: true}, true, nil
}

func isSevenZipAlias(value string) bool {
	switch strings.NewReplacer(" ", "", "-", "").Replace(strings.ToLower(strings.TrimSpace(value))) {
	case "7z", "7zip", "7zipshellextension":
		return true
	default:
		return false
	}
}

func (m *ClassicMigrator) installMigrated(input models.CreateProgramInput, report *MigrationReport, registry *PackageRegistry) {
	all, err := m.programs.List()
	if err != nil {
		report.Failed = append(report.Failed, fmt.Sprintf("%s: %v", input.Name, err))
		return
	}
	for _, p := range all {
		if p.Name != input.Name || p.Scopes != input.Scopes || p.IsGroup != input.IsGroup ||
			!strings.EqualFold(p.Executable, input.Executable) || p.Arguments != input.Arguments ||
			!slices.Equal(p.Children, input.Children) {
			continue
		}
		if registry != nil && isCustomPackageName(p.PackageName) && verifyRegistered(p.PackageName) != nil {
			if err := registry.SyncProgram(p); err != nil {
				report.Failed = append(report.Failed, fmt.Sprintf("%s: %v", input.Name, err))
			} else {
				report.Imported = append(report.Imported, p.Name)
			}
		} else {
			report.Duplicate = append(report.Duplicate, p.Name)
		}
		return
	}

	// The original remains in the classic menu; do not publish a second
	// visible classic registration when creating its modern copy.
	input.ClassicDisabled = true
	created, err := m.programs.Create(input)
	if err == nil && registry != nil {
		_, err = registry.RegisterProgram(created)
	}
	if err != nil {
		report.Failed = append(report.Failed, fmt.Sprintf("%s: %v", input.Name, err))
		return
	}
	name := created.Name
	if created.IsGroup {
		name = fmt.Sprintf("%s(%d 个子项)", name, len(created.Children))
	}
	report.Imported = append(report.Imported, name)
}

func migrationScopes(root string) models.Scopes {
	scopes := scopeForRoot(root)
	return models.Scopes{File: scopes[0], Directory: scopes[1], Background: scopes[2]}
}

type ClassicMigrationChoice struct {
	Verb    string `json:"verb"`
	Display string `json:"display"`
}

type ClassicMigrationPreview struct {
	Name  string                   `json:"name"`
	Items []ClassicMigrationChoice `json:"items"`
}

func listedClassicVerb(items []ClassicVerbInfo, root, verb string) (string, []ClassicVerbInfo, error) {
	var entries []ClassicVerbInfo
	name := verb
	for _, item := range items {
		if item.Root != root || item.Verb != verb {
			continue
		}
		entries = append(entries, item)
		if item.ParentDisplay != "" {
			name = item.ParentDisplay
		} else if item.SubVerb == "" && item.Display != "" {
			name = item.Display
		}
	}
	if len(entries) == 0 {
		return "", nil, fmt.Errorf("%w: 未找到经典菜单项 %s", ErrInvalidInput, verb)
	}
	return name, entries, nil
}

// PreviewClassicVerb reads the group that will be migrated without saving
// configuration or registering a package.
func (m *ClassicMigrator) PreviewClassicVerb(root, verb string) (*ClassicMigrationPreview, error) {
	items, handlers, err := ListClassicMenuItems()
	if err != nil {
		return nil, err
	}
	name, entries, err := listedClassicVerb(items, root, verb)
	if err != nil {
		return nil, err
	}
	preview := &ClassicMigrationPreview{Name: name, Items: []ClassicMigrationChoice{}}
	for _, item := range entries {
		if item.SubVerb != "" && item.Command != "" {
			preview.Items = append(preview.Items, ClassicMigrationChoice{Verb: item.SubVerb, Display: item.Display})
		}
	}
	if len(preview.Items) != 0 {
		return preview, nil
	}
	entry := entries[0]
	handler, matched, err := resolveLegacySevenZip(entry.Root, entry.Verb, entry.Display, entry.Command, handlers)
	if err != nil {
		return nil, err
	}
	if !matched {
		if entry.Command == "" {
			return nil, fmt.Errorf("%w: 此菜单项没有可迁移的命令", ErrInvalidInput)
		}
		return preview, nil
	}
	children, err := m.enumerateShellex(handler.CLSID, handler.Root)
	if err != nil {
		return nil, err
	}
	for _, child := range children {
		if child.Verb != "" && child.Display != "" {
			preview.Items = append(preview.Items, ClassicMigrationChoice{Verb: child.Verb, Display: child.Display})
		}
	}
	if len(preview.Items) == 0 {
		return nil, fmt.Errorf("%w: 此扩展没有可迁移的子项", ErrInvalidInput)
	}
	return preview, nil
}

// MigrateClassicVerb migrates ONE classic verb from the management listing:
// a leaf becomes an independent program; a SubCommands parent (+children)
// becomes a group program with a native submenu, preserving hierarchy.
// The created program's classic copy is hidden (classic_disabled) so the
// original classic entry stays the only classic presence.
func (m *ClassicMigrator) MigrateClassicVerb(root, verb string, subVerbs []string) (*MigrationReport, error) {
	items, handlers, err := ListClassicMenuItems()
	if err != nil {
		return nil, err
	}
	return m.migrateListedClassicVerb(root, verb, subVerbs, items, handlers, NewPackageRegistry(m.db))
}

func (m *ClassicMigrator) migrateListedClassicVerb(root, verb string, subVerbs []string,
	items []ClassicVerbInfo, handlers []ClassicShellex, registry *PackageRegistry) (*MigrationReport, error) {
	_, entries, err := listedClassicVerb(items, root, verb)
	if err != nil {
		return nil, err
	}
	snapshot := classicMigrationSnapshot(entries, handlers)
	if entries[0].SubVerb == "" {
		entry := entries[0]
		if handler, matched, err := resolveLegacySevenZip(entry.Root, entry.Verb, entry.Display, entry.Command, handlers); matched {
			if err != nil {
				return nil, err
			}
			if subVerbs != nil && len(subVerbs) == 0 {
				return nil, fmt.Errorf("%w: 请至少选择一个子项", ErrInvalidInput)
			}
			handler.Verbs = subVerbs
			return m.migrateScannedRefs([]MigrationRef{handler}, snapshot, registry)
		}
		if len(subVerbs) != 0 {
			return nil, fmt.Errorf("%w: 所选子项已变化，请重新打开迁移窗口", ErrInvalidInput)
		}
		return m.migrateScannedRefs([]MigrationRef{{Root: root, Verb: verb}}, snapshot, registry)
	}

	selected := make(map[string]bool, len(subVerbs))
	for _, id := range subVerbs {
		selected[id] = true
	}
	refs := make([]MigrationRef, 0, len(entries))
	for _, entry := range snapshot.Entries {
		if subVerbs == nil || selected[entry.SubVerb] {
			refs = append(refs, MigrationRef{Root: root, Verb: verb, SubVerb: entry.SubVerb, AsGroup: true})
			delete(selected, entry.SubVerb)
		}
	}
	if len(selected) != 0 {
		return nil, fmt.Errorf("%w: 所选子项已变化，请重新打开迁移窗口", ErrInvalidInput)
	}
	if len(refs) == 0 {
		return nil, fmt.Errorf("%w: 请至少选择一个子项", ErrInvalidInput)
	}
	return m.migrateScannedRefs(refs, snapshot, registry)
}

// MigrateShellexHandler migrates a whole shellex handler: live-enumerates
// its items (MenuEnum) and creates ONE dual-menu group program with a native
// submenu (children are shellex-proxy invoked).
func (m *ClassicMigrator) MigrateShellexHandler(root, clsid, displayName string, verbs []string) (*MigrationReport, error) {
	if verbs != nil && len(verbs) == 0 {
		return nil, fmt.Errorf("%w: 请至少选择一个子项", ErrInvalidInput)
	}
	ref := MigrationRef{Kind: "shellex", Root: root, CLSID: clsid, DisplayName: displayName, Verbs: verbs}
	return m.migrateScannedRefs([]MigrationRef{ref}, &ClassicScanResult{}, NewPackageRegistry(m.db))
}

func (m *ClassicMigrator) migrateStatic(ref MigrationRef, index map[string]ClassicEntry, report *MigrationReport, registry *PackageRegistry) {
	entry, ok := index[ref.staticKey()]
	if !ok {
		report.Failed = append(report.Failed, fmt.Sprintf("%s(未找到)", ref.Verb))
		return
	}

	parsed, err := ParseClassicCommand(entry.Command)
	if err != nil {
		report.Failed = append(report.Failed, fmt.Sprintf("%s: %v", entry.Display, err))
		return
	}

	m.installMigrated(models.CreateProgramInput{
		Name:       entry.Display,
		Executable: parsed.Executable,
		Arguments:  parsed.Arguments,
		IconPath:   cleanIconRef(entry.Icon),
		Scopes:     migrationScopes(ref.Root),
	}, report, registry)
}

// migrateStaticGroup imports static SubCommands children as one group with a
// native submenu: the parent's display name becomes the group name, every
// child keeps its parsed command line (placeholders mapped).
func (m *ClassicMigrator) migrateStaticGroup(ref MigrationRef, refs []MigrationRef,
	staticIndex map[string]ClassicEntry, report *MigrationReport, registry *PackageRegistry) {
	if len(refs) == 0 {
		return
	}
	parentName := ref.Verb
	for _, childRef := range refs {
		if entry, ok := staticIndex[childRef.staticKey()]; ok && entry.ParentDisplay != "" {
			parentName = entry.ParentDisplay
			break
		}
	}

	children := make([]models.ProgramChild, 0, len(refs))
	for _, r := range refs {
		entry, ok := staticIndex[r.staticKey()]
		if !ok {
			report.Failed = append(report.Failed, fmt.Sprintf("%s/%s: 所选子项已变化", parentName, r.SubVerb))
			continue
		}
		child, err := parseClassicGroupChild(entry.Display, entry.Command, entry.Icon)
		if err != nil {
			report.Failed = append(report.Failed, fmt.Sprintf("%s/%s: %v", parentName, entry.Display, err))
			continue
		}
		children = append(children, child)
	}
	if len(children) != 0 {
		m.installMigrated(models.CreateProgramInput{
			Name: parentName, IsGroup: true, Children: children, Scopes: migrationScopes(ref.Root),
		}, report, registry)
	}
}

func parseClassicGroupChild(name, command, icon string) (models.ProgramChild, error) {
	parsed, err := ParseClassicCommand(command)
	if err != nil {
		return models.ProgramChild{}, err
	}
	// Reject an invalid child before creating the group so other valid
	// selections can still migrate rather than rolling back the whole group.
	if err := NewLauncherService().ValidateExecutable(parsed.Executable); err != nil {
		return models.ProgramChild{}, err
	}
	return models.ProgramChild{
		Name: name, Executable: parsed.Executable, Arguments: parsed.Arguments, IconPath: cleanIconRef(icon),
	}, nil
}

// migrateShellexGroup imports a whole handler as ONE group program: the
// handler's own flyout becomes a native submenu; every child stays
// proxy-invoked, so behaviour is preserved.
func (m *ClassicMigrator) migrateShellexGroup(ref MigrationRef, report *MigrationReport, registry *PackageRegistry) {
	clsid := strings.TrimSpace(ref.CLSID)
	if clsid == "" {
		report.Failed = append(report.Failed, "(缺少 CLSID)")
		return
	}
	items, err := m.enumerateShellex(clsid, ref.Root)
	if err != nil {
		report.Failed = append(report.Failed, fmt.Sprintf("%s: 枚举失败 %v", ref.Verb, err))
		return
	}

	name := ref.DisplayName
	if name == "" {
		name = ref.Verb
	}
	if name == "" {
		name = clsid
	}
	selected := make(map[string]bool, len(ref.Verbs))
	for _, v := range ref.Verbs {
		selected[v] = true
	}
	explicitSelection := len(selected) > 0
	children := make([]models.ProgramChild, 0, len(items))
	for _, it := range items {
		if it.Verb == "" || it.Display == "" {
			continue
		}
		if explicitSelection && !selected[it.Verb] {
			continue // partial selection: only the chosen verbs join the group
		}
		children = append(children, models.ProgramChild{
			Name:       it.Display,
			Executable: fmt.Sprintf("shellex://%s?verb=%s", clsid, it.Verb),
		})
		delete(selected, it.Verb)
	}
	if len(selected) != 0 {
		report.Failed = append(report.Failed, fmt.Sprintf("%s: 所选子项已变化，请重新打开迁移窗口", name))
		return
	}
	if len(children) == 0 {
		report.Failed = append(report.Failed, fmt.Sprintf("%s: 没有可迁移的子项", name))
		return
	}

	m.installMigrated(models.CreateProgramInput{
		Name: name, IsGroup: true, Children: children, Scopes: migrationScopes(ref.Root),
	}, report, registry)
}

// migrateShellexFlat imports one shellex item as an independent row.
func (m *ClassicMigrator) migrateShellexFlat(ref MigrationRef, report *MigrationReport, registry *PackageRegistry) {
	clsid := strings.TrimSpace(ref.CLSID)
	if clsid == "" || ref.Verb == "" {
		report.Failed = append(report.Failed, fmt.Sprintf("%s(缺少 CLSID 或 verb)", ref.Verb))
		return
	}

	items, err := m.enumerateShellex(clsid, ref.Root)
	if err != nil {
		report.Failed = append(report.Failed, fmt.Sprintf("%s: 枚举失败 %v", ref.Verb, err))
		return
	}

	var display string
	for _, it := range items {
		if it.Verb == ref.Verb && it.Display != "" {
			display = it.Display
			break
		}
	}
	if display == "" {
		report.Failed = append(report.Failed, fmt.Sprintf("%s: 原处理器不再提供此菜单项", ref.Verb))
		return
	}

	m.installMigrated(models.CreateProgramInput{
		Name: display, Executable: fmt.Sprintf("shellex://%s?verb=%s", clsid, ref.Verb),
		Scopes: migrationScopes(ref.Root),
	}, report, registry)
}

func (m *ClassicMigrator) enumerateShellex(clsid, root string) ([]ShellexItem, error) {
	if m.scanShellex != nil {
		return m.scanShellex(clsid, root)
	}
	return ScanShellexItemsForRoot(clsid, root)
}

// cleanIconRef keeps plain "path,index" refs; indirect strings (@dll,-res)
// are not directly extractable and become empty (text-only menu item).
func cleanIconRef(icon string) string {
	icon = strings.TrimSpace(icon)
	if strings.HasPrefix(icon, "@") {
		return ""
	}
	return icon
}
