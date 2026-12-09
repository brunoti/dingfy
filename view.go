package main

import (
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

func cardStyle(colors ui.Colors) core.Style {
	return core.Style{
		Background:   ui.Alpha(colors.Inset(), 0.55),
		CornerRadius: 10,
		Padding:      core.Symmetric(10, 12),
	}
}

func sectionLabel(text string, color func() core.Color) core.Node {
	return core.Text{StyleFunc: ui.Colored(color), Class: "text-xs font-semibold uppercase", Content: text}
}

func divider() core.Node {
	return core.View{Class: "h-px bg-neutral-200 bg-neutral-700"}
}
