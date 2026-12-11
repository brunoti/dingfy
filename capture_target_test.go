//go:build dingfycapture

package main

import (
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestCaptureTarget covers DING-1.AC-23 route A: under
// `go tool nsgo test -target macos -tags dingfycapture` the panel and
// Settings are screenshotted in each authentication mode (None, Token,
// Basic) in light and dark, through Surface.Screenshot, as in
// research/spike-code/spike_target_test.go.txt adapted to today's seams
// (start on captureDeps, openSettings(app, m), panelOf/settingsOf).
// captureDeps (capture_darwin.go, green) seeds the loopback fake ntfy
// config for the mode DINGFY_CAPTURE_AUTH names and returns the deps
// whose client reaches only that fake; no http.DefaultTransport swap.
func TestCaptureTarget(t *testing.T) {
	for _, mode := range []string{"none", "token", "basic"} {
		for _, look := range []struct {
			name       string
			dark       bool
			appearance core.Appearance
		}{
			{"light", false, core.AppearanceLight},
			{"dark", true, core.AppearanceDark},
		} {
			t.Run("DING-1.AC-23: Given a capture run in auth mode "+mode+" ("+look.name+"), then the panel shows Connected and panel-"+mode+"-"+look.name+".png and settings-"+mode+"-"+look.name+".png are screenshotted from the app's own surfaces, with only that mode's credential fields in Settings", func(t *testing.T) {
				t.Setenv("DINGFY_CAPTURE_AUTH", mode)

				var scope *core.Scope
				var m *model
				app := nsgotest.StartApp(t, func(cx *core.Scope) {
					scope = cx
					base := defaultDeps()
					base.launchAtLogin = func(_ *core.Scope, done func(bool)) { done(false) }
					base.setLaunchAtLogin = func(_ *core.Scope, on bool) {}
					m = start(cx, captureDeps(cx, base))
				},
					nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, Dark: look.dark}),
					nsgotest.Storage(map[string]string{}),
					func(a *nsgotest.App) { a.NotificationPermission = core.NotificationsGranted })
				app.Post(func() { scope.SetAppearance(look.appearance) })
				app.Settle()

				app.Post(func() { m.panel.Show() })
				app.Settle()
				panel := panelOf(app)
				panel.WaitFor("text:Connected", 10*time.Second)
				panel.Screenshot("capture/panel-" + mode + "-" + look.name)

				app.Post(func() { openSettings(scope, m) })
				app.Settle()
				settings := settingsOf(app)
				for _, tc := range []struct {
					id   string
					want bool
				}{
					{"host-token", mode == "token"},
					{"host-username", mode == "basic"},
					{"host-password", mode == "basic"},
				} {
					if got := settings.Exists("id:" + tc.id); got != tc.want {
						t.Errorf("id:%s shows=%v, want %v in auth mode %s", tc.id, got, tc.want, mode)
					}
				}
				settings.Screenshot("capture/settings-" + mode + "-" + look.name)
			})
		}
	}
}
