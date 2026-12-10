package main

import (
	"slices"
	"strconv"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

// boxlessInput is a ui.Input with no border or fill of its own: the
// FormSection card around it is the only box the row sits in.
var boxlessInput = core.Style{
	BorderWidth:  core.Zero,
	CornerRadius: core.Zero,
	Background:   core.Transparent,
	Padding:      core.All(core.Zero),
}

// topicsSection is the Topics section of host i of s: one boxless input
// row per topic, with the square + and − pair beneath. The host's
// missing-topic error shows in the host section (hostErrorNode), not here. It
// builds once for the host it was built for (hostSections rebuilds it as the
// selected host changes, not as topics are edited), holding the rows as typed
// in one signal per row, as the legacy editor holds its fields: a row applies
// s.updateHost only as its editing ends, on Return or as the focus
// leaves, with the list normalised by parseTopics, and the rows then
// show what applied. The row with the focus is the selected row, the
// one − removes; + appends an empty row and focuses it. Removing the
// last topic leaves the host topic-less and unapplied.
func topicsSection(cx *core.Scope, s *settingsState, i int) core.Node {
	hosts := s.hosts.GetUntracked()
	if i < 0 || i >= len(hosts) {
		return nil
	}
	sigs := make([]*core.Signal[string], len(hosts[i].Topics))
	for n, topic := range hosts[i].Topics {
		sigs[n] = core.NewSignal(cx, topic)
	}
	// count is the only signal the rows' builder reads, so typing in a
	// row never rebuilds the list around the field being edited.
	count := core.NewSignal(cx, len(sigs))
	selected := core.NewSignal(cx, 0)
	autofocus := -1

	values := func() []string {
		out := make([]string, len(sigs))
		for n, sig := range sigs {
			out[n] = sig.GetUntracked()
		}
		return out
	}

	// sync makes the rows show next, growing or shrinking the list to
	// match: the rows as normalised when a commit dropped some.
	sync := func(next []string) {
		for n, v := range next {
			if n < len(sigs) {
				sigs[n].Set(v)
			} else {
				sigs = append(sigs, core.NewSignal(cx, v))
			}
		}
		sigs = sigs[:len(next)]
		if count.GetUntracked() != len(next) {
			count.Set(len(next))
		}
	}

	// commit applies the rows as typed, through updateHost, which
	// normalises as stored hosts are normalised. Trailing empty rows
	// stay, so a blur that lands after + does not take the row just
	// added back off the list.
	commit := func() {
		if hs := s.hosts.GetUntracked(); i < 0 || i >= len(hs) {
			return
		}
		cur := values()
		normalized := parseTopics(strings.Join(cur, "\n"))
		trailing := 0
		for trailing < len(cur) && strings.TrimSpace(cur[len(cur)-1-trailing]) == "" {
			trailing++
		}
		topics := slices.Clone(normalized)
		s.updateHost(i, func(h *Host) { h.Topics = topics })
		autofocus = -1
		sync(append(slices.Clone(normalized), make([]string, trailing)...))
		if len(sigs) == 0 {
			selected.Set(0)
		} else if sel := selected.GetUntracked(); sel >= len(sigs) {
			selected.Set(len(sigs) - 1)
		}
	}

	onAdd := func() {
		autofocus = len(sigs)
		selected.Set(len(sigs))
		sigs = append(sigs, core.NewSignal(cx, ""))
		count.Set(len(sigs))
	}

	onRemove := func() {
		if len(sigs) == 0 {
			return
		}
		sel := selected.GetUntracked()
		if sel < 0 || sel >= len(sigs) {
			sel = len(sigs) - 1
		}
		remaining := slices.Delete(slices.Clone(values()), sel, sel+1)
		normalized := parseTopics(strings.Join(remaining, "\n"))
		topics := slices.Clone(normalized)
		s.updateHost(i, func(h *Host) { h.Topics = topics })
		autofocus = -1
		sigs = slices.Delete(sigs, sel, sel+1)
		sync(normalized)
		if sel >= len(sigs) {
			sel = max(0, len(sigs)-1)
		}
		selected.Set(sel)
	}

	rows := core.Dynamic(func(cx *core.Scope) core.Node {
		n := count.Get()
		nodes := make([]core.Node, n)
		for idx := range n {
			sig := sigs[idx]
			nodes[idx] = core.View{Style: core.Style{Padding: core.Symmetric(spaceXS, spaceMD)}, Children: []core.Node{
				ui.Input{
					TestID:    "topic-row-" + strconv.Itoa(idx),
					AutoFocus: idx == autofocus,
					Style:     boxlessInput,
					Value:     sig.Get,
					OnChange:  sig.Set,
					OnSubmit:  func(string) { commit() },
					OnBlur:    commit,
					OnFocus:   func() { selected.Set(idx) },
				},
			}}
		}
		return core.Group(nodes)
	})

	return ui.FormSection{Title: "Topics", Children: []core.Node{
		rows,
		core.View{Style: core.Style{Padding: core.All(spaceSM)}, Children: []core.Node{
			addRemoveButtons("Add Topic", "Remove Topic", "add-topic", "remove-topic",
				onAdd, onRemove, func() bool { return count.Get() == 0 }),
		}},
	}}
}
