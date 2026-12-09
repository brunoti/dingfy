package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

// openPanel opens the popover that hosts Panel.
func openPanel(app *core.Scope, cfg *core.Signal[Config], selected *core.Signal[string], revision *core.Signal[int], count *core.Signal[int], status, updated *core.Signal[string], retries *core.Signal[int]) *desktop.Window {
	return desktop.OpenPanel(app, desktop.PanelOptions{
		Width: 360, Height: 580, HideOnBlur: true, Transparent: true,
	}, func(cx *core.Scope) core.Node {
		return Panel(cx, cfg, selected, revision, count, status, updated, retries)
	})
}

// Panel is the native popover anchored to the menu-bar icon.
func Panel(cx *core.Scope, cfg *core.Signal[Config], selected *core.Signal[string], revision *core.Signal[int], count *core.Signal[int], status, updated *core.Signal[string], retries *core.Signal[int]) core.Node {
	colors := ui.ColorsOf(cx)
	c := cfg.Get()
	rows := []core.Node{}
	topics := 0
	for _, h := range c.Hosts {
		for _, t := range h.Topics {
			topics++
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
		Class: "flex-1 p-4 gap-2",
		IOS:   core.IOSViewProps{BackdropMaterial: core.BackdropThick},
		Style: core.Style{
			Background:      ui.Alpha(colors.Surface(), 0.82),
			CornerRadius:    12,
			BackdropFilters: []core.Filter{core.Blur(24)},
			Shadows: []core.BoxShadow{{
				Offset: core.Point{Y: 4}, Blur: 18, Color: core.RGBA(0x000000, 0.35),
			}},
		},
		Children: []core.Node{
			core.View{Class: "flex-row items-center gap-2", Children: []core.Node{
				core.Icon{SVG: lucide.Bell(), StyleFunc: func() core.Style {
					return core.Style{Width: core.Pt(16), Height: core.Pt(16), Color: colors.Accent()}
				}},
				core.Text{StyleFunc: ui.Colored(colors.Text), Class: "text-base font-semibold", Content: "Dingfy"},
				core.View{Class: "flex-1"},
				ui.Badge{TextFunc: func() string { return shortStatus(status.Get()) }, VariantFunc: func() ui.BadgeVariant {
					return statusVariant(status.Get())
				}},
			}},
			core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", ContentFunc: func() string {
				c := cfg.Get()
				return strconv.Itoa(len(c.Hosts)) + " hosts · " + strconv.Itoa(topicCount(c)) + " topics"
			}},
			divider(),
			sectionLabel("Subscriptions", colors.Muted),
			ui.ScrollView{Style: core.Style{Height: core.Pt(132)}, ContentStyle: core.Style{Gap: core.Points(2)}, Children: rows},
			core.View{Style: cardStyle(colors), Children: []core.Node{
				core.Text{StyleFunc: ui.Colored(colors.Text), Class: "text-3xl font-semibold", ContentFunc: func() string {
					revision.Get()
					return fmt.Sprint(stateOf(selected.Get()).Count)
				}},
				core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", ContentFunc: func() string {
					server, topic := splitKey(selected.Get())
					label := topic
					if len(cfg.Get().Hosts) > 1 {
						label = shortHost(server) + " · " + topic
					}
					return label + " · messages"
				}},
			}},
			divider(),
			sectionLabel("Last message", colors.Muted),
			core.Text{StyleFunc: ui.Colored(colors.Text), Class: "text-sm font-semibold", ContentFunc: func() string {
				revision.Get()
				s := stateOf(selected.Get())
				if s.Title != "" {
					return s.Title
				}
				return "Nothing yet"
			}},
			core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-sm", ContentFunc: func() string {
				revision.Get()
				s := stateOf(selected.Get())
				if s.Body != "" {
					return s.Body
				}
				return "Publish to a topic to see it here."
			}},
			core.Text{StyleFunc: ui.Colored(colors.Faint), Class: "text-xs", ContentFunc: func() string {
				revision.Get()
				return stateOf(selected.Get()).Time
			}},
			divider(),
			core.View{Class: "flex-row justify-between", Children: []core.Node{
				core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", Content: "Status"},
				core.Text{StyleFunc: ui.Colored(colors.Text), Class: "text-xs text-right", ContentFunc: func() string { return status.Get() }},
			}},
			core.Text{StyleFunc: ui.Colored(colors.Faint), Class: "text-xs", ContentFunc: func() string {
				return updated.Get() + " · retries " + strconv.Itoa(retries.Get())
			}},
		},
	}
}

func topicCount(c Config) int {
	n := 0
	for _, h := range c.Hosts {
		n += len(h.Topics)
	}
	return n
}

func shortStatus(s string) string {
	switch {
	case strings.HasPrefix(s, "Connected"):
		return "Live"
	case strings.HasPrefix(s, "Offline"), strings.HasPrefix(s, "Login"), strings.HasPrefix(s, "Rate"):
		return "Retrying"
	case strings.HasPrefix(s, "Partial"):
		return "Partial"
	default:
		return "Starting"
	}
}

func statusVariant(s string) ui.BadgeVariant {
	switch shortStatus(s) {
	case "Live":
		return ui.BadgeSuccess
	case "Retrying", "Partial":
		return ui.BadgeWarn
	default:
		return ui.BadgeNeutral
	}
}
