package main

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

// TestPanelList covers the panel's subscriptions list (DING-1.AC-8, AC-9,
// AC-6 and AC-10): a single-selection ui.List with the test ID
// subscriptions inside the panel's root (id:dingfy-panel), one row per
// topic around id:topic-<key> showing the topic and its count, chosen by a
// click or the arrow keys with the panel's last message following
// m.selected, rebuilt at once from an applied config, and the one part of
// the panel that scrolls.
//
// The tests hold whatever shell panel.go draws around the list: they find
// the list and its rows by test ID, never by position or kind, and read
// "the last message follows" as m.selected plus the panel showing the
// title and body of the selected topic's last message, delivered through
// the fake ntfy as behaviour_test.go delivers messages. Scrolling is read
// from nsgotest's view model: a view's Kind (KindScroll), a scroll view's
// Content against its Frame, its Offset after Surface.Scroll, and the
// root's Frame.
func TestPanelList(t *testing.T) {
	t.Run("DING-1.AC-8: Given three topics, then the subscriptions show as a ui.List with a single-selection ui.Selection in the list's standard selected look and no custom tint, dot or button in a row", func(t *testing.T) {
		server := "https://list-look.example"
		app, m, keys := panelListStartThree(t, server)
		panel := panelListOpenPanel(t, app, m)
		// ui.List's own look for a selected row is a fill of the text
		// colour at 10 %; the other rows have none.
		var standard core.Color
		app.Post(func() { standard = ui.Alpha(ui.ColorsOf(m.app).Text(), 0.1) })
		app.Settle()
		if got := m.selected.GetUntracked(); got != keys[0] {
			t.Fatalf("as the panel opens m.selected is %q, want the first topic %q", got, keys[0])
		}

		for _, key := range keys {
			row, option := panelListRowOf(t, panel, key)
			selected := key == keys[0]
			if !option {
				t.Errorf("row %s is no row of a ui.List: no option is around id:topic-%s", key, key)
			} else if row.Props.Selected != selected {
				t.Errorf("row %s reports selected=%v, want %v", key, row.Props.Selected, selected)
			}
			fill := row.Style.Background
			if selected && fill != standard {
				t.Errorf("the selected row %s is filled %#08x, want the list's standard selected look %#08x (the text colour at 10 %%), no custom tint", key, uint32(fill), uint32(standard))
			}
			if !selected && fill&0xff != 0 {
				t.Errorf("the unselected row %s is filled %#08x, want no fill", key, uint32(fill))
			}
			for _, what := range panelListDrawsIn(row) {
				t.Errorf("row %s draws %s; a row shows only its topic and its count", key, what)
			}
		}

		list := panelListFind(t, panel)
		if list.Props.Role != core.RoleListbox {
			t.Errorf("the subscriptions list does not report the listbox role a ui.List with a Selection reports")
		}
		options := panel.Query("id:subscriptions >> role:option")
		if len(options) != len(keys) {
			t.Fatalf("the list shows %d rows, want one per topic, %d", len(options), len(keys))
		}
		slices.SortFunc(options, func(a, b *nsgotest.View) int {
			return cmp.Compare(panelListOffsetIn(a, list).Y, panelListOffsetIn(b, list).Y)
		})
		for i, opt := range options {
			if got := panelListKeyIn(opt); got != keys[i] {
				t.Errorf("row %d of the list shows %q, want %q, in config order", i, got, keys[i])
			}
		}
		if got := panelListSelectedKeys(panel); len(got) != 1 || got[0] != keys[0] {
			t.Errorf("the list shows %q selected, want only the first topic %q", got, keys[0])
		}
		// No ring wraps the list or its selected row: a macOS popover
		// shows the one filled selection pill, and ui.List's
		// FocusVisible container ring and row Focus outline would
		// draw a second line around each. Focus the list the
		// keyboard's way, so a ring had its chance to draw.
		panel.Focus("id:subscriptions")
		app.Settle()
		for v := panelListFind(t, panel); v != nil; v = v.Parent {
			if v.Style.Outline.Width != 0 || v.Style.BorderWidth != 0 {
				t.Errorf("view %d (test ID %q) at or wrapping the subscriptions list rings it (outline %v pt %#08x, border %v pt); the list shows no container ring", v.ID, v.Props.TestID, v.Style.Outline.Width, uint32(v.Style.Outline.Color), v.Style.BorderWidth)
			}
			if v.Props.TestID == "dingfy-panel" {
				break
			}
		}
		if row, _ := panelListRowOf(t, panel, keys[0]); row.Style.Outline.Width != 0 {
			t.Errorf("the selected row rings (outline %v pt %#08x); the filled pill is the only selection look", row.Style.Outline.Width, uint32(row.Style.Outline.Color))
		}
		// A ⌘-click adds a row to a multiple selection; a selection of one
		// chooses the clicked row alone.
		panel.PressWith("id:topic-"+keys[2], core.Modifiers{Platform: true})
		app.Settle()
		if got := panelListSelectedKeys(panel); len(got) != 1 || got[0] != keys[2] {
			t.Errorf("after a ⌘-click on %s the list shows %q selected, want only %q: a selection of one", keys[2], got, keys[2])
		}
		if got := m.selected.GetUntracked(); got != keys[2] {
			t.Errorf("after a ⌘-click on %s m.selected is %q, want %q", keys[2], got, keys[2])
		}
	})

	t.Run("DING-1.AC-8: Given the list has the keyboard, when Down and then Up are pressed, then the selection moves to the next topic and back and the last message follows it", func(t *testing.T) {
		server := "https://list-keys.example"
		app, m, keys := panelListStartThree(t, server)
		panel := panelListOpenPanel(t, app, m)
		panelListCheckFollows(t, panel, m, server, "alerts")

		// The list takes the arrow keys while it has the keyboard focus:
		// the panel may give it the focus as it opens, else Tab reaches it.
		panelListFind(t, panel)
		panel.Focus("id:subscriptions")
		if !panel.Find("id:subscriptions").Focused {
			t.Fatal("the subscriptions list does not have the keyboard focus")
		}

		panel.Key("down")
		app.Settle()
		panelListCheckFollows(t, panel, m, server, "builds")
		if got := panelListSelectedKeys(panel); len(got) != 1 || got[0] != keys[1] {
			t.Errorf("after Down the list shows %q selected, want only the next topic %q", got, keys[1])
		}

		panel.Key("up")
		app.Settle()
		panelListCheckFollows(t, panel, m, server, "alerts")
		if got := panelListSelectedKeys(panel); len(got) != 1 || got[0] != keys[0] {
			t.Errorf("after Down and Up the list shows %q selected, want only the first topic %q again", got, keys[0])
		}
	})

	t.Run("DING-1.AC-8: Given focus Tabbed to the Settings row and the panel closed and reopened, then the list has the keyboard again with no manual focus and Down moves the selection", func(t *testing.T) {
		server := "https://list-reopen.example"
		app, m, keys := panelListStartThree(t, server)
		panel := panelListOpenPanel(t, app, m)
		panelListCheckFollows(t, panel, m, server, "alerts")

		// Tab from the list (the panel's first stop) to its only other
		// stop, the Settings row, as a person does.
		panel.Key("tab")
		app.Settle()
		if !panel.Find("id:panel-settings").Focused {
			t.Fatalf("Tab did not move the focus to the Settings row; the panel shows %q", panel.Texts())
		}
		panel.Key("escape")
		app.Settle()
		if m.panel.Visible() {
			t.Fatal("Esc did not hide the panel")
		}

		// Reopen as a person does, and never focus the list by hand:
		// the panel becoming visible must give it the keyboard.
		panel = panelListOpenPanel(t, app, m)
		if !panel.Find("id:subscriptions").Focused {
			t.Fatal("on reopen the subscriptions list does not have the keyboard focus: focus-on-open fired only with nothing focused, leaving the arrows dead")
		}
		panel.Key("down")
		app.Settle()
		panelListCheckFollows(t, panel, m, server, "builds")
		if got := panelListSelectedKeys(panel); len(got) != 1 || got[0] != keys[1] {
			t.Errorf("after reopen and Down the list shows %q selected, want only the next topic %q", got, keys[1])
		}
	})

	t.Run("DING-1.AC-8: Given a row is clicked, then that topic is selected and its last message shows", func(t *testing.T) {
		server := "https://list-click.example"
		app, m, keys := panelListStartThree(t, server)
		panel := panelListOpenPanel(t, app, m)

		panel.Press("id:topic-" + keys[2])
		app.Settle()
		panelListCheckFollows(t, panel, m, server, "deploys")
		panelListFind(t, panel)
		if got := panelListSelectedKeys(panel); len(got) != 1 || got[0] != keys[2] {
			t.Errorf("after a click on %s the list shows %q selected, want only %q", keys[2], got, keys[2])
		}
	})

	t.Run("DING-1.AC-8: Given two hosts, then each row shows 'host · topic' with its count right-aligned; given one host, then the bare topic", func(t *testing.T) {
		// The same topic on both hosts, so only the host tells the rows apart.
		a := Host{Server: "https://list-a.example", Topics: []string{"alerts"}, Auth: Auth{Mode: "none"}}
		b := Host{Server: "https://list-b.example", Topics: []string{"alerts", "builds"}, Auth: Auth{Mode: "none"}}
		app, m, _ := startDingfy(t, Config{Hosts: []Host{a, b}}, func(h *harness) {
			h.fake.answer(a.Server, behSinceAnswer(map[string][]byte{
				"":    behMessages("alerts", "a-0"),
				"a-0": behMessages("alerts", "a-1", "a-2"),
			}))
			h.fake.answer(b.Server, behSinceAnswer(map[string][]byte{
				"":    behMessages("builds", "b-0"),
				"b-0": behMessages("builds", "b-1"),
			}))
		})
		app.Advance(30 * time.Second)
		waitCycles(t, app, m, 2)
		panel := panelListOpenPanel(t, app, m)
		for _, row := range []struct{ key, label, count string }{
			{stateKey(a.Server, "alerts"), "list-a.example · alerts", "2"},
			{stateKey(b.Server, "alerts"), "list-b.example · alerts", "0"},
			{stateKey(b.Server, "builds"), "list-b.example · builds", "1"},
		} {
			panelListCheckRow(t, panel, row.key, row.label, row.count)
		}

		// Started after the two-host app is done with: topic states are
		// global, and this start resets them.
		c := Host{Server: "https://list-c.example", Topics: []string{"alerts", "builds"}, Auth: Auth{Mode: "none"}}
		oneApp, oneModel, _ := startDingfy(t, Config{Hosts: []Host{c}})
		onePanel := panelListOpenPanel(t, oneApp, oneModel)
		for _, topic := range c.Topics {
			panelListCheckRow(t, onePanel, stateKey(c.Server, topic), topic, "0")
		}
	})

	t.Run("DING-1.AC-9: Given the panel is open, when a config replacing topic alpha with beta is applied through m.applyConfig, then the list shows beta and not alpha and the selection is the first topic, without restarting", func(t *testing.T) {
		server := "https://list-apply.example"
		alpha, beta, delta := stateKey(server, "alpha"), stateKey(server, "beta"), stateKey(server, "delta")
		app, m, _ := startDingfy(t, Config{Hosts: []Host{{Server: server, Topics: []string{"alpha", "delta"}, Auth: Auth{Mode: "none"}}}})
		panel := panelListOpenPanel(t, app, m)
		if !panel.Exists("id:topic-"+alpha) || !panel.Exists("id:topic-"+delta) {
			t.Fatalf("before the change the panel shows no rows id:topic-%s and id:topic-%s; it shows %q", alpha, delta, panel.Texts())
		}
		// Away from the first topic, so the change has a selection to move.
		panel.Press("id:topic-" + delta)
		app.Settle()
		if got := m.selected.GetUntracked(); got != delta {
			t.Fatalf("after a click on delta m.selected is %q, want %q", got, delta)
		}
		opened := panel.Config().ID

		app.Post(func() {
			m.applyConfig(Config{Hosts: []Host{{Server: server, Topics: []string{"beta", "delta"}, Auth: Auth{Mode: "none"}}}})
		})
		app.Settle()

		if !m.panel.Visible() || panelOf(app).Config().ID != opened {
			t.Error("the panel closed or another one opened: the change must show in the panel that is open")
		}
		if !panel.Exists("id:topic-" + beta) {
			t.Errorf("after the change the panel shows no row for beta (id:topic-%s): the rows are stale", beta)
		}
		if panel.Exists("id:topic-" + alpha) {
			t.Errorf("after the change the panel still shows alpha's row (id:topic-%s): the rows are stale", alpha)
		}
		if got := m.selected.GetUntracked(); got != beta {
			t.Errorf("after the change m.selected is %q, want the first topic %q", got, beta)
		}

		list := panelListFind(t, panel)
		var texts []string
		for _, v := range panelListViewsIn(list) {
			if v.Kind == nsgotest.KindText {
				texts = append(texts, strings.TrimSpace(v.Text))
			}
		}
		if !slices.Contains(texts, "beta") || slices.ContainsFunc(texts, func(s string) bool { return strings.Contains(s, "alpha") }) {
			t.Errorf("after the change the list shows %q, want beta and no alpha", texts)
		}
		if got := panelListSelectedKeys(panel); len(got) != 1 || got[0] != beta {
			t.Errorf("after the change the list shows %q selected, want only the first topic %q", got, beta)
		}
	})

	t.Run("DING-1.AC-6: Given 30 topics, then only the subscriptions list scrolls and the panel root does not", func(t *testing.T) {
		server := "https://list-thirty.example"
		topics := make([]string, 30)
		for i := range topics {
			topics[i] = fmt.Sprintf("topic-%02d", i+1)
		}
		app, m, _ := startDingfy(t, Config{Hosts: []Host{{Server: server, Topics: topics, Auth: Auth{Mode: "none"}}}})
		panel := panelListOpenPanel(t, app, m)
		root := panel.Find("id:dingfy-panel")
		top := root
		for top.Parent != nil {
			top = top.Parent
		}
		var scrolls []*nsgotest.View
		for _, v := range append([]*nsgotest.View{top}, panelListViewsIn(top)...) {
			if v.Kind == nsgotest.KindScroll {
				scrolls = append(scrolls, v)
			}
		}
		if !panel.Exists("id:dingfy-panel >> id:subscriptions") {
			t.Fatalf("no ui.List: with 30 topics the panel holds no subscriptions list (id:subscriptions) to scroll, and %d scroll views", len(scrolls))
		}
		list := panelListFind(t, panel)

		var own *nsgotest.View
		for _, s := range scrolls {
			if panelListIsWithin(s, list) {
				if own == nil {
					own = s
				}
				continue
			}
			t.Errorf("a scroll view outside the subscriptions list (view %d, test ID %q) scrolls the panel; only the list may", s.ID, s.Props.TestID)
		}
		for v := root; v != nil; v = v.Parent {
			if v.Kind == nsgotest.KindScroll {
				t.Errorf("the panel root scrolls: view %d at or around id:dingfy-panel is a scroll view", v.ID)
			}
		}
		if own == nil {
			t.Fatal("the subscriptions list holds no scroll view: its 30 rows cannot scroll")
		}
		if own.Content.Height <= own.Frame.Size.Height {
			t.Fatalf("the list's 30 rows take %v pt and fit its %v pt: at 30 topics the list must be shorter than its rows and scroll", own.Content.Height, own.Frame.Size.Height)
		}
		if h := root.Frame.Size.Height; h > 580.5 {
			t.Errorf("the panel root is %v pt tall, past the panel's 580 pt cap", h)
		}
		for _, c := range root.Children {
			if c.Style.Hidden {
				continue
			}
			if end := c.Frame.Origin.Y + c.Frame.Size.Height; end > root.Frame.Size.Height+0.5 {
				t.Errorf("view %d (test ID %q) in the panel root ends at %v pt, past the root's %v pt: the root's content overflows", c.ID, c.Props.TestID, end, root.Frame.Size.Height)
			}
		}

		rootFrame := root.Frame
		kids := make([]core.Bounds, len(root.Children))
		for i, c := range root.Children {
			kids[i] = c.Frame
		}
		scroll := fmt.Sprintf("view:%d", own.ID)
		panel.Scroll(scroll, 120)
		app.Settle()
		if got := panel.Find(scroll).Offset.Y; got <= 0 {
			t.Errorf("the list did not scroll: its offset is %v pt", got)
		}
		after := panel.Find("id:dingfy-panel")
		if after.Frame != rootFrame {
			t.Errorf("the panel root went from %v to %v as the list scrolled; it stays put", rootFrame, after.Frame)
		}
		for i, c := range after.Children {
			if i < len(kids) && c.Frame != kids[i] {
				t.Errorf("view %d (test ID %q) in the panel root moved from %v to %v as the list scrolled", c.ID, c.Props.TestID, kids[i], c.Frame)
			}
		}
	})

	t.Run("DING-1.AC-10: Given the list, then every text in its rows is in a ui.Type style", func(t *testing.T) {
		a := Host{Server: "https://list-type-a.example", Topics: []string{"alerts", "builds"}, Auth: Auth{Mode: "none"}}
		b := Host{Server: "https://list-type-b.example", Topics: []string{"deploys"}, Auth: Auth{Mode: "none"}}
		app, m, _ := startDingfy(t, Config{Hosts: []Host{a, b}})
		panel := panelListOpenPanel(t, app, m)
		texts := 0
		for _, key := range []string{stateKey(a.Server, "alerts"), stateKey(a.Server, "builds"), stateKey(b.Server, "deploys")} {
			row, _ := panelListRowOf(t, panel, key)
			for _, v := range append([]*nsgotest.View{row}, panelListViewsIn(row)...) {
				if v.Kind != nsgotest.KindText {
					continue
				}
				texts++
				styles := []nsgotest.TextStyle{v.TextStyle}
				for _, span := range v.Spans {
					styles = append(styles, span.Style)
				}
				for _, s := range styles {
					if panelListTypeName(s) == "" {
						t.Errorf("row %s: %q is set in %v pt, weight %v, line height %v; want ui.TypeTitle, ui.TypeLabel, ui.TypeBody or ui.TypeCaption", key, v.Text, s.Font.Size, s.Font.Weight, s.LineHeight)
					}
				}
			}
		}
		if texts == 0 {
			t.Error("the rows show no text")
		}
		// A Tailwind text-size class sets no ui.Type style, even where its
		// size happens to match one.
		for _, class := range panelListSizeClassesIn(t, "panel_list.go") {
			t.Errorf("%s: a Tailwind text-size class, not a ui.Type style", class)
		}
	})
}

