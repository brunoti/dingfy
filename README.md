# Dingfy

A tiny native macOS menu-bar app that listens to an [ntfy.sh](https://ntfy.sh) topic and shows a notification for every message. Built with [NSGo](https://github.com/nsgo-dev/nsgo) in Go.

The bell lives in the menu bar. Click it for a panel anchored below the icon; right-click for Settings, Copy topic and Quit. The panel follows macOS light/dark appearance automatically and uses native system fonts.

## Features

- Menu-bar status item with a bell and a live message counter.
- Anchored panel with last message, title, time, connection status and retries.
- Native macOS notifications for each new message.
- Settings window: ntfy server, topic and launch-at-login, persisted locally.
- Polling every 30 seconds to stay within ntfy.sh's public rate limit (60 requests / 5 min); `Retry-After` is respected on HTTP 429.
- No Dock icon.

## Requirements

- macOS 14+
- Go 1.27.3+
- NSGo 0.4.0 (`brew install nsgo-dev/tap/nsgo`)

## Build

```sh
nsgo build -target macos_arm64 -installers=false
open dist/dingfy-0.1.0-macos_arm64/Dingfy.app
```

For development with hot reload:

```sh
nsgo dev
```

## Configuration

Use **Settings…** in the tray menu. Defaults are `https://ntfy.sh` and topic `dingfy-test`. Values are stored in the app's native storage. Changing the server or topic resets the counter and starts a fresh baseline so old messages are not replayed.

## License

MIT — see [LICENSE](LICENSE).
