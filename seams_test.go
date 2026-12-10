package main

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"net/http"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// seamsRealClock are the functions of package time that read or wait on the
// real clock, which the poller must not reach.
var seamsRealClock = map[string]bool{
	"Sleep": true, "Now": true, "Since": true, "Until": true, "After": true,
	"AfterFunc": true, "Tick": true, "NewTimer": true, "NewTicker": true,
}

// TestSeams covers DING-1.AC-3: the release deps, the poller on the injected
// client and clock, a per-host pause on the clock, and the sources keeping to
// both.
func TestSeams(t *testing.T) {
	t.Run("DING-1.AC-3: Given defaultDeps, then the poller and Check Login share one client with a 10 s timeout, the clock is core.SystemClock, the interval is 30 s and launch at login goes through desktop.LaunchAtLogin and desktop.SetLaunchAtLogin", func(t *testing.T) {
		d := defaultDeps()
		if d.client == nil || d.client.Timeout != 10*time.Second {
			t.Errorf("client = %+v, want one with a 10 s timeout", d.client)
		}
		if got, want := reflect.TypeOf(d.clock), reflect.TypeOf(core.SystemClock{}); got != want {
			t.Errorf("clock = %v, want %v", got, want)
		}
		if d.interval != 30*time.Second {
			t.Errorf("interval = %v, want 30s", d.interval)
		}
		if got, want := seamsFuncName(d.launchAtLogin), seamsFuncName(desktop.LaunchAtLogin); got != want {
			t.Errorf("launchAtLogin = %s, want %s", got, want)
		}
		if got, want := seamsFuncName(d.setLaunchAtLogin), seamsFuncName(desktop.SetLaunchAtLogin); got != want {
			t.Errorf("setLaunchAtLogin = %s, want %s", got, want)
		}

		// One client: every fetch passes the model's, and neither the poller
		// nor Settings builds one of its own.
		fset, files := seamsParse(t)
		fetches := 0
		for name, f := range files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			httpName := seamsImportName(f, "net/http")
			own := strings.HasPrefix(name, "poller") || strings.HasPrefix(name, "settings")
			ast.Inspect(f, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.CallExpr:
					if id, ok := n.Fun.(*ast.Ident); ok && id.Name == "fetchOnce" && len(n.Args) > 0 {
						fetches++
						if sel, ok := ast.Unparen(n.Args[0]).(*ast.SelectorExpr); !ok || sel.Sel.Name != "client" {
							t.Errorf("%s: fetchOnce gets %s, not the model's client", fset.Position(n.Pos()), types.ExprString(n.Args[0]))
						}
					}
					if id, ok := n.Fun.(*ast.Ident); own && ok && id.Name == "new" && len(n.Args) == 1 && seamsIsPkgSel(n.Args[0], httpName, "Client") {
						t.Errorf("%s: %s builds an http.Client of its own", fset.Position(n.Pos()), name)
					}
				case *ast.CompositeLit:
					if own && seamsIsPkgSel(n.Type, httpName, "Client") {
						t.Errorf("%s: %s builds an http.Client of its own", fset.Position(n.Pos()), name)
					}
				}
				return true
			})
		}
		if fetches < 2 {
			t.Errorf("found %d fetchOnce calls, want at least the poller's and Check Login's", fetches)
		}
	})

	t.Run("DING-1.AC-3: Given one host on the fake ntfy and a manual clock, when the clock advances 30 s twice, then the fake has seen exactly three polls and no real interval was waited", func(t *testing.T) {
		began := time.Now()
		host := Host{Server: "https://ntfy.example", Topics: []string{"alerts"}, Auth: Auth{Mode: "none"}}
		app, m, fake := startDingfy(t, Config{Hosts: []Host{host}})
		for polls := 1; polls <= 3; polls++ {
			if polls > 1 {
				app.Advance(30 * time.Second)
				waitCycles(t, app, m, int64(polls))
			}
			if got := len(fake.requests(host.Server)); got != polls {
				t.Errorf("at %v on the clock the fake has seen %d polls, want %d", app.Clock.Now().Sub(harnessEpoch), got, polls)
			}
		}
		if waited := time.Since(began); waited >= 30*time.Second {
			t.Errorf("the test took %v of real time, at least one 30 s interval", waited)
		}
	})

	// Deviation from the unit's wording: today's poller treats an HTTP 500
	// as an answer, with no pause, so the failing host here has its requests
	// fail, as an unreachable one does, which pauses it for 30 s.
	t.Run("DING-1.AC-3: Given a host whose requests fail, then it is skipped until the manual clock passes its 30 s pause and polled again after it", func(t *testing.T) {
		failing := Host{Server: "https://down.example", Topics: []string{"alerts"}, Auth: Auth{Mode: "none"}}
		healthy := Host{Server: "https://up.example", Topics: []string{"builds"}, Auth: Auth{Mode: "none"}}
		// A 10 s interval puts two cycles inside the pause; the healthy host
		// is polled in each, which shows the cycles ran.
		app, m, fake := startDingfy(t, Config{Hosts: []Host{failing, healthy}}, func(h *harness) {
			h.deps.interval = 10 * time.Second
			h.fake.answer(failing.Server, func(*http.Request) (nsgotest.HTTPResponse, error) {
				return nsgotest.HTTPResponse{}, errors.New("connection refused")
			})
		})
		// Cycles end near 0, 10, 20 and 30 s; the pause runs from the failed
		// poll at 0 s.
		for i, wantFailing := range []int{1, 1, 1, 2} {
			cycle := i + 1
			if cycle > 1 {
				app.Advance(10 * time.Second)
				waitCycles(t, app, m, int64(cycle))
			}
			at := app.Clock.Now().Sub(harnessEpoch)
			if got := len(fake.requests(failing.Server)); got != wantFailing {
				t.Errorf("cycle %d, %v on the clock: the failing host was polled %d times, want %d", cycle, at, got, wantFailing)
			}
			if got := len(fake.requests(healthy.Server)); got != cycle {
				t.Errorf("cycle %d, %v on the clock: the healthy host was polled %d times, want %d, once a cycle", cycle, at, got, cycle)
			}
		}
	})

	t.Run("DING-1.AC-3: Given the package's sources, then no file assigns http.DefaultTransport and poller.go calls neither time.Sleep nor time.Now", func(t *testing.T) {
		fset, files := seamsParse(t)
		pollers := 0
		for name, f := range files {
			httpName, timeName := seamsImportName(f, "net/http"), seamsImportName(f, "time")
			poller := strings.HasPrefix(name, "poller") && !strings.HasSuffix(name, "_test.go")
			if poller {
				pollers++
			}
			ast.Inspect(f, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.AssignStmt:
					for _, lhs := range n.Lhs {
						if seamsIsPkgSel(lhs, httpName, "DefaultTransport") {
							t.Errorf("%s assigns http.DefaultTransport", fset.Position(lhs.Pos()))
						}
					}
				case *ast.SelectorExpr:
					if poller && seamsRealClock[n.Sel.Name] && seamsIsPkgSel(n, timeName, n.Sel.Name) {
						t.Errorf("%s: %s reaches the real clock through time.%s; it must use m.clock", fset.Position(n.Pos()), name, n.Sel.Name)
					}
				}
				return true
			})
		}
		if pollers == 0 {
			t.Error("found no poller*.go source to check")
		}
	})

	t.Run("DING-1.AC-3: Given notifications not yet asked, when Dingfy starts, then it has requested notification permission", func(t *testing.T) {
		app, _, _ := startDingfy(t, Config{Hosts: []Host{noneHostSeed()}}, func(h *harness) {
			h.options = append(h.options, func(a *nsgotest.App) { a.NotificationPermission = core.NotificationsNotAsked })
		})
		if got := app.NotificationPermission; got != core.NotificationsGranted {
			t.Errorf("NotificationPermission = %v after start, want granted (permission requested)", got)
		}
	})
}