// panelListTopics are the three topics of panelListStartThree, in config
// order.
var panelListTopics = []string{"alerts", "builds", "deploys"}

// panelListStartThree starts Dingfy with one host on server subscribed to
// panelListTopics and has the fake ntfy deliver one message to each: the
// first fetch brings a baseline, never shown, and the next cycle one
// message per topic, titled T-<topic>-1 with the body body-<topic>-1. It
// returns the topics' keys in config order.
func panelListStartThree(t *testing.T, server string) (*nsgotest.App, *model, []string) {
	t.Helper()
	var next []byte
	var keys []string
	for _, topic := range panelListTopics {
		next = append(next, behMessages(topic, topic+"-1")...)
		keys = append(keys, stateKey(server, topic))
	}
	host := Host{Server: server, Topics: slices.Clone(panelListTopics), Auth: Auth{Mode: "none"}}
	app, m, _ := startDingfy(t, Config{Hosts: []Host{host}}, func(h *harness) {
		h.fake.answer(server, behSinceAnswer(map[string][]byte{
			"":       behMessages(panelListTopics[0], "base-0"),
			"base-0": next,
		}))
	})
	app.Advance(30 * time.Second)
	waitCycles(t, app, m, 2)
	return app, m, keys
}

// panelListOpenPanel opens the panel as a person does, with a primary click
// on the status item, and returns it.
func panelListOpenPanel(t *testing.T, app *nsgotest.App, m *model) *nsgotest.Surface {
	t.Helper()
	if !m.panel.Visible() {
		app.ClickTrayIndex(0, core.MouseButtonLeft)
	}
	if !m.panel.Visible() {
		t.Fatal("a primary click on the status item did not open the panel")
	}
	return panelOf(app)
}

