package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestMain runs the package's tests under nsgotest: headless, unless
// `nsgo test -target` runs them on a platform.
func TestMain(m *testing.M) { nsgotest.Main(m) }

// harnessEpoch is where every harness clock starts, as nsgotest's own does.
var harnessEpoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// harness is what startDingfy starts Dingfy with. An option given to
// startDingfy changes it before the app starts: deps (the fake's client, the
// harness clock, a 30 s interval and a launch-at-login setting kept in the
// test), the fake's answers, the storage seeded through nsgotest.Storage, or
// nsgotest options applied after the harness's own.
type harness struct {
	deps    deps
	clock   *harnessClock
	fake    *fakeNtfy
	storage map[string]string
	options []nsgotest.Option
}

// harnessClock is the clock startDingfy gives deps: the one ManualClock the
// app runs on too (nsgotest.Clock), counting the timers armed through it.
// The poller arms one as each cycle ends, so the count is the cycles ended.
type harnessClock struct {
	*core.ManualClock
	armed atomic.Int64
}

// AfterFunc arms f on the manual clock and counts it.
func (c *harnessClock) AfterFunc(d time.Duration, f func()) (stop func() bool) {
	c.armed.Add(1)
	return c.ManualClock.AfterFunc(d, f)
}

// startDingfy starts Dingfy headless as a macOS desktop app with c in its
// storage and returns the app, its model and the fake ntfy that answers every
// request. The app and deps share one manual clock, and notifications are
// granted. It returns once the first poll cycle has ended; the test fails if
// the fake refused any request.
func startDingfy(t *testing.T, c Config, opts ...func(*harness)) (app *nsgotest.App, m *model, fake *fakeNtfy) {
	t.Helper()
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	clock := &harnessClock{ManualClock: core.NewManualClock(harnessEpoch)}
	fake = &fakeNtfy{answers: map[string]nsgotest.HTTPHandler{}}
	login := false
	h := &harness{
		deps: deps{
			client:           &http.Client{Transport: fake},
			clock:            clock,
			interval:         30 * time.Second,
			launchAtLogin:    func(_ *core.Scope, done func(bool)) { done(login) },
			setLaunchAtLogin: func(_ *core.Scope, on bool) { login = on },
		},
		clock:   clock,
		fake:    fake,
		storage: map[string]string{"config": string(raw)},
	}
	for _, opt := range opts {
		opt(h)
	}
	fake.route(c)
	t.Cleanup(func() {
		if refused := fake.refused(); len(refused) > 0 {
			t.Errorf("the fake ntfy refused requests no route takes: %+v", refused)
		}
	})
	options := append([]nsgotest.Option{
		nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop}),
		nsgotest.Clock(h.clock.ManualClock),
		nsgotest.Storage(h.storage),
		func(a *nsgotest.App) { a.NotificationPermission = core.NotificationsGranted },
	}, h.options...)
	app = nsgotest.StartApp(t, func(cx *core.Scope) { m = start(cx, h.deps) }, options...)
	waitCycles(t, app, m, 1)
	return app, m, fake
}

// waitCycles settles app, without moving its clock, until n poll cycles have
// ended and the UI thread has applied what they posted, failing the test
// after 10 s of real time.
func waitCycles(t testing.TB, app *nsgotest.App, m *model, n int64) {
	t.Helper()
	clock, ok := m.clock.(*harnessClock)
	if !ok {
		t.Fatalf("waitCycles needs the harness clock in deps, not %T", m.clock)
	}
	deadline := time.Now().Add(10 * time.Second)
	for app.Settle(); clock.armed.Load() < n; app.Settle() {
		if time.Now().After(deadline) {
			t.Fatalf("poll cycle %d did not end within 10 s of real time; %d did", n, clock.armed.Load())
		}
		time.Sleep(time.Millisecond)
	}
	// What the cycle posted before arming the next is applied by now.
	app.Settle()
}

// panelOf finds the panel by its root test ID, never by position or kind:
// the tray's view surface goes away in a later unit, the ID stays.
func panelOf(app *nsgotest.App) *nsgotest.Surface {
	return app.Surface("id:dingfy-panel")
}

// settingsOf finds Settings by its root test ID, as panelOf finds the panel.
func settingsOf(app *nsgotest.App) *nsgotest.Surface {
	return app.Surface("id:dingfy-settings")
}

// noneHostSeed is one public host with no credentials.
func noneHostSeed() Host {
	return Host{Server: "https://ntfy-none.example", Topics: []string{"dingfy-none"}, Auth: Auth{Mode: "none"}}
}

