package main

import (
	"database/sql"
	"errors"
	"fmt"
	"os/exec"
	"sync"

	"github.com/Tsuiyields/contextx/backend/models"
	"github.com/Tsuiyields/contextx/backend/services"
)

// App is the Wails-facing service facade. Every method the Vue frontend
// calls goes through here; heavy lifting lives in backend/services.
type App struct {
	menuMu   sync.Mutex
	db       *sql.DB
	programs *services.ProgramService
	config   *services.ConfigService
	slots    *services.SlotService
	launcher *services.LauncherService
	backups  *services.BackupService
	migrator *services.ClassicMigrator
	packages *services.PackageRegistry
	removed  *services.RemovedMenuStore
}

func NewApp() (*App, error) {
	db, err := openDatabase()
	if err != nil {
		return nil, err
	}
	removed := services.NewRemovedMenuStore(db)
	if err := removed.ImportLegacyClassicRemovals(); err != nil {
		return nil, err
	}
	if err := removed.PurgeExpired(); err != nil {
		return nil, err
	}
	return &App{
		db:       db,
		programs: services.NewProgramService(db),
		config:   services.NewConfigService(db),
		slots:    services.NewSlotService(db),
		launcher: services.NewLauncherService(),
		backups:  services.NewBackupService(db),
		migrator: services.NewClassicMigrator(db),
		packages: services.NewPackageRegistry(db),
		removed:  removed,
	}, nil
}

// StatusInfo is the dashboard header payload.
type StatusInfo struct {
	DBPath         string `json:"dbPath"`
	ConfigPath     string `json:"configPath"`
	Revision       int64  `json:"revision"`
	AllocatedSlots []int  `json:"allocatedSlots"`
	MaxSlots       int    `json:"maxSlots"`
	ProgramCount   int    `json:"programCount"`
}

// CreateResult carries the created program plus its dynamic-package
// registration outcome. Registered=false with a RegistrationError means the
// package still needs registering (retry saves the user the wait).
type CreateResult struct {
	Program           models.Program `json:"program"`
	Registered        bool           `json:"registered"`
	PackageName       string         `json:"packageName"`
	RegistrationError string         `json:"registrationError,omitempty"`
}

func (a *App) ListPrograms() ([]*models.Program, error) {
	return a.programs.List()
}

func (a *App) GetProgram(id string) (*models.Program, error) {
	return a.programs.Get(id)
}

func (a *App) CreateProgram(input models.CreateProgramInput) (*CreateResult, error) {
	a.menuMu.Lock()
	defer a.menuMu.Unlock()
	created, err := a.programs.Create(input)
	return a.syncSavedProgram(created, err)
}

func (a *App) UpdateProgram(id string, input models.UpdateProgramInput) (*CreateResult, error) {
	a.menuMu.Lock()
	defer a.menuMu.Unlock()
	updated, err := a.programs.Update(id, input)
	return a.syncSavedProgram(updated, err)
}

func (a *App) syncSavedProgram(p *models.Program, classicErr error) (*CreateResult, error) {
	if p == nil {
		return nil, classicErr
	}
	res := &CreateResult{Program: *p, PackageName: p.PackageName}
	if _, err := a.config.Export(); err != nil {
		res.RegistrationError = errors.Join(classicErr, fmt.Errorf("配置已保存，但未能发布到资源管理器: %w", err)).Error()
		return res, nil
	}
	if p.CLSID == "" {
		if classicErr != nil {
			res.RegistrationError = classicErr.Error()
		}
		return res, nil
	}
	err := a.packages.SyncProgram(p)
	res.Program = *p
	res.Registered = err == nil
	if syncErr := errors.Join(classicErr, err); syncErr != nil {
		res.RegistrationError = syncErr.Error()
	}
	return res, nil
}

// OpenAppExtensionsSettings jumps to Settings → 个性化 → 上下文菜单, where
// the per-package "show in main context menu" toggles live.
func (a *App) OpenAppExtensionsSettings() error {
	return exec.Command("explorer.exe", "ms-settings:personalization-contextmenu").Start()
}

// OpenDeveloperSettings opens Windows Settings without changing system policy.
func (a *App) OpenDeveloperSettings() error {
	return exec.Command("explorer.exe", "ms-settings:developers").Start()
}

