// Command bounty-runner is the Bounty Runner desktop application.
//
// main is the composition root but does not import Wails itself: every Wails
// import lives under internal/bridge, which TestNoWailsImportOutsideBridge
// enforces with no exception for this file. The shell serves the embedded
// frontend in-process and opens no network listener.
package main

import (
	"log"

	"github.com/busconductors/bounty-run-desktop/internal/bridge/services"
	"github.com/busconductors/bounty-run-desktop/internal/bridge/shell"
	"github.com/busconductors/bounty-run-desktop/internal/catalog"
	"github.com/busconductors/bounty-run-desktop/internal/runs"
	"github.com/busconductors/bounty-run-desktop/internal/settings"
)

func main() {
	assets, err := frontendAssets()
	if err != nil {
		log.Fatal(err)
	}
	root, err := runs.OutputsRoot()
	if err != nil {
		log.Fatal(err)
	}
	// A settings problem is never fatal: the store holds defaults and the app
	// runs on. With no config dir the store is in-memory and Save fails.
	path, err := settings.DefaultPath()
	if err != nil {
		log.Printf("settings: %v", err)
		path = ""
	}
	store, err := settings.Open(path)
	if err != nil {
		log.Printf("settings: %v", err)
	}
	app := shell.New(assets, root, store.Get().App.Theme)
	svc, err := runs.New(runs.Config{Root: root, Emitter: app.Emitter(), ToolDirs: store.ToolDirs})
	if err != nil {
		log.Fatal(err)
	}
	// The services' shutdown hook detaches runs; engines keep running.
	app.Register(services.Bind(svc, catalog.New(catalog.Config{Root: svc.Root(), ToolDirs: store.ToolDirs}), store, app)...)
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
