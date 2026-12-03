// Dingfy — native macOS menu-bar ntfy listener built with NSGo.
// Each host has its own topics and credentials; one poll per host keeps
// Dingfy well under the public ntfy rate limit.
package main

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
)

const defaultServer = "https://ntfy.sh"

// Host is one ntfy server with the topics Dingfy listens to there.
type Host struct {
	Server string   `json:"server"`
	Topics []string `json:"topics"`
	Auth   Auth     `json:"auth"`
}

// Config is the persisted state. Hosts are independent: each has its own
// topic list, login and polling cursor.
type Config struct {
	Hosts []Host `json:"hosts"`
}

// Auth holds ntfy credentials. Mode is "none", "token" or "basic".
type Auth struct {
	Mode     string `json:"mode"`
	Token    string `json:"token"`
	Username string `json:"username"`
	Password string `json:"password"`
}

func defaultConfig() Config {
	return Config{Hosts: []Host{{
		Server: defaultServer,
		Topics: []string{"dingfy-test"},
		Auth:   Auth{Mode: "none"},
	}}}
}

// decodeConfig reads the current format and the two earlier single-server
// formats, so upgrading never throws away a person's settings.
func decodeConfig(raw string) (Config, bool) {
	var c Config
	if json.Unmarshal([]byte(raw), &c) == nil && len(c.Hosts) > 0 {
		for i := range c.Hosts {
			normalizeHost(&c.Hosts[i])
		}
		return c, true
	}
	var old struct {
		Server string   `json:"server"`
		Topics []string `json:"topics"`
		Auth   Auth     `json:"auth"`
	}
	if json.Unmarshal([]byte(raw), &old) == nil && len(old.Topics) > 0 {
		h := Host{Server: old.Server, Topics: old.Topics, Auth: old.Auth}
		normalizeHost(&h)
		return Config{Hosts: []Host{h}}, true
	}
	return Config{}, false
}

func normalizeHost(h *Host) {
	if h.Server == "" {
		h.Server = defaultServer
	}
	if h.Auth.Mode == "" {
		h.Auth.Mode = "none"
	}
	h.Topics = parseTopics(strings.Join(h.Topics, "\n"))
}

func loadConfig(app *core.Scope) Config {
	if raw, ok := app.Storage().GetItem("config"); ok && raw != "" {
		if c, ok := decodeConfig(raw); ok {
			return c
		}
	}
	// Migrate the original single-topic settings.
	c := defaultConfig()
	if v, ok := app.Storage().GetItem("server"); ok && v != "" {
		c.Hosts[0].Server = v
	}
	if v, ok := app.Storage().GetItem("topic"); ok && v != "" {
		c.Hosts[0].Topics = []string{v}
	}
	return c
}

func saveConfig(app *core.Scope, c Config) {
	if b, err := json.Marshal(c); err == nil {
		app.Storage().SetItem("config", string(b))
	}
}

func (a Auth) header() string {
	switch a.Mode {
	case "token":
		if a.Token != "" {
			return "Bearer " + a.Token
		}
	case "basic":
		if a.Username != "" || a.Password != "" {
			return "Basic " + base64.StdEncoding.EncodeToString([]byte(a.Username+":"+a.Password))
		}
	}
	return ""
}

type ntfyMessage struct {
	ID      string `json:"id"`
	Event   string `json:"event"`
	Topic   string `json:"topic"`
	Title   string `json:"title"`
	Message string `json:"message"`
}

// State is keyed by server|topic so the same topic name on two hosts stays
// separate.
func stateKey(server, topic string) string { return server + "|" + topic }

func splitKey(key string) (server, topic string) {
	parts := strings.SplitN(key, "|", 2)
	if len(parts) == 2 {
		return parts[0], parts[1]
	}
	return "", key
}

func firstKey(c Config) string {
	for _, h := range c.Hosts {
		if len(h.Topics) > 0 {
			return stateKey(h.Server, h.Topics[0])
		}
	}
	return ""
}

