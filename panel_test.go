package main

import (
	"errors"
	"math"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

// What panelMessages delivers to the first topic on the second poll cycle,
// at 30 s on the harness clock: the last message the panel shows.
const (
	panelMessageTitle = "Disk full"
	panelMessageBody  = "The test volume is 95% full"
	panelMessageTime  = "00:00:30"
)

// TestPanel covers U-10, the panel shell: the popover material, a size that
// fits the content and a root that draws nothing (DING-1.AC-6); in order a
// header with one status display, the subscriptions list, the last message
// and a Settings… row (AC-7); its type (AC-10); Esc (AC-17); and a live
// change of appearance (AC-18). The subscriptions list is U-11's
// (subscriptionsList): it counts here as one node, and its rows' type and
// colours are U-11's tests, so these hold for today's rows and for U-11's
// ui.List alike.
func TestPanel(t *testing.T) {
	t.Run("DING-1.AC-6: Given the panel, then it opens with Material WindowMaterialPopover, FitContent, HideOnBlur and Height 580 as its cap, and not Transparent", func(t *testing.T) {
		_, _, panel := panelFixture(t, panelMessages(), 2)

		// The surface's recorded opening options: nsgotest keeps Material,
		// HideOnBlur, Height and Transparent, but not FitContent, which the
		// core keeps and acts on itself.
		cfg := panel.Config()
		if cfg.Kind != nsgotest.SurfacePanel {
			t.Errorf("the panel opened as surface kind %v, want a panel (nsgotest.SurfacePanel)", cfg.Kind)
		}
		if cfg.Material != desktop.WindowMaterialPopover {
			t.Errorf("the panel opened on material %v, want desktop.WindowMaterialPopover (%v)", cfg.Material, desktop.WindowMaterialPopover)
		}
		if !cfg.HideOnBlur {
			t.Error("the panel opened without HideOnBlur, want it hidden as it loses the focus")
		}
		if cfg.Height != 580 {
			t.Errorf("the panel opened %v pt tall, want 580 pt, its cap", cfg.Height)
		}
		if cfg.Transparent {
			t.Error("the panel opened Transparent, want the system material behind its content instead")
		}

		// FitContent shows in the layout: the panel's surface, the tree root
		// around id:dingfy-panel, takes its content's height, below the cap
		// with two topics, instead of the 580 pt it opens with.
		root := panel.Find("id:dingfy-panel")
		if root.Parent == nil {
			t.Fatal("id:dingfy-panel has no surface root around it")
		}
		surface, content := root.Parent.Frame.Size.Height, root.Frame.Size.Height
		if surface >= 580 || math.Abs(float64(surface-content)) > 1 {
			t.Errorf("the panel is %v pt tall around content %v pt tall, want FitContent: the panel as tall as its content, below its 580 pt cap", surface, content)
		}
	})

	t.Run("DING-1.AC-6: Given the panel root (id:dingfy-panel), then its style pins Width 360 and sets no Background, CornerRadius, border, Shadows, BackdropFilters or IOS.BackdropMaterial", func(t *testing.T) {
		_, _, panel := panelFixture(t, panelMessages(), 2)
		root := panel.Find("id:dingfy-panel")

		// FitContent fits the width too, to 236 pt for this content, unless
		// the root pins it: the root and the panel around it are 360 pt.
		if w := root.Frame.Size.Width; w != 360 {
			t.Errorf("the panel root is %v pt wide, want 360 pt, pinned", w)
		}
		if root.Parent != nil && root.Parent.Frame.Size.Width != 360 {
			t.Errorf("the panel is %v pt wide, want 360 pt from its root's pinned width", root.Parent.Frame.Size.Width)
		}

		// The material draws the panel's corners, rim, shadow and vibrancy;
		// the root draws none of its own.
		s := root.Style
		if s.Background != 0 {
			t.Errorf("the panel root draws a background %#08x, want none", s.Background)
		}
		if s.CornerRadius != 0 || s.Corners != (core.Corners{}) {
			t.Errorf("the panel root rounds its corners (CornerRadius %v, Corners %+v), want none", s.CornerRadius, s.Corners)
		}
		if s.BorderWidth != 0 || s.Borders != (core.Edges{}) {
			t.Errorf("the panel root draws a border (BorderWidth %v, Borders %+v), want none", s.BorderWidth, s.Borders)
		}
		var shadows, backdrops int
		if s.Effects != nil {
			shadows, backdrops = len(s.Effects.Shadows), len(s.Effects.BackdropFilters)
		}
		if shadows != 0 || s.ShadowColor != 0 || s.ShadowRadius != 0 {
			t.Errorf("the panel root casts %d Shadows (ShadowColor %#08x, ShadowRadius %v), want none", shadows, s.ShadowColor, s.ShadowRadius)
		}
		if backdrops != 0 {
			t.Errorf("the panel root sets %d BackdropFilters, want none", backdrops)
		}
		if s.Material != 0 {
			t.Errorf("the panel root sets IOS.BackdropMaterial %v, want none", s.Material)
		}
	})

	t.Run("DING-1.AC-7: Given the panel, then it shows in order the header (Dingfy and one status display), the subscriptions list, the last message (title, body, time) and a Settings… row, and no counter, hosts and topics line or Status, Updated or Retries row", func(t *testing.T) {
		_, _, panel := panelFixture(t, panelMessages(), 2)
		p := panelShownOf(t, panel)

		// Each part's place in document order, -1 when it is missing.
		place := func(what string, views []*nsgotest.View) int {
			t.Helper()
			if len(views) != 1 {
				t.Errorf("the panel shows %d %s, want 1; its texts are %q", len(views), what, p.ownTexts())
				return -1
			}
			return p.at[views[0]]
		}
		reading := func(want string) func(string) bool { return func(s string) bool { return s == want } }
		title := place("texts reading Dingfy", p.textsReading(reading("Dingfy")))
		status := place("status displays (id:panel-status)", p.withID("panel-status"))
		list := -1
		if p.hasList(t) {
			list = p.at[p.list]
		}
		msgTitle := place("last-message titles reading "+panelMessageTitle, p.textsReading(reading(panelMessageTitle)))
		body := place("last-message bodies reading "+panelMessageBody, p.textsReading(reading(panelMessageBody)))
		times := p.textsReading(reading(panelMessageTime))
		if len(times) == 0 {
			times = p.textsReading(func(s string) bool { return strings.Contains(s, panelMessageTime) })
		}
		when := place("last-message times reading "+panelMessageTime, times)
		settings := place("Settings… rows (id:panel-settings)", p.withID("panel-settings"))

		before := func(a, b int, what string) {
			t.Helper()
			if a >= 0 && b >= 0 && a > b {
				t.Errorf("%s; the panel's texts in order are %q", what, p.ownTexts())
			}
		}
		before(title, list, "the title Dingfy comes after the subscriptions list, want it in the header above")
		before(status, list, "the status display comes after the subscriptions list, want it in the header above")
		before(list, msgTitle, "the last message's title comes before the subscriptions list, want it below")
		before(list, body, "the last message's body comes before the subscriptions list, want it below")
		before(list, when, "the last message's time comes before the subscriptions list, want it below")
		before(msgTitle, body, "the last message's body comes before its title")
		before(msgTitle, settings, "the Settings… row comes before the last message's title, want it last")
		before(body, settings, "the Settings… row comes before the last message's body, want it last")
		before(when, settings, "the Settings… row comes before the last message's time, want it last")
		if settings >= 0 {
			if got := p.textsUnder(p.views[settings]); !slices.Contains(got, "Settings…") {
				t.Errorf("the Settings… row (id:panel-settings) reads %q, want Settings…", got)
			}
		}

		gone := []struct {
			what string
			text *regexp.Regexp
		}{
			{"a counter", regexp.MustCompile(`^\d+$|· messages$`)},
			{"the hosts and topics line", regexp.MustCompile(`^\d+ hosts? · \d+ topics?$`)},
			{"a Status row", regexp.MustCompile(`^Status$`)},
			{"an Updated row", regexp.MustCompile(`(?i)\bupdated\b|waiting for first message`)},
			{"a Retries row", regexp.MustCompile(`(?i)\bretries\b`)},
		}
		for _, v := range p.texts {
			for _, g := range gone {
				if g.text.MatchString(v.Text) {
					t.Errorf("the panel shows %s: %q", g.what, v.Text)
				}
			}
		}
	})

	t.Run("DING-1.AC-7: Given the poller reports Offline after three failed polls, then the header's one status display reads 'Offline, retrying (3)' beside a dot", func(t *testing.T) {
		unreachable := func(*http.Request) (nsgotest.HTTPResponse, error) {
			return nsgotest.HTTPResponse{}, errors.New("ntfy-panel.example cannot be reached")
		}
		app, m, panel := panelFixture(t, unreachable, 3)
		if status, retries := m.status.GetUntracked(), m.retries.GetUntracked(); !strings.HasPrefix(status, "Offline") || retries != 3 {
			t.Fatalf("after three failed polls the poller reports %q with %d retries, want Offline with 3", status, retries)
		}
		light := panelColours(app, m)
		p := panelShownOf(t, panel)

		var display *nsgotest.View
		if displays := p.withID("panel-status"); len(displays) == 1 {
			display = displays[0]
		} else {
			t.Errorf("the panel has %d status displays (id:panel-status), want 1; its texts are %q", len(displays), p.ownTexts())
		}
		if display != nil {
			if got := p.textsUnder(display); !slices.Contains(got, "Offline, retrying (3)") {
				t.Errorf("the status display reads %q, want 'Offline, retrying (3)'", got)
			}
			// The dot: a small round fill, no bigger than 12 pt.
			var dots []*nsgotest.View
			for _, v := range p.viewsUnder(display) {
				w, h := v.Frame.Size.Width, v.Frame.Size.Height
				if v.Kind == nsgotest.KindView && len(v.Children) == 0 && v.Style.Background != 0 &&
					w > 0 && w == h && w <= 12 && v.Style.CornerRadius*2 >= w {
					dots = append(dots, v)
				}
			}
			switch {
			case len(dots) != 1:
				t.Errorf("the status display holds %d dots (a round fill up to 12 pt), want 1 beside its text", len(dots))
			case len(panelRolesOf(dots[0].Style.Background, light)) == 0:
				t.Errorf("the status dot is %#08x, not one of ui.ColorsOf's colours", dots[0].Style.Background)
			}
		}

		// One status display: no other text of the panel tells the state.
		tells := regexp.MustCompile(`(?i)\boffline\b|\bretr(y|ying|ies)\b`)
		for _, v := range p.texts {
			if tells.MatchString(v.Text) && !panelWithin(v, display) {
				t.Errorf("the panel tells the status outside its one status display: %q", v.Text)
			}
		}
	})

	t.Run("DING-1.AC-7: Given the panel, then its section headers read Subscriptions and Last message in sentence case in the muted colour; when the Settings… row is pressed, then Dingfy Settings opens", func(t *testing.T) {
		app, m, panel := panelFixture(t, panelMessages(), 2)
		muted := panelColours(app, m)["Muted"]
		p := panelShownOf(t, panel)

		for _, want := range []string{"Subscriptions", "Last message"} {
			headers := p.textsReading(func(s string) bool { return strings.EqualFold(s, want) })
			if len(headers) != 1 {
				t.Errorf("the panel shows %d section headers reading %q in any case, want 1; its texts are %q", len(headers), want, p.ownTexts())
				continue
			}
			h := headers[0]
			if h.Text != want || h.TextStyle.Transform != 0 {
				t.Errorf("the section header %q shows %q (text transform %d), want %q in sentence case", want, h.Text, h.TextStyle.Transform, want)
			}
			if h.TextStyle.Color != muted {
				t.Errorf("the section header %q is %#08x, want ui.ColorsOf's Muted %#08x", want, h.TextStyle.Color, muted)
			}
		}

		if rows := p.withID("panel-settings"); len(rows) != 1 {
			t.Fatalf("the panel has %d Settings… rows (id:panel-settings), want 1; its texts are %q", len(rows), p.ownTexts())
		}
		panel.Press("id:panel-settings")
		var windows []string
		for _, s := range app.Surfaces() {
			if s.Config().Kind == nsgotest.SurfaceWindow {
				windows = append(windows, s.Config().Title)
			}
		}
		if !slices.Contains(windows, "Dingfy Settings") {
			t.Fatalf("pressing the Settings… row left the windows %q open, want Dingfy Settings among them", windows)
		}
		settingsOf(app).Find("id:dingfy-settings")
	})

	t.Run("DING-1.AC-10: Given the panel, then every text is in ui.TypeTitle, ui.TypeLabel, ui.TypeBody or ui.TypeCaption", func(t *testing.T) {
		_, _, panel := panelFixture(t, panelMessages(), 2)
		p := panelShownOf(t, panel)
		p.hasList(t)
		if len(p.texts) == 0 {
			t.Fatal("the panel shows no text of its own")
		}

		// A type is its size on its line height; the weight may vary within
		// one, as sectionHeader sets the caption type in medium.
		types := []core.Style{ui.TypeTitle, ui.TypeLabel, ui.TypeBody, ui.TypeCaption}
		for _, v := range p.texts {
			s := v.TextStyle
			if !slices.ContainsFunc(types, func(ty core.Style) bool {
				return s.Font.Size == ty.FontSize && s.LineHeight == ty.LineHeight
			}) {
				t.Errorf("%q is %v pt on a %v pt line, want ui.TypeTitle (15/20), ui.TypeLabel or ui.TypeBody (13/18) or ui.TypeCaption (12/16)", v.Text, s.Font.Size, s.LineHeight)
			}
		}

		// The app's name is the header's title, in ui.TypeTitle.
		names := p.textsReading(func(s string) bool { return s == "Dingfy" })
		if len(names) == 0 {
			t.Errorf("the panel shows no title reading Dingfy; its texts are %q", p.ownTexts())
		}
		for _, v := range names {
			s, want := v.TextStyle, ui.TypeTitle
			if s.Font.Size != want.FontSize || s.LineHeight != want.LineHeight || s.Font.Weight != want.FontWeight {
				t.Errorf("Dingfy is %v pt on a %v pt line at weight %v, want ui.TypeTitle: %v pt on %v pt at weight %v", s.Font.Size, s.LineHeight, s.Font.Weight, want.FontSize, want.LineHeight, want.FontWeight)
			}
		}
	})

	t.Run("DING-1.AC-17: Given the panel is open, when Esc is pressed, then the panel hides", func(t *testing.T) {
		_, m, panel := panelFixture(t, nil, 1)
		panel.Key("escape")
		if m.panel.Closed() {
			t.Fatal("Esc closed the panel for good, want it hidden, to show again from the status item")
		}
		if m.panel.Visible() {
			t.Error("the panel still shows after Esc, want it hidden")
		}
	})

	t.Run("DING-1.AC-18: Given the panel open in light, when the appearance turns dark, then its texts take ui.ColorsOf's dark colours without reopening", func(t *testing.T) {
		app, m, panel := panelFixture(t, panelMessages(), 2)
		light := panelColours(app, m)
		before := panelShownOf(t, panel)
		before.hasList(t)
		if len(before.texts) == 0 {
			t.Fatal("the panel shows no text of its own")
		}
		roles := make([][]string, len(before.texts))
		for i, v := range before.texts {
			if roles[i] = panelRolesOf(v.TextStyle.Color, light); len(roles[i]) == 0 {
				t.Errorf("%q is %#08x in light, not one of ui.ColorsOf's colours", v.Text, v.TextStyle.Color)
			}
		}

		// The system appearance turns dark, as macOS reports it.
		app.SetEnvironment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, Dark: true})
		dark := panelColours(app, m)
		if dark["Text"] == light["Text"] {
			t.Fatalf("ui.ColorsOf's Text is %#08x in both appearances: the appearance did not turn dark", dark["Text"])
		}
		if panelOf(app) != panel || !m.panel.Visible() {
			t.Fatal("the panel closed, reopened or hid as the appearance changed, want it open throughout")
		}
		after := panelShownOf(t, panel)
		if got, want := after.ownTexts(), before.ownTexts(); !slices.Equal(got, want) {
			t.Fatalf("the panel's texts changed with the appearance: %q, then %q", want, got)
		}
		for i, v := range after.texts {
			if len(roles[i]) == 0 {
				continue
			}
			if !slices.ContainsFunc(roles[i], func(r string) bool { return dark[r] == v.TextStyle.Color }) {
				t.Errorf("%q is %#08x in dark, want ui.ColorsOf's dark %s %#08x, as it was %s in light", v.Text, v.TextStyle.Color, roles[i][0], dark[roles[i][0]], strings.Join(roles[i], " or "))
			}
		}
	})
}

