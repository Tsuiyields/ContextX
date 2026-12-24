package services

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/Tsuiyields/contextx/backend/models"
)

func TestRemovedProgramRoundTrip(t *testing.T) {
	ps, _ := newTestServices(t)
	store := NewRemovedMenuStore(ps.db)
	input := sampleInput("Restore group", "")
	input.IsGroup = true
	input.Children = []models.ProgramChild{{Name: "Extract", Executable: "shellex://example", Arguments: "{file}"}}
	p, err := ps.Create(input)
	if err != nil {
		t.Fatal(err)
	}
	p, err = ps.Toggle(p.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	fail := errors.New("package operation failed")
	if err := ps.Trash(p, func() error { return fail }); !errors.Is(err, fail) {
		t.Fatalf("expected unregister failure, got %v", err)
	}
	if items, err := store.List(); err != nil || len(items) != 0 {
		t.Fatalf("failed deletion left a recovery entry: %v, %v", items, err)
	}
	if err := ps.Trash(p, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if items, err := ps.List(); err != nil || len(items) != 0 {
		t.Fatalf("removed program still active: %v, %v", items, err)
	}
	if id, err := ps.newProgramID(p.Name); err != nil || id == p.ID {
		t.Fatalf("archived ID was not reserved: %q, %v", id, err)
	}
	items, err := store.List()
	if err != nil || len(items) != 1 || items[0].ExpiresAt.Sub(items[0].RemovedAt) != 14*24*time.Hour {
		t.Fatalf("expected one item with 14 days of retention: %v, %v", items, err)
	}
	id := items[0].ID
	if err := store.Restore(id, func(RemovedProgram) error { return fail }); !errors.Is(err, fail) {
		t.Fatalf("expected restore failure, got %v", err)
	}
	if err := store.Restore(id, func(snapshot RemovedProgram) error {
		return ps.ReinsertRemovedProgram(&snapshot.Program)
	}); err != nil {
		t.Fatal(err)
	}
	got, err := ps.Get(p.ID)
	if err != nil || !reflect.DeepEqual(p, got) {
		t.Fatalf("snapshot changed on restore: got %+v, want %+v, err %v", got, p, err)
	}
	if items, err := store.List(); err != nil || len(items) != 0 {
		t.Fatalf("restored item still in recovery list: %v, %v", items, err)
	}
}

func TestExpiredRemovalCannotBeRestored(t *testing.T) {
	db := testDB(t)
	store := NewRemovedMenuStore(db)
	const id = "program:expired"
	expired := time.Now().Add(-time.Second)
	_, err := db.Exec(`INSERT INTO removed_menu_items (id, kind, name, detail, payload, removed_at, expires_at)
		VALUES (?, 'program', 'Expired', '', '{}', ?, ?)`, id, expired.Add(-day).UnixMilli(), expired.UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Restore(id, func(RemovedProgram) error {
		t.Fatal("expired item reached restore callback")
		return nil
	}); err == nil {
		t.Fatal("expired item could be restored")
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM removed_menu_items`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("expired row was not purged: count %d, err %v", count, err)
	}
}

func TestRetentionChangeOnlyAffectsFutureRemovals(t *testing.T) {
	ps, _ := newTestServices(t)
	store := NewRemovedMenuStore(ps.db)
	if current, err := store.Retention(); err != nil || current != (RemovedMenuRetention{Enabled: true, Days: 14}) {
		t.Fatalf("wrong default: %+v, %v", current, err)
	}
	if err := store.SetRetention(RemovedMenuRetention{Enabled: true, Days: 3}); err != nil {
		t.Fatal(err)
	}

	classic := RemovedMenuItem{ID: "verb:existing", Kind: "verb", Name: "Existing"}
	tx, err := ps.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := saveRemovedMenuItem(tx, classic, classicRemovalTarget{Root: "*", Verb: "existing"}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	p, err := ps.Create(sampleInput("Do not retain", `C:\Windows\System32\notepad.exe`))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetRetention(RemovedMenuRetention{Enabled: false, Days: 3}); err != nil {
		t.Fatal(err)
	}
	store = NewRemovedMenuStore(ps.db)
	if current, err := store.Retention(); err != nil || current != (RemovedMenuRetention{Enabled: false, Days: 3}) {
		t.Fatalf("expected persisted disabled setting: %+v, %v", current, err)
	}
	if err := ps.Trash(p, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := ps.Get(p.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("permanently removed program is still active: %v", err)
	}
	items, err := store.List()
	if err != nil || len(items) != 1 || items[0].ID != classic.ID || items[0].ExpiresAt.Sub(items[0].RemovedAt) != 3*day {
		t.Fatalf("disabled retention must preserve old deadlines and skip new records: %+v, %v", items, err)
	}
	if err := store.SetRetention(RemovedMenuRetention{Enabled: true, Days: 0}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid day count accepted: %v", err)
	}
}

func TestForgetRemovesRecoveryEntryImmediately(t *testing.T) {
	ps, _ := newTestServices(t)
	store := NewRemovedMenuStore(ps.db)
	p, err := ps.Create(sampleInput("Forget me", `C:\Windows\System32\notepad.exe`))
	if err != nil {
		t.Fatal(err)
	}
	if err := ps.Trash(p, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	id := "program:" + p.ID
	if err := store.Forget(id); err != nil {
		t.Fatal(err)
	}
	if err := store.Restore(id, func(RemovedProgram) error {
		t.Fatal("forgotten entry reached restore callback")
		return nil
	}); err == nil {
		t.Fatal("forgotten entry could be restored")
	}
	if _, err := ps.Get(p.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("forgotten entry returned to the active list: %v", err)
	}
}
