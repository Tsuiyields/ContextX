package services

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Tsuiyields/contextx/backend/models"
)

const (
	removedMenuRetentionKey = "removed_menu_retention"
	defaultRetentionDays    = 14
	day                     = 24 * time.Hour
	maxRetentionDays        = int(time.Duration(1<<63-1) / day)
)

// RemovedMenuRetention applies to future removals. Each existing record keeps
// the deadline stored with it, even when recovery for new removals is disabled.
type RemovedMenuRetention struct {
	Enabled bool `json:"enabled"`
	Days    int  `json:"days"`
}

func (r RemovedMenuRetention) validate() error {
	if r.Days < 1 || r.Days > maxRetentionDays {
		return fmt.Errorf("%w: 保留天数必须是 1 到 %d 的整数", ErrInvalidInput, maxRetentionDays)
	}
	return nil
}

type RemovedMenuItem struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	Detail    string    `json:"detail"`
	RemovedAt time.Time `json:"removedAt"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type RemovedMenuStore struct {
	db *sql.DB
}

func NewRemovedMenuStore(db *sql.DB) *RemovedMenuStore { return &RemovedMenuStore{db: db} }

func readRemovedMenuRetention(row *sql.Row) (RemovedMenuRetention, error) {
	var raw string
	if err := row.Scan(&raw); errors.Is(err, sql.ErrNoRows) {
		return RemovedMenuRetention{Enabled: true, Days: defaultRetentionDays}, nil
	} else if err != nil {
		return RemovedMenuRetention{}, err
	}
	var retention RemovedMenuRetention
	if err := json.Unmarshal([]byte(raw), &retention); err != nil {
		return retention, err
	}
	return retention, retention.validate()
}

const removedMenuRetentionQuery = `SELECT value FROM context_settings WHERE key = ?`

func (s *RemovedMenuStore) Retention() (RemovedMenuRetention, error) {
	return readRemovedMenuRetention(s.db.QueryRow(removedMenuRetentionQuery, removedMenuRetentionKey))
}

func (s *RemovedMenuStore) SetRetention(retention RemovedMenuRetention) error {
	if err := retention.validate(); err != nil {
		return err
	}
	data, err := json.Marshal(retention)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO context_settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, removedMenuRetentionKey, string(data))
	return err
}

type classicRemovalTarget struct {
	Root    string
	Verb    string
	SubVerb string
	CLSID   string
}

type RemovedProgram struct {
	Program         models.Program
	ClassicRemovals map[string]uint32
}

func ClassicVerbRemovalID(root, verb, subVerb string) string {
	// A registry name can contain a pipe but not a backslash.
	return "verb:" + strings.ToLower(root+`\shell\`+verb+`\`+subVerb)
}

func ClassicShellexRemovalID(clsid string) string {
	return "shellex:" + strings.ToLower(strings.Trim(strings.TrimSpace(clsid), "{}"))
}

func removedVerb(v ClassicVerbInfo) RemovedMenuItem {
	detail := v.Root
	if v.ParentDisplay != "" {
		detail += " · " + v.ParentDisplay
	}
	name := v.Display
	if name == "" {
		name = v.Verb
	}
	return RemovedMenuItem{ID: ClassicVerbRemovalID(v.Root, v.Verb, v.SubVerb), Kind: "verb", Name: name, Detail: detail}
}

func removedShellex(s ClassicShellex) RemovedMenuItem {
	name := s.Name
	if name == "" {
		name = s.Handler
	}
	return RemovedMenuItem{ID: ClassicShellexRemovalID(s.CLSID), Kind: "shellex", Name: name, Detail: "Shell 扩展 · 所有经典菜单位置"}
}

func saveRemovedMenuItem(tx *sql.Tx, item RemovedMenuItem, payload any) error {
	retention, err := readRemovedMenuRetention(tx.QueryRow(removedMenuRetentionQuery, removedMenuRetentionKey))
	if err != nil {
		return err
	}
	if !retention.Enabled {
		// A backup can reactivate an item while its old recovery record still exists.
		// Permanently removing that item must also remove its previous snapshot.
		_, err := tx.Exec(`DELETE FROM removed_menu_items WHERE id = ?`, item.ID)
		return err
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	now := time.Now()
	_, err = tx.Exec(`
		INSERT INTO removed_menu_items (id, kind, name, detail, payload, removed_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (id) DO UPDATE SET
			name = excluded.name, detail = excluded.detail, payload = excluded.payload,
			removed_at = excluded.removed_at, expires_at = excluded.expires_at`,
		item.ID, item.Kind, item.Name, item.Detail, string(data), now.UnixMilli(),
		now.Add(time.Duration(retention.Days)*day).UnixMilli())
	return err
}

// ImportLegacyClassicRemovals grants existing registry-only removals one
// recovery window starting on upgrade (the old markers had no timestamps).
func (s *RemovedMenuStore) ImportLegacyClassicRemovals() error {
	const setting = "imported_legacy_classic_removals"
	var imported string
	err := s.db.QueryRow(`SELECT value FROM context_settings WHERE key = ?`, setting).Scan(&imported)
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	verbs, handlers, err := scanClassicMenuItems()
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, v := range verbs {
		if v.Removed {
			if err := saveRemovedMenuItem(tx, removedVerb(v), classicRemovalTarget{Root: v.Root, Verb: v.Verb, SubVerb: v.SubVerb}); err != nil {
				return err
			}
		}
	}
	for _, h := range handlers {
		if h.Removed {
			if err := saveRemovedMenuItem(tx, removedShellex(h), classicRemovalTarget{CLSID: h.CLSID}); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(`INSERT OR IGNORE INTO context_settings (key, value) VALUES (?, 'true')`, setting); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *RemovedMenuStore) RemoveClassicVerb(root, verb, subVerb string) error {
	verbs, _, err := ListClassicMenuItems()
	if err != nil {
		return err
	}
	id := ClassicVerbRemovalID(root, verb, subVerb)
	for _, v := range verbs {
		if ClassicVerbRemovalID(v.Root, v.Verb, v.SubVerb) == id {
			return s.removeClassic(removedVerb(v), classicRemovalTarget{Root: v.Root, Verb: v.Verb, SubVerb: v.SubVerb})
		}
	}
	return fmt.Errorf("经典菜单项不存在或已移除")
}

func (s *RemovedMenuStore) RemoveClassicShellex(clsid string) error {
	_, handlers, err := ListClassicMenuItems()
	if err != nil {
		return err
	}
	id := ClassicShellexRemovalID(clsid)
	for _, h := range handlers {
		if ClassicShellexRemovalID(h.CLSID) == id {
			return s.removeClassic(removedShellex(h), classicRemovalTarget{CLSID: h.CLSID})
		}
	}
	return fmt.Errorf("经典菜单扩展不存在或已移除")
}

func (s *RemovedMenuStore) removeClassic(item RemovedMenuItem, target classicRemovalTarget) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := saveRemovedMenuItem(tx, item, target); err != nil {
		return err
	}
	if err := target.setRemoved(true); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return errors.Join(err, target.setRemoved(false))
	}
	return nil
}

func (t classicRemovalTarget) setRemoved(removed bool) error {
	if t.CLSID != "" {
		return SetClassicShellexRemoved(t.CLSID, removed)
	}
	return SetClassicVerbRemoved(t.Root, t.Verb, t.SubVerb, removed)
}

func (s *RemovedMenuStore) PurgeExpired() error {
	_, err := s.db.Exec(`DELETE FROM removed_menu_items WHERE expires_at <= ?`, time.Now().UnixMilli())
	return err
}

func (s *RemovedMenuStore) List() ([]RemovedMenuItem, error) {
	if err := s.PurgeExpired(); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT id, kind, name, detail, removed_at, expires_at
		FROM removed_menu_items ORDER BY removed_at DESC, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []RemovedMenuItem{}
	for rows.Next() {
		var item RemovedMenuItem
		var removedAt, expiresAt int64
		if err := rows.Scan(&item.ID, &item.Kind, &item.Name, &item.Detail, &removedAt, &expiresAt); err != nil {
			return nil, err
		}
		item.RemovedAt = time.UnixMilli(removedAt).UTC()
		item.ExpiresAt = time.UnixMilli(expiresAt).UTC()
		items = append(items, item)
	}
	return items, rows.Err()
}

// Restore keeps the record until the menu has been restored successfully.
func (s *RemovedMenuStore) Restore(id string, restoreProgram func(RemovedProgram) error) error {
	if err := s.PurgeExpired(); err != nil {
		return err
	}
	var kind, payload string
	err := s.db.QueryRow(`SELECT kind, payload FROM removed_menu_items WHERE id = ?`, id).Scan(&kind, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("该菜单项已超过恢复期限，或已恢复")
	}
	if err != nil {
		return err
	}
	if kind == "program" {
		var snapshot RemovedProgram
		if err := json.Unmarshal([]byte(payload), &snapshot); err != nil {
			return err
		}
		if err := restoreProgram(snapshot); err != nil {
			return err
		}
	} else {
		var target classicRemovalTarget
		if err := json.Unmarshal([]byte(payload), &target); err != nil {
			return err
		}
		if err := target.setRemoved(false); err != nil {
			return err
		}
	}
	return s.Forget(id)
}

// Forget discards the recovery record without changing the shell.
func (s *RemovedMenuStore) Forget(id string) error {
	_, err := s.db.Exec(`DELETE FROM removed_menu_items WHERE id = ?`, id)
	return err
}
