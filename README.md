# Dingfy

[![Build](https://github.com/brunoti/dingfy/actions/workflows/build.yml/badge.svg)](https://github.com/brunoti/dingfy/actions/workflows/build.yml)
[![Release](https://github.com/brunoti/dingfy/actions/workflows/release.yml/badge.svg)](https://github.com/brunoti/dingfy/actions/workflows/release.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

<p align="center">
  <img src="docs/screenshots/panel.png" alt="Dingfy panel showing a live ntfy inbox" width="320">
</p>

**Every ntfy message, right where you need it — in your macOS menu bar.**

Dingfy is a small native menu-bar app that listens to an [ntfy.sh](https://ntfy.sh) topic and shows a macOS notification for each new message. Click the bell for a live panel with the latest message, connection status and a running counter. No Dock icon, no clutter.

## Why Dingfy

- **Nothing to babysit.** It polls quietly in the background and respects ntfy.sh's public rate limit.
- **Actually native.** A real status item and an anchored panel that follows macOS light and dark appearance, with system fonts.
- **One glance is enough.** The bell carries the total count; the panel carries per-topic counts and the latest message.
- **Many topics, one request.** Add as many ntfy topics as you like; Dingfy subscribes to all of them in a single poll, staying under ntfy.sh's rate limit.
- **Works with private topics.** Sign in with an ntfy access token or username/password, and check the login before saving.
- **Yours to configure.** Change the server, topics, credentials and launch-at-login in Settings. Preferences persist locally.

## Screenshots

| Panel | Settings |
| :---: | :---: |
| <img src="docs/screenshots/panel.png" alt="Dingfy panel" width="300"> | <img src="docs/screenshots/settings.png" alt="Dingfy settings" width="300"> |

## Install

Download the latest macOS arm64 build from [Releases](https://github.com/brunoti/dingfy/releases), unzip it, and move `Dingfy.app` to your Applications folder.

Build it yourself:

```sh
brew install nsgo-dev/tap/nsgo
git clone https://github.com/brunoti/dingfy.git
cd dingfy
nsgo build -target macos_arm64 -installers=false
open dist/*/Dingfy.app
```

Requirements: macOS 14+, Go 1.27.3+ and [NSGo](https://github.com/nsgo-dev/nsgo) 0.4.0.

## Using it

1. Open **Settings…** from the tray menu.
2. Set your ntfy server (default `https://ntfy.sh`) and one topic per line (default `dingfy-test`).
3. For protected topics, tap **Auth** to cycle None → Token → Basic, enter the credentials, then press **Check login** to verify them.
4. Press **Save**. Publish to a topic — `curl -d "hello" https://ntfy.sh/dingfy-test` — and the bell count, panel and notification update together.

Click a topic in the panel to see its last message. Right-click the bell for **Open Dingfy**, each topic, **Settings…** and **Quit Dingfy**. The panel closes when it loses focus.

Credentials are stored in the app's local storage, masked in the UI and never logged. They are not stored in the system keychain.

### Polling and rate limits

Dingfy uses ntfy.sh's one-shot JSON endpoint every 30 seconds, staying under the public 60-requests-per-5-minutes limit. On HTTP 429 it waits for the server's `Retry-After` value. Changing the server or topic resets the counter and starts a fresh baseline so old messages are not replayed.

## Development

```sh
go build ./...            # verify the Go sources
nsgo dev                  # run with hot reload
```

Every push to `main` runs the [build workflow](.github/workflows/build.yml) and uploads the app bundle as an artifact. Pushing a `v*` tag runs the [release workflow](.github/workflows/release.yml), which builds, zips and publishes a GitHub release automatically.

## License

MIT — see [LICENSE](LICENSE).
