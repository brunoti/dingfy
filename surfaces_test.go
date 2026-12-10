package main

import (
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

// TestSurfaces covers DING-1.AC-19 and the Check Login half of DING-1.AC-3:
// the headless harness starts the app, the status item opens the panel and
// its menu opens Settings, and both surfaces are found by their root test
// IDs, dingfy-panel and dingfy-settings.
func TestSurfaces(t *testing.T) {
	t.Run("DING-1.AC-19: Given go test ./... with no display, when startDingfy runs the app under nsgotest.Main in a macOS desktop environment with storage seeded through nsgotest.Storage, then the status item exists and the fake ntfy got the first poll", func(t *testing.T) {
		cfg := severalHostsSeed()
		app, _, fake := startDingfy(t, cfg)
		for _, h := range cfg.Hosts {
			if got := len(fake.requests(h.Server)); got == 0 {
				t.Errorf("the fake ntfy got no first poll for %s", h.Server)
			}
		}
		// The status item itself: a secondary click on it (ClickTrayIndex
		// fails the test when no tray icon is open) brings up its menu.
		// This subtest deliberately does not go through the panel surface.
		app.ClickTrayIndex(0, core.MouseButtonRight)
		labels := map[string]bool{}
		for _, item := range app.PopupMenu {
			labels[item.Label] = true
		}
		for _, want := range []string{"Open Dingfy", "Settings…", "Quit Dingfy"} {
			if !labels[want] {
				t.Errorf("the status item's menu has no %q item (menu: %v)", want, app.PopupMenu)
			}
		}
	})

	t.Run("DING-1.AC-19: Given the harness, when the status item gets a primary click, then the panel is found as app.Surface('id:dingfy-panel')", func(t *testing.T) {
		host := noneHostSeed()
		app, _, _ := startDingfy(t, Config{Hosts: []Host{host}})
		app.ClickTrayIndex(0, core.MouseButtonLeft)
		panel := app.Surface("id:dingfy-panel")
		if got := panelOf(app); got != panel {
			t.Errorf("panelOf found a different surface than app.Surface(\"id:dingfy-panel\")")
		}
		panel.Find("id:dingfy-panel")
		panel.Find("text:Dingfy")
	})

	t.Run("DING-1.AC-19: Given the harness, when Settings… is chosen in the status item's menu, then Settings is found as app.Surface('id:dingfy-settings') showing the seeded server", func(t *testing.T) {
		host := tokenHostSeed()
		app, _, _ := startDingfy(t, Config{Hosts: []Host{host}})
		app.ClickTrayIndex(0, core.MouseButtonRight)
		app.ChoosePopup("Settings…")
		settings := settingsOf(app)
		settings.Find("id:dingfy-settings")
		if v := settings.Find("id:host-server"); v.Text != host.Server {
			t.Errorf("host-server shows %q, want the seeded server %q", v.Text, host.Server)
		}
		if v := settings.Find("id:host-token"); !v.Input.Masked || v.Text != host.Auth.Token {
			t.Errorf("host-token is masked=%v showing %q, want a masked field holding the seeded token", v.Input.Masked, v.Text)
		}
	})

	// The request is awaited with WaitUntil, not assumed to have finished
	// when the press returns, so this test still holds once Check Login
	// runs off the UI thread in a later unit. Only the injected client
	// reaches the fake: a request from any other client never lands there,
	// and the fake records none refused.
	t.Run("DING-1.AC-3: Given a token host on the harness, when Check login is pressed, then its request reaches the injected client's test transport and no other client is used", func(t *testing.T) {
		host := tokenHostSeed()
		app, _, fake := startDingfy(t, Config{Hosts: []Host{host}})
		app.ClickTrayIndex(0, core.MouseButtonRight)
		app.ChoosePopup("Settings…")
		settings := settingsOf(app)
		if v := settings.Find("id:host-token"); !v.Input.Masked {
			t.Error("host-token is not a masked field")
		}
		baseline := len(fake.requests(host.Server))
		settings.Press("id:check-login")
		checkLogin := func() (fakeRequest, bool) {
			reqs := fake.requests(host.Server)
			for i := len(reqs) - 1; i >= baseline; i-- {
				if strings.Contains(reqs[i].url, "since=latest") {
					return reqs[i], true
				}
			}
			return fakeRequest{}, false
		}
		app.WaitUntil(5*time.Second, func() bool {
			_, ok := checkLogin()
			return ok
		})
		req, _ := checkLogin()
		if want := "Bearer " + host.Auth.Token; req.auth != want {
			t.Errorf("the Check login request carried Authorization %q, want %q", req.auth, want)
		}
		if refused := fake.refused(); len(refused) > 0 {
			t.Errorf("the fake refused requests no route takes (another client?): %+v", refused)
		}
	})
}