// panelListCheckFollows checks that topic of server is the selection
// (m.selected) and that the panel shows its last message, title and body,
// and no other topic's of panelListTopics.
func panelListCheckFollows(t *testing.T, panel *nsgotest.Surface, m *model, server, topic string) {
	t.Helper()
	if got, want := m.selected.GetUntracked(), stateKey(server, topic); got != want {
		t.Errorf("m.selected is %q, want %q", got, want)
	}
	for _, other := range panelListTopics {
		title, body := "text:T-"+other+"-1", "text:body-"+other+"-1"
		switch {
		case other == topic && !(panel.Exists(title) && panel.Exists(body)):
			t.Errorf("with %s selected the panel does not show its last message (%s, %s); it shows %q", topic, title, body, panel.Texts())
		case other != topic && (panel.Exists(title) || panel.Exists(body)):
			t.Errorf("with %s selected the panel still shows %s's last message (%s)", topic, other, title)
		}
	}
}

// panelListFind returns the subscriptions list, the view with the test ID
// subscriptions inside the panel's root, failing the test when there is
// none.
func panelListFind(t *testing.T, panel *nsgotest.Surface) *nsgotest.View {
	t.Helper()
	const selector = "id:dingfy-panel >> id:subscriptions"
	if !panel.Exists(selector) {
		t.Fatalf("no ui.List: the panel (id:dingfy-panel) holds no subscriptions list (id:subscriptions)")
	}
	return panel.Find(selector)
}

