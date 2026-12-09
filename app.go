// Dingfy — native macOS menu-bar ntfy listener built with NSGo.
// Each host has its own topics and credentials; one poll per host keeps
// Dingfy well under the public ntfy rate limit.
package main

import (
	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

func main() { nsgo.Run(App, nsgo.HideDock()) }

// App wires the tray icon, its panel and the ntfy pollers.
func App(app *core.Scope) {
	desktop.SetShutdownMode(app, desktop.ShutdownOnExplicit)

	cfg := core.NewSignalFunc(app, loadConfig(app), nil)
	selected := core.NewSignal(app, firstKey(cfg.GetUntracked()))
	status := core.NewSignal(app, "Connecting…")
	revision := core.NewSignal(app, 0)
	count := core.NewSignal(app, 0)
	updated := core.NewSignal(app, "Waiting for first message")
	retries := core.NewSignal(app, 0)

	panel := openPanel(app, cfg, selected, revision, count, status, updated, retries)
	newTray(app, cfg, selected, count, status, panel)

	go poll(app, cfg, selected, revision, count, status, updated, retries)
}
