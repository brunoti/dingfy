package main

import (
	"fmt"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

// subscriptionsList is the panel's subscription rows, moved out of
// Panel unchanged: one row per topic with its count, reading the
// config as it stands when the panel content is built. It returns a
// column with no fixed height that can shrink, so the panel can give
// it the room its rows need; U-11 fills it with the selection list.
func subscriptionsList(cx *core.Scope, m *model) core.Node {
	cfg, selected, revision := m.cfg, m.selected, m.revision
	colors := ui.ColorsOf(cx)
	c := cfg.Get()
	rows := []core.Node{}
	for _, h := range c.Hosts {
		for _, t := range h.Topics {
			key, server := stateKey(h.Server, t), h.Server
			label := t
			if len(c.Hosts) > 1 {
				label = shortHost(server) + " · " + t
			}
			rows = append(rows, core.View{
				Class: "flex-row items-center gap-1",
				Style: core.Style{CornerRadius: 8, Padding: core.Symmetric(1, 2)},
				StyleFunc: func() core.Style {
					if selected.Get() == key {
						return core.Style{Background: ui.Alpha(colors.Accent(), 0.16)}
					}
					return core.Style{}
				},
				Children: []core.Node{
					core.View{Style: core.Style{Width: core.Pt(5), Height: core.Pt(5), CornerRadius: 3}, StyleFunc: func() core.Style {
						if selected.Get() == key {
							return core.Style{Background: colors.Accent()}
						}
						return core.Style{Background: colors.Faint()}
					}},
					ui.Button{Text: label, Variant: ui.ButtonSecondary, Size: ui.SizeSmall, Flex: 1,
						OnPress: func() { selected.Set(key) }, TestID: "topic-" + key},
					core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs w-6 text-right", ContentFunc: func() string {
						revision.Get()
						return fmt.Sprint(stateOf(key).Count)
					}},
				},
			})
		}
	}
	if len(rows) == 0 {
		rows = append(rows, core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", Content: "No topics — add one in Settings"})
	}

	return core.View{
		Style:    core.Style{FlexShrink: core.Shrink(1), MinHeight: core.Pt(0), Gap: core.Points(2)},
		Children: rows,
	}
}
