package main

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

// hostSections shows the selected host's sections (U-15). Until then it is
// the legacy editor in a ui.FormSection, then the host's topics
// (topicsSection). It builds them again as another host is selected, added
// or removed, not as one is edited, so a field keeps the focus as it
// commits.
func hostSections(cx *core.Scope, s *settingsState) core.Node {
	shown := core.NewMemo(cx, func() [2]int { return [2]int{s.selected.Get(), len(s.hosts.Get())} })
	return core.Dynamic(func(cx *core.Scope) core.Node {
		i, hosts := shown.Get()[0], s.hosts.GetUntracked()
		if i < 0 || i >= len(hosts) {
			return nil
		}
		return core.Group{
			ui.FormSection{Title: "Host", Children: []core.Node{hostCard(cx, s, i, newHostDraft(cx, hosts[i]))}},
			topicsSection(cx, s, i),
		}
	})
}

// hostDraft holds the legacy editor's fields of one host as typed.
type hostDraft struct {
	server, topics, mode, token, username, password *core.Signal[string]
}

func newHostDraft(cx *core.Scope, h Host) *hostDraft {
	return &hostDraft{
		server:   core.NewSignal(cx, h.Server),
		topics:   core.NewSignal(cx, strings.Join(h.Topics, "\n")),
		mode:     core.NewSignal(cx, h.Auth.Mode),
		token:    core.NewSignal(cx, h.Auth.Token),
		username: core.NewSignal(cx, h.Auth.Username),
		password: core.NewSignal(cx, h.Auth.Password),
	}
}

func (d *hostDraft) config() Host {
	server := strings.TrimSpace(d.server.GetUntracked())
	if server == "" {
		server = defaultServer
	}
	return Host{
		Server: server,
		Topics: parseTopics(d.topics.GetUntracked()),
		Auth: Auth{
			Mode: d.mode.GetUntracked(), Token: d.token.GetUntracked(),
			Username: d.username.GetUntracked(), Password: d.password.GetUntracked(),
		},
	}
}

// hostCard is the legacy editor of host i of s, which U-15 replaces: the
// server, the topics, the auth mode and its credentials, and Check login.
// A text field applies through s.updateHost as its editing ends, on Return
// or as the focus leaves (the topics field only as it leaves, as Return
// breaks its line), and the auth mode as it is picked.
func hostCard(cx *core.Scope, s *settingsState, i int, d *hostDraft) core.Node {
	colors := ui.ColorsOf(cx)
	note := core.NewSignal(cx, "")
	// commit applies edit to the host the card was built for. A field
	// that loses the focus once another host has taken index i, as after
	// a removal, applies nothing.
	known := s.hosts.GetUntracked()[i]
	commit := func(edit func(*Host)) {
		if hosts := s.hosts.GetUntracked(); i >= len(hosts) || hosts[i].Server != known.Server || hosts[i].Auth != known.Auth {
			return
		}
		s.updateHost(i, edit)
		known = s.hosts.GetUntracked()[i]
	}
	// The server and topics fields then show what applied, as updateHost
	// normalised it.
	server := func() {
		commit(func(h *Host) { h.Server = d.server.GetUntracked() })
		d.server.Set(known.Server)
	}
	topics := func() {
		commit(func(h *Host) { h.Topics = parseTopics(d.topics.GetUntracked()) })
		d.topics.Set(strings.Join(known.Topics, "\n"))
	}
	token := func() { commit(func(h *Host) { h.Auth.Token = d.token.GetUntracked() }) }
	username := func() { commit(func(h *Host) { h.Auth.Username = d.username.GetUntracked() }) }
	password := func() { commit(func(h *Host) { h.Auth.Password = d.password.GetUntracked() }) }
	check := func() {
		h := d.config()
		if len(h.Topics) == 0 {
			note.Set("Add a topic before checking login")
			return
		}
		res := fetchOnce(s.m.client, h, "latest")
		switch {
		case res.err != nil:
			note.Set("Cannot reach " + shortHost(h.Server) + ": " + res.err.Error())
		case res.status == http.StatusUnauthorized || res.status == http.StatusForbidden:
			note.Set(shortHost(h.Server) + ": login failed (HTTP " + strconv.Itoa(res.status) + ")")
		case res.status >= 200 && res.status < 300:
			note.Set(shortHost(h.Server) + ": login OK · HTTP " + strconv.Itoa(res.status))
		default:
			note.Set(shortHost(h.Server) + ": server replied HTTP " + strconv.Itoa(res.status))
		}
	}
	result := captionText("", colors.Faint)
	result.ContentFunc = note.Get
	checkRow := core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: spaceSM},
		Children: []core.Node{result, ui.Button{Text: "Check login", Variant: ui.ButtonTinted, Size: ui.SizeSmall, OnPress: check, TestID: "check-login"}}}

	return core.View{Style: core.Style{Padding: core.All(spaceMD), Gap: spaceSM}, Children: []core.Node{
		captionText("Server URL", colors.Muted),
		ui.Input{Placeholder: defaultServer, Value: d.server.Get, OnChange: d.server.Set,
			OnSubmit: func(string) { server() }, OnBlur: server, TestID: "host-server"},
		captionText("Topics, one per line", colors.Muted),
		ui.Input{Multiline: true, Value: d.topics.Get, OnChange: d.topics.Set, OnBlur: topics, TestID: "host-topics"},
		inlineError(cx, func() string { return s.hostError(i) }),
		ui.Button{TextFunc: func() string { return "Auth: " + modeLabel(d.mode.Get()) }, Variant: ui.ButtonSecondary,
			OnPress: func() {
				next := nextMode(d.mode.GetUntracked())
				d.mode.Set(next)
				commit(func(h *Host) { h.Auth.Mode = next })
			}, TestID: "auth-mode"},
		core.Dynamic(func(cx *core.Scope) core.Node {
			switch d.mode.Get() {
			case "token":
				return core.View{Style: core.Style{Gap: spaceSM}, Children: []core.Node{
					captionText("Bearer token: an ntfy access token (tk_…)", colors.Muted),
					ui.Input{Masked: true, Placeholder: "access token", Value: d.token.Get, OnChange: d.token.Set,
						OnSubmit: func(string) { token() }, OnBlur: token, TestID: "host-token"},
					checkRow,
				}}
			case "basic":
				return core.View{Style: core.Style{Gap: spaceSM}, Children: []core.Node{
					captionText("Username and password for protected topics", colors.Muted),
					ui.Input{Placeholder: "username", Value: d.username.Get, OnChange: d.username.Set,
						OnSubmit: func(string) { username() }, OnBlur: username, TestID: "host-username"},
					ui.Input{Masked: true, Placeholder: "password", Value: d.password.Get, OnChange: d.password.Set,
						OnSubmit: func(string) { password() }, OnBlur: password, TestID: "host-password"},
					checkRow,
				}}
			default:
				return captionText("No credentials: public topics only", colors.Faint)
			}
		}),
	}}
}

func modeLabel(m string) string {
	switch m {
	case "token":
		return "Token"
	case "basic":
		return "Basic"
	default:
		return "None"
	}
}

func nextMode(m string) string {
	switch m {
	case "none", "":
		return "token"
	case "token":
		return "basic"
	default:
		return "none"
	}
}
