package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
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
	fake.clock = clock.ManualClock
	fake.gateAfter = h.deps.interval
	if fake.gateAfter <= 0 {
		fake.gateAfter = 30 * time.Second
	}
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

// waitCycles settles app, without moving its clock, until the streaming
// session has settled: every counted host baselined, its stream opened or
// its first attempt failed, and the observable state (count, retries,
// status, notifications, requests the fake saw, gate writes) unchanged
// across repeated settles, failing after 10 s of real time. The n of the
// poll era is kept in the signature so existing call sites still read as
// cycles; in the streaming era an Advance by the caller releases a gated
// legacy stream (see fakeNtfy.RoundTrip) and this waits for its delivery
// to land and go quiet.
func waitCycles(t testing.TB, app *nsgotest.App, m *model, n int64) {
	t.Helper()
	clock, ok := m.clock.(*harnessClock)
	if !ok {
		t.Fatalf("waitCycles needs the harness clock in deps, not %T", m.clock)
	}
	fake, _ := m.client.Transport.(*fakeNtfy)
	deadline := time.Now().Add(10 * time.Second)
	var prev cycleSnap
	stable := 0
	for {
		app.Settle()
		snap := cycleSnapshot(app, m, fake, clock)
		if cyclesSettled(m.cfg.GetUntracked(), fake) && fakeGateWrites(fake) == 0 {
			if snap == prev {
				stable++
				if stable >= 4 {
					app.Settle()
					return
				}
			} else {
				stable = 0
			}
		} else {
			stable = 0
		}
		prev = snap
		if time.Now().After(deadline) {
			t.Fatalf("streaming cycle %d did not settle within 10 s of real time; snapshot %+v, settled=%v", n, snap, cyclesSettled(m.cfg.GetUntracked(), fake))
		}
		time.Sleep(time.Millisecond)
	}
}

// cycleSnap is the observable state waitCycles watches for quiescence.
type cycleSnap struct {
	count, retries, notifs, seen int
	status                       string
	armed, gateWrites            int64
}

func cycleSnapshot(app *nsgotest.App, m *model, fake *fakeNtfy, clock *harnessClock) cycleSnap {
	snap := cycleSnap{
		count:   m.count.GetUntracked(),
		retries: m.retries.GetUntracked(),
		status:  m.status.GetUntracked(),
		armed:   clock.armed.Load(),
	}
	snap.notifs = len(app.Notifications)
	if fake != nil {
		snap.seen = fake.seenCount()
		snap.gateWrites = fake.gateWrites.Load()
	}
	return snap
}

func fakeGateWrites(fake *fakeNtfy) int64 {
	if fake == nil {
		return 0
	}
	return fake.gateWrites.Load()
}

