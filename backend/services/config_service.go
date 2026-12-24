package services

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/sys/windows"

	"github.com/Tsuiyields/contextx/backend/models"
)

// ConfigService exports the SQLite state into the shell.json snapshot the
// COM DLL consumes (doc §6). Writes are atomic (tmp + validate + MoveFileEx
// replace) and keep one previous valid copy (shell.json.bak).
type ConfigService struct {
	db           *sql.DB
	programs     *ProgramService
	exportTarget string // overrides DefaultConfigPath when set (tests)
}

func NewConfigService(db *sql.DB) *ConfigService {
	return &ConfigService{db: db, programs: NewProgramService(db)}
}

// SetExportTarget redirects exports away from the live config path.
// MUST be used by tests touching Export/Restore — otherwise they would
// overwrite the real snapshot the DLL is reading.
func (c *ConfigService) SetExportTarget(path string) {
	c.exportTarget = path
}

func (c *ConfigService) exportPath() (string, error) {
	if c.exportTarget != "" {
		return c.exportTarget, nil
	}
	return DefaultConfigPath()
}

// DefaultConfigPath returns %LOCALAPPDATA%\ContextX\config\shell.json — the
// path the DLL reads (config_manager.cpp).
func DefaultConfigPath() (string, error) {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return "", fmt.Errorf("LOCALAPPDATA is not set")
	}
	return filepath.Join(local, "ContextX", "config", "shell.json"), nil
}

// configDoc mirrors the JSON the C++ parser understands. Field names are
// contract: config_manager.cpp keys must match these tags.
type configDoc struct {
	Version  int          `json:"version"`
	Revision int64        `json:"revision"`
	Programs []configProg `json:"programs"`
}

type configProg struct {
	SlotID          int                `json:"slot_id"`
	ID              string             `json:"id"`
	Description     string             `json:"description,omitempty"`
	PackageName     string             `json:"package_name,omitempty"`
	PackageVersion  string             `json:"package_version,omitempty"`
	ClassicVerb     string             `json:"classic_verb,omitempty"`
	ClassicDisabled bool               `json:"classic_disabled,omitempty"`
	CLSID           string             `json:"clsid,omitempty"`
	Name            string             `json:"name"`
	Executable      string             `json:"executable"`
	Arguments       string             `json:"arguments"`
	WorkingDir      string             `json:"working_directory"`
	IconPath        string             `json:"icon_path"`
	Enabled         bool               `json:"enabled"`
	MultiFileMode   string             `json:"multi_file_mode"`
	Scopes          models.Scopes      `json:"scopes"`
	Extensions      configExtension    `json:"extensions"`
	IsGroup         bool               `json:"is_group"`
	Children        []configGroupChild `json:"children,omitempty"`
}

type configGroupChild struct {
	Name string `json:"name"`

	Executable string `json:"executable"`
	Arguments  string `json:"arguments,omitempty"`
	IconPath   string `json:"icon_path,omitempty"`
}

type configExtension struct {
	MatchAll bool     `json:"match_all"`
	Items    []string `json:"items"`
}

func (s *ConfigService) buildDoc() (*configDoc, error) {
	programs, err := s.programs.List()
	if err != nil {
		return nil, fmt.Errorf("list programs for export: %w", err)
	}
	doc := &configDoc{Version: 1, Programs: make([]configProg, 0, len(programs))}
	for _, p := range programs {
		entry := configProg{
			SlotID:          p.SlotID,
			ID:              p.ID,
			CLSID:           p.CLSID,
			Description:     p.Description,
			PackageName:     p.PackageName,
			PackageVersion:  p.PackageVersion,
			ClassicVerb:     p.ClassicVerb,
			ClassicDisabled: p.ClassicDisabled,
			Name:            p.Name,
			Executable:      p.Executable,
			Arguments:       p.Arguments,
			WorkingDir:      p.WorkingDir,
			IconPath:        p.IconPath,
			Enabled:         p.Enabled,
			MultiFileMode:   p.MultiFileMode,
			Scopes:          p.Scopes,
			Extensions:      configExtension{MatchAll: len(p.Extensions) == 0, Items: p.Extensions},
			IsGroup:         p.IsGroup,
		}
		if p.IsGroup {
			for _, c := range p.Children {
				entry.Children = append(entry.Children, configGroupChild{
					Name: c.Name, Executable: c.Executable, Arguments: c.Arguments, IconPath: c.IconPath,
				})
			}
		}
		doc.Programs = append(doc.Programs, entry)
	}
	return doc, nil
}

// nextRevision reads, increments and stores the config revision.
func (s *ConfigService) nextRevision(tx *sql.Tx) (int64, error) {
	var current int64
	if err := tx.QueryRow(`SELECT value FROM context_settings WHERE key = 'config_revision'`).Scan(&current); err != nil {
		return 0, fmt.Errorf("read config_revision: %w", err)
	}
	next := current + 1
	if _, err := tx.Exec(`UPDATE context_settings SET value = ? WHERE key = 'config_revision'`, fmt.Sprintf("%d", next)); err != nil {
		return 0, fmt.Errorf("bump config_revision: %w", err)
	}
	return next, nil
}

