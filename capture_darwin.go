//go:build darwin && dingfycapture

package main

// dingfycapture hook (AC-23): the capture build that visual evidence is
// taken with, compiled only under -tags=dingfycapture on darwin. A
// release build (no tags) links capture_off.go's no-ops instead and
// contains none of this code.
//
// captureDeps seeds a loopback fake ntfy (one host, the public test
// topics, the auth mode DINGFY_CAPTURE_AUTH names) and returns deps
// whose HTTP client reaches only that fake: the poller and Check Login
// go through deps.client, so no http.DefaultTransport swap is needed
// and no real network is reachable. startCapture reads commands from
// the file DINGFY_CAPTURE_CMD names (read once here, polled from a
// goroutine so commands also run while a menu tracks), as the on-screen
// spike did (research/spike-code/spike_cmd_darwin.go.txt): the app
// captures its own windows and posts AppKit events to itself, so no
// Screen Recording or Accessibility grant is involved on the Mac mini.
//
//	capture <windowID> <png>     CGWindowListCreateImage of one of the app's own windows
//	button <png>                 the status item's button drawn by AppKit (cacheDisplayInRect)
//	trayclick left|right         mouse down+up posted to the status item's window
//	key <windowID> <chord>       key down+up posted to a window: "cmd+a", "escape", "right"
//	showpanel                    the panel under the placed status item (ShowAt PlaceBottom)
//	settings                     Dingfy Settings, posted to the UI thread
//	dump                         the app's windows, to stderr

import (
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/nsgo-dev/nsgo/apple"
	"github.com/nsgo-dev/nsgo/core"
)

// captureFakeToken and captureFakePassword are the obvious fakes the
// capture runs' seeded host carries (DOD-4): never real credentials.
const (
	captureFakeToken    = "tk_fake_capture"
	captureFakePassword = "fake-password"
	captureFakeUser     = "fake-user"
)

// captureAuthMode and captureCmdPath are the env vars captureDeps read
// for this run (DINGFY_CAPTURE_AUTH, DINGFY_CAPTURE_CMD); startCapture
// reuses captureCmdPath without re-reading the environment.
var (
	captureAuthMode string
	captureCmdPath  string
)

var captureFakeOnce sync.Once
var captureFakeURL string

// captureLog writes one capture-build log line to stderr; capture.sh
// redirects the app's stderr to a per-run log and greps these lines.
func captureLog(event string, kv ...any) {
	var b strings.Builder
	b.WriteString("dingfy-capture event=")
	b.WriteString(event)
	for i := 0; i+1 < len(kv); i += 2 {
		fmt.Fprintf(&b, " %v=%v", kv[i], kv[i+1])
	}
	fmt.Fprintln(os.Stderr, b.String())
}

// captureTransport reaches only loopback hosts, through a plain
// transport with no proxy: the capture build can poll its fake ntfy
// and nothing else on the machine.
type captureTransport struct{ base http.RoundTripper }

func (t *captureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if !captureIsLoopback(r.URL.Host) {
		return nil, fmt.Errorf("dingfy capture: only the loopback fake ntfy is reachable, host %s", r.URL.Host)
	}
	return t.base.RoundTrip(r)
}

func captureIsLoopback(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// captureFakeServer starts the one loopback fake ntfy every capture
// run in this process polls: 200 with no message, so the panel reads
// Connected and nothing is ever notified. Baseline polls (poll=1) answer
// at once; streams (no poll=1, not Check Login's since=latest) hold open
// until the poller goes away, as a real ntfy stream does.
func captureFakeServer() string {
	captureFakeOnce.Do(func() {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captureLog("fake-ntfy", "path", r.URL.RequestURI())
			w.WriteHeader(http.StatusOK)
			q := r.URL.Query()
			if q.Get("poll") == "" && q.Get("since") != "latest" {
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
				<-r.Context().Done()
			}
		}))
		captureFakeURL = srv.URL
	})
	return captureFakeURL
}

