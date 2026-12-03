// Dingfy — native macOS menu-bar ntfy listener built with NSGo.
// Supports multiple topics in one poll and optional ntfy authentication.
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

// Config is the persisted state. All topics share one server and one login,
// which lets Dingfy subscribe to them in a single request.
type Config struct {
	Server string   `json:"server"`
	Topics []string `json:"topics"`
	Auth   Auth     `json:"auth"`
}

// Auth holds ntfy credentials. Mode is "none", "token" or "basic".
type Auth struct {
	Mode     string `json:"mode"`
	Token    string `json:"token"`
	Username string `json:"username"`
	Password string `json:"password"`
}

func defaultConfig() Config {
	return Config{Server: defaultServer, Topics: []string{"dingfy-test"}, Auth: Auth{Mode: "none"}}
}

func loadConfig(app *core.Scope) Config {
	if raw, ok := app.Storage().GetItem("config"); ok && raw != "" {
		var c Config
		if json.Unmarshal([]byte(raw), &c) == nil && len(c.Topics) > 0 {
			if c.Server == "" {
				c.Server = defaultServer
			}
			if c.Auth.Mode == "" {
				c.Auth.Mode = "none"
			}
			return c
		}
	}
	// Migrate the old single-topic settings.
	c := defaultConfig()
	if v, ok := app.Storage().GetItem("server"); ok && v != "" {
		c.Server = v
	}
	if v, ok := app.Storage().GetItem("topic"); ok && v != "" {
		c.Topics = []string{v}
	}
	return c
}

