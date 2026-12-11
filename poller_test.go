package main

import (
	"testing"
	"time"
)

// TestPoller covers DING-1.AC-21: a stored host with no topics must not
// crash the poller or stop the other hosts polling.
func TestPoller(t *testing.T) {
	t.Run("DING-1.AC-21: Given stored config with host A without topics and host B with one, when Dingfy starts and the clock advances 60 s, then nothing panics, B is polled on every cycle, A never, and the status reads Connected", func(t *testing.T) {
		empty := Host{Server: "https://empty.example", Topics: []string{}, Auth: Auth{Mode: "none"}}
		healthy := Host{Server: "https://ntfy.example", Topics: []string{"alerts"}, Auth: Auth{Mode: "none"}}
		app, m, fake := startDingfy(t, Config{Hosts: []Host{empty, healthy}})

		// startDingfy has ended the first cycle, at 0 s on the clock.
		for cycle := int64(2); cycle <= 3; cycle++ {
			app.Advance(30 * time.Second)
			waitCycles(t, app, m, cycle)
			if got := len(fake.requests(healthy.Server)); got != int(cycle) {
				t.Errorf("after %d cycles the host with a topic was polled %d times, want %d, once a cycle", cycle, got, cycle)
			}
			if got := len(fake.requests(empty.Server)); got != 0 {
				t.Errorf("after %d cycles the host with no topics was polled %d times, want 0", cycle, got)
			}
			if got := m.status.GetUntracked(); got != "Connected" {
				t.Errorf("after %d cycles the status reads %q, want %q", cycle, got, "Connected")
			}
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
