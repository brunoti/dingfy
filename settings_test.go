package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

// The settingsState contract (U-12) that U-14 to U-16 build on, pinned at
// compile time: a test builds a state with newSettingsState on a scope of
// its own, as the Settings window's content builds its one, and drives it
// directly; hostsList, hostSections and topicsSection render a state's
// parts.
var (
	_ func(*core.Scope, *model) *settingsState         = newSettingsState
	_ func(*settingsState, int)                        = (*settingsState).selectHost
	_ func(*settingsState)                             = (*settingsState).addHost
	_ func(*settingsState)                             = (*settingsState).removeHost
	_ func(*settingsState, int, func(*Host))           = (*settingsState).updateHost
	_ func(*settingsState, int) string                 = (*settingsState).hostError
	_ func(*core.Scope, *settingsState) core.Node      = hostsList
	_ func(*core.Scope, *settingsState) core.Node      = hostSections
	_ func(*core.Scope, *settingsState, int) core.Node = topicsSection
	_                                                  = func(s *settingsState) (*core.Signal[[]Host], *core.Signal[int]) { return s.hosts, s.selected }
)

// settingsSystemSwitch is the native component of the system switch
// (core.SystemSwitch), which ui.Switch's SwitchSystem variant shows on
// macOS: internal/driver's SwitchComponent, which a test cannot import.
const settingsSystemSwitch = "nsgo/switch"

