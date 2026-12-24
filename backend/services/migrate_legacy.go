package services

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Tsuiyields/contextx/backend/shell"
)

// Legacy → dynamic package migration: every program gets its OWN sparse
// package named after it (DisplayName = 菜单名称), registered in ONE
// elevated session. After this, the 应用扩展 Settings list shows one entry
// per program (with the program's own name), and each toggle maps 1:1 to a
// program. The old Menu1..8 slot packages become retireable.

type LegacyMigrationResult struct {
	Registered []string `json:"registered"` // 新注册的包(DisplayName)
	Skipped    []string `json:"skipped"`    // 已是动态包的程序
	Failed     []string `json:"failed"`
	Retireable []string `json:"retireable"` // 可退役的旧槽位包
}

// MigrateLegacyPrograms 为缺少动态身份的程序分配 CLSID/包名、写经典动词、
// 生成清单,并在一次提权会话中全部注册。
func (r *PackageRegistry) MigrateLegacyPrograms(programs *ProgramService) (*LegacyMigrationResult, error) {
	all, err := programs.List()
	if err != nil {
		return nil, err
	}

	result := &LegacyMigrationResult{Registered: []string{}, Skipped: []string{}, Failed: []string{}, Retireable: []string{}}

	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return nil, fmt.Errorf("LOCALAPPDATA is not set")
	}
	staging := filepath.Join(local, "ContextX", "migrate")
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return nil, fmt.Errorf("create staging: %w", err)
	}

	layout, err := resolveLayoutDir()
	if err != nil {
		return nil, err
	}

	type job struct {
		slug      string
		family    string // 注册后才能确定,先占位
		manifest  string
		display   string
		programID string
	}
	var jobs []job

	for _, p := range all {
		if p.CLSID != "" && p.PackageName != "" {
			result.Skipped = append(result.Skipped, p.Name)
			continue
		}
		clsid, err := newCLSID()
		if err != nil {
			result.Failed = append(result.Failed, p.Name+": "+err.Error())
			continue
		}
		packageName := "ContextX.Custom." + packageSlug("", clsid)
		manifest, err := shell.GenerateManifest(shell.ManifestOptions{
			CLSID:         clsid,
			ScopedClasses: true,
			Version:       "1.0.0.0",
			DisplayName:   p.Name,
			PackageName:   packageName,
			Publisher:     publisher,
		})
		if err != nil {
			result.Failed = append(result.Failed, p.Name+": "+err.Error())
			continue
		}
		slug := packageSlug(p.Name, clsid)
		stage := filepath.Join(staging, slug)
		if err := os.MkdirAll(stage, 0o755); err != nil {
			result.Failed = append(result.Failed, p.Name+": "+err.Error())
			continue
		}
		if err := os.WriteFile(filepath.Join(stage, "AppxManifest.xml"), []byte(manifest), 0o644); err != nil {
			result.Failed = append(result.Failed, p.Name+": "+err.Error())
			continue
		}
		jobs = append(jobs, job{slug: slug, display: p.Name, programID: p.ID})
	}

	if len(jobs) == 0 {
		return result, nil
	}

	// 一次提权会话:逐个 robocopy layout → custom\<slug>,复制清单,注册
	script := fmt.Sprintf(`param([string]$Layout, [string]$Staging, [string]$Base, [string]$ResultFile)
$ErrorActionPreference = 'Stop'
$ok = @()
$fail = @()
Get-ChildItem $Staging -Directory | ForEach-Object {
    $slug = $_.Name
    $target = Join-Path $Base $slug
    try {
        robocopy $Layout $target /MIR /NFL /NDL /NJH /NJS | Out-Null
        if ($LASTEXITCODE -ge 8) { throw "robocopy failed: $LASTEXITCODE" }
        Copy-Item (Join-Path $_.FullName 'AppxManifest.xml') (Join-Path $target 'AppxManifest.xml') -Force
        Add-AppxPackage -Register (Join-Path $target 'AppxManifest.xml') -ExternalLocation $target -ErrorAction Stop
        $script:ok += $slug
    } catch {
        $script:fail += "$slug ERR: " + $_.Exception.Message
    }
}
Set-Content -Path $ResultFile -Value (($ok | ForEach-Object { "OK $_" }) + ($fail | ForEach-Object { "FAIL $_" })) -Encoding UTF8
`)
	helper := filepath.Join(local, "ContextX", "migrate-register.ps1")
	if err := os.WriteFile(helper, []byte(script), 0o644); err != nil {
		return nil, fmt.Errorf("write migrate script: %w", err)
	}

	base := `C:\Program Files\ContextX\custom`
	resultFile := filepath.Join(local, "ContextX", "migrate.result.txt")
	_ = os.Remove(resultFile)

	inner := fmt.Sprintf(`& '%s' -Layout '%s' -Staging '%s' -Base '%s' -ResultFile '%s'`,
		helper, layout, staging, base, resultFile)
	if err := runElevatedHiddenPS(inner, resultFile); err != nil {
		return nil, fmt.Errorf("迁移未完成: %w", err)
	}

	resultData, readErr := os.ReadFile(resultFile)
	if readErr != nil {
		return nil, fmt.Errorf("迁移未完成(可能取消了管理员确认)")
	}
	for _, line := range strings.Split(strings.TrimPrefix(string(resultData), "\uFEFF"), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "OK "):
			result.Registered = append(result.Registered, strings.TrimPrefix(line, "OK "))
		case strings.HasPrefix(line, "FAIL "):
			result.Failed = append(result.Failed, strings.TrimPrefix(line, "FAIL "))
		}
	}
	return result, nil
}
