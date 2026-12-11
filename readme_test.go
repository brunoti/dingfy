package main

import (
	"os"
	"strings"
	"testing"
)

// DING-1.AC-22: Given README.md, then it embeds docs/screenshots/menu.png,
// panel.png and settings.png and those files exist.
func TestReadmeScreenshots(t *testing.T) {
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}
	text := string(readme)

	for _, path := range []string{
		"docs/screenshots/menu.png",
		"docs/screenshots/panel.png",
		"docs/screenshots/settings.png",
		"docs/assets/icon-1024.png",
		"assets/Icon.png",
		"docs/design-system.png",
	} {
		if !strings.Contains(text, path) {
			t.Errorf("README.md does not embed %s", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		if len(data) == 0 {
			t.Errorf("%s is empty", path)
			continue
		}
		pngMagic := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
		if len(data) < len(pngMagic) || string(data[:len(pngMagic)]) != string(pngMagic) {
			t.Errorf("%s is not a PNG file", path)
		}
	}
}

// DING-1.AC-22: Given README.md, then Why Dingfy, Using it, Requirements and
// Development describe the template status item, the panel and its list,
// Settings applying at once, ⌘, and NSGo 0.5.0 with Go 1.27.4, and no Auth
// cycling, Save button, + Add host or Send test notification is left.
func TestReadmeText(t *testing.T) {
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}
	text := string(readme)

	required := []string{
		// Hero / Screenshots show all three surfaces.
		"docs/screenshots/menu.png",
		"docs/screenshots/panel.png",
		"docs/screenshots/settings.png",
		// Template status item with count; primary click panel, secondary click menu.
		"template status item",
		"primary click",
		"secondary click",
		"panel on the system material",
		"native menu",
		// Secondary-click menu contents and shortcuts.
		"Open Dingfy",
		"Settings… ⌘,",
		"Quit ⌘Q",
		// Panel subscriptions list, arrow keys, rebuild on config change.
		"subscriptions list",
		"arrow keys",
		"rebuilds",
		// Notifications titled by message title/topic.
		"titled by the message title",
		// Grouped-form Settings applying at once.
		"apply at once",
		"hosts list",
		"Authentication pop-up",
		"None/Token/Basic",
		"topics list",
		"Check Login",
		"Launch at login",
		// Requirements.
		"macOS 14+",
		"Go 1.27.4+",
		"NSGo",
		"0.5.0",
		// Development.
		"go build ./...",
		"go vet ./...",
		"go test ./...",
		"headless nsgotest UI tests",
		"nsgo dev",
		"nsgo build -target macos_arm64 -installers=false",
		"dingfycapture",
		"tools/capture/",
		// Credentials statement stays true.
		"not stored in the system keychain",
	}
	for _, phrase := range required {
		if !strings.Contains(text, phrase) {
			t.Errorf("README.md is missing required phrase %q", phrase)
		}
	}

	// Stale wording from the pre-restyle UI must be gone. The sole tolerated
	// use of "Save" is the explicit negation "no Save button", which documents
	// that Settings has no Save button; any other "Save" fails.
	stripped := strings.ReplaceAll(text, "no Save button", "")
	for _, stale := range []string{
		"cycle",
		"tap **Auth**",
		"Auth** to cycle",
		"Save",
		"+ Add host",
		"Send test notification",
	} {
		if strings.Contains(stripped, stale) {
			t.Errorf("README.md still contains stale wording %q", stale)
		}
	}
}