// panelFixtureHost is one fake host with two public test topics, so the
// subscriptions list has two rows and the lowest view holding both is the
// list.
func panelFixtureHost() Host {
	return Host{Server: "https://ntfy-panel.example", Topics: []string{"panel-alerts", "panel-builds"}, Auth: Auth{Mode: "none"}}
}

// panelMessages answers the first fetch with a message the poller takes
// only as its baseline, then the next with one on the first topic, the
// selected one, titled panelMessageTitle, which the panel shows as its last
// message.
func panelMessages() nsgotest.HTTPHandler {
	replies := map[string]string{
		"":           `{"id":"panel-base","event":"message","topic":"panel-alerts","title":"Baseline","message":"Taken as the baseline"}`,
		"panel-base": `{"id":"panel-disk","event":"message","topic":"panel-alerts","title":"` + panelMessageTitle + `","message":"` + panelMessageBody + `"}`,
	}
	return func(r *http.Request) (nsgotest.HTTPResponse, error) {
		body := replies[r.URL.Query().Get("since")]
		if body != "" {
			body += "\n"
		}
		return nsgotest.HTTPResponse{Body: []byte(body)}, nil
	}
}

// panelFixture starts Dingfy on panelFixtureHost with answer as the fake
// ntfy's (nil answers 200 with no message), lets the poller end cycle n,
// 30 s apart on the harness clock, and opens the panel with a primary click
// on the status item. It returns the app, its model and the panel.
func panelFixture(t *testing.T, answer nsgotest.HTTPHandler, n int64) (*nsgotest.App, *model, *nsgotest.Surface) {
	t.Helper()
	host := panelFixtureHost()
	app, m, _ := startDingfy(t, Config{Hosts: []Host{host}}, func(h *harness) {
		if answer != nil {
			h.fake.answer(host.Server, answer)
		}
	})
	for cycle := int64(2); cycle <= n; cycle++ {
		app.Advance(30 * time.Second)
		waitCycles(t, app, m, cycle)
	}
	app.ClickTrayIndex(0, core.MouseButtonLeft)
	if !m.panel.Visible() {
		t.Fatal("a primary click on the status item did not show the panel")
	}
	return app, m, panelOf(app)
}

