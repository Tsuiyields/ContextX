// ctxctl — ContextX development CLI (Phase 4 verification without UI).
//
// Usage:
//   ctxctl list
//   ctxctl seed-demo          create the three demo programs
//   ctxctl remove <id>
//   ctxctl toggle <id> on|off
//   ctxctl export             regenerate %LOCALAPPDATA%\ContextX\config\shell.json
//   ctxctl slots              show slot allocation
//   ctxctl status             show db path, revision, config path
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"text/tabwriter"

	"github.com/Tsuiyields/contextx/backend/database"
	"github.com/Tsuiyields/contextx/backend/models"
	"github.com/Tsuiyields/contextx/backend/services"
	"github.com/Tsuiyields/contextx/backend/shell"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	db, err := database.Open()
	if err != nil {
		fatal("open db: %v", err)
	}
	defer db.Close()

	programs := services.NewProgramService(db)
	config := services.NewConfigService(db)

	switch os.Args[1] {
	case "list":
		list(programs)
	case "seed-demo":
		seedDemo(programs, config)
	case "remove":
		needArgs(3)
		if err := programs.Delete(os.Args[2]); err != nil {
			fatal("remove: %v", err)
		}
		fmt.Printf("removed %s\n", os.Args[2])
	case "toggle":
		needArgs(4)
		on := os.Args[3] == "on"
		if _, err := programs.Toggle(os.Args[2], on); err != nil {
			fatal("toggle: %v", err)
		}
		fmt.Printf("%s -> %v\n", os.Args[2], on)
	case "refresh-dll":
		refreshDLL()
	case "add":
		needArgs(4)
		addByName(programs, os.Args[2], os.Args[3])
	case "set-exe":
		needArgs(4)
		path := os.Args[3]
		prog, err := programs.Get(os.Args[2])
		if err != nil {
			fatal("get: %v", err)
		}
		in := models.UpdateProgramInput{Executable: &path}
		// Keep the icon consistent when it pointed at the old executable.
		if prog.IconPath == prog.Executable {
			in.IconPath = &path
		}
		if _, err := programs.Update(os.Args[2], in); err != nil {
			fatal("set-exe: %v", err)
		}
		path2, err := config.Export()
		if err != nil {
			fatal("export: %v", err)
		}
		fmt.Printf("%s executable -> %s\nexported -> %s\n", os.Args[2], path, path2)
	case "set-icon":
		needArgs(4)
		icon := os.Args[3]
		if _, err := programs.Update(os.Args[2], models.UpdateProgramInput{IconPath: &icon}); err != nil {
			fatal("set-icon: %v", err)
		}
		path2, err := config.Export()
		if err != nil {
			fatal("export: %v", err)
		}
		fmt.Printf("%s icon -> %s\nexported -> %s\n", os.Args[2], icon, path2)
	case "export":
		path, err := config.Export()
		if err != nil {
			fatal("export: %v", err)
		}
		rev, _ := config.CurrentRevision()
		fmt.Printf("exported revision %d -> %s\n", rev, path)
	case "slots":
		slots := services.NewSlotService(db)
		allocated, err := slots.AllocatedSlots()
		if err != nil {
			fatal("slots: %v", err)
		}
		fmt.Printf("allocated slots (%d/%d): %v\n", len(allocated), services.MaxSlots, allocated)
	case "list-classic":
		listClassic()
	case "gen-manifests":
		needArgs(3)
		version := "1.0.0.1"
		if len(os.Args) >= 4 {
			version = os.Args[3]
		}
		genManifests(os.Args[2], version)
	case "status":
		dbPath, _ := database.DefaultPath()
		cfgPath, _ := services.DefaultConfigPath()
		rev, _ := config.CurrentRevision()
		fmt.Printf("db: %s\nconfig: %s\nrevision: %d\n", dbPath, cfgPath, rev)
	default:
		usage()
		os.Exit(2)
	}
}

func list(programs *services.ProgramService) {
	all, err := programs.List()
	if err != nil {
		fatal("list: %v", err)
	}
	w := tabwriter.NewWriter(os.Stdout, 2, 4, 2, ' ', 0)
	fmt.Fprintln(w, "id\tslot\tenabled\tname\texecutable")
	for _, p := range all {
		state := "on"
		if !p.Enabled {
			state = "OFF"
		}
		fmt.Fprintf(w, "%s\t%d\t%s\t%s\t%s\n", p.ID, p.SlotID, state, p.Name, p.Executable)
	}
	w.Flush()
}

