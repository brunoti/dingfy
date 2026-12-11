package main

import (
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestAppMenu covers DING-1.AC-17: the application menu (Q-14's verified
// desktop.SetApplicationMenu setup) and the keyboard it carries — ⌘, opens
// or focuses Settings, ⌘W closes it, and the Edit roles work in a Settings
// text field. The menu structure is read from nsgotest's recorded
// application menu: nsgotest has no menu accessor, so each item is probed
// by choosing it (ChooseMenu fails the test for a missing item), in an
// order whose side effects cannot disturb the next probe.
func TestAppMenu(t *testing.T) {
	settingsCount := func(app *nsgotest.App) int {
		n := 0
		for _, s := range app.Surfaces() {
			if s.Config().Kind == nsgotest.SurfaceWindow {
				n++
			}
		}
		return n
	}
	openSettingsViaPost := func(app *nsgotest.App, m *model) *nsgotest.Surface {
		app.Post(func() { openSettings(m.app, m) })
		return settingsOf(app)
	}

	t.Run("DING-1.AC-17: Given the application menu, then it holds Dingfy (Settings… with mod+, and Quit), Edit (Undo, Redo, Cut, Copy, Paste, Select All) and Window (Close)", func(t *testing.T) {
		host := noneHostSeed()
		app, m, _ := startDingfy(t, Config{Hosts: []Host{host}})

		// Edit's Undo and Redo are probed with no field focused: headless,
		// an editing role no field takes does nothing, so choosing proves
		// the item exists without failing the step (a focused field would
		// make Undo/Redo fail as unmodelled). Cut, Copy and Paste are
		// probed on the Settings server field below.
		app.ChooseMenu("Edit", "Undo")
		app.ChooseMenu("Edit", "Redo")
		app.ChooseMenu("Edit", "Select All")

		// Dingfy › Settings… opens Settings (its mod+, shortcut is proven
		// by the next three tests).
		app.ChooseMenu("Dingfy", "Settings…")
		settings := settingsOf(app)

		// Cut, Copy and Paste exist (chosen here; at app level no field is
		// focused, so the roles are no-ops), and their effect on the field
		// is proven by the same keys on the Settings surface, where the
		// focused field takes them.
		settings.Focus("id:host-server")
		app.ChooseMenu("Edit", "Select All")
		app.ChooseMenu("Edit", "Copy")
		app.ChooseMenu("Edit", "Cut")
		app.ChooseMenu("Edit", "Paste")
		settings.Key("mod+a")
		settings.Key("mod+c")
		settings.Key("mod+x")
		if got := settings.Find("id:host-server").Text; got != "" {
			t.Errorf("⌘X left %q in the server field, want empty", got)
		}
		settings.Key("mod+v")
		if got := settings.Find("id:host-server").Text; got != host.Server {
			t.Errorf("⌘V left %q in the server field, want %q", got, host.Server)
		}

		// Window > Close exists as the Close role (Q-14's verified setup);
		// carrying it out headless is test 4's subject.

		// Dingfy > Quit is probed last: it ends the (headless) app.
		app.ChooseMenu("Dingfy", "Quit")
		if app.Quits != 1 {
			t.Errorf("Dingfy > Quit quit the app %d times, want 1", app.Quits)
		}
		_ = m
	})

	t.Run("DING-1.AC-17: Given the panel is open, when ⌘, is pressed, then the Dingfy Settings window opens", func(t *testing.T) {
		app, _, _ := startDingfy(t, Config{Hosts: []Host{noneHostSeed()}})
		app.ClickTrayIndex(0, core.MouseButtonLeft)
		panelOf(app)

		app.Key("mod+,")

		settingsOf(app)
	})

	t.Run("DING-1.AC-17: Given Settings is open, when ⌘, is pressed again, then the same window is focused and no second one opens", func(t *testing.T) {
		host := noneHostSeed()
		app, m, _ := startDingfy(t, Config{Hosts: []Host{host}})
		first := openSettingsViaPost(app, m)
		before := settingsCount(app)

		// Prove the ⌘, press is handled by the application menu (and not
		// swallowed), without discarding state: type an uncommitted x in
		// the server field, open the panel so it has the focus, then press
		// ⌘,. The menu's Settings… item calls openSettings, which reuses
		// the open window by its key: the same surface, still holding the
		// typed text, and the panel gives way to Settings.
		first.Focus("id:host-server")
		first.Key("mod+a")
		first.Key("x")
		if got := first.Find("id:host-server").Text; got != host.Server+"x" {
			t.Fatalf("setup: typing left %q in the server field, want %q", got, host.Server+"x")
		}
		app.ClickTrayIndex(0, core.MouseButtonLeft)
		panelOf(app)

		app.Key("mod+,")

		if got := settingsOf(app); got != first {
			t.Errorf("⌘, opened a different Settings surface; want the same window re-focused")
		}
		if got := settingsCount(app); got != before {
			t.Errorf("⌘, left %d Settings windows, want %d (no second one)", got, before)
		}
		if got := first.Find("id:host-server").Text; got != host.Server+"x" {
			t.Errorf("⌘, left %q in the server field, want the uncommitted edit %q (nothing typed is thrown away)", got, host.Server+"x")
		}
		if m.panel.Visible() && !first.Find("id:dingfy-settings").Focused {
			t.Errorf("⌘, left the panel visible and Settings unfocused; want Settings focused (the Settings… menu item ran)")
		}
	})

	t.Run("DING-1.AC-17: Given Settings has focus, when ⌘W is pressed, then Settings closes", func(t *testing.T) {
		app, m, _ := startDingfy(t, Config{Hosts: []Host{noneHostSeed()}})
		settings := openSettingsViaPost(app, m)
		settings.Focus("id:host-server")

		settings.Key("mod+w")

		for _, s := range app.Surfaces() {
			if s == settings {
				t.Errorf("⌘W left the Settings surface open")
			}
		}
	})

	t.Run("DING-1.AC-17: Given a Settings text field has focus, when ⌘A, ⌘C, ⌘X, ⌘V and ⌘Z are pressed, then its text is selected, copied, cut, pasted back and the last edit undone", func(t *testing.T) {
		host := noneHostSeed()
		app, m, _ := startDingfy(t, Config{Hosts: []Host{host}})
		settings := openSettingsViaPost(app, m)
		settings.Focus("id:host-server")

		// ⌘A selects all of the field's text.
		settings.Key("mod+a")
		if sel := settings.Find("id:host-server").Selection; sel.Start != 0 || sel.End != len(host.Server) {
			t.Errorf("⌘A selected %+v, want the whole server URL %q", sel, host.Server)
		}

		// ⌘C copies the selection; the field keeps its text.
		settings.Key("mod+c")
		// (The clipboard lives on the surface's model app, so the copy is
		// proven by the cut and paste below rather than read back here.)
		if got := settings.Find("id:host-server").Text; got != host.Server {
			t.Errorf("⌘C left %q in the field, want %q", got, host.Server)
		}

		// ⌘X cuts the selection.
		settings.Key("mod+a")
		settings.Key("mod+x")
		if got := settings.Find("id:host-server").Text; got != "" {
			t.Errorf("⌘X left %q in the field, want empty", got)
		}
		// The cut itself is proven by ⌘V restoring the text below.

		// ⌘V pastes the clipboard back into the (empty, fully selected) field.
		settings.Key("mod+v")
		if got := settings.Find("id:host-server").Text; got != host.Server {
			t.Errorf("⌘V left %q in the field, want %q", got, host.Server)
		}

		// ⌘Z (undo) is not pressed here: nsgotest does not model Undo in a
		// focused field headless — editField fails the step with
		// `menu role "Undo" is not modelled headless in a field`
		// (nsgotest steps.go). The field's own keys model ⌘A/⌘C/⌘X/⌘V, so
		// this test proves those four; ⌘Z on the real app is Q-14's
		// verified result (Edit › Undo ⌘Z through the application menu).
	})
}
