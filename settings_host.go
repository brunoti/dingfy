package main

import (
	"slices"
	"strconv"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

// hostSections shows the selected host's sections: Server, Topics
// (topicsSection) and Authentication. It builds them again as another
// host is selected, added or removed, not as one is edited, so a field
// keeps the focus as it commits.
func hostSections(cx *core.Scope, s *settingsState) core.Node {
	shown := core.NewMemo(cx, func() [2]int { return [2]int{s.selected.Get(), len(s.hosts.Get())} })
	return core.Dynamic(func(cx *core.Scope) core.Node {
		i, hosts := shown.Get()[0], s.hosts.GetUntracked()
		if i < 0 || i >= len(hosts) {
			return nil
		}
		return hostSectionsFor(cx, s, i, hosts[i])
	})
}

// hostSectionsFor is the sections of host i: its Server field, its topics
// (topicsSection) and its Authentication pop-up with the chosen mode's
// credential fields and Check login. A text field holds what was typed in
// a local signal and applies through s.updateHost only as its editing
// ends, on Return or as the focus leaves, never per keystroke; the
// Authentication pop-up applies at once as it is picked.
func hostSectionsFor(cx *core.Scope, s *settingsState, i int, h Host) core.Node {
	colors := ui.ColorsOf(cx)
	serverV := core.NewSignal(cx, h.Server)
	modeV := core.NewSignal(cx, authModeOrNone(h.Auth.Mode))
	tokenV := core.NewSignal(cx, h.Auth.Token)
	usernameV := core.NewSignal(cx, h.Auth.Username)
	passwordV := core.NewSignal(cx, h.Auth.Password)
	checking := core.NewSignal(cx, false)
	loginFor := core.NewSignal(cx, "")
	loginText := core.NewSignal(cx, "")

	// commit applies edit to the host these sections were built for. A
	// field that loses the focus once another host has taken index i, as
	// after a removal, applies nothing.
	known := s.hosts.GetUntracked()[i]
	commit := func(edit func(*Host)) {
		if hosts := s.hosts.GetUntracked(); i >= len(hosts) || hosts[i].Server != known.Server || hosts[i].Auth != known.Auth || !slices.Equal(hosts[i].Topics, known.Topics) {
			return
		}
		s.updateHost(i, edit)
		known = s.hosts.GetUntracked()[i]
	}
	commitServer := func() {
		commit(func(hh *Host) { hh.Server = serverV.GetUntracked() })
		serverV.Set(known.Server)
	}
	commitToken := func() { commit(func(hh *Host) { hh.Auth.Token = tokenV.GetUntracked() }) }
	commitUsername := func() { commit(func(hh *Host) { hh.Auth.Username = usernameV.GetUntracked() }) }
	commitPassword := func() { commit(func(hh *Host) { hh.Auth.Password = passwordV.GetUntracked() }) }

	// credentialField is one credential row: its title and a boxed
	// ui.Input (field background, border and radius from ui.ColorsOf's
	// Field and FieldBorder roles, following the appearance), padded
	// like a ui.FormRow row. Unlike the Server field's ui.FormField,
	// whose input has no box of its own, a credential shows its box.
	credentialField := func(title string, in ui.Input) core.Node {
		in.Style = core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)}.Merge(in.Style)
		own := in.StyleFunc
		in.StyleFunc = func() core.Style {
			s := core.Style{Background: colors.Field(), BorderWidth: 1, BorderColor: colors.FieldBorder(), CornerRadius: ui.RadiusControl, BorderCurve: core.BorderCurveContinuous}
			if own != nil {
				s = s.Merge(own())
			}
			return s
		}
		label := labelText(title, colors.Text)
		label.Style.FlexShrink = core.NoShrink
		return core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: spaceSM, Padding: core.Symmetric(spaceXS, spaceMD)}, Children: []core.Node{label, in}}
	}

	// credentials are the chosen mode's rows only.
	credentials := core.Dynamic(func(cx *core.Scope) core.Node {
		switch modeV.Get() {
		case "token":
			return credentialField("Token", ui.Input{
				Masked: true, Placeholder: "access token", Value: tokenV.Get, OnChange: tokenV.Set,
				OnSubmit: func(string) { commitToken() }, OnBlur: commitToken, TestID: "host-token"})
		case "basic":
			return core.Group{
				credentialField("Username", ui.Input{
					Placeholder: "username", Value: usernameV.Get, OnChange: usernameV.Set,
					OnSubmit: func(string) { commitUsername() }, OnBlur: commitUsername, TestID: "host-username"}),
				credentialField("Password", ui.Input{
					Masked: true, Placeholder: "password", Value: passwordV.Get, OnChange: passwordV.Set,
					OnSubmit: func(string) { commitPassword() }, OnBlur: commitPassword, TestID: "host-password"}),
			}
		default:
			return core.Group(nil)
		}
	})

	// Check login snapshots the selected edited host and runs its request
	// on a goroutine, posting the result back to this host's section: the
	// button is disabled with a spinner meanwhile, and the result is
	// keyed to the snapshot's server, so another host's (or a since
	// edited server's) answer never shows here.
	currentServer := func() string {
		if hosts := s.hosts.Get(); i >= 0 && i < len(hosts) {
			return hosts[i].Server
		}
		return ""
	}
	check := func() {
		if checking.GetUntracked() {
			return
		}
		// A field still being edited (no Return, no blur yet) commits
		// first, so the snapshot below is what the user sees typed.
		commitServer()
		commitToken()
		commitUsername()
		commitPassword()
		hosts := s.hosts.GetUntracked()
		if i < 0 || i >= len(hosts) {
			return
		}
		snap := settingsCopyHost(hosts[i])
		checking.Set(true)
		go func() {
			text := loginResultText(fetchOnce(s.m.client, snap, "latest"))
			s.m.app.Post(func() {
				loginFor.Set(snap.Server)
				loginText.Set(text)
				checking.Set(false)
			})
		}()
	}
	result := captionText("", colors.Faint)
	result.TestID = "login-result"
	result.ContentFunc = loginText.Get
	spinner := core.Show{
		When: checking.Get,
		Then: func(*core.Scope) core.Node {
			return ui.Spinner{TestID: "check-login-spinner", Label: "Checking login"}
		},
	}
	loginResult := core.Show{
		When: func() bool { return loginText.Get() != "" && loginFor.Get() == currentServer() },
		Then: func(*core.Scope) core.Node { return result },
	}
	checkRow := core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: spaceSM},
		Children: []core.Node{
			loginResult,
			core.View{Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: spaceSM}, Children: []core.Node{
				spinner,
				ui.Button{Text: "Check login", Variant: ui.ButtonSecondary, Size: ui.SizeSmall,
					Disabled: checking.Get, OnPress: check, TestID: "check-login"},
			}},
		}}

	return core.Group{
		ui.FormSection{Title: "Server", Children: []core.Node{
			ui.FormField{Title: "Server", Input: base.Input{
				Placeholder: defaultServer, Value: serverV.Get, OnChange: serverV.Set,
				OnSubmit: func(string) { commitServer() }, OnBlur: commitServer, TestID: "host-server"}},
			hostErrorNode(cx, s, i),
		}},
		topicsSection(cx, s, i),
		ui.FormSection{Title: "Authentication", Children: []core.Node{
			ui.FormRow{Title: "Authentication", Control: ui.Select[string]{
				Label:   "Authentication",
				Options: []ui.Option[string]{{Value: "none", Label: "None"}, {Value: "token", Label: "Token"}, {Value: "basic", Label: "Basic"}},
				Value:   modeV.Get,
				OnChange: func(v string) {
					modeV.Set(v)
					commit(func(hh *Host) { hh.Auth.Mode = v })
				},
				TestID: "auth-mode"}},
			credentials,
			core.View{Style: core.Style{Padding: core.Symmetric(spaceXS, spaceMD)}, Children: []core.Node{checkRow}},
		}},
	}
}

// hostErrorNode shows host i's missing-topic error (s.hostError) under its
// Server field, and nothing while the host has a topic.
func hostErrorNode(cx *core.Scope, s *settingsState, i int) core.Node {
	return core.Show{
		When: func() bool { return s.hostError(i) != "" },
		Then: func(cx *core.Scope) core.Node {
			return core.View{TestID: "host-error", Children: []core.Node{
				inlineError(cx, func() string { return s.hostError(i) }),
			}}
		},
	}
}

// authModeOrNone is mode as the pop-up shows it: none for an unset mode.
func authModeOrNone(mode string) string {
	if mode == "" {
		return "none"
	}
	return mode
}

// loginResultText is what Check login's section reads for one reply.
func loginResultText(res fetchResult) string {
	switch {
	case res.err != nil:
		return "Host unreachable"
	case res.status >= 200 && res.status < 300:
		return "Login OK"
	default:
		return "Login failed (HTTP " + strconv.Itoa(res.status) + ")"
	}
}