// panelColours is ui.ColorsOf's palette where Dingfy runs, read on the UI
// thread, by role: Text, Muted, Faint, Accent, Danger and the rest of
// ui.Palette.
func panelColours(app *nsgotest.App, m *model) map[string]core.Color {
	var palette ui.Palette
	app.Post(func() { palette = ui.ColorsOf(m.app).Now() })
	app.Settle()
	roles := map[string]core.Color{}
	v := reflect.ValueOf(palette)
	for i := range v.NumField() {
		if c, ok := v.Field(i).Interface().(core.Color); ok {
			roles[v.Type().Field(i).Name] = c
		}
	}
	return roles
}

// panelRolesOf names, sorted, the roles of palette whose colour is c.
func panelRolesOf(c core.Color, palette map[string]core.Color) []string {
	var out []string
	for role, rc := range palette {
		if rc != 0 && rc == c {
			out = append(out, role)
		}
	}
	slices.Sort(out)
	return out
}

// panelShown is the panel's content as a person reads it: its views in
// document order, hidden ones left out; the subscriptions list as one node,
// the lowest view holding every topic-<key> row, whatever U-11 builds the
// list from; and the panel's own texts, the non-empty ones outside that
// list.
type panelShown struct {
	root, list *nsgotest.View
	rows       int
	views      []*nsgotest.View
	at         map[*nsgotest.View]int
	texts      []*nsgotest.View
}

