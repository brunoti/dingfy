package main

import (
	"slices"
	"strconv"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

// hostsListRowHeight is a host row's height, set on every row so the
// list's height follows from its row count: ui.List's own row height
// (ui.RowHeight less 8), which a ui.TypeBody line within the row's
// padding fits, as in the panel's subscriptions list.
const hostsListRowHeight = ui.RowHeight - 8

// hostsListHeight is the height the list takes for n rows: the rows,
// which touch, within the list's inset; one row's for none, where the
// empty state shows.
func hostsListHeight(n int) core.Points {
	return core.Points(max(n, 1))*hostsListRowHeight + 2*spaceXS
}

// hostsListEntry is one host the list shows: its key (its index in
// s.hosts), its short host name and its topic count.
type hostsListEntry struct {
	key   int
	name  string
	count int
}

// hostsListEntries returns s's hosts in order, each with its short
// host name (shortHost) and topic count.
func hostsListEntries(hosts []Host) []hostsListEntry {
	out := make([]hostsListEntry, len(hosts))
	for i, h := range hosts {
		out[i] = hostsListEntry{key: i, name: shortHost(h.Server), count: len(h.Topics)}
	}
	return out
}

// hostsList is the Hosts section of Settings: s's hosts as a
// single-selection ui.List bound to s.selected, one row per host
// showing its short host name and topic count, with the square + and
// − buttons beneath it inside the section. Selecting a row shows
// that host's sections below; + appends a host and selects it, −
// deletes the selected host and is disabled while one host remains.
func hostsList(cx *core.Scope, s *settingsState) core.Node {
	colors := ui.ColorsOf(cx)
	entries := core.NewMemoFunc(cx, func() []hostsListEntry { return hostsListEntries(s.hosts.Get()) },
		slices.Equal[[]hostsListEntry])
	entry := func(i int) hostsListEntry {
		if list := entries.Get(); i >= 0 && i < len(list) {
			return list[i]
		}
		return hostsListEntry{key: i}
	}

	// The list's selection and s.selected are kept in step, either
	// way: a click on a row selects the host, and addHost/removeHost
	// selecting a host shows in the list.
	selection := ui.NewSelection(cx, false)
	follow := func() {
		i, hosts := s.selected.GetUntracked(), s.hosts.GetUntracked()
		switch {
		case i < 0 || i >= len(hosts):
			if selection.Len() > 0 {
				selection.Clear()
			}
		case selection.Len() != 1 || !selection.Has(i):
			selection.Set(i)
		}
	}
	follow()
	cx.Effect(func() {
		s.selected.Get()
		s.hosts.Get()
		cx.Untrack(follow)
	})

	list := ui.List{
		TestID: "hosts-list",
		Label:  "Hosts",
		Count:  func() int { return len(entries.Get()) },
		Key:    func(i int) any { return entry(i).key },
		RowLabel: func(i int) string {
			e := entry(i)
			return e.name + ", " + strconv.Itoa(e.count) + " topics"
		},
		Selection: selection,
		OnSelectionChange: func(sel *ui.Selection) {
			if keys := sel.Keys(); len(keys) == 1 {
				if i, ok := keys[0].(int); ok {
					s.selectHost(i)
				}
			}
		},
		EstimatedSize: hostsListRowHeight,
		// A cell shows other rows as the hosts change: its content
		// follows the row it shows.
		Row: func(cx *core.Scope, r core.ListRow) core.Node {
			shown := core.NewMemo(cx, func() hostsListEntry { return entry(r.Index()) })
			return core.Dynamic(func(*core.Scope) core.Node {
				e := shown.Get()
				name := bodyText(e.name, colors.Text)
				name.MaxLines = 1
				name.Style = name.Style.Merge(ui.FillRest)
				count := ui.Tabular(captionText("", colors.Muted))
				count.ContentFunc = func() string { return strconv.Itoa(e.count) }
				return core.View{
					Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: spaceSM,
						FlexGrow: 1, MinWidth: core.Pt(0)},
					Children: []core.Node{name, count},
				}
			})
		},
		Empty: core.View{Style: core.Style{Padding: core.Symmetric(spaceXS, spaceSM)}, Children: []core.Node{
			captionText("No hosts", colors.Muted),
		}},
		ListStyle:     core.Style{Padding: core.All(spaceXS)},
		ListStyleFunc: func() core.Style { return core.Style{Height: core.Pt(hostsListHeight(len(entries.Get())))} },
		RowStyle:      core.Style{MinHeight: core.Pt(hostsListRowHeight)},
	}

	buttons := core.View{Style: core.Style{Padding: core.All(spaceSM)}, Children: []core.Node{
		addRemoveButtons("Add Host", "Remove Host", "add-host", "remove-host",
			s.addHost, s.removeHost,
			func() bool { return len(s.hosts.Get()) <= 1 }),
	}}

	return ui.FormSection{Title: "Hosts", Children: []core.Node{list, buttons}}
}