// validate checks the generated document against the structural rules the
// DLL depends on (doc §6.3: invalid config must never reach the DLL).
// Dynamic programs carry slot_id 0 (no slot); legacy slot programs keep the
// range/uniqueness checks.
func (s *ConfigService) validate(doc *configDoc) error {
	if doc.Version != 1 || doc.Programs == nil {
		return fmt.Errorf("expected version 1 and a programs array")
	}
	ids := make(map[string]bool, len(doc.Programs))
	classes := make(map[windows.GUID]bool, len(doc.Programs))
	seen := make(map[int]bool, len(doc.Programs))
	packages := make(map[string]bool, len(doc.Programs))
	for _, p := range doc.Programs {
		if !validVerbName(p.ID) || ids[strings.ToLower(p.ID)] {
			return fmt.Errorf("invalid or duplicate program id %q", p.ID)
		}
		ids[strings.ToLower(p.ID)] = true
		if p.ClassicVerb != "" && p.ClassicVerb != managedVerb(p.ID) && p.ClassicVerb != p.ID {
			return fmt.Errorf("invalid classic verb for %s", p.ID)
		}
		if p.SlotID < 0 {
			return fmt.Errorf("invalid slot %d", p.SlotID)
		}
		if p.CLSID != "" {
			clsid, err := windows.GUIDFromString(p.CLSID)
			if err != nil || clsid == (windows.GUID{}) || classes[clsid] {
				return fmt.Errorf("invalid or duplicate CLSID for %s", p.ID)
			}
			classes[clsid] = true
		}
		if p.PackageName != "" {
			if p.CLSID == "" || !isCustomPackageName(p.PackageName) || packages[p.PackageName] {
				return fmt.Errorf("invalid or duplicate package name for %s", p.ID)
			}
			packages[p.PackageName] = true
		}
		if err := validateMultiFileMode(p.MultiFileMode); err != nil {
			return err
		}
		if p.SlotID > 0 {
			if p.SlotID > MaxSlots {
				return fmt.Errorf("slot_id %d out of range 1..%d", p.SlotID, MaxSlots)
			}
			if seen[p.SlotID] {
				return fmt.Errorf("duplicate slot_id %d", p.SlotID)
			}
			seen[p.SlotID] = true
		}
		if p.Name == "" {
			return fmt.Errorf("program %s: name is required", p.ID)
		}
		if !p.IsGroup && p.Executable == "" {
			return fmt.Errorf("program %s: executable is required", p.ID)
		}
		for _, child := range p.Children {
			if strings.TrimSpace(child.Name) == "" || strings.TrimSpace(child.Executable) == "" {
				return fmt.Errorf("invalid child in %s", p.ID)
			}
		}
		if p.IsGroup && len(p.Children) == 0 {
			return fmt.Errorf("group %s: at least one child is required", p.ID)
		}
	}
	return nil
}

// Export builds the config from the database, bumps the revision and
// atomically replaces the snapshot file at its target location.
func (s *ConfigService) Export() (string, error) {
	target, err := s.exportPath()
	if err != nil {
		return "", err
	}
	if err := s.ExportTo(target); err != nil {
		return "", err
	}
	return target, nil
}

var configExportMu sync.Mutex

// Must match kMaxConfigBytes in the Shell DLL.
const maxShellConfigBytes = 1 << 20

// ExportTo writes the snapshot to an explicit path (tests and CLI overrides).
func (s *ConfigService) ExportTo(target string) error {
	configExportMu.Lock()
	defer configExportMu.Unlock()
	doc, err := s.buildDoc()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin export: %w", err)
	}
	defer tx.Rollback()

	doc.Revision, err = s.nextRevision(tx)
	if err != nil {
		return err
	}
	if err := s.validate(doc); err != nil {
		return fmt.Errorf("generated config invalid: %w", err)
	}

	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}

	if len(data)+1 > maxShellConfigBytes {
		return fmt.Errorf("config exceeds the Shell DLL's %d-byte limit", maxShellConfigBytes)
	}
	tmp, err := writeSnapshotTemp(target, append(data, '\n'))
	if err != nil {
		return err
	}
	defer os.Remove(tmp)

	// Do not overwrite the last known-good snapshot with corrupt live data.
	bak := target + ".bak"
	if prev, err := os.ReadFile(target); err == nil && validPreviousSnapshot(prev) {
		backupTemp, err := writeSnapshotTemp(bak, prev)
		if err != nil {
			return err
		}
		defer os.Remove(backupTemp)
		if err := replaceSnapshot(backupTemp, bak); err != nil {
			return fmt.Errorf("write config backup: %w", err)
		}
	}
	if err := replaceSnapshot(tmp, target); err != nil {
		return err
	}
	return tx.Commit()
}

func validPreviousSnapshot(data []byte) bool {
	var doc configDoc
	return utf8.Valid(data) && json.Unmarshal(data, &doc) == nil && (&ConfigService{}).validate(&doc) == nil
}

func writeSnapshotTemp(target string, data []byte) (string, error) {
	file, err := os.CreateTemp(filepath.Dir(target), filepath.Base(target)+"-*.tmp")
	if err != nil {
		return "", err
	}
	_, err = file.Write(data)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(file.Name())
		return "", err
	}
	return file.Name(), nil
}

func replaceSnapshot(tmp, target string) error {
	// os.Rename cannot replace an existing file on Windows; MoveFileEx can.
	from, err := windows.UTF16PtrFromString(tmp)
	if err != nil {
		return fmt.Errorf("utf16 tmp path: %w", err)
	}
	to, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return fmt.Errorf("utf16 target path: %w", err)
	}
	if err := windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("replace config: %w", err)
	}

	return nil
}

// CurrentRevision returns the stored revision counter.
func (s *ConfigService) CurrentRevision() (int64, error) {
	var rev int64
	err := s.db.QueryRow(`SELECT value FROM context_settings WHERE key = 'config_revision'`).Scan(&rev)
	if err != nil {
		return 0, fmt.Errorf("read config_revision: %w", err)
	}
	return rev, nil
}