// cyclesSettled reports whether every host with topics has baselined and
// either opened its stream or had a failed attempt (a poll that errored
// or answered an error status), so startDingfy returns exactly when the
// first attempts are in, as the first poll cycle once guaranteed.
func cyclesSettled(c Config, fake *fakeNtfy) bool {
	if fake == nil {
		return true
	}
	for _, h := range c.Hosts {
		if len(h.Topics) == 0 {
			continue
		}
		polled, openedOrFailed := false, false
		for _, r := range fake.requests(h.Server) {
			if strings.Contains(r.url, "poll=1") {
				polled = true
				if r.status < 0 || r.status >= 400 {
					openedOrFailed = true
				}
			} else if isStreamURL(r.url) {
				openedOrFailed = true
			}
		}
		if !polled || !openedOrFailed {
			return false
		}
	}
	return true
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
// refused ones too. Stream requests (no poll=1, since not "latest") are
// long-lived: a server with a registered stream (see stream) is fed line
// by line from a pipe the test writes; any other stream wraps the
// answer's static body in a pipe that releases it gateAfter (the harness
// interval) of manual-clock time after connecting and then holds open, so
// legacy answers keyed by since land one manual interval after the
// baseline, where a second poll once delivered them.
type fakeNtfy struct {
	routes     http.RoundTripper
	mu         sync.Mutex
	answers    map[string]nsgotest.HTTPHandler
	seen       []fakeRequest
	clock      *core.ManualClock
	gateAfter  time.Duration
	gateWrites atomic.Int64
	feeds      map[string]*fakeStream
}

// fakeRequest is one request the fake ntfy saw.
type fakeRequest struct {
	url    string
	auth   string // its Authorization header
	routed bool   // false for one no route took, which the fake refused
	status int    // answer status, 200 when unset; -1 when the answer errored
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
		idx := len(f.seen)
		f.seen = append(f.seen, fakeRequest{url: r.URL.String(), auth: r.Header.Get("Authorization"), routed: true})
		answer := f.answers[server]
		f.mu.Unlock()
		status := func(resp nsgotest.HTTPResponse, err error) {
			st := resp.Status
			switch {
			case err != nil:
				st = -1
			case st == 0:
				st = http.StatusOK
			}
			f.mu.Lock()
			f.seen[idx].status = st
			f.mu.Unlock()
		}
		if answer == nil {
			status(nsgotest.HTTPResponse{}, nil)
			return nsgotest.HTTPResponse{}, nil
		}
		resp, err := answer(r)
		status(resp, err)
		return resp, err
	}
}

// isStreamRequest reports whether r is a poller stream request, as opposed
// to a baseline poll (poll=1) or Check Login (since=latest).
func isStreamRequest(r *http.Request) bool {
	q := r.URL.Query()
	return q.Get("poll") == "" && q.Get("since") != "latest"
}

// isStreamURL is isStreamRequest for a recorded request URL.
func isStreamURL(raw string) bool {
	return !strings.Contains(raw, "poll=1") && !strings.Contains(raw, "since=latest")
}

// RoundTrip hands r to the routes and records it as refused when none took
// it. A stream to a server with a registered feed answers from that feed's
// pipe; any other 2xx stream's static body is gated (see fakeNtfy) and
// then held open until the request context ends.
func (f *fakeNtfy) RoundTrip(r *http.Request) (*http.Response, error) {
	if isStreamRequest(r) {
		if feed := f.feedFor(r.URL.String()); feed != nil {
			f.mu.Lock()
			f.seen = append(f.seen, fakeRequest{url: r.URL.String(), auth: r.Header.Get("Authorization"), routed: true, status: http.StatusOK})
			f.mu.Unlock()
			return &http.Response{
				StatusCode:    http.StatusOK,
				Status:        "200 OK",
				Header:        make(http.Header),
				Body:          feed.open(r),
				ContentLength: -1,
				Request:       r,
			}, nil
		}
	}
	routed := false
	resp, err := f.routes.RoundTrip(r.WithContext(context.WithValue(r.Context(), fakeRouted{}, &routed)))
	if !routed {
		f.mu.Lock()
		f.seen = append(f.seen, fakeRequest{url: r.URL.String(), auth: r.Header.Get("Authorization")})
		f.mu.Unlock()
		return resp, err
	}
	if err == nil && resp != nil && isStreamRequest(r) && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		body, rerr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if rerr == nil {
			resp.Body = f.gatedBody(r, body)
			resp.ContentLength = -1
		}
	}
	return resp, err
}

// gatedBody is a pipe that holds body back until gateAfter of manual-clock
// time has passed since connecting (or the request ends), writes it, then
// holds the stream open until the request context ends.
func (f *fakeNtfy) gatedBody(r *http.Request, body []byte) io.ReadCloser {
	pr, pw := io.Pipe()
	release := make(chan struct{})
	var once sync.Once
	rel := func() { once.Do(func() { close(release) }) }
	if f.clock != nil {
		f.clock.AfterFunc(f.gateAfter, rel)
	} else {
		rel()
	}
	go func() {
		select {
		case <-release:
		case <-r.Context().Done():
			pw.Close()
			return
		}
		if len(body) > 0 {
			f.gateWrites.Add(1)
			_, _ = pw.Write(body)
			f.gateWrites.Add(-1)
		}
		<-r.Context().Done()
		pw.Close()
	}()
	return pr
}