// panelListRowOf returns topic key's row, the list's option around
// id:topic-<key>, with option true. With no option around it, it returns
// the view that holds id:topic-<key>, so a test can still say what that row
// draws.
func panelListRowOf(t *testing.T, panel *nsgotest.Surface, key string) (row *nsgotest.View, option bool) {
	t.Helper()
	selector := "id:topic-" + key
	if !panel.Exists(selector) {
		t.Fatalf("the panel shows no row %s; it shows %q", selector, panel.Texts())
	}
	v := panel.Find(selector)
	if opt := panelListOptionOf(v); opt != nil {
		return opt, true
	}
	if v.Parent != nil {
		return v.Parent, false
	}
	return v, false
}

// panelListOptionOf returns the option at or around v, the row a ui.List
// draws, or nil.
func panelListOptionOf(v *nsgotest.View) *nsgotest.View {
	for p := v; p != nil; p = p.Parent {
		if p.Props.Role == core.RoleOption {
			return p
		}
	}
	return nil
}

// panelListViewsIn returns the views shown inside v, v aside, in tree order.
func panelListViewsIn(v *nsgotest.View) []*nsgotest.View {
	var out []*nsgotest.View
	for _, c := range v.Children {
		if c.Style.Hidden {
			continue
		}
		out = append(out, c)
		out = append(out, panelListViewsIn(c)...)
	}
	return out
}

