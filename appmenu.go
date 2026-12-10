package main

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
)

// applicationMenu sets Dingfy's application menu (Q-14's verified setup):
// Settings… on ⌘, in the Dingfy menu, the standard Edit roles (setting
// this menu replaces NSGo's default one, so they are listed again) and
// Window Close, so ⌘W closes the key window. Settings… hides the panel
// first, as it does on blur when Settings opens from the panel (Q-14).
func applicationMenu(app *core.Scope, m *model) {
	desktop.SetApplicationMenu(app, []desktop.MenuItem{
		{Label: "Dingfy", Items: []desktop.MenuItem{
			{Label: "Settings…", Shortcut: "mod+,", OnSelect: func() {
				if m.panel != nil {
					m.panel.Hide()
				}
				openSettings(app, m)
			}},
			{Separator: true},
			{Role: desktop.MenuQuit},
		}},
		{Label: "Edit", Items: []desktop.MenuItem{
			{Role: desktop.MenuUndo},
			{Role: desktop.MenuRedo},
			{Separator: true},
			{Role: desktop.MenuCut},
			{Role: desktop.MenuCopy},
			{Role: desktop.MenuPaste},
			{Role: desktop.MenuSelectAll},
		}},
		{Label: "Window", Items: []desktop.MenuItem{
			{Role: desktop.MenuClose},
		}},
	})
}
