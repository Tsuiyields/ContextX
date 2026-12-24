package main

import (
	"embed"
	"log"
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Tsuiyields/contextx/backend/services"
)

// Wails uses Go's `embed` package to embed the frontend files into the binary.
// Any files in the frontend/dist folder will be embedded into the binary and
// made available to the frontend.
// See https://pkg.go.dev/embed for more information.

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// Elevated helper mode: `contextx.exe --elevated-ps <script.ps1>`.
	// This is what UAC launches (so the UAC prompt says "ContextX", not
	// "Windows PowerShell"). Runs the script hidden, writes exit code, exits.
	if len(os.Args) >= 3 && os.Args[1] == "--elevated-ps" {
		os.Exit(services.RunElevatedPowerShellScript(os.Args[2]))
	}

	app, err := NewApp()
	if err != nil {
		log.Fatalf("initialise ContextX services: %v", err)
	}

	// Create a new Wails application. The App service exposes program CRUD,
	// config export and launcher helpers to the Vue frontend.
	icon, _ := assets.ReadFile("frontend/dist/contextx-logo.png") // Falls back to the executable icon if omitted.
	wailsApp := application.New(application.Options{
		Name:        "ContextX",
		Description: "Windows 11 context menu manager",
		Icon:        icon,
		Services: []application.Service{
			application.NewService(app),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
	})

	wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "ContextX — Windows 11 右键菜单管理",
		Width:     1080,
		Height:    760,
		MinWidth:  920,
		MinHeight: 620,
		URL:       "/",
	})

	err = wailsApp.Run()

	closeDatabase()
	if err != nil {
		log.Fatal(err)
	}
}
