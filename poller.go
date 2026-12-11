package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// poll starts the streamer: one goroutine per host with topics. Each host
// first establishes its cursor with a single fetchOnce poll (silent, as the
// first poll always was), then holds one long-lived JSON stream open and
// notifies as messages arrive. A host paused after an error or a
// Retry-After waits on m.clock without holding the others back, and a
// config change cancels every stream at once (see reconfigure).
func poll(m *model) {
	p := &poller{m: m, streamClient: streamClientOf(m.client)}
	// Prompt config detection: whenever cfg changes, cancel the old
	// generation and baseline the new one. Tracked only here; the work
	// itself runs untracked.
	m.app.Effect(func() {
		cfg := m.cfg.Get()
		m.app.Untrack(func() { p.startGeneration(cfg) })
	})
	p.startGeneration(m.cfg.GetUntracked())
}

// poller is one host-streaming session per config generation. gen ticks
// whenever the config changes; a host goroutine from an older generation
// finds itself stale and stops without touching shared state. mu guards
// active, cursors, total, failed and each cursor's streaming fields as the
// per-host goroutines report them.
type poller struct {
	m            *model
	streamClient *http.Client

	mu      sync.Mutex
	gen     int
	started bool
	active  Config
	cursors map[string]*cursor
	cancel  context.CancelFunc
	total   int
	failed  int
}

// startGeneration makes cfg the live config, unless it already is: the old
// streams' contexts are cancelled first, then counts, cursors and topic
// states reset exactly as a poll cycle reset them on a config change, and
// each host with topics starts baselining and streaming. The initial call
// from poll does the same reset a first cycle always did.
func (p *poller) startGeneration(cfg Config) {
	p.mu.Lock()
	if p.started && sameConfig(cfg, p.active) {
		p.mu.Unlock()
		return
	}
	if p.cancel != nil {
		p.cancel()
	}
	p.gen++
	gen := p.gen
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.active = cfg
	p.cursors = newCursors(cfg)
	p.total, p.failed = 0, 0
	p.started = true
	p.mu.Unlock()

	resetStates(cfg)
	m := p.m
	setInt(m.app, m.count, 0)
	setInt(m.app, m.retries, 0)
	setString(m.app, m.selected, firstKey(cfg))
	m.app.Post(func() { m.revision.Set(m.revision.GetUntracked() + 1) })

	p.mu.Lock()
	p.reportStatusLocked()
	p.mu.Unlock()

	// One goroutine per cursor: twin hosts sharing a server and first
	// topic share a cursor by construction, and must not race it.
	launched := map[string]bool{}
	for _, h := range cfg.Hosts {
		if len(h.Topics) == 0 {
			continue
		}
		key := stateKey(h.Server, h.Topics[0])
		if launched[key] {
			continue
		}
		launched[key] = true
		go p.runHost(ctx, gen, h, p.cursors[key])
	}
}

// current reports whether gen is still the live generation.
func (p *poller) current(gen int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.started && gen == p.gen
}

// liveCfg reports whether cfg is still the config the poller serves, as
// checked at (re)connect time so a stream never opens for a stale config
// even if its effect has yet to run.
func (p *poller) liveCfg(cfg Config) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.started && sameConfig(cfg, p.active)
}

// reportStatusLocked derives Connected / Partial from the hosts' streams
// exactly as a poll cycle derived them from its counts: every counted host
// streaming reads Connected, some streaming reads Partial, and none
// streaming leaves the last failure's words in place. A config with no
// counted host reads Connected, as a cycle over only topic-less hosts did.
// Callers hold mu.
func (p *poller) reportStatusLocked() {
	counted, streamed := 0, 0
	for _, cur := range p.cursors {
		counted++
		if cur.streamed {
			streamed++
		}
	}
	switch {
	case streamed == counted:
		setString(p.m.app, p.m.status, "Connected")
	case streamed > 0:
		setString(p.m.app, p.m.status, "Partial — some hosts retrying")
	}
}

// noteFailure records one host's failure the way a poll cycle did: the
// status words, the retries counter when the failure counts as one, and a
// per-host pause until the clock passes pause from now. It reports false
// when gen is already stale, in which case nothing was recorded.
func (p *poller) noteFailure(gen int, cur *cursor, words string, counts bool, pause time.Duration) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.started || gen != p.gen {
		return false
	}
	cur.streamed = false
	cur.skipUntil = p.m.clock.Now().Add(pause)
	if counts {
		p.failed++
		setInt(p.m.app, p.m.retries, p.failed)
	}
	setString(p.m.app, p.m.status, words)
	p.reportStatusLocked()
	return true
}

// wait blocks until the clock has waited d or ctx is cancelled, timed by
// m.clock. It reports false when cancelled.
func (p *poller) wait(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		select {
		case <-ctx.Done():
			return false
		default:
			return true
		}
	}
	done := make(chan struct{})
	stop := p.m.clock.AfterFunc(d, func() { close(done) })
	defer stop()
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}

