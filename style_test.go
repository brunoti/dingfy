package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

// TestStyle is U-17's audit of dingfy/001's restyle: the colour and type
// rules of AC-18 and AC-10, checked by scanning the sources and by walking
// the panel and Settings headless, a live change of appearance (AC-18),
// and the AC-19 rule that tests find the surfaces by root test ID, never
// by index: or kind, and skip nothing.
//
// The scan's rules, precisely:
//
//   - Colour (AC-18): no core.RGB, core.RGBA or core.Color colour
//     conversion/value in any non-test file (AST-checked in any position,
//     call or value; core.Color used purely as a type is not a colour
//     literal), no hex colour literal inside such a use, no arbitrary-
//     value class (bg-[#fff] and the like), and no Tailwind colour
//     class: a bg-, text-, border-, from-, to-, via-, ring-, divide-,
//     outline-, fill- or stroke- token carrying a palette shade
//     (-neutral-200, -red-500, ...) or naming white, black, transparent,
//     current or inherit bare. Layout and alignment classes are not
//     colour: flex-row, w-full, text-right and uppercase pass this scan
//     (uppercase's only use was sectionLabel's, removed with that unused
//     helper, not by this rule).
//   - Type and spacing (AC-10): no Tailwind text-size class (text-xs to
//     text-3xl, sm and base included) in any non-test file, no padding or
//     gap Tailwind class (p-4, px-2, gap-3, mt-1, space-y-2, ...), and no
//     numeric literal inside a Padding or Gap value outside view.go, the
//     one file declaring the scale (spaceXS..spaceXL); a Padding or Gap
//     takes a scale constant or core.Zero.
//   - Test selectors (AC-19): every Surface call in a test file
//     takes an id: selector (panelOf and settingsOf in harness_test.go
//     are the sanctioned route, and surfaces_test.go's own check of them
//     is direct id: use), none takes index:, a kind, or a bare number,
//     and no test skips: the suite runs under nsgotest.Main in
//     harness_test.go's TestMain.
func TestStyle(t *testing.T) {
	t.Run("DING-1.AC-18: Given every non-test source file, then none holds a core.RGB or core.RGBA literal or a Tailwind colour class such as bg-neutral-200", func(t *testing.T) {
		rules := []struct {
			what string
			re   *regexp.Regexp
		}{
			{"a core.RGB or core.RGBA literal", regexp.MustCompile(`core\.RGBA?\s*\(`)},
			{"a Tailwind colour class with a palette shade", regexp.MustCompile(`\b(bg|text|border|from|to|via|ring|divide|outline|fill|stroke)-[a-z]+-\d{2,3}\b`)},
			{"an arbitrary-value Tailwind class (bg-[#fff] and the like)", regexp.MustCompile(`\b(bg|text|border|from|to|via|ring|divide|outline|fill|stroke|p|m|gap)-\[`)},
			{"a bare Tailwind colour class (bg-white, text-black and the like)", regexp.MustCompile(`\b(bg|text|border)-(white|black|transparent|current|inherit)\b`)},
		}
		for _, f := range styleGoFiles(t, false) {
			src := styleRead(t, f)
			for _, r := range rules {
				for _, loc := range r.re.FindAllStringIndex(src, -1) {
					t.Errorf("%s holds %s: %q", f, r.what, styleAround(src, loc[0]))
				}
			}
			styleASTColourScan(t, f, src)
		}
	})

	t.Run("DING-1.AC-10: Given every non-test source file, then no Tailwind text-size class (text-xs to text-3xl) is left and no padding or gap comes from outside view.go's scale", func(t *testing.T) {
		size := regexp.MustCompile(`\btext-(xs|sm|base|lg|xl|[2-9]xl)\b`)
		padClass := regexp.MustCompile(`(^|[\s"])((p|m)[xytrbl]?|gap|space-[xy])-\d`)
		for _, f := range styleGoFiles(t, false) {
			src := styleRead(t, f)
			for _, loc := range size.FindAllStringIndex(src, -1) {
				t.Errorf("%s holds a Tailwind text-size class: %q", f, styleAround(src, loc[0]))
			}
			for _, m := range padClass.FindAllStringSubmatchIndex(src, -1) {
				t.Errorf("%s holds a padding or gap Tailwind class: %q", f, styleAround(src, m[2]))
			}
			if f == "view.go" {
				continue // view.go declares the one spacing scale
			}
			for _, seg := range stylePaddingGaps(src) {
				if strings.IndexFunc(seg, func(r rune) bool { return r >= '0' && r <= '9' }) >= 0 {
					t.Errorf("%s takes padding or gap %q outside view.go's scale, want a spaceXS..spaceXL constant or core.Zero", f, strings.TrimSpace(seg))
				}
			}
		}
	})

	t.Run("DING-1.AC-10: Given the panel and Settings in each auth mode, then every text is 12, 13 or 15 pt (ui.TypeCaption, ui.TypeBody or ui.TypeLabel, ui.TypeTitle)", func(t *testing.T) {
		types := []core.Style{ui.TypeCaption, ui.TypeCaption.Merge(core.Style{FontWeight: ui.Medium}), ui.TypeBody, ui.TypeLabel, ui.TypeTitle}
		check := func(what string, root *nsgotest.View) {
			t.Helper()
			texts := styleWalkTexts(root, true)
			if len(texts) == 0 {
				t.Errorf("%s shows no text", what)
			}
			for _, tx := range texts {
				st := tx.style
				// Headless Settings texts record no line height (0):
				// the size is the type, as settings_test.go's AC-10
				// walk reads it. Where a line height is recorded it
				// must be the type's, as the panel's are. Weight too,
				// resolved as settings_test.go does: unset (0) is
				// core.FontWeightNormal on both sides.
				weight := st.Font.Weight
				if weight == 0 {
					weight = core.FontWeightNormal
				}
				if !slices.ContainsFunc(types, func(ty core.Style) bool {
					tyWeight := ty.FontWeight
					if tyWeight == 0 {
						tyWeight = core.FontWeightNormal
					}
					return st.Font.Size == ty.FontSize && weight == tyWeight && (st.LineHeight == 0 || st.LineHeight == ty.LineHeight)
				}) {
					t.Errorf("%s: %q is %v pt at weight %v on a %v pt line, want ui.TypeCaption (12 pt, normal or medium), ui.TypeBody or ui.TypeLabel (13 pt) or ui.TypeTitle (15 pt) at that type's weight", what, tx.text, st.Font.Size, weight, st.LineHeight)
				}
			}
		}

		// The panel in each auth mode, as Settings opens on each first host.
		for _, first := range []Host{noneHostSeed(), tokenHostSeed(), basicHostSeed()} {
			hosts := []Host{first}
			for _, h := range severalHostsSeed().Hosts {
				if h.Server != first.Server {
					hosts = append(hosts, h)
				}
			}
			app, _, _ := startDingfy(t, Config{Hosts: hosts})
			app.ClickTrayIndex(0, core.MouseButtonLeft)
			panel := panelOf(app)
			if panel == nil {
				t.Fatalf("auth %s: a primary click on the status item did not open the panel by id:dingfy-panel", first.Auth.Mode)
			}
			check("auth "+first.Auth.Mode+" panel", panel.Find("id:dingfy-panel"))
		}

		// Settings in each auth mode, opening on that first host.
		for _, first := range []Host{noneHostSeed(), tokenHostSeed(), basicHostSeed()} {
			hosts := []Host{first}
			for _, h := range severalHostsSeed().Hosts {
				if h.Server != first.Server {
					hosts = append(hosts, h)
				}
			}
			app, m, _ := startDingfy(t, Config{Hosts: hosts})
			_, root := settingsRoot(t, app, m)
			check("auth "+first.Auth.Mode+" Settings", root)
		}
	})

	t.Run("DING-1.AC-18: Given the panel and Settings open in light, when the appearance changes to dark, then their text, muted and separator colours switch to ui.ColorsOf's dark palette without reopening", func(t *testing.T) {
		app, m, panel := panelFixture(t, panelMessages(), 2)
		_, settingsRootView := settingsRoot(t, app, m)

		// Open in light, forced, whatever the host reports.
		app.Post(func() { m.app.SetAppearance(core.AppearanceLight) })
		app.Settle()
		light := panelColours(app, m)

		roots := []*nsgotest.View{panel.Find("id:dingfy-panel"), settingsRootView}
		beforeTexts := styleWalkTexts(roots[0], false)
		beforeTexts = append(beforeTexts, styleWalkTexts(roots[1], false)...)
		if len(beforeTexts) == 0 {
			t.Fatal("the panel and Settings show no text in light")
		}
		roles := make([][]string, len(beforeTexts))
		var textRole, mutedRole int
		for i, tx := range beforeTexts {
			roles[i] = panelRolesOf(tx.style.Color, light)
			if slices.Contains(roles[i], "Text") {
				textRole++
			}
			if slices.Contains(roles[i], "Muted") {
				mutedRole++
			}
		}
		// Separators: a view whose fill or rim is ui.ColorsOf's Line or
		// Border in light, recorded by its place in the flattened walk of
		// both roots and which field carried it, to pair with dark.
		type sepAt struct {
			view  int
			field int // 0 Background, 1 BorderColor
			roles []string
		}
		var beforeViews []*nsgotest.View
		for _, root := range roots {
			beforeViews = append(beforeViews, settingsViews(root)...)
		}
		var seps []sepAt
		for i, v := range beforeViews {
			for field, c := range []core.Color{v.Style.Background, v.Style.BorderColor} {
				if c == 0 {
					continue
				}
				var rs []string
				for _, r := range panelRolesOf(c, light) {
					if r == "Line" || r == "Border" {
						rs = append(rs, r)
					}
				}
				if len(rs) > 0 {
					seps = append(seps, sepAt{i, field, rs})
				}
			}
		}
		if textRole == 0 || mutedRole == 0 {
			t.Errorf("in light the panel and Settings show %d Text-role and %d Muted-role texts, want at least one of each in ui.ColorsOf's colours", textRole, mutedRole)
		}
		if len(seps) == 0 {
			t.Error("in light no view of the panel or Settings carries ui.ColorsOf's Line or Border as a separator's fill or rim")
		}

		// The appearance turns dark, through app.Post, with both surfaces
		// already open: neither closes nor reopens.
		app.Post(func() { m.app.SetAppearance(core.AppearanceDark) })
		app.Settle()
		dark := panelColours(app, m)
		for _, role := range []string{"Text", "Muted", "Line", "Border"} {
			if dark[role] == light[role] {
				t.Fatalf("ui.ColorsOf's %s is %#08x in both appearances: the appearance did not turn dark", role, dark[role])
			}
		}
		if panelOf(app) != panel || !m.panel.Visible() {
			t.Fatal("the panel closed, reopened or hid as the appearance changed, want it open throughout")
		}
		if settingsOf(app) == nil {
			t.Fatal("Settings is no longer found by id:dingfy-settings after the appearance changed, want it open throughout")
		}

		afterTexts := styleWalkTexts(panel.Find("id:dingfy-panel"), false)
		afterTexts = append(afterTexts, styleWalkTexts(settingsOf(app).Find("id:dingfy-settings"), false)...)
		if len(afterTexts) != len(beforeTexts) {
			t.Fatalf("the panel and Settings show %d texts in light and %d in dark, want the same texts without reopening", len(beforeTexts), len(afterTexts))
		}
		for i, tx := range afterTexts {
			if tx.text != beforeTexts[i].text {
				t.Fatalf("text %d changed with the appearance: %q in light, %q in dark", i, beforeTexts[i].text, tx.text)
			}
			if len(roles[i]) == 0 {
				t.Errorf("%q is %#08x in light, not one of ui.ColorsOf's colours", tx.text, beforeTexts[i].style.Color)
				continue
			}
			if !slices.ContainsFunc(roles[i], func(r string) bool { return dark[r] == tx.style.Color }) {
				t.Errorf("%q is %#08x in dark, want ui.ColorsOf's dark %s %#08x, as it was %s in light", tx.text, tx.style.Color, roles[i][0], dark[roles[i][0]], strings.Join(roles[i], " or "))
			}
		}

		// The separators, paired by walk place and field, took the dark
		// Line or Border they were in light.
		var afterViews []*nsgotest.View
		for _, root := range []*nsgotest.View{panel.Find("id:dingfy-panel"), settingsOf(app).Find("id:dingfy-settings")} {
			afterViews = append(afterViews, settingsViews(root)...)
		}
		if len(afterViews) != len(beforeViews) {
			t.Errorf("the panel and Settings walk %d views in light and %d in dark, want the same views without reopening", len(beforeViews), len(afterViews))
		}
		fieldNames := []string{"fill (Background)", "rim (BorderColor)"}
		for _, s := range seps {
			if s.view >= len(afterViews) {
				t.Errorf("separator at view %d (%s, %s in light) is gone in dark, want ui.ColorsOf's dark palette without reopening", s.view, fieldNames[s.field], strings.Join(s.roles, " or "))
				continue
			}
			c := []core.Color{afterViews[s.view].Style.Background, afterViews[s.view].Style.BorderColor}[s.field]
			if !slices.ContainsFunc(s.roles, func(r string) bool { return dark[r] == c }) {
				t.Errorf("separator at view %d, %s, is %#08x in dark, want ui.ColorsOf's dark %s %#08x, as it was %s in light", s.view, fieldNames[s.field], c, s.roles[0], dark[s.roles[0]], strings.Join(s.roles, " or "))
			}
		}
	})

	t.Run("DING-1.AC-19: Given the test files, then every UI test finds the panel and Settings by root test ID, none by index: or kind, and go test ./... runs them all headless on the Mac mini with none skipped", func(t *testing.T) {
		// The patterns are built so this file does not match its own scan.
		indexSel := regexp.MustCompile("[\"`]" + "ind" + "ex:")
		surfaceArg := regexp.MustCompile(`\.Surface\(\s*"([^"]*)"`)
		surfaceNum := regexp.MustCompile(`\.Surface\(\s*\d`)
		skip := regexp.MustCompile(`\.Sk` + `ip\(|Skip` + `Now\(`)
		for _, f := range styleGoFiles(t, true) {
			src := styleRead(t, f)
			for _, loc := range indexSel.FindAllStringIndex(src, -1) {
				t.Errorf("%s finds a surface by index: %q, want the root test ID (panelOf, settingsOf)", f, styleAround(src, loc[0]))
			}
			for _, m := range surfaceArg.FindAllStringSubmatch(src, -1) {
				if !strings.HasPrefix(m[1], "id:") {
					t.Errorf("%s finds a surface by %q, want an id: root test ID selector", f, m[1])
				}
			}
			if surfaceNum.MatchString(src) {
				t.Errorf("%s finds a surface by a bare number, want the root test ID (panelOf, settingsOf)", f)
			}
			for _, loc := range skip.FindAllStringIndex(src, -1) {
				t.Errorf("%s skips a test: %q, want every test run headless", f, styleAround(src, loc[0]))
			}
		}
		harness := styleRead(t, "harness_test.go")
		if !strings.Contains(harness, "nsgotest.Main(") {
			t.Error("harness_test.go's TestMain does not run the suite under nsgotest.Main, want the headless harness")
		}
	})
}