// captureConfig is the seeded config of a capture run: one host (the
// loopback fake) with the public test topics, in the auth mode asked.
func captureConfig(server, mode string) Config {
	auth := Auth{Mode: "none"}
	switch mode {
	case "token":
		auth = Auth{Mode: "token", Token: captureFakeToken}
	case "basic":
		auth = Auth{Mode: "basic", Username: captureFakeUser, Password: captureFakePassword}
	}
	return Config{Hosts: []Host{{
		Server: server,
		Topics: []string{"alerts", "builds", "deploys"},
		Auth:   auth,
	}}}
}

// captureDeps reads the capture env vars for this run, seeds the fake
// config in storage (start reads it as its config right after), and
// returns base with its client replaced by the loopback-only one. It
// is idempotent, as start calls it again on the deps it is given.
func captureDeps(app *core.Scope, base deps) deps {
	captureAuthMode = os.Getenv("DINGFY_CAPTURE_AUTH")
	switch captureAuthMode {
	case "none", "token", "basic":
	default:
		captureAuthMode = "none"
	}
	captureCmdPath = os.Getenv("DINGFY_CAPTURE_CMD")

	server := captureFakeServer()
	if app != nil {
		if b, err := json.Marshal(captureConfig(server, captureAuthMode)); err == nil {
			app.Storage().SetItem("config", string(b))
		}
	}
	out := base
	client := http.Client{Transport: &captureTransport{base: &http.Transport{Proxy: nil}}}
	if base.client != nil {
		client.Timeout = base.client.Timeout
		client.Jar = base.client.Jar
		client.CheckRedirect = base.client.CheckRedirect
	}
	out.client = &client
	captureLog("deps", "auth", captureAuthMode, "server", server, "cmd", captureCmdPath)
	return out
}

type captureCGPoint struct{ X, Y float64 }
type captureCGSize struct{ W, H float64 }
type captureCGRect struct {
	Origin captureCGPoint
	Size   captureCGSize
}

var captureCG struct {
	once        sync.Once
	createImage func(r captureCGRect, listOption, windowID, imageOption uint32) uintptr
	width       func(img uintptr) uintptr
	height      func(img uintptr) uintptr
	bytesPerRow func(img uintptr) uintptr
	bitsPerPix  func(img uintptr) uintptr
	bitmapInfo  func(img uintptr) uint32
	provider    func(img uintptr) uintptr
	copyData    func(p uintptr) uintptr
	bytePtr     func(d uintptr) unsafe.Pointer
	length      func(d uintptr) int
	release     func(cf uintptr)
}

func captureLoadCG() {
	captureCG.once.Do(func() {
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			captureLog("cg-load-error", "err", err.Error())
			return
		}
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			captureLog("cg-load-error", "err", err.Error())
			return
		}
		purego.RegisterLibFunc(&captureCG.createImage, cg, "CGWindowListCreateImage")
		purego.RegisterLibFunc(&captureCG.width, cg, "CGImageGetWidth")
		purego.RegisterLibFunc(&captureCG.height, cg, "CGImageGetHeight")
		purego.RegisterLibFunc(&captureCG.bytesPerRow, cg, "CGImageGetBytesPerRow")
		purego.RegisterLibFunc(&captureCG.bitsPerPix, cg, "CGImageGetBitsPerPixel")
		purego.RegisterLibFunc(&captureCG.bitmapInfo, cg, "CGImageGetBitmapInfo")
		purego.RegisterLibFunc(&captureCG.provider, cg, "CGImageGetDataProvider")
		purego.RegisterLibFunc(&captureCG.copyData, cg, "CGDataProviderCopyData")
		purego.RegisterLibFunc(&captureCG.bytePtr, cf, "CFDataGetBytePtr")
		purego.RegisterLibFunc(&captureCG.length, cf, "CFDataGetLength")
		purego.RegisterLibFunc(&captureCG.release, cf, "CFRelease")
	})
}

