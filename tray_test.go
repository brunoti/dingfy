package main

import (
	"bytes"
	"fmt"
	"image/color"
	_ "image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"image"
)

// TestTray covers DING-1.AC-4 and DING-1.AC-5: the status item is a
// template bell with the running count as its title, a primary click
// toggles the panel and a secondary click shows the native menu.
func TestTray(t *testing.T) {
	// trayOptions is the function green adds to tray.go, used by newTray
	// to build the status item: trayOptions(m *model) desktop.TrayOptions.
	// The test reads the options from it because nsgotest records no tray
	// icon bytes: the app's PopupMenu and tray-by-title clicks are the
	// only tray facts the harness exposes.
	t.Run("DING-1.AC-4: Given the tray options, then Icon is the embedded assets/TrayTemplate.png, Template is true and no View draws the bell", func(t *testing.T) {
		_, m, _ := startDingfy(t, Config{Hosts: []Host{noneHostSeed()}})
		opts := trayOptions(m)
		want, err := os.ReadFile("assets/TrayTemplate.png")
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(opts.Icon, want) {
			t.Errorf("the tray options' Icon is %d bytes, want the %d bytes of assets/TrayTemplate.png", len(opts.Icon), len(want))
		}
		if !opts.Template {
			t.Errorf("the tray options' Template is false, want true so macOS tints the bell")
		}
		if opts.View != nil {
			t.Errorf("the tray options draw a View, want none: the template icon is the bell")
		}
		if opts.Panel != m.panel {
			t.Errorf("the tray options' Panel is not the model's panel, want the panel a primary click toggles")
		}
	})

	t.Run("DING-1.AC-4: Given assets/TrayTemplate.png, then every pixel is black with only its alpha varying and the image is 36 px tall, 18 pt at 2x", func(t *testing.T) {
		f, err := os.Open("assets/TrayTemplate.png")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		img, _, err := image.Decode(f)
		if err != nil {
			t.Fatalf("assets/TrayTemplate.png does not decode: %v", err)
		}
		if got := img.Bounds().Dy(); got != 36 {
			t.Errorf("the image is %d px tall, want 36 px (18 pt at 2x)", got)
		}
		alphas := map[uint8]bool{}
		b := img.Bounds()
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				px := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
				if px.R != 0 || px.G != 0 || px.B != 0 {
					t.Fatalf("pixel (%d,%d) is RGB %d,%d,%d, want black: only alpha may vary", x, y, px.R, px.G, px.B)
				}
				alphas[px.A] = true
			}
		}
		if len(alphas) < 2 {
			t.Errorf("the image has %d distinct alpha value(s), want alpha varying across pixels", len(alphas))
		}
	})

	t.Run("DING-1.AC-4: Given no message yet, then the status item's title is empty, only the bell; given three new messages, then its title is 3", func(t *testing.T) {
		server := "https://tray-title.example"
		topic := "tray-title"
		host := Host{Server: server, Topics: []string{topic}, Auth: Auth{Mode: "none"}}
		app, m, _ := startDingfy(t, Config{Hosts: []Host{host}}, func(h *harness) {
			h.fake.answer(server, behSinceAnswer(map[string][]byte{
				"":       behMessages(topic, "base-0"),
				"base-0": behMessages(topic, "new-1", "new-2", "new-3"),
			}))
		})
		// No notified message yet (the first fetch is the baseline),
		// so only the bell shows: the title is empty.
		trayTitleIs(t, app, "")
		app.Advance(30 * time.Second)
		waitCycles(t, app, m, 2)
		if got := m.count.GetUntracked(); got != 3 {
			t.Fatalf("three new messages arrived but the count is %d, want 3", got)
		}
		trayTitleIs(t, app, "3")
	})

	t.Run("DING-1.AC-5: Given the status item, when it gets a primary click and then another, then the panel shows and then hides", func(t *testing.T) {
		app, m, _ := startDingfy(t, Config{Hosts: []Host{noneHostSeed()}})
		if m.panel.Visible() {
			t.Fatal("the panel is already visible before any click, want it hidden")
		}
		app.ClickTrayIndex(0, core.MouseButtonLeft)
		app.Settle()
		if !m.panel.Visible() {
			t.Errorf("after a primary click the panel is hidden, want it shown")
		} else {
			panelOf(app).Find("id:dingfy-panel")
		}
		app.ClickTrayIndex(0, core.MouseButtonLeft)
		app.Settle()
		if m.panel.Visible() {
			t.Errorf("after a second primary click the panel is shown, want it hidden")
		}
	})

	t.Run("DING-1.AC-5: Given two hosts, when the status item gets a secondary click, then the menu reads Open Dingfy, one 'host · topic' item per subscription with only the selected one checked, a separator, Settings… with shortcut mod+, and Quit Dingfy with shortcut mod+q, an explicit off state and a quit handler; choosing it quits the app", func(t *testing.T) {
		one := "https://tray-one.example"
		two := "https://tray-two.example"
		cfg := Config{Hosts: []Host{
			{Server: one, Topics: []string{"tray-alpha", "tray-beta"}, Auth: Auth{Mode: "none"}},
			{Server: two, Topics: []string{"tray-gamma"}, Auth: Auth{Mode: "none"}},
		}}
		app, m, _ := startDingfy(t, cfg)
		if got, want := m.selected.GetUntracked(), stateKey(one, "tray-alpha"); got != want {
			t.Fatalf("the selection at start is %q, want the first subscription %q", got, want)
		}
		app.ClickTrayIndex(0, core.MouseButtonRight)
		items := app.PopupMenu
		wantLabels := []string{
			"Open Dingfy",
			"tray-one.example · tray-alpha",
			"tray-one.example · tray-beta",
			"tray-two.example · tray-gamma",
			"",
			"Settings…",
			"Quit Dingfy",
		}
		if len(items) != len(wantLabels) {
			t.Fatalf("the menu has %d items, want %d: %s", len(items), len(wantLabels), trayMenuString(items))
		}
		for i, want := range wantLabels {
			if items[i].Label != want {
				t.Errorf("menu item %d reads %q, want %q (menu: %s)", i, items[i].Label, want, trayMenuString(items))
			}
		}
		for i, item := range items {
			wantChecked := i == 1
			if item.Checked != wantChecked {
				t.Errorf("menu item %d (%q) has Checked=%v, want %v: only the selected subscription is checked", i, item.Label, item.Checked, wantChecked)
			}
		}
		if !items[4].Separator {
			t.Errorf("menu item 4 is %q, want the separator", items[4].Label)
		}
		if got := items[5].Shortcut; got != "mod+," {
			t.Errorf("Settings… has shortcut %q, want %q", got, "mod+,")
		}
		// Quit Dingfy dropped the MenuQuit role: AppKit's standard image
		// for a ⌘Q item indented this section's labels and showed a stray
		// glyph. It carries mod+q itself, an explicit off state
		// (Checkable, unchecked) and its own quit handler instead.
		if got := items[6].Shortcut; got != "mod+q" {
			t.Errorf("Quit Dingfy has shortcut %q, want %q", got, "mod+q")
		}
		if got := items[6].Role; got != desktop.MenuRoleNone {
			t.Errorf("Quit Dingfy has role %v, want no role (%v)", got, desktop.MenuRoleNone)
		}
		if !items[6].Checkable || items[6].Checked {
			t.Errorf("Quit Dingfy has Checkable=%v Checked=%v, want an explicit off state (checkable, unchecked)", items[6].Checkable, items[6].Checked)
		}
		if !items[6].HasHandler {
			t.Errorf("Quit Dingfy has no handler, want its own quit handler")
		}
		// Probed last: choosing Quit ends the (headless) app.
		app.ChoosePopup("Quit Dingfy")
		app.Settle()
		if app.Quits != 1 {
			t.Errorf("choosing Quit Dingfy quit the app %d times, want 1", app.Quits)
		}
	})

	t.Run("DING-1.AC-5: Given one host, when the menu opens, then its subscription items read the bare topic; when one is chosen, then it becomes the selection and the panel shows", func(t *testing.T) {
		server := "https://tray-six.example"
		host := Host{Server: server, Topics: []string{"tray-six-a", "tray-six-b"}, Auth: Auth{Mode: "none"}}
		app, m, _ := startDingfy(t, Config{Hosts: []Host{host}})
		app.ClickTrayIndex(0, core.MouseButtonRight)
		items := app.PopupMenu
		wantLabels := []string{"Open Dingfy", "tray-six-a", "tray-six-b", "", "Settings…", "Quit Dingfy"}
		if len(items) != len(wantLabels) {
			t.Fatalf("the menu has %d items, want %d: %s", len(items), len(wantLabels), trayMenuString(items))
		}
		for i, want := range wantLabels {
			if items[i].Label != want {
				t.Errorf("menu item %d reads %q, want %q: one host's subscriptions read the bare topic (menu: %s)", i, items[i].Label, want, trayMenuString(items))
			}
		}
		if !items[1].Checked || items[2].Checked {
			t.Errorf("the checked state is tray-six-a=%v, tray-six-b=%v, want only the selected tray-six-a checked", items[1].Checked, items[2].Checked)
		}
		if m.panel.Visible() {
			t.Fatal("the panel is already visible before a subscription is chosen")
		}
		app.ChoosePopup("tray-six-b")
		app.Settle()
		if got, want := m.selected.GetUntracked(), stateKey(server, "tray-six-b"); got != want {
			t.Errorf("after choosing tray-six-b the selection is %q, want %q", got, want)
		}
		if !m.panel.Visible() {
			t.Errorf("after choosing a subscription the panel is hidden, want it shown")
		}
	})
}

// trayTitleIs proves the status item's title is want. nsgotest exposes
// no tray-title getter; ClickTrayTitle finds a tray only by the title
// it actually carries and fails the test otherwise, so a right click
// addressed by title reads the title (and opens, then closes, the menu).
func trayTitleIs(t *testing.T, app *nsgotest.App, want string) {
	t.Helper()
	app.ClickTrayTitle(want, core.MouseButtonRight)
	app.ClosePopup()
}

// trayMenuString renders a recorded popup menu for failure messages.
func trayMenuString(items []nsgotest.MenuItem) string {
	parts := make([]string, len(items))
	for i, item := range items {
		if item.Separator {
			parts[i] = "---"
			continue
		}
		s := fmt.Sprintf("%q", item.Label)
		if item.Checked {
			s += " [checked]"
		}
		if item.Shortcut != "" {
			s += " [" + item.Shortcut + "]"
		}
		parts[i] = s
	}
	return strings.Join(parts, ", ")
}
