# Anker Hub

[![ci](https://github.com/rawnly/ankerdock/actions/workflows/ci.yml/badge.svg)](https://github.com/rawnly/ankerdock/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/rawnly/ankerdock)](https://github.com/rawnly/ankerdock/releases/latest)

A macOS menu bar app for the **Anker Desktop USB-C Hub (A210C)**, written in Go with [MyGo](https://github.com/egoist/mygo) native UI. It talks to the hub's own control port, so Anker's software is not needed.

<img src="assets/screenshots/status.png" width="230" alt="Status tab: power, displays, ports and the Ethernet speed test"> <img src="assets/screenshots/screen.png" width="230" alt="Screen tab: the picture the hub shows, brightness and quiet hours"> <img src="assets/screenshots/slideshow.png" width="230" alt="Slideshow tab with pictures on the hub">

<img src="assets/screenshots/monitor.png" width="230" alt="Monitor tab with resolution and refresh rate"> <img src="assets/screenshots/focus.png" width="230" alt="Focus tab with the timer"> <img src="assets/screenshots/settings.png" width="230" alt="Settings: language, screen-off time, eye-care reminder">

## What it does

Click the menu bar icon for a rounded panel, as tall as the tab it shows and no taller, with four tabs:

- **Status** — charger, laptop and hub power, the connected monitors, and the speed of each USB port. With the network linked, a **Speed test** measures the hub's Ethernet port with `networkQuality`.
- **Screen** — the screensaver image the hub shows, or a slideshow:
  - *Image*: choose a PNG, JPEG, GIF or WebP; the app crops it to 4:3, frames it like Anker's app and sends it. Delete it, turn the screensaver on or off, set the brightness.
  - *Quiet hours*: on the Screen tab, in the card under the picture. A daily window, including overnight, when the dock screensaver stays off. Optional: dim the dock to 20%, its lowest brightness, and put both back when the window ends. This runs only while Anker Hub is open.
  - *Slideshow*: keep up to 8 pictures on this Mac, send them to the hub's carousel, and let the hub rotate them every 3 s to 1 h.
- **Monitor** — resolution, refresh rate, and which screen is main or a mirror, for each monitor on the hub.
- **Focus** — the focus timer: length, time left, start.

The footer says what the hub is doing — a dot with **Connected** or **Offline**, and the firmware — beside round buttons for refreshing, the hub's settings and quitting. The gear opens the same settings: language, screen-off time, the eye-care reminder, the edition, and factory reset.

| Key | |
|---|---|
| ⌘R | refresh now |
| ⌘, | the hub's settings |
| ⌘Q | quit |
| Esc | close the settings, then the panel |

## Install

Grab the latest `.dmg` from [Releases](https://github.com/rawnly/ankerdock/releases/latest), open it and drag **Anker Hub** into Applications.

The app is ad hoc signed, not notarized, so the first launch is right-click → **Open**.

## Requirements

- macOS 13 or later on Apple silicon.
- An Anker Desktop USB-C Hub (A210C), plugged in over USB-C.
- To build: Go 1.27+ and the Xcode command line tools. The display settings use CoreGraphics through cgo, so builds need `CGO_ENABLED=1` (which the `mise` tasks set).
- Quit **Anker Dock Manager** while using this app: only one app can hold the hub's control port.

## Build and run

Building locally makes the same app the release job does: `mise run open` packages it into `build/darwin-arm64`. Pushing a tag like `v0.1.0` runs `.github/workflows/release.yml`, which checks the tag against `mygo.json`, tests, builds, and publishes the disk image with generated notes.

```sh
git clone https://github.com/rawnly/ankerdock.git
cd ankerdock

mise run open     # build "build/darwin-arm64/Anker Hub.app" and open it
mise run dev      # run from source with live reload
```

Without [mise](https://mise.jdx.dev):

```sh
CGO_ENABLED=1 go tool mygo build
open "build/darwin-arm64/Anker Hub.app"
```

| `mise run …` | |
|---|---|
| `dev` | run with live reload |
| `build` | package `build/darwin-arm64/Anker Hub.app` and a `.dmg` |
| `open` | build, then open the app |
| `test` | vet and the unit tests (fake hub, headless view) |
| `shot` | capture every tab of the panel to `build/shots`, with its size, then quit |
| `live` | on the plugged-in hub: set and restore brightness; upload a test screensaver, read it back, delete it and restore yours |

## Tests

`mise run test` runs `go vet` and the unit tests: a fake hub answers the frames a real one was captured sending, and the panel is rendered headless.

The tests that touch the hub skip unless asked, and each puts back what it changed:

```sh
ANKER_LIVE=1 go test -run 'TestLive$|TestLiveReminder' -v ./...
```

`TestLiveSlideshow` rewrites the hub's carousel and restores your picture afterwards; `TestLiveScreensaver` does the same for a single image.

`SNAP_DIR=/tmp go test -run Snapshot` renders every tab from the live hub to PNGs.

`mise run shot` is how the screenshots above were made: it opens the panel, writes a PNG and the size of every tab to `build/shots`, and quits. Only a real flyout measures the view's height, so it is also how the panel's size per tab is checked — and `layout_test.go` squeezes the view (368×360 down to 280×480) to check that every tab keeps its controls in sight.

## How it works

The hub exposes a CDC serial port (`/dev/cu.usbmodem*`, USB `291a:010c`) that Anker's own apps drive with short binary commands. [PROTOCOL.md](PROTOCOL.md) documents it, recovered by reading Anker Dock Manager Web and the desktop app. One goroutine owns the port: it polls every second and runs the UI's commands in order.

Two features do not involve the hub at all. Monitor settings are macOS's own, applied with CoreGraphics and matched to the hub's monitors by EDID id, so they last until you log out. The slideshow's pictures are kept on this Mac, because the hub can only count what it stores, not list it.

Deliberately not implemented: firmware updates and the VALORANT theme skins. Both rewrite the hub's memory, so the app points you at Anker's software instead.

## Files

| File | |
|---|---|
| `dock.go` | the serial protocol: framing and decoding |
| `screensaver.go` | preparing images, upload, download, select, delete, the slideshow |
| `slides.go` | the slideshow's pictures on this Mac, and its intervals |
| `settings.go` | the eye-care reminder and factory reset |
| `quiet.go` | quiet hours: screensaver off, optional dim to 20%, restore after |
| `displays.go` | macOS display modes and arrangement, by the hub's EDID id |
| `hub.go` | one goroutine owns the port: it polls every second and runs commands in order |
| `view.go`, `view_more.go`, `icons.go`, `main.go` | the panel and its tabs, the Monitor tab and settings, its SF Symbols, the tray icon and window |
| `shots.go` | `mise run shot`: capture every tab of the panel, with its size, then quit |
| `layout_test.go` | the view at the sizes the panel can be squeezed into |

## Contributing

Issues and pull requests are welcome. Before opening one, `mise run test` should pass, and a protocol change should come with the reasoning in [PROTOCOL.md](PROTOCOL.md), as the existing entries do.

## License

MIT, see [LICENSE](LICENSE). Anker Hub is unofficial and not affiliated with Anker; [NOTICE.md](NOTICE.md) covers the trademarks and the one asset that comes from Anker's app.