// captureWritePNG encodes a 32-bit CGImage (premultiplied alpha, either
// byte order) as a PNG file.
func captureWritePNG(img uintptr, path string) error {
	w, h := int(captureCG.width(img)), int(captureCG.height(img))
	bpr, bpp := int(captureCG.bytesPerRow(img)), int(captureCG.bitsPerPix(img))
	info := captureCG.bitmapInfo(img)
	if bpp != 32 || w == 0 || h == 0 {
		return os.ErrInvalid
	}
	data := captureCG.copyData(captureCG.provider(img))
	if data == 0 {
		return os.ErrInvalid
	}
	defer captureCG.release(data)
	n := captureCG.length(data)
	src := unsafe.Slice((*byte)(captureCG.bytePtr(data)), n)
	little := info&0x7000 == 0x2000 // kCGBitmapByteOrder32Little: B G R A in memory
	alphaFirst := info&0x1f == 2 || info&0x1f == 4 || info&0x1f == 6
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		row := src[y*bpr:]
		for x := range w {
			p := row[x*4 : x*4+4]
			var r, g, b, a byte
			switch {
			case little && alphaFirst:
				b, g, r, a = p[0], p[1], p[2], p[3]
			case alphaFirst:
				a, r, g, b = p[0], p[1], p[2], p[3]
			default:
				r, g, b, a = p[0], p[1], p[2], p[3]
			}
			o := out.PixOffset(x, y)
			out.Pix[o], out.Pix[o+1], out.Pix[o+2], out.Pix[o+3] = r, g, b, a
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, out)
}

// captureCaptureWindow captures one of the app's own windows, its
// shadow included, as WindowServer composites it.
func captureCaptureWindow(id uint32, path string) {
	captureLoadCG()
	if captureCG.createImage == nil {
		return
	}
	null := captureCGRect{Origin: captureCGPoint{X: math.Inf(1), Y: math.Inf(1)}}
	const includingWindow, bestResolution = 1 << 3, 1 << 3
	img := captureCG.createImage(null, includingWindow, id, bestResolution)
	if img == 0 {
		captureLog("capture-error", "window", id, "err", "CGWindowListCreateImage returned nil")
		return
	}
	defer captureCG.release(img)
	if err := captureWritePNG(img, path); err != nil {
		captureLog("capture-error", "window", id, "err", err.Error())
		return
	}
	captureLog("captured", "window", id, "path", path, "w", captureCG.width(img), "h", captureCG.height(img))
}

func captureSel(s string) objc.SEL { return objc.RegisterName(s) }

func captureNSString(s string) objc.ID {
	b := append([]byte(s), 0)
	return objc.ID(objc.GetClass("NSString")).Send(captureSel("stringWithUTF8String:"), unsafe.Pointer(&b[0]))
}

func captureNSApp() objc.ID {
	return objc.ID(objc.GetClass("NSApplication")).Send(captureSel("sharedApplication"))
}

func captureUptime() float64 {
	return objc.Send[float64](objc.ID(objc.GetClass("NSProcessInfo")).Send(captureSel("processInfo")), captureSel("systemUptime"))
}

func captureGoString(ns objc.ID) string {
	if ns == 0 {
		return ""
	}
	p := objc.Send[*byte](ns, captureSel("UTF8String"))
	if p == nil {
		return ""
	}
	var b []byte
	for i := uintptr(0); ; i++ {
		c := *(*byte)(unsafe.Add(unsafe.Pointer(p), i))
		if c == 0 {
			break
		}
		b = append(b, c)
	}
	return string(b)
}

// captureFindButton is the first subview of v (v included) whose class
// is an NSStatusBarButton, else 0.
func captureFindButton(v objc.ID) objc.ID {
	if v == 0 {
		return 0
	}
	if strings.Contains(captureGoString(v.Send(captureSel("className"))), "StatusBarButton") {
		return v
	}
	subs := v.Send(captureSel("subviews"))
	for j := range objc.Send[uint](subs, captureSel("count")) {
		if b := captureFindButton(subs.Send(captureSel("objectAtIndex:"), j)); b != 0 {
			return b
		}
	}
	return 0
}

// captureStatusButton is the status item's real button: macOS shows the
// item in a placed replicant window (image only, no button) beside the
// window that holds the NSStatusBarButton, so every status window is
// searched and the first button found wins.
func captureStatusButton() objc.ID {
	wins := captureNSApp().Send(captureSel("windows"))
	for i := range objc.Send[uint](wins, captureSel("count")) {
		w := wins.Send(captureSel("objectAtIndex:"), i)
		if captureGoString(w.Send(captureSel("className"))) != "NSStatusBarWindow" {
			continue
		}
		if b := captureFindButton(w.Send(captureSel("contentView"))); b != 0 {
			return b
		}
	}
	return 0
}

