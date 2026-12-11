package main

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestHostSections covers U-15's host sections: the Authentication pop-up
// (AC-13), masked credentials and Check Login off the UI thread (AC-14),
// commit-on-Return-or-blur and the missing-topic error (AC-15), Return
// committing a credential field (AC-17) and a stored topic-less host
// (AC-21). They are written against the target UI (ui.Select id:auth-mode,
// id:login-result, id:host-error), so they fail on the legacy card.
func TestHostSections(t *testing.T) {
	t.Run("DING-1.AC-13: Given a host, then Authentication is a ui.Select offering None, Token and Basic", func(t *testing.T) {
		app, m, _ := startDingfy(t, Config{Hosts: []Host{noneHostSeed()}})
		settings, _ := settingsRoot(t, app, m)

		trigger := settings.Query("id:auth-mode")
		if len(trigger) == 0 {
			t.Fatal("Settings has no id:auth-mode control")
		}
		if role := trigger[0].Props.Role; role != core.RoleCombobox {
			t.Errorf("id:auth-mode is a %v view with role %v, want the ui.Select field (role %v)", trigger[0].Kind, role, core.RoleCombobox)
		}
		hostSecOpenAuth(t, settings)
		for i, want := range []string{"None", "Token", "Basic"} {
			row := "auth-mode-" + strconv.Itoa(i)
			if got := hostSecTextByID(settings, row); got != want {
				t.Errorf("Authentication option %d reads %q (found: %v), want %q", i, got, len(settings.Query("id:"+row)) > 0, want)
			}
		}
	})

	t.Run("DING-1.AC-13: Given Token is picked, then only the token field shows; given Basic, only username and password; given None, no credential field; and storage holds token, basic or none at once", func(t *testing.T) {
		app, m, _ := startDingfy(t, Config{Hosts: []Host{noneHostSeed()}})
		settings, _ := settingsRoot(t, app, m)

		hostSecPickAuth(t, settings, 1, "Token")
		hostSecExpectFields(t, app, settings, true, false, false)
		if got := hostSecStored(t, app).Auth.Mode; got != "token" {
			t.Errorf("after picking Token storage holds mode %q, want token at once", got)
		}

		hostSecPickAuth(t, settings, 2, "Basic")
		hostSecExpectFields(t, app, settings, false, true, true)
		if got := hostSecStored(t, app).Auth.Mode; got != "basic" {
			t.Errorf("after picking Basic storage holds mode %q, want basic at once", got)
		}

		hostSecPickAuth(t, settings, 0, "None")
		hostSecExpectFields(t, app, settings, false, false, false)
		if got := hostSecStored(t, app).Auth.Mode; got != "none" {
			t.Errorf("after picking None storage holds mode %q, want none at once", got)
		}
	})

	t.Run("DING-1.AC-14: Given Token or Basic, then the token and password fields are masked secure text fields", func(t *testing.T) {
		app, m, _ := startDingfy(t, Config{Hosts: []Host{noneHostSeed()}})
		settings, _ := settingsRoot(t, app, m)
		hostSecPickAuth(t, settings, 1, "Token")
		token := hostSecField(t, settings, "host-token")
		if token == nil {
			t.Fatal("picking Token shows no id:host-token field")
		}
		if !token.Input.Masked {
			t.Errorf("host-token is not masked: a token field must be a secure text field")
		}
		if token.Style.Background == core.Transparent || token.Style.BorderWidth == 0 {
			t.Errorf("host-token has no field box (background %v, border width %v): credential fields carry a field background and border", token.Style.Background, token.Style.BorderWidth)
		}

		app2, m2, _ := startDingfy(t, Config{Hosts: []Host{noneHostSeed()}})
		settings2, _ := settingsRoot(t, app2, m2)
		hostSecPickAuth(t, settings2, 2, "Basic")
		for _, id := range []string{"host-password"} {
			field := hostSecField(t, settings2, id)
			if field == nil {
				t.Fatalf("picking Basic shows no id:%s field", id)
			}
			if !field.Input.Masked {
				t.Errorf("%s is not masked: a password field must be a secure text field", id)
			}
			if field.Style.Background == core.Transparent || field.Style.BorderWidth == 0 {
				t.Errorf("%s has no field box (background %v, border width %v): credential fields carry a field background and border", id, field.Style.Background, field.Style.BorderWidth)
			}
		}
		user := hostSecField(t, settings2, "host-username")
		if user == nil {
			t.Fatal("picking Basic shows no id:host-username field")
		} else if user.Input.Masked {
			t.Errorf("host-username is masked: only the password is a secure field")
		}
		if user != nil && (user.Style.Background == core.Transparent || user.Style.BorderWidth == 0) {
			t.Errorf("host-username has no field box (background %v, border width %v): credential fields carry a field background and border", user.Style.Background, user.Style.BorderWidth)
		}
	})

	t.Run("DING-1.AC-14: Given Check login is pressed while the fake ntfy holds its reply, then the button is disabled with a spinner and the window still takes typing; when the reply comes, then the result shows in that host's section only", func(t *testing.T) {
		host := tokenHostSeed()
		arrived := make(chan struct{}, 1)
		release := make(chan struct{})
		var releaseOnce sync.Once
		releaseReply := func() { releaseOnce.Do(func() { close(release) }) }
		defer releaseReply()
		// Hold only Check Login's request (since=latest); the poller's
		// first fetch answers at once so startDingfy returns. The timeout
		// is the seam for a UI that checks login on the UI thread (the
		// legacy card): its press then returns after the fallback reply
		// instead of deadlocking the test.
		hold := func(r *http.Request) (nsgotest.HTTPResponse, error) {
			if !strings.Contains(r.URL.RawQuery, "since=latest") {
				return nsgotest.HTTPResponse{}, nil
			}
			select {
			case arrived <- struct{}{}:
			default:
			}
			select {
			case <-release:
			case <-time.After(10 * time.Second):
			}
			return nsgotest.HTTPResponse{}, nil
		}
		app, m, _ := startDingfy(t, Config{Hosts: []Host{host}}, func(h *harness) {
			h.fake.answer(host.Server, hold)
		})
		settings, _ := settingsRoot(t, app, m)

		settings.Press("id:check-login")
		select {
		case <-arrived:
		case <-time.After(5 * time.Second):
			t.Errorf("the fake ntfy saw no Check login request within 5 s of the press")
		}
		if settings.Enabled("id:check-login") {
			t.Errorf("while the reply is held the Check login button is enabled, want it disabled")
		}
		if !hostSecHasSpinner(settings) {
			t.Errorf("while the reply is held no progress indicator (ui.Spinner) shows in Settings")
		}
		// The window still takes typing while the request runs.
		settings.Type("id:host-server", "x")
		if got := hostSecField(t, settings, "host-server"); got == nil {
			t.Fatal("id:host-server vanished while Check login ran")
		} else if !strings.HasSuffix(got.Text, "x") {
			t.Errorf("typing host-server while Check login ran left %q, want it to end in the typed x", got.Text)
		}

		releaseReply()
		if !hostSecWaitText(app, settings, "login-result", "Login OK", 5*time.Second) {
			t.Errorf("when the reply comes id:login-result reads %q, want %q in this host's section", hostSecTextByID(settings, "login-result"), "Login OK")
		}
		if results := settings.Query("id:login-result"); len(results) != 1 {
			t.Errorf("%d id:login-result views show, want exactly the one in this host's section", len(results))
		}
		if !settings.Enabled("id:check-login") {
			t.Errorf("after the reply the Check login button is still disabled, want it enabled again")
		}
	})

	t.Run("DING-1.AC-14: Given replies 200, 401 and a refused connection, then the section reads Login OK, Login failed (HTTP 401) and Host unreachable", func(t *testing.T) {
		host := tokenHostSeed()
		cases := []struct {
			name   string
			answer nsgotest.HTTPHandler
			want   string
		}{
			{"200", func(r *http.Request) (nsgotest.HTTPResponse, error) {
				return nsgotest.HTTPResponse{}, nil
			}, "Login OK"},
			{"401", func(r *http.Request) (nsgotest.HTTPResponse, error) {
				if strings.Contains(r.URL.RawQuery, "since=latest") {
					return nsgotest.HTTPResponse{Status: http.StatusUnauthorized}, nil
				}
				return nsgotest.HTTPResponse{}, nil
			}, "Login failed (HTTP 401)"},
			{"refused", func(r *http.Request) (nsgotest.HTTPResponse, error) {
				if strings.Contains(r.URL.RawQuery, "since=latest") {
					return nsgotest.HTTPResponse{}, errors.New("dial tcp: connection refused")
				}
				return nsgotest.HTTPResponse{}, nil
			}, "Host unreachable"},
		}
		for _, tc := range cases {
			answer := tc.answer
			app, m, _ := startDingfy(t, Config{Hosts: []Host{host}}, func(h *harness) {
				h.fake.answer(host.Server, answer)
			})
			settings, _ := settingsRoot(t, app, m)
			settings.Press("id:check-login")
			if !hostSecWaitText(app, settings, "login-result", tc.want, 5*time.Second) {
				t.Errorf("reply %s: id:login-result reads %q, want %q", tc.name, hostSecTextByID(settings, "login-result"), tc.want)
			}
		}
	})

	t.Run("DING-1.AC-15: Given the server field is edited, then storage is unchanged until Return is pressed or focus leaves, and then holds the new server", func(t *testing.T) {
		host := Host{Server: "https://hostsec-old.example", Topics: []string{"dingfy-hostsec"},
			Auth: Auth{Mode: "token", Token: "tk_fake_hostsec"}}
		// Streaming baselines a changed server at once, so the fake must
		// route the servers this test edits to before the app starts.
		ok := func(*http.Request) (nsgotest.HTTPResponse, error) { return nsgotest.HTTPResponse{}, nil }
		app, m, _ := startDingfy(t, Config{Hosts: []Host{host}}, func(h *harness) {
			h.fake.answer("https://hostsec-new.example", ok)
			h.fake.answer("https://hostsec-blur.example", ok)
		})
		settings, _ := settingsRoot(t, app, m)

		if !hostSecHasExactText(settings, "Server") {
			t.Errorf("the server input is not a ui.FormField titled Server (no exact %q text in Settings)", "Server")
		}
		settings.Clear("id:host-server")
		settings.Type("id:host-server", "https://hostsec-new.example")
		if got := hostSecStored(t, app).Server; got != host.Server {
			t.Errorf("while the server field is being edited storage holds %q, want it unchanged at %q until editing ends", got, host.Server)
		}
		settings.Submit("id:host-server")
		if got := hostSecStored(t, app).Server; got != "https://hostsec-new.example" {
			t.Errorf("after Return in the server field storage holds %q, want https://hostsec-new.example", got)
		}

		settings.Clear("id:host-server")
		settings.Type("id:host-server", "https://hostsec-blur.example")
		if got := hostSecStored(t, app).Server; got != "https://hostsec-new.example" {
			t.Errorf("while the server field is edited again storage holds %q, want it unchanged at https://hostsec-new.example until focus leaves", got)
		}
		settings.Focus("id:host-token")
		if got := hostSecStored(t, app).Server; got != "https://hostsec-blur.example" {
			t.Errorf("after focus leaves the server field storage holds %q, want https://hostsec-blur.example", got)
		}
	})

	t.Run("DING-1.AC-15: Given a host with no topic, then its section shows the inline missing-topic error and the host is not applied", func(t *testing.T) {
		host := Host{Server: "https://hostsec-notopic.example", Auth: Auth{Mode: "none"}}
		app, m, _ := startDingfy(t, Config{Hosts: []Host{host}})
		settings, _ := settingsRoot(t, app, m)

		if got := hostSecTextByID(settings, "host-error"); got != settingsMissingTopic {
			t.Errorf("the topic-less host's section shows id:host-error %q, want the inline missing-topic error %q", got, settingsMissingTopic)
		}
		settings.Clear("id:host-server")
		settings.Type("id:host-server", "https://hostsec-edited.example")
		settings.Submit("id:host-server")
		stored := hostSecStored(t, app)
		if stored.Server != host.Server || len(stored.Topics) != 0 {
			t.Errorf("editing the topic-less host left storage at %+v, want it not applied (server %q, no topics)", stored, host.Server)
		}
	})

	t.Run("DING-1.AC-17: Given a credential field, when Return is pressed, then the edit commits", func(t *testing.T) {
		app, m, _ := startDingfy(t, Config{Hosts: []Host{noneHostSeed()}})
		settings, _ := settingsRoot(t, app, m)

		hostSecPickAuth(t, settings, 1, "Token")
		settings.Clear("id:host-token")
		settings.Type("id:host-token", "tk_fake_hostsec_token")
		settings.Submit("id:host-token")
		if auth := hostSecStored(t, app).Auth; auth.Mode != "token" || auth.Token != "tk_fake_hostsec_token" {
			t.Errorf("after Return in the token field storage holds auth %+v, want mode token with the typed token committed", auth)
		}

		hostSecPickAuth(t, settings, 2, "Basic")
		settings.Clear("id:host-password")
		settings.Type("id:host-password", "fake-password")
		settings.Submit("id:host-password")
		if auth := hostSecStored(t, app).Auth; auth.Mode != "basic" || auth.Password != "fake-password" {
			t.Errorf("after Return in the password field storage holds auth %+v, want mode basic with the typed password committed", auth)
		}
	})

	t.Run("DING-1.AC-14: Given a token typed without Return or blur, when Check login is pressed, then the request carries the new token", func(t *testing.T) {
		host := tokenHostSeed()
		app, m, fake := startDingfy(t, Config{Hosts: []Host{host}})
		settings, _ := settingsRoot(t, app, m)

		settings.Clear("id:host-token")
		settings.Type("id:host-token", "tk_fake_newtoken")
		if got := hostSecStored(t, app).Auth.Token; got != host.Auth.Token {
			t.Fatalf("setup: typing without committing left storage at token %q, want the seeded %q", got, host.Auth.Token)
		}
		settings.Press("id:check-login")
		if !hostSecWaitText(app, settings, "login-result", "Login OK", 5*time.Second) {
			t.Fatalf("Check login with the typed token reads %q, want Login OK", hostSecTextByID(settings, "login-result"))
		}
		reqs := fake.requests(host.Server)
		var latest *fakeRequest
		for i := range reqs {
			if strings.Contains(reqs[i].url, "since=latest") {
				latest = &reqs[i]
			}
		}
		if latest == nil {
			t.Fatal("the fake ntfy saw no Check login request")
		}
		if latest.auth != "Bearer tk_fake_newtoken" {
			t.Errorf("Check login carried Authorization %q, want %q: the typed-but-uncommitted token must commit before the snapshot", latest.auth, "Bearer tk_fake_newtoken")
		}
		if got := hostSecStored(t, app).Auth.Token; got != "tk_fake_newtoken" {
			t.Errorf("after Check login storage holds token %q, want the typed token committed", got)
		}
	})
	t.Run("DING-1.AC-21: Given stored config holding a host with no topics, when Settings opens on that host, then its section shows the missing-topic error", func(t *testing.T) {
		empty := Host{Server: "https://hostsec-stored-empty.example", Auth: Auth{Mode: "none"}}
		good := Host{Server: "https://hostsec-stored-good.example", Topics: []string{"dingfy-good"}, Auth: Auth{Mode: "none"}}
		app, m, fake := startDingfy(t, Config{Hosts: []Host{empty, good}})
		if got := len(fake.requests(good.Server)); got == 0 {
			t.Errorf("the host with topics got no poll: a stored topic-less host must not stop the others being polled")
		}
		settings, _ := settingsRoot(t, app, m)
		if got := hostSecTextByID(settings, "host-error"); got != settingsMissingTopic {
			t.Errorf("Settings on the stored topic-less host shows id:host-error %q, want the missing-topic error %q", got, settingsMissingTopic)
		}
	})

	t.Run("DING-1.AC-15: Given twin hosts with the same server and auth, when the first is removed with an uncommitted token edit outstanding, then a blur of the stale field leaves the sibling unchanged", func(t *testing.T) {
		server := "https://twin.example"
		auth := Auth{Mode: "token", Token: "tk_twin"}
		a := Host{Server: server, Topics: []string{"twin-a"}, Auth: auth}
		b := Host{Server: server, Topics: []string{"twin-b"}, Auth: auth}
		app, m, _ := startDingfy(t, Config{Hosts: []Host{a, b}})
		settings, _ := settingsRoot(t, app, m)

		settings.Clear("id:host-token")
		settings.Type("id:host-token", "tk_stale")
		settings.Press("id:remove-host")
		app.Settle()
		// Any blur the stale field still owes lands only now, after the
		// sibling has taken index 0.
		settings.Focus("id:host-server")
		app.Settle()

		stored := settingsStored(t, app)
		if len(stored.Hosts) != 1 {
			t.Fatalf("storage holds %d hosts after removing one twin, want the sibling only (%+v)", len(stored.Hosts), stored.Hosts)
		}
		sibling := stored.Hosts[0]
		if sibling.Server != server || !slices.Equal(sibling.Topics, b.Topics) || sibling.Auth != auth {
			t.Errorf("the sibling host is %+v after the stale blur, want server %q topics %v auth %+v unchanged", sibling, server, b.Topics, auth)
		}
	})
}

