package main

import (
	"bufio"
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
	r := fetchResult{status: resp.StatusCode}
	if s := resp.Header.Get("Retry-After"); s != "" {
		if secs, e := strconv.Atoi(s); e == nil && secs > 0 {
			r.retryAfter = time.Duration(secs) * time.Second
		}
	}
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

type cursor struct {
	lastID    string
	first     bool
	skipUntil time.Time
}

func newCursors(c Config) map[string]*cursor {
	out := make(map[string]*cursor, len(c.Hosts))
	for _, h := range c.Hosts {
		if len(h.Topics) > 0 {
			out[stateKey(h.Server, h.Topics[0])] = &cursor{first: true}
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