// panelShownOf reads the content of panel, from its root id:dingfy-panel.
func panelShownOf(t *testing.T, panel *nsgotest.Surface) panelShown {
	t.Helper()
	p := panelShown{root: panel.Find("id:dingfy-panel"), at: map[*nsgotest.View]int{}}
	var paths [][]*nsgotest.View
	var path []*nsgotest.View
	var walk func(v *nsgotest.View)
	walk = func(v *nsgotest.View) {
		if v.Style.Hidden {
			return
		}
		p.at[v] = len(p.views)
		p.views = append(p.views, v)
		path = append(path, v)
		if strings.HasPrefix(v.Props.TestID, "topic-") {
			paths = append(paths, slices.Clone(path))
		}
		for _, c := range v.Children {
			walk(c)
		}
		path = path[:len(path)-1]
	}
	walk(p.root)
	p.rows = len(paths)
	if len(paths) > 1 {
		for depth, v := range paths[0] {
			if !slices.ContainsFunc(paths[1:], func(other []*nsgotest.View) bool {
				return depth >= len(other) || other[depth] != v
			}) {
				p.list = v
				continue
			}
			break
		}
	}
	for _, v := range p.views {
		if v.Kind == nsgotest.KindText && strings.TrimSpace(v.Text) != "" && !panelWithin(v, p.list) {
			p.texts = append(p.texts, v)
		}
	}
	return p
}

