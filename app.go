// Dingfy — native macOS menu-bar ntfy listener built with NSGo.
// The icon lives in the menu bar and opens a real panel anchored to it.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/base"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/icons/lucide"
)

const (
	defaultServer = "https://ntfy.sh"
	defaultTopic  = "dingfy-test"
)

// Config is the small persisted state Dingfy needs to listen to a topic.
type Config struct {
	Server string
	Topic  string
}

func loadConfig(app *core.Scope) Config {
	c := Config{Server: defaultServer, Topic: defaultTopic}
	if v, ok := app.Storage().GetItem("server"); ok && v != "" {
		c.Server = v
	}
	if v, ok := app.Storage().GetItem("topic"); ok && v != "" {
		c.Topic = v
	}
	return c
}

type ntfyMessage struct {
	ID      string `json:"id"`
	Event   string `json:"event"`
	Title   string `json:"title"`
	Message string `json:"message"`
}

func main() { nsgo.Run(App, nsgo.HideDock()) }

// App wires the tray icon, its panel and the ntfy poller.
func App(app *core.Scope) {
	desktop.SetShutdownMode(app, desktop.ShutdownOnExplicit)

	cfg := core.NewSignal(app, loadConfig(app))
	count := core.NewSignal(app, 0)
	status := core.NewSignal(app, "Connecting…")
	lastTitle := core.NewSignal(app, "No messages yet")
	lastBody := core.NewSignal(app, "Waiting for the first notification…")
	lastTime := core.NewSignal(app, "—")
	updated := core.NewSignal(app, "Waiting for first message")
	retries := core.NewSignal(app, 0)

	panel := desktop.OpenPanel(app, desktop.PanelOptions{
		Width: 320, Height: 452, HideOnBlur: true,
	}, func(cx *core.Scope) core.Node {
		return Panel(cx, cfg, count, status, lastTitle, lastBody, lastTime, updated, retries)
	})

	desktop.NewTray(app, desktop.TrayOptions{
		Tooltip: "Dingfy — ntfy listener",
		Width:   46,
		View:    func(cx *core.Scope) core.Node { return TrayIcon(cx, count) },
		Panel:   panel,
		Menu: func() []desktop.MenuItem {
			return []desktop.MenuItem{
				{Label: "Open Dingfy", OnSelect: panel.Toggle},
				{Label: "Copy topic", OnSelect: func() {
					app.WriteClipboardItems([]core.ClipboardItem{{
						Representations: []core.ClipboardRepresentation{{Type: "text/plain", Data: []byte(cfg.GetUntracked().Topic)}},
					}})
				}},
				{Separator: true},
				{Label: "Settings…", OnSelect: func() { openSettings(app, cfg) }},
				{Separator: true},
				{Label: "Quit Dingfy", Role: desktop.MenuQuit},
			}
		},
	})

	go poll(app, cfg, count, status, lastTitle, lastBody, lastTime, updated, retries)
}

// TrayIcon draws the bell and the unread count in the menu bar.
func TrayIcon(cx *core.Scope, count *core.Signal[int]) core.Node {
	return core.View{Class: "flex-row items-center justify-center gap-1 h-full", Children: []core.Node{
		core.Icon{SVG: lucide.Bell(), StyleFunc: func() core.Style {
			c := core.RGB(0x000000)
			if cx.Dark() {
				c = core.RGB(0xffffff)
			}
			return core.Style{Width: core.Pt(16), Height: core.Pt(16), Color: c}
		}},
		core.Text{Class: "text-xs font-semibold text-black dark:text-white",
			ContentFunc: func() string { return fmt.Sprint(count.Get()) }},
	}}
}