// TestSettings covers DING-1.AC-11 (one Settings window of ui.FormSection
// groups with a General section), DING-1.AC-15 (settingsState applies a
// change at once, never a host with no topic) and DING-1.AC-10 (Settings'
// text in ui's type styles).
func TestSettings(t *testing.T) {
	t.Run("DING-1.AC-11: Given Settings is opened twice, then one surface titled Dingfy Settings exists (key dingfy-settings) with NoMinimize and NoMaximize and no 'Settings' heading inside", func(t *testing.T) {
		reads := 0
		app, m, _ := startDingfy(t, Config{Hosts: []Host{tokenHostSeed()}}, func(h *harness) {
			h.deps.launchAtLogin = func(_ *core.Scope, done func(bool)) {
				reads++
				done(false)
			}
		})
		// Once from the status item's menu, once as ⌘, opens it.
		app.ClickTrayIndex(0, core.MouseButtonRight)
		app.ChoosePopup("Settings…")
		app.Post(func() { openSettings(m.app, m) })
		app.Settle()

		windows := settingsWindows(app)
		if len(windows) != 1 {
			t.Fatalf("%d surfaces are titled Dingfy Settings after two opens, want 1", len(windows))
		}
		settings := windows[0]
		if settingsOf(app) != settings {
			t.Errorf("the surface titled Dingfy Settings is not the one whose root is id:dingfy-settings")
		}
		// The core hands the platform NoMaximize with NoResize too; this
		// reads what the platform got.
		cfg := settings.Config()
		if cfg.Kind != nsgotest.SurfaceWindow {
			t.Errorf("Settings is a surface of kind %v, want a window", cfg.Kind)
		}
		if c := cfg.Constraints; !c.NoMinimize || !c.NoMaximize || !c.NoResize {
			t.Errorf("Settings opened with constraints %+v, want NoMinimize and NoMaximize (minimize and zoom dimmed) and NoResize", c)
		}
		// The second open builds nothing: the window's content, which reads
		// the launch-at-login setting, was built once.
		if reads != 1 {
			t.Errorf("launch at login was read %d times over two opens, want 1: a second open focuses the same window and state instead of building them again", reads)
		}

		// A window opened with the key dingfy-settings is Settings itself.
		before := len(app.Surfaces())
		app.Post(func() {
			desktop.OpenWindow(m.app, desktop.WindowOptions{Title: "Settings key probe", Key: "dingfy-settings"},
				func(*core.Scope) core.Node { return core.View{TestID: "settings-key-probe"} })
		})
		app.Settle()
		if after := len(app.Surfaces()); after != before {
			t.Errorf("a window opened with key dingfy-settings added a surface (%d → %d): Settings is not opened under that key", before, after)
		}

		for _, v := range settingsViews(settings.Find("id:dingfy-settings")) {
			text := strings.TrimSpace(v.Text)
			if v.Kind == nsgotest.KindText && (strings.EqualFold(text, "Settings") || strings.EqualFold(text, "Dingfy Settings")) {
				t.Errorf("Settings shows a %q heading inside; the window's title names it", text)
			}
		}

		// ⌘W closes it (the binding AC-17 needs, U-9's test), and the next
		// open builds a new window and state.
		settings.Key("mod+w")
		app.Settle()
		if n := len(settingsWindows(app)); n != 0 {
			t.Fatalf("after ⌘W %d surfaces are titled Dingfy Settings, want 0", n)
		}
		app.Post(func() { openSettings(m.app, m) })
		app.Settle()
		if n := len(settingsWindows(app)); n != 1 || reads != 2 {
			t.Errorf("reopened after ⌘W: %d Settings surfaces and %d launch-at-login reads, want 1 and 2", n, reads)
		}
	})

	t.Run("DING-1.AC-11: Given Settings, then its root (id:dingfy-settings) holds ui.FormSection groups with sentence-case titles, draws no card background of its own and pins no control to the window's bottom edge", func(t *testing.T) {
		card := settingsFormCard(t)
		app, m, _ := startDingfy(t, severalHostsSeed())
		_, root := settingsRoot(t, app, m)

		if what := settingsDrawn(root); what != "" {
			t.Errorf("the root draws %s: Settings draws no background of its own", what)
		}
		sections := settingsSections(root, card)
		if len(sections) == 0 {
			t.Errorf("Settings holds no ui.FormSection group")
		}
		titles := map[*nsgotest.View]bool{}
		general := false
		for _, sec := range sections {
			if sec.header == nil {
				t.Errorf("a ui.FormSection in Settings has no title (%s)", settingsDescribe(sec.group))
				continue
			}
			titles[sec.header] = true
			general = general || sec.title == "General"
			if !settingsSentenceCase(sec.title) {
				t.Errorf("section title %q is not in sentence case", sec.title)
			}
			if !settingsScrolls(sec.group, root) {
				t.Errorf("section %q is not in a scroll view: Settings is a scroll view of ui.FormSection groups", sec.title)
			}
			for at := sec.group.Parent; at != nil; at = at.Parent {
				if what := settingsDrawn(at); what != "" {
					t.Errorf("the %s around section %q draws %s: Settings draws no background of its own", settingsDescribe(at), sec.title, what)
				}
				if at == root {
					break
				}
			}
		}
		if !general {
			t.Errorf("Settings has no General section (titles: %v)", settingsTitles(sections))
		}
		for _, v := range settingsViews(root) {
			if v.Kind == nsgotest.KindText && v.Props.Role == core.RoleHeader && !titles[v] {
				t.Errorf("header %q titles no ui.FormSection: Settings groups its rows in ui.FormSection", strings.TrimSpace(v.Text))
			}
			if v != root && v.Style.Background != 0 && len(v.Children) > 0 && !settingsIsCard(v, card) && !settingsInControl(v, root) {
				t.Errorf("a %s draws a card background of its own (%v): rows sit on ui.FormSection cards", settingsDescribe(v), v.Style.Background)
			}
			if settingsControl(v) && !settingsScrolls(v, root) {
				t.Errorf("a control (%s) sits outside the scroll view, pinned to the window's edge", settingsDescribe(v))
			}
		}
	})

	t.Run("DING-1.AC-11: Given the General section, when the Launch at login switch (ui.Switch, Variant ui.SwitchSystem) is turned on, then setLaunchAtLogin(true) is called at once", func(t *testing.T) {
		card := settingsFormCard(t)
		var turned []bool
		app, m, _ := startDingfy(t, Config{Hosts: []Host{noneHostSeed()}}, func(h *harness) {
			h.deps.launchAtLogin = func(_ *core.Scope, done func(bool)) { done(false) }
			h.deps.setLaunchAtLogin = func(_ *core.Scope, on bool) { turned = append(turned, on) }
		})
		settings, root := settingsRoot(t, app, m)

		var general *settingsSection
		for _, sec := range settingsSections(root, card) {
			if sec.title == "General" {
				general = &sec
			}
		}
		if general == nil {
			t.Fatal("Settings has no General section (a ui.FormSection titled General)")
		}
		var toggle, title *nsgotest.View
		for _, v := range settingsViews(general.card) {
			switch {
			case v.Props.TestID == "launch-at-login":
				toggle = v
			case v.Kind == nsgotest.KindText && strings.TrimSpace(v.Text) == "Launch at login":
				title = v
			}
		}
		if title == nil || toggle == nil {
			t.Fatalf("the General section has no Launch at login row with a launch-at-login switch (row title found: %v, switch found: %v)", title != nil, toggle != nil)
		}
		if toggle.Kind != nsgotest.KindNative || toggle.Component != settingsSystemSwitch {
			t.Fatalf("launch-at-login is a %v view (component %q), want the system switch ui.Switch shows with Variant ui.SwitchSystem (component %q)", toggle.Kind, toggle.Component, settingsSystemSwitch)
		}
		if !settingsSameRow(toggle, title, general.card) {
			t.Errorf("the switch and its Launch at login title are not on one row")
		}
		if got := toggle.NativeProps["checked"]; got != false {
			t.Errorf("before it is turned on the switch reads checked=%v, want false as launchAtLogin reported", got)
		}

		// Press flips the system switch headless: nsgotest's pressTarget
		// special-cases an unsized KindNative nsgo/switch (steps.go
		// systemSwitch + pressAt) and reports change=!checked.
		settings.Press("id:launch-at-login")
		if len(turned) != 1 || !turned[0] {
			t.Fatalf("after the switch was turned on setLaunchAtLogin got %v, want [true] at once", turned)
		}
		// Read it back mounted, not Find: Find's shown() excludes a
		// zero-size native (selector.go shownWith), so a system switch
		// with no headless size is `? 0x0` to Find but is mounted.
		// On macOS the platform sizes NSSwitch, so this is a test-only
		// seam; product code stays ui.Switch{Variant: ui.SwitchSystem}.
		if got := settings.FindMounted("id:launch-at-login").NativeProps["checked"]; got != true {
			t.Errorf("after it was turned on the switch reads checked=%v, want true", got)
		}
	})

	t.Run("DING-1.AC-15: Given updateHost changes a host's server, then storage holds the new config, cfg follows and the selection is the first topic, and after the next cycle counts are 0 and the fetch is a first fetch; and Settings has no Save button", func(t *testing.T) {
		from, to := "https://set-from.example", "https://set-to.example"
		host := Host{Server: from, Topics: []string{"set-one", "set-two"}, Auth: Auth{Mode: "none"}}
		app, m, fake := startDingfy(t, Config{Hosts: []Host{host}}, func(h *harness) {
			h.fake.answer(from, behSinceAnswer(map[string][]byte{
				"":      behMessages("set-one", "old-1"),
				"old-1": behMessages("set-one", "new-1"),
			}))
			h.fake.answer(to, behSinceAnswer(map[string][]byte{
				"": behMessages("set-one", "to-1", "to-2"),
			}))
		})
		// Cycle 2 (since=old-1) brings one notified message, a count to
		// reset, and the selection moves off the first topic.
		app.Advance(30 * time.Second)
		waitCycles(t, app, m, 2)
		if got := m.count.GetUntracked(); got != 1 {
			t.Fatalf("after two cycles the count is %d, want 1", got)
		}
		app.Post(func() { m.selected.Set(stateKey(from, "set-two")) })
		app.Settle()

		app.Post(func() {
			s := newSettingsState(m.app, m)
			s.updateHost(0, func(h *Host) { h.Server = to })
		})
		app.Settle()

		want := Config{Hosts: []Host{{Server: to, Topics: []string{"set-one", "set-two"}, Auth: Auth{Mode: "none"}}}}
		if stored := settingsStored(t, app); !sameConfig(stored, want) {
			t.Errorf("storage holds %+v, want the new config %+v at once", stored.Hosts, want.Hosts)
		}
		if got := m.cfg.GetUntracked(); !sameConfig(got, want) {
			t.Errorf("cfg is %+v, want the new config %+v", got.Hosts, want.Hosts)
		}
		if got, first := m.selected.GetUntracked(), stateKey(to, "set-one"); got != first {
			t.Errorf("the selection is %q, want the first topic %q", got, first)
		}

		app.Advance(30 * time.Second)
		waitCycles(t, app, m, 3)
		if got := m.count.GetUntracked(); got != 0 {
			t.Errorf("after the next cycle the count is %d, want 0", got)
		}
		// Streaming: the new server is baselined at once (one first fetch,
		// since= empty, silent) and then streamed from that cursor.
		if reqs := fake.requests(to); len(reqs) != 2 || behSince(reqs[0]) != "" || !strings.Contains(reqs[0].url, "poll=1") || behSince(reqs[1]) != "to-2" {
			t.Errorf("the new server got %+v, want one first fetch (since= empty) then a stream since=to-2", reqs)
		}
		if got := len(fake.requests(from)); got != 2 {
			t.Errorf("the old server was contacted %d times, want 2 (baseline + stream), none after the change", got)
		}
		if got := len(app.Notifications); got != 1 {
			t.Errorf("%d notifications show, want still 1: the first fetch's messages are not notified", got)
		}

		_, root := settingsRoot(t, app, m)
		for _, v := range settingsViews(root) {
			save := strings.TrimSpace(v.Props.Label) == "Save" || slices.Contains(settingsTexts(v), "Save")
			if v.Props.TestID == "save-settings" || settingsControl(v) && save {
				t.Errorf("Settings has a Save button (%s); each change applies at once", settingsDescribe(v))
			}
		}
	})

	t.Run("DING-1.AC-15: Given updateHost leaves a host with no topic, then storage keeps that host's last applied value and hostError reports the missing topic", func(t *testing.T) {
		a := Host{Server: "https://set-keep-a.example", Topics: []string{"set-alpha", "set-delta"}, Auth: Auth{Mode: "none"}}
		b := Host{Server: "https://set-keep-b.example", Topics: []string{"set-beta", "set-gamma"}, Auth: Auth{Mode: "none"}}
		app, m, _ := startDingfy(t, Config{Hosts: []Host{a, b}})
		// A selection off the first topic shows whether anything applied.
		delta := stateKey(a.Server, "set-delta")
		var s *settingsState
		app.Post(func() {
			s = newSettingsState(m.app, m)
			m.selected.Set(delta)
		})
		app.Settle()

		app.Post(func() { s.updateHost(1, func(h *Host) { h.Topics = nil }) })
		app.Settle()
		applied := Config{Hosts: []Host{a, b}}
		if stored := settingsStored(t, app); !sameConfig(stored, applied) {
			t.Errorf("storage holds %+v, want %+v: a host with no topic keeps its last applied value", stored.Hosts, applied.Hosts)
		}
		if got := m.cfg.GetUntracked(); !sameConfig(got, applied) {
			t.Errorf("cfg is %+v, want %+v unchanged", got.Hosts, applied.Hosts)
		}
		if got := m.selected.GetUntracked(); got != delta {
			t.Errorf("the selection moved to %q, want %q: nothing applied", got, delta)
		}
		if edited := s.hosts.GetUntracked(); len(edited) != 2 || len(edited[1].Topics) != 0 {
			t.Errorf("the edited hosts are %+v, want the second with no topic", edited)
		}
		if msg := s.hostError(1); !strings.Contains(strings.ToLower(msg), "topic") {
			t.Errorf("hostError(1) = %q, want the missing-topic error", msg)
		}
		if msg := s.hostError(0); msg != "" {
			t.Errorf("hostError(0) = %q for a host with topics, want none", msg)
		}

		// While it has no topic its edits stay out of storage, and the other
		// host's still apply.
		app.Post(func() {
			s.updateHost(1, func(h *Host) { h.Auth = Auth{Mode: "token", Token: "tk_fake_settings_b"} })
			s.updateHost(0, func(h *Host) { h.Auth = Auth{Mode: "token", Token: "tk_fake_settings_a"} })
		})
		app.Settle()
		tokenA := a
		tokenA.Auth = Auth{Mode: "token", Token: "tk_fake_settings_a"}
		applied = Config{Hosts: []Host{tokenA, b}}
		if stored := settingsStored(t, app); !sameConfig(stored, applied) {
			t.Errorf("storage holds %+v, want %+v: the first host's change applied, the second still its last applied value", stored.Hosts, applied.Hosts)
		}
		if msg := s.hostError(1); !strings.Contains(strings.ToLower(msg), "topic") {
			t.Errorf("hostError(1) = %q after another edit with no topic, want the missing-topic error", msg)
		}

		// Given a topic again, the host applies as edited and the error goes.
		app.Post(func() { s.updateHost(1, func(h *Host) { h.Topics = []string{"set-epsilon"} }) })
		app.Settle()
		tokenB := Host{Server: b.Server, Topics: []string{"set-epsilon"}, Auth: Auth{Mode: "token", Token: "tk_fake_settings_b"}}
		applied = Config{Hosts: []Host{tokenA, tokenB}}
		if stored := settingsStored(t, app); !sameConfig(stored, applied) {
			t.Errorf("storage holds %+v, want %+v once the host has a topic again", stored.Hosts, applied.Hosts)
		}
		if msg := s.hostError(1); msg != "" {
			t.Errorf("hostError(1) = %q once the host has a topic, want none", msg)
		}
	})

	t.Run("DING-1.AC-10: Given Settings, then every text is in ui.TypeTitle, ui.TypeLabel, ui.TypeBody or ui.TypeCaption", func(t *testing.T) {
		// Settings opens on the first host: each auth mode first in turn.
		for _, first := range []Host{noneHostSeed(), tokenHostSeed(), basicHostSeed()} {
			hosts := []Host{first}
			for _, h := range severalHostsSeed().Hosts {
				if h.Server != first.Server {
					hosts = append(hosts, h)
				}
			}
			app, m, _ := startDingfy(t, Config{Hosts: hosts})
			_, root := settingsRoot(t, app, m)
			texts := 0
			for _, v := range settingsViews(root) {
				var styles []nsgotest.TextStyle
				switch v.Kind {
				case nsgotest.KindText:
					styles = append(styles, v.TextStyle)
					for _, span := range v.Spans {
						styles = append(styles, span.Style)
					}
				case nsgotest.KindInput:
					styles = append(styles, v.Input.Style)
				}
				for _, st := range styles {
					texts++
					if settingsTypeOf(st) == "" {
						t.Errorf("auth %s: %q is %v pt at weight %v, in none of ui.TypeTitle, ui.TypeLabel, ui.TypeBody or ui.TypeCaption", first.Auth.Mode, settingsTextOf(v), st.Font.Size, st.Font.Weight)
					}
				}
			}
			if texts == 0 {
				t.Errorf("auth %s: Settings shows no text", first.Auth.Mode)
			}
		}
	})
}