// tokenHostSeed is one host authenticated with a fake bearer token.
func tokenHostSeed() Host {
	return Host{Server: "https://ntfy-token.example", Topics: []string{"dingfy-token"},
		Auth: Auth{Mode: "token", Token: "tk_fake_token"}}
}

// basicHostSeed is one host authenticated with a fake username and password.
func basicHostSeed() Host {
	return Host{Server: "https://ntfy-basic.example", Topics: []string{"dingfy-basic"},
		Auth: Auth{Mode: "basic", Username: "fake-user", Password: "fake-password"}}
}

// severalHostsSeed is one host of each auth mode, for surfaces that list
// every host. Each call builds fresh slices, so a test may mutate its copy.
func severalHostsSeed() Config {
	return Config{Hosts: []Host{noneHostSeed(), tokenHostSeed(), basicHostSeed()}}
}

// fakeNtfy is the in-process ntfy behind the harness's client: an
// nsgotest.NewHTTPTransport with a route for each server the test seeds,
// answering 200 with no message unless the test set an answer, and none for
// anything else, which the transport refuses. It records every request,
// refused ones too.
type fakeNtfy struct {
	routes  http.RoundTripper
	mu      sync.Mutex
	answers map[string]nsgotest.HTTPHandler
	seen    []fakeRequest
}

// fakeRequest is one request the fake ntfy saw.
type fakeRequest struct {
	url    string
	auth   string // its Authorization header
	routed bool   // false for one no route took, which the fake refused
}

// fakeRouted is the context key under which RoundTrip learns that a route
// took its request.
type fakeRouted struct{}

// answer has the fake answer server's requests with fn: a status, headers
// and a body, or an error, as from a host that cannot be reached; a nil fn
// answers 200 with no message. The routes are fixed as the app starts, so a
// server given an answer before then is routed even when the config has no
// host for it.
func (f *fakeNtfy) answer(server string, fn nsgotest.HTTPHandler) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers[strings.TrimRight(server, "/")] = fn
}

// route builds the fake's routes: one for each server of c and for each
// server given an answer.
func (f *fakeNtfy) route(c Config) {
	routes := map[string]nsgotest.HTTPHandler{}
	add := func(server string) {
		server = strings.TrimRight(server, "/")
		routes["GET "+server+"/*"] = f.serve(server)
	}
	for _, h := range c.Hosts {
		add(h.Server)
	}
	f.mu.Lock()
	for server := range f.answers {
		add(server)
	}
	f.mu.Unlock()
	f.routes = nsgotest.NewHTTPTransport(routes)
}

// serve takes server's requests: it records each, then answers with the
// test's answer for server, else 200 with no message.
func (f *fakeNtfy) serve(server string) nsgotest.HTTPHandler {
	return func(r *http.Request) (nsgotest.HTTPResponse, error) {
		if routed, ok := r.Context().Value(fakeRouted{}).(*bool); ok {
			*routed = true
		}
		f.mu.Lock()
		f.seen = append(f.seen, fakeRequest{url: r.URL.String(), auth: r.Header.Get("Authorization"), routed: true})
		answer := f.answers[server]
		f.mu.Unlock()
		if answer == nil {
			return nsgotest.HTTPResponse{}, nil
		}
		return answer(r)
	}
}

// RoundTrip hands r to the routes and records it as refused when none took it.
func (f *fakeNtfy) RoundTrip(r *http.Request) (*http.Response, error) {
	routed := false
	resp, err := f.routes.RoundTrip(r.WithContext(context.WithValue(r.Context(), fakeRouted{}, &routed)))
	if !routed {
		f.mu.Lock()
		f.seen = append(f.seen, fakeRequest{url: r.URL.String(), auth: r.Header.Get("Authorization")})
		f.mu.Unlock()
	}
	return resp, err
}

// requests returns the requests to server, oldest first.
func (f *fakeNtfy) requests(server string) []fakeRequest {
	prefix := strings.TrimRight(server, "/") + "/"
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []fakeRequest
	for _, r := range f.seen {
		if strings.HasPrefix(r.url, prefix) {
			out = append(out, r)
		}
	}
	return out
}

// refused returns the requests no route took, oldest first.
func (f *fakeNtfy) refused() []fakeRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []fakeRequest
	for _, r := range f.seen {
		if !r.routed {
			out = append(out, r)
		}
	}
	return out
}
