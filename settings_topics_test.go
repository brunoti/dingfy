package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// topicsSeed is one public host with the topics alpha and beta, for the
// Topics section tests. Each call builds a fresh topics slice.
func topicsSeed() Host {
	return Host{Server: "https://topics.example", Topics: []string{"alpha", "beta"}, Auth: Auth{Mode: "none"}}
}

// topicsOpen starts Dingfy on the seed host and opens Settings on it,
// returning the app, its model and the Settings surface.
func topicsOpen(t *testing.T) (*nsgotest.App, *model, *nsgotest.Surface) {
	t.Helper()
	app, m, _ := startDingfy(t, Config{Hosts: []Host{topicsSeed()}})
	settings, _ := settingsRoot(t, app, m)
	return app, m, settings
}

// topicsRoot is Settings' root view as it now stands.
func topicsRoot(settings *nsgotest.Surface) *nsgotest.View {
	return settings.Find("id:dingfy-settings")
}

// topicsRowViews lists the topic row inputs under root in tree order:
// every input whose test ID is topic-row-<n>.
func topicsRowViews(root *nsgotest.View) []*nsgotest.View {
	var rows []*nsgotest.View
	for _, v := range settingsViews(root) {
		if v.Kind == nsgotest.KindInput && strings.HasPrefix(v.Props.TestID, "topic-row-") {
			rows = append(rows, v)
		}
	}
	return rows
}

// topicsRowTexts lists the topic rows' values under root, in order.
func topicsRowTexts(root *nsgotest.View) []string {
	var texts []string
	for _, row := range topicsRowViews(root) {
		texts = append(texts, row.Text)
	}
	return texts
}

// topicsStoredTopics is the one stored host's topics, as settingsStored
// reads them from storage.
func topicsStoredTopics(t *testing.T, app *nsgotest.App) []string {
	t.Helper()
	stored := settingsStored(t, app)
	if len(stored.Hosts) != 1 {
		t.Fatalf("storage holds %d hosts, want the one seed host", len(stored.Hosts))
	}
	return slices.Clone(stored.Hosts[0].Topics)
}

// topicsAssertStoredTopics fails unless storage holds exactly want.
func topicsAssertStoredTopics(t *testing.T, app *nsgotest.App, want []string, what string) {
	t.Helper()
	if got := topicsStoredTopics(t, app); !slices.Equal(got, want) {
		t.Errorf("%s: storage topics are %v, want %v", what, got, want)
	}
}

// topicsRequireRow fails the test unless a topic row with test ID id is
// shown, naming the AC the missing row breaks instead of the harness's
// selector failure.
func topicsRequireRow(t *testing.T, settings *nsgotest.Surface, id string) {
	t.Helper()
	for _, row := range topicsRowViews(topicsRoot(settings)) {
		if row.Props.TestID == id {
			return
		}
	}
	t.Fatalf("Settings shows no topic row id:%s (rows: %v): the Topics section lists one row per topic", id, topicsRowTexts(topicsRoot(settings)))
}

// topicsRequireButton fails the test unless the add/remove button with
// test ID id is shown under root.
func topicsRequireButton(t *testing.T, root *nsgotest.View, id string) *nsgotest.View {
	t.Helper()
	for _, v := range settingsViews(root) {
		if v.Props.TestID == id {
			return v
		}
	}
	t.Fatalf("Settings shows no %s button id:%s beneath the topic rows", id, id)
	return nil
}

