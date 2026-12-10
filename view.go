package main

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

// The one spacing scale: every padding and gap in the panel and
// Settings takes one of these instead of a literal.
const (
	spaceXS core.Points = 4
	spaceSM core.Points = 8
	spaceMD core.Points = 12
	spaceLG core.Points = 16
	spaceXL core.Points = 20
)

// titleText is a line in ui.TypeTitle with the role colour color,
// read from ui.ColorsOf(cx) by the caller (colors.Text).
func titleText(text string, color func() core.Color) core.Text {
	return core.Text{Content: text, Style: ui.TypeTitle, StyleFunc: ui.Colored(color)}
}

// labelText is a line in ui.TypeLabel with the role colour color.
func labelText(text string, color func() core.Color) core.Text {
	return core.Text{Content: text, Style: ui.TypeLabel, StyleFunc: ui.Colored(color)}
}

// bodyText is a line in ui.TypeBody with the role colour color.
func bodyText(text string, color func() core.Color) core.Text {
	return core.Text{Content: text, Style: ui.TypeBody, StyleFunc: ui.Colored(color)}
}

// captionText is a line in ui.TypeCaption with the role colour color.
func captionText(text string, color func() core.Color) core.Text {
	return core.Text{Content: text, Style: ui.TypeCaption, StyleFunc: ui.Colored(color)}
}

// sectionHeader is a sentence-case secondary label: the caption type
// at medium weight in the muted colour, as ui.FormSection titles its
// groups. The title's case is shown as given.
func sectionHeader(cx *core.Scope, title string) core.Node {
	colors := ui.ColorsOf(cx)
	return core.Text{Content: title, Role: core.RoleHeader,
		Style:     ui.TypeCaption.Merge(core.Style{FontWeight: ui.Medium}),
		StyleFunc: ui.Colored(colors.Muted)}
}

// inlineError shows msg() in caption size and the danger colour. An
// empty message renders nothing, so no empty line is left behind.
func inlineError(cx *core.Scope, msg func() string) core.Node {
	colors := ui.ColorsOf(cx)
	return core.Show{
		When: func() bool { return msg() != "" },
		Then: func(*core.Scope) core.Node {
			return core.Text{ContentFunc: msg, Style: ui.TypeCaption, StyleFunc: ui.Colored(colors.Danger)}
		},
	}
}

// addRemoveButtons is the square + and − pair beneath a list: add
// with accessibility label addLabel, remove with removeLabel, each
// under its test ID, and remove disabled while removeDisabled
// returns true.
func addRemoveButtons(addLabel, removeLabel, addTestID, removeTestID string, onAdd, onRemove func(), removeDisabled func() bool) core.Node {
	square := core.Style{Width: core.Pt(ui.ButtonHeight), Height: core.Pt(ui.ButtonHeight)}
	return core.View{Class: "flex-row", Style: core.Style{Gap: spaceSM}, Children: []core.Node{
		ui.Button{Text: "+", Label: addLabel, TestID: addTestID, Variant: ui.ButtonSecondary, Style: square, OnPress: onAdd},
		ui.Button{Text: "−", Label: removeLabel, TestID: removeTestID, Variant: ui.ButtonSecondary, Style: square,
			Disabled: removeDisabled, OnPress: onRemove},
	}}
}