// captureStatusWindow returns the status item's placed
// NSStatusBarWindow (frame intersecting the primary screen) and any
// button under it. Its frame anchors showpanel under the item; tray
// clicks go to captureButtonWindow instead (the placed window can be
// a replicant holding only an image view, which never fires the
// button's action), and the button for drawing is
// captureStatusButton's.
func captureStatusWindow() (window, button objc.ID) {
	screens := objc.ID(objc.GetClass("NSScreen")).Send(captureSel("screens"))
	primary := objc.Send[captureCGRect](screens.Send(captureSel("objectAtIndex:"), uint(0)), captureSel("frame"))
	wins := captureNSApp().Send(captureSel("windows"))
	var fallback objc.ID
	for i := range objc.Send[uint](wins, captureSel("count")) {
		w := wins.Send(captureSel("objectAtIndex:"), i)
		if captureGoString(w.Send(captureSel("className"))) != "NSStatusBarWindow" {
			continue
		}
		if fallback == 0 {
			fallback = w
		}
		f := objc.Send[captureCGRect](w, captureSel("frame"))
		if f.Origin.X < primary.Size.W && f.Origin.X+f.Size.W > 0 && f.Origin.Y < primary.Size.H && f.Origin.Y+f.Size.H > 0 {
			window = w
			break
		}
	}
	if window == 0 {
		window = fallback
	}
	if window == 0 {
		return 0, 0
	}
	return window, captureFindButton(window.Send(captureSel("contentView")))
}

// captureButtonTree logs the view class tree of every status window's
// content view, for the button-error path when no NSStatusBarButton
// was found under the placed window.
func captureButtonTree() {
	wins := captureNSApp().Send(captureSel("windows"))
	for i := range objc.Send[uint](wins, captureSel("count")) {
		w := wins.Send(captureSel("objectAtIndex:"), i)
		if captureGoString(w.Send(captureSel("className"))) != "NSStatusBarWindow" {
			continue
		}
		captureLog("button-tree", "window", objc.Send[int](w, captureSel("windowNumber")))
		var walk func(v objc.ID, depth int)
		walk = func(v objc.ID, depth int) {
			if v == 0 || depth > 6 {
				return
			}
			captureLog("button-tree", "depth", depth, "class", captureGoString(v.Send(captureSel("className"))))
			subs := v.Send(captureSel("subviews"))
			for j := range objc.Send[uint](subs, captureSel("count")) {
				walk(subs.Send(captureSel("objectAtIndex:"), j), depth+1)
			}
		}
		walk(w.Send(captureSel("contentView")), 0)
	}
}

func captureCaptureButton(path string) {
	apple.OnMain(func() {
		button := captureStatusButton()
		if button == 0 {
			captureButtonTree()
			captureLog("button-error", "err", "no status item button")
			return
		}
		bounds := objc.Send[captureCGRect](button, captureSel("bounds"))
		rep := button.Send(captureSel("bitmapImageRepForCachingDisplayInRect:"), bounds)
		button.Send(captureSel("cacheDisplayInRect:toBitmapImageRep:"), bounds, rep)
		data := rep.Send(captureSel("representationUsingType:properties:"), uint(4), objc.ID(objc.GetClass("NSDictionary")).Send(captureSel("dictionary")))
		n := objc.Send[uint](data, captureSel("length"))
		p := objc.Send[unsafe.Pointer](data, captureSel("bytes"))
		if err := os.WriteFile(path, append([]byte(nil), unsafe.Slice((*byte)(p), n)...), 0o644); err != nil {
			captureLog("button-error", "err", err.Error())
			return
		}
		captureLog("button-captured", "path", path, "w", bounds.Size.W, "h", bounds.Size.H,
			"appearance", captureGoString(button.Send(captureSel("effectiveAppearance")).Send(captureSel("name"))))
	})
}

func capturePostMouse(window objc.ID, number int, kind uint, at captureCGPoint) {
	ev := objc.ID(objc.GetClass("NSEvent")).Send(
		captureSel("mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:"),
		kind, at, uint(0), captureUptime(), number, objc.ID(0), 0, 1, float32(1))
	captureNSApp().Send(captureSel("postEvent:atStart:"), ev, false)
}