// settingsRoot opens Settings as the status item's menu and ⌘, do and
// returns its surface and root view.
func settingsRoot(t *testing.T, app *nsgotest.App, m *model) (*nsgotest.Surface, *nsgotest.View) {
	t.Helper()
	app.Post(func() { openSettings(m.app, m) })
	app.Settle()
	settings := settingsOf(app)
	return settings, settings.Find("id:dingfy-settings")
}

// settingsWindows lists the open surfaces titled Dingfy Settings.
func settingsWindows(app *nsgotest.App) []*nsgotest.Surface {
	var out []*nsgotest.Surface
	for _, s := range app.Surfaces() {
		if s.Config().Title == "Dingfy Settings" {
			out = append(out, s)
		}
	}
	return out
}

// settingsStored is the config Dingfy keeps in storage.
func settingsStored(t *testing.T, app *nsgotest.App) Config {
	t.Helper()
	raw, ok := app.Storage().GetItem("config")
	if !ok {
		t.Fatal("storage holds no config")
	}
	var c Config
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		t.Fatalf("stored config %q: %v", raw, err)
	}
	return c
}

// settingsViews lists v and the views under it in tree order, leaving out
// hidden ones (Style.Hidden) with what they hold.
func settingsViews(v *nsgotest.View) []*nsgotest.View {
	if v == nil || v.Style.Hidden {
		return nil
	}
	out := []*nsgotest.View{v}
	for _, child := range v.Children {
		out = append(out, settingsViews(child)...)
	}
	return out
}

