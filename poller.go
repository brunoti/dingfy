package main

import (
	"net/http"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// poll starts the poller: a first cycle at once, as Dingfy starts, then each
// next one m.interval after the last ended, timed by m.clock. A cycle sends
// one request per host through m.client, on a goroutine of its own, never on
// the UI thread. A host can be paused on its own after an error or a
// Retry-After without holding the others back.
func poll(m *model) {
	p := &poller{m: m, active: m.cfg.GetUntracked()}
	p.cursors = newCursors(p.active)
	resetStates(p.active)
	go p.cycle(p.active)
}

// poller is what one poll cycle hands the next: the config it polls, each
// host's cursor and the totals behind the count and the retries. Cycles
// never overlap, as the next is armed only once one has ended.
type poller struct {
	m             *model
	active        Config
	cursors       map[string]*cursor
	total, failed int
}

// cycle polls each host that is not paused, given the config as the cycle
// starts, posts what it learns to the UI thread and has it arm the next
// cycle.
func (p *poller) cycle(current Config) {
	m := p.m
	if !sameConfig(current, p.active) {
		p.active = current
		p.cursors = newCursors(p.active)
		p.total, p.failed = 0, 0
		resetStates(p.active)
		setInt(m.app, m.count, 0)
		setInt(m.app, m.retries, 0)
		setString(m.app, m.selected, firstKey(p.active))
		m.app.Post(func() { m.revision.Set(m.revision.GetUntracked() + 1) })
	}

	okHosts := 0
	countedHosts := 0
	for _, h := range p.active.Hosts {
		if len(h.Topics) == 0 {
			continue
		}
		countedHosts++
		cur := p.cursors[stateKey(h.Server, h.Topics[0])]
		if cur == nil || m.clock.Now().Before(cur.skipUntil) {
			continue
		}
		res := fetchOnce(m.client, h, cur.lastID)
		switch {
		case res.err != nil:
			p.failed++
			setString(m.app, m.status, "Offline — retrying…")
			setInt(m.app, m.retries, p.failed)
			cur.skipUntil = m.clock.Now().Add(30 * time.Second)
			continue
		case res.status == http.StatusUnauthorized || res.status == http.StatusForbidden:
			p.failed++
			setString(m.app, m.status, "Login failed — check Settings")
			setInt(m.app, m.retries, p.failed)
			cur.skipUntil = m.clock.Now().Add(30 * time.Second)
			continue
		case res.status == http.StatusTooManyRequests:
			wait := res.retryAfter
			if wait <= 0 {
				wait = 30 * time.Second
			}
			setString(m.app, m.status, "Rate limited — waiting…")
			cur.skipUntil = m.clock.Now().Add(wait)
			continue
		}
		okHosts++
		for _, msg := range res.messages {
			cur.lastID = msg.ID
			if cur.first {
				continue
			}
			topic := msg.Topic
			if topic == "" || !contains(h.Topics, topic) {
				topic = h.Topics[0]
			}
			title := msg.Title
			if title == "" {
				title = topic
			}
			now := m.clock.Now().Format("15:04:05")
			key := stateKey(h.Server, topic)
			recordMessage(key, title, msg.Message, now)
			p.total++
			setInt(m.app, m.count, p.total)
			setString(m.app, m.updated, "Updated "+now+" · "+topic+" on "+shortHost(h.Server))
			m.app.Post(func() { m.revision.Set(m.revision.GetUntracked() + 1) })
			ntTitle := msg.Title
			if ntTitle == "" {
				ntTitle = topic
				if len(p.active.Hosts) > 1 {
					ntTitle = shortHost(h.Server) + " · " + topic
				}
			}
			mID, mTitle, mBody, mServer := msg.ID, ntTitle, msg.Message, h.Server
			m.app.Post(func() {
				m.app.ShowNotification(core.Notification{
					ID: "dingfy-" + shaKey(mServer, mID), Title: mTitle, Body: mBody,
				}, nil)
			})
		}
		cur.first = false
	}
	if okHosts == countedHosts {
		setString(m.app, m.status, "Connected")
	} else if okHosts > 0 {
		setString(m.app, m.status, "Partial — some hosts retrying")
	}
	m.app.Post(p.armNext)
}

// armNext runs on the UI thread once a cycle has ended: it arms the next
// cycle m.interval later on m.clock. When the timer fires, the UI thread
// reads the config the cycle polls and hands the requests to a goroutine.
func (p *poller) armNext() {
	m := p.m
	m.clock.AfterFunc(m.interval, func() {
		m.app.Post(func() { go p.cycle(m.cfg.GetUntracked()) })
	})
}