func shortHost(server string) string {
	s := strings.TrimPrefix(strings.TrimPrefix(server, "https://"), "http://")
	if i := strings.IndexByte(s, '/'); i >= 0 {
		s = s[:i]
	}
	return s
}

// TopicState is the latest seen data for one subscription.
type TopicState struct {
	Count int
	Title string
	Body  string
	Time  string
}

var topicStates = struct {
	sync.Mutex
	data map[string]TopicState
}{data: make(map[string]TopicState)}

func stateOf(key string) TopicState {
	topicStates.Lock()
	defer topicStates.Unlock()
	return topicStates.data[key]
}

func recordMessage(key, title, body, at string) int {
	topicStates.Lock()
	defer topicStates.Unlock()
	s := topicStates.data[key]
	s.Count++
	s.Title, s.Body, s.Time = title, body, at
	topicStates.data[key] = s
	return s.Count
}

func resetStates(c Config) {
	topicStates.Lock()
	defer topicStates.Unlock()
	topicStates.data = make(map[string]TopicState)
	for _, h := range c.Hosts {
		for _, t := range h.Topics {
			topicStates.data[stateKey(h.Server, t)] = TopicState{}
		}
	}
}

func main() { nsgo.Run(App, nsgo.HideDock()) }

// App wires the tray icon, its panel and the ntfy pollers.
func App(app *core.Scope) {
	desktop.SetShutdownMode(app, desktop.ShutdownOnExplicit)

	cfg := core.NewSignalFunc(app, loadConfig(app), nil)
	selected := core.NewSignal(app, firstKey(cfg.GetUntracked()))
	status := core.NewSignal(app, "Connecting…")
	revision := core.NewSignal(app, 0)
	count := core.NewSignal(app, 0)
	updated := core.NewSignal(app, "Waiting for first message")
	retries := core.NewSignal(app, 0)

	panel := desktop.OpenPanel(app, desktop.PanelOptions{
		Width: 360, Height: 580, HideOnBlur: true, Transparent: true,
	}, func(cx *core.Scope) core.Node {
		return Panel(cx, cfg, selected, revision, count, status, updated, retries)
	})

	desktop.NewTray(app, desktop.TrayOptions{
		Tooltip: "Dingfy — ntfy listener",
		Width:   46,
		View:    func(cx *core.Scope) core.Node { return TrayIcon(cx, count, status) },
		Panel:   panel,
		Menu: func() []desktop.MenuItem {
			c := cfg.GetUntracked()
			items := []desktop.MenuItem{{Label: "Open Dingfy", OnSelect: panel.Toggle}}
			for _, h := range c.Hosts {
				for _, t := range h.Topics {
					key := stateKey(h.Server, t)
					label := t
					if len(c.Hosts) > 1 {
						label = shortHost(h.Server) + " · " + t
					}
					items = append(items, desktop.MenuItem{Label: label, OnSelect: func() {
						selected.Set(key)
						panel.Toggle()
					}})
				}
			}
			return append(items,
				desktop.MenuItem{Separator: true},
				desktop.MenuItem{Label: "Settings…", OnSelect: func() { openSettings(app, cfg, selected) }},
				desktop.MenuItem{Label: "Quit Dingfy", Role: desktop.MenuQuit},
			)
		},
	})

	go poll(app, cfg, selected, revision, count, status, updated, retries)
}

// TrayIcon draws the bell and the running total.
func TrayIcon(cx *core.Scope, count *core.Signal[int], status *core.Signal[string]) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{Class: "flex-row items-center justify-center gap-1 h-full", Children: []core.Node{
		core.Icon{SVG: lucide.Bell(), StyleFunc: func() core.Style {
			c := core.RGB(0x000000)
			if cx.Dark() {
				c = core.RGB(0xffffff)
			}
			return core.Style{Width: core.Pt(16), Height: core.Pt(16), Color: c}
		}},
		core.Text{StyleFunc: ui.Colored(colors.Text), Class: "text-xs font-semibold",
			ContentFunc: func() string { return fmt.Sprint(count.Get()) }},
	}}
}

