// Dingfy — native macOS menu-bar ntfy listener built with NSGo.
// Each host has its own topics and credentials; one poll per host keeps
// Dingfy well under the public ntfy rate limit.
package main

import (
	"net/http"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

func main() { nsgo.Run(newApp(defaultDeps()), nsgo.HideDock()) }

// deps are what Dingfy takes from outside: the one HTTP client every ntfy
// request goes through, the clock and interval the poller keeps time with,
// and the system's launch-at-login setting. Tests pass in-process fakes.
type deps struct {
	client           *http.Client
	clock            core.Clock
	interval         time.Duration
	launchAtLogin    func(*core.Scope, func(bool))
	setLaunchAtLogin func(*core.Scope, bool)
}

// defaultDeps are the running app's: a client with a 10 s timeout, the
// system clock, a 30 s poll interval and the system's login items.
func defaultDeps() deps {
	return deps{
		client:           &http.Client{Timeout: 10 * time.Second},
		clock:            core.SystemClock{},
		interval:         30 * time.Second,
		launchAtLogin:    desktop.LaunchAtLogin,
		setLaunchAtLogin: desktop.SetLaunchAtLogin,
	}
}

// newApp is the app's function for nsgo.Run, on d.
func newApp(d deps) func(*core.Scope) {
	return func(app *core.Scope) { start(app, d) }
}

// start wires the tray icon, its panel and the ntfy poller on d and returns
// the model they share.
func start(app *core.Scope, d deps) *model {
	d = captureDeps(app, d)
	desktop.SetShutdownMode(app, desktop.ShutdownOnExplicit)

	cfg := loadConfig(app)
	m := &model{
		deps:     d,
		app:      app,
		cfg:      core.NewSignalFunc(app, cfg, nil),
		selected: core.NewSignal(app, firstKey(cfg)),
		status:   core.NewSignal(app, "Connecting…"),
		retries:  core.NewSignal(app, 0),
		count:    core.NewSignal(app, 0),
		revision: core.NewSignal(app, 0),
	}
	applicationMenu(app, m)
	m.panel = openPanel(app, m)
	m.tray = newTray(app, m)
	// Without asking, macOS never prompts and ShowNotification delivers nothing visible.
	app.RequestNotificationPermission(nil)
	poll(m)
	startCapture(app, m)
	return m
}
