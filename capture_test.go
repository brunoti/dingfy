package main

import (
	"go/build"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// captureDir is the package directory holding the capture files, found
// from this test's own source path so the build-context checks read the
// files on disk wherever the test binary runs from.
func captureDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller(0) gave no source file")
	}
	return filepath.Dir(file)
}

// captureCtx is a darwin build context carrying exactly tags: the
// default context with no tags (nil), or the dingfycapture context.
func captureCtx(tags []string) build.Context {
	ctx := build.Default
	ctx.BuildTags = tags
	ctx.GOOS = "darwin"
	ctx.GOARCH = runtime.GOARCH
	return ctx
}

// captureIncluded reports whether name, read from disk in dir, is
// included by ctx (go/build MatchFile over the file's build constraint
// and GOOS filename suffix).
func captureIncluded(t *testing.T, dir, name string, tags []string) bool {
	t.Helper()
	ctx := captureCtx(tags)
	included, err := ctx.MatchFile(dir, name)
	if err != nil {
		t.Fatalf("go/build MatchFile(%s): %v", name, err)
	}
	return included
}

// TestCaptureBuildContext covers DING-1.AC-23's build-context half: the
// capture code compiles only under the dingfycapture tag, so a release
// build without tags contains no screenshot or test hook.
func TestCaptureBuildContext(t *testing.T) {
	t.Run("DING-1.AC-23: Given the default build context with no tags (go/build), then capture_darwin.go and capture_target_test.go are excluded and capture_off.go is included; given the dingfycapture tag, then the reverse", func(t *testing.T) {
		dir := captureDir(t)
		var missing []string
		for _, name := range []string{"capture_darwin.go", "capture_off.go", "capture_target_test.go"} {
			if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
				missing = append(missing, name)
			}
		}
		if len(missing) > 0 {
			t.Fatalf("capture files not written yet: %s (want capture_darwin.go, capture_off.go and capture_target_test.go in %s)", strings.Join(missing, ", "), dir)
		}

		cases := []struct {
			name string
			tags []string
			want map[string]bool
		}{
			{"default context, no tags", nil, map[string]bool{
				"capture_darwin.go":      false,
				"capture_off.go":         true,
				"capture_target_test.go": false,
			}},
			{"dingfycapture tag", []string{"dingfycapture"}, map[string]bool{
				"capture_darwin.go":      true,
				"capture_off.go":         false,
				"capture_target_test.go": true,
			}},
		}
		for _, tc := range cases {
			for name, want := range tc.want {
				if got := captureIncluded(t, dir, name, tc.tags); got != want {
					t.Errorf("%s: %s included=%v, want %v", tc.name, name, got, want)
				}
			}
		}
	})
}
