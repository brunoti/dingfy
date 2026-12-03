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

func TestSameConfig(t *testing.T) {
	a := Config{Server: "https://ntfy.sh", Topics: []string{"a", "b"}}
	b := Config{Server: "https://ntfy.sh", Topics: []string{"a", "b"}}
	if !sameConfig(a, b) {
		t.Fatal("identical configs should compare equal")
	}
	b.Topics = []string{"a", "c"}
	if sameConfig(a, b) {
		t.Fatal("topic change should be detected")
	}
	b.Topics = []string{"a", "b"}
	b.Auth = Auth{Mode: "token", Token: "tk_x"}
	if sameConfig(a, b) {
		t.Fatal("auth change should be detected")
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

	c := Config{
		Server: server.URL,
		Topics: []string{"alpha", "beta"},
		Auth:   Auth{Mode: "token", Token: "tk_test"},
	}
	res := fetchOnce(server.Client(), c, "last-1")
	if res.err != nil || res.status != 200 {
		t.Fatalf("fetchOnce error=%v status=%d", res.err, res.status)
	}
	if len(res.messages) != 2 {
		t.Fatalf("got %d messages, want 2", len(res.messages))
	}
	resetStates(c.Topics)
	recordMessage("alpha", "A", "one", "07:00:00")
	recordMessage("beta", "B", "two", "07:00:01")
	if s := stateOf("alpha"); s.Count != 1 || s.Title != "A" {
		t.Fatalf("alpha state = %+v", s)
	}
	if s := stateOf("beta"); s.Count != 1 || s.Body != "two" {
		t.Fatalf("beta state = %+v", s)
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

	base := Config{Server: server.URL, Topics: []string{"t"}, Auth: Auth{Mode: "token", Token: "bad"}}
	if res := fetchOnce(server.Client(), base, ""); res.status != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", res.status)
	}
	base.Auth = Auth{Mode: "none"}
	res := fetchOnce(server.Client(), base, "")
	if res.status != http.StatusTooManyRequests || res.retryAfter != 7*time.Second {
		t.Fatalf("429 result = %+v", res)
	}
}