// Panel is the native popover anchored to the menu-bar icon.
func Panel(cx *core.Scope, cfg *core.Signal[Config], selected *core.Signal[string], revision *core.Signal[int], count *core.Signal[int], status, updated *core.Signal[string], retries *core.Signal[int]) core.Node {
	colors := ui.ColorsOf(cx)
	c := cfg.Get()
	rows := []core.Node{}
	topics := 0
	for _, h := range c.Hosts {
		for _, t := range h.Topics {
			topics++
			key, server := stateKey(h.Server, t), h.Server
			label := t
			if len(c.Hosts) > 1 {
				label = shortHost(server) + " · " + t
			}
			rows = append(rows, core.View{
				Class: "flex-row items-center gap-1",
				Style: core.Style{CornerRadius: 8, Padding: core.Symmetric(1, 2)},
				StyleFunc: func() core.Style {
					if selected.Get() == key {
						return core.Style{Background: ui.Alpha(colors.Accent(), 0.16)}
					}
					return core.Style{}
				},
				Children: []core.Node{
					core.View{Style: core.Style{Width: core.Pt(5), Height: core.Pt(5), CornerRadius: 3}, StyleFunc: func() core.Style {
						if selected.Get() == key {
							return core.Style{Background: colors.Accent()}
						}
						return core.Style{Background: colors.Faint()}
					}},
					ui.Button{Text: label, Variant: ui.ButtonSecondary, Size: ui.SizeSmall, Flex: 1,
						OnPress: func() { selected.Set(key) }, TestID: "topic-" + key},
					core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs w-6 text-right", ContentFunc: func() string {
						revision.Get()
						return fmt.Sprint(stateOf(key).Count)
					}},
				},
			})
		}
	}
	if len(rows) == 0 {
		rows = append(rows, core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", Content: "No topics — add one in Settings"})
	}

	return core.View{
		Class: "flex-1 p-4 gap-2",
		IOS:   core.IOSViewProps{BackdropMaterial: core.BackdropThick},
		Style: core.Style{
			Background:      ui.Alpha(colors.Surface(), 0.82),
			CornerRadius:    12,
			BackdropFilters: []core.Filter{core.Blur(24)},
			Shadows: []core.BoxShadow{{
				Offset: core.Point{Y: 4}, Blur: 18, Color: core.RGBA(0x000000, 0.35),
			}},
		},
		Children: []core.Node{
			core.View{Class: "flex-row items-center gap-2", Children: []core.Node{
				core.Icon{SVG: lucide.Bell(), StyleFunc: func() core.Style {
					return core.Style{Width: core.Pt(16), Height: core.Pt(16), Color: colors.Accent()}
				}},
				core.Text{StyleFunc: ui.Colored(colors.Text), Class: "text-base font-semibold", Content: "Dingfy"},
				core.View{Class: "flex-1"},
				ui.Badge{TextFunc: func() string { return shortStatus(status.Get()) }, VariantFunc: func() ui.BadgeVariant {
					return statusVariant(status.Get())
				}},
			}},
			core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", ContentFunc: func() string {
				c := cfg.Get()
				return strconv.Itoa(len(c.Hosts)) + " hosts · " + strconv.Itoa(topicCount(c)) + " topics"
			}},
			divider(),
			sectionLabel("Subscriptions", colors.Muted),
			ui.ScrollView{Style: core.Style{Height: core.Pt(132)}, ContentStyle: core.Style{Gap: core.Points(2)}, Children: rows},
			core.View{Style: cardStyle(colors), Children: []core.Node{
				core.Text{StyleFunc: ui.Colored(colors.Text), Class: "text-3xl font-semibold", ContentFunc: func() string {
					revision.Get()
					return fmt.Sprint(stateOf(selected.Get()).Count)
				}},
				core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", ContentFunc: func() string {
					server, topic := splitKey(selected.Get())
					label := topic
					if len(cfg.Get().Hosts) > 1 {
						label = shortHost(server) + " · " + topic
					}
					return label + " · messages"
				}},
			}},
			divider(),
			sectionLabel("Last message", colors.Muted),
			core.Text{StyleFunc: ui.Colored(colors.Text), Class: "text-sm font-semibold", ContentFunc: func() string {
				revision.Get()
				s := stateOf(selected.Get())
				if s.Title != "" {
					return s.Title
				}
				return "Nothing yet"
			}},
			core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-sm", ContentFunc: func() string {
				revision.Get()
				s := stateOf(selected.Get())
				if s.Body != "" {
					return s.Body
				}
				return "Publish to a topic to see it here."
			}},
			core.Text{StyleFunc: ui.Colored(colors.Faint), Class: "text-xs", ContentFunc: func() string {
				revision.Get()
				return stateOf(selected.Get()).Time
			}},
			divider(),
			core.View{Class: "flex-row justify-between", Children: []core.Node{
				core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", Content: "Status"},
				core.Text{StyleFunc: ui.Colored(colors.Text), Class: "text-xs text-right", ContentFunc: func() string { return status.Get() }},
			}},
			core.Text{StyleFunc: ui.Colored(colors.Faint), Class: "text-xs", ContentFunc: func() string {
				return updated.Get() + " · retries " + strconv.Itoa(retries.Get())
			}},
		},
	}
}

