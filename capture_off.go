//go:build !dingfycapture || !darwin

package main

import "github.com/nsgo-dev/nsgo/core"

// captureDeps is the no-tag capture hook: Dingfy runs with the deps it
// was given, byte for byte. The real hook (capture_darwin.go) compiles
// only under -tags=dingfycapture on darwin, so a release build contains
// no screenshot or test code; this file keeps start compiling without
// the tag (and on tagged non-darwin builds, which never capture).
func captureDeps(app *core.Scope, base deps) deps { return base }

// startCapture is the no-tag capture hook: no command channel is read.
func startCapture(app *core.Scope, m *model) {}
