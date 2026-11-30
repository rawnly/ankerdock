#!/usr/bin/env python3
"""Control the Anker Desktop USB-C Hub (A210C) over its CDC serial port. No dependencies.

Protocol recovered from Anker Dock Manager Web (ankerdockmanager.anker.com); see PROTOCOL.md.
"""
import glob, os, select, struct, sys, termios, time

VID, PID = 0x291A, 0x010C
# reply header byte 1 -> total frame length (from the web app's frame table)
FRAME_LEN = {0: 64, 2: 42, 3: 22, 22: 7, 24: 5, 26: 3, 27: 3, 28: 8, 29: 4, 32: 3, 33: 13,
             39: 9, 42: 6, 43: 11, 44: 3, 45: 10, 46: 6, 48: 18, 54: 6, 56: 3, 57: 16}
USB_SPEED = lambda b: "--" if not b else "10G" if b & 4 else "5G" if b & 2 else "480M" if b & 1 else hex(b)


def u16(b, i): return struct.unpack_from(">H", b, i)[0]
def s16(b, i): return struct.unpack_from(">h", b, i)[0]
def u32le(b, i): return struct.unpack_from("<I", b, i)[0]


def find_port():
    ports = glob.glob("/dev/cu.usbmodem*") + glob.glob("/dev/ttyACM*")
    if not ports: sys.exit("A210C serial port not found")
    # shortcut: picks the first usbmodem, pass --port if you have several CDC devices
    return ports[0]


class Dock:
    def __init__(self, port=None):
        self.fd = os.open(port or find_port(), os.O_RDWR | os.O_NOCTTY | os.O_NONBLOCK)
        a = termios.tcgetattr(self.fd)
        a[0] = a[1] = a[3] = 0
        a[2] = termios.CS8 | termios.CLOCAL | termios.CREAD
        a[4] = a[5] = termios.B115200
        termios.tcsetattr(self.fd, termios.TCSANOW, a)
        termios.tcflush(self.fd, termios.TCIOFLUSH)
        self.buf = b""
        self.cmd(0x38, 2)  # "software connected" handshake, as the web app does

    def close(self):
        try: os.write(self.fd, bytes([2, 0x38, 0]))  # release, as the web app does on close
        finally: os.close(self.fd)

    def __enter__(self): return self
    def __exit__(self, *_): self.close()

    def cmd(self, c, *args, reply=None, timeout=2.0):
        """Send 02 <c> <args>; return the 0A <reply> frame (reply defaults to c)."""
        os.write(self.fd, bytes([2, c, *args]))
        want = c if reply is None else reply
        end = time.time() + timeout
        while time.time() < end:
            while len(self.buf) >= 2:
                if self.buf[0] != 0x0A or self.buf[1] not in FRAME_LEN:
                    self.buf = self.buf[1:]; continue
                n = FRAME_LEN[self.buf[1]]
                if len(self.buf) < n: break
                f, self.buf = self.buf[:n], self.buf[n:]
                if f[1] == want: return f
            if select.select([self.fd], [], [], 0.05)[0]:
                self.buf += os.read(self.fd, 4096)
        raise TimeoutError(f"no reply to 0x{c:02x}")

    # --- queries ---
    def firmware(self):
        f = self.cmd(0x30)
        s = lambda b: b.replace(b"\0", b"").decode().strip()
        return {"mcu": s(f[2:10]), "ui": s(f[10:18])}

    def settings(self):
        f = self.cmd(0x16)
        return {"brightness": f[2], "lock_time": f[3], "language": f[4], "screensaver": f[5] == 1}

    def ports(self): return parse_port_info(self.cmd(0x00))
    def power(self): return parse_power(self.cmd(0x39))

    def pomodoro(self):
        st, dur = self.cmd(0x2B), self.cmd(0x2A)
        return {"state": st[2], "remaining_s": u32le(st, 3), "seq": u32le(st, 7), "duration_s": u32le(dur, 2)}

    def health_reminder(self): return u32le(self.cmd(0x2E), 2)

    # --- setters ---
    def set_brightness(self, pct): os.write(self.fd, bytes([2, 0x12, max(20, min(100, round(pct / 5) * 5))]))
    def set_lock_time(self, v): os.write(self.fd, bytes([2, 0x11, v & 0xFF]))
    def set_language(self, v): os.write(self.fd, bytes([2, 0x10, v & 0xFF]))
    def set_screensaver(self, on): os.write(self.fd, bytes([2, 0x1F, 1 if on else 0]))

    @staticmethod
    def _secs(s):
        if not (30 <= s <= 3600 and s % 30 == 0): raise ValueError("seconds must be 30..3600, step 30")
        return struct.pack("<I", s)

    def set_pomodoro(self, s): return u32le(self.cmd(0x2A, *self._secs(s)), 2)
    def start_pomodoro(self): return self.cmd(0x2C, timeout=3)[2] != 0
    def set_health_reminder(self, s): return u32le(self.cmd(0x2E, *self._secs(s)), 2)


