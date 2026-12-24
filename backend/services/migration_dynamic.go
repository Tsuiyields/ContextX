package services

import (
	"database/sql"
	"fmt"
)

// DynamicMigration converts legacy slot-bound programs into per-program
// dynamic packages named after the program. Idempotent: programs that
// already own a dynamic package are skipped.
type DynamicMigration struct {
	registry *PackageRegistry
	programs *ProgramService
}

func NewDynamicMigration(db *sql.DB) *DynamicMigration {
	return &DynamicMigration{
		registry: NewPackageRegistry(db),
		programs: NewProgramService(db),
	}
}

type DynamicMigrationReport struct {
	Migrated   []string `json:"migrated"`   // program ids that got a dynamic package
	Skipped    []string `json:"skipped"`    // already dynamic
	Failed     []string `json:"failed"`     // "<id>: <reason>"
	Retireable []string `json:"retireable"` // legacy slot packages no longer needed
}

// Run assigns a CLSID + package identity to every legacy program, registers
// it (one UAC per program) and presets the main-menu toggle.
func (m *DynamicMigration) Run() (*DynamicMigrationReport, error) {
	all, err := m.programs.List()
	if err != nil {
		return nil, err
	}
	report := &DynamicMigrationReport{
		Migrated: []string{}, Skipped: []string{}, Failed: []string{}, Retireable: []string{},
	}
	legacyInUse := false

	for _, p := range all {
		if p.CLSID != "" && p.PackageName != "" {
			report.Skipped = append(report.Skipped, p.ID)
			continue
		}
		clsid, err := newCLSID()
		if err != nil {
			report.Failed = append(report.Failed, p.ID+": "+err.Error())
			continue
		}
		packageName := "ContextX.Custom." + packageSlug("", clsid)
		if err := m.programs.AssignPackageIdentity(p.ID, clsid, packageName); err != nil {
			report.Failed = append(report.Failed, p.ID+": "+err.Error())
			continue
		}
		refreshed, err := m.programs.Get(p.ID)
		if err != nil {
			report.Failed = append(report.Failed, p.ID+": "+err.Error())
			continue
		}
		if _, err := m.registry.RegisterProgram(refreshed); err != nil {
			report.Failed = append(report.Failed, fmt.Sprintf("%s: %v", p.ID, err))
			continue
		}
		if p.SlotID > 0 {
			legacyInUse = true
		}
		report.Migrated = append(report.Migrated, p.ID)
	}

	if legacyInUse || len(report.Migrated) > 0 {
		for i := 1; i <= MaxSlots; i++ {
			report.Retireable = append(report.Retireable, fmt.Sprintf("ContextX.Menu%d", i))
		}
	}
	return report, nil
}

// RetireLegacySlotPackages unregisters the pre-registered slot packages
// (per-user, no elevation) and clears slot refs on programs. Call only
// after every program owns a dynamic package.
func RetireLegacySlotPackages(ps *ProgramService) ([]string, error) {
	if err := ps.ClearAllSlots(); err != nil {
		return nil, err
	}
	removed := []string{}
	for i := 1; i <= MaxSlots; i++ {
		name := fmt.Sprintf("ContextX.Menu%d", i)
		if err := runPowerShell(fmt.Sprintf(
			`Get-AppxPackage -Name '%s' | Remove-AppxPackage -ErrorAction SilentlyContinue`, name)); err == nil {
			removed = append(removed, name)
		}
	}
	return removed, nil
}
