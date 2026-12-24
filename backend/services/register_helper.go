package services

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// runElevatedRegistration stages→Program Files + registers ONE package in a
// single UAC session. The helper script lives next to the staging root and
// is (re)written on every call so it always matches this build. The
// elevated child cannot write to our console, so it reports through a
// result file that we read back.
func runElevatedRegistration(slug, stagingRoot string) error {
	layout, err := resolveLayoutDir()
	if err != nil {
		return err
	}
	root := filepath.Dir(stagingRoot) // %LOCALAPPDATA%\ContextX
	helper := filepath.Join(root, "register-custom.ps1")
	resultFile := filepath.Join(root, "register-"+slug+".result.txt")
	_ = os.Remove(resultFile)

	// The helper runs elevated; it writes "OK" or the error text to the
	// result file so the caller learns the real Add-AppxPackage outcome.
	script := fmt.Sprintf(`param([string]$StagingRoot, [string]$Slug, [string]$Layout, [string]$ResultFile)
$ErrorActionPreference = 'Stop'
try {
    $base = 'C:\Program Files\ContextX\custom'
    $target = Join-Path $base $Slug
    robocopy $Layout $target /MIR /NFL /NDL /NJH /NJS | Out-Null
    if ($LASTEXITCODE -ge 8) { throw "robocopy failed: $LASTEXITCODE" }
    Copy-Item (Join-Path $StagingRoot (Join-Path $Slug 'AppxManifest.xml')) (Join-Path $target 'AppxManifest.xml') -Force
    Add-AppxPackage -Register (Join-Path $target 'AppxManifest.xml') -ExternalLocation $target -ErrorAction Stop
    Set-Content -Path $ResultFile -Value 'OK' -Encoding UTF8
} catch {
    Set-Content -Path $ResultFile -Value ("ERR: " + $_.Exception.Message) -Encoding UTF8
    exit 1
}
`)
	if err := os.WriteFile(helper, []byte(script), 0o644); err != nil {
		return fmt.Errorf("write register helper: %w", err)
	}

	inner := fmt.Sprintf(`& '%s' -StagingRoot '%s' -Slug '%s' -Layout '%s' -ResultFile '%s'`,
		helper, stagingRoot, slug, layout, resultFile)
	if err := runElevatedHiddenPS(inner, resultFile); err != nil {
		return err
	}

	result, readErr := os.ReadFile(resultFile)
	if readErr != nil {
		return fmt.Errorf("elevated registration produced no result (UAC declined?)")
	}
	text := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(result)), "\uFEFF"))
	if text == "OK" {
		return nil
	}
	return fmt.Errorf("%s", text)
}

// RefreshAllPackageDLLs copies the worker and ContextMenu.dll into every
// package directory under Program Files (slot ext dirs + custom packages)
// in one elevated step. Returns the number of directories refreshed.
func RefreshAllPackageDLLs() (int, error) {
	layout, err := resolveLayoutDir()
	if err != nil {
		return 0, err
	}
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return 0, fmt.Errorf("LOCALAPPDATA is not set")
	}
	helper := filepath.Join(local, "ContextX", "refresh-dll.ps1")
	resultFile := filepath.Join(local, "ContextX", "refresh-dll.result.txt")
	_ = os.Remove(resultFile)
	script := `param([string]$Layout, [string]$ResultFile)
$ErrorActionPreference = 'Stop'
try {
    $base = 'C:\Program Files\ContextX'
    $worker = Join-Path $Layout 'ContextXMenuWorker.exe'
    $dll = Join-Path $Layout 'ContextMenu.dll'
    # dllhost surrogates hold the old DLL open; stop them so copies succeed.
    Get-Process dllhost -ErrorAction SilentlyContinue | Where-Object {
        try {
            $_.Modules | Where-Object {
                $_.ModuleName -eq 'ContextMenu.dll' -and
                $_.FileName.StartsWith(($base + '\'), [StringComparison]::OrdinalIgnoreCase)
            }
        } catch { $false }
    } | Stop-Process -Force -ErrorAction SilentlyContinue
    Start-Sleep -Milliseconds 500
    $n = 0
    $failed = @()
    $dirs = @(Get-ChildItem -LiteralPath $base -Directory -ErrorAction SilentlyContinue |
        Where-Object { $_.Name -match '^(ext\d+|extension)$' })
    $dirs += @(Get-ChildItem -LiteralPath (Join-Path $base 'custom') -Directory -ErrorAction SilentlyContinue)
    foreach ($dir in $dirs) {
        if (-not (Test-Path -LiteralPath (Join-Path $dir.FullName 'ContextMenu.dll') -PathType Leaf)) {
            continue
        }
        try {
            # An existing DLL doesn't need the new worker, but the reverse
            # is not true. Leave that DLL alone if copying the worker fails.
            Copy-Item -LiteralPath $worker -Destination $dir.FullName -Force
            Copy-Item -LiteralPath $dll -Destination $dir.FullName -Force
            $n++
        } catch {
            $failed += ($dir.Name + ': ' + $_.Exception.Message)
        }
    }
    if ($failed.Count) {
        throw ("Updated " + $n + " package(s); failed: " + ($failed -join '; '))
    }
    Set-Content -Path $ResultFile -Value ("OK " + $n) -Encoding UTF8
} catch {
    Set-Content -Path $ResultFile -Value ("ERR: " + $_.Exception.Message) -Encoding UTF8
    exit 1
}
`
	if err := os.WriteFile(helper, []byte(script), 0o644); err != nil {
		return 0, fmt.Errorf("write refresh helper: %w", err)
	}
	inner := fmt.Sprintf(`& '%s' -Layout '%s' -ResultFile '%s'`, helper, layout, resultFile)
	if err := runElevatedHiddenPS(inner, resultFile); err != nil {
		// fall through: read result file for the real outcome
	}
	result, readErr := os.ReadFile(resultFile)
	if readErr != nil {
		return 0, fmt.Errorf("刷新未完成(可能取消了管理员确认)")
	}
	text := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(result)), "\uFEFF"))
	if !strings.HasPrefix(text, "OK") {
		return 0, fmt.Errorf("%s", text)
	}
	n := 0
	fmt.Sscanf(strings.TrimPrefix(text, "OK"), "%d", &n)
	return n, nil
}

// resolveLayoutDir finds the DLL layout to install for new packages.
func resolveLayoutDir() (string, error) {
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, "layout"),
			filepath.Join(dir, "..", "shell-extension", "out", "layout"),
		)
	}
	candidates = append(candidates, `shell-extension\out\layout`)
	for _, c := range candidates {
		dll, dllErr := os.Stat(filepath.Join(c, "ContextMenu.dll"))
		worker, workerErr := os.Stat(filepath.Join(c, "ContextXMenuWorker.exe"))
		if dllErr == nil && !dll.IsDir() && workerErr == nil && !worker.IsDir() {
			return filepath.Abs(c)
		}
	}
	return "", fmt.Errorf("layout with ContextMenu.dll and ContextXMenuWorker.exe not found — extract the full package or run package/scripts/build.ps1")
}
