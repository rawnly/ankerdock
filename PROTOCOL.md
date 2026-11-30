# Anker Desktop USB-C Hub (A210C) control protocol

Sources: Anker Dock Manager Web (`https://ankerdockmanager.anker.com/assets/index-CjUvKqLJ.js`, class `ko` / `A210cClient`) and Anker Dock Manager 1.1.7 for Mac (Electron; `Contents/Resources/app.asar`, its main process `background.js`, class `Ps` for the A210C). Verified live against fw `v0.0.0.3` / UI `ver0.1.0`.

## Transport
- The control MCU enumerates as **VID 0x291A, PID 0x010C** ("A210C", "A210C HID CDC Config"), a CDC-ACM device behind the hub's USB 2.0 hub.
- macOS exposes it as `/dev/cu.usbmodem*`, Linux as `/dev/ttyACMx`, and Chrome/Edge reach it through Web Serial. Use 115200 8N1 (the CDC link ignores the baud rate anyway).
- Interface 2 is a vendor class with no endpoints. The BOS descriptor only carries MS OS 2.0 (a WinUSB GUID), not WebUSB.

## Framing
- Host to device: `02 <cmd> [args…]`. There is no length, no checksum and no padding. Some bulk commands use `03 <cmd>`.
- Device to host: `0A <cmd> <payload…>` with a fixed length per cmd (the table below), or `0B <cmd> …` for some acks.
- The dock sends nothing unsolicited, so you have to poll. The web app polls every 1 s, cycling `38 02` → `00` → `27`.
- Multi-byte values: telemetry is **u16 big-endian**, timer values are **u32 little-endian**.

## Timing
- Setters (`12`, `1F`, `10`, `11`, `19`, `38 00`) get no reply, and the dock **drops** a command that arrives right after one: wait 150 ms (the web app does too).

## Commands
| cmd | request args | reply len | meaning |
|---|---|---|---|
| 0x38 | `02` connect / `00` disconnect | 3 | software-connected handshake (the screen shows "connected") |
| 0x30 | – | 18 | firmware: `[2:10]` MCU, `[10:18]` UI (ASCII) |
| 0x16 | – | 7 | settings: brightness, lock_time, language, screensaver(1/0) |
| 0x12 | brightness 20–100 (step 5) | – | set brightness |
| 0x11 | u8 | – | set auto-lock/sleep time |
| 0x10 | u8 | – | set language |
| 0x1F | 0/1 | – | screensaver on/off |
| 0x00 | – | 64 | port info (see below) |
| 0x39 | – | 16 | power snapshot: host V/I @2/4 (I signed), PD-ADC V/I @6/8, PD-in V/I @10/12, negotiated host V=[14]*100 mV, I=[15]*50 mA |
| 0x36 | – | 6 | PD-ADC only (older fallback for 0x39) |
| 0x27 | – | 9 | screen size: [2] bitmask (1=DP, 2=HDMI), DP cm @5, HDMI cm @8 |
| 0x0A | optional 0/1 (timer animation) | 42 (reply 0x02) | focus record |
| 0x0B / 0x0C | – / 5×u32le | 22 (reply 0x03) | focus params get/set |
| 0x2A | optional u32le secs | 6 | pomodoro duration get/set (30–3600, step 30) |
| 0x2B | – | 11 | pomodoro status: state, remaining u32le, completion seq u32le |
| 0x2C | – | 3 | start pomodoro ([2]≠0 = ok) |
| 0x2D | – | 10 | pomodoro stats: count, seconds |
| 0x2E | optional u32le secs | 6 | health/eye-care reminder get/set |
| 0x18 | – | 5 | current screensaver: slot, crc16 (BE) |
| 0x19 | crc16 BE | – | select screensaver by CRC |
| 0x1A | crc16 BE | 3 | delete screensaver ([2] 0/1 = ok) |
| 0x1B | on/off | 3 | slideshow (carousel) on/off; [2] is the new state. Turn the screensaver on first (`1F 01`) |
| 0x1C | – | 8 | carousel: enabled, count, slot, bitmap, interval u16 BE |
| 0x1D | interval u16 BE, secs | 4 | slideshow interval get/set (3–3600); [2:4] is the value applied |
| 0x29 | – | 4 | erase every stored screensaver (10 s; [2] 0 ok, 2 busy, else [3] is the bitmap of slots it could not erase) |
| 0x20 / 0x21 | TLV header / `seq(u32 BE) + ≤55 bytes` | 3 / 13 | screensaver JPEG upload (baseline JPEG ≤ 64 KB−16, CRC16-CCITT/FALSE, 320×240) |
| 0x65 | 64-byte requests (`03 65`, `02 65`, `02 65 01 seq`) | var | screensaver JPEG download, 57 bytes per packet |
| `03 0A` | – | `0B 0A` | **factory reset** (destructive) |

