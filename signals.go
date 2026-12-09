package main

import "github.com/nsgo-dev/nsgo/core"

func setString(app *core.Scope, s *core.Signal[string], v string) {
	app.Post(func() { s.Set(v) })
}

func setInt(app *core.Scope, s *core.Signal[int], v int) {
	app.Post(func() { s.Set(v) })
}
