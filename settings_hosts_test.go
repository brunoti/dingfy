package main

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestHostsList covers DING-1.AC-12, the Hosts section of Settings
// (U-14): the hosts as a single-selection list bound to the selected
// host, with square + and − buttons beneath it. It drives the real
// Settings window; the state behind it is U-12's, so a host just
// added applies nothing while it has no topic.
func TestHostsList(t *testing.T) {
	t.Run("DING-1.AC-12: Given two hosts, then Settings lists them with each short host name and topic count, with square + and − buttons beneath labelled Add Host and Remove Host", func(t *testing.T) {
		first := Host{Server: "https://ntfy-one.example", Topics: []string{"alpha", "beta"}, Auth: Auth{Mode: "none"}}
		second := Host{Server: "https://ntfy-two.example", Topics: []string{"gamma"}, Auth: Auth{Mode: "none"}}
		app, m, _ := startDingfy(t, Config{Hosts: []Host{first, second}})
		settings, root := settingsRoot(t, app, m)

		// The list sits in a ui.FormSection titled Hosts.
		card := settingsFormCard(t)
		list := hostsListFind(t, settings)
		hostsSection := false
		for _, sec := range settingsSections(root, card) {
			if sec.title == "Hosts" {
				hostsSection = true
				if !panelListIsWithin(list, sec.group) {
					t.Errorf("the hosts list (id:hosts-list) is not in the Hosts ui.FormSection")
				}
			}
		}
		if !hostsSection {
			t.Errorf("Settings has no Hosts section (titles: %v)", settingsTitles(settingsSections(root, card)))
		}

		rows := hostsListOptions(t, settings, list)
		if len(rows) != 2 {
			t.Fatalf("the hosts list shows %d rows, want one per host, 2 (texts: %q)", len(rows), settingsTexts(list))
		}
		hostsListCheckRow(t, rows[0], "ntfy-one.example", "2")
		hostsListCheckRow(t, rows[1], "ntfy-two.example", "1")
		if got := hostsListSelectedRow(rows); got != 0 {
			t.Errorf("the hosts list shows row %d selected, want the first host (row 0)", got)
		}

		add := hostsListButton(t, settings, "add-host", "Add Host")
		remove := hostsListButton(t, settings, "remove-host", "Remove Host")
		for name, v := range map[string]*nsgotest.View{"add": add, "remove": remove} {
			if v.Frame.Size.Width == 0 || v.Frame.Size.Width != v.Frame.Size.Height {
				t.Errorf("the %s button frame = %v, want a square (width == height > 0)", name, v.Frame.Size)
			}
			if at := panelListOffsetIn(v, root); at.Y <= panelListOffsetIn(list, root).Y {
				t.Errorf("the %s button sits at y=%v, not beneath the hosts list at y=%v", name, at.Y, panelListOffsetIn(list, root).Y)
			}
		}
		if panelListOffsetIn(add, root).Y != panelListOffsetIn(remove, root).Y {
			t.Errorf("the + and − buttons are not on one row beneath the list (add y=%v, remove y=%v)", panelListOffsetIn(add, root).Y, panelListOffsetIn(remove, root).Y)
		}
		if !settings.Enabled("id:remove-host") {
			t.Errorf("Remove Host is disabled with two hosts, want enabled")
		}
	})

	t.Run("DING-1.AC-12: Given one host, when Add Host is pressed, then https://ntfy.sh with auth none is appended and selected", func(t *testing.T) {
		seed := Config{Hosts: []Host{noneHostSeed()}}
		app, m, _ := startDingfy(t, seed)
		settings, _ := settingsRoot(t, app, m)

		// What is asserted, exactly: the new host appears as a second
		// row (short name ntfy.sh, topic count 0) and is the selected
		// row, with the host sections below showing its server
		// https://ntfy.sh. Its auth is none in the edited state U-12
		// appends; through the window that shows as the new host
		// carrying no credentials. Per the U-12 contract addHost
		// applies nothing until the host has a topic, so storage
		// still holds exactly the seeded config and m.cfg is the
		// seed's: the appended host is listed and selected, not yet
		// stored.
		hostsListButton(t, settings, "add-host", "Add Host")
		settings.Press("id:add-host")
		app.Settle()

		list := hostsListFind(t, settings)
		rows := hostsListOptions(t, settings, list)
		if len(rows) != 2 {
			t.Fatalf("after Add Host the hosts list shows %d rows, want 2 (texts: %q)", len(rows), settingsTexts(list))
		}
		hostsListCheckRow(t, rows[1], "ntfy.sh", "0")
		if got := hostsListSelectedRow(rows); got != 1 {
			t.Errorf("after Add Host the hosts list shows row %d selected, want the appended host (row 1)", got)
		}
		if got := settings.Find("id:host-server").Text; got != defaultServer {
			t.Errorf("the host sections show server %q after Add Host, want the appended host's %q (the selected host's sections)", got, defaultServer)
		}
		if stored := settingsStored(t, app); !reflect.DeepEqual(stored, seed) {
			t.Errorf("after Add Host storage holds %+v, want the unchanged seed %+v: a host with no topic applies nothing", stored, seed)
		}
		if got := m.cfg.GetUntracked(); !reflect.DeepEqual(got, seed) {
			t.Errorf("after Add Host m.cfg is %+v, want the unchanged seed %+v", got, seed)
		}
	})

	t.Run("DING-1.AC-12: Given two hosts with the second selected, when Remove Host is pressed, then the second host is deleted; given one host, then Remove Host is disabled", func(t *testing.T) {
		first := Host{Server: "https://ntfy-one.example", Topics: []string{"alpha"}, Auth: Auth{Mode: "none"}}
		second := Host{Server: "https://ntfy-two.example", Topics: []string{"gamma", "delta"}, Auth: Auth{Mode: "token", Token: "tk_fake_token"}}
		app, m, _ := startDingfy(t, Config{Hosts: []Host{first, second}})
		settings, _ := settingsRoot(t, app, m)
		list := hostsListFind(t, settings)

		// Select the second host by pressing its row, as a click on
		// the row's short host name.
		settings.Press("text:ntfy-two.example")
		app.Settle()
		rows := hostsListOptions(t, settings, list)
		if got := hostsListSelectedRow(rows); got != 1 {
			t.Fatalf("after pressing the second host's row the hosts list shows row %d selected, want the second host (row 1)", got)
		}
		if got := settings.Find("id:host-server").Text; got != second.Server {
			t.Fatalf("the host sections show server %q, want the second host's %q (the selected host's sections)", got, second.Server)
		}

		settings.Press("id:remove-host")
		app.Settle()

		list = hostsListFind(t, settings)
		rows = hostsListOptions(t, settings, list)
		if len(rows) != 1 {
			t.Fatalf("after Remove Host the hosts list shows %d rows, want 1 (texts: %q)", len(rows), settingsTexts(list))
		}
		hostsListCheckRow(t, rows[0], "ntfy-one.example", "1")
		if texts := settingsTexts(list); slices.ContainsFunc(texts, func(s string) bool { return strings.Contains(s, "ntfy-two.example") }) {
			t.Errorf("after Remove Host the hosts list still shows the second host (texts: %q)", texts)
		}
		// Removal applies at once: storage and m.cfg hold only the
		// first host, and its sections show.
		want := Config{Hosts: []Host{first}}
		if stored := settingsStored(t, app); !reflect.DeepEqual(stored, want) {
			t.Errorf("after Remove Host storage holds %+v, want only the first host %+v", stored, want)
		}
		if got := m.cfg.GetUntracked(); !reflect.DeepEqual(got, want) {
			t.Errorf("after Remove Host m.cfg is %+v, want only the first host %+v", got, want)
		}
		if got := settings.Find("id:host-server").Text; got != first.Server {
			t.Errorf("the host sections show server %q after Remove Host, want the remaining host's %q", got, first.Server)
		}

		// One host remains: Remove Host is disabled.
		remove := hostsListButton(t, settings, "remove-host", "Remove Host")
		if !remove.Props.Disabled || settings.Enabled("id:remove-host") {
			t.Errorf("Remove Host is enabled with one host (props disabled %v), want disabled while one host remains", remove.Props.Disabled)
		}
	})
}