func topicCount(c Config) int {
	n := 0
	for _, h := range c.Hosts {
		n += len(h.Topics)
	}
	return n
}

func shortStatus(s string) string {
	switch {
	case strings.HasPrefix(s, "Connected"):
		return "Live"
	case strings.HasPrefix(s, "Offline"), strings.HasPrefix(s, "Login"), strings.HasPrefix(s, "Rate"):
		return "Retrying"
	case strings.HasPrefix(s, "Partial"):
		return "Partial"
	default:
		return "Starting"
	}
}

func statusVariant(s string) ui.BadgeVariant {
	switch shortStatus(s) {
	case "Live":
		return ui.BadgeSuccess
	case "Retrying", "Partial":
		return ui.BadgeWarn
	default:
		return ui.BadgeNeutral
	}
}

func cardStyle(colors ui.Colors) core.Style {
	return core.Style{
		Background:   ui.Alpha(colors.Inset(), 0.55),
		CornerRadius: 10,
		Padding:      core.Symmetric(10, 12),
	}
}

func sectionLabel(text string, color func() core.Color) core.Node {
	return core.Text{StyleFunc: ui.Colored(color), Class: "text-xs font-semibold uppercase", Content: text}
}

func divider() core.Node {
	return core.View{Class: "h-px bg-neutral-200 bg-neutral-700"}
}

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

// hostDraft owns the live fields of one settings card.
type hostDraft struct {
	server, topics, mode, token, username, password *core.Signal[string]
}

func newHostDraft(app *core.Scope, h Host) *hostDraft {
	return &hostDraft{
		server:   core.NewSignal(app, h.Server),
		topics:   core.NewSignal(app, strings.Join(h.Topics, "\n")),
		mode:     core.NewSignal(app, h.Auth.Mode),
		token:    core.NewSignal(app, h.Auth.Token),
		username: core.NewSignal(app, h.Auth.Username),
		password: core.NewSignal(app, h.Auth.Password),
	}
}

func (d *hostDraft) config() Host {
	server := strings.TrimSpace(d.server.GetUntracked())
	if server == "" {
		server = defaultServer
	}
	return Host{
		Server: server,
		Topics: parseTopics(d.topics.GetUntracked()),
		Auth: Auth{
			Mode: d.mode.GetUntracked(), Token: d.token.GetUntracked(),
			Username: d.username.GetUntracked(), Password: d.password.GetUntracked(),
		},
	}
}

