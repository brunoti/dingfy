package main

import (
	"fmt"
	"testing"
	"time"
)

func notifyMsg(topic, id, title, message string) []byte {
	return []byte(fmt.Sprintf("{\"id\":%q,\"event\":\"message\",\"topic\":%q,\"title\":%q,\"message\":%q}\n", id, topic, title, message))
}

func deliver(t *testing.T, cfg Config, replies map[string]map[string][]byte) []struct{ ID, Title, Body string } {
	t.Helper()
	app, m, _ := startDingfy(t, cfg, func(h *harness) {
		for server, r := range replies {
			h.fake.answer(server, behSinceAnswer(r))
		}
	})
	app.Advance(30 * time.Second)
	waitCycles(t, app, m, 2)
	var out []struct{ ID, Title, Body string }
	for _, n := range app.Notifications {
		out = append(out, struct{ ID, Title, Body string }{n.ID, n.Title, n.Body})
	}
	return out
}

func TestNotify(t *testing.T) {
	t.Run("DING-1.AC-20: Given a message titled Disk full on topic alerts, then its notification has the title Disk full and the message text as its body", func(t *testing.T) {
		server := "https://a.example"
		cfg := Config{Hosts: []Host{{Server: server, Topics: []string{"alerts"}, Auth: Auth{Mode: "none"}}}}
		got := deliver(t, cfg, map[string]map[string][]byte{server: {
			"":       notifyMsg("alerts", "base-0", "", "base"),
			"base-0": notifyMsg("alerts", "new-1", "Disk full", "disk is full"),
		}})
		if len(got) != 1 {
			t.Fatalf("%d notifications, want 1: %+v", len(got), got)
		}
		if got[0].Title != "Disk full" {
			t.Errorf("title %q, want %q", got[0].Title, "Disk full")
		}
		if got[0].Body != "disk is full" {
			t.Errorf("body %q, want %q", got[0].Body, "disk is full")
		}
	})
	t.Run("DING-1.AC-20: Given an untitled message on topic alerts with one host, then the notification title is alerts, never 'alerts: alerts'", func(t *testing.T) {
		server := "https://a.example"
		cfg := Config{Hosts: []Host{{Server: server, Topics: []string{"alerts"}, Auth: Auth{Mode: "none"}}}}
		got := deliver(t, cfg, map[string]map[string][]byte{server: {
			"":       notifyMsg("alerts", "base-0", "", "base"),
			"base-0": notifyMsg("alerts", "new-1", "", "hello"),
		}})
		if len(got) != 1 {
			t.Fatalf("%d notifications, want 1: %+v", len(got), got)
		}
		if got[0].Title != "alerts" {
			t.Errorf("title %q, want %q (never 'alerts: alerts')", got[0].Title, "alerts")
		}
		if got[0].Body != "hello" {
			t.Errorf("body %q, want %q", got[0].Body, "hello")
		}
	})
	t.Run("DING-1.AC-20: Given an untitled message with two hosts, then the notification title is 'a.example · alerts'", func(t *testing.T) {
		server := "https://a.example"
		other := "https://b.example"
		cfg := Config{Hosts: []Host{
			{Server: server, Topics: []string{"alerts"}, Auth: Auth{Mode: "none"}},
			{Server: other, Topics: []string{"other-topic"}, Auth: Auth{Mode: "none"}},
		}}
		got := deliver(t, cfg, map[string]map[string][]byte{
			server: {
				"":       notifyMsg("alerts", "base-0", "", "base"),
				"base-0": notifyMsg("alerts", "new-1", "", "hello"),
			},
			other: {"": []byte("")},
		})
		if len(got) != 1 {
			t.Fatalf("%d notifications, want 1: %+v", len(got), got)
		}
		if got[0].Title != "a.example · alerts" {
			t.Errorf("title %q, want %q", got[0].Title, "a.example · alerts")
		}
	})
	t.Run("DING-1.AC-20: Given any message, then the notification ID stays dingfy- followed by shaKey(server, message id)", func(t *testing.T) {
		server := "https://a.example"
		cfg := Config{Hosts: []Host{{Server: server, Topics: []string{"alerts"}, Auth: Auth{Mode: "none"}}}}
		got := deliver(t, cfg, map[string]map[string][]byte{server: {
			"":       notifyMsg("alerts", "base-0", "", "base"),
			"base-0": notifyMsg("alerts", "new-1", "Disk full", "disk is full"),
		}})
		if len(got) != 1 {
			t.Fatalf("%d notifications, want 1: %+v", len(got), got)
		}
		want := "dingfy-" + shaKey(server, "new-1")
		if got[0].ID != want {
			t.Errorf("ID %q, want %q", got[0].ID, want)
		}
	})
}