func (a *App) GetDeveloperModeStatus() (bool, error) {
	return services.DeveloperModeEnabled()
}

// GetExtensionPreferences lists every recorded per-package toggle.
func (a *App) GetExtensionPreferences() ([]services.ExtensionPreference, error) {
	return services.ListExtensionPreferences()
}

// ScanContextMenuExtensionItems enumerates EVERY package extending the
// Windows 11 context menu (Windows built-ins included) with its toggle
// state. Slow (~30s); results are cached briefly.
func (a *App) ScanContextMenuExtensionItems() ([]services.ContextMenuExtensionItem, error) {
	return services.ScanContextMenuExtensionItems()
}

// ListClassicMenuItems returns every classic-menu static verb + shellex
// handler (the shift+right-click "show more options" content).
func (a *App) ListClassicMenuItems() ([]services.ClassicVerbInfo, []services.ClassicShellex, error) {
	a.menuMu.Lock()
	defer a.menuMu.Unlock()
	return services.ListClassicMenuItems()
}

// AddClassicVerb creates a classic menu item in the user's classes.
func (a *App) AddClassicVerb(root, verb, display, command, icon string) error {
	return services.AddClassicVerb(root, verb, display, command, icon)
}

// SetClassicVerbDisabled hides / restores a classic verb (LegacyDisable on
// the HKCU copy — system-owned keys are shadowed, never touched).
func (a *App) SetClassicVerbDisabled(root, verb string, disabled bool) error {
	return services.SetClassicVerbDisabled(root, verb, disabled)
}

// DeleteClassicVerb removes a user-created classic verb.
func (a *App) DeleteClassicVerb(root, verb string) error {
	return services.DeleteClassicVerbFromHKCU(root, verb)
}

// SetClassicVerbRemoved removes or restores an entry for the current user.
func (a *App) SetClassicVerbRemoved(root, verb, subVerb string, removed bool) error {
	a.menuMu.Lock()
	defer a.menuMu.Unlock()
	if removed {
		return a.removed.RemoveClassicVerb(root, verb, subVerb)
	}
	return a.removed.Restore(services.ClassicVerbRemovalID(root, verb, subVerb), a.restoreRemovedProgram)
}

// SetClassicShellexRemoved removes or restores a handler in classic menus.
func (a *App) SetClassicShellexRemoved(clsid string, removed bool) error {
	a.menuMu.Lock()
	defer a.menuMu.Unlock()
	if removed {
		return a.removed.RemoveClassicShellex(clsid)
	}
	return a.removed.Restore(services.ClassicShellexRemovalID(clsid), a.restoreRemovedProgram)
}

// DeleteClassicVerbSystem is retained for compatibility; system verbs cannot be deleted.
func (a *App) DeleteClassicVerbSystem(root, verb string) error {
	return services.DeleteClassicVerbSystem(root, verb)
}

// SetShellexBlocked blocks / unblocks a COM context-menu handler for the
// current user.
func (a *App) SetShellexBlocked(clsid string, blocked bool) error {
	return services.SetShellexBlocked(clsid, blocked)
}

// DeleteShellexHandler is retained for compatibility; external handlers can only be blocked.
func (a *App) DeleteShellexHandler(root, handler string) error {
	return services.DeleteShellexHandler(root, handler)
}

// MigrateShellexHandler migrates a whole shellex handler: live-enumerates
// its items and creates ONE dual-menu group program with a native submenu
// (children are shellex-proxy invoked).
func (a *App) MigrateShellexHandler(root, clsid, displayName string, verbs []string) (*services.MigrationReport, error) {
	a.menuMu.Lock()
	defer a.menuMu.Unlock()
	return services.NewClassicMigrator(a.db).MigrateShellexHandler(root, clsid, displayName, verbs)
}

// UninstallContextMenuPackage can remove only a ContextX-owned package.
func (a *App) UninstallContextMenuPackage(family string) error {
	return services.UninstallContextMenuPackage(family)
}

// MigrateClassicVerb migrates one classic menu item (+ its subcommands as a
// native-submenu group) into a dual-menu program.
func (a *App) MigrateClassicVerb(root, verb string, subVerbs []string) (*services.MigrationReport, error) {
	a.menuMu.Lock()
	defer a.menuMu.Unlock()
	return services.NewClassicMigrator(a.db).MigrateClassicVerb(root, verb, subVerbs)
}

