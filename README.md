# Anker Hub

A macOS menu bar app for the Anker Desktop USB-C Hub (A210C), written in Go with [MyGo](https://github.com/egoist/mygo) native UI. Click the icon for four tabs:

- **Status:** charger, laptop and hub power, the connected displays, and the speed of each USB port.
- **Screen:** *Image* shows the hub's screensaver as the hub has it: *Choose image…* crops a PNG, JPEG, GIF or WebP to 4:3, frames it like Anker's app does and sends it, *Delete* removes it, plus screensaver on/off and brightness. *Slideshow* keeps up to 8 pictures on this Mac and sends them to the hub's carousel with an interval of 3 s to 1 h; the hub then rotates them by itself.
- **Monitor:** for each monitor on the hub, its resolution, refresh rate, and — when the laptop is open — which screen is main or a mirror. Anker's app does this with macOS's own display settings, not the hub, so it lasts until the log out.
- **Focus:** the focus timer's length, time left, and Start.

The gear (or ⌘,) opens the hub's settings: language, screen-off time, the eye-care reminder, the edition, and factory reset. Firmware updates and the VALORANT theme skins rewrite the hub's memory, so they stay in Anker's app.

The look follows the Zucchetti app: dark layered cards, hairlines, capsule pills.

It talks to the hub's control port (`/dev/cu.usbmodem*`, USB 291a:010c) with the protocol in [PROTOCOL.md](PROTOCOL.md). No Anker software is needed. Quit Anker Dock Manager first: only one app can hold the port.

| `mise run …` | |
|---|---|
| `dev` | run with live reload |
| `build` | package `build/darwin-arm64/Anker Hub.app` and a `.dmg` |
| `open` | build, then open the app |
| `test` | vet and the unit tests (fake hub, headless view) |
| `live` | on the plugged-in hub: set and restore brightness; upload a test screensaver, read it back, delete it and restore yours |

The live tests are separate and skip without `ANKER_LIVE=1`; each puts back what it changed, as `TestLiveSlideshow` does with your image and carousel state. `TestLiveReminder` turns the eye-care reminder on and off. `SNAP_DIR=/tmp go test -run Snapshot` renders each tab from the live hub to `Status.png`, `Screen.png`, `Monitor.png`, `Slideshow.png`, `Focus.png` and `Settings.png`.

| File | |
|---|---|
| `dock.go` | the serial protocol: framing and decoding |
| `screensaver.go` | preparing images, upload, download, select, delete, the slideshow |
| `slides.go` | the slideshow's pictures on this Mac, and its intervals |
| `settings.go` | the eye-care reminder and factory reset |
| `displays.go` | macOS display modes and arrangement, by the hub's EDID id |
| `hub.go` | one goroutine owns the port: it polls every second and runs commands in order |
| `view.go`, `view_more.go`, `icons.go`, `main.go` | the panel and its tabs, the Monitor tab and settings, its SF Symbols, the tray icon |
| `ankerdock.py` | the same protocol as a Python command-line tool |