// styleGoFiles lists the package's .go files in the working directory:
// the non-test sources, or the test files when tests is set.
func styleGoFiles(t *testing.T, tests bool) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") {
			continue
		}
		if strings.HasSuffix(name, "_test.go") == tests {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	if len(out) == 0 {
		t.Fatal("found no .go files to scan in the package directory")
	}
	return out
}

// styleRead reads the package file name.
func styleRead(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// styleAround shows the source around a match offset, for a failure.
func styleAround(src string, at int) string {
	lo := max(0, at-24)
	hi := min(len(src), at+40)
	return strings.ReplaceAll(src[lo:hi], "\n", " ")
}

// stylePaddingGaps returns the value of every Padding or Gap field in
// src: from the field name to the comma or closing bracket at the same
// nesting depth, across lines while brackets are open.
func stylePaddingGaps(src string) []string {
	var out []string
	for _, m := range regexp.MustCompile(`\b(Padding|Gap)\s*:`).FindAllStringIndex(src, -1) {
		depth := 0
		for i := m[1]; i < len(src); i++ {
			switch src[i] {
			case '(', '[', '{':
				depth++
			case ')', ']', '}':
				if depth == 0 {
					out = append(out, src[m[1]:i])
					i = len(src)
				} else {
					depth--
				}
			case ',':
				if depth == 0 {
					out = append(out, src[m[1]:i])
					i = len(src)
				}
			}
			if i >= len(src) {
				break
			}
		}
	}
	return out
}

// styleText is one text found walking a surface, with its resolved style.
type styleText struct {
	text  string
	style nsgotest.TextStyle
}

// styleWalkTexts lists every text under root in tree order, hidden subtrees
// left out as settingsViews leaves them, each text view's own style and
// its spans'. With inputs, each input's style is listed too (the type
// walk); without, only drawn texts (the colour walk, whose styles are
// palette colours).
func styleWalkTexts(root *nsgotest.View, inputs bool) []styleText {
	var out []styleText
	for _, v := range settingsViews(root) {
		switch v.Kind {
		case nsgotest.KindText:
			out = append(out, styleText{v.Text, v.TextStyle})
			for _, span := range v.Spans {
				out = append(out, styleText{v.Text, span.Style})
			}
		case nsgotest.KindInput:
			if inputs {
				out = append(out, styleText{settingsTextOf(v), v.Input.Style})
			}
		}
	}
	return out
}

// styleASTColourScan AST-checks src (one non-test file) for colour
// literals the regex scan misses: any core.RGB/core.RGBA use in any
// position (call or value), any core.Color conversion or value use
// (core.Color purely as a type exempt), and any hex integer literal
// inside such a use (0x112233, 0x11_22_33, ...).
func styleASTColourScan(t *testing.T, name, src string) {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, src, 0)
	if err != nil {
		t.Errorf("%s does not parse for the AST colour scan: %v", name, err)
		return
	}
	pkg := "core"
	for _, imp := range file.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		if p != "github.com/nsgo-dev/nsgo/core" {
			continue
		}
		if imp.Name != nil {
			pkg = imp.Name.Name
		}
	}
	isColourSel := func(sel *ast.SelectorExpr) bool {
		id, ok := sel.X.(*ast.Ident)
		return ok && id.Name == pkg && (sel.Sel.Name == "RGB" || sel.Sel.Name == "RGBA" || sel.Sel.Name == "Color")
	}
	var stack []ast.Node
	ast.Inspect(file, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		if sel, ok := n.(*ast.SelectorExpr); ok && isColourSel(sel) {
			flag := sel.Sel.Name != "Color" // RGB/RGBA are never types
			if sel.Sel.Name == "Color" && len(stack) > 0 {
				switch p := stack[len(stack)-1].(type) {
				case *ast.CallExpr:
					flag = p.Fun == sel // conversion core.Color(...)
				case *ast.Field, *ast.ArrayType, *ast.MapType, *ast.StarExpr, *ast.ChanType, *ast.TypeAssertExpr:
					flag = false // a type use, not a colour value
				case *ast.ValueSpec:
					flag = p.Type != sel
				case *ast.TypeSpec, *ast.CompositeLit:
					flag = false
				default:
					flag = true // value position
				}
				if len(stack) > 1 {
					if _, isParen := stack[len(stack)-1].(*ast.ParenExpr); isParen {
						flag = true
					}
				}
			}
			if flag {
				t.Errorf("%s holds a %s.%s colour literal/value at %s, want a ui.ColorsOf palette colour (AC-18)", name, pkg, sel.Sel.Name, fset.Position(sel.Pos()))
			}
		}
		if call, ok := n.(*ast.CallExpr); ok {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && isColourSel(sel) {
				ast.Inspect(call, func(m ast.Node) bool {
					if lit, ok := m.(*ast.BasicLit); ok && lit.Kind == token.INT && isHexLit(lit.Value) {
						t.Errorf("%s holds hex colour literal %s at %s inside %s.%s(...), want no colour literal (AC-18)", name, lit.Value, fset.Position(lit.Pos()), pkg, sel.Sel.Name)
					}
					return true
				})
			}
		}
		stack = append(stack, n)
		return true
	})
}

// isHexLit reports whether a Go integer literal is hexadecimal.
func isHexLit(s string) bool {
	if len(s) < 3 || s[0] != '0' {
		return false
	}
	switch s[1] {
	case 'x', 'X':
		return true
	}
	return false
}