// Panel is the CodexBar-like card that opens under the menu-bar icon.
func Panel(cx *core.Scope, cfg *core.Signal[Config], count *core.Signal[int], status, lastTitle, lastBody, lastTime, updated *core.Signal[string], retries *core.Signal[int]) core.Node {
	return core.View{Class: "flex-1 p-4 gap-3 bg-white dark:bg-neutral-900", Children: []core.Node{
		core.View{Class: "flex-row items-center gap-2", Children: []core.Node{
			core.Text{Class: "text-base font-semibold text-neutral-900 dark:text-white", Content: "Dingfy"},
			core.View{Class: "flex-1"},
			core.Text{Class: "text-xs text-neutral-500 dark:text-neutral-400", ContentFunc: func() string { return "● " + status.Get() }},
		}},
		core.Text{Class: "text-xs text-neutral-500 dark:text-neutral-400", ContentFunc: func() string {
			c := cfg.Get()
			return c.Server + "/" + c.Topic
		}},
		divider(),
		core.View{Class: "flex-row items-baseline", Children: []core.Node{
			core.Text{Class: "text-3xl font-semibold text-neutral-900 dark:text-white", ContentFunc: func() string { return fmt.Sprint(count.Get()) }},
			core.Text{Class: "text-xs text-neutral-500 dark:text-neutral-400 ml-2", Content: "messages since launch"},
		}},
		core.Text{Class: "text-xs text-neutral-500 dark:text-neutral-400", ContentFunc: func() string { return updated.Get() }},
		divider(),
		core.Text{Class: "text-xs font-semibold uppercase text-neutral-500 dark:text-neutral-400", Content: "Last message"},
		core.Text{Class: "text-sm font-semibold text-neutral-900 dark:text-white", ContentFunc: func() string { return lastTitle.Get() }},
		core.Text{Class: "text-sm text-neutral-600 dark:text-neutral-300", ContentFunc: func() string { return lastBody.Get() }},
		core.Text{Class: "text-xs text-neutral-500 dark:text-neutral-400", ContentFunc: func() string { return lastTime.Get() }},
		divider(),
		core.View{Class: "flex-row justify-between", Children: []core.Node{
			core.Text{Class: "text-xs text-neutral-500 dark:text-neutral-400", Content: "Status"},
			core.Text{Class: "text-xs text-neutral-900 dark:text-white", ContentFunc: func() string { return status.Get() }},
		}},
		core.View{Class: "flex-row justify-between", Children: []core.Node{
			core.Text{Class: "text-xs text-neutral-500 dark:text-neutral-400", Content: "Retries"},
			core.Text{Class: "text-xs text-neutral-900 dark:text-white", ContentFunc: func() string { return fmt.Sprint(retries.Get()) }},
		}},
		core.View{Class: "flex-1"},
		base.Button{
			Label: "Send test notification",
			Class: "w-full px-3 py-2 rounded-lg bg-blue-500 active:bg-blue-600",
			OnPress: func(core.PressEvent) {
				cx.ShowNotification(core.Notification{ID: "dingfy-test", Title: "Dingfy", Body: "Hello from Dingfy!"}, nil)
				status.Set("Test notification sent")
			},
			Children: []core.Node{core.Text{Class: "text-sm text-white", Content: "Send test notification"}},
		},
	}}
}

func divider() core.Node {
	return core.View{Class: "h-px bg-neutral-200 dark:bg-neutral-700"}
}

// poll reads ntfy's one-shot JSON endpoint every thirty seconds — ntfy.sh
// allows 60 requests per five minutes. The first pass only establishes a
// baseline so the server backlog is not replayed.
func poll(app *core.Scope, cfg *core.Signal[Config], count *core.Signal[int], status *core.Signal[string], lastTitle, lastBody, lastTime, updated *core.Signal[string], retries *core.Signal[int]) {
	client := &http.Client{Timeout: 8 * time.Second}
	lastID := ""
	first := true
	total := 0
	failed := 0
	active := cfg.GetUntracked()
	for {
		current := cfg.GetUntracked()
		if current != active {
			// New server/topic: start a fresh baseline and counter.
			active = current
			lastID = ""
			first = true
			total = 0
			setInt(app, count, 0)
		}
		c := active
		url := fmt.Sprintf("%s/%s/json?poll=1&since=%s", strings.TrimRight(c.Server, "/"), c.Topic, lastID)
		resp, err := client.Get(url)
		if err != nil {
			failed++
			setString(app, status, "Offline — retrying…")
			setInt(app, retries, failed)
			time.Sleep(30 * time.Second)
			continue
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			wait := 30 * time.Second
			if s := resp.Header.Get("Retry-After"); s != "" {
				if secs, e := strconv.Atoi(s); e == nil && secs > 0 {
					wait = time.Duration(secs) * time.Second
				}
			}
			resp.Body.Close()
			setString(app, status, "Rate limited — waiting…")
			time.Sleep(wait)
			continue
		}
		scanner := bufio.NewScanner(resp.Body)
		for scanner.Scan() {
			var m ntfyMessage
			if err := json.Unmarshal(scanner.Bytes(), &m); err != nil || m.Event != "message" {
				continue
			}
			lastID = m.ID
			if first {
				continue
			}
			total++
			title := m.Title
			if title == "" {
				title = "Dingfy"
			}
			now := time.Now().Format("15:04:05")
			n, t, b, u := total, title, m.Message, "Updated "+now
			setInt(app, count, n)
			setString(app, lastTitle, t)
			setString(app, lastBody, b)
			setString(app, lastTime, now)
			setString(app, updated, u)
			setString(app, status, "Last message "+now)
			app.Post(func() {
				app.ShowNotification(core.Notification{ID: "dingfy-" + m.ID, Title: t, Body: b}, nil)
			})
		}
		resp.Body.Close()
		if first {
			first = false
		}
		setString(app, status, "Connected")
		time.Sleep(30 * time.Second)
	}
}

