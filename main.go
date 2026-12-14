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
	"lotustab/internal/drivers"
	"lotustab/internal/secrets"
	"lotustab/internal/storage"
	"lotustab/internal/telemetry"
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
	for _, d := range drivers.All() {
		if err := registry.Register(d); err != nil {
			log.Fatal(err)
		}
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
	imports := app.NewImportService(connections)
	drivers := app.NewDriversService(registry)
	widths := app.NewColumnWidthsService(columnWidths)
	windows := app.NewWindowsService()
	about := app.NewAboutService(currentVersion, true)
	system := app.NewSystemService()
	telemetrySvc := app.NewTelemetryService(currentVersion, store, newTelemetryReporter(configDir))

	// Wails applies the app-level MarshalError only to its own calls, not to services.
	serviceOptions := application.ServiceOptions{MarshalError: app.MarshalError}

	appl := application.New(application.Options{
		Name:        "LotusTab",
		Description: "Desktop database client",
		Services: []application.Service{
			application.NewServiceWithOptions(drivers, serviceOptions),
			application.NewServiceWithOptions(connections, serviceOptions),
			application.NewServiceWithOptions(queries, serviceOptions),
			application.NewServiceWithOptions(exports, serviceOptions),
			application.NewServiceWithOptions(imports, serviceOptions),
			application.NewServiceWithOptions(widths, serviceOptions),
			application.NewServiceWithOptions(windows, serviceOptions),
			application.NewServiceWithOptions(about, serviceOptions),
			application.NewServiceWithOptions(system, serviceOptions),
			application.NewServiceWithOptions(telemetrySvc, serviceOptions),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	applyAppMenu(appl, imports)
	appl.Window.NewWithOptions(app.WindowOptions("main", "LotusTab", "/"))

	if err := appl.Run(); err != nil {
		log.Fatal(err)
	}
}

// newTelemetryReporter returns nil in development builds, so they send nothing.
// LOTUSTAB_TELEMETRY_URL points any build at another endpoint, e.g. a local site.
func newTelemetryReporter(configDir string) *telemetry.Reporter {
	endpoint := os.Getenv("LOTUSTAB_TELEMETRY_URL")
	if endpoint == "" {
		if currentVersion == "dev" {
			return nil
		}
		endpoint = telemetry.DefaultEndpoint
	}
	return telemetry.NewReporter(filepath.Join(configDir, "lotustab", "telemetry.json"), endpoint)
}

func applyAppMenu(appl *application.App, imports *app.ImportService) {
	menu := appl.NewMenu()
	menu.AddRole(application.AppMenu)
	fileMenu := menu.AddSubmenu("File")
	importItem := fileMenu.Add("Import").OnClick(func(*application.Context) {
		appl.Event.Emit("open:import-data")
	})
	// Import needs a live connection whose driver can import.
	importItem.SetEnabled(imports.HasImportableConnection())
	appl.Event.On("connections:changed", func(*application.CustomEvent) {
		enabled := imports.HasImportableConnection()
		application.InvokeAsync(func() { importItem.SetEnabled(enabled) })
	})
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