// hostsListFind returns the hosts list, the view with test ID
// hosts-list inside Settings, failing the test when there is none.
func hostsListFind(t *testing.T, settings *nsgotest.Surface) *nsgotest.View {
	t.Helper()
	if !settings.Exists("id:hosts-list") {
		t.Fatalf("Settings holds no hosts list (id:hosts-list); it shows %q", settings.Texts())
	}
	return settings.Find("id:hosts-list")
}

// hostsListOptions returns the hosts list's rows in list order.
func hostsListOptions(t *testing.T, settings *nsgotest.Surface, list *nsgotest.View) []*nsgotest.View {
	t.Helper()
	options := settings.Query("id:hosts-list >> role:option")
	slices.SortFunc(options, func(a, b *nsgotest.View) int {
		return cmp.Compare(panelListOffsetIn(a, list).Y, panelListOffsetIn(b, list).Y)
	})
	return options
}

// hostsListCheckRow checks that row shows the host's short name and
// its topic count.
func hostsListCheckRow(t *testing.T, row *nsgotest.View, shortName, topicCount string) {
	t.Helper()
	texts := settingsTexts(row)
	joined := strings.Join(texts, " ")
	if !strings.Contains(joined, shortName) {
		t.Errorf("a hosts row shows %q, want the short host name %q among them", texts, shortName)
	}
	if !strings.Contains(joined, topicCount) {
		t.Errorf("a hosts row shows %q, want the topic count %q among them", texts, topicCount)
	}
}

// hostsListSelectedRow returns the index of the selected row, -1 for
// none.
func hostsListSelectedRow(rows []*nsgotest.View) int {
	for i, row := range rows {
		if row.Props.Selected {
			return i
		}
	}
	return -1
}

// hostsListButton returns the + or − button with the given test ID,
// checking its accessibility label and its + or − text.
func hostsListButton(t *testing.T, settings *nsgotest.Surface, testID, label string) *nsgotest.View {
	t.Helper()
	selector := "id:" + testID
	if !settings.Exists(selector) {
		t.Fatalf("Settings holds no %s button (%s, label %q); it shows %q", label, selector, label, settings.Texts())
	}
	v := settings.Find(selector)
	if v.Props.Label != label {
		t.Errorf("the %s button's accessibility label = %q, want %q", selector, v.Props.Label, label)
	}
	want := "+"
	if label == "Remove Host" {
		want = "−"
	}
	texts := append([]string{strings.TrimSpace(v.Text)}, settingsTexts(v)...)
	if !slices.Contains(texts, want) {
		t.Errorf("the %s button shows %q, want %q", selector, texts, want)
	}
	if other := fmt.Sprintf("role:button %s", label); !settings.Exists(other) {
		t.Errorf("Settings holds no button with accessibility label %q (%s)", label, other)
	}
	return v
}