// seenCount returns every request the fake saw, routed or not.
func (f *fakeNtfy) seenCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.seen)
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

// fakeStream is one server's fed stream: the test registers it before the
// app starts, then writes NDJSON to each connection as the poller opens
// it and closes connections to end them (EOF), exactly as a server would.
// Connections are 1-based in the order the poller opened them.
type fakeStream struct {
	server  string
	mu      sync.Mutex
	writers []*io.PipeWriter
	urls    []string
}

// stream registers and returns server's fed stream, creating it on first
// use. Register before startDingfy (in a harness option) so the stream
// exists when the poller first connects.
func (f *fakeNtfy) stream(server string) *fakeStream {
	server = strings.TrimRight(server, "/")
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.feeds == nil {
		f.feeds = map[string]*fakeStream{}
	}
	if feed, ok := f.feeds[server]; ok {
		return feed
	}
	feed := &fakeStream{server: server}
	f.feeds[server] = feed
	return feed
}

func (f *fakeNtfy) feedFor(rawURL string) *fakeStream {
	f.mu.Lock()
	defer f.mu.Unlock()
	for server, feed := range f.feeds {
		if strings.HasPrefix(rawURL, server+"/") {
			return feed
		}
	}
	return nil
}

// open starts one connection's pipe and remembers its writer and URL.
func (s *fakeStream) open(r *http.Request) io.ReadCloser {
	pr, pw := io.Pipe()
	s.mu.Lock()
	s.writers = append(s.writers, pw)
	s.urls = append(s.urls, r.URL.String())
	s.mu.Unlock()
	return pr
}

// count returns how many connections the poller has opened.
func (s *fakeStream) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.writers)
}

// url returns the URL of connection conn (1-based).
func (s *fakeStream) url(conn int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if conn < 1 || conn > len(s.urls) {
		return ""
	}
	return s.urls[conn-1]
}

// waitConn waits until connection conn has been opened.
func (s *fakeStream) waitConn(t testing.TB, conn int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for s.count() < conn {
		if time.Now().After(deadline) {
			t.Fatalf("stream to %s: connection %d never opened (%d so far)", s.server, conn, s.count())
		}
		time.Sleep(time.Millisecond)
	}
}

func (s *fakeStream) writer(conn int) *io.PipeWriter {
	s.mu.Lock()
	defer s.mu.Unlock()
	if conn < 1 || conn > len(s.writers) {
		return nil
	}
	return s.writers[conn-1]
}

// write sends data down connection conn, failing the test if the poller
// does not read it within 5 s of real time.
func (s *fakeStream) write(t testing.TB, conn int, data []byte) {
	t.Helper()
	s.waitConn(t, conn)
	if err := s.tryWrite(conn, data, 5*time.Second); err != nil {
		t.Fatalf("stream to %s: writing %q to connection %d: %v", s.server, data, conn, err)
	}
}

// tryWrite sends data down connection conn, reporting an error instead of
// failing the test, so a test can prove a cancelled stream is dead.
func (s *fakeStream) tryWrite(conn int, data []byte, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for s.count() < conn {
		if time.Now().After(deadline) {
			return errors.New("stream write timed out waiting for connection")
		}
		time.Sleep(time.Millisecond)
	}
	pw := s.writer(conn)
	if pw == nil {
		return io.ErrClosedPipe
	}
	done := make(chan error, 1)
	go func() {
		_, err := pw.Write(data)
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(timeout):
		return errors.New("stream write timed out")
	}
}

// closeConn ends connection conn (EOF for the poller).
func (s *fakeStream) closeConn(t testing.TB, conn int) {
	t.Helper()
	s.waitConn(t, conn)
	if pw := s.writer(conn); pw != nil {
		_ = pw.Close()
	}
}
