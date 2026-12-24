package services

import (
	"context"
	"crypto/md5"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Tsuiyields/contextx/backend/models"
	"github.com/Tsuiyields/contextx/backend/shell"
)

// PackageRegistry creates and registers ONE sparse package per custom menu
// item: Identity derived from the program, DisplayName = the menu item name,
// its own CLSID. No pre-registered slots; adding a program registers a fresh
// package (one UAC prompt per run, batched when several are pending).
type PackageRegistry struct {
	db *sql.DB
}

func NewPackageRegistry(db *sql.DB) *PackageRegistry {
	return &PackageRegistry{db: db}
}

const publisher = "CN=ContextX Local"

var customPackagePattern = regexp.MustCompile(`^ContextX\.Custom\.[a-z0-9-]{1,32}$`)
var packageFamilyPattern = regexp.MustCompile(`^ContextX\.Custom\.[a-z0-9-]{1,32}_[a-z0-9]+$`)

func isCustomPackageName(name string) bool { return customPackagePattern.MatchString(name) }

// RegisterProgram generates the CLSID/identity for a freshly created program
// row (it must already be persisted), stages its manifest, and runs the
// elevated registration helper. Returns the final package name.
func (r *PackageRegistry) RegisterProgram(p *models.Program) (string, error) {
	if p.CLSID == "" {
		return "", fmt.Errorf("%w: program %s has no CLSID (not a dynamic package)", ErrInvalidInput, p.ID)
	}
	// 包名永久固定:创建时写入 DB,之后改名只更新清单 DisplayName,绝不换包名
	// (改名换包名会在系统里留下孤儿包 → 同一 CLSID 多个包 → 菜单重复/错乱)。
	packageName := p.PackageName
	if packageName == "" {
		packageName = "ContextX.Custom." + packageSlug("", p.CLSID)
	}
	if !isCustomPackageName(packageName) {
		return "", fmt.Errorf("%w: invalid ContextX package name", ErrInvalidInput)
	}
	slug := strings.TrimPrefix(packageName, "ContextX.Custom.")
	manifest, err := shell.GenerateManifest(shell.ManifestOptions{
		CLSID:         p.CLSID,
		ScopedClasses: true,
		Version:       p.PackageVersion,
		DisplayName:   p.Name,
		PackageName:   packageName,
		Publisher:     publisher,
	})
	if err != nil {
		return "", fmt.Errorf("generate manifest: %w", err)
	}

	// Stage: %LOCALAPPDATA%\ContextX\staging\<slug>\AppxManifest.xml — the
	// elevated helper copies it (plus the DLL layout) into Program Files.
	stagingRoot, err := stagingRoot()
	if err != nil {
		return "", err
	}
	staging := filepath.Join(stagingRoot, slug)
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return "", fmt.Errorf("create staging dir: %w", err)
	}
	if err := os.WriteFile(filepath.Join(staging, "AppxManifest.xml"), []byte(manifest), 0o644); err != nil {
		return "", fmt.Errorf("write staged manifest: %w", err)
	}

	if err := runElevatedRegistration(slug, stagingRoot); err != nil {
		return "", err
	}

	// Verify the registration landed.
	if err := verifyRegistered(packageName); err != nil {
		return packageName, err
	}

	// Pre-set the "show in main context menu" toggle (Settings → 个性化 →
	// 上下文菜单 → 应用扩展) so the new package appears at the top level
	// without the user visiting Settings. Explorer picks this up on the next
	// menu build.
	family, err := packageFamilyName(packageName)
	if err == nil {
		if err := SetExtensionPreference(family, true); err != nil {
			return packageName, fmt.Errorf("registered but toggle preset failed: %w", err)
		}
	}
	return packageName, nil
}

// packageFamilyName derives "<IdentityName>_<publisherHash>" the way the
// deployment stack names it. We read it back from the registered package so
// the hash can never drift from what Windows computed.
func packageFamilyName(packageName string) (string, error) {
	return ResolvePackageFamily(packageName)
}

// UninstallContextMenuPackage removes a ContextX-owned per-user registration.
func UninstallContextMenuPackage(family string) error {
	family = strings.TrimSpace(family)
	if !packageFamilyPattern.MatchString(family) {
		return fmt.Errorf("%w: 只能移除 ContextX 自有包", ErrInvalidInput)
	}
	return runPowerShell(fmt.Sprintf(
		`Get-AppxPackage | Where-Object { $_.PackageFamilyName -eq '%s' -and $_.Publisher -eq 'CN=ContextX Local' } | Remove-AppxPackage -ErrorAction Stop`, family))
}