// panelListDrawsIn lists what a row draws besides its texts: a button, or a
// fill, a border or a picture on a view inside it, as a status dot or a
// custom tint is drawn.
func panelListDrawsIn(row *nsgotest.View) []string {
	var out []string
	for _, v := range panelListViewsIn(row) {
		switch {
		case v.Props.Role == core.RoleButton || v.Events.Pressable():
			out = append(out, fmt.Sprintf("a button (%v, test ID %q)", v.Kind, v.Props.TestID))
		case v.Style.Background&0xff != 0:
			out = append(out, fmt.Sprintf("a fill %#08x on a %v, as a dot or a tint", uint32(v.Style.Background), v.Kind))
		case v.Style.BorderWidth > 0:
			out = append(out, fmt.Sprintf("a border on a %v", v.Kind))
		case v.Kind == nsgotest.KindImage || v.Kind == nsgotest.KindCanvas || v.Kind == nsgotest.KindShader:
			out = append(out, fmt.Sprintf("a picture (%v), as a dot or an icon", v.Kind))
		}
	}
	return out
}

// panelListSelectedKeys returns the keys of the rows the subscriptions list
// shows selected: its options that report Selected, each read from the
// id:topic-<key> in it.
func panelListSelectedKeys(panel *nsgotest.Surface) []string {
	var keys []string
	for _, opt := range panel.Query("id:subscriptions >> role:option") {
		if opt.Props.Selected {
			keys = append(keys, panelListKeyIn(opt))
		}
	}
	return keys
}