// settingsTexts lists the texts shown in v, v's own included.
func settingsTexts(v *nsgotest.View) []string {
	var out []string
	for _, w := range settingsViews(v) {
		if text := strings.TrimSpace(w.Text); w.Kind == nsgotest.KindText && text != "" {
			out = append(out, text)
		}
	}
	return out
}

// settingsTextOf is the text a view shows, a field's value or else its
// placeholder, for a failure.
func settingsTextOf(v *nsgotest.View) string {
	if v.Kind == nsgotest.KindInput && v.Text == "" {
		return v.Input.Placeholder
	}
	return v.Text
}

// settingsDescribe names v for a failure: its kind, test ID and text.
func settingsDescribe(v *nsgotest.View) string {
	text := []rune(strings.Join(settingsTexts(v), " "))
	if len(text) > 40 {
		text = append(text[:40], '…')
	}
	return fmt.Sprintf("%v view (id %q, text %q)", v.Kind, v.Props.TestID, string(text))
}

// settingsSection is one ui.FormSection as Settings renders it: its outer
// view, its title (the header above the card, nil for none) and its card.
type settingsSection struct {
	title               string
	group, header, card *nsgotest.View
}

// settingsFormCard is how a ui.FormSection's card is styled headless,
// learnt from one rendered on its own in the harness's environment.
func settingsFormCard(t *testing.T) nsgotest.ViewStyle {
	t.Helper()
	probe := nsgotest.Start(t, func(*core.Scope) core.Node {
		return ui.FormSection{TestID: "settings-card-probe", Title: "Probe", Children: []core.Node{ui.FormRow{Title: "Row"}}}
	}, nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}))
	for _, child := range probe.Find("id:settings-card-probe").Children {
		if child.Kind == nsgotest.KindView && len(child.Children) > 0 && child.Style.Background != 0 {
			return child.Style
		}
	}
	t.Fatalf("found no card in a ui.FormSection rendered on its own:\n%s", probe.Dump())
	return nsgotest.ViewStyle{}
}

