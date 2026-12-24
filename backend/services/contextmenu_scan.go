package services

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Enumerates EVERY package that extends the Windows 11 context menu
// (category windows.fileExplorerContextMenus) — Windows built-ins
// (Terminal, Notepad, Paint, Photos, ...) and third-party ones alike —
// via the official AppX module, then merges in the per-package toggle
// state from ContextMenu\Preferences.

type ContextMenuExtensionItem struct {
	PackageFamilyName string `json:"packageFamilyName"`
	PackageName       string `json:"packageName"`
	DisplayName       string `json:"displayName"`
	Version           string `json:"version"`
	Enabled           bool   `json:"enabled"`  // recorded pref; default true
	Recorded          bool   `json:"recorded"` // has an explicit Settings toggle
	IsMicrosoft       bool   `json:"isMicrosoft"`
	IsContextX        bool   `json:"isContextX"`
}

var (
	scanMu       sync.Mutex
	scanCache    []ContextMenuExtensionItem
	scanCacheAt  time.Time
	scanCacheTTL = 60 * time.Second
)

const scanExtensionsScript = `[Console]::OutputEncoding = [System.Text.Encoding]::UTF8
$ErrorActionPreference = 'SilentlyContinue'
$out = @()

# AUMID → 本地化名称映射(解析 ms-resource: 资源引用)
$startApps = @{}
Get-StartApps | ForEach-Object { $startApps[$_.AppID] = $_.Name }

Get-AppxPackage | ForEach-Object {
    $pkg = $_
    try {
        $m = Get-AppxPackageManifest -Package $pkg.PackageFullName -ErrorAction Stop
        $apps = @($m.Package.Applications.Application)
        $has = $false
        foreach ($a in $apps) {
            $extXml = ''
            try { $extXml = [string]$a.Extensions.InnerXml } catch {}
            if ($extXml -like '*fileExplorerContextMenus*') { $has = $true; break }
        }
        if ($has) {
            $display = ''
            try { $display = [string]$m.Package.Properties.DisplayName } catch {}
            if ($display -like 'ms-resource:*') {
                $aumidPrefix = $pkg.PackageFamilyName + '!'
                $match = $startApps.GetEnumerator() |
                    Where-Object { $_.Key -like ($aumidPrefix + '*') } |
                    Select-Object -First 1
                if ($match) { $display = $match.Value }
            }
            $out += [PSCustomObject]@{
                family    = $pkg.PackageFamilyName
                name      = $pkg.Name
                display   = $display
                version   = [string]$pkg.Version
            }
        }
    } catch {}
}
if ($out.Count -eq 0) { '[]' } else { $out | ConvertTo-Json -Compress -Depth 4 }
`

// ScanContextMenuExtensionItems runs the (slow, ~30s) full enumeration and
// merges it with recorded preferences. Results are cached briefly.
func ScanContextMenuExtensionItems() ([]ContextMenuExtensionItem, error) {
	scanMu.Lock()
	defer scanMu.Unlock()
	if scanCache != nil && time.Since(scanCacheAt) < scanCacheTTL {
		return scanCache, nil
	}

	items, err := scanContextMenuExtensionItemsUncached()
	if err != nil {
		return nil, err
	}
	scanCache = items
	scanCacheAt = time.Now()
	return items, nil
}

func invalidateContextMenuScan() {
	scanMu.Lock()
	defer scanMu.Unlock()
	scanCache = nil
}

func scanContextMenuExtensionItemsUncached() ([]ContextMenuExtensionItem, error) {
	dir, err := userContextDir()
	if err != nil {
		return nil, err
	}
	script := filepath.Join(dir, "scan-extensions.ps1")
	const body = scanExtensionsScript
	if err := os.WriteFile(script, []byte(body), 0o644); err != nil {
		return nil, fmt.Errorf("write scan script: %w", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	cmd := newBackgroundPowerShell(ctx,
		"-ExecutionPolicy", "Bypass", "-File", script)
	raw, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("run scan: %w", err)
	}

	text := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(raw)), "\uFEFF"))
	if text == "" {
		return []ContextMenuExtensionItem{}, nil
	}
	if !strings.HasPrefix(text, "[") {
		text = "[" + text + "]"
	}

	type scanned struct {
		Family  string `json:"family"`
		Name    string `json:"name"`
		Display string `json:"display"`
		Version string `json:"version"`
	}
	var found []scanned
	if err := json.Unmarshal([]byte(text), &found); err != nil {
		return nil, fmt.Errorf("parse scan output: %w", err)
	}

	prefs, err := ListExtensionPreferences()
	if err != nil {
		return nil, err
	}
	prefMap := make(map[string]bool, len(prefs))
	for _, p := range prefs {
		prefMap[strings.ToLower(p.PackageFamilyName)] = p.Enabled
	}

	items := make([]ContextMenuExtensionItem, 0, len(found))
	for _, f := range found {
		enabled := true
		recorded := false
		if v, ok := prefMap[strings.ToLower(f.Family)]; ok {
			enabled = v
			recorded = true
		}
		items = append(items, ContextMenuExtensionItem{
			PackageFamilyName: f.Family,
			PackageName:       f.Name,
			DisplayName:       f.Display,
			Version:           f.Version,
			Enabled:           enabled,
			Recorded:          recorded,
			IsMicrosoft:       strings.HasPrefix(f.Name, "Microsoft."),
			IsContextX:        strings.HasPrefix(f.Name, "ContextX."),
		})
	}
	sortItems(items)
	return items, nil
}

func sortItems(items []ContextMenuExtensionItem) {
	// ContextX first, then Microsoft built-ins, then third-party; each group
	// alphabetical by display name.
	for i := 1; i < len(items); i++ {
		for j := i; j > 0; j-- {
			a, b := items[j-1], items[j]
			rank := func(it ContextMenuExtensionItem) int {
				switch {
				case it.IsContextX:
					return 0
				case it.IsMicrosoft:
					return 1
				}
				return 2
			}
			if rank(a) > rank(b) ||
				(rank(a) == rank(b) && strings.ToLower(a.DisplayName) > strings.ToLower(b.DisplayName)) {
				items[j-1], items[j] = items[j], items[j-1]
			} else {
				break
			}
		}
	}
}

// userContextDir is the app-writable folder for helper scripts.
func userContextDir() (string, error) {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return "", fmt.Errorf("LOCALAPPDATA is not set")
	}
	dir := filepath.Join(local, "ContextX")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create app dir: %w", err)
	}
	return dir, nil
}