// runHost is one host's life: baseline once (retried after each pause until
// it lands), then stream, reconnecting with since=lastID whenever the
// stream ends, until its generation is cancelled.
func (p *poller) runHost(ctx context.Context, gen int, h Host, cur *cursor) {
	m := p.m
	for {
		if ctx.Err() != nil || !p.current(gen) || !p.liveCfg(m.cfg.GetUntracked()) {
			return
		}
		if now := m.clock.Now(); now.Before(cur.skipUntil) {
			if !p.wait(ctx, cur.skipUntil.Sub(now)) {
				return
			}
			continue
		}

		if cur.first {
			res := fetchOnce(m.client, h, cur.lastID)
			if !p.current(gen) {
				return
			}
			switch {
			case res.err != nil:
				if !p.noteFailure(gen, cur, "Offline — retrying…", true, 30*time.Second) {
					return
				}
				continue
			case res.status == http.StatusUnauthorized || res.status == http.StatusForbidden:
				if !p.noteFailure(gen, cur, "Login failed — check Settings", true, 30*time.Second) {
					return
				}
				continue
			case res.status == http.StatusTooManyRequests:
				wait := res.retryAfter
				if wait <= 0 {
					wait = 30 * time.Second
				}
				if !p.noteFailure(gen, cur, "Rate limited — waiting…", false, wait) {
					return
				}
				continue
			}
			// The baseline batch only moves the cursor, never notifies.
			// Any other status counts as answered, as it did in a poll
			// cycle, and the stream takes over from here.
			for _, msg := range res.messages {
				cur.lastID = msg.ID
				if msg.ID != "" {
					cur.seen[msg.ID] = true
				}
			}
			cur.first = false
			continue
		}

		resp, res := openStream(ctx, p.streamClient, h, cur.lastID)
		if !p.current(gen) {
			if resp != nil {
				resp.Body.Close()
			}
			return
		}
		if res.err != nil {
			if ctx.Err() != nil {
				return
			}
			if !p.noteFailure(gen, cur, "Offline — retrying…", true, 30*time.Second) {
				return
			}
			continue
		}
		switch {
		case res.status == http.StatusUnauthorized || res.status == http.StatusForbidden:
			if !p.noteFailure(gen, cur, "Login failed — check Settings", true, 30*time.Second) {
				return
			}
			continue
		case res.status == http.StatusTooManyRequests:
			wait := res.retryAfter
			if wait <= 0 {
				wait = 30 * time.Second
			}
			if !p.noteFailure(gen, cur, "Rate limited — waiting…", false, wait) {
				return
			}
			continue
		case res.status >= 300:
			if !p.noteFailure(gen, cur, "Offline — retrying…", true, 30*time.Second) {
				return
			}
			continue
		}

		p.mu.Lock()
		if p.started && gen == p.gen {
			cur.streamed = true
			p.reportStatusLocked()
		}
		p.mu.Unlock()

		// A blocked read must stop the moment the generation is
		// cancelled, whatever transport sits under the body.
		doneReading := make(chan struct{})
		go func() {
			select {
			case <-ctx.Done():
				resp.Body.Close()
			case <-doneReading:
			}
		}()

		openedAt := m.clock.Now()
		delivered := 0
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for scanner.Scan() {
			if ctx.Err() != nil {
				break
			}
			var msg ntfyMessage
			if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil || msg.Event != "message" {
				continue
			}
			if p.deliver(gen, h, cur, msg) {
				delivered++
			}
		}
		scanErr := scanner.Err()
		close(doneReading)
		resp.Body.Close()
		if ctx.Err() != nil || !p.current(gen) {
			return
		}
		if scanErr != nil {
			if !p.noteFailure(gen, cur, "Offline — retrying…", true, 30*time.Second) {
				return
			}
			continue
		}
		// Clean end of stream: reconnect at once from the cursor,
		// unless the stream died instantly having delivered nothing,
		// which waits a second on the clock so a closing server is
		// not hammered.
		if delivered == 0 && m.clock.Now().Sub(openedAt) < time.Second {
			if !p.wait(ctx, time.Second) {
				return
			}
		}
	}
}

// deliver notifies one streamed message exactly as a poll cycle notified a
// fetched one, unless its ID was already taken this session (a replay
// after a reconnect), and reports whether it was new. The count, the topic
// state and the revision bump happen here; the notification itself is
// posted to the UI thread.
func (p *poller) deliver(gen int, h Host, cur *cursor, msg ntfyMessage) bool {
	p.mu.Lock()
	if !p.started || gen != p.gen {
		p.mu.Unlock()
		return false
	}
	if msg.ID != "" {
		if cur.seen[msg.ID] {
			p.mu.Unlock()
			return false
		}
		cur.seen[msg.ID] = true
		cur.lastID = msg.ID
	}
	p.total++
	total := p.total
	hosts := len(p.active.Hosts)
	p.mu.Unlock()

	m := p.m
	topic := msg.Topic
	if topic == "" || !contains(h.Topics, topic) {
		topic = h.Topics[0]
	}
	title := msg.Title
	if title == "" {
		title = topic
	}
	now := m.clock.Now().Format("15:04:05")
	recordMessage(stateKey(h.Server, topic), title, msg.Message, now)
	setInt(m.app, m.count, total)
	m.app.Post(func() { m.revision.Set(m.revision.GetUntracked() + 1) })
	ntTitle := msg.Title
	if ntTitle == "" {
		ntTitle = topic
		if hosts > 1 {
			ntTitle = shortHost(h.Server) + " · " + topic
		}
	}
	mID, mTitle, mBody, mServer := msg.ID, ntTitle, msg.Message, h.Server
	m.app.Post(func() {
		m.app.ShowNotification(core.Notification{
			ID: "dingfy-" + shaKey(mServer, mID), Title: mTitle, Body: mBody,
		}, nil)
	})
	return true
}
