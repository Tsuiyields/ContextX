// Package services implements the ContextX business logic on top of SQLite.
package services

import (
	"database/sql"
	"fmt"
)

// MaxSlots mirrors the pre-registered sparse package count (doc §3.4).
// Changing it means changing the manifest set and slots.h too.
const MaxSlots = 8

// SlotService allocates and releases command slots.
type SlotService struct {
	db *sql.DB
}

func NewSlotService(db *sql.DB) *SlotService {
	return &SlotService{db: db}
}

// Allocate reserves the lowest free slot for programID inside tx.
func (s *SlotService) Allocate(tx *sql.Tx, programID string) (int, error) {
	var slot int
	err := tx.QueryRow(`
		SELECT slot_id FROM context_slot_registry
		WHERE allocated = 0 AND program_id IS NULL
		ORDER BY slot_id LIMIT 1`).Scan(&slot)
	if err == sql.ErrNoRows {
		return 0, fmt.Errorf("no free slot: all %d are in use", MaxSlots)
	}
	if err != nil {
		return 0, fmt.Errorf("query free slot: %w", err)
	}
	if _, err := tx.Exec(`
		UPDATE context_slot_registry
		SET allocated = 1, program_id = ?, updated_at = CURRENT_TIMESTAMP
		WHERE slot_id = ?`, programID, slot); err != nil {
		return 0, fmt.Errorf("claim slot %d: %w", slot, err)
	}
	return slot, nil
}

// Release frees a slot inside tx; missing rows are not an error (idempotent).
func (s *SlotService) Release(tx *sql.Tx, programID string) error {
	if _, err := tx.Exec(`
		UPDATE context_slot_registry
		SET allocated = 0, program_id = NULL, updated_at = CURRENT_TIMESTAMP
		WHERE program_id = ?`, programID); err != nil {
		return fmt.Errorf("release slot for %s: %w", programID, err)
	}
	return nil
}

// AllocatedSlots reports which slot ids are currently in use.
func (s *SlotService) AllocatedSlots() ([]int, error) {
	rows, err := s.db.Query(`
		SELECT slot_id FROM context_slot_registry WHERE allocated = 1 ORDER BY slot_id`)
	if err != nil {
		return nil, fmt.Errorf("query allocated slots: %w", err)
	}
	defer rows.Close()
	var slots []int
	for rows.Next() {
		var slot int
		if err := rows.Scan(&slot); err != nil {
			return nil, fmt.Errorf("scan slot: %w", err)
		}
		slots = append(slots, slot)
	}
	return slots, rows.Err()
}