func saveConfig(app *core.Scope, c Config) {
	b, err := json.Marshal(c)
	if err == nil {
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
	ID      string   `json:"id"`
	Event   string   `json:"event"`
	Topic   string   `json:"topic"`
	Title   string   `json:"title"`
	Message string   `json:"message"`
	Tags    []string `json:"tags"`
}

// TopicState is the latest seen data for one topic.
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

func stateOf(topic string) TopicState {
	topicStates.Lock()
	defer topicStates.Unlock()
	return topicStates.data[topic]
}

func recordMessage(topic, title, body, at string) int {
	topicStates.Lock()
	defer topicStates.Unlock()
	s := topicStates.data[topic]
	s.Count++
	s.Title, s.Body, s.Time = title, body, at
	topicStates.data[topic] = s
	return s.Count
}

func resetStates(topics []string) {
	topicStates.Lock()
	defer topicStates.Unlock()
	topicStates.data = make(map[string]TopicState)
	for _, t := range topics {
		topicStates.data[t] = TopicState{}
	}
}

func main() { nsgo.Run(App, nsgo.HideDock()) }

// App wires the tray icon, its panel and the ntfy poller.
func App(app *core.Scope) {
	desktop.SetShutdownMode(app, desktop.ShutdownOnExplicit)

	cfg := core.NewSignalFunc(app, loadConfig(app), nil)
	selected := core.NewSignal(app, cfg.GetUntracked().Topics[0])
	status := core.NewSignal(app, "Connecting…")
	revision := core.NewSignal(app, 0)
	count := core.NewSignal(app, 0)
	updated := core.NewSignal(app, "Waiting for first message")
	retries := core.NewSignal(app, 0)

	panel := desktop.OpenPanel(app, desktop.PanelOptions{
		Width: 340, Height: 560, HideOnBlur: true, Transparent: true,
	}, func(cx *core.Scope) core.Node {
		return Panel(cx, cfg, selected, revision, count, status, updated, retries)
	})

	desktop.NewTray(app, desktop.TrayOptions{
		Tooltip: "Dingfy — ntfy listener",
		Width:   46,
		View:    func(cx *core.Scope) core.Node { return TrayIcon(cx, count, status) },
		Panel:   panel,
		Menu: func() []desktop.MenuItem {
			topics := cfg.GetUntracked().Topics
			items := []desktop.MenuItem{{Label: "Open Dingfy", OnSelect: panel.Toggle}}
			for _, t := range topics {
				topic := t
				items = append(items, desktop.MenuItem{Label: topic, OnSelect: func() {
					selected.Set(topic)
					panel.Toggle()
				}})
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

// TrayIcon draws the bell, total count and a live status dot.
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
	rows := []core.Node{}
	for _, topic := range cfg.Get().Topics {
		t := topic
		rows = append(rows, core.View{Class: "flex-row items-center justify-between py-1", Children: []core.Node{
			ui.Button{
				Text:    t,
				Variant: ui.ButtonSecondary,
				Size:    ui.SizeSmall,
				OnPress: func() { selected.Set(t) },
				TestID:  "topic-" + t,
			},
			core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", ContentFunc: func() string {
				revision.Get()
				return fmt.Sprint(stateOf(t).Count)
			}},
		}})
	}

	return core.View{
		Class: "flex-1 p-4 gap-3",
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
				core.Text{StyleFunc: ui.Colored(colors.Text), Class: "text-base font-semibold", Content: "Dingfy"},
				core.View{Class: "flex-1"},
				core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", ContentFunc: func() string { return "● " + status.Get() }},
			}},
			core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", ContentFunc: func() string {
				c := cfg.Get()
				return c.Server + " · " + strconv.Itoa(len(c.Topics)) + " topics"
			}},
			divider(),
			core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs font-semibold uppercase", Content: "Topics"},
			core.View{Class: "gap-1", Children: rows},
			divider(),
			core.View{Class: "flex-row items-baseline", Children: []core.Node{
				core.Text{StyleFunc: ui.Colored(colors.Text), Class: "text-3xl font-semibold", ContentFunc: func() string {
					revision.Get()
					return fmt.Sprint(stateOf(selected.Get()).Count)
				}},
				core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs ml-2", ContentFunc: func() string { return selected.Get() + " · messages" }},
			}},
			core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", ContentFunc: func() string { return updated.Get() }},
			divider(),
			core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs font-semibold uppercase", Content: "Last message"},
			core.Text{StyleFunc: ui.Colored(colors.Text), Class: "text-sm font-semibold", ContentFunc: func() string {
				revision.Get()
				return stateOf(selected.Get()).Title
			}},
			core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-sm", ContentFunc: func() string {
				revision.Get()
				return stateOf(selected.Get()).Body
			}},
			core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", ContentFunc: func() string {
				revision.Get()
				return stateOf(selected.Get()).Time
			}},
			divider(),
			core.View{Class: "flex-row justify-between", Children: []core.Node{
				core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", Content: "Status"},
				core.Text{StyleFunc: ui.Colored(colors.Text), Class: "text-xs", ContentFunc: func() string { return status.Get() }},
			}},
			core.View{Class: "flex-row justify-between", Children: []core.Node{
				core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", Content: "Retries"},
				core.Text{StyleFunc: ui.Colored(colors.Text), Class: "text-xs", ContentFunc: func() string { return fmt.Sprint(retries.Get()) }},
			}},
			core.View{Class: "flex-1"},
			ui.Button{
				Text:    "Send test notification",
				Variant: ui.ButtonPrimary,
				Style:   core.Style{Width: core.Pct(100)},
				OnPress: func() {
					cx.ShowNotification(core.Notification{ID: "dingfy-test", Title: "Dingfy", Body: "Hello from Dingfy!"}, nil)
					status.Set("Test notification sent")
				},
			},
		},
	}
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

