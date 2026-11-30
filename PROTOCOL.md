# Anker Desktop USB-C Hub (A210C) control protocol

Source: Anker Dock Manager Web (`https://ankerdockmanager.anker.com/assets/index-CjUvKqLJ.js`, class `ko` / `A210cClient`), verified live against fw `v0.0.0.3` / UI `ver0.1.0`.

## Transport
- The control MCU enumerates as **VID 0x291A, PID 0x010C** ("A210C", "A210C HID CDC Config"), a CDC-ACM device behind the hub's USB 2.0 hub.
- macOS exposes it as `/dev/cu.usbmodem*`, Linux as `/dev/ttyACMx`, and Chrome/Edge reach it through Web Serial. Use 115200 8N1 (the CDC link ignores the baud rate anyway).
- Interface 2 is a vendor class with no endpoints. The BOS descriptor only carries MS OS 2.0 (a WinUSB GUID), not WebUSB.

## Framing
- Host to device: `02 <cmd> [args…]`. There is no length, no checksum and no padding. Some bulk commands use `03 <cmd>`.
- Device to host: `0A <cmd> <payload…>` with a fixed length per cmd (the table below), or `0B <cmd> …` for some acks.
- The dock sends nothing unsolicited, so you have to poll. The web app polls every 1 s, cycling `38 02` → `00` → `27`.
- Multi-byte values: telemetry is **u16 big-endian**, timer values are **u32 little-endian**.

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
| 0x1C | – | 8 | carousel: enabled, count, slot, bitmap, interval u16 BE |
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

## Not in the web app
External display resolution and mode switching, firmware updates and screensaver slideshows exist only in the desktop **Anker Dock Manager** app (https://www.anker.com/dockmanager-download). Reversing those needs that app.
