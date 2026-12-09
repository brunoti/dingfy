package main

import (
	"encoding/base64"
	"encoding/json"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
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
