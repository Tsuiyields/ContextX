package services

import (
	"archive/zip"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tsuiyields/contextx/backend/database"
	"github.com/Tsuiyields/contextx/backend/models"
)

// BackupService archives a consistent SQLite snapshot and a program document
// derived from that snapshot, not from a potentially stale live Shell file.
type BackupService struct {
	db          *sql.DB
	config      *ConfigService
	programs    *ProgramService
	dirOverride string // tests redirect the archive folder
}

func NewBackupService(db *sql.DB) *BackupService {
	return &BackupService{
		db:       db,
		config:   NewConfigService(db),
		programs: NewProgramService(db),
	}
}

// SetBackupDir redirects where archives are written (tests).
func (b *BackupService) SetBackupDir(dir string) {
	b.dirOverride = dir
}

func (b *BackupService) backupDir() (string, error) {
	if b.dirOverride != "" {
		if err := os.MkdirAll(b.dirOverride, 0o755); err != nil {
			return "", fmt.Errorf("create backup dir: %w", err)
		}
		return b.dirOverride, nil
	}
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return "", fmt.Errorf("LOCALAPPDATA is not set")
	}
	dir := filepath.Join(local, "ContextX", "backups")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create backup dir: %w", err)
	}
	return dir, nil
}

// BackupInfo describes one backup archive.
type BackupInfo struct {
	Path      string    `json:"path"`
	CreatedAt time.Time `json:"createdAt"`
	SizeBytes int64     `json:"sizeBytes"`
}

// Create writes a timestamped backup zip and returns its path.
func (b *BackupService) Create() (string, error) {
	dir, err := b.backupDir()
	if err != nil {
		return "", err
	}
	temp, err := os.MkdirTemp(dir, ".snapshot-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(temp)
	snap := filepath.Join(temp, "context.db")
	if _, err := b.db.Exec(`VACUUM INTO ?`, snap); err != nil {
		return "", fmt.Errorf("snapshot database: %w", err)
	}
	defer os.Remove(snap)

	snapshot, err := database.OpenPath(snap)
	if err != nil {
		return "", err
	}
	config := NewConfigService(snapshot)
	doc, err := config.buildDoc()
	if err == nil {
		doc.Revision, err = config.CurrentRevision()
	}
	closeErr := snapshot.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if err := config.validate(doc); err != nil {
		return "", err
	}
	configData, err := json.Marshal(doc)
	if err != nil {
		return "", err
	}
	dbData, err := os.ReadFile(snap)
	if err != nil {
		return "", err
	}

	archive, err := os.CreateTemp(dir, ".contextx-backup-*.tmp")
	if err != nil {
		return "", fmt.Errorf("create archive: %w", err)
	}
	defer os.Remove(archive.Name())
	defer archive.Close()

	zw := zip.NewWriter(archive)
	for _, entry := range []struct {
		name string
		data []byte
	}{
		{"shell.json", configData},
		{"context.db", dbData},
	} {
		w, err := zw.Create(entry.name)
		if err != nil {
			return "", fmt.Errorf("zip entry %s: %w", entry.name, err)
		}
		if _, err := w.Write(entry.data); err != nil {
			return "", fmt.Errorf("write %s: %w", entry.name, err)
		}
	}
	if err := zw.Close(); err != nil {
		return "", fmt.Errorf("close archive: %w", err)
	}
	if err := archive.Close(); err != nil {
		return "", err
	}
	token := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(archive.Name()), ".contextx-backup-"), ".tmp")
	target := filepath.Join(dir, "contextx-backup-"+time.Now().Format("20060102-150405")+"-"+token+".zip")
	if err := os.Rename(archive.Name(), target); err != nil {
		return "", err
	}
	return target, nil
}

// ListBackups returns known backups, newest first.
func (b *BackupService) ListBackups() ([]BackupInfo, error) {
	dir, err := b.backupDir()
	if err != nil {
		return nil, err
	}
	matches, err := filepath.Glob(filepath.Join(dir, "contextx-backup-*.zip"))
	if err != nil {
		return nil, fmt.Errorf("glob backups: %w", err)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(matches)))
	out := make([]BackupInfo, 0, len(matches))
	for _, m := range matches {
		info, err := os.Stat(m)
		if err != nil {
			continue
		}
		out = append(out, BackupInfo{Path: m, CreatedAt: info.ModTime(), SizeBytes: info.Size()})
	}
	return out, nil
}