// captureButtonWindow is the status window holding the real
// NSStatusBarButton. Tray clicks are posted to it: NSGo's tray action
// is the button's target, and events posted to the placed replicant
// window (image only) never reach it.
func captureButtonWindow() objc.ID {
	wins := captureNSApp().Send(captureSel("windows"))
	for i := range objc.Send[uint](wins, captureSel("count")) {
		w := wins.Send(captureSel("objectAtIndex:"), i)
		if captureGoString(w.Send(captureSel("className"))) != "NSStatusBarWindow" {
			continue
		}
		if captureFindButton(w.Send(captureSel("contentView"))) != 0 {
			return w
		}
	}
	return 0
}

// capturePlacedTrayBounds is the placed status item's frame in screen
// points (origin at the primary screen's top left, y down), for
// showing the panel under the item as a tray click would.
func capturePlacedTrayBounds() (core.Bounds, bool) {
	w, _ := captureStatusWindow()
	if w == 0 {
		return core.Bounds{}, false
	}
	screens := objc.ID(objc.GetClass("NSScreen")).Send(captureSel("screens"))
	primary := objc.Send[captureCGRect](screens.Send(captureSel("objectAtIndex:"), uint(0)), captureSel("frame"))
	f := objc.Send[captureCGRect](w, captureSel("frame"))
	return core.Bounds{
		Origin: core.Point{X: core.Points(f.Origin.X), Y: core.Points(primary.Size.H - f.Origin.Y - f.Size.H)},
		Size:   core.Size{Width: core.Points(f.Size.W), Height: core.Points(f.Size.H)},
	}, true
}

func captureTrayClick(right bool) {
	var window objc.ID
	var number int
	var center captureCGPoint
	apple.OnMain(func() {
		window = captureButtonWindow()
		if window == 0 {
			window, _ = captureStatusWindow()
		}
		if window == 0 {
			return
		}
		number = objc.Send[int](window, captureSel("windowNumber"))
		f := objc.Send[captureCGRect](window, captureSel("frame"))
		center = captureCGPoint{X: f.Size.W / 2, Y: f.Size.H / 2}
	})
	time.Sleep(50 * time.Millisecond)
	if window == 0 {
		captureLog("trayclick-error", "err", "no status item window")
		return
	}
	down, up := uint(1), uint(2)
	if right {
		down, up = 3, 4
	}
	apple.WithAutoreleasePool(func() {
		capturePostMouse(window, number, down, center)
		capturePostMouse(window, number, up, center)
	})
	captureLog("trayclick", "right", right, "window", number, "x", center.X, "y", center.Y)
}

var captureKeyCodes = map[string]struct {
	code  uint16
	chars string
}{
	"a": {0, "a"}, "c": {8, "c"}, "v": {9, "v"}, "x": {7, "x"}, "z": {6, "z"}, "w": {13, "w"}, "q": {12, "q"},
	",": {43, ","}, "comma": {43, ","}, "escape": {53, "\x1b"}, "return": {36, "\r"}, "tab": {48, "\t"},
	"right": {124, string(rune(0xF703))}, "left": {123, string(rune(0xF702))}, "b": {11, "b"},
}

// captureKey posts chord's down and up events to window number from
// this goroutine, as NSGo's own test host does, so keys also land
// while a menu tracks and holds the main queue.
func captureKey(number int, chord string) {
	parts := strings.Split(strings.ToLower(chord), "+")
	name := parts[len(parts)-1]
	k, ok := captureKeyCodes[name]
	if !ok {
		captureLog("key-error", "chord", chord)
		return
	}
	var flags uint
	for _, m := range parts[:len(parts)-1] {
		switch m {
		case "cmd":
			flags |= 1 << 20
		case "shift":
			flags |= 1 << 17
		case "alt":
			flags |= 1 << 19
		case "ctrl":
			flags |= 1 << 18
		}
	}
	apple.WithAutoreleasePool(func() {
		for _, kind := range []uint{10, 11} {
			// isARepeat and keyCode go on the stack, which Apple's arm64 ABI packs into one
			// word (repeat in its low byte, keyCode from its third) where purego gives each a
			// word: pack them as NSGo's apple.KeyEvent does, or keyCode arrives as 0 ("a").
			ev := objc.ID(objc.GetClass("NSEvent")).Send(
				captureSel("keyEventWithType:location:modifierFlags:timestamp:windowNumber:context:characters:charactersIgnoringModifiers:isARepeat:keyCode:"),
				kind, captureCGPoint{}, flags, captureUptime(), number, objc.ID(0), captureNSString(k.chars), captureNSString(k.chars),
				uint64(k.code)<<16)
			captureNSApp().Send(captureSel("postEvent:atStart:"), ev, false)
		}
	})
	captureLog("key", "window", number, "chord", chord)
}

