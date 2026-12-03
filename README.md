# Dingfy

[![Build](https://github.com/brunoti/dingfy/actions/workflows/build.yml/badge.svg)](https://github.com/brunoti/dingfy/actions/workflows/build.yml)
[![Release](https://github.com/brunoti/dingfy/actions/workflows/release.yml/badge.svg)](https://github.com/brunoti/dingfy/actions/workflows/release.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

<p align="center">
  <img src="docs/screenshots/panel.png" alt="Dingfy panel showing a live ntfy inbox" width="320">
</p>

**Every ntfy message, right where you need it — in your macOS menu bar.**

Dingfy is a small native menu-bar app that listens to [ntfy](https://ntfy.sh) topics across any number of servers and shows a macOS notification for each new message. Click the bell for a live panel with the latest message, connection status and a running counter. No Dock icon, no clutter.

## Why Dingfy

- **Nothing to babysit.** It polls quietly in the background and respects ntfy.sh's public rate limit.
- **Actually native.** A real status item and an anchored panel that follows macOS light and dark appearance, with system fonts.
- **One glance is enough.** The bell carries the total count; the panel carries per-topic counts and the latest message.
- **Many hosts, many topics, one request per host.** Add any number of ntfy servers, each with its own topics; Dingfy subscribes to a host's topics in a single poll, staying under public rate limits.
- **Works with private topics.** Each host has its own login: an ntfy access token or username/password, with a per-host **Check login** button.
- **Yours to configure.** Add and remove hosts, edit their topics and credentials, and set launch-at-login in Settings. Preferences persist locally.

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
2. Each host card has a server URL (default `https://ntfy.sh`) and one topic per line (default `dingfy-test`). Use **+ Add host** for more servers and **Remove** to drop one.
3. For protected topics, tap **Auth** to cycle None → Token → Basic, enter that host's credentials, then press **Check login** to verify them.
4. Press **Save**. Publish to a topic — `curl -d "hello" https://ntfy.sh/dingfy-test` — and the bell count, panel and notification update together.

Click a topic in the panel to see its last message; with several hosts, each topic shows its server. Right-click the bell for **Open Dingfy**, each subscription, **Settings…** and **Quit Dingfy**. The panel closes when it loses focus.

Credentials are stored in the app's local storage, masked in the UI and never logged. They are not stored in the system keychain.

### Polling and rate limits

Dingfy uses ntfy's one-shot JSON endpoint every 30 seconds per host, staying well under the public 60-requests-per-5-minutes limit. On HTTP 429 that host waits for the server's `Retry-After` value while the others keep polling. Changing any host, topic or credential resets the counters and starts a fresh baseline so old messages are not replayed. Settings from earlier single-server versions are migrated automatically.

## Development

```sh
go build ./...            # verify the Go sources
nsgo dev                  # run with hot reload
```

Every push to `main` runs the [build workflow](.github/workflows/build.yml) and uploads the app bundle as an artifact. Pushing a `v*` tag runs the [release workflow](.github/workflows/release.yml), which builds, zips and publishes a GitHub release automatically.

## License

MIT — see [LICENSE](LICENSE).