// openSettings edits hosts, their topics, per-host login and launch-at-login.
func openSettings(app *core.Scope, cfg *core.Signal[Config], selected *core.Signal[string]) {
	current := cfg.GetUntracked()
	drafts := make([]*hostDraft, 0, len(current.Hosts))
	for _, h := range current.Hosts {
		drafts = append(drafts, newHostDraft(app, h))
	}
	version := core.NewSignal(app, 0)
	note := core.NewSignal(app, "")
	login := core.NewSignal(app, false)
	desktop.LaunchAtLogin(app, login.Set)

	changed := func() { app.Post(func() { version.Set(version.GetUntracked() + 1) }) }
	addHost := func() {
		drafts = append(drafts, newHostDraft(app, Host{Server: defaultServer, Auth: Auth{Mode: "none"}}))
		changed()
	}
	removeHost := func(i int) {
		if len(drafts) <= 1 {
			return
		}
		drafts = append(drafts[:i], drafts[i+1:]...)
		changed()
	}
	check := func(d *hostDraft) {
		h := d.config()
		if len(h.Topics) == 0 {
			note.Set("Add a topic before checking login")
			return
		}
		res := fetchOnce(&http.Client{Timeout: 8 * time.Second}, h, "latest")
		switch {
		case res.err != nil:
			note.Set("Cannot reach " + shortHost(h.Server) + ": " + res.err.Error())
		case res.status == http.StatusUnauthorized || res.status == http.StatusForbidden:
			note.Set(shortHost(h.Server) + ": login failed (HTTP " + strconv.Itoa(res.status) + ")")
		case res.status >= 200 && res.status < 300:
			note.Set(shortHost(h.Server) + ": login OK · HTTP " + strconv.Itoa(res.status))
		default:
			note.Set(shortHost(h.Server) + ": server replied HTTP " + strconv.Itoa(res.status))
		}
	}
	save := func() {
		next, topics := []Host{}, 0
		for _, d := range drafts {
			h := d.config()
			if len(h.Topics) == 0 {
				note.Set("Every host needs at least one topic")
				return
			}
			next = append(next, h)
			topics += len(h.Topics)
		}
		saveConfig(app, Config{Hosts: next})
		cfg.Set(Config{Hosts: next})
		setString(app, selected, firstKey(Config{Hosts: next}))
		note.Set("Saved · " + strconv.Itoa(len(next)) + " hosts, " + strconv.Itoa(topics) + " topics")
	}

	desktop.OpenWindow(app, desktop.WindowOptions{
		Title: "Dingfy Settings", Width: 520, Height: 720, Key: "dingfy-settings",
		Constraints: desktop.WindowConstraints{NoResize: true, NoMinimize: true},
	}, func(cx *core.Scope) core.Node {
		colors := ui.ColorsOf(cx)
		return core.View{Class: "flex-1 p-5 gap-3", Children: []core.Node{
			core.Text{StyleFunc: ui.Colored(colors.Text), Class: "text-lg font-semibold", Content: "Settings"},
			core.Dynamic(func(cx *core.Scope) core.Node {
				version.Get()
				cards := make([]core.Node, 0, len(drafts))
				for i, d := range drafts {
					idx, draft := i, d
					cards = append(cards, hostCard(cx, draft, idx, len(drafts), note, check,
						func() { removeHost(idx) }))
				}
				return ui.ScrollView{
					TestID: "hosts", Style: core.Style{Height: core.Pt(490)},
					ContentStyle: core.Style{Gap: core.Points(10)}, Children: cards,
				}
			}),
			core.View{Class: "flex-row items-center justify-between", Children: []core.Node{
				core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-sm", Content: "Launch at login"},
				ui.Switch{Checked: login.Get, OnChange: func(on bool) {
					login.Set(on)
					desktop.SetLaunchAtLogin(cx, on)
				}},
			}},
			core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", ContentFunc: func() string { return note.Get() }},
			core.View{Class: "flex-row gap-2", Children: []core.Node{
				ui.Button{Text: "+ Add host", Variant: ui.ButtonSecondary, OnPress: addHost, TestID: "add-host"},
				ui.Button{Text: "Save", Variant: ui.ButtonPrimary, Flex: 1, OnPress: save, TestID: "save-settings"},
			}},
		}}
	})
}