// panelListKeyIn returns the key of the id:topic-<key> at or inside v, ""
// for none.
func panelListKeyIn(v *nsgotest.View) string {
	for _, c := range append([]*nsgotest.View{v}, panelListViewsIn(v)...) {
		if key, ok := strings.CutPrefix(c.Props.TestID, "topic-"); ok {
			return key
		}
	}
	return ""
}

// panelListOffsetIn is where v sits in ancestor: the origins of v and of
// the views between them, added up.
func panelListOffsetIn(v, ancestor *nsgotest.View) core.Point {
	var at core.Point
	for ; v != nil && v != ancestor; v = v.Parent {
		at.X += v.Frame.Origin.X
		at.Y += v.Frame.Origin.Y
	}
	return at
}

// panelListIsWithin reports whether v is ancestor or inside it.
func panelListIsWithin(v, ancestor *nsgotest.View) bool {
	for p := v; p != nil; p = p.Parent {
		if p == ancestor {
			return true
		}
	}
	return false
}

// panelListCheckRow checks that topic key's row (id:topic-<key>) shows
// label and, right-aligned after it, count: the count ends as far from the
// row's right edge as the label starts from its left edge.
func panelListCheckRow(t *testing.T, panel *nsgotest.Surface, key, label, count string) {
	t.Helper()
	selector := "id:topic-" + key
	if !panel.Exists(selector) {
		t.Errorf("the panel shows no row %s; it shows %q", selector, panel.Texts())
		return
	}
	row := panel.Find(selector)
	var labelView, countView *nsgotest.View
	var texts []string
	for _, v := range append([]*nsgotest.View{row}, panelListViewsIn(row)...) {
		if v.Kind != nsgotest.KindText {
			continue
		}
		texts = append(texts, v.Text)
		switch strings.TrimSpace(v.Text) {
		case label:
			labelView = v
		case count:
			countView = v
		}
	}
	if labelView == nil || countView == nil {
		t.Errorf("row %s shows %q, want its topic %q and its count %q", selector, texts, label, count)
		return
	}
	box := panelListOptionOf(row)
	if box == nil {
		box = row
	}
	labelAt, countAt := panelListOffsetIn(labelView, box), panelListOffsetIn(countView, box)
	if labelEnd := labelAt.X + labelView.Frame.Size.Width; countAt.X < labelEnd {
		t.Errorf("row %s: the count %q starts at %v pt, before its label %q ends at %v pt", selector, count, countAt.X, label, labelEnd)
	}
	left, right := labelAt.X, box.Frame.Size.Width-(countAt.X+countView.Frame.Size.Width)
	if right-left > 0.5 || left-right > 0.5 {
		t.Errorf("row %s: the count %q ends %v pt from the row's right edge while the label %q starts %v pt from its left edge; want the count right-aligned", selector, count, right, label, left)
	}
}

