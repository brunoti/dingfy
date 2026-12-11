package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestBehaviour covers DING-1.AC-2: the behaviours the audit marks untested —
// the original server/topic storage migration, a Retry-After pause of only
// the host that got HTTP 429, the reset on a config change, no notification
// for a host's first fetch, credentials only in masked fields, and exactly
// one notification per new message with its dingfy-<shaKey> ID.
func TestBehaviour(t *testing.T) {
	t.Run("DING-1.AC-2: Given storage holding only the original server and topic keys, when Dingfy starts, then its config has one host with that server and that topic", func(t *testing.T) {
		server, topic := "https://beh-legacy.example", "beh-legacy"
		// The config handed to startDingfy only routes the fake: the storage
		// option replaces it, so no "config" key is stored.
		host := Host{Server: server, Topics: []string{topic}, Auth: Auth{Mode: "none"}}
		_, m, fake := startDingfy(t, Config{Hosts: []Host{host}}, func(h *harness) {
			h.storage = map[string]string{"server": server, "topic": topic}
		})
		cfg := m.cfg.GetUntracked()
		if len(cfg.Hosts) != 1 {
			t.Fatalf("migrated config has %d hosts, want 1: %+v", len(cfg.Hosts), cfg.Hosts)
		}
		if cfg.Hosts[0].Server != server {
			t.Errorf("migrated host's server = %q, want the stored %q", cfg.Hosts[0].Server, server)
		}
		if len(cfg.Hosts[0].Topics) != 1 || cfg.Hosts[0].Topics[0] != topic {
			t.Errorf("migrated host's topics = %v, want [%q]", cfg.Hosts[0].Topics, topic)
		}
		reqs := fake.requests(server)
		if len(reqs) == 0 {
			t.Fatalf("the migrated host was never polled at %s", server)
		}
		if got := reqs[0].url; !strings.Contains(got, "/"+topic+"/json") {
			t.Errorf("first poll went to %q, want the migrated topic %q", got, topic)
		}
	})

	// Streaming seam: B baselines once and holds its stream (2 requests
	// total, unchanged however far the clock goes); A is answered 429 at
	// its baseline and only contacted again once 90 s have passed.
	t.Run("DING-1.AC-2: Given hosts A and B where A answers HTTP 429 with Retry-After 90, when the clock advances 30 s three times, then B's stream stays open untouched and A is contacted again only once 90 s have passed", func(t *testing.T) {
		a := Host{Server: "https://beh-a429.example", Topics: []string{"beh-a"}, Auth: Auth{Mode: "none"}}
		b := Host{Server: "https://beh-b.example", Topics: []string{"beh-b"}, Auth: Auth{Mode: "none"}}
		app, m, fake := startDingfy(t, Config{Hosts: []Host{a, b}}, func(h *harness) {
			h.fake.answer(a.Server, func(*http.Request) (nsgotest.HTTPResponse, error) {
				return nsgotest.HTTPResponse{
					Status: http.StatusTooManyRequests,
					Header: http.Header{"Retry-After": []string{"90"}},
				}, nil
			})
		})
		streamWaitFor(t, app, "Partial while A is paused", func() bool {
			return m.status.GetUntracked() == "Partial — some hosts retrying"
		})
		wantA := []int{1, 1, 1, 2} // A is contacted again only at 90 s.
		for step := 0; step <= 3; step++ {
			if step > 0 {
				app.Advance(30 * time.Second)
				waitCycles(t, app, m, int64(step+1))
			}
			at := app.Clock.Now().Sub(harnessEpoch)
			if got := len(fake.requests(a.Server)); got != wantA[step] {
				t.Errorf("%v on the clock: host A was contacted %d times, want %d", at, got, wantA[step])
			}
			if got := len(fake.requests(b.Server)); got != 2 {
				t.Errorf("%v on the clock: host B was contacted %d times, want 2 (one baseline, one stream held open)", at, got)
			}
		}
	})

	// Streaming seam: the reset is observable as soon as the new config
	// baselines (its first fetch, since= empty, stays silent); the
	// following stream is a new session whose messages notify again.
	t.Run("DING-1.AC-2: Given counts, cursors and a selection after a streamed message, when the config changes, then counts are 0, the selection is the first topic of the first host and the next fetch is a first fetch (since= empty) whose messages are not notified, while the stream after it notifies as a new session", func(t *testing.T) {
		server := "https://beh-reset.example"
		host := Host{Server: server, Topics: []string{"beh-one", "beh-two"}, Auth: Auth{Mode: "none"}}
		keyOne, keyTwo := stateKey(server, "beh-one"), stateKey(server, "beh-two")
		app, m, fake := startDingfy(t, Config{Hosts: []Host{host}}, func(h *harness) {
			h.fake.answer(server, behSinceAnswer(map[string][]byte{
				"":      behMessages("beh-one", "old-1", "old-2"),
				"old-2": behMessages("beh-one", "new-1"),
			}))
		})
		// The gated stream (since=old-2) delivered one notified message.
		app.Advance(30 * time.Second)
		waitCycles(t, app, m, 2)
		if got := m.count.GetUntracked(); got != 1 {
			t.Fatalf("after the streamed message the count is %d, want 1", got)
		}
		if s := stateOf(keyOne); s.Count != 1 {
			t.Fatalf("after the streamed message the topic state is %+v, want a count of 1", s)
		}
		if got := len(app.Notifications); got != 1 {
			t.Fatalf("after the streamed message %d notifications show, want 1", got)
		}
		app.Post(func() { m.selected.Set(keyTwo) })
		app.Settle()
		if got := m.selected.GetUntracked(); got != keyTwo {
			t.Fatalf("the selection before the change is %q, want %q", got, keyTwo)
		}

		changed := host
		changed.Auth = Auth{Mode: "token", Token: "tk_fake_reset"}
		app.Post(func() { m.applyConfig(Config{Hosts: []Host{changed}}) })
		// The new generation baselines at once; wait for its poll=1
		// request (the third overall) before asserting the reset, while
		// its stream is still gated.
		streamWaitFor(t, app, "the new config's baseline fetch", func() bool {
			return len(fake.requests(server)) >= 3
		})
		app.Settle()

		if got, want := m.selected.GetUntracked(), keyOne; got != want {
			t.Errorf("after the config change the selection is %q, want the first topic %q", got, want)
		}
		if got := m.count.GetUntracked(); got != 0 {
			t.Errorf("after the config change the count is %d, want 0", got)
		}
		for _, key := range []string{keyOne, keyTwo} {
			if s := stateOf(key); s != (TopicState{}) {
				t.Errorf("after the config change the topic state of %q is %+v, want it reset to zero", key, s)
			}
		}
		reqs := fake.requests(server)
		if len(reqs) < 3 {
			t.Fatalf("the fake got %d requests, want at least 3 (baseline, stream, new baseline): %+v", len(reqs), reqs)
		}
		if got, want := reqs[2].auth, "Bearer tk_fake_reset"; got != want {
			t.Errorf("the fetch after the config change carried Authorization %q, want the changed config's %q", got, want)
		}
		if got := behSince(reqs[2]); got != "" {
			t.Errorf("the fetch after the config change sent since=%q, want a first fetch (since= empty)", got)
		}
		if !strings.Contains(reqs[2].url, "poll=1") {
			t.Errorf("the fetch after the config change went to %q, want the baseline poll (poll=1)", reqs[2].url)
		}
		if got := len(app.Notifications); got != 1 {
			t.Errorf("after the new baseline %d notifications show, want still 1: the first fetch's messages are not notified", got)
		}

		// The new session's stream (since=old-2 again, re-baselined) is
		// gated one interval; releasing it notifies new-1 afresh.
		app.Advance(30 * time.Second)
		waitCycles(t, app, m, 3)
		reqs = fake.requests(server)
		if len(reqs) != 4 {
			t.Fatalf("the fake got %d requests, want 4 (baseline, stream, baseline, stream): %+v", len(reqs), reqs)
		}
		if got := behSince(reqs[3]); got != "old-2" {
			t.Errorf("the new session's stream opened with since=%q, want the re-baselined cursor %q", got, "old-2")
		}
		if got := m.count.GetUntracked(); got != 1 {
			t.Errorf("after the new session's streamed message the count is %d, want 1", got)
		}
		if got := len(app.Notifications); got != 1 {
			t.Errorf("after the new session's streamed message %d notifications show, want 1: new-1 carries the same dingfy ID as before, so it replaces that entry", got)
		} else if got, want := app.Notifications[0].ID, "dingfy-"+shaKey(server, "new-1"); got != want {
			t.Errorf("the notification ID = %q, want the re-notified new-1's %q", got, want)
		}
	})

	t.Run("DING-1.AC-2: Given a host whose first fetch returns two messages, then no notification shows and its count stays 0", func(t *testing.T) {
		server := "https://beh-first.example"
		host := Host{Server: server, Topics: []string{"beh-first"}, Auth: Auth{Mode: "none"}}
		app, m, fake := startDingfy(t, Config{Hosts: []Host{host}}, func(h *harness) {
			h.fake.answer(server, behSinceAnswer(map[string][]byte{
				"": behMessages("beh-first", "first-1", "first-2"),
			}))
		})
		// Cycle 1 was the first fetch; cycle 2 (since=first-2) brings nothing,
		// so the count must stay where the first fetch left it.
		for cycle := 1; cycle <= 2; cycle++ {
			if cycle > 1 {
				app.Advance(30 * time.Second)
				waitCycles(t, app, m, int64(cycle))
			}
			if got := len(app.Notifications); got != 0 {
				t.Errorf("cycle %d: %d notifications show for the first fetch, want 0: %+v", cycle, got, app.Notifications)
			}
			if got := m.count.GetUntracked(); got != 0 {
				t.Errorf("cycle %d: the count is %d, want 0", cycle, got)
			}
			if s := stateOf(stateKey(server, "beh-first")); s.Count != 0 {
				t.Errorf("cycle %d: the topic count is %d, want 0", cycle, s.Count)
			}
		}
		if reqs := fake.requests(server); len(reqs) != 2 || behSince(reqs[0]) != "" || behSince(reqs[1]) != "first-2" {
			t.Errorf("the fake got %+v, want a first fetch (since= empty) and then since=first-2", reqs)
		}
	})

	// Settings shows each host in turn, first in its config, so the test
	// holds whether Settings lists every host or only the selected one.
	t.Run("DING-1.AC-2: Given a token host and a basic host with fake secrets, when Settings shows each, then the token and the password sit only in masked fields and no text view shows them", func(t *testing.T) {
		tokenHost, basicHost := tokenHostSeed(), basicHostSeed()
		secrets := []string{tokenHost.Auth.Token, basicHost.Auth.Password}
		for _, shown := range []struct {
			field, secret string
			hosts         []Host
		}{
			{"id:host-token", tokenHost.Auth.Token, []Host{tokenHost, basicHost}},
			{"id:host-password", basicHost.Auth.Password, []Host{basicHost, tokenHost}},
		} {
			app, m, _ := startDingfy(t, Config{Hosts: shown.hosts})
			app.Post(func() { openSettings(m.app, m) })
			app.Settle()
			settings := settingsOf(app)

			if v := settings.Find(shown.field); v.Kind != nsgotest.KindInput || !v.Input.Masked || v.Text != shown.secret {
				t.Errorf("%s is a %v view, masked=%v, holding %q; want a masked input holding the fake secret", shown.field, v.Kind, v.Input.Masked, v.Text)
			}
			for _, secret := range secrets {
				// Every view reading the secret, as text or as its
				// accessibility value, is a masked input.
				for _, v := range append(settings.Query("text:"+secret), settings.Query("value:"+secret)...) {
					if v.Kind != nsgotest.KindInput || !v.Input.Masked {
						t.Errorf("with %s shown, a %v view (id %q, masked=%v) reads the fake secret %q", shown.field, v.Kind, v.Props.TestID, v.Input.Masked, secret)
					}
				}
				for _, text := range settings.Texts() {
					if strings.Contains(text, secret) {
						t.Errorf("with %s shown, a text view shows the fake secret %q: %q", shown.field, secret, text)
					}
				}
			}
		}
	})

	t.Run("DING-1.AC-2: Given two new messages after the first fetch, then exactly two notifications show, with IDs dingfy- followed by shaKey(server, message id)", func(t *testing.T) {
		server := "https://beh-notify.example"
		host := Host{Server: server, Topics: []string{"beh-notify"}, Auth: Auth{Mode: "none"}}
		app, m, _ := startDingfy(t, Config{Hosts: []Host{host}}, func(h *harness) {
			h.fake.answer(server, behSinceAnswer(map[string][]byte{
				"":       behMessages("beh-notify", "base-0"),
				"base-0": behMessages("beh-notify", "new-1", "new-2"),
			}))
		})
		app.Advance(30 * time.Second)
		waitCycles(t, app, m, 2)

		wantIDs := map[string]bool{}
		for _, id := range []string{"new-1", "new-2"} {
			wantIDs["dingfy-"+shaKey(server, id)] = true
		}
		if got := len(app.Notifications); got != 2 {
			t.Errorf("%d notifications show, want exactly 2: %+v", got, app.Notifications)
		}
		for _, n := range app.Notifications {
			if !wantIDs[n.ID] {
				t.Errorf("notification ID %q, want dingfy- followed by shaKey(server, message id) for new-1 or new-2", n.ID)
			}
			delete(wantIDs, n.ID)
		}
		for id := range wantIDs {
			t.Errorf("no notification has the wanted ID %q", id)
		}
		// nsgotest keeps one notification per ID, the last shown replacing
		// the one before, so a message notified twice is seen through what
		// travels with each notification: one count per new message here,
		// and after the person dismisses both, nothing shows again on the
		// next cycle, which brings no new message.
		if got := m.count.GetUntracked(); got != 2 {
			t.Errorf("the count is %d, want 2: exactly one notification (and count) per new message", got)
		}
		if s := stateOf(stateKey(server, "beh-notify")); s.Count != 2 {
			t.Errorf("the topic count is %d, want 2", s.Count)
		}
		app.Notifications = nil
		app.Advance(30 * time.Second)
		waitCycles(t, app, m, 3)
		if got := len(app.Notifications); got != 0 {
			t.Errorf("after both were dismissed, %d notifications show again on a cycle with no new message, want 0: %+v", got, app.Notifications)
		}
		if got := m.count.GetUntracked(); got != 2 {
			t.Errorf("after a cycle with no new message the count is %d, want still 2", got)
		}
	})
}

// behMessages builds one ntfy JSON line per id on topic.
func behMessages(topic string, ids ...string) []byte {
	var b strings.Builder
	for _, id := range ids {
		fmt.Fprintf(&b, "{\"id\":%q,\"event\":\"message\",\"topic\":%q,\"title\":\"T-%s\",\"message\":\"body-%s\"}\n", id, topic, id, id)
	}
	return []byte(b.String())
}

// behSinceAnswer answers each request with the body keyed by its since
// query value, empty for a since no key names.
func behSinceAnswer(replies map[string][]byte) nsgotest.HTTPHandler {
	return func(r *http.Request) (nsgotest.HTTPResponse, error) {
		return nsgotest.HTTPResponse{Body: replies[r.URL.Query().Get("since")]}, nil
	}
}

// behSince is the since the fake recorded for one request.
func behSince(req fakeRequest) string {
	u, err := url.Parse(req.url)
	if err != nil {
		return req.url
	}
	return u.Query().Get("since")
}