// PreviewClassicVerbMigration lists the children before the user confirms.
func (a *App) PreviewClassicVerbMigration(root, verb string) (*services.ClassicMigrationPreview, error) {
	return a.migrator.PreviewClassicVerb(root, verb)
}

// SetExtensionPreference flips one package's "show in main context menu"
// toggle. Registered dynamically by the registry module; no UI automation.
func (a *App) SetExtensionPreference(packageFamilyName string, enabled bool) error {
	return services.SetExtensionPreference(packageFamilyName, enabled)
}

// GetExtensionsSubmenu reports the master app-extensions flyout state.
// Second value is false when nothing has been recorded yet.
func (a *App) GetExtensionsSubmenu() (bool, bool, error) {
	return services.GetExtensionsSubmenu()
}

func (a *App) SetExtensionsSubmenu(enabled bool) error {
	return services.SetExtensionsSubmenu(enabled)
}

// RepairExtensionPreferences re-applies Enabled=1 for every registered
// ContextX package that lacks a recorded toggle (e.g. registered by older
// builds before this existed). Returns the families it fixed.
func (a *App) RepairExtensionPreferences() ([]string, error) {
	fixed := []string{}
	all, err := a.programs.List()
	if err != nil {
		return fixed, err
	}
	for _, p := range all {
		if p.PackageName == "" {
			continue
		}
		family, err := services.ResolvePackageFamily(p.PackageName)
		if err != nil {
			continue // not registered (or unregistered) — skip
		}
		if _, recorded, err := services.GetExtensionPreference(family); err == nil && !recorded {
			if err := services.SetExtensionPreference(family, true); err == nil {
				fixed = append(fixed, family)
			}
		}
	}
	return fixed, nil
}

// MigrateToDynamicPackages moves legacy slot-bound programs onto
// per-program dynamic packages (named after the program) and presets their
// main-menu toggle. One UAC per legacy program.
func (a *App) MigrateToDynamicPackages() (*services.DynamicMigrationReport, error) {
	a.menuMu.Lock()
	defer a.menuMu.Unlock()
	mig := services.NewDynamicMigration(a.db)
	report, err := mig.Run()
	if err != nil {
		return report, err
	}
	if _, err := a.config.Export(); err != nil {
		return report, fmt.Errorf("migrated but export failed: %w", err)
	}
	return report, nil
}

// RetireLegacySlotPackages removes the pre-registered ContextX.Menu1..8
// packages after migration. Per-user; no elevation.
func (a *App) RetireLegacySlotPackages() ([]string, error) {
	a.menuMu.Lock()
	defer a.menuMu.Unlock()
	removed, err := services.RetireLegacySlotPackages(a.programs)
	if err != nil {
		return removed, err
	}
	if _, err := a.config.Export(); err != nil {
		return removed, fmt.Errorf("retired but export failed: %w", err)
	}
	return removed, nil
}

// RefreshExtensionDLL pushes the current ContextMenu.dll layout into every
// registered package directory (slot packages + custom packages) so a DLL
// fix reaches menus without re-registering. Needs elevation (Program Files).
func (a *App) RefreshExtensionDLL() (string, error) {
	a.menuMu.Lock()
	defer a.menuMu.Unlock()
	count, err := services.RefreshAllPackageDLLs()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("已刷新 %d 个包目录的 DLL", count), nil
}

func (a *App) DeleteProgram(id string) error {
	a.menuMu.Lock()
	defer a.menuMu.Unlock()
	p, err := a.programs.Get(id)
	if err != nil {
		return err
	}
	unregistered := false
	if err := a.programs.Trash(p, func() error {
		if err := a.packages.Unregister(p.PackageName); err != nil {
			return fmt.Errorf("移除包失败，配置已保留，可重试: %w", err)
		}
		unregistered = p.CLSID != ""
		return nil
	}); err != nil {
		if unregistered {
			err = errors.Join(err, a.packages.SyncProgram(p))
		}
		return err
	}
	if _, err := a.config.Export(); err != nil {
		return fmt.Errorf("菜单项已移除，但未能发布到资源管理器: %w", err)
	}
	return nil
}

