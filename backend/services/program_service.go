package services

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Tsuiyields/contextx/backend/models"
)

var (
	// ErrNotFound is returned when a program id does not exist.
	ErrNotFound = errors.New("program not found")
	// ErrInvalidInput wraps validation failures.
	ErrInvalidInput = errors.New("invalid input")
)

// ProgramService implements program CRUD with slot allocation (doc §9).
type ProgramService struct {
	db            *sql.DB
	slots         *SlotService
	writeClassic  func(*models.Program) error
	removeClassic func(*models.Program) error
}

func NewProgramService(db *sql.DB) *ProgramService {
	return &ProgramService{db: db, slots: NewSlotService(db), writeClassic: WriteClassicVerbsFor, removeClassic: RemoveClassicVerbsFor}
}

func validateMultiFileMode(mode string) error {
	switch mode {
	case "", "all", "first", "disabled":
		return nil
	}
	return fmt.Errorf("%w: multi_file_mode must be all|first|disabled, got %q", ErrInvalidInput, mode)
}

func normalizeExtensions(exts []string) []string {
	out := make([]string, 0, len(exts))
	seen := make(map[string]struct{}, len(exts))
	for _, e := range exts {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" {
			continue
		}
		if !strings.HasPrefix(e, ".") {
			e = "." + e
		}
		if _, dup := seen[e]; dup {
			continue
		}
		seen[e] = struct{}{}
		out = append(out, e)
	}
	sort.Strings(out)
	return out
}

func validateProgramTarget(group bool, exe string, children []models.ProgramChild, checkExists bool) error {
	validate := func(path string) error {
		if strings.TrimSpace(path) == "" {
			return fmt.Errorf("%w: executable is required", ErrInvalidInput)
		}
		if checkExists && !strings.HasPrefix(path, "shellex://") {
			return NewLauncherService().ValidateExecutable(path)
		}
		return nil
	}
	if !group {
		return validate(exe)
	}
	if len(children) == 0 {
		return fmt.Errorf("%w: group needs at least one child", ErrInvalidInput)
	}
	for _, child := range children {
		if strings.TrimSpace(child.Name) == "" {
			return fmt.Errorf("%w: every child needs a name", ErrInvalidInput)
		}
		if err := validate(child.Executable); err != nil {
			return fmt.Errorf("child %s: %w", child.Name, err)
		}
	}
	return nil
}

// Create validates input, allocates a slot, and inserts the program with its
// scopes and extensions in one transaction.
func (s *ProgramService) Create(in models.CreateProgramInput) (*models.Program, error) {
	// Name is the menu label AND the package display name; a blank name
	// must be rejected outright rather than silently degraded.
	if strings.TrimSpace(in.Name) == "" {
		return nil, fmt.Errorf("%w: 菜单名称不能为空", ErrInvalidInput)
	}
	if strings.ContainsAny(in.Name, "\r\n") {
		return nil, fmt.Errorf("%w: 菜单名称不能包含换行", ErrInvalidInput)
	}
	// Group programs have no executable of their own — their children do.
	if strings.TrimSpace(in.Executable) == "" && !in.IsGroup {
		return nil, fmt.Errorf("%w: executable is required", ErrInvalidInput)
	}
	if err := validateMultiFileMode(in.MultiFileMode); err != nil {
		return nil, err
	}
	in.Executable = strings.TrimSpace(in.Executable)
	if err := validateProgramTarget(in.IsGroup, in.Executable, in.Children, true); err != nil {
		return nil, err
	}

	programID, err := s.newProgramID(in.Name)
	if err != nil {
		return nil, err
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("begin create: %w", err)
	}
	defer tx.Rollback()

	mode := in.MultiFileMode
	if mode == "" {
		mode = "all"
	}
	var sortOrder int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(sort_order), -1) + 1 FROM context_programs`).Scan(&sortOrder); err != nil {
		return nil, fmt.Errorf("next sort order: %w", err)
	}

	// Insert. New-style programs skip slots entirely — each gets its own
	// sparse package (clsid + identity) registered right after creation.
	// context_slot_registry rows are only touched for legacy slot programs.
	childrenJSON := ""
	if in.IsGroup {
		data, err := json.Marshal(in.Children)
		if err != nil {
			return nil, fmt.Errorf("encode children: %w", err)
		}
		childrenJSON = string(data)
	}
	clsid, err := newCLSID()
	if err != nil {
		return nil, fmt.Errorf("generate clsid: %w", err)
	}
	packageName := "ContextX.Custom." + packageSlug("", clsid)
	// 双菜单注册:classic_verb 键名 = 程序 id(各作用位置根下同名)。
	if _, err := tx.Exec(`
		INSERT INTO context_programs
			(id, name, executable, arguments, working_directory, icon_path, description,
			 enabled, slot_id, multi_file_mode, sort_order, is_group, children_json,
			 clsid, package_name, package_version, classic_verb, classic_disabled)
		VALUES (?, ?, ?, ?, ?, ?, ?, 1, NULL, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		programID, in.Name, in.Executable, in.Arguments, in.WorkingDir, in.IconPath,
		in.Description, mode, sortOrder, boolToInt(in.IsGroup), childrenJSON,
		clsid, packageName, "1.0.0.0", managedVerb(programID), boolToInt(in.ClassicDisabled)); err != nil {
		return nil, fmt.Errorf("insert program: %w", err)
	}

	if err := writeScopes(tx, programID, in.Scopes); err != nil {
		return nil, err
	}
	if err := writeExtensions(tx, programID, normalizeExtensions(in.Extensions)); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit create: %w", err)
	}

	created, err := s.Get(programID)
	if err != nil {
		return nil, err
	}
	// 双菜单注册:经典菜单(HKCU 静态动词)与动态包同时创建。
	if err := s.writeClassic(created); err != nil {
		return created, fmt.Errorf("program created but classic verb registration failed: %w", err)
	}
	return s.Get(programID)
}