// hasList reports whether the subscriptions list shows as one node below
// the root, failing the test when it does not.
func (p panelShown) hasList(t *testing.T) bool {
	t.Helper()
	if p.list == nil || p.list == p.root {
		t.Errorf("the panel shows no subscriptions list as one node: its %d topic-<key> rows share no view below the panel root", p.rows)
		return false
	}
	return true
}

// withID returns the views with the test ID id, in document order.
func (p panelShown) withID(id string) []*nsgotest.View {
	var out []*nsgotest.View
	for _, v := range p.views {
		if v.Props.TestID == id {
			out = append(out, v)
		}
	}
	return out
}

// textsReading returns the panel's own texts whose text match accepts.
func (p panelShown) textsReading(match func(string) bool) []*nsgotest.View {
	var out []*nsgotest.View
	for _, v := range p.texts {
		if match(v.Text) {
			out = append(out, v)
		}
	}
	return out
}

// viewsUnder returns the views inside v, in document order.
func (p panelShown) viewsUnder(v *nsgotest.View) []*nsgotest.View {
	var out []*nsgotest.View
	for _, w := range p.views {
		if w != v && panelWithin(w, v) {
			out = append(out, w)
		}
	}
	return out
}

// textsUnder returns what the non-empty texts inside v read.
func (p panelShown) textsUnder(v *nsgotest.View) []string {
	var out []string
	for _, w := range p.viewsUnder(v) {
		if w.Kind == nsgotest.KindText && strings.TrimSpace(w.Text) != "" {
			out = append(out, w.Text)
		}
	}
	return out
}

// ownTexts returns what the panel's own texts read, in document order.
func (p panelShown) ownTexts() []string {
	out := make([]string, 0, len(p.texts))
	for _, v := range p.texts {
		out = append(out, v.Text)
	}
	return out
}

// panelWithin reports whether v is ancestor or sits inside it; nothing is
// within a nil ancestor.
func panelWithin(v, ancestor *nsgotest.View) bool {
	if ancestor == nil {
		return false
	}
	for ; v != nil; v = v.Parent {
		if v == ancestor {
			return true
		}
	}
	return false
}