### Port info (0x00, 64 bytes)
- `[3]` flags: bit0 ethernet, bit1 PD-in linked, bit2 host linked.
- `[4:6]`, `[6:8]` host vendor/product index (the web app maps these to a laptop name).
- `[8..12]` speed bitmask for SD, USB-C, USB-A1, A2, A3: 1=480M, 2=5G, 4=10G, 0=empty.
- DP: w/h u16 @13/15, Hz @17. HDMI: w/h @18/20, Hz @22. `[23]` EDID-present mask (1=DP, 2=HDMI).
- EDID PNP id: DP @24, HDMI @29 (3 ASCII + u16 product). Monitor name (10 ASCII): DP @34, HDMI @44.
- Host V u16 @54, I s16 @56. PD-in V @58, I @60. `[62]` DP protocol (1=DP1.x, 2=DP2.0), `[63]` link rate.

## What only the desktop app does
Anker Dock Manager 1.1.7 (https://www.anker.com/dockmanager-download) goes beyond the web app:

- **Slideshow:** the hub stores up to 8 images (`1C` bitmap, one bit per slot) and cycles them at `1D`'s interval. The app keeps the pictures on the Mac, erases the hub's with `29`, uploads each with `20`/`21` and turns the carousel on with `1B 01`. The hub cannot list what it stores, only count it.
- **Eye-care reminder:** the "focus record" `0A` reports it (`[2]` 1/0), and its interval is the third u32le of the focus params `0B`, in seconds (default 45 min, next level 90); `0C` writes all five params.
- **Monitor settings (resolution, refresh rate, extend/main/mirror):** these never reach the hub. The app matches the hub's EDID id (`00`: 3 ASCII letters packed 5 bits each + u16 product, e.g. `GSM780E`) to a macOS display and calls CoreGraphics on it, so changes last until the log out. `display-manager.node` in its `app.asar.unpacked` wraps the same calls.
- **Firmware updates and VALORANT theme skins:** `ankerdock-api.anker.com` with `x-timestamp` (unix seconds) and `x-token` = SHA-256 of `x-timestamp` plus a fixed salt from the app. Endpoints: `app_api/devices/version_check` (firmware), `app_api/skins` (themes), `firm_packages/*` (the images). The VALORANT edition is an image pack plus a firmware UI version whose number after `ver` is 1 or more. Both rewrite the hub's memory, so Anker Hub leaves them to Anker's app.
- **Factory reset:** `03 0A`, acknowledged with `0B 0A` (`[2]` 0 or 0xCE), then the hub restarts.

## Screensaver images
- **Format:** 320×240 baseline JPEG, ≤ 65520 bytes, rewritten as SOI, SOF0, DQT…, DHT…, SOS…EOI (APPn and the rest dropped). The web app crops the picture, draws the vignette `assets/crop-frame.png` (960×720 RGBA) over it, and lowers the JPEG quality from 0.95 in steps of 0.05 until it fits.
- **Id:** CRC-16/CCITT-FALSE (poly 0x1021, init 0xFFFF) of those bytes. `18` reports it, `19`/`1A` take it big-endian. Verified: the hub's `a7c3` equals the CRC of its downloaded image.
- **Upload:** wait 300 ms, send the 32-byte header `02 20 A1 01 FF A2 05 03 <size u32 BE> A3 02 01 00 A4 03 02 00 37 A5 05 03 <packets u32 BE> A6 02 <crc u16 BE>`, then wait for `0A 20 st` (st: 0 ok, 1 busy, 2 backup failed, 3 CRC error; may take a while). Next, send every packet `02 21 <seq u32 BE> <≤55 bytes>` back to back with no replies, then wait for `0A 21 st …` (13 bytes, st `0x10` ok, `0x11` write failed). Wait 300 ms, then select with `02 19 <crc>`.
- **Download** (64-byte zero-padded requests): `03 65` → `0B 65 st` (3); `02 65` → `0A 65 st <size u32 BE> <packets u32 BE>` (11; st 1 means no image); then for each packet `02 65 01 <seq u32 BE>` → `0A 65 st <seq u32 BE> <≤57 bytes>`. A 21 KB image takes about 0.1 s.
