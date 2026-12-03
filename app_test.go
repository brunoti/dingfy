package main

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestParseTopics(t *testing.T) {
	got := parseTopics(" alpha\n\nbeta\nalpha \n")
	want := []string{"alpha", "beta"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("parseTopics = %v, want %v", got, want)
	}
}

func TestAuthHeader(t *testing.T) {
	cases := []struct {
		auth Auth
		want string
	}{
		{Auth{Mode: "none"}, ""},
		{Auth{Mode: "token", Token: "tk_abc"}, "Bearer tk_abc"},
		{Auth{Mode: "basic", Username: "ben", Password: "pw"}, "Basic " + base64.StdEncoding.EncodeToString([]byte("ben:pw"))},
	}
	for _, c := range cases {
		if got := c.auth.header(); got != c.want {
			t.Fatalf("header(%s) = %q, want %q", c.auth.Mode, got, c.want)
		}
	}
}

func TestStateKeysSeparateHosts(t *testing.T) {
	resetStates(Config{Hosts: []Host{
		{Server: "https://a.example", Topics: []string{"alerts"}},
		{Server: "https://b.example", Topics: []string{"alerts"}},
	}})
	a, b := stateKey("https://a.example", "alerts"), stateKey("https://b.example", "alerts")
	recordMessage(a, "A", "one", "07:00:00")
	recordMessage(b, "B", "two", "07:00:01")
	if s := stateOf(a); s.Count != 1 || s.Title != "A" {
		t.Fatalf("host a state = %+v", s)
	}
	if s := stateOf(b); s.Count != 1 || s.Body != "two" {
		t.Fatalf("host b state = %+v", s)
	}
	if server, topic := splitKey(a); server != "https://a.example" || topic != "alerts" {
		t.Fatalf("splitKey = %q, %q", server, topic)
	}
}

func TestDecodeConfigMigratesOldFormats(t *testing.T) {
	cases := []struct{ raw, server, topic string }{
		{`{"hosts":[{"server":"https://x.example","topics":["t"],"auth":{"mode":"token","token":"tk"}}]}`, "https://x.example", "t"},
		{`{"server":"https://y.example","topics":["old"],"auth":{"mode":"none"}}`, "https://y.example", "old"},
	}
	for _, c := range cases {
		got, ok := decodeConfig(c.raw)
		if !ok || len(got.Hosts) != 1 {
			t.Fatalf("decodeConfig(%s) = %+v, %v", c.raw, got, ok)
		}
		if got.Hosts[0].Server != c.server || got.Hosts[0].Topics[0] != c.topic {
			t.Fatalf("migrated host = %+v, want %s/%s", got.Hosts[0], c.server, c.topic)
		}
	}
	if _, ok := decodeConfig(`{}`); ok {
		t.Fatal("empty config should not be accepted")
	}
}

func TestSameConfigHosts(t *testing.T) {
	a := Config{Hosts: []Host{
		{Server: "https://ntfy.sh", Topics: []string{"a", "b"}},
		{Server: "https://x.example", Topics: []string{"c"}},
	}}
	b := Config{Hosts: []Host{
		{Server: "https://ntfy.sh", Topics: []string{"a", "b"}},
		{Server: "https://x.example", Topics: []string{"c"}},
	}}
	if !sameConfig(a, b) {
		t.Fatal("identical configs should compare equal")
	}
	b.Hosts[1].Auth = Auth{Mode: "token", Token: "tk_x"}
	if sameConfig(a, b) {
		t.Fatal("per-host auth change should be detected")
	}
	b.Hosts[1].Auth = Auth{}
	b.Hosts[1].Topics = []string{"d"}
	if sameConfig(a, b) {
		t.Fatal("per-host topic change should be detected")
	}
	b.Hosts = b.Hosts[:1]
	if sameConfig(a, b) {
		t.Fatal("added or removed host should be detected")
	}
}

func TestFetchOnceMultipleTopicsWithToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Path; got != "/alpha,beta/json" {
			t.Errorf("path = %q, want /alpha,beta/json", got)
		}
		if got := r.URL.Query().Get("since"); got != "last-1" {
			t.Errorf("since = %q, want last-1", got)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer tk_test" {
			t.Errorf("Authorization = %q, want Bearer tk_test", got)
		}
		fmt.Fprintln(w, `{"id":"m1","event":"message","topic":"alpha","title":"A","message":"one"}`)
		fmt.Fprintln(w, `{"id":"m2","event":"message","topic":"beta","title":"B","message":"two"}`)
	}))
	defer server.Close()

	h := Host{
		Server: server.URL,
		Topics: []string{"alpha", "beta"},
		Auth:   Auth{Mode: "token", Token: "tk_test"},
	}
	res := fetchOnce(server.Client(), h, "last-1")
	if res.err != nil || res.status != 200 {
		t.Fatalf("fetchOnce error=%v status=%d", res.err, res.status)
	}
	if len(res.messages) != 2 {
		t.Fatalf("got %d messages, want 2", len(res.messages))
	}
	resetStates(Config{Hosts: []Host{h}})
	recordMessage(stateKey(h.Server, "alpha"), "A", "one", "07:00:00")
	recordMessage(stateKey(h.Server, "beta"), "B", "two", "07:00:01")
	if s := stateOf(stateKey(h.Server, "alpha")); s.Count != 1 || s.Title != "A" {
		t.Fatalf("alpha state = %+v", s)
	}
	if s := stateOf(stateKey(h.Server, "beta")); s.Count != 1 || s.Body != "two" {
		t.Fatalf("beta state = %+v", s)
	}
}

func TestFetchOnceMultipleHostsUseOwnAuth(t *testing.T) {
	seen := map[string]string{}
	newHost := func(name, wantAuth string) (*httptest.Server, Host) {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen[name] = r.Header.Get("Authorization")
			if r.URL.Path != "/alerts/json" {
				t.Errorf("%s path = %q", name, r.URL.Path)
			}
			fmt.Fprintln(w, `{"id":"m1","event":"message","topic":"alerts","title":"T","message":"body"}`)
		}))
		return s, Host{Server: s.URL, Topics: []string{"alerts"}, Auth: Auth{Mode: "token", Token: wantAuth}}
	}
	s1, h1 := newHost("one", "tk_one")
	s2, h2 := newHost("two", "tk_two")
	defer s1.Close()
	defer s2.Close()

	for _, h := range []Host{h1, h2} {
		if res := fetchOnce((&http.Client{}), h, "latest"); res.err != nil || res.status != 200 {
			t.Fatalf("fetchOnce(%s) = %+v", h.Server, res)
		}
	}
	if seen["one"] != "Bearer tk_one" || seen["two"] != "Bearer tk_two" {
		t.Fatalf("credentials leaked across hosts: %+v", seen)
	}
}

func TestFetchOnceRejectsBadLoginAndHonoursRetryAfter(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer bad" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()

	h := Host{Server: server.URL, Topics: []string{"t"}, Auth: Auth{Mode: "token", Token: "bad"}}
	if res := fetchOnce(server.Client(), h, ""); res.status != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", res.status)
	}
	h.Auth = Auth{Mode: "none"}
	res := fetchOnce(server.Client(), h, "")
	if res.status != http.StatusTooManyRequests || res.retryAfter != 7*time.Second {
		t.Fatalf("429 result = %+v", res)
	}
}

func TestCursorsAndFirstKey(t *testing.T) {
	c := Config{Hosts: []Host{
		{Server: "https://a.example", Topics: []string{"x"}},
		{Server: "https://b.example", Topics: []string{"y"}},
	}}
	if key := firstKey(c); key != "https://a.example|x" {
		t.Fatalf("firstKey = %q", key)
	}
	cursors := newCursors(c)
	if len(cursors) != 2 || !cursors[firstKey(c)].first {
		t.Fatalf("cursors = %+v", cursors)
	}
	if got := shortHost("https://a.example/path"); got != "a.example" {
		t.Fatalf("shortHost = %q", got)
	}
}