// settingsIsCard reports whether v is styled as a ui.FormSection's card.
func settingsIsCard(v *nsgotest.View, card nsgotest.ViewStyle) bool {
	return v.Kind == nsgotest.KindView && v.Style.Background == card.Background && v.Style.CornerRadius == card.CornerRadius &&
		v.Style.Corners == card.Corners && v.Style.ContinuousCorners == card.ContinuousCorners && v.Style.Clip == card.Clip
}

// settingsSections finds the ui.FormSection groups under root by their
// cards, each with the header above its card.
func settingsSections(root *nsgotest.View, card nsgotest.ViewStyle) []settingsSection {
	var out []settingsSection
	for _, v := range settingsViews(root) {
		if v == root || v.Parent == nil || !settingsIsCard(v, card) {
			continue
		}
		sec := settingsSection{group: v.Parent, card: v}
		for _, sibling := range v.Parent.Children {
			if sibling == v {
				break
			}
			if sibling.Kind == nsgotest.KindText && sibling.Props.Role == core.RoleHeader {
				sec.title, sec.header = strings.TrimSpace(sibling.Text), sibling
			}
		}
		out = append(out, sec)
	}
	return out
}

// settingsTitles lists the sections' titles, for a failure.
func settingsTitles(sections []settingsSection) []string {
	var out []string
	for _, sec := range sections {
		out = append(out, sec.title)
	}
	return out
}