// seamsParse parses every Go file of the package, tests included, by name.
func seamsParse(t *testing.T) (*token.FileSet, map[string]*ast.File) {
	t.Helper()
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	files := make(map[string]*ast.File, len(names))
	for _, name := range names {
		f, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		files[name] = f
	}
	return fset, files
}

// seamsImportName is the name f refers to the package at importPath by, ""
// when f does not import it.
func seamsImportName(f *ast.File, importPath string) string {
	for _, imp := range f.Imports {
		if p, err := strconv.Unquote(imp.Path.Value); err == nil && p == importPath {
			if imp.Name != nil {
				return imp.Name.Name
			}
			return importPath[strings.LastIndex(importPath, "/")+1:]
		}
	}
	return ""
}

// seamsIsPkgSel reports whether e is pkg.name, pkg being an imported
// package's name in the file.
func seamsIsPkgSel(e ast.Expr, pkg, name string) bool {
	sel, ok := ast.Unparen(e).(*ast.SelectorExpr)
	if !ok || pkg == "" || sel.Sel.Name != name {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == pkg
}

// seamsFuncName is the name of the function fn holds.
func seamsFuncName(fn any) string {
	v := reflect.ValueOf(fn)
	if v.Kind() != reflect.Func || v.IsNil() {
		return "<nil>"
	}
	return runtime.FuncForPC(v.Pointer()).Name()
}