// openSettings edits the persisted server/topic and the launch-at-login flag.
func openSettings(app *core.Scope, cfg *core.Signal[Config]) {
	current := cfg.GetUntracked()
	server := core.NewSignal(app, current.Server)
	topic := core.NewSignal(app, current.Topic)
	note := core.NewSignal(app, "")
	login := core.NewSignal(app, false)
	desktop.LaunchAtLogin(app, login.Set)

	desktop.OpenWindow(app, desktop.WindowOptions{
		Title: "Dingfy Settings", Width: 420, Height: 330, Key: "dingfy-settings",
		Constraints: desktop.WindowConstraints{NoResize: true, NoMinimize: true},
	}, func(cx *core.Scope) core.Node {
		return core.View{Class: "flex-1 p-5 gap-3 bg-white dark:bg-neutral-900", Children: []core.Node{
			core.Text{Class: "text-lg font-semibold text-neutral-900 dark:text-white", Content: "Settings"},

			core.Text{Class: "text-xs text-neutral-500 dark:text-neutral-400", Content: "ntfy server"},
			base.Input{
				Value:    func() string { return server.Get() },
				OnChange: func(s string) { server.Set(s) },
				Class:    "px-3 py-2 rounded-md border border-neutral-300 dark:border-neutral-700 text-sm text-neutral-900 dark:text-white",
			},

			core.Text{Class: "text-xs text-neutral-500 dark:text-neutral-400", Content: "topic"},
			base.Input{
				Value:    func() string { return topic.Get() },
				OnChange: func(s string) { topic.Set(s) },
				Class:    "px-3 py-2 rounded-md border border-neutral-300 dark:border-neutral-700 text-sm text-neutral-900 dark:text-white",
			},

			core.View{Class: "flex-row items-center justify-between", Children: []core.Node{
				core.Text{Class: "text-sm text-neutral-700 dark:text-neutral-300", Content: "Launch at login"},
				base.Switch{
					Checked: login.Get,
					OnChange: func(on bool) {
						login.Set(on)
						desktop.SetLaunchAtLogin(cx, on)
					},
					Class:      "w-10 h-6 rounded-full bg-neutral-300 checked:bg-blue-500",
					ThumbClass: "size-5 m-0.5 rounded-full bg-white",
				},
			}},

			core.Text{Class: "text-xs text-neutral-500 dark:text-neutral-400", ContentFunc: func() string { return note.Get() }},
			core.View{Class: "flex-1"},
			base.Button{
				Label: "Save",
				Class: "w-full px-3 py-2 rounded-lg bg-blue-500 active:bg-blue-600",
				OnPress: func(core.PressEvent) {
					next := Config{
						Server: strings.TrimSpace(server.GetUntracked()),
						Topic:  strings.TrimSpace(topic.GetUntracked()),
					}
					if next.Server == "" {
						next.Server = defaultServer
					}
					if next.Topic == "" {
						note.Set("Topic is required")
						return
					}
					app.Storage().SetItem("server", next.Server)
					app.Storage().SetItem("topic", next.Topic)
					cfg.Set(next)
					note.Set("Saved — listening on " + next.Topic)
				},
				Children: []core.Node{core.Text{Class: "text-sm text-white", Content: "Save"}},
			},
		}}
	})
}

func setString(app *core.Scope, s *core.Signal[string], v string) {
	app.Post(func() { s.Set(v) })
}

func setInt(app *core.Scope, s *core.Signal[int], v int) {
	app.Post(func() { s.Set(v) })
}