// settingsSentenceCase reports whether title is in sentence case: the
// first word capitalised and the others in lower case, short acronyms
// such as URL aside.
func settingsSentenceCase(title string) bool {
	words := strings.Fields(title)
	if len(words) == 0 {
		return false
	}
	for i, w := range words {
		if i > 0 && utf8.RuneCountInString(w) <= 5 && strings.ToUpper(w) == w && strings.ToLower(w) != w {
			continue
		}
		first, size := utf8.DecodeRuneInString(w)
		if rest := w[size:]; strings.ToLower(rest) != rest || unicode.IsUpper(first) != (i == 0) {
			return false
		}
	}
	return true
}

// settingsDrawn names what v draws of its own, "" for nothing: a fill,
// rounded corners, a shadow, effects or a backdrop material.
func settingsDrawn(v *nsgotest.View) string {
	switch s := v.Style; {
	case s.Background != 0:
		return fmt.Sprintf("a background (%v)", s.Background)
	case s.CornerRadius != 0 || s.Corners != (core.Corners{}):
		return "rounded corners"
	case s.ShadowColor != 0 || s.ShadowRadius != 0:
		return "a shadow"
	case s.Effects != nil:
		return "effects (shadows, gradients or filters)"
	case s.Material != 0:
		return "a backdrop material"
	}
	return ""
}