// ResolvePackageFamily reads back the registered family name of a package.
func ResolvePackageFamily(packageName string) (string, error) {
	out, err := runPowerShellOutput(fmt.Sprintf(
		`(Get-AppxPackage -Name '%s' | Select-Object -First 1).PackageFamilyName`, packageName))
	if err != nil {
		return "", err
	}
	family := strings.TrimSpace(out)
	if family == "" || !strings.Contains(family, "_") {
		return "", fmt.Errorf("package family name not resolved for %s: %q", packageName, out)
	}
	return family, nil
}

// Unregister removes a custom package registration (per-user, no elevation
// needed) and reports whether a package was removed.
func (r *PackageRegistry) Unregister(packageName string) error {
	if packageName == "" {
		return nil
	}
	if !isCustomPackageName(packageName) {
		return fmt.Errorf("%w: invalid ContextX package name", ErrInvalidInput)
	}
	err := runPowerShell(fmt.Sprintf(
		`Get-AppxPackage -Name '%s' | Where-Object { $_.Publisher -eq 'CN=ContextX Local' } | Remove-AppxPackage -ErrorAction Stop`, packageName))
	if err == nil {
		invalidateContextMenuScan()
	}
	return err
}

func stagingRoot() (string, error) {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return "", fmt.Errorf("LOCALAPPDATA is not set")
	}
	dir := filepath.Join(local, "ContextX", "staging")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create staging root: %w", err)
	}
	return dir, nil
}

// packageSlug builds a manifest-safe Identity Name suffix. MSIX Identity
// Name: alphanumeric + dots/dashes, no leading/trailing separator per
// segment; CJK names degrade to "menu" + CLSID hash.
func packageSlug(name, clsid string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ', r == '-', r == '_', r == '.':
			b.WriteRune('-')
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		slug = "menu"
	}
	sum := fmt.Sprintf("%x", md5.Sum([]byte(clsid)))[:8]
	slug = slug + "-" + sum
	if len(slug) > 32 {
		slug = slug[:32]
	}
	return slug
}

func runPowerShell(script string) error {
	_, err := runPowerShellOutput(script)
	return err
}

func runPowerShellOutput(script string) (string, error) {
	cmd := newBackgroundPowerShell(context.Background(), "-Command", script)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

func verifyRegistered(packageName string) error {
	err := runPowerShell(fmt.Sprintf(
		`if (-not (Get-AppxPackage -Name '%s')) { exit 1 }`, packageName))
	if err != nil {
		return fmt.Errorf("registration not confirmed for %s", packageName)
	}
	return nil
}

// SyncProgram registers a new or updated manifest and persists the version
// only after Windows confirms it. An installed version can be newer than
// the imported backup (or an earlier save whose DB write failed).
func (r *PackageRegistry) SyncProgram(p *models.Program) error {
	if !isCustomPackageName(p.PackageName) {
		return fmt.Errorf("%w: invalid ContextX package name", ErrInvalidInput)
	}
	installed, err := runPowerShellOutput(fmt.Sprintf(`
 $ErrorActionPreference = 'Stop'
 (Get-AppxPackage -Name '%s' | Where-Object { $_.Publisher -eq 'CN=ContextX Local' } | Select-Object -First 1).Version
 `, p.PackageName))
	if err != nil {
		return fmt.Errorf("check installed package %s: %w", p.PackageName, err)
	}
	staged := *p
	if version := strings.TrimSpace(installed); version != "" {
		staged.PackageVersion, err = nextPackageVersion(version)
		if err != nil {
			return err
		}
	}
	if _, err := r.RegisterProgram(&staged); err != nil {
		return err
	}
	invalidateContextMenuScan()
	if err := NewProgramService(r.db).UpdatePackageInfo(p.ID, p.PackageName, staged.PackageVersion); err != nil {
		return err
	}
	p.PackageVersion = staged.PackageVersion
	return nil
}

func nextPackageVersion(version string) (string, error) {
	parts := strings.Split(version, ".")
	if len(parts) != 4 {
		return "", fmt.Errorf("invalid installed version %q", version)
	}
	for i := len(parts) - 1; i >= 0; i-- {
		n, err := strconv.ParseUint(parts[i], 10, 16)
		if err != nil {
			return "", fmt.Errorf("invalid installed version %q", version)
		}
		if n < 65535 {
			parts[i] = strconv.FormatUint(n+1, 10)
			return strings.Join(parts, "."), nil
		}
		parts[i] = "0"
	}
	return "", fmt.Errorf("installed version cannot be incremented: %q", version)
}