def parse_power(f):
    vi = lambda v, i: {"V": v / 1000, "A": i / 1000, "W": round(v * abs(i) / 1e6, 2)}
    return {"host": vi(u16(f, 2), s16(f, 4)), "pd_adc": vi(u16(f, 6), s16(f, 8)),
            "pd_in": vi(u16(f, 10), u16(f, 12)), "host_negotiated": vi(f[14] * 100, f[15] * 50)}


def parse_port_info(f):
    flags = f[3]

    def display(q, edid, name_at, bit):
        w, h, hz = u16(f, q), u16(f, q + 2), f[q + 4]
        if not (0 < w <= 7680 and 0 < h <= 4320): return None
        d = {"resolution": f"{w}x{h}", "hz": hz}
        if f[23] & bit:
            d["edid"] = f[edid:edid + 3].decode("latin1") + f"{u16(f, edid + 3):04X}"
            d["name"] = f[name_at:name_at + 10].split(b"\0")[0].decode("latin1")
        return d

    return {
        "usb": {k: USB_SPEED(f[i]) for k, i in [("sd", 8), ("usb_c", 9), ("usb_a1", 10), ("usb_a2", 11), ("usb_a3", 12)]},
        "dp": display(13, 24, 34, 1), "hdmi": display(18, 29, 44, 2),
        "ethernet": bool(flags & 1), "pd_in_linked": bool(flags & 2), "host_linked": bool(flags & 4),
        "host": {"V": u16(f, 54) / 1000, "A": s16(f, 56) / 1000},
        "pd_in": {"V": u16(f, 58) / 1000, "A": u16(f, 60) / 1000},
        "host_index": (u16(f, 4), u16(f, 6)),
    }


def _selftest():
    # frames captured from a real A210C (fw v0.0.0.3 / ver0.1.0)
    pi = parse_port_info(bytes.fromhex("0a00000700010050020000000100000000000f0008709002000000000047534d780e000000000000000000004c4720554c54524147454d90015e4e200bb8c82d"))
    assert pi["hdmi"] == {"resolution": "3840x2160", "hz": 144, "edid": "GSM780E", "name": "LG ULTRAGE"}, pi["hdmi"]
    assert pi["dp"] is None and pi["ethernet"] and pi["usb"]["usb_a3"] == "480M"
    assert pi["pd_in"] == {"V": 20.0, "A": 3.0}
    pw = parse_power(bytes.fromhex("0a394d8a016e4d69021f4e200bb8c82d"))
    assert pw["pd_in"]["W"] == 60.0 and pw["host_negotiated"] == {"V": 20.0, "A": 2.25, "W": 45.0}
    print("selftest ok")


USAGE = """usage: ankerdock.py [--port DEV] <command> [value]
  status | firmware | settings | ports | power | pomodoro | selftest
  brightness <20-100> | lock-time <n> | language <n> | screensaver on|off
  pomodoro-set <sec> | pomodoro-start | reminder <sec>"""

if __name__ == "__main__":
    import json
    a = sys.argv[1:]
    port = a.pop(a.index("--port") + 1) if "--port" in a else None
    if "--port" in a: a.remove("--port")
    if not a: sys.exit(USAGE)
    if a[0] == "selftest": _selftest(); sys.exit()
    with Dock(port) as d:
        c, v = a[0], (a[1] if len(a) > 1 else None)
        out = {
            "status": lambda: {"firmware": d.firmware(), "settings": d.settings(), "ports": d.ports(), "power": d.power()},
            "firmware": d.firmware, "settings": d.settings, "ports": d.ports, "power": d.power, "pomodoro": d.pomodoro,
            "brightness": lambda: d.set_brightness(int(v)), "lock-time": lambda: d.set_lock_time(int(v)),
            "language": lambda: d.set_language(int(v)), "screensaver": lambda: d.set_screensaver(v == "on"),
            "pomodoro-set": lambda: d.set_pomodoro(int(v)), "pomodoro-start": d.start_pomodoro,
            "reminder": lambda: d.set_health_reminder(int(v)),
        }.get(c, lambda: sys.exit(USAGE))()
        if out is not None: print(json.dumps(out, indent=2))