func hostCard(cx *core.Scope, d *hostDraft, index, total int, note *core.Signal[string], check func(*hostDraft), remove func()) core.Node {
	colors := ui.ColorsOf(cx)
	return core.View{
		Class: "gap-2 p-3",
		Style: core.Style{Background: ui.Alpha(colors.Inset(), 0.5), CornerRadius: 10},
		Children: []core.Node{
			core.View{Class: "flex-row items-center justify-between", Children: []core.Node{
				core.Text{StyleFunc: ui.Colored(colors.Text), Class: "text-sm font-semibold",
					Content: fmt.Sprintf("Host %d of %d", index+1, total)},
				ui.Button{Text: "Remove", Variant: ui.ButtonSecondary, Size: ui.SizeSmall,
					Disabled: func() bool { return total <= 1 }, OnPress: remove, TestID: "remove-host"},
			}},
			core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", Content: "server URL"},
			ui.Input{Placeholder: "https://ntfy.sh", Value: d.server.Get, OnChange: d.server.Set,
				TestID: "host-server"},
			core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", Content: "topics (one per line)"},
			ui.Input{Multiline: true, Style: core.Style{Height: core.Pt(56)},
				Value: d.topics.Get, OnChange: d.topics.Set, TestID: "host-topics"},
			ui.Button{TextFunc: func() string { return "Auth: " + modeLabel(d.mode.Get()) },
				Variant: ui.ButtonSecondary, OnPress: func() { d.mode.Set(nextMode(d.mode.GetUntracked())) },
				TestID: "auth-mode"},
			core.Dynamic(func(cx *core.Scope) core.Node {
				switch d.mode.Get() {
				case "token":
					return core.View{Class: "gap-2", Children: []core.Node{
						core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", Content: "Bearer token — ntfy access token (tk_…)"},
						ui.Input{Masked: true, Placeholder: "access token", Value: d.token.Get, OnChange: d.token.Set},
						core.View{Class: "flex-row items-center justify-between", Children: []core.Node{
							core.Text{StyleFunc: ui.Colored(colors.Faint), Class: "text-xs", ContentFunc: func() string { return note.Get() }},
							ui.Button{Text: "Check login", Variant: ui.ButtonTinted, Size: ui.SizeSmall,
								OnPress: func() { check(d) }, TestID: "check-login"},
						}},
					}}
				case "basic":
					return core.View{Class: "gap-2", Children: []core.Node{
						core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", Content: "Username and password for protected topics"},
						ui.Input{Placeholder: "username", Value: d.username.Get, OnChange: d.username.Set},
						ui.Input{Masked: true, Placeholder: "password", Value: d.password.Get, OnChange: d.password.Set},
						core.View{Class: "flex-row items-center justify-between", Children: []core.Node{
							core.Text{StyleFunc: ui.Colored(colors.Faint), Class: "text-xs", ContentFunc: func() string { return note.Get() }},
							ui.Button{Text: "Check login", Variant: ui.ButtonTinted, Size: ui.SizeSmall,
								OnPress: func() { check(d) }, TestID: "check-login"},
						}},
					}}
				default:
					return core.Text{StyleFunc: ui.Colored(colors.Faint), Class: "text-xs", Content: "No credentials — public topics only"}
				}
			}),
		},
	}
}

func parseTopics(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(s, "\n") {
		t := strings.TrimSpace(line)
		if t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

func modeLabel(m string) string {
	switch m {
	case "token":
		return "Token"
	case "basic":
		return "Basic"
	default:
		return "None"
	}
}

func nextMode(m string) string {
	switch m {
	case "none", "":
		return "token"
	case "token":
		return "basic"
	default:
		return "none"
	}
}

func setString(app *core.Scope, s *core.Signal[string], v string) {
	app.Post(func() { s.Set(v) })
}

func setInt(app *core.Scope, s *core.Signal[int], v int) {
	app.Post(func() { s.Set(v) })
}
