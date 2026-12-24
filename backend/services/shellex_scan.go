package services

import (
	"archive/zip"
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const sevenZipCLSID = "{23170F69-40C1-278A-1000-000100020000}"

// ShellexItem is one menu item a legacy COM handler added during live
// enumeration (via the MenuEnum.exe helper).
type ShellexItem struct {
	Display string `json:"display"`

	Verb  string `json:"verb"`
	Index int    `json:"index"`
}

// findMenuEnum locates the helper: next to the running app first (product
// layout), then the dev build output.
func findMenuEnum() (string, error) {
	candidates := []string{}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "menuenum.exe"))
	}
	candidates = append(candidates,
		filepath.Join("shell-extension", "build", "bin", "Release", "menuenum.exe"),
		`C:\Program Files\ContextX\menuenum.exe`,
	)
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c, nil
		}
	}
	return "", fmt.Errorf("menuenum.exe not found next to the app or in shell-extension build output")
}

// ScanShellexItems instantiates a legacy handler and returns the menu items
// it adds (display + canonical verb), file- and folder-probed, deduped by
// verb. Items without a canonical verb are skipped — they cannot be invoked
// by verb, so migrating them would not preserve behaviour.
func ScanShellexItems(clsid string) ([]ShellexItem, error) {
	return ScanShellexItemsForRoot(clsid, "")
}

// ScanShellexItemsForRoot probes only the file/folder shapes used by the
// selected registration. An empty root preserves the unscoped API.
func ScanShellexItemsForRoot(clsid, root string) ([]ShellexItem, error) {
	if !strings.HasPrefix(strings.TrimSpace(clsid), "{") {
		clsid = "{" + strings.TrimSpace(clsid) + "}"
	}
	tool, err := findMenuEnum()
	if err != nil {
		return nil, err
	}

	probeRoot, err := os.MkdirTemp("", "contextx-menu-")
	if err != nil {
		return nil, fmt.Errorf("create probe directory: %w", err)
	}
	defer os.RemoveAll(probeRoot)
	probeDir := filepath.Join(probeRoot, "Example")
	if err := os.Mkdir(probeDir, 0o755); err != nil {
		return nil, fmt.Errorf("create probe folder: %w", err)
	}
	files, folders := true, true
	if root != "" {
		scopes := scopeForRoot(root)
		if scopes == ([3]bool{}) {
			return nil, fmt.Errorf("%w: unknown menu root %q", ErrInvalidInput, root)
		}
		files, folders = scopes[0], scopes[1] || scopes[2]
	}
	args := []string{clsid}
	if files {
		// Different items can expose different verbs. Probe regular files
		// and archives for every handler, without choosing by application.
		archive := filepath.Join(probeRoot, "Example.zip")
		if err := writeArchiveProbe(archive); err != nil {
			return nil, fmt.Errorf("create archive probe: %w", err)
		}
		plain := filepath.Join(probeRoot, "Example.txt")
		if err := os.WriteFile(plain, []byte("ContextX probe\n"), 0o644); err != nil {
			return nil, fmt.Errorf("create probe file: %w", err)
		}
		args = append(args, archive, plain)
	}
	if folders {
		args = append(args, probeDir)
	}

	runCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := newBackgroundCommand(runCtx, tool, args...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("stdout pipe: %w", err)
	}
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("run menuenum: %w", err)
	}

	items := []ShellexItem{}
	seen := make(map[string]bool)
	scanner := bufio.NewScanner(out)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var it ShellexItem
		if err := json.Unmarshal([]byte(line), &it); err != nil {
			continue
		}
		if it.Verb == "" || seen[it.Verb] {
			continue
		}
		seen[it.Verb] = true
		items = append(items, it)
	}
	waitErr := cmd.Wait()
	if len(items) == 0 && waitErr != nil {
		return nil, fmt.Errorf("menuenum failed: %v", waitErr)
	}
	return items, nil
}

func writeArchiveProbe(path string) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	archive := zip.NewWriter(file)
	err = archive.Close()
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	return err
}
