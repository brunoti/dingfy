package main

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

// model is what the status item, its panel, Settings and the poller share:
// the injected deps, the app's scope, the signals they read and set, the
// panel and the tray icon.
type model struct {
	deps
	app *core.Scope
	// cfg is the config Dingfy polls; selected is the stateKey of the topic
	// the panel shows.
	cfg      *core.Signal[Config]
	selected *core.Signal[string]
	// status, retries, count and updated are what the poller reports: its
	// state, the polls that failed, the messages since the config changed
	// and the last one's time. revision ticks as topic states change.
	status   *core.Signal[string]
	retries  *core.Signal[int]
	count    *core.Signal[int]
	revision *core.Signal[int]
	updated  *core.Signal[string]
	panel    *desktop.Window
	tray     *desktop.Tray
}

// applyConfig makes c Dingfy's config, as Save does: it keeps c in storage,
// sets cfg and selects c's first topic. The poller resets the counts, the
// cursors and the first-fetch baseline on its next cycle.
func (m *model) applyConfig(c Config) {
	saveConfig(m.app, c)
	m.cfg.Set(c)
	setString(m.app, m.selected, firstKey(c))
}
