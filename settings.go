package main

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/ui"
)

// hostDraft owns the live fields of one settings card.
type hostDraft struct {
	server, topics, mode, token, username, password *core.Signal[string]
}

func newHostDraft(app *core.Scope, h Host) *hostDraft {
	return &hostDraft{
		server:   core.NewSignal(app, h.Server),
		topics:   core.NewSignal(app, strings.Join(h.Topics, "\n")),
		mode:     core.NewSignal(app, h.Auth.Mode),
		token:    core.NewSignal(app, h.Auth.Token),
		username: core.NewSignal(app, h.Auth.Username),
		password: core.NewSignal(app, h.Auth.Password),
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

// openSettings edits hosts, their topics, per-host login and launch-at-login.
func openSettings(app *core.Scope, cfg *core.Signal[Config], selected *core.Signal[string]) {
	current := cfg.GetUntracked()
	drafts := make([]*hostDraft, 0, len(current.Hosts))
	for _, h := range current.Hosts {
		drafts = append(drafts, newHostDraft(app, h))
	}
	version := core.NewSignal(app, 0)
	note := core.NewSignal(app, "")
	login := core.NewSignal(app, false)
	desktop.LaunchAtLogin(app, login.Set)

	changed := func() { app.Post(func() { version.Set(version.GetUntracked() + 1) }) }
	addHost := func() {
		drafts = append(drafts, newHostDraft(app, Host{Server: defaultServer, Auth: Auth{Mode: "none"}}))
		changed()
	}
	removeHost := func(i int) {
		if len(drafts) <= 1 {
			return
		}
		drafts = append(drafts[:i], drafts[i+1:]...)
		changed()
	}
	check := func(d *hostDraft) {
		h := d.config()
		if len(h.Topics) == 0 {
			note.Set("Add a topic before checking login")
			return
		}
		res := fetchOnce(&http.Client{Timeout: 8 * time.Second}, h, "latest")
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
	save := func() {
		next, topics := []Host{}, 0
		for _, d := range drafts {
			h := d.config()
			if len(h.Topics) == 0 {
				note.Set("Every host needs at least one topic")
				return
			}
			next = append(next, h)
			topics += len(h.Topics)
		}
		saveConfig(app, Config{Hosts: next})
		cfg.Set(Config{Hosts: next})
		setString(app, selected, firstKey(Config{Hosts: next}))
		note.Set("Saved · " + strconv.Itoa(len(next)) + " hosts, " + strconv.Itoa(topics) + " topics")
	}

	desktop.OpenWindow(app, desktop.WindowOptions{
		Title: "Dingfy Settings", Width: 520, Height: 720, Key: "dingfy-settings",
		Constraints: desktop.WindowConstraints{NoResize: true, NoMinimize: true},
	}, func(cx *core.Scope) core.Node {
		colors := ui.ColorsOf(cx)
		return core.View{Class: "flex-1 p-5 gap-3", Children: []core.Node{
			core.Text{StyleFunc: ui.Colored(colors.Text), Class: "text-lg font-semibold", Content: "Settings"},
			core.Dynamic(func(cx *core.Scope) core.Node {
				version.Get()
				cards := make([]core.Node, 0, len(drafts))
				for i, d := range drafts {
					idx, draft := i, d
					cards = append(cards, hostCard(cx, draft, idx, len(drafts), note, check,
						func() { removeHost(idx) }))
				}
				return ui.ScrollView{
					TestID: "hosts", Style: core.Style{Height: core.Pt(490)},
					ContentStyle: core.Style{Gap: core.Points(10)}, Children: cards,
				}
			}),
			core.View{Class: "flex-row items-center justify-between", Children: []core.Node{
				core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-sm", Content: "Launch at login"},
				ui.Switch{Checked: login.Get, OnChange: func(on bool) {
					login.Set(on)
					desktop.SetLaunchAtLogin(cx, on)
				}},
			}},
			core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", ContentFunc: func() string { return note.Get() }},
			core.View{Class: "flex-row gap-2", Children: []core.Node{
				ui.Button{Text: "+ Add host", Variant: ui.ButtonSecondary, OnPress: addHost, TestID: "add-host"},
				ui.Button{Text: "Save", Variant: ui.ButtonPrimary, Flex: 1, OnPress: save, TestID: "save-settings"},
			}},
		}}
	})
}

func hostCard(cx *core.Scope, d *hostDraft, index, total int, note *core.Signal[string], check func(*hostDraft), remove func()) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		Class: "gap-2 p-3",
		Style: core.Style{Background: ui.Alpha(colors.Inset(), 0.5), CornerRadius: 10},
		Children: []core.Node{
			core.View{Class: "flex-row items-center justify-between", Children: []core.Node{
				core.Text{StyleFunc: ui.Colored(colors.Text), Class: "text-sm font-semibold",
					Content: fmt.Sprintf("Host %d of %d", index+1, total)},
				ui.Button{Text: "Remove", Variant: ui.ButtonSecondary, Size: ui.SizeSmall,
					Disabled: func() bool { return total <= 1 }, OnPress: remove, TestID: "remove-host"},
			}},
			core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", Content: "server URL"},
			ui.Input{Placeholder: "https://ntfy.sh", Value: d.server.Get, OnChange: d.server.Set,
				TestID: "host-server"},
			core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", Content: "topics (one per line)"},
			ui.Input{Multiline: true, Style: core.Style{Height: core.Pt(56)},
				Value: d.topics.Get, OnChange: d.topics.Set, TestID: "host-topics"},
			ui.Button{TextFunc: func() string { return "Auth: " + modeLabel(d.mode.Get()) },
				Variant: ui.ButtonSecondary, OnPress: func() { d.mode.Set(nextMode(d.mode.GetUntracked())) },
				TestID: "auth-mode"},
			core.Dynamic(func(cx *core.Scope) core.Node {
				switch d.mode.Get() {
				case "token":
					return core.View{Class: "gap-2", Children: []core.Node{
						core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", Content: "Bearer token — ntfy access token (tk_…)"},
						ui.Input{Masked: true, Placeholder: "access token", Value: d.token.Get, OnChange: d.token.Set},
						core.View{Class: "flex-row items-center justify-between", Children: []core.Node{
							core.Text{StyleFunc: ui.Colored(colors.Faint), Class: "text-xs", ContentFunc: func() string { return note.Get() }},
							ui.Button{Text: "Check login", Variant: ui.ButtonTinted, Size: ui.SizeSmall,
								OnPress: func() { check(d) }, TestID: "check-login"},
						}},
					}}
				case "basic":
					return core.View{Class: "gap-2", Children: []core.Node{
						core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", Content: "Username and password for protected topics"},
						ui.Input{Placeholder: "username", Value: d.username.Get, OnChange: d.username.Set},
						ui.Input{Masked: true, Placeholder: "password", Value: d.password.Get, OnChange: d.password.Set},
						core.View{Class: "flex-row items-center justify-between", Children: []core.Node{
							core.Text{StyleFunc: ui.Colored(colors.Faint), Class: "text-xs", ContentFunc: func() string { return note.Get() }},
							ui.Button{Text: "Check login", Variant: ui.ButtonTinted, Size: ui.SizeSmall,
								OnPress: func() { check(d) }, TestID: "check-login"},
						}},
					}}
				default:
					return core.Text{StyleFunc: ui.Colored(colors.Faint), Class: "text-xs", Content: "No credentials — public topics only"}
				}
			}),
		},
	}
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
