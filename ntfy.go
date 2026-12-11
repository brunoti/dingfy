package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type fetchResult struct {
	messages   []ntfyMessage
	status     int
	retryAfter time.Duration
	err        error
}

// fetchOnce polls one host for all of its topics in a single request.
func fetchOnce(client *http.Client, h Host, lastID string) fetchResult {
	joined := strings.Join(h.Topics, ",")
	url := fmt.Sprintf("%s/%s/json?poll=1&since=%s", strings.TrimRight(h.Server, "/"), joined, lastID)
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return fetchResult{err: err}
	}
	if header := h.Auth.header(); header != "" {
		req.Header.Set("Authorization", header)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fetchResult{err: err}
	}
	defer resp.Body.Close()
	r := fetchResult{status: resp.StatusCode, retryAfter: parseRetryAfter(resp.Header)}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return r
	}
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		var m ntfyMessage
		if err := json.Unmarshal(scanner.Bytes(), &m); err != nil || m.Event != "message" {
			continue
		}
		r.messages = append(r.messages, m)
	}
	r.err = scanner.Err()
	return r
}

// parseRetryAfter reads a Retry-After header in seconds, 0 when absent or
// unparsable.
func parseRetryAfter(h http.Header) time.Duration {
	if s := h.Get("Retry-After"); s != "" {
		if secs, e := strconv.Atoi(s); e == nil && secs > 0 {
			return time.Duration(secs) * time.Second
		}
	}
	return 0
}

// streamClientOf clones client for long-lived streams: the clone keeps
// Transport, Jar and CheckRedirect but drops Timeout, which would kill a
// stream seconds after it opened. One-shot polls and Check Login keep the
// original client with its timeout.
func streamClientOf(client *http.Client) *http.Client {
	if client == nil {
		return nil
	}
	clone := *client
	clone.Timeout = 0
	return &clone
}

// openStream opens one host's long-lived JSON stream: every topic in one
// connection, no poll=1, resuming after lastID. On a 2xx it returns the
// open response for the caller to drain and close; on any other status it
// has already closed the body and returns the status (and Retry-After) in
// the result, with a nil response.
func openStream(ctx context.Context, client *http.Client, h Host, lastID string) (*http.Response, fetchResult) {
	joined := strings.Join(h.Topics, ",")
	url := fmt.Sprintf("%s/%s/json?since=%s", strings.TrimRight(h.Server, "/"), joined, lastID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fetchResult{err: err}
	}
	if header := h.Auth.header(); header != "" {
		req.Header.Set("Authorization", header)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fetchResult{err: err}
	}
	r := fetchResult{status: resp.StatusCode, retryAfter: parseRetryAfter(resp.Header)}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		return nil, r
	}
	return resp, r
}

type cursor struct {
	lastID    string
	first     bool
	skipUntil time.Time
	// seen holds every message ID this host's session has taken, baseline
	// included, so a replay after a reconnect is not notified twice.
	seen map[string]bool
	// streamed is true while the host's stream is open.
	streamed bool
}

func newCursors(c Config) map[string]*cursor {
	out := make(map[string]*cursor, len(c.Hosts))
	for _, h := range c.Hosts {
		if len(h.Topics) > 0 {
			out[stateKey(h.Server, h.Topics[0])] = &cursor{first: true, seen: map[string]bool{}}
		}
	}
	return out
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

// shaKey keeps long or unusual server names out of notification IDs.
func shaKey(parts ...string) string {
	sum := uint32(2166136261)
	for _, p := range parts {
		for _, b := range []byte(p + "|") {
			sum ^= uint32(b)
			sum *= 16777619
		}
	}
	return strconv.FormatUint(uint64(sum), 16)
}

func sameConfig(a, b Config) bool {
	if len(a.Hosts) != len(b.Hosts) {
		return false
	}
	for i := range a.Hosts {
		x, y := a.Hosts[i], b.Hosts[i]
		if x.Server != y.Server || x.Auth != y.Auth || len(x.Topics) != len(y.Topics) {
			return false
		}
		for j := range x.Topics {
			if x.Topics[j] != y.Topics[j] {
				return false
			}
		}
	}
	return true
}
