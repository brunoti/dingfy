package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

// newTray adds the menu-bar icon, which opens panel, and its menu.
func newTray(app *core.Scope, cfg *core.Signal[Config], selected *core.Signal[string], count *core.Signal[int], status *core.Signal[string], panel *desktop.Window) {
	desktop.NewTray(app, desktop.TrayOptions{
		Tooltip: "Dingfy — ntfy listener",
		Width:   46,
		View:    func(cx *core.Scope) core.Node { return TrayIcon(cx, count, status) },
		Panel:   panel,
		Menu: func() []desktop.MenuItem {
			c := cfg.GetUntracked()
			items := []desktop.MenuItem{{Label: "Open Dingfy", OnSelect: panel.Toggle}}
			for _, h := range c.Hosts {
				for _, t := range h.Topics {
					key := stateKey(h.Server, t)
					label := t
					if len(c.Hosts) > 1 {
						label = shortHost(h.Server) + " · " + t
					}
					items = append(items, desktop.MenuItem{Label: label, OnSelect: func() {
						selected.Set(key)
						panel.Toggle()
					}})
				}
			}
			return append(items,
				desktop.MenuItem{Separator: true},
				desktop.MenuItem{Label: "Settings…", OnSelect: func() { openSettings(app, cfg, selected) }},
				desktop.MenuItem{Label: "Quit Dingfy", Role: desktop.MenuQuit},
			)
		},
	})
}

// TrayIcon draws the bell and the running total.
func TrayIcon(cx *core.Scope, count *core.Signal[int], status *core.Signal[string]) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{Class: "flex-row items-center justify-center gap-1 h-full", Children: []core.Node{
		core.Icon{SVG: lucide.Bell(), StyleFunc: func() core.Style {
			c := core.RGB(0x000000)
			if cx.Dark() {
				c = core.RGB(0xffffff)
			}
			return core.Style{Width: core.Pt(16), Height: core.Pt(16), Color: c}
		}},
		core.Text{StyleFunc: ui.Colored(colors.Text), Class: "text-xs font-semibold",
			ContentFunc: func() string { return fmt.Sprint(count.Get()) }},
	}}
}
