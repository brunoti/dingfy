# Dingfy

[![Build](https://github.com/brunoti/dingfy/actions/workflows/build.yml/badge.svg)](https://github.com/brunoti/dingfy/actions/workflows/build.yml)
[![Release](https://github.com/brunoti/dingfy/actions/workflows/release.yml/badge.svg)](https://github.com/brunoti/dingfy/actions/workflows/release.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

<p align="center">
  <img src="docs/screenshots/menu.png" alt="Dingfy status item menu" width="220">
</p>

**Every ntfy message, right where you need it — in your macOS menu bar.**

Dingfy is a small native menu-bar app that listens to [ntfy](https://ntfy.sh) topics across any number of servers and shows a macOS notification for each new message, titled by the message title (falling back to the topic when a message has no title). No Dock icon, no clutter.

## Why Dingfy

- **Nothing to babysit.** It checks each host quietly in the background every 30 seconds and respects ntfy.sh's public rate limit.
- **Actually native.** Dingfy is a template status item with its count in the menu bar, rendered from the system template image so it follows macOS light and dark appearance automatically.
- **One glance is enough.** The status item carries the total count; the panel carries per-topic counts and the latest message.
- **Two clicks, two surfaces.** A primary click opens the panel on the system material; a secondary click opens the native menu.
- **Many hosts, many topics, one request per host.** Add any number of ntfy servers, each with its own topics; Dingfy subscribes to a host's topics in a single request, staying under public rate limits.
- **Works with private topics.** Each host has its own login: no auth, an ntfy access token, or username/password, with a per-host **Check Login** button.
- **Yours to configure.** Settings apply at once — there is no Save button to remember. Preferences persist locally.

## Screenshots

| Menu | Panel | Settings |
| :---: | :---: | :---: |
| <img src="docs/screenshots/menu.png" alt="Dingfy menu" width="220"> | <img src="docs/screenshots/panel.png" alt="Dingfy panel" width="300"> | <img src="docs/screenshots/settings.png" alt="Dingfy settings" width="300"> |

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

### Requirements

macOS 14+, Go 1.27.4+ and [NSGo](https://github.com/nsgo-dev/nsgo) 0.5.0.

## Using it

The menu bar shows the template status item with the total number of unread messages as its count title.

- **Primary click** opens the panel on the system material, anchored under the status item. The panel shows connection status, the subscriptions list with a per-topic count for each topic, and the last message for the selected topic. Move through the subscriptions list with the arrow keys. The panel rebuilds whenever the configuration changes, so host, topic and credential edits show up immediately. Press Esc or ⌘W to close it.
- **Secondary click** opens the native menu: **Open Dingfy**, each subscription (with a checkmark beside the selected one), **Settings… ⌘,** and **Quit ⌘Q**.

Open Settings with **Settings… ⌘,** from the menu or the panel. Settings is a grouped-form window that applies at once — every edit takes effect immediately, and there is no Save button:

- **General:** the native **Launch at login** switch.
- **Hosts:** the hosts list with its `+` and `−` buttons; select a host to edit it below.
- **Server:** that host's server URL (default `https://ntfy.sh`).
- **Topics:** the topics list for the selected host, with its own `+` and `−` buttons and one topic per row.
- **Authentication:** the Authentication pop-up offers None/Token/Basic, followed by that host's credential fields and a **Check Login** button that verifies them against that host.

Publish to a topic — `curl -d "hello" https://ntfy.sh/dingfy-test` — and the count, panel and notification update together. Each notification is titled by the message title, or by the topic when the message carries no title.

Credentials are stored in the app's local storage, masked in the UI and never logged. They are not stored in the system keychain.

### Polling and rate limits

Dingfy uses ntfy's one-shot JSON endpoint every 30 seconds per host, staying well under the public 60-requests-per-5-minutes limit. On HTTP 429 that host waits for the server's `Retry-After` value while the others keep working. Changing any host, topic or credential resets the counters and starts a fresh baseline so old messages are not replayed. Settings from earlier single-server versions are migrated automatically.

## Development

```sh
go build ./...            # verify the Go sources
go vet ./...              # static checks
go test ./...             # headless nsgotest UI tests plus unit tests
nsgo dev                  # run with hot reload
nsgo build -target macos_arm64 -installers=false
```

The `dingfycapture` build tag and `tools/capture/` produce the screenshots in `docs/screenshots/`: `tools/capture/capture.sh` launches a tagged capture build on screen, photographs the menu, panel and Settings, and writes the PNGs plus a `manifest.txt` naming the commit they were captured from.

Every push to `main` runs the [build workflow](.github/workflows/build.yml) and uploads the app bundle as an artifact. Pushing a `v*` tag runs the [release workflow](.github/workflows/release.yml), which builds, zips and publishes a GitHub release automatically.

## License

MIT — see [LICENSE](LICENSE).