func seedDemo(programs *services.ProgramService, config *services.ConfigService) {
	demos := []models.CreateProgramInput{
		{
			Name:       "记事本",
			Executable: `C:\Windows\System32\notepad.exe`,
			Arguments:  `{file}`,
			IconPath:   `C:\Windows\System32\notepad.exe`,
			Scopes:     models.Scopes{File: true},
		},
		{
			Name:       "ContextX 测试",
			Executable: `C:\Program Files\ContextX\TestCommand.exe`,
			IconPath:   `C:\Program Files\ContextX\TestCommand.exe`,
			Scopes:     models.Scopes{File: true, Directory: true, Background: true},
		},
		{
			Name:       "命令提示符",
			Executable: `C:\Windows\System32\cmd.exe`,
			Arguments:  `/K cd /d {folder}`,
			IconPath:   `C:\Windows\System32\cmd.exe`,
			Scopes:     models.Scopes{Directory: true, Background: true},
		},
	}
	for _, in := range demos {
		if _, err := programs.Create(in); err != nil {
			// Idempotent seeding: skip a name that already exists.
			fmt.Printf("skip %s: %v\n", in.Name, err)
			continue
		}
		fmt.Printf("created %s\n", in.Name)
	}
	path, err := config.Export()
	if err != nil {
		fatal("export: %v", err)
	}
	rev, _ := config.CurrentRevision()
	fmt.Printf("exported revision %d -> %s\n", rev, path)
}

// genManifests writes one sparse manifest per slot into <out>/Menu<N>/,
// using the same CLSIDs as slots.h (cross-checked by manifest_test).
// Version must INCREASE whenever the shared DLL layout changes
// (dev-mode re-register rejects same-version updates).
func genManifests(outDir, version string) {
	for slot := 1; slot <= services.MaxSlots; slot++ {
		xml, err := shell.GenerateManifest(shell.ManifestOptions{
			Slot:        slot,
			Version:     version,
			DisplayName: fmt.Sprintf("ContextX %d", slot),
			PackageName: fmt.Sprintf("ContextX.Menu%d", slot),
			Publisher:   "CN=ContextX Local",
		})
		if err != nil {
			fatal("generate slot %d: %v", slot, err)
		}
		dir := filepath.Join(outDir, fmt.Sprintf("Menu%d", slot))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fatal("mkdir %s: %v", dir, err)
		}
		// AppxManifest.xml is the name deployment expects; install-all copies
		// it into each external location verbatim.
		target := filepath.Join(dir, "AppxManifest.xml")
		if err := os.WriteFile(target, []byte(xml), 0o644); err != nil {
			fatal("write %s: %v", target, err)
		}
		fmt.Printf("wrote %s\n", target)
	}
}

func needArgs(n int) {
	if len(os.Args) < n {
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `ctxctl <command>
  list | seed-demo | remove <id> | toggle <id> on|off
  export | slots | status`)
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "ctxctl: "+format+"\n", args...)
	os.Exit(1)
}

// addByName creates a program with an explicit display name (bypasses the UI).
func addByName(programs *services.ProgramService, name, exe string) {
	p, err := programs.Create(models.CreateProgramInput{Name: name, Executable: exe,
		Scopes: models.Scopes{File: true, Directory: true, Background: true}})
	if err != nil {
		fatal("add: %v", err)
	}
	fmt.Printf("created id=%s name=%q clsid=%s\n", p.ID, p.Name, p.CLSID)
}

func refreshDLL() {
	n, err := services.RefreshAllPackageDLLs()
	if err != nil {
		fatal("refresh: %v", err)
	}
	fmt.Printf("refreshed DLL in %d package dirs\n", n)
}

// listClassic dumps the classic-menu scan for debugging.
func listClassic() {
	verbs, shellex, err := services.ListClassicMenuItems()
	if err != nil {
		fatal("scan: %v", err)
	}
	fmt.Printf("static verbs: %d\n", len(verbs))
	for i, v := range verbs {
		if i >= 8 {
			fmt.Println("  ...")
			break
		}
		fmt.Printf("  [%s] %s (src=%s disabled=%v cmd=%s)\n", v.Root, v.Display, v.Source, v.Disabled, v.Command)
	}
	fmt.Printf("shellex handlers: %d\n", len(shellex))
	for i, s := range shellex {
		if i >= 8 {
			fmt.Println("  ...")
			break
		}
		fmt.Printf("  [%s] %s (%s)\n", s.Root, s.Name, s.CLSID)
	}
}