func (a *App) ListRemovedMenuItems() ([]services.RemovedMenuItem, error) {
	a.menuMu.Lock()
	defer a.menuMu.Unlock()
	return a.removed.List()
}

func (a *App) GetRemovedMenuRetention() (services.RemovedMenuRetention, error) {
	return a.removed.Retention()
}

func (a *App) SetRemovedMenuRetention(retention services.RemovedMenuRetention) error {
	a.menuMu.Lock()
	defer a.menuMu.Unlock()
	return a.removed.SetRetention(retention)
}

func (a *App) GetUIStyle() (string, error) {
	var style string
	err := a.db.QueryRow(`SELECT value FROM context_settings WHERE key = 'ui_style'`).Scan(&style)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if style == "graphite" {
		return style, nil
	}
	return "blue", nil
}

func (a *App) SetUIStyle(style string) error {
	if style != "blue" && style != "graphite" {
		return fmt.Errorf("%w: 未知的界面配色", services.ErrInvalidInput)
	}
	_, err := a.db.Exec(`INSERT INTO context_settings (key, value) VALUES ('ui_style', ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, style)
	return err
}

func (a *App) RestoreRemovedMenuItem(id string) error {
	a.menuMu.Lock()
	defer a.menuMu.Unlock()
	return a.removed.Restore(id, a.restoreRemovedProgram)
}

func (a *App) ForgetRemovedMenuItem(id string) error {
	a.menuMu.Lock()
	defer a.menuMu.Unlock()
	return a.removed.Forget(id)
}

func (a *App) restoreRemovedProgram(snapshot services.RemovedProgram) error {
	p := &snapshot.Program
	existing, err := a.programs.Get(p.ID)
	switch {
	case err == nil:
		if existing.CLSID == "" || existing.CLSID != p.CLSID {
			return fmt.Errorf("当前已有同标识的菜单项，未覆盖：%s", existing.Name)
		}
		// A configuration backup may already have restored the same program.
		// Do not overwrite its settings with the older snapshot.
		return errors.Join(a.exportMenuConfig(), a.packages.SyncProgram(existing))
	case !errors.Is(err, services.ErrNotFound):
		return err
	}
	if err := a.programs.ReinsertRemovedProgram(p); err != nil {
		return err
	}
	err = snapshot.WriteClassicVerbs()
	if err == nil {
		err = a.exportMenuConfig()
	}
	if err == nil {
		err = a.packages.SyncProgram(p)
	}
	if err != nil {
		rollbackErr := errors.Join(a.packages.Unregister(p.PackageName), a.programs.Delete(p.ID), a.exportMenuConfig())
		return errors.Join(err, rollbackErr)
	}
	return nil
}

func (a *App) exportMenuConfig() error {
	_, err := a.config.Export()
	return err
}

func (a *App) ToggleProgram(id string, enabled bool) (*models.Program, error) {
	a.menuMu.Lock()
	defer a.menuMu.Unlock()
	updated, err := a.programs.Toggle(id, enabled)
	if updated == nil {
		return nil, err
	}
	_, exportErr := a.config.Export()
	return updated, errors.Join(err, exportErr)
}

func (a *App) ReorderPrograms(ids []string) error {
	a.menuMu.Lock()
	defer a.menuMu.Unlock()
	if err := a.programs.Reorder(ids); err != nil {
		return err
	}
	if _, err := a.config.Export(); err != nil {
		return fmt.Errorf("reordered but export failed: %w", err)
	}
	return nil
}

func (a *App) ExportConfig() (string, error) {
	return a.config.Export()
}

// ValidateExecutable powers the editor's path field feedback.
func (a *App) ValidateExecutable(path string) error {
	return a.launcher.ValidateExecutable(path)
}

// TestLaunch starts the configured program with sample arguments so the user
// can verify a program entry before saving it.
func (a *App) TestLaunch(input services.LaunchInput) error {
	return a.launcher.TestLaunch(input)
}

// ExtractIcon renders the icon of an exe/dll/ico as a base64 PNG data URL.
func (a *App) ExtractIcon(path string) (string, error) {
	return services.ExtractIconData(path)
}

// BrowseExecutable opens the system file dialog filtered to exe/dll/ico/bat/cmd.
// Returns "" when cancelled.
func (a *App) BrowseExecutable() (string, error) {
	path, err := services.BrowseForFile("选择程序", "程序|*.exe;*.bat;*.cmd|所有文件|*.*||", "exe")
	if err != nil {
		return "", err
	}
	return path, nil
}

// BrowseIconFile opens the system file dialog filtered to icon-bearing files.
func (a *App) BrowseIconFile() (string, error) {
	path, err := services.BrowseForFile("选择图标", "图标资源|*.ico;*.exe;*.dll|所有文件|*.*||", "ico")
	if err != nil {
		return "", err
	}
	return path, nil
}

// ExtractIconSet returns up to 16 icons embedded in a file as data URLs so
// the user can pick one; index N maps to "path,N" icon reference.
func (a *App) ExtractIconSet(path string) ([]string, error) {
	return services.ExtractIconsFromPE(path)
}

// CreateBackup archives the current config and a database snapshot.
func (a *App) CreateBackup() (string, error) {
	a.menuMu.Lock()
	defer a.menuMu.Unlock()
	return a.backups.Create()
}

func (a *App) ListBackups() ([]services.BackupInfo, error) {
	return a.backups.ListBackups()
}

// RestoreBackup imports the program list from a backup archive.
func (a *App) RestoreBackup(path string) (int, error) {
	a.menuMu.Lock()
	defer a.menuMu.Unlock()
	before, err := a.programs.List()
	if err != nil {
		return 0, err
	}
	count, err := a.backups.Restore(path)
	if err != nil {
		return count, err
	}
	after, err := a.programs.List()
	if err != nil {
		return count, err
	}
	keep := make(map[string]bool, len(after))
	for _, p := range after {
		keep[p.PackageName] = true
		err = errors.Join(err, services.WriteClassicVerbsFor(p))
		if p.CLSID != "" {
			err = errors.Join(err, a.packages.SyncProgram(p))
		}
	}
	restored := make(map[string]bool, len(after))
	for _, p := range after {
		restored[p.ID] = true
	}
	for _, p := range before {
		if !restored[p.ID] {
			err = errors.Join(err, services.RemoveClassicVerbsFor(p))
		}
		if !keep[p.PackageName] {
			err = errors.Join(err, a.packages.Unregister(p.PackageName))
		}
	}
	if err != nil {
		return count, fmt.Errorf("已恢复 %d 个程序，但部分菜单注册未同步: %w", count, err)
	}
	return count, nil
}

// ScanClassicMenus enumerates legacy (shift+right-click) static verbs and
// shellex handlers for the migration preview.
func (a *App) ScanClassicMenus() (*services.ClassicScanResult, error) {
	return services.ScanClassicMenus()
}

// ScanShellexItems live-enumerates one legacy COM handler's menu items.
func (a *App) ScanShellexItems(clsid string) ([]services.ShellexItem, error) {
	return services.ScanShellexItems(clsid)
}

// ScanShellexItemsForRoot returns the verbs available for the selected context.
func (a *App) ScanShellexItemsForRoot(clsid, root string) ([]services.ShellexItem, error) {
	return services.ScanShellexItemsForRoot(clsid, root)
}

// MigrateClassicMenus imports the user-selected classic entries.
func (a *App) MigrateClassicMenus(refs []services.MigrationRef) (*services.MigrationReport, error) {
	a.menuMu.Lock()
	defer a.menuMu.Unlock()
	return a.migrator.Migrate(refs)
}

func (a *App) GetStatus() (StatusInfo, error) {
	status := StatusInfo{MaxSlots: services.MaxSlots}
	var err error
	if status.DBPath, err = dbPathForStatus(); err != nil {
		return status, err
	}
	if status.ConfigPath, err = services.DefaultConfigPath(); err != nil {
		return status, err
	}
	if status.Revision, err = a.config.CurrentRevision(); err != nil {
		return status, err
	}
	if status.AllocatedSlots, err = a.slots.AllocatedSlots(); err != nil {
		return status, err
	}
	all, err := a.programs.List()
	if err != nil {
		return status, err
	}
	status.ProgramCount = len(all)
	return status, nil
}