// Restore imports the program list from a backup into the database and
// re-exports the config. Returns the number of restored programs.
func (b *BackupService) Restore(path string) (int, error) {
	r, err := zip.OpenReader(path)
	if err != nil {
		return 0, fmt.Errorf("%w: cannot open backup: %v", ErrInvalidInput, err)
	}
	defer r.Close()

	var raw []byte
	for _, f := range r.File {
		if f.Name == "shell.json" {
			rc, err := f.Open()
			if err != nil {
				return 0, fmt.Errorf("open shell.json: %w", err)
			}
			const maxBackupConfig = 16 << 20
			raw, err = io.ReadAll(io.LimitReader(rc, maxBackupConfig+1))
			if err == nil && len(raw) > maxBackupConfig {
				err = fmt.Errorf("backup config exceeds %d bytes", maxBackupConfig)
			}
			rc.Close()
			if err != nil {
				return 0, fmt.Errorf("read shell.json: %w", err)
			}
			break
		}
	}
	if raw == nil {
		return 0, fmt.Errorf("%w: no shell.json in %s", ErrInvalidInput, filepath.Base(path))
	}

	count, err := b.config.ImportPrograms(raw)
	if err != nil {
		return 0, err
	}
	if _, err := b.config.Export(); err != nil {
		return count, fmt.Errorf("restored %d programs but export failed: %w", count, err)
	}
	return count, nil
}

// ImportPrograms replaces the whole program list with the one encoded in a
// shell.json payload, preserving slot ids. Returns the program count.
func (c *ConfigService) ImportPrograms(raw []byte) (int, error) {
	if !utf8.Valid(raw) {
		return 0, fmt.Errorf("%w: invalid UTF-8", ErrInvalidInput)
	}
	var doc configDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return 0, fmt.Errorf("%w: backup config is not valid JSON: %v", ErrInvalidInput, err)
	}
	if err := c.validate(&doc); err != nil {
		return 0, fmt.Errorf("backup config invalid: %w", err)
	}

	tx, err := c.db.Begin()
	if err != nil {
		return 0, fmt.Errorf("begin import: %w", err)
	}
	defer tx.Rollback()

	// Full replace: slots are reassigned explicitly from the backup.
	if _, err := tx.Exec(`UPDATE context_programs SET slot_id = NULL`); err != nil {
		return 0, fmt.Errorf("detach programs: %w", err)
	}
	if _, err := tx.Exec(`UPDATE context_slot_registry SET allocated = 0, program_id = NULL`); err != nil {
		return 0, fmt.Errorf("clear registry: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM context_program_extensions`); err != nil {
		return 0, fmt.Errorf("clear extensions: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM context_program_scopes`); err != nil {
		return 0, fmt.Errorf("clear scopes: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM context_programs`); err != nil {
		return 0, fmt.Errorf("clear programs: %w", err)
	}

	for sortOrder, p := range doc.Programs {
		var slot any
		if p.SlotID > 0 {
			slot = p.SlotID
		}
		// Repair old rows which had already lost their dynamic identity.
		if p.SlotID == 0 && p.CLSID == "" && p.PackageName == "" {
			p.CLSID, err = newCLSID()
			if err != nil {
				return 0, err
			}
		}
		if p.CLSID != "" && p.PackageName == "" {
			p.PackageName = "ContextX.Custom." + packageSlug("", p.CLSID)
		}
		if p.PackageVersion == "" {
			p.PackageVersion = "1.0.0.0"
		}
		p.ClassicVerb = managedVerb(p.ID)
		children := make([]models.ProgramChild, 0, len(p.Children))
		for _, child := range p.Children {
			children = append(children, models.ProgramChild{Name: child.Name, Executable: child.Executable, Arguments: child.Arguments, IconPath: child.IconPath})
		}
		childJSON, err := json.Marshal(children)
		if err != nil {
			return 0, err
		}

		if _, err := tx.Exec(`
  INSERT INTO context_programs
   (id, name, executable, arguments, working_directory, icon_path, description,
    enabled, slot_id, multi_file_mode, sort_order, is_group, children_json,
    clsid, package_name, package_version, classic_verb, classic_disabled)
  VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.ID, p.Name, p.Executable, p.Arguments, p.WorkingDir, p.IconPath, p.Description,
			boolToInt(p.Enabled), slot, p.MultiFileMode, sortOrder, boolToInt(p.IsGroup), string(childJSON),
			p.CLSID, p.PackageName, p.PackageVersion, p.ClassicVerb, boolToInt(p.ClassicDisabled)); err != nil {
			return 0, fmt.Errorf("insert %s: %w", p.ID, err)
		}
		if p.SlotID > 0 {
			if _, err := tx.Exec(`UPDATE context_slot_registry
   SET allocated = 1, program_id = ?, updated_at = CURRENT_TIMESTAMP WHERE slot_id = ?`, p.ID, p.SlotID); err != nil {
				return 0, fmt.Errorf("claim slot %d: %w", p.SlotID, err)
			}
		}
		if err := writeScopes(tx, p.ID, p.Scopes); err != nil {
			return 0, err
		}
		if err := writeExtensions(tx, p.ID, p.Extensions.Items); err != nil {
			return 0, err
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit import: %w", err)
	}
	return len(doc.Programs), nil
}
