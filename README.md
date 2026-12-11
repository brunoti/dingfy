<p align="center">
  <img src="docs/assets/icon-1024.png" alt="Dingfy app icon" width="160">
</p>

<h1 align="center">Dingfy</h1>

<p align="center"><strong>Every ntfy message, right where you need it — in your macOS menu bar.</strong></p>

<p align="center">
  <a href="https://github.com/brunoti/dingfy/actions/workflows/build.yml"><img src="https://github.com/brunoti/dingfy/actions/workflows/build.yml/badge.svg" alt="Build"></a>
  <a href="https://github.com/brunoti/dingfy/actions/workflows/release.yml"><img src="https://github.com/brunoti/dingfy/actions/workflows/release.yml/badge.svg" alt="Release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue.svg" alt="License: MIT"></a>
</p>
<p align="center">
  <img src="https://img.shields.io/badge/macOS-14%2B-11182A" alt="macOS 14+">
  <img src="https://img.shields.io/badge/Go-1.27.4%2B-00ADD8" alt="Go 1.27.4+">
  <img src="https://img.shields.io/badge/NSGo-0.5.0-FF9F0A" alt="NSGo 0.5.0">
</p>

Dingfy is a small native menu-bar app that listens to [ntfy](https://ntfy.sh) topics across any number of servers and shows a macOS notification for each new message, titled by the message title (falling back to the topic when a message has no title). No Dock icon, no clutter.

## Features

- **Template tray bell with count.** The menu bar shows the template status item with the total number of unread messages as its count title, rendered from the system template image so it follows macOS light and dark appearance automatically.
- **Native menus.** A secondary click opens the native menu — **Open Dingfy**, each subscription (with a checkmark beside the selected one), **Settings… ⌘,** and **Quit ⌘Q**.
- **Popover panel.** A primary click opens the panel on the system material, anchored under the status item: connection status, the subscriptions list with a per-topic count for each topic, and the last message for the selected topic.
- **Subscriptions list.** Move through the subscriptions list with the arrow keys. The panel rebuilds whenever the configuration changes, so host, topic and credential edits show up immediately.
- **Settings that apply at once.** Settings is a grouped-form window where every edit takes effect immediately — there is no Save button to remember. Preferences persist locally.
- **Many hosts, many topics.** Add any number of ntfy servers, each with its own topics and its own login: no auth, an ntfy access token, or username/password, with a per-host **Check Login** button.
- **Notifications titled by the message title**, or by the topic when the message carries no title.

## Screenshots

| Menu | Panel | Settings |
| :---: | :---: | :---: |
| <img src="docs/screenshots/menu.png" alt="Dingfy menu" width="220"> | <img src="docs/screenshots/panel.png" alt="Dingfy panel" width="300"> | <img src="docs/screenshots/settings.png" alt="Dingfy settings" width="300"> |

## Design

Dingfy follows a real-morphic glass-and-metal style: layered frosted acrylic, polished silver, and a luminous amber accent on a deep indigo base.

<p align="center">
  <img src="docs/design-system.png" alt="Dingfy design system board" width="900">
</p>

### Palette

| Colour | Hex | Role |
| --- | --- | --- |
| Midnight Slate | `#11182A` | Deepest base |
| Deep Indigo | `#1A2846` | Satin icon base, `#11182A` to `#1A2846` |
| Frosted Acrylic | `#CBD5E1` | Translucent cards |
| Brushed Nickel | `#E2E8F0` | Silver bell emblem |
| Amber Glow | `#FF9F0A` | Luminous notification badge |

### Materials and principles

- **Frosted glass** — thick refraction with chamfered edge highlights.
- **Polished nickel** — specular reflection and physical relief.
- **Luminous amber** — subsurface glass glow with volumetric warmth.
- **Satin indigo** — deep matte metal with a fine specular rim.
- **Real-morphism** — skeuomorphic, tactile surfaces.
- **Tactile translucency** — layered translucent acrylic you can almost touch.
- **Volumetric lighting** — warm glow from the amber badge.
- **Ambient depth** — soft shadows and layered depth throughout.
The bundled 1024×1024 app icon lives at `assets/Icon.png`.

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

## Requirements

macOS 14+, Go 1.27.4+ and [NSGo](https://github.com/nsgo-dev/nsgo) 0.5.0.

## Connection and rate limits

Dingfy keeps one connection per host and reconnects with `since=<last id>`, so a reconnect resumes from the last message instead of replaying the backlog, staying well under ntfy.sh's public rate limits. On HTTP 429 that host waits for the server's `Retry-After` value while the others keep working. Changing any host, topic or credential resets the counters and starts a fresh baseline so old messages are not replayed. Settings from earlier single-server versions are migrated automatically.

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
