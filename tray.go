package main

import (
	_ "embed"
	"strconv"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

// trayTemplatePNG is the bell Dingfy shows in the menu bar: black on
// clear, so as a template image macOS tints it to the menu bar's own
// colours in light and dark alike.
//
//go:embed assets/TrayTemplate.png
var trayTemplatePNG []byte

// newTray adds the menu-bar icon, which opens m.panel, and its menu.
// An effect on the running count sets the icon's title: empty while the
// count is 0 (only the bell shows), the count from the first message on.
func newTray(app *core.Scope, m *model) *desktop.Tray {
	tray := desktop.NewTray(app, trayOptions(m))
	app.Effect(func() {
		if n := m.count.Get(); n == 0 {
			tray.SetTitle("")
		} else {
			tray.SetTitle(strconv.Itoa(n))
		}
	})
	return tray
}

// trayOptions are the status item's: the template bell, the panel a
// primary click toggles, and the native menu a secondary click shows.
// The menu reads the config when it opens, so it never goes stale.
func trayOptions(m *model) desktop.TrayOptions {
	return desktop.TrayOptions{
		Icon:     trayTemplatePNG,
		Template: true,
		Tooltip:  "Dingfy — ntfy listener",
		Panel:    m.panel,
		Menu: func() []desktop.MenuItem {
			c := m.cfg.GetUntracked()
			selected := m.selected.GetUntracked()
			items := []desktop.MenuItem{{Label: "Open Dingfy", OnSelect: m.panel.Toggle}}
			for _, h := range c.Hosts {
				for _, t := range h.Topics {
					key := stateKey(h.Server, t)
					label := t
					if len(c.Hosts) > 1 {
						label = shortHost(h.Server) + " · " + t
					}
					items = append(items, desktop.MenuItem{
						Label:   label,
						Checked: key == selected,
						OnSelect: func() {
							m.selected.Set(key)
							m.panel.Show()
						},
					})
				}
			}
			// Quit carries no Role: AppKit gives a ⌘Q item (the terminate:
			// action or the shortcut alone) its standard leading image,
			// which indents this section's labels and shows a stray glyph.
			// Checkable makes NSGo set the item's state explicitly off,
			// which stops AppKit provisioning that image; the shortcut
			// and the quit are then the app's own, via Quit().
			return append(items,
				desktop.MenuItem{Separator: true},
				desktop.MenuItem{Label: "Settings…", Shortcut: "mod+,",
					OnSelect: func() { openSettings(m.app, m) }},
				desktop.MenuItem{Label: "Quit Dingfy", Shortcut: "mod+q", Checkable: true,
					OnSelect: func() { m.app.Quit() }},
			)
		},
	}
}
