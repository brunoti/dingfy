package main

import (
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/ui"
)

// panelDot is the side of the status display's dot.
const panelDot core.Points = 8

// openPanel opens the popover that hosts Panel on the system's popover
// material, which draws its corners, rim, shadow and vibrancy: as tall as
// its content, up to 580 pt, past which the subscriptions list scrolls, and
// hidden as it loses the focus.
func openPanel(app *core.Scope, m *model) *desktop.Window {
	return desktop.OpenPanel(app, desktop.PanelOptions{
		Width: 360, Height: 580, Material: desktop.WindowMaterialPopover, FitContent: true, HideOnBlur: true,
	}, func(cx *core.Scope) core.Node {
		return Panel(cx, m)
	})
}

// Panel is the popover under the menu-bar icon: a header with the app's name
// and its one status display, the subscriptions, the selected topic's last
// message and a Settings… row. Its root draws nothing, as the material shows
// behind it, and pins its width, which FitContent would shrink to the
// content's otherwise. Esc hides it.
func Panel(cx *core.Scope, m *model) core.Node {
	cx.OnKey("escape", func() { m.panel.Hide() })
	return core.View{
		TestID: "dingfy-panel",
		Style: core.Style{Width: core.Pt(360), Gap: spaceMD,
			Padding: core.Edges{Top: spaceLG, Right: spaceLG, Bottom: spaceMD, Left: spaceLG}},
		Children: []core.Node{
			panelHeader(cx, m),
			// Past the panel's cap this section gives the height back, which
			// the list takes from its rows.
			core.View{Style: core.Style{Gap: spaceXS, FlexShrink: core.Shrink(1)}, Children: []core.Node{
				sectionHeader(cx, "Subscriptions"),
				subscriptionsList(cx, m),
			}},
			panelLastMessage(cx, m),
			panelSettingsRow(cx, m),
		},
	}
}

// panelHeader is the app's name, the panel's title, beside its one status
// display: a dot in the state's colour and the state in words, with the
// failed polls folded in while the poller retries.
func panelHeader(cx *core.Scope, m *model) core.Node {
	colors := ui.ColorsOf(cx)
	status, retries := m.status, m.retries
	name := titleText("Dingfy", colors.Text)
	name.Role = core.RoleHeader
	state := captionText("", colors.Muted)
	state.ContentFunc = func() string { return panelStatusText(status.Get(), retries.Get()) }
	state.MaxLines, state.Role = 1, core.RoleStatus
	dot := core.View{Style: core.Style{Width: core.Pt(panelDot), Height: core.Pt(panelDot), CornerRadius: panelDot / 2},
		StyleFunc: func() core.Style { return core.Style{Background: panelStatusColor(colors, status.Get())} }}
	return core.View{
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, JustifyContent: core.JustifySpaceBetween, Gap: spaceSM},
		Children: []core.Node{
			name,
			core.View{TestID: "panel-status", Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: spaceXS},
				Children: []core.Node{dot, state}},
		},
	}
}

// panelStatusText is the status display's words for the poller's status:
// short, with the failed polls folded in while the poller retries.
func panelStatusText(status string, retries int) string {
	var text string
	switch {
	case strings.HasPrefix(status, "Offline"):
		text = "Offline, retrying"
	case strings.HasPrefix(status, "Login failed"):
		text = "Login failed, retrying"
	case strings.HasPrefix(status, "Partial"):
		text = "Some hosts retrying"
	case strings.HasPrefix(status, "Rate limited"):
		return "Rate limited, waiting"
	default:
		return status
	}
	if retries > 0 {
		text += " (" + strconv.Itoa(retries) + ")"
	}
	return text
}

// panelStatusColor is the status dot's colour from colors, read where it is
// drawn: connected, failing, partly connected or waiting, else starting.
func panelStatusColor(colors ui.Colors, status string) core.Color {
	switch {
	case strings.HasPrefix(status, "Connected"):
		return colors.Up()
	case strings.HasPrefix(status, "Offline"), strings.HasPrefix(status, "Login failed"):
		return colors.Danger()
	case strings.HasPrefix(status, "Partial"), strings.HasPrefix(status, "Rate limited"):
		return colors.Warn()
	}
	return colors.Faint()
}

// panelLastMessage is the selected topic's last message: its title, its
// text and when it came, or what to do while none has.
func panelLastMessage(cx *core.Scope, m *model) core.Node {
	colors := ui.ColorsOf(cx)
	selected, revision := m.selected, m.revision
	last := func() TopicState {
		revision.Get()
		return stateOf(selected.Get())
	}
	title := labelText("", colors.Text)
	title.ContentFunc = func() string {
		if s := last(); s.Title != "" {
			return s.Title
		}
		return "Nothing yet"
	}
	title.MaxLines = 2
	body := bodyText("", colors.Muted)
	body.ContentFunc = func() string {
		if s := last(); s.Body != "" {
			return s.Body
		}
		return "Publish to a topic to see it here."
	}
	body.MaxLines = 4
	when := captionText("", colors.Faint)
	when.ContentFunc = func() string { return last().Time }
	return core.View{Style: core.Style{Gap: spaceXS}, Children: []core.Node{
		sectionHeader(cx, "Last message"),
		title,
		body,
		core.Show{When: func() bool { return last().Time != "" }, Then: func(*core.Scope) core.Node { return when }},
	}}
}

// panelSettingsRow is the panel's foot, as a menu-bar extra's menu ends: a
// hairline, then a Settings… row that hides the panel and opens Dingfy
// Settings, as the application menu's Settings… item does. Like the list's
// rows it has no hover or press look; the keyboard's focus rings it.
func panelSettingsRow(cx *core.Scope, m *model) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{Style: core.Style{Gap: spaceXS}, Children: []core.Node{
		core.View{Style: core.Style{Height: core.Pt(1)}, StyleFunc: ui.Filled(colors.Line)},
		base.Button{TestID: "panel-settings", Label: "Settings…",
			OnPress: func(core.PressEvent) {
				m.panel.Hide()
				openSettings(m.app, m)
			},
			Style:     core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Padding: core.Edges{Top: spaceXS, Bottom: spaceXS}},
			StyleFunc: func() core.Style { return core.Style{FocusVisible: ui.FocusRing(cx, 2)} },
			Children:  []core.Node{bodyText("Settings…", colors.Text)}},
	}}
}
