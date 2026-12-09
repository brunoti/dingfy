package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// appDecls are the only declarations app.go may hold: the entry point and the
// wiring (newApp, start, deps and defaultDeps arrive with the seams).
var appDecls = map[string]bool{
	"main":        true,
	"App":         true,
	"newApp":      true,
	"start":       true,
	"deps":        true,
	"defaultDeps": true,
}

// layoutHome maps each declaration of research/dingfy-audit.md §3 to the
// file-name prefix of its responsibility. A declaration may later be deleted,
// or moved to another file with the same prefix (settings_host.go), without
// touching this table. Methods are keyed Type.method.
var layoutHome = map[string]string{
	"Host":             "config",
	"Config":           "config",
	"Auth":             "config",
	"defaultConfig":    "config",
	"decodeConfig":     "config",
	"normalizeHost":    "config",
	"loadConfig":       "config",
	"saveConfig":       "config",
	"Auth.header":      "config",
	"ntfyMessage":      "state",
	"stateKey":         "state",
	"splitKey":         "state",
	"firstKey":         "state",
	"shortHost":        "state",
	"TopicState":       "state",
	"topicStates":      "state",
	"stateOf":          "state",
	"recordMessage":    "state",
	"resetStates":      "state",
	"fetchResult":      "ntfy",
	"fetchOnce":        "ntfy",
	"cursor":           "ntfy",
	"newCursors":       "ntfy",
	"contains":         "ntfy",
	"shaKey":           "ntfy",
	"sameConfig":       "ntfy",
	"poll":             "poller",
	"TrayIcon":         "tray",
	"newTray":          "tray",
	"Panel":            "panel",
	"openPanel":        "panel",
	"topicCount":       "panel",
	"shortStatus":      "panel",
	"statusVariant":    "panel",
	"cardStyle":        "view",
	"sectionLabel":     "view",
	"divider":          "view",
	"hostDraft":        "settings",
	"newHostDraft":     "settings",
	"hostDraft.config": "settings",
	"openSettings":     "settings",
	"hostCard":         "settings",
	"parseTopics":      "settings",
	"modeLabel":        "settings",
	"nextMode":         "settings",
	"setString":        "signals",
	"setInt":           "signals",
}

// packageDecls parses every non-test Go file of the package and returns the
// file that holds each top-level declaration.
func packageDecls(t *testing.T) map[string]string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	decls := make(map[string]string)
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, file, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse %s: %v", file, err)
		}
		for _, decl := range f.Decls {
			for _, name := range declNames(decl) {
				decls[name] = file
			}
		}
	}
	return decls
}

// declNames lists the names a top-level declaration introduces; imports and
// blank identifiers introduce none.
func declNames(decl ast.Decl) []string {
	switch d := decl.(type) {
	case *ast.FuncDecl:
		if d.Recv == nil || len(d.Recv.List) == 0 {
			return []string{d.Name.Name}
		}
		return []string{receiverType(d.Recv.List[0].Type) + "." + d.Name.Name}
	case *ast.GenDecl:
		var names []string
		for _, spec := range d.Specs {
			switch s := spec.(type) {
			case *ast.TypeSpec:
				names = append(names, s.Name.Name)
			case *ast.ValueSpec:
				for _, n := range s.Names {
					if n.Name != "_" {
						names = append(names, n.Name)
					}
				}
			}
		}
		return names
	}
	return nil
}

func receiverType(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.StarExpr:
		return receiverType(e.X)
	case *ast.IndexExpr:
		return receiverType(e.X)
	case *ast.IndexListExpr:
		return receiverType(e.X)
	case *ast.Ident:
		return e.Name
	}
	return "?"
}

// DING-1.AC-1: Given the package parsed with go/parser, then app.go declares
// only main, App, newApp, start, deps and defaultDeps, and every declaration
// of the audit's §3 table that still exists sits in a file named for its
// responsibility (config, state, ntfy, poller, tray, panel, view, settings,
// signals).
func TestLayout(t *testing.T) {
	t.Run("DING-1.AC-1: Given the package parsed with go/parser, then app.go declares only main, App, newApp, start, deps and defaultDeps, and every declaration of the audit's §3 table that still exists sits in a file named for its responsibility", func(t *testing.T) {
		decls := packageDecls(t)
		names := make([]string, 0, len(decls))
		for name := range decls {
			names = append(names, name)
		}
		sort.Strings(names)

		for _, name := range names {
			if decls[name] == "app.go" && !appDecls[name] {
				t.Errorf("app.go declares %s; app.go may hold only main, App, newApp, start, deps and defaultDeps", name)
			}
		}
		for _, name := range names {
			prefix, ok := layoutHome[name]
			if !ok {
				continue
			}
			if file := decls[name]; !strings.HasPrefix(file, prefix) {
				t.Errorf("%s sits in %s; it belongs in a file whose name starts with %q", name, file, prefix)
			}
		}
	})
}