// panelListTypeName names the ui.Type style s is set in, "" for none: the
// size, weight and line height of ui.TypeTitle, ui.TypeLabel, ui.TypeBody
// or ui.TypeCaption.
func panelListTypeName(s nsgotest.TextStyle) string {
	for _, typ := range []struct {
		name  string
		style core.Style
	}{
		{"ui.TypeTitle", ui.TypeTitle},
		{"ui.TypeLabel", ui.TypeLabel},
		{"ui.TypeBody", ui.TypeBody},
		{"ui.TypeCaption", ui.TypeCaption},
	} {
		weight := typ.style.FontWeight
		if weight == 0 {
			weight = core.FontWeightNormal
		}
		if s.Font.Size == typ.style.FontSize && s.Font.Weight == weight && s.LineHeight == typ.style.LineHeight {
			return typ.name
		}
	}
	return ""
}

// panelListSizeClassRe is a Tailwind text-size class, text-xs to text-9xl.
var panelListSizeClassRe = regexp.MustCompile(`^text-(xs|sm|base|lg|xl|[2-9]xl)$`)

// panelListSizeClassesIn returns the Tailwind text-size classes in the
// string literals of the Go file name, each as "file:line: class".
func panelListSizeClassesIn(t *testing.T, name string) []string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		s, err := strconv.Unquote(lit.Value)
		if err != nil {
			return true
		}
		for _, class := range strings.Fields(s) {
			if i := strings.LastIndexByte(class, ':'); i >= 0 {
				class = class[i+1:]
			}
			if panelListSizeClassRe.MatchString(class) {
				out = append(out, fmt.Sprintf("%s:%d: %s", name, fset.Position(lit.Pos()).Line, class))
			}
		}
		return true
	})
	return out
}