// TestTopics covers DING-1.AC-16 (a host's topics edited as a list, one
// row per topic with + and − beneath, trimmed and de-duplicated as
// parseTopics does, stored in the same config format) and the topics
// half of DING-1.AC-15 (a text field applies only when editing ends, on
// Return or as focus leaves, never per keystroke; a host left with no
// topic is not applied).
func TestTopics(t *testing.T) {
	t.Run("DING-1.AC-16: Given a host with topics alpha and beta, then its Topics section lists one row per topic with + and − beneath, labelled Add Topic and Remove Topic", func(t *testing.T) {
		card := settingsFormCard(t)
		_, _, settings := topicsOpen(t)
		root := topicsRoot(settings)

		var topics *settingsSection
		for _, sec := range settingsSections(root, card) {
			if sec.title == "Topics" {
				topics = &sec
			}
		}
		if topics == nil {
			t.Fatalf("Settings has no Topics ui.FormSection (titles: %v): a host's topics are edited in a Topics section", settingsTitles(settingsSections(root, card)))
		}

		rows := topicsRowViews(topics.card)
		if len(rows) != 2 {
			t.Fatalf("the Topics section lists %d topic rows (%v), want one row per topic: alpha and beta", len(rows), topicsRowTexts(topics.card))
		}
		for i, want := range []string{"alpha", "beta"} {
			row := rows[i]
			if wantID := "topic-row-" + string(rune('0'+i)); row.Props.TestID != wantID {
				t.Errorf("row %d has test ID %q, want %q", i, row.Props.TestID, wantID)
			}
			if row.Text != want {
				t.Errorf("row %d shows %q, want the topic %q", i, row.Text, want)
			}
			if row.Style.BorderWidth != 0 || row.Style.Background != core.Transparent {
				t.Errorf("row %d (%q) is boxed (border width %v, background %v): topic rows are boxless inputs with no border or fill of their own", i, row.Text, row.Style.BorderWidth, row.Style.Background)
			}
		}

		// Beneath the rows, in the same card: the + and − pair, labelled
		// for accessibility Add Topic and Remove Topic.
		views := settingsViews(topics.card)
		rowAt, addAt, removeAt := -1, -1, -1
		var add, remove *nsgotest.View
		for at, v := range views {
			switch {
			case v.Kind == nsgotest.KindInput && strings.HasPrefix(v.Props.TestID, "topic-row-"):
				rowAt = at
			case v.Props.TestID == "add-topic":
				add, addAt = v, at
			case v.Props.TestID == "remove-topic":
				remove, removeAt = v, at
			}
		}
		if add == nil || remove == nil {
			t.Fatalf("the Topics section has no add-topic/remove-topic buttons beneath its rows (add found: %v, remove found: %v)", add != nil, remove != nil)
		}
		if !(rowAt < addAt && rowAt < removeAt) {
			t.Errorf("the + and − buttons are not beneath the topic rows (last row at %d, add at %d, remove at %d)", rowAt, addAt, removeAt)
		}
		for name, btn := range map[string]*nsgotest.View{"add": add, "remove": remove} {
			if got, want := btn.Props.Label, map[string]string{"add": "Add Topic", "remove": "Remove Topic"}[name]; got != want {
				t.Errorf("the %s button's accessibility label = %q, want %q", name, got, want)
			}
		}
		if texts := settingsTexts(add); !slices.Contains(texts, "+") {
			t.Errorf("the add button shows %v, want +", texts)
		}
		if texts := settingsTexts(remove); !slices.Contains(texts, "−") {
			t.Errorf("the remove button shows %v, want −", texts)
		}
	})

	t.Run("DING-1.AC-16: Given + is pressed and ' gamma ' committed, then the topics are alpha, beta, gamma; given a duplicate beta is committed, then it is dropped", func(t *testing.T) {
		app, _, settings := topicsOpen(t)

		topicsRequireButton(t, topicsRoot(settings), "add-topic")
		settings.Press("id:add-topic")
		app.Settle()
		topicsRequireRow(t, settings, "topic-row-2")

		// Committing " gamma " on Return trims it, as parseTopics does.
		settings.Type("id:topic-row-2", " gamma ")
		settings.Submit("id:topic-row-2")
		app.Settle()
		topicsAssertStoredTopics(t, app, []string{"alpha", "beta", "gamma"}, "after + and committing ' gamma '")
		if got := topicsRowTexts(topicsRoot(settings)); !slices.Equal(got, []string{"alpha", "beta", "gamma"}) {
			t.Errorf("the topic rows show %v, want alpha, beta and gamma", got)
		}

		// A duplicate beta, committed the same way, is dropped.
		settings.Press("id:add-topic")
		app.Settle()
		topicsRequireRow(t, settings, "topic-row-3")
		settings.Type("id:topic-row-3", "beta")
		settings.Submit("id:topic-row-3")
		app.Settle()
		topicsAssertStoredTopics(t, app, []string{"alpha", "beta", "gamma"}, "after committing a duplicate beta")
		if got := topicsRowTexts(topicsRoot(settings)); !slices.Equal(got, []string{"alpha", "beta", "gamma"}) {
			t.Errorf("the topic rows show %v, want alpha, beta and gamma with the duplicate dropped", got)
		}
	})

	t.Run("DING-1.AC-16: Given a topic row is selected, when − is pressed, then it is removed and storage keeps the {hosts:[{server, topics, auth}]} format", func(t *testing.T) {
		app, _, settings := topicsOpen(t)

		topicsRequireRow(t, settings, "topic-row-0")
		settings.Focus("id:topic-row-0")
		if row := settings.Find("id:topic-row-0"); !row.Focused {
			t.Fatalf("focusing topic-row-0 left it unfocused: the selected row is the focused one")
		}
		topicsRequireButton(t, topicsRoot(settings), "remove-topic")
		settings.Press("id:remove-topic")
		app.Settle()

		topicsAssertStoredTopics(t, app, []string{"beta"}, "after removing the selected alpha row")
		if got := topicsRowTexts(topicsRoot(settings)); !slices.Equal(got, []string{"beta"}) {
			t.Errorf("the topic rows show %v, want only beta", got)
		}

		// The raw stored JSON keeps the {hosts:[{server, topics, auth}]}
		// format: one top-level hosts key, and per host exactly server,
		// topics and auth.
		raw, ok := app.Storage().GetItem("config")
		if !ok {
			t.Fatal("storage holds no config after removing a topic")
		}
		var top map[string]json.RawMessage
		if err := json.Unmarshal([]byte(raw), &top); err != nil {
			t.Fatalf("stored config %q is not JSON: %v", raw, err)
		}
		if len(top) != 1 || top["hosts"] == nil {
			t.Fatalf("stored config %q, want the single top-level key hosts", raw)
		}
		var hosts []map[string]json.RawMessage
		if err := json.Unmarshal(top["hosts"], &hosts); err != nil {
			t.Fatalf("stored hosts %q: %v", top["hosts"], err)
		}
		if len(hosts) != 1 {
			t.Fatalf("stored config holds %d hosts, want the one seed host", len(hosts))
		}
		for _, key := range []string{"server", "topics", "auth"} {
			if hosts[0][key] == nil {
				t.Errorf("the stored host %q has no %q key, want {server, topics, auth}", raw, key)
			}
		}
		if len(hosts[0]) != 3 {
			t.Errorf("the stored host %q holds %d keys, want exactly server, topics and auth", raw, len(hosts[0]))
		}
		var server string
		if err := json.Unmarshal(hosts[0]["server"], &server); err != nil || server != "https://topics.example" {
			t.Errorf("the stored server = %q (%v), want https://topics.example untouched", server, err)
		}
		var auth map[string]json.RawMessage
		if err := json.Unmarshal(hosts[0]["auth"], &auth); err != nil {
			t.Errorf("the stored auth %q: %v", hosts[0]["auth"], err)
		} else if mode := string(auth["mode"]); mode != "none" && mode != `"none"` {
			t.Errorf("the stored auth mode = %s, want \"none\" untouched", mode)
		}

		// Removing the last topic leaves the host topic-less: it is not
		// applied (storage keeps its last applied value, beta) and the
		// missing-topic error path exists. The Settings window's state
		// is built inside its content and cannot be reached from here,
		// so the error is asserted as the host's section shows it: the
		// settingsMissingTopic text s.hostError reports under U-12's
		// contract, rendered by the host's section (the legacy editor
		// today, U-15 once it replaces it).
		topicsRequireRow(t, settings, "topic-row-0")
		settings.Focus("id:topic-row-0")
		settings.Press("id:remove-topic")
		app.Settle()
		topicsAssertStoredTopics(t, app, []string{"beta"}, "after removing the last topic (the host must not apply)")
		if texts := settingsTexts(topicsRoot(settings)); !slices.Contains(texts, settingsMissingTopic) {
			t.Errorf("Settings shows %v, want the missing-topic error %q for a host with no topic", texts, settingsMissingTopic)
		}
	})

	t.Run("DING-1.AC-15: Given a topic row is edited, then nothing applies per keystroke, only on Return or when focus leaves", func(t *testing.T) {
		app, m, settings := topicsOpen(t)
		seedCfg := Config{Hosts: []Host{topicsSeed()}}

		// Typing in a row, without committing, changes nothing stored or
		// applied: the field shows the typed text, storage and cfg keep
		// alpha and beta.
		topicsRequireRow(t, settings, "topic-row-0")
		settings.Clear("id:topic-row-0")
		settings.Type("id:topic-row-0", "alpha-x")
		app.Settle()
		if got := settings.Find("id:topic-row-0").Text; got != "alpha-x" {
			t.Fatalf("setup: editing left %q in topic-row-0, want the typed alpha-x", got)
		}
		topicsAssertStoredTopics(t, app, []string{"alpha", "beta"}, "after typing alpha-x without committing")
		if got := m.cfg.GetUntracked(); !sameConfig(got, seedCfg) {
			t.Errorf("cfg is %+v after typing without committing, want the seed config unchanged", got.Hosts)
		}

		// Return commits it.
		settings.Submit("id:topic-row-0")
		app.Settle()
		topicsAssertStoredTopics(t, app, []string{"alpha-x", "beta"}, "after Return on the edited row")

		// Typing in another row again applies nothing per keystroke;
		// the focus leaving the row commits it.
		topicsRequireRow(t, settings, "topic-row-1")
		settings.Clear("id:topic-row-1")
		settings.Type("id:topic-row-1", "beta-y")
		app.Settle()
		topicsAssertStoredTopics(t, app, []string{"alpha-x", "beta"}, "after typing beta-y without committing")
		settings.Focus("id:host-server")
		app.Settle()
		topicsAssertStoredTopics(t, app, []string{"alpha-x", "beta-y"}, "after the focus left the edited row")
	})

	t.Run("DING-1.AC-16: Given one topic row, when it is removed, then Remove Topic is disabled while no rows remain and the host stays unapplied; when a row is added, it is enabled again", func(t *testing.T) {
		host := Host{Server: "https://topics-one.example", Topics: []string{"only"}, Auth: Auth{Mode: "none"}}
		app, m, _ := startDingfy(t, Config{Hosts: []Host{host}})
		settings, _ := settingsRoot(t, app, m)

		topicsRequireRow(t, settings, "topic-row-0")
		if !settings.Enabled("id:remove-topic") {
			t.Fatal("Remove Topic is disabled with one row, want enabled: removing the last topic is allowed")
		}
		settings.Focus("id:topic-row-0")
		settings.Press("id:remove-topic")
		app.Settle()
		if rows := topicsRowViews(topicsRoot(settings)); len(rows) != 0 {
			t.Fatalf("after removing the only topic %d rows remain (%v), want none", len(rows), topicsRowTexts(topicsRoot(settings)))
		}
		if settings.Enabled("id:remove-topic") {
			t.Errorf("Remove Topic is enabled with no rows, want disabled")
		}
		topicsAssertStoredTopics(t, app, []string{"only"}, "after removing the last topic (the host must not apply)")

		settings.Press("id:add-topic")
		app.Settle()
		topicsRequireRow(t, settings, "topic-row-0")
		if !settings.Enabled("id:remove-topic") {
			t.Errorf("Remove Topic is still disabled after adding a row, want enabled")
		}
	})
}