// captureDumpWindows logs each NSWindow: class, number, level, frame
// from the primary screen's top left (y down), visibility and
// occlusion, then one closing marker line capture.sh waits for.
func captureDumpWindows(tag string) {
	apple.OnMain(func() {
		screens := objc.ID(objc.GetClass("NSScreen")).Send(captureSel("screens"))
		primary := objc.Send[captureCGRect](screens.Send(captureSel("objectAtIndex:"), uint(0)), captureSel("frame"))
		app := objc.ID(objc.GetClass("NSApplication")).Send(captureSel("sharedApplication"))
		wins := app.Send(captureSel("windows"))
		n := objc.Send[uint](wins, captureSel("count"))
		for i := range n {
			w := wins.Send(captureSel("objectAtIndex:"), i)
			f := objc.Send[captureCGRect](w, captureSel("frame"))
			top := primary.Size.H - f.Origin.Y - f.Size.H
			captureLog("nswindow", "tag", tag, "class", captureGoString(w.Send(captureSel("className"))),
				"number", objc.Send[int](w, captureSel("windowNumber")), "level", objc.Send[int](w, captureSel("level")),
				"x", f.Origin.X, "y", top, "w", f.Size.W, "h", f.Size.H,
				"visible", objc.Send[bool](w, captureSel("isVisible")),
				"occlusion", objc.Send[uint](w, captureSel("occlusionState")),
				"appearance", captureGoString(w.Send(captureSel("effectiveAppearance")).Send(captureSel("name"))))
		}
		captureLog("nsapp", "tag", tag, "appearance", captureGoString(app.Send(captureSel("effectiveAppearance")).Send(captureSel("name"))),
			"active", objc.Send[bool](app, captureSel("isActive")))
		captureLog("dump", "tag", tag, "windows", n)
	})
}

func captureRunCommand(app *core.Scope, m *model, f []string) {
	if len(f) == 0 {
		return
	}
	captureLog("cmd", "line", strings.Join(f, " "))
	arg := func(i int) string {
		if i < len(f) {
			return f[i]
		}
		return ""
	}
	num := func(s string) int { n, _ := strconv.Atoi(s); return n }
	switch f[0] {
	case "capture":
		captureCaptureWindow(uint32(num(arg(1))), arg(2))
	case "button":
		captureCaptureButton(arg(1))
	case "trayclick":
		captureTrayClick(arg(1) == "right")
	case "key":
		captureKey(num(arg(1)), arg(2))
	case "showpanel":
		app.Post(func() {
			if bounds, ok := capturePlacedTrayBounds(); ok {
				_ = m.panel.ShowAt(bounds, core.PlaceBottom)
			} else {
				m.panel.Show()
			}
		})
	case "settings":
		app.Post(func() { openSettings(app, m) })
	case "dump":
		captureDumpWindows("cmd")
	default:
		captureLog("cmd-error", "line", strings.Join(f, " "))
	}
}

// startCapture starts the command-file goroutine of the capture build:
// the path captureDeps read from DINGFY_CAPTURE_CMD at startup, polled
// until the process ends. Without a path (the route A target tests) it
// does nothing.
func startCapture(app *core.Scope, m *model) {
	if captureCmdPath == "" || app == nil || m == nil {
		return
	}
	path := captureCmdPath
	go func() {
		for {
			time.Sleep(150 * time.Millisecond)
			data, err := os.ReadFile(path)
			if err != nil || len(data) == 0 {
				continue
			}
			os.Remove(path)
			for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
				captureRunCommand(app, m, strings.Fields(line))
			}
		}
	}()
	captureLog("commands", "path", path)
}