// Get loads one program with scopes, extensions and (for groups) children.
func (s *ProgramService) Get(id string) (*models.Program, error) {
	p := &models.Program{}
	var enabled, isGroup int
	var slot sql.NullInt64
	var childrenJSON string
	err := s.db.QueryRow(`
		SELECT id, name, executable, arguments, working_directory, icon_path, description,
		       enabled, slot_id, multi_file_mode, sort_order, created_at, updated_at,
		       is_group, children_json, clsid, package_name, package_version,
		       classic_verb, classic_disabled
		FROM context_programs WHERE id = ?`, id).
		Scan(&p.ID, &p.Name, &p.Executable, &p.Arguments, &p.WorkingDir, &p.IconPath,
			&p.Description, &enabled, &slot, &p.MultiFileMode, &p.SortOrder,
			&p.CreatedAt, &p.UpdatedAt, &isGroup, &childrenJSON,
			&p.CLSID, &p.PackageName, &p.PackageVersion,
			&p.ClassicVerb, &p.ClassicDisabled)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("query program %s: %w", id, err)
	}
	p.Enabled = enabled != 0
	p.IsGroup = isGroup != 0
	if slot.Valid {
		p.SlotID = int(slot.Int64)
	}
	if childrenJSON != "" {
		if err := json.Unmarshal([]byte(childrenJSON), &p.Children); err != nil {
			return nil, fmt.Errorf("decode children of %s: %w", id, err)
		}
	}
	if p.Children == nil {
		p.Children = []models.ProgramChild{}
	}
	if err := readScopes(s.db, p); err != nil {
		return nil, err
	}
	if err := readExtensions(s.db, p); err != nil {
		return nil, err
	}
	return p, nil
}