// settingsControl reports whether v is a control: a field, a native
// control such as the system switch, or a view that takes presses or is
// a list's row.
func settingsControl(v *nsgotest.View) bool {
	return v.Kind == nsgotest.KindInput || v.Kind == nsgotest.KindNative || v.Events.Pressable() || v.Props.SelectionItem
}

// settingsInControl reports whether v is a control or inside one, below
// root.
func settingsInControl(v, root *nsgotest.View) bool {
	for at := v; at != nil && at != root; at = at.Parent {
		if settingsControl(at) {
			return true
		}
	}
	return false
}

// settingsScrolls reports whether a scroll view holds v, root included.
func settingsScrolls(v, root *nsgotest.View) bool {
	for at := v.Parent; at != nil; at = at.Parent {
		if at.Kind == nsgotest.KindScroll {
			return true
		}
		if at == root {
			return false
		}
	}
	return false
}

// settingsSameRow reports whether a and b share a view below stop: one
// row of stop's card.
func settingsSameRow(a, b, stop *nsgotest.View) bool {
	for at := a.Parent; at != nil && at != stop; at = at.Parent {
		for up := b.Parent; up != nil && up != stop; up = up.Parent {
			if up == at {
				return true
			}
		}
	}
	return false
}

// settingsTypes are ui's type styles Settings sets its text in, and the
// caption at medium weight with which ui.FormSection titles its groups.
var settingsTypes = []struct {
	name  string
	style core.Style
}{
	{"ui.TypeTitle", ui.TypeTitle},
	{"ui.TypeLabel", ui.TypeLabel},
	{"ui.TypeBody", ui.TypeBody},
	{"ui.TypeCaption", ui.TypeCaption},
	{"ui.TypeCaption at medium weight", ui.TypeCaption.Merge(core.Style{FontWeight: ui.Medium})},
}

// settingsTypeOf names the type style st is set in, "" for none: one of
// settingsTypes with st's size and weight.
func settingsTypeOf(st nsgotest.TextStyle) string {
	for _, ty := range settingsTypes {
		weight := ty.style.FontWeight
		if weight == 0 {
			weight = core.FontWeightNormal
		}
		if st.Font.Size == ty.style.FontSize && st.Font.Weight == weight {
			return ty.name
		}
	}
	return ""
}