// fetchOnce asks ntfy for all configured topics in a single request. Keeping
// this separate from the run loop makes the HTTP behaviour testable.
func fetchOnce(client *http.Client, c Config, lastID string) fetchResult {
	joined := strings.Join(c.Topics, ",")
	url := fmt.Sprintf("%s/%s/json?poll=1&since=%s", strings.TrimRight(c.Server, "/"), joined, lastID)
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return fetchResult{err: err}
	}
	if h := c.Auth.header(); h != "" {
		req.Header.Set("Authorization", h)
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

// poll fetches all topics in one request, as ntfy supports comma-separated
// topics. A single request per cycle keeps Dingfy well under the public limit.
func poll(app *core.Scope, cfg *core.Signal[Config], selected *core.Signal[string], revision *core.Signal[int], count *core.Signal[int], status, updated *core.Signal[string], retries *core.Signal[int]) {
	client := &http.Client{Timeout: 10 * time.Second}
	lastID := ""
	first := true
	total := 0
	failed := 0
	active := cfg.GetUntracked()
	resetStates(active.Topics)

	for {
		current := cfg.GetUntracked()
		if !sameConfig(current, active) {
			active = current
			lastID = ""
			first = true
			total = 0
			resetStates(active.Topics)
			setInt(app, count, 0)
			setString(app, selected, active.Topics[0])
			app.Post(func() { revision.Set(revision.GetUntracked() + 1) })
		}

		res := fetchOnce(client, active, lastID)
		if res.err != nil {
			failed++
			setString(app, status, "Offline — retrying…")
			setInt(app, retries, failed)
			time.Sleep(30 * time.Second)
			continue
		}
		if res.status == http.StatusUnauthorized || res.status == http.StatusForbidden {
			setString(app, status, "Login failed — check Settings")
			time.Sleep(30 * time.Second)
			continue
		}
		if res.status == http.StatusTooManyRequests {
			wait := res.retryAfter
			if wait <= 0 {
				wait = 30 * time.Second
			}
			setString(app, status, "Rate limited — waiting…")
			time.Sleep(wait)
			continue
		}

		for _, m := range res.messages {
			lastID = m.ID
			if first {
				continue
			}
			topic := m.Topic
			if topic == "" {
				topic = active.Topics[0]
			}
			title := m.Title
			if title == "" {
				title = topic
			}
			now := time.Now().Format("15:04:05")
			recordMessage(topic, title, m.Message, now)
			total++
			setInt(app, count, total)
			setString(app, updated, "Updated "+now+" · "+topic)
			setString(app, status, "Last message "+now)
			app.Post(func() { revision.Set(revision.GetUntracked() + 1) })
			mID, mTitle, mBody := m.ID, title, m.Message
			app.Post(func() {
				app.ShowNotification(core.Notification{ID: "dingfy-" + mID, Title: topic + ": " + mTitle, Body: mBody}, nil)
			})
		}
		if first {
			first = false
		}
		setString(app, status, "Connected")
		time.Sleep(30 * time.Second)
	}
}

func sameConfig(a, b Config) bool {
	if a.Server != b.Server || a.Auth != b.Auth || len(a.Topics) != len(b.Topics) {
		return false
	}
	for i := range a.Topics {
		if a.Topics[i] != b.Topics[i] {
			return false
		}
	}
	return true
}

// openSettings edits server, topics, login and launch-at-login.
func openSettings(app *core.Scope, cfg *core.Signal[Config], selected *core.Signal[string]) {
	current := cfg.GetUntracked()
	server := core.NewSignal(app, current.Server)
	topics := core.NewSignal(app, strings.Join(current.Topics, "\n"))
	mode := core.NewSignal(app, current.Auth.Mode)
	token := core.NewSignal(app, current.Auth.Token)
	username := core.NewSignal(app, current.Auth.Username)
	password := core.NewSignal(app, current.Auth.Password)
	note := core.NewSignal(app, "")
	login := core.NewSignal(app, false)
	desktop.LaunchAtLogin(app, login.Set)

	check := func() {
		c := Config{
			Server: strings.TrimSpace(server.GetUntracked()),
			Topics: parseTopics(topics.GetUntracked()),
			Auth: Auth{
				Mode: mode.GetUntracked(), Token: token.GetUntracked(),
				Username: username.GetUntracked(), Password: password.GetUntracked(),
			},
		}
		if len(c.Topics) == 0 {
			note.Set("Add at least one topic")
			return
		}
		url := fmt.Sprintf("%s/%s/json?poll=1&since=latest", strings.TrimRight(c.Server, "/"), c.Topics[0])
		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			note.Set("Bad server URL")
			return
		}
		if h := c.Auth.header(); h != "" {
			req.Header.Set("Authorization", h)
		}
		resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
		if err != nil {
			note.Set("Cannot reach server: " + err.Error())
			return
		}
		resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
			note.Set("Login failed (HTTP " + strconv.Itoa(resp.StatusCode) + ")")
		case resp.StatusCode >= 200 && resp.StatusCode < 300:
			note.Set("Login OK · HTTP " + strconv.Itoa(resp.StatusCode))
		default:
			note.Set("Server replied HTTP " + strconv.Itoa(resp.StatusCode))
		}
	}

	save := func() {
		next := Config{
			Server: strings.TrimSpace(server.GetUntracked()),
			Topics: parseTopics(topics.GetUntracked()),
			Auth: Auth{
				Mode: mode.GetUntracked(), Token: token.GetUntracked(),
				Username: username.GetUntracked(), Password: password.GetUntracked(),
			},
		}
		if next.Server == "" {
			next.Server = defaultServer
		}
		if len(next.Topics) == 0 {
			note.Set("Add at least one topic")
			return
		}
		saveConfig(app, next)
		cfg.Set(next)
		setString(app, selected, next.Topics[0])
		note.Set("Saved · " + strconv.Itoa(len(next.Topics)) + " topics")
	}

	desktop.OpenWindow(app, desktop.WindowOptions{
		Title: "Dingfy Settings", Width: 440, Height: 520, Key: "dingfy-settings",
		Constraints: desktop.WindowConstraints{NoResize: true, NoMinimize: true},
	}, func(cx *core.Scope) core.Node {
		colors := ui.ColorsOf(cx)
		return core.View{Class: "flex-1 p-5 gap-3", Children: []core.Node{
			core.Text{StyleFunc: ui.Colored(colors.Text), Class: "text-lg font-semibold", Content: "Settings"},

			core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", Content: "ntfy server"},
			ui.Input{Value: func() string { return server.Get() }, OnChange: func(s string) { server.Set(s) }},

			core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", Content: "topics (one per line)"},
			ui.Input{Multiline: true, Value: func() string { return topics.Get() }, OnChange: func(s string) { topics.Set(s) }},

			ui.Button{
				Text:    "Auth: " + modeLabel(mode.Get()),
				Variant: ui.ButtonSecondary,
				Style:   core.Style{Width: core.Pct(100)},
				OnPress: func() { mode.Set(nextMode(mode.GetUntracked())) },
				TestID:  "auth-mode",
			},
			core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", ContentFunc: func() string {
				switch mode.Get() {
				case "token":
					return "Bearer token — ntfy access token (tk_…)"
				case "basic":
					return "Username and password for protected topics"
				default:
					return "No credentials — public topics only"
				}
			}},
			ui.Input{Masked: true, Placeholder: "access token", Value: func() string { return token.Get() }, OnChange: func(s string) { token.Set(s) }},
			ui.Input{Placeholder: "username", Value: func() string { return username.Get() }, OnChange: func(s string) { username.Set(s) }},
			ui.Input{Masked: true, Placeholder: "password", Value: func() string { return password.Get() }, OnChange: func(s string) { password.Set(s) }},

			core.View{Class: "flex-row items-center justify-between", Children: []core.Node{
				core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-sm", Content: "Launch at login"},
				ui.Switch{Checked: login.Get, OnChange: func(on bool) {
					login.Set(on)
					desktop.SetLaunchAtLogin(cx, on)
				}},
			}},

			core.Text{StyleFunc: ui.Colored(colors.Muted), Class: "text-xs", ContentFunc: func() string { return note.Get() }},
			core.View{Class: "flex-1"},
			core.View{Class: "flex-row gap-2", Children: []core.Node{
				ui.Button{Text: "Check login", Variant: ui.ButtonSecondary, OnPress: check, TestID: "check-login"},
				ui.Button{Text: "Save", Variant: ui.ButtonPrimary, Flex: 1, OnPress: save, TestID: "save-settings"},
			}},
		}}
	})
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
