package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/updater"

	"lotustab/internal/app"
	"lotustab/internal/core/connection"
	"lotustab/internal/core/driver"
	"lotustab/internal/drivers/clickhouse"
	"lotustab/internal/drivers/mysql"
	"lotustab/internal/drivers/postgres"
	"lotustab/internal/secrets"
	"lotustab/internal/storage"
	"lotustab/internal/tunnel"
)

//go:embed all:frontend/dist
var assets embed.FS

// currentVersion is overwritten at release build via
// -ldflags "-X main.currentVersion=<tag>".
var currentVersion = "dev"

func main() {
	updater.HandleHelperMode()
	if app.ApplyPendingUpdate(currentVersion) {
		return
	}

	registry := driver.NewRegistry()
	if err := registry.Register(postgres.New()); err != nil {
		log.Fatal(err)
	}
	if err := registry.Register(mysql.New()); err != nil {
		log.Fatal(err)
	}
	if err := registry.Register(clickhouse.New()); err != nil {
		log.Fatal(err)
	}

	store, err := storage.New()
	if err != nil {
		log.Fatal(err)
	}
	columnWidths, err := storage.NewColumnWidths()
	if err != nil {
		log.Fatal(err)
	}
	secretStore := secrets.New()
	_ = secretStore.DeleteGitHubToken()
	manager := connection.NewManager()

	configDir, err := os.UserConfigDir()
	if err != nil {
		log.Fatal(err)
	}
	var systemKnownHosts []string
	if home, err := os.UserHomeDir(); err == nil {
		systemKnownHosts = append(systemKnownHosts, filepath.Join(home, ".ssh", "known_hosts"))
	}
	hostKeys := tunnel.NewHostKeys(filepath.Join(configDir, "lotustab", "known_hosts"), systemKnownHosts...)

	connections := app.NewConnectionsService(registry, store, secretStore, manager, hostKeys)
	queries := app.NewQueryServiceFromConnections(connections)
	exports := app.NewExportService(connections)
	drivers := app.NewDriversService(registry)
	widths := app.NewColumnWidthsService(columnWidths)
	windows := app.NewWindowsService()
	about := app.NewAboutService(currentVersion, true)

	appl := application.New(application.Options{
		Name:         "LotusTab",
		Description:  "Desktop database client",
		MarshalError: app.MarshalError,
		Services: []application.Service{
			application.NewService(drivers),
			application.NewService(connections),
			application.NewService(queries),
			application.NewService(exports),
			application.NewService(widths),
			application.NewService(windows),
			application.NewService(about),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	applyAppMenu(appl)
	appl.Window.NewWithOptions(app.WindowOptions("main", "LotusTab", "/"))

	if err := appl.Run(); err != nil {
		log.Fatal(err)
	}
}

func applyAppMenu(appl *application.App) {
	menu := appl.NewMenu()
	menu.AddRole(application.AppMenu)
	fileMenu := menu.AddSubmenu("File")
	fileMenu.Add("Export").OnClick(func(*application.Context) {
		appl.Event.Emit("open:export-data")
	})
	fileMenu.AddSeparator()
	if runtime.GOOS == "darwin" {
		fileMenu.AddRole(application.CloseWindow)
	} else {
		fileMenu.AddRole(application.Quit)
	}
	menu.AddRole(application.EditMenu)
	menu.AddRole(application.ViewMenu)
	menu.AddRole(application.WindowMenu)
	menu.AddRole(application.HelpMenu)
	appl.Menu.Set(menu)
}
