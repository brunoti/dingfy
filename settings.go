package main

import (
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/ui"
)

// openSettings opens Settings, or focuses it while it is open: one window,
// found again by its key, with minimize and zoom dimmed. Its content builds
// the window's state from m.cfg once, so opening it again (⌘, or the status
// item's menu) builds nothing.
func openSettings(app *core.Scope, m *model) {
	desktop.OpenWindow(app, desktop.WindowOptions{
		Title: "Dingfy Settings", Width: 520, Height: 720, Key: "dingfy-settings",
		Constraints: desktop.WindowConstraints{NoResize: true, NoMinimize: true, NoMaximize: true},
	}, func(cx *core.Scope) core.Node {
		// ⌘W closes it wherever the focus is, application menu or not.
		cx.OnKeyWith("mod+w", core.KeyOptions{When: core.KeyAlways}, desktop.CurrentWindow(cx).Close)
		return settingsContent(cx, newSettingsState(cx, m))
	})
}

// settingsContent is the Settings window's content: a scroll view of
// ui.FormSection groups on the window's own background, General first,
// then the hosts and the selected host's sections.
func settingsContent(cx *core.Scope, s *settingsState) core.Node {
	return core.View{TestID: "dingfy-settings", Style: core.Style{FlexGrow: 1}, Children: []core.Node{
		ui.ScrollView{Style: ui.FillRest, ContentStyle: core.Style{Padding: core.All(spaceXL), Gap: spaceXL}, Children: []core.Node{
			settingsGeneral(cx, s.m),
			hostsList(cx, s),
			hostSections(cx, s),
		}},
	}}
}

// settingsGeneral is the General section: Launch at login on the system's
// switch, read as the window opens and written as it is turned.
func settingsGeneral(cx *core.Scope, m *model) core.Node {
	on := core.NewSignal(cx, false)
	m.launchAtLogin(cx, on.Set)
	return ui.FormSection{Title: "General", Children: []core.Node{
		ui.FormRow{Title: "Launch at login", Control: ui.Switch{Variant: ui.SwitchSystem, TestID: "launch-at-login",
			Label: "Launch at login", Checked: on.Get, OnChange: func(v bool) {
				on.Set(v)
				m.setLaunchAtLogin(cx, v)
			}}},
	}}
}

// settingsState is one Settings window's state, which applies every change
// at once: the hosts as edited and the host whose sections show. A host
// with a topic applies as edited; one with none keeps its last applied
// value, or stays out of the config until it has a topic.
type settingsState struct {
	m *model
	// hosts is the edited copy of m.cfg's hosts, those with no topic
	// included; selected is the index of the host whose sections show.
	hosts    *core.Signal[[]Host]
	selected *core.Signal[int]
	// applied is each host's last applied value, nil for one that never
	// applied, index for index with hosts.
	applied []*Host
}

// settingsMissingTopic is what hostError reports for a host with no topic.
const settingsMissingTopic = "Add a topic: changes to this host apply once it has one"

// newSettingsState builds a state on cx from m.cfg, with the first host
// selected. The Settings window builds its own in its content, so the state
// lives and goes with the window.
func newSettingsState(cx *core.Scope, m *model) *settingsState {
	current := m.cfg.GetUntracked().Hosts
	hosts := make([]Host, len(current))
	applied := make([]*Host, len(current))
	for i, h := range current {
		hosts[i] = settingsCopyHost(h)
		last := settingsCopyHost(h)
		applied[i] = &last
	}
	return &settingsState{m: m, hosts: core.NewSignalFunc(cx, hosts, nil), selected: core.NewSignal(cx, 0), applied: applied}
}

// selectHost shows host i's sections; an index out of range changes
// nothing.
func (s *settingsState) selectHost(i int) {
	if i >= 0 && i < len(s.hosts.GetUntracked()) {
		s.selected.Set(i)
	}
}

// addHost appends https://ntfy.sh with no auth and no topic and selects it.
// It applies nothing until the host has a topic.
func (s *settingsState) addHost() {
	hosts := append(slices.Clone(s.hosts.GetUntracked()), Host{Server: defaultServer, Auth: Auth{Mode: "none"}})
	s.applied = append(s.applied, nil)
	s.m.app.Batch(func() {
		s.hosts.Set(hosts)
		s.selected.Set(len(hosts) - 1)
	})
}

// removeHost deletes the selected host and applies at once, selecting the
// host that takes its place, or the new last one; it does nothing while one
// host remains.
func (s *settingsState) removeHost() {
	hosts, i := s.hosts.GetUntracked(), s.selected.GetUntracked()
	if len(hosts) <= 1 || i < 0 || i >= len(hosts) {
		return
	}
	s.applied = slices.Delete(s.applied, i, i+1)
	s.m.app.Batch(func() {
		s.hosts.Set(slices.Delete(slices.Clone(hosts), i, i+1))
		s.selected.Set(min(i, len(hosts)-2))
		s.apply()
	})
}

// updateHost changes host i with edit, which gets a copy of its own, and
// applies at once. The host is normalised as stored hosts are: the server
// trimmed, https://ntfy.sh for none, mode none for none, and the topics
// trimmed and de-duplicated (parseTopics).
func (s *settingsState) updateHost(i int, edit func(*Host)) {
	hosts := slices.Clone(s.hosts.GetUntracked())
	if i < 0 || i >= len(hosts) {
		return
	}
	h := settingsCopyHost(hosts[i])
	edit(&h)
	h.Server = strings.TrimSpace(h.Server)
	normalizeHost(&h)
	hosts[i] = h
	s.m.app.Batch(func() {
		s.hosts.Set(hosts)
		s.apply()
	})
}

// hostError is the error host i's sections show: the missing topic, or
// "" for none. It reads hosts tracked, so a view showing it follows edits.
func (s *settingsState) hostError(i int) string {
	hosts := s.hosts.Get()
	if i < 0 || i >= len(hosts) || len(hosts[i].Topics) > 0 {
		return ""
	}
	return settingsMissingTopic
}

// apply makes the edited hosts Dingfy's config, as m.applyConfig does: each
// host with a topic as edited, each with none at its last applied value or
// left out. It does nothing when that is the config already, or when no
// host would be left.
func (s *settingsState) apply() {
	var next Config
	for i, h := range s.hosts.GetUntracked() {
		switch {
		case len(h.Topics) > 0:
			last := settingsCopyHost(h)
			s.applied[i] = &last
			next.Hosts = append(next.Hosts, settingsCopyHost(h))
		case s.applied[i] != nil:
			next.Hosts = append(next.Hosts, settingsCopyHost(*s.applied[i]))
		}
	}
	if len(next.Hosts) == 0 || sameConfig(next, s.m.cfg.GetUntracked()) {
		return
	}
	s.m.applyConfig(next)
}

// settingsCopyHost is h with a topic list of its own, so an edit never
// reaches a config another holds.
func settingsCopyHost(h Host) Host {
	h.Topics = slices.Clone(h.Topics)
	return h
}

func parseTopics(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(s, "\n") {
		t := strings.TrimSpace(line)
		if t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}
