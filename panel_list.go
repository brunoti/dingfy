package main

import (
	"slices"
	"strconv"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/ui"
)

// panelListRowHeight is a subscription row's height, set on every row so
// the list's height follows from its row count: ui.List's own row height
// (ui.RowHeight less 8), which a ui.TypeBody line within the row's padding
// fits.
const panelListRowHeight = ui.RowHeight - 8

// panelListEntry is one subscription the list shows: its state key and its
// label, 'host · topic' when the config has more than one host, else the
// bare topic.
type panelListEntry struct{ key, label string }

// panelListEntries returns c's subscriptions in config order.
func panelListEntries(c Config) []panelListEntry {
	var out []panelListEntry
	for _, h := range c.Hosts {
		for _, t := range h.Topics {
			label := t
			if len(c.Hosts) > 1 {
				label = shortHost(h.Server) + " · " + t
			}
			out = append(out, panelListEntry{key: stateKey(h.Server, t), label: label})
		}
	}
	return out
}

// panelListHeight is the height n rows take: the rows, which touch as a
// sidebar's do, within the list's inset; one row's for none, where the
// empty state shows. Only that minimum is set on the list itself: its
// height otherwise follows its rows, so the panel's FitContent cap can
// shrink it and only it scrolls past the cap.
func panelListHeight(n int) core.Points {
	return core.Points(max(n, 1))*panelListRowHeight + 2*spaceXS
}

// subscriptionsList is the panel's subscriptions: a single-selection
// ui.List with one row per topic, its label and its count right-aligned, in
// the list's own selected look. The selection is kept in step with
// m.selected, the one source of the selected key, which the last message
// reads; a click on a row, or Up and Down while the list has the keyboard,
// sets it. The list reads m.cfg itself, so an applied config rebuilds it at
// once, and m.revision for the counts. It is as tall as its rows and
// shrinks at the panel's height cap, past which only it scrolls. It takes
// no fixed height for its row count: a fixed Height on its scroll view
// would stop the panel shrinking it under FitContent, and the panel
// would grow past its cap instead of the list scrolling.
func subscriptionsList(cx *core.Scope, m *model) core.Node {
	colors := ui.ColorsOf(cx)
	entries := core.NewMemoFunc(cx, func() []panelListEntry { return panelListEntries(m.cfg.Get()) },
		slices.Equal[[]panelListEntry])
	entry := func(i int) panelListEntry {
		if list := entries.Get(); i >= 0 && i < len(list) {
			return list[i]
		}
		return panelListEntry{}
	}

	selection := ui.NewSelection(cx, false)
	follow := func(key string) {
		switch {
		case key == "" && selection.Len() > 0:
			selection.Clear()
		case key != "" && (selection.Len() != 1 || !selection.Has(key)):
			selection.Set(key)
		}
	}
	follow(m.selected.GetUntracked())
	cx.Effect(func() {
		key := m.selected.Get()
		cx.Untrack(func() { follow(key) })
	})

	// The panel gives the list the keyboard as it opens, so Up and Down
	// move the selection at once. Nothing before the list in the panel
	// takes the focus, so the first stop Tab reaches is the list.
	window := desktop.CurrentWindow(cx)
	cx.Effect(func() {
		if !window.Visible() {
			return
		}
		cx.Untrack(func() {
			if core.FocusedRef(cx) == nil {
				core.MoveFocus(cx, core.FocusDirNext, false)
			}
		})
	})

	return ui.List{
		TestID:    "subscriptions",
		Label:     "Subscriptions",
		Count:     func() int { return len(entries.Get()) },
		Key:       func(i int) any { return entry(i).key },
		RowLabel:  func(i int) string { return entry(i).label },
		Selection: selection,
		OnSelectionChange: func(s *ui.Selection) {
			if keys := s.Keys(); len(keys) == 1 {
				if key, ok := keys[0].(string); ok {
					m.selected.Set(key)
				}
			}
		},
		EstimatedSize: panelListRowHeight,
		// A cell shows other rows as the list scrolls and as the config
		// changes: its content follows the row it shows.
		Row: func(cx *core.Scope, r core.ListRow) core.Node {
			shown := core.NewMemo(cx, func() panelListEntry { return entry(r.Index()) })
			return core.Dynamic(func(*core.Scope) core.Node {
				e := shown.Get()
				label := bodyText(e.label, colors.Text)
				label.MaxLines = 1
				label.Style = label.Style.Merge(ui.FillRest)
				count := ui.Tabular(captionText("", colors.Muted))
				count.ContentFunc = func() string {
					m.revision.Get()
					return strconv.Itoa(stateOf(e.key).Count)
				}
				return core.View{TestID: "topic-" + e.key,
					Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: spaceSM,
						FlexGrow: 1, MinWidth: core.Pt(0)},
					Children: []core.Node{label, count}}
			})
		},
		Empty: core.View{Style: core.Style{Padding: core.Symmetric(spaceXS, spaceSM)}, Children: []core.Node{
			captionText("No topics — add one in Settings", colors.Muted),
		}},
		Style:     core.Style{FlexShrink: core.Shrink(1), MinHeight: core.Pt(panelListHeight(0))},
		ListStyle: core.Style{Padding: core.All(spaceXS)},
		RowStyle:  core.Style{MinHeight: core.Pt(panelListRowHeight)},
	}
}
