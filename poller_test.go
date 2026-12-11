package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

// streamWaitFor settles app until cond holds, failing after 5 s of real
// time. It is the streaming seam's counterpart to waitCycles for states a
// fed stream reaches without any clock advance.
func streamWaitFor(t *testing.T, app *nsgotest.App, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		app.Settle()
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

// streamSince is the since query value of a recorded or fed stream URL.
func streamSince(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	return u.Query().Get("since")
}

// streamReqs returns the fake's stream requests to server (no poll=1).
func streamReqs(fake *fakeNtfy, server string) []fakeRequest {
	var out []fakeRequest
	for _, r := range fake.requests(server) {
		if isStreamURL(r.url) {
			out = append(out, r)
		}
	}
	return out
}

// TestPoller covers DING-1.AC-21: a stored host with no topics must not
// crash the poller or stop the other hosts streaming. In the streaming era
// the healthy host is baselined once (one poll=1 fetch) and then holds one
// stream open; advancing the clock adds no further requests.
func TestPoller(t *testing.T) {
	t.Run("DING-1.AC-21: Given stored config with host A without topics and host B with one, when Dingfy starts and the clock advances 60 s, then nothing panics, B is baselined once and streamed (never re-polled), A never, and the status reads Connected", func(t *testing.T) {
		empty := Host{Server: "https://empty.example", Topics: []string{}, Auth: Auth{Mode: "none"}}
		healthy := Host{Server: "https://ntfy.example", Topics: []string{"alerts"}, Auth: Auth{Mode: "none"}}
		app, m, fake := startDingfy(t, Config{Hosts: []Host{empty, healthy}})

		// startDingfy has baselined B and opened its stream.
		reqs := fake.requests(healthy.Server)
		if len(reqs) != 2 || !strings.Contains(reqs[0].url, "poll=1") || !isStreamURL(reqs[1].url) {
			t.Errorf("the host with a topic got %+v, want one baseline poll and one stream", reqs)
		}
		if got := len(fake.requests(empty.Server)); got != 0 {
			t.Errorf("the host with no topics was contacted %d times, want 0", got)
		}
		if got := m.status.GetUntracked(); got != "Connected" {
			t.Errorf("the status reads %q, want %q", got, "Connected")
		}

		app.Advance(60 * time.Second)
		waitCycles(t, app, m, 2)
		if got := len(fake.requests(healthy.Server)); got != 2 {
			t.Errorf("after 60 s on the clock the streaming host was contacted %d times, want still 2 (baseline + stream)", got)
		}
		if got := len(fake.requests(empty.Server)); got != 0 {
			t.Errorf("after 60 s the host with no topics was contacted %d times, want 0", got)
		}
		if got := m.status.GetUntracked(); got != "Connected" {
			t.Errorf("after 60 s the status reads %q, want %q", got, "Connected")
		}
	})

	t.Run("DING-1.AC-21: Given decodeConfig of a stored host with an empty topic list, then the host is kept with no topics", func(t *testing.T) {
		c, ok := decodeConfig(`{"hosts":[{"server":"https://empty.example","topics":[],"auth":{"mode":"none"}}]}`)
		if !ok {
			t.Fatal("decodeConfig rejected a stored host with an empty topic list, want it kept")
		}
		if len(c.Hosts) != 1 {
			t.Fatalf("decodeConfig kept %d hosts, want 1", len(c.Hosts))
		}
		if c.Hosts[0].Server != "https://empty.example" {
			t.Errorf("kept host's server = %q, want %q", c.Hosts[0].Server, "https://empty.example")
		}
		if len(c.Hosts[0].Topics) != 0 {
			t.Errorf("kept host has topics %v, want none", c.Hosts[0].Topics)
		}
	})
}

// TestStreaming covers the stream seam: baseline silence, live delivery,
// reconnect with since and replay dedupe, connect-status mapping, config
// change mid-stream, and the timeout-free stream client clone.
func TestStreaming(t *testing.T) {
	t.Run("DING-1.AC-2: Given a baseline fetch that returns one message, when the stream then delivers open and keepalive events and one message, then the baseline stays silent and the streamed message notifies once and counts once", func(t *testing.T) {
		server := "https://stream-base.example"
		host := Host{Server: server, Topics: []string{"alerts"}, Auth: Auth{Mode: "token", Token: "tk_fake_stream"}}
		var feed *fakeStream
		app, m, fake := startDingfy(t, Config{Hosts: []Host{host}}, func(h *harness) {
			feed = h.fake.stream(server)
			h.fake.answer(server, behSinceAnswer(map[string][]byte{
				"": behMessages("alerts", "base-1"),
			}))
		})
		feed.waitConn(t, 1)
		if got := streamSince(feed.url(1)); got != "base-1" {
			t.Errorf("the stream opened with since=%q, want the baseline cursor %q", got, "base-1")
		}
		if strings.Contains(feed.url(1), "poll=") {
			t.Errorf("the stream URL %q carries a poll parameter, want a plain stream", feed.url(1))
		}
		reqs := fake.requests(server)
		if len(reqs) != 2 || reqs[1].auth != "Bearer tk_fake_stream" {
			t.Errorf("the fake got %+v, want baseline then an authenticated stream", reqs)
		}
		if got := m.count.GetUntracked(); got != 0 {
			t.Fatalf("after the baseline the count is %d, want 0 (the baseline is silent)", got)
		}
		if got := len(app.Notifications); got != 0 {
			t.Fatalf("after the baseline %d notifications show, want 0", got)
		}

		feed.write(t, 1, []byte("{\"id\":\"o1\",\"event\":\"open\",\"topic\":\"alerts\"}\n{\"id\":\"k1\",\"event\":\"keepalive\"}\n"))
		feed.write(t, 1, behMessages("alerts", "live-1"))
		streamWaitFor(t, app, "the streamed message to count", func() bool {
			return m.count.GetUntracked() == 1
		})
		if got := len(app.Notifications); got != 1 {
			t.Fatalf("%d notifications show for one streamed message, want 1: %+v", got, app.Notifications)
		}
		if got, want := app.Notifications[0].ID, "dingfy-"+shaKey(server, "live-1"); got != want {
			t.Errorf("notification ID = %q, want %q", got, want)
		}
		if s := stateOf(stateKey(server, "alerts")); s.Count != 1 {
			t.Errorf("the topic state is %+v, want a count of 1", s)
		}
		if got := m.status.GetUntracked(); got != "Connected" {
			t.Errorf("the status reads %q, want %q", got, "Connected")
		}
	})

	t.Run("DING-1.AC-2: Given a stream that ends after one message, when the poller reconnects and the server replays that message followed by a new one, then the reconnect carries since=<last id> and the replay is not notified again", func(t *testing.T) {
		server := "https://stream-reconnect.example"
		host := Host{Server: server, Topics: []string{"alerts"}, Auth: Auth{Mode: "none"}}
		var feed *fakeStream
		app, m, fake := startDingfy(t, Config{Hosts: []Host{host}}, func(h *harness) {
			feed = h.fake.stream(server)
			h.fake.answer(server, behSinceAnswer(map[string][]byte{
				"": behMessages("alerts", "base-1"),
			}))
		})
		feed.waitConn(t, 1)
		feed.write(t, 1, behMessages("alerts", "live-1"))
		streamWaitFor(t, app, "the first streamed message to count", func() bool {
			return m.count.GetUntracked() == 1
		})

		feed.closeConn(t, 1)
		feed.waitConn(t, 2)
		if got := streamSince(feed.url(2)); got != "live-1" {
			t.Errorf("the reconnect opened with since=%q, want %q", got, "live-1")
		}
		if strs := streamReqs(fake, server); len(strs) != 2 {
			t.Fatalf("the fake saw %d stream connections, want 2: %+v", len(strs), strs)
		}

		feed.write(t, 2, behMessages("alerts", "live-1", "live-2"))
		streamWaitFor(t, app, "the new message after the replay to count", func() bool {
			return m.count.GetUntracked() == 2
		})
		ids := map[string]bool{}
		for _, n := range app.Notifications {
			ids[n.ID] = true
		}
		for _, id := range []string{"live-1", "live-2"} {
			if !ids["dingfy-"+shaKey(server, id)] {
				t.Errorf("no notification for %q; notifications are %+v", id, app.Notifications)
			}
		}
		if got := len(app.Notifications); got != 2 {
			t.Errorf("%d notifications show, want exactly 2 (the replay deduped): %+v", got, app.Notifications)
		}
	})

	t.Run("DING-1.AC-3: Given a host whose baseline answers but whose stream connect answers HTTP 401, when Dingfy starts and the clock advances 30 s, then the status reads Login failed, nothing notifies, and the connect is retried after the pause", func(t *testing.T) {
		server := "https://stream-401.example"
		host := Host{Server: server, Topics: []string{"alerts"}, Auth: Auth{Mode: "token", Token: "tk_fake_401"}}
		app, m, fake := startDingfy(t, Config{Hosts: []Host{host}}, func(h *harness) {
			h.fake.answer(server, func(r *http.Request) (nsgotest.HTTPResponse, error) {
				if strings.Contains(r.URL.RawQuery, "poll=1") {
					return nsgotest.HTTPResponse{Body: behMessages("alerts", "base-1")}, nil
				}
				return nsgotest.HTTPResponse{Status: http.StatusUnauthorized}, nil
			})
		})
		streamWaitFor(t, app, "Login failed with one retry", func() bool {
			return m.status.GetUntracked() == "Login failed — check Settings" && m.retries.GetUntracked() == 1
		})
		if got := len(app.Notifications); got != 0 {
			t.Errorf("%d notifications show, want 0", got)
		}
		if got := m.count.GetUntracked(); got != 0 {
			t.Errorf("the count is %d, want 0", got)
		}
		strs := streamReqs(fake, server)
		if len(strs) != 1 || streamSince(strs[0].url) != "base-1" {
			t.Fatalf("stream connects = %+v, want one with since=base-1", strs)
		}

		app.Advance(30 * time.Second)
		streamWaitFor(t, app, "the retried connect to fail again", func() bool {
			return m.retries.GetUntracked() == 2
		})
		if got := len(streamReqs(fake, server)); got != 2 {
			t.Errorf("after the 30 s pause %d stream connects happened, want 2", got)
		}
	})

	t.Run("DING-1.AC-2: Given a message counted on one host's stream, when the config changes to another host, then the old stream ends, counts and selection reset, the new host baselines silently, and its streamed message notifies", func(t *testing.T) {
		oldServer := "https://stream-old.example"
		newServer := "https://stream-new.example"
		oldHost := Host{Server: oldServer, Topics: []string{"alerts"}, Auth: Auth{Mode: "none"}}
		newHost := Host{Server: newServer, Topics: []string{"alerts"}, Auth: Auth{Mode: "none"}}
		var oldFeed, newFeed *fakeStream
		app, m, _ := startDingfy(t, Config{Hosts: []Host{oldHost}}, func(h *harness) {
			oldFeed = h.fake.stream(oldServer)
			newFeed = h.fake.stream(newServer)
			h.fake.answer(oldServer, behSinceAnswer(map[string][]byte{
				"": behMessages("alerts", "old-base"),
			}))
			h.fake.answer(newServer, behSinceAnswer(map[string][]byte{
				"": behMessages("alerts", "new-base"),
			}))
		})
		oldFeed.waitConn(t, 1)
		oldFeed.write(t, 1, behMessages("alerts", "old-live"))
		streamWaitFor(t, app, "the old host's message to count", func() bool {
			return m.count.GetUntracked() == 1
		})

		app.Post(func() { m.applyConfig(Config{Hosts: []Host{newHost}}) })
		streamWaitFor(t, app, "the new host's stream to open", func() bool {
			return newFeed.count() >= 1
		})
		if got := streamSince(newFeed.url(1)); got != "new-base" {
			t.Errorf("the new host's stream opened with since=%q, want its baseline cursor %q", got, "new-base")
		}
		streamWaitFor(t, app, "counts to reset for the new config", func() bool {
			return m.count.GetUntracked() == 0
		})
		if got, want := m.selected.GetUntracked(), stateKey(newServer, "alerts"); got != want {
			t.Errorf("the selection is %q, want the new host's first topic %q", got, want)
		}
		if s := stateOf(stateKey(oldServer, "alerts")); s != (TopicState{}) {
			t.Errorf("the old host's topic state is %+v, want it reset to zero", s)
		}
		if got := len(app.Notifications); got != 1 {
			t.Fatalf("%d notifications show after the change, want still 1 (the new baseline is silent)", got)
		}
		if err := oldFeed.tryWrite(1, behMessages("alerts", "zombie-1"), 2*time.Second); err == nil {
			t.Error("writing to the old stream succeeded after the config change, want the old stream dead")
		}

		newFeed.write(t, 1, behMessages("alerts", "new-live"))
		streamWaitFor(t, app, "the new host's streamed message to count", func() bool {
			return m.count.GetUntracked() == 1
		})
		if got, want := app.Notifications[len(app.Notifications)-1].ID, "dingfy-"+shaKey(newServer, "new-live"); got != want {
			t.Errorf("the last notification ID = %q, want %q", got, want)
		}
	})

	t.Run("DING-1.AC-3: Given the injected client with a 10 s timeout, then its stream clone has no timeout and keeps the transport, and the original is untouched", func(t *testing.T) {
		transport := &http.Transport{}
		redirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		orig := &http.Client{Timeout: 10 * time.Second, Transport: transport, CheckRedirect: redirect}
		clone := streamClientOf(orig)
		if clone == orig {
			t.Fatal("streamClientOf returned the original client, want a clone")
		}
		if clone.Timeout != 0 {
			t.Errorf("clone Timeout = %v, want none (a timeout would kill the stream)", clone.Timeout)
		}
		if clone.Transport != transport {
			t.Errorf("clone Transport = %v, want the injected transport preserved", clone.Transport)
		}
		if clone.CheckRedirect == nil {
			t.Error("clone CheckRedirect = nil, want the injected one preserved")
		}
		if orig.Timeout != 10*time.Second {
			t.Errorf("original Timeout = %v, want 10s untouched for polls and Check Login", orig.Timeout)
		}
	})
}
