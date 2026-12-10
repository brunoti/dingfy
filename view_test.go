package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

// TestView covers the U-7 view contract: the text helpers render in
// ui.TypeTitle, ui.TypeLabel, ui.TypeBody and ui.TypeCaption with a
// ui.ColorsOf colour, the spacing scale is declared once in view.go,
// and addRemoveButtons renders its square + and − pair with the
// accessibility labels and a remove-disabled func.
func TestView(t *testing.T) {
	t.Run("DING-1.AC-10: Given view.go's text helpers, then title, label, body and caption text render in ui.TypeTitle, ui.TypeLabel, ui.TypeBody and ui.TypeCaption with a ui.ColorsOf colour", func(t *testing.T) {
		var wantText, wantMuted, wantFaint, wantDanger core.Color
		app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
			colors := ui.ColorsOf(cx)
			wantText, wantMuted, wantFaint, wantDanger = colors.Text(), colors.Muted(), colors.Faint(), colors.Danger()
			return core.View{Children: []core.Node{
				titleText("Titleword", colors.Text),
				labelText("Labelword", colors.Text),
				bodyText("Bodyword", colors.Muted),
				captionText("Captionword", colors.Faint),
				sectionHeader(cx, "Last message"),
				inlineError(cx, func() string { return "Missingtopic" }),
			}}
		})

		check := func(selector string, style core.Style, want core.Color) {
			t.Helper()
			s := app.SpanStyle(selector)
			wantWeight := style.FontWeight
			if wantWeight == 0 {
				wantWeight = core.FontWeightNormal
			}
			if s.Font.Size != style.FontSize || s.Font.Weight != wantWeight || s.LineHeight != style.LineHeight {
				t.Errorf("%s style = size %v weight %v line-height %v, want size %v weight %v line-height %v (ui.Type style)", selector, s.Font.Size, s.Font.Weight, s.LineHeight, style.FontSize, wantWeight, style.LineHeight)
			}
			if s.Color != want {
				t.Errorf("%s colour = %v, want the ui.ColorsOf colour %v", selector, s.Color, want)
			}
		}
		check("text:Titleword", ui.TypeTitle, wantText)
		check("text:Labelword", ui.TypeLabel, wantText)
		check("text:Bodyword", ui.TypeBody, wantMuted)
		check("text:Captionword", ui.TypeCaption, wantFaint)

		// sectionHeader is a sentence-case secondary label in the
		// FormSection title's look: caption size, medium, muted, and the
		// title's case untouched.
		if texts := app.Texts(); !slices.Contains(texts, "Last message") {
			t.Errorf("sectionHeader text = %q, want the sentence-case %q among %q", texts, "Last message", texts)
		}
		sec := app.SpanStyle("text:Last")
		if sec.Font.Size != ui.TypeCaption.FontSize || sec.Font.Weight != ui.Medium || sec.Color != wantMuted {
			t.Errorf("sectionHeader style = size %v weight %v colour %v, want caption size %v, Medium, the ui.ColorsOf Muted colour %v", sec.Font.Size, sec.Font.Weight, sec.Color, ui.TypeCaption.FontSize, wantMuted)
		}

		// inlineError shows its message in the danger colour.
		errStyle := app.SpanStyle("text:Missingtopic")
		if errStyle.Font.Size != ui.TypeCaption.FontSize || errStyle.Color != wantDanger {
			t.Errorf("inlineError style = size %v colour %v, want caption size %v and the ui.ColorsOf Danger colour %v", errStyle.Font.Size, errStyle.Color, ui.TypeCaption.FontSize, wantDanger)
		}
	})

	t.Run("DING-1.AC-10: Given the package sources, then the spacing scale is declared once, in view.go", func(t *testing.T) {
		scale := []struct {
			name  string
			value core.Points
		}{
			{"spaceXS", spaceXS},
			{"spaceSM", spaceSM},
			{"spaceMD", spaceMD},
			{"spaceLG", spaceLG},
			{"spaceXL", spaceXL},
		}
		want := map[string]core.Points{}
		for _, s := range scale {
			want[s.name] = s.value
		}
		for name, pts := range map[string]core.Points{"spaceXS": 4, "spaceSM": 8, "spaceMD": 12, "spaceLG": 16, "spaceXL": 20} {
			if want[name] != pts {
				t.Errorf("%s = %v, want %v pt", name, want[name], pts)
			}
		}

		files, err := filepath.Glob("*.go")
		if err != nil {
			t.Fatal(err)
		}
		counts := map[string]int{}
		declaredIn := map[string]string{}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, file, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				decl, ok := n.(*ast.GenDecl)
				if !ok || decl.Tok != token.CONST {
					return true
				}
				for _, spec := range decl.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for _, name := range vs.Names {
						if _, inScale := want[name.Name]; inScale {
							counts[name.Name]++
							declaredIn[name.Name] = filepath.Base(file)
						}
					}
				}
				return true
			})
		}
		for name := range want {
			if counts[name] != 1 || declaredIn[name] != "view.go" {
				t.Errorf("%s declared %d times, in %q; want once, in view.go", name, counts[name], declaredIn[name])
			}
		}
	})

	t.Run("DING-1.AC-12: Given addRemoveButtons labelled Add Host and Remove Host, then two square ui.ButtonOutline buttons render with those accessibility labels and the remove one is disabled while its disabled func returns true", func(t *testing.T) {
		added, removed := 0, 0
		render := func(removeDisabled func() bool) *nsgotest.App {
			return nsgotest.Start(t, func(cx *core.Scope) core.Node {
				return core.View{Children: []core.Node{
					addRemoveButtons("Add Host", "Remove Host", "add-host", "remove-host",
						func() { added++ }, func() { removed++ }, removeDisabled),
				}}
			})
		}

		app := render(func() bool { return true })
		add := app.Find("id:add-host")
		remove := app.Find("id:remove-host")
		if add.Props.Label != "Add Host" {
			t.Errorf("add button accessibility label = %q, want %q", add.Props.Label, "Add Host")
		}
		if remove.Props.Label != "Remove Host" {
			t.Errorf("remove button accessibility label = %q, want %q", remove.Props.Label, "Remove Host")
		}
		app.Find("role:button Add Host")
		app.Find("role:button Remove Host")
		for name, v := range map[string]*nsgotest.View{"add": add, "remove": remove} {
			if v.Frame.Size.Width == 0 || v.Frame.Size.Width != v.Frame.Size.Height {
				t.Errorf("%s button frame = %v, want a square (width == height > 0)", name, v.Frame.Size)
			}
		}
		if texts := app.Texts(); !slices.Contains(texts, "+") || !slices.Contains(texts, "−") {
			t.Errorf("button texts = %q, want +%q and the minus sign among them", texts, "+")
		}
		if !remove.Props.Disabled || app.Enabled("id:remove-host") {
			t.Errorf("remove button enabled while its disabled func returns true (props disabled %v)", remove.Props.Disabled)
		}
		if !app.Enabled("id:add-host") {
			t.Errorf("add button disabled while only remove is disabled")
		}
		app.Press("id:add-host")
		if added != 1 {
			t.Errorf("add presses = %d, want 1", added)
		}

		enabledApp := render(func() bool { return false })
		if !enabledApp.Enabled("id:remove-host") {
			t.Errorf("remove button disabled while its disabled func returns false")
		}
		enabledApp.Press("id:remove-host")
		if removed != 1 {
			t.Errorf("remove presses = %d, want 1", removed)
		}
		// Both buttons are ui.ButtonOutline: nsgotest exposes no variant,
		// so pin the source. ButtonSecondary's low-opacity fill washes the
		// glyph out on the light card, compounded by disabled opacity.
		fset := token.NewFileSet()
		src, err := parser.ParseFile(fset, "view.go", nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		variants := []string{}
		for _, decl := range src.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name.Name != "addRemoveButtons" {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				lit, ok := n.(*ast.CompositeLit)
				if !ok {
					return true
				}
				sel, ok := lit.Type.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "Button" {
					return true
				}
				for _, elt := range lit.Elts {
					kv, ok := elt.(*ast.KeyValueExpr)
					if !ok {
						continue
					}
					key, ok := kv.Key.(*ast.Ident)
					if !ok || key.Name != "Variant" {
						continue
					}
					if vs, ok := kv.Value.(*ast.SelectorExpr); ok {
						variants = append(variants, vs.Sel.Name)
					}
				}
				return true
			})
		}
		if len(variants) != 2 || variants[0] != "ButtonOutline" || variants[1] != "ButtonOutline" {
			t.Errorf("addRemoveButtons button variants = %q, want both %q", variants, "ButtonOutline")
		}
	})
}