// hostSecOpenAuth opens the Authentication pop-up: pressing the ui.Select
// field (base.Select's trigger toggles its list on press).
func hostSecOpenAuth(t *testing.T, settings *nsgotest.Surface) {
	t.Helper()
	settings.Press("id:auth-mode")
}

// hostSecPickAuth picks label (option index) from the Authentication
// pop-up: press the field, then press its row, by test ID or by option
// role. It fails the test where no such row opens, as on the legacy
// cycling button.
func hostSecPickAuth(t *testing.T, settings *nsgotest.Surface, index int, label string) {
	t.Helper()
	hostSecOpenAuth(t, settings)
	row := "id:auth-mode-" + strconv.Itoa(index)
	switch {
	case settings.Exists(row):
		settings.Press(row)
	case settings.Exists("role:option " + label):
		settings.Press("role:option " + label)
	default:
		t.Fatalf("Authentication opened no option row for %q (id:auth-mode-%d or role:option %s): it is not the ui.Select pop-up\n%s", label, index, label, settings.Dump())
	}
}

// hostSecExpectFields checks which credential fields Settings shows.
func hostSecExpectFields(t *testing.T, app *nsgotest.App, settings *nsgotest.Surface, token, username, password bool) {
	t.Helper()
	_ = app
	for _, tc := range []struct {
		id   string
		want bool
	}{
		{"host-token", token},
		{"host-username", username},
		{"host-password", password},
	} {
		if got := settings.Exists("id:" + tc.id); got != tc.want {
			t.Errorf("id:%s shows=%v, want %v for the picked authentication mode", tc.id, got, tc.want)
		}
	}
}