// List returns every program ordered by sort_order.
func (s *ProgramService) List() ([]*models.Program, error) {
	ids := []string{}
	rows, err := s.db.Query(`SELECT id FROM context_programs ORDER BY sort_order, id`)
	if err != nil {
		return nil, fmt.Errorf("list programs: %w", err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan program id: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("iterate programs: %w", err)
	}
	rows.Close()

	out := make([]*models.Program, 0, len(ids))
	for _, id := range ids {
		p, err := s.Get(id)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// Update applies the non-nil fields of in and rewrites scopes/extensions.
func (s *ProgramService) Update(id string, in models.UpdateProgramInput) (*models.Program, error) {
	current, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	if in.MultiFileMode != nil {
		if err := validateMultiFileMode(*in.MultiFileMode); err != nil {
			return nil, err
		}
	}
	if in.IsGroup != nil {
		current.IsGroup = *in.IsGroup
	}
	if in.Children != nil {
		current.Children = *in.Children
	}
	if in.Executable != nil {
		path := strings.TrimSpace(*in.Executable)
		in.Executable = &path
		current.Executable = path
	}
	if err := validateProgramTarget(current.IsGroup, current.Executable, current.Children,
		in.Executable != nil || in.IsGroup != nil || in.Children != nil); err != nil {
		return nil, err
	}

	tx, err := s.db.Begin()
	if err != nil {
		return nil, fmt.Errorf("begin update: %w", err)
	}
	defer tx.Rollback()

	if in.Name != nil {
		if strings.TrimSpace(*in.Name) == "" || strings.ContainsAny(*in.Name, "\r\n") {
			return nil, fmt.Errorf("%w: name cannot be empty", ErrInvalidInput)
		}
		if _, err := tx.Exec(`UPDATE context_programs SET name = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, *in.Name, id); err != nil {
			return nil, fmt.Errorf("update name: %w", err)
		}
	}
	simple := map[string]*string{
		"arguments":         in.Arguments,
		"working_directory": in.WorkingDir,
		"icon_path":         in.IconPath,
		"description":       in.Description,
	}
	for col, val := range simple {
		if val == nil {
			continue
		}
		// Column names come from the fixed map above, never from user input.
		q := "UPDATE context_programs SET " + col + " = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?"
		if _, err := tx.Exec(q, *val, id); err != nil {
			return nil, fmt.Errorf("update %s: %w", col, err)
		}
	}
	if in.Executable != nil {
		if _, err := tx.Exec(`UPDATE context_programs SET executable = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, *in.Executable, id); err != nil {
			return nil, fmt.Errorf("update executable: %w", err)
		}
	}
	if in.Enabled != nil {
		if _, err := tx.Exec(`UPDATE context_programs SET enabled = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, boolToInt(*in.Enabled), id); err != nil {
			return nil, fmt.Errorf("update enabled: %w", err)
		}
	}
	if in.MultiFileMode != nil {
		if _, err := tx.Exec(`UPDATE context_programs SET multi_file_mode = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, *in.MultiFileMode, id); err != nil {
			return nil, fmt.Errorf("update multi_file_mode: %w", err)
		}
	}
	if in.IsGroup != nil {
		if _, err := tx.Exec(`UPDATE context_programs SET is_group = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, boolToInt(*in.IsGroup), id); err != nil {
			return nil, fmt.Errorf("update is_group: %w", err)
		}
	}
	if in.ClassicDisabled != nil {
		if _, err := tx.Exec(`UPDATE context_programs SET classic_disabled = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, boolToInt(*in.ClassicDisabled), id); err != nil {
			return nil, fmt.Errorf("update classic_disabled: %w", err)
		}
	}
	if in.Children != nil {
		for _, c := range *in.Children {
			if strings.TrimSpace(c.Name) == "" || strings.TrimSpace(c.Executable) == "" {
				return nil, fmt.Errorf("%w: every child needs name and executable", ErrInvalidInput)
			}
		}
		data, err := json.Marshal(*in.Children)
		if err != nil {
			return nil, fmt.Errorf("encode children: %w", err)
		}
		if _, err := tx.Exec(`UPDATE context_programs SET children_json = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, string(data), id); err != nil {
			return nil, fmt.Errorf("update children: %w", err)
		}
	}
	if in.Scopes != nil {
		if err := writeScopes(tx, id, *in.Scopes); err != nil {
			return nil, err
		}
	}
	if in.Extensions != nil {
		if _, err := tx.Exec(`DELETE FROM context_program_extensions WHERE program_id = ?`, id); err != nil {
			return nil, fmt.Errorf("clear extensions: %w", err)
		}
		if err := writeExtensions(tx, id, normalizeExtensions(*in.Extensions)); err != nil {
			return nil, err
		}
	}

	if _, err := tx.Exec(`UPDATE context_programs SET classic_verb = ? WHERE id = ?`, managedVerb(id), id); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit update: %w", err)
	}
	updated, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	// 双菜单同步:名称/命令/图标/作用位置/启停变化都回写到经典菜单。
	if err := s.writeClassic(updated); err != nil {
		return updated, fmt.Errorf("updated but classic verb sync failed: %w", err)
	}
	return updated, nil
}

// Delete removes the program, its classic verbs, and releases its slot.
func (s *ProgramService) Delete(id string) error {
	p, err := s.Get(id)
	if err != nil {
		return err
	}
	return s.delete(p, nil)
}

// Trash saves the full program and deletes the active row in one transaction.
func (s *ProgramService) Trash(p *models.Program, unregister func() error) error {
	snapshot, err := readRemovedProgram(p)
	if err != nil {
		return err
	}
	unregistered := false
	err = s.delete(p, func(tx *sql.Tx) error {
		item := RemovedMenuItem{ID: "program:" + p.ID, Kind: "program", Name: p.Name, Detail: p.Executable}
		if err := saveRemovedMenuItem(tx, item, snapshot); err != nil {
			return err
		}
		if err := unregister(); err != nil {
			return err
		}
		unregistered = true
		return nil
	})
	if err != nil && unregistered {
		return errors.Join(err, snapshot.WriteClassicVerbs())
	}
	return err
}

func (s *ProgramService) delete(p *models.Program, beforeRemove func(*sql.Tx) error) error {
	id := p.ID
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin delete: %w", err)
	}
	defer tx.Rollback()

	if err := s.slots.Release(tx, id); err != nil {
		return err
	}
	// Explicit child deletes keep working when foreign_keys is off.
	if _, err := tx.Exec(`DELETE FROM context_program_scopes WHERE program_id = ?`, id); err != nil {
		return fmt.Errorf("delete scopes: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM context_program_extensions WHERE program_id = ?`, id); err != nil {
		return fmt.Errorf("delete extensions: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM context_programs WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete program: %w", err)
	}
	if beforeRemove != nil {
		if err := beforeRemove(tx); err != nil {
			return err
		}
	}
	if err := s.removeClassic(p); err != nil {
		return fmt.Errorf("remove classic verbs: %w", err)
	}
	return tx.Commit()
}

func (s *ProgramService) ReinsertRemovedProgram(p *models.Program) error {
	if p.CLSID == "" {
		// Legacy slots may have been retired or reassigned since removal.
		clsid, err := newCLSID()
		if err != nil {
			return err
		}
		p.CLSID, p.PackageName, p.PackageVersion = clsid, "ContextX.Custom."+packageSlug("", clsid), "1.0.0.0"
	}
	if p.PackageName == "" {
		p.PackageName = "ContextX.Custom." + packageSlug("", p.CLSID)
	}
	if p.PackageVersion == "" {
		p.PackageVersion = "1.0.0.0"
	}
	p.SlotID = 0
	p.ClassicVerb = managedVerb(p.ID)
	childrenJSON, err := json.Marshal(p.Children)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`
		INSERT INTO context_programs
			(id, name, executable, arguments, working_directory, icon_path, description,
			 enabled, multi_file_mode, sort_order, is_group, children_json, clsid, package_name,
			 package_version, classic_verb, classic_disabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.Name, p.Executable, p.Arguments, p.WorkingDir, p.IconPath, p.Description,
		boolToInt(p.Enabled), p.MultiFileMode, p.SortOrder, boolToInt(p.IsGroup), string(childrenJSON),
		p.CLSID, p.PackageName, p.PackageVersion, p.ClassicVerb, boolToInt(p.ClassicDisabled),
		p.CreatedAt, p.UpdatedAt); err != nil {
		return err
	}
	if err := writeScopes(tx, p.ID, p.Scopes); err != nil {
		return err
	}
	if err := writeExtensions(tx, p.ID, p.Extensions); err != nil {
		return err
	}
	return tx.Commit()
}

// Toggle enables or disables a program.
func (s *ProgramService) Toggle(id string, enabled bool) (*models.Program, error) {
	return s.Update(id, models.UpdateProgramInput{Enabled: &enabled})
}

// Reorder records the display sequence: the i-th id gets sort_order = i.
// Dynamic packages are ordered by the OS; sort_order remains the app-side
// ordering hint for the UI list.
func (s *ProgramService) Reorder(ids []string) error {
	all, err := s.List()
	if err != nil {
		return err
	}
	if len(ids) != len(all) {
		return fmt.Errorf("%w: reorder needs all %d ids, got %d", ErrInvalidInput, len(all), len(ids))
	}
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	for _, p := range all {
		if !want[p.ID] {
			return fmt.Errorf("%w: unknown id %q", ErrInvalidInput, p.ID)
		}
	}

	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin reorder: %w", err)
	}
	defer tx.Rollback()
	for order, id := range ids {
		if _, err := tx.Exec(`UPDATE context_programs SET sort_order = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, order, id); err != nil {
			return fmt.Errorf("reorder %s: %w", id, err)
		}
	}
	return tx.Commit()
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *ProgramService) newProgramID(name string) (string, error) {
	base := strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '_' || r == '.':
			b.WriteRune('-')
		}
	}
	id := b.String()
	id = strings.Trim(id, "-")
	if id == "" {
		id = "program"
	}
	// Uniqueness: probe with -2, -3, ... when the base id exists.
	if !s.idExists(id) {
		return id, nil
	}
	for n := 2; n < 100; n++ {
		candidate := fmt.Sprintf("%s-%d", id, n)
		if !s.idExists(candidate) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%w: could not derive unique id for %q", ErrInvalidInput, name)
}

func (s *ProgramService) idExists(id string) bool {
	var one int
	err := s.db.QueryRow(`SELECT 1 FROM context_programs WHERE id = ?
		UNION ALL SELECT 1 FROM removed_menu_items WHERE id = ? AND expires_at > ? LIMIT 1`,
		id, "program:"+id, time.Now().UnixMilli()).Scan(&one)
	return err == nil
}

// UpdatePackageInfo persists the dynamic package identity after (re-)
// registration.
func (s *ProgramService) UpdatePackageInfo(id, packageName, version string) error {
	_, err := s.db.Exec(`UPDATE context_programs SET package_name = ?, package_version = ? WHERE id = ?`,
		packageName, version, id)
	if err != nil {
		return fmt.Errorf("update package info of %s: %w", id, err)
	}
	return nil
}

// AssignPackageIdentity binds a CLSID + package name to a program (dynamic
// migration of legacy slot programs).
func (s *ProgramService) AssignPackageIdentity(id, clsid, packageName string) error {
	_, err := s.db.Exec(`UPDATE context_programs SET clsid = ?, package_name = ?, package_version = '1.0.0.0' WHERE id = ?`,
		clsid, packageName, id)
	if err != nil {
		return fmt.Errorf("assign package identity to %s: %w", id, err)
	}
	return nil
}

// ClearAllSlots drops slot bindings and frees the slot registry: the slot
// era is over, every program is its own dynamic package.
func (s *ProgramService) ClearAllSlots() error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin clear slots: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE context_programs SET slot_id = NULL`); err != nil {
		return fmt.Errorf("clear slot ids: %w", err)
	}
	if _, err := tx.Exec(`UPDATE context_slot_registry SET allocated = 0, program_id = NULL`); err != nil {
		return fmt.Errorf("clear slot registry: %w", err)
	}
	return tx.Commit()
}

// BumpVersion increments the last component of a manifest version.
func BumpVersion(version string) string {
	parts := strings.Split(version, ".")
	if len(parts) == 4 {
		n := 0
		fmt.Sscanf(parts[3], "%d", &n)
		parts[3] = fmt.Sprintf("%d", n+1)
		return strings.Join(parts, ".")
	}
	return "1.0.0.1"
}

// newCLSID generates a random (v4) GUID in braces form, e.g.
// {22A03663-A8CF-4587-94C1-C128C0DAC1B3}.
func newCLSID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // RFC 4122 variant
	hex := strings.ToUpper(fmt.Sprintf("%x", b[:]))
	return fmt.Sprintf("{%s-%s-%s-%s-%s}",
		hex[0:8], hex[8:12], hex[12:16], hex[16:20], hex[20:32]), nil
}
