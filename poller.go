package main

import (
	"net/http"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// poll runs one request per host per cycle. A host can be paused on its own
// after an error or a Retry-After without holding the others back.
func poll(app *core.Scope, cfg *core.Signal[Config], selected *core.Signal[string], revision *core.Signal[int], count *core.Signal[int], status, updated *core.Signal[string], retries *core.Signal[int]) {
	client := &http.Client{Timeout: 10 * time.Second}
	active := cfg.GetUntracked()
	cursors := newCursors(active)
	resetStates(active)
	total, failed := 0, 0

	for {
		current := cfg.GetUntracked()
		if !sameConfig(current, active) {
			active = current
			cursors = newCursors(active)
			total, failed = 0, 0
			resetStates(active)
			setInt(app, count, 0)
			setInt(app, retries, 0)
			setString(app, selected, firstKey(active))
			app.Post(func() { revision.Set(revision.GetUntracked() + 1) })
		}

		okHosts := 0
		for _, h := range active.Hosts {
			cur := cursors[stateKey(h.Server, h.Topics[0])]
			if cur == nil || time.Now().Before(cur.skipUntil) {
				continue
			}
			res := fetchOnce(client, h, cur.lastID)
			switch {
			case res.err != nil:
				failed++
				setString(app, status, "Offline — retrying…")
				setInt(app, retries, failed)
				cur.skipUntil = time.Now().Add(30 * time.Second)
				continue
			case res.status == http.StatusUnauthorized || res.status == http.StatusForbidden:
				failed++
				setString(app, status, "Login failed — check Settings")
				setInt(app, retries, failed)
				cur.skipUntil = time.Now().Add(30 * time.Second)
				continue
			case res.status == http.StatusTooManyRequests:
				wait := res.retryAfter
				if wait <= 0 {
					wait = 30 * time.Second
				}
				setString(app, status, "Rate limited — waiting…")
				cur.skipUntil = time.Now().Add(wait)
				continue
			}
			okHosts++
			for _, m := range res.messages {
				cur.lastID = m.ID
				if cur.first {
					continue
				}
				topic := m.Topic
				if topic == "" || !contains(h.Topics, topic) {
					topic = h.Topics[0]
				}
				title := m.Title
				if title == "" {
					title = topic
				}
				now := time.Now().Format("15:04:05")
				key := stateKey(h.Server, topic)
				recordMessage(key, title, m.Message, now)
				total++
				setInt(app, count, total)
				setString(app, updated, "Updated "+now+" · "+topic+" on "+shortHost(h.Server))
				app.Post(func() { revision.Set(revision.GetUntracked() + 1) })
				mID, mTitle, mBody, mServer := m.ID, title, m.Message, h.Server
				app.Post(func() {
					app.ShowNotification(core.Notification{
						ID: "dingfy-" + shaKey(mServer, mID), Title: topic + ": " + mTitle, Body: mBody,
					}, nil)
				})
			}
			cur.first = false
		}
		if okHosts == len(active.Hosts) {
			setString(app, status, "Connected")
		} else if okHosts > 0 {
			setString(app, status, "Partial — some hosts retrying")
		}
		time.Sleep(30 * time.Second)
	}
}