// hostSecStored is the first stored host.
func hostSecStored(t *testing.T, app *nsgotest.App) Host {
	t.Helper()
	c := settingsStored(t, app)
	if len(c.Hosts) == 0 {
		t.Fatal("storage holds no host")
	}
	return c.Hosts[0]
}

// hostSecField returns the field (or view) id names, nil when Settings
// shows none: Query, unlike Find, does not fail the test on a miss.
func hostSecField(t *testing.T, settings *nsgotest.Surface, id string) *nsgotest.View {
	t.Helper()
	if views := settings.Query("id:" + id); len(views) > 0 {
		return views[0]
	}
	return nil
}

// hostSecTextByID is the text id shows: its own, or the texts under it
// when id wraps its text (as host-error may, and as a Select option row
// does). "" when id shows nothing.
func hostSecTextByID(settings *nsgotest.Surface, id string) string {
	views := settings.Query("id:" + id)
	if len(views) == 0 {
		return ""
	}
	if text := strings.TrimSpace(views[0].Text); text != "" {
		return text
	}
	var texts []string
	var walk func(v *nsgotest.View)
	walk = func(v *nsgotest.View) {
		if text := strings.TrimSpace(v.Text); text != "" {
			texts = append(texts, text)
		}
		for _, child := range v.Children {
			walk(child)
		}
	}
	walk(views[0])
	return strings.Join(texts, " ")
}

// hostSecWaitText settles app until id shows want, false after timeout of
// real time. It polls with Settle rather than Find so a missing id, as on
// the legacy card, is a false to report, not a fatal step failure.
func hostSecWaitText(app *nsgotest.App, settings *nsgotest.Surface, id, want string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		app.Settle()
		if hostSecTextByID(settings, id) == want {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(time.Millisecond)
	}
}

// hostSecHasSpinner reports whether a progress indicator (ui.Spinner
// renders through base.Progress, role progressbar) shows in Settings.
func hostSecHasSpinner(settings *nsgotest.Surface) bool {
	root := settings.Find("id:dingfy-settings")
	for _, v := range settingsViews(root) {
		if v.Props.Role == core.RoleProgressBar {
			return true
		}
	}
	return false
}

// hostSecHasExactText reports whether any shown text is exactly want.
func hostSecHasExactText(settings *nsgotest.Surface, want string) bool {
	root := settings.Find("id:dingfy-settings")
	for _, text := range settingsTexts(root) {
		if text == want {
			return true
		}
	}
	return false
}
