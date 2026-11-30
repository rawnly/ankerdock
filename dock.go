package main

// The A210C control protocol over its CDC serial port. See PROTOCOL.md.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

// frameLen maps a reply's command byte to the reply's total length.
var frameLen = map[byte]int{0: 64, 2: 42, 3: 22, 22: 7, 24: 5, 26: 3, 27: 3, 28: 8, 29: 4, 32: 3, 33: 13,
	39: 9, 41: 4, 42: 6, 43: 11, 44: 3, 45: 10, 46: 6, 48: 18, 54: 6, 56: 3, 57: 16}

const (
	cmdPortInfo    = 0x00
	cmdLanguage    = 0x10
	cmdLockTime    = 0x11
	cmdBrightness  = 0x12
	cmdSettings    = 0x16
	cmdScreensaver = 0x1F
	cmdPomoLength  = 0x2A
	cmdPomoStatus  = 0x2B
	cmdPomoStart   = 0x2C
	cmdFirmware    = 0x30
	cmdConnect     = 0x38
	cmdPower       = 0x39
)

var (
	errTimeout  = errors.New("dock did not answer")
	errPortBusy = errors.New("the hub is in use by another app (Anker Dock Manager or another Anker Hub)")
)

// Dock is an open control port. It is not safe for concurrent use.
type Dock struct {
	fd, wfd int // read and write ends; the same fd for a serial port
	buf     []byte
	// The dock drops a command sent right after one it doesn't answer
	// (the setters), so the next send waits until then.
	quietUntil time.Time
}

// setGap is how long the dock needs after a setter; the official app waits 150 ms.
const setGap = 150 * time.Millisecond

// OpenDock finds the A210C among the CDC ports and opens it.
func OpenDock() (*Dock, error) {
	ports, _ := filepath.Glob("/dev/cu.usbmodem*")
	if len(ports) == 0 {
		return nil, errors.New("hub not connected")
	}
	busy := false
	for _, p := range ports {
		d, err := openPort(p)
		if err != nil {
			busy = busy || err == errPortBusy
			continue
		}
		// Only the A210C answers the handshake; other CDC devices are skipped.
		if _, err := d.cmd(cmdConnect, 2); err == nil {
			return d, nil
		}
		d.fd = closeFD(d.fd)
	}
	if busy {
		return nil, errPortBusy
	}
	return nil, errors.New("hub control port not found")
}

func openPort(path string) (*Dock, error) {
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
	if err == unix.EBUSY {
		return nil, errPortBusy
	}
	if err != nil {
		return nil, err
	}
	// Exclusive: two programs on one port steal each other's replies.
	if err := unix.IoctlSetInt(fd, unix.TIOCEXCL, 0); err != nil {
		unix.Close(fd)
		return nil, err
	}
	t, err := unix.IoctlGetTermios(fd, unix.TIOCGETA)
	if err != nil {
		unix.Close(fd)
		return nil, err
	}
	t.Iflag, t.Oflag, t.Lflag = 0, 0, 0
	t.Cflag = unix.CS8 | unix.CLOCAL | unix.CREAD
	t.Ispeed, t.Ospeed = unix.B115200, unix.B115200
	if err := unix.IoctlSetTermios(fd, unix.TIOCSETA, t); err != nil {
		unix.Close(fd)
		return nil, err
	}
	return &Dock{fd: fd, wfd: fd}, nil
}

func closeFD(fd int) int { unix.Close(fd); return -1 }

// Close tells the dock the app is gone, as the official app does, then closes the port.
func (d *Dock) Close() {
	if d.fd < 0 {
		return
	}
	_ = d.set(cmdConnect, 0)
	d.fd = closeFD(d.fd)
}

func (d *Dock) send(c byte, args ...byte) error {
	return d.write(append([]byte{2, c}, args...))
}

// write sends b whole, waiting while the port's buffer is full.
func (d *Dock) write(b []byte) error {
	time.Sleep(time.Until(d.quietUntil))
	for len(b) > 0 {
		n, err := unix.Write(d.wfd, b)
		if n > 0 {
			b = b[n:]
		}
		if err == unix.EAGAIN || err == unix.EINTR {
			_, _ = unix.Poll([]unix.PollFd{{Fd: int32(d.wfd), Events: unix.POLLOUT}}, 100)
		} else if err != nil {
			return err
		}
	}
	return nil
}

// set sends a command the dock doesn't answer.
func (d *Dock) set(c byte, args ...byte) error {
	err := d.send(c, args...)
	d.quietUntil = time.Now().Add(setGap)
	return err
}

// cmd sends 02 c args and returns the 0A c reply frame.
func (d *Dock) cmd(c byte, args ...byte) ([]byte, error) {
	if err := d.send(c, args...); err != nil {
		return nil, err
	}
	return d.await(c, 2*time.Second)
}

func (d *Dock) await(want byte, timeout time.Duration) ([]byte, error) {
	return d.readUntil(timeout, func() ([]byte, bool) { return d.nextFrame(want) })
}

// readFrame returns the next n-byte frame starting h0 h1, for the frames
// whose length isn't fixed by their command.
func (d *Dock) readFrame(h0, h1 byte, n int, timeout time.Duration) ([]byte, error) {
	return d.readUntil(timeout, func() ([]byte, bool) {
		for len(d.buf) >= 2 && (d.buf[0] != h0 || d.buf[1] != h1) {
			d.buf = d.buf[1:]
		}
		if len(d.buf) < n {
			return nil, false
		}
		f := bytes.Clone(d.buf[:n])
		d.buf = d.buf[n:]
		return f, true
	})
}

// readUntil reads from the port until frame finds a frame in the buffer.
func (d *Dock) readUntil(timeout time.Duration, frame func() ([]byte, bool)) ([]byte, error) {
	end := time.Now().Add(timeout)
	tmp := make([]byte, 4096)
	for {
		if f, ok := frame(); ok {
			return f, nil
		}
		left := time.Until(end)
		if left <= 0 {
			return nil, errTimeout
		}
		fds := []unix.PollFd{{Fd: int32(d.fd), Events: unix.POLLIN}}
		if _, err := unix.Poll(fds, int(min(left, 50*time.Millisecond)/time.Millisecond)+1); err != nil && err != unix.EINTR {
			return nil, err
		}
		if fds[0].Revents&(unix.POLLHUP|unix.POLLERR|unix.POLLNVAL) != 0 {
			return nil, errors.New("hub disconnected")
		}
		n, err := unix.Read(d.fd, tmp)
		if n > 0 {
			d.buf = append(d.buf, tmp[:n]...)
		} else if err != nil && err != unix.EAGAIN && err != unix.EINTR {
			return nil, err
		}
	}
}

// nextFrame drops bytes until a known frame starts, and returns the first
// complete frame for want; frames for other commands are discarded.
func (d *Dock) nextFrame(want byte) ([]byte, bool) {
	for len(d.buf) >= 2 {
		n, ok := frameLen[d.buf[1]]
		if d.buf[0] != 0x0A || !ok {
			d.buf = d.buf[1:]
			continue
		}
		if len(d.buf) < n {
			return nil, false
		}
		f := bytes.Clone(d.buf[:n])
		d.buf = d.buf[n:]
		if f[1] == want {
			return f, true
		}
	}
	return nil, false
}

// --- decoded replies ---

type Firmware struct{ MCU, UI string }

type Settings struct {
	Brightness, LockTime, Language int
	Screensaver                    bool
}

type Display struct {
	Width, Height, Hz int
	Name, EDID        string
}

type VI struct{ V, A float64 }

func (v VI) W() float64 {
	if v.A < 0 {
		return -v.V * v.A
	}
	return v.V * v.A
}

type PortInfo struct {
	USB          [5]int // speed bits for SD, USB-C, USB-A1, A2, A3: 1=480M, 2=5G, 4=10G
	DP, HDMI     *Display
	Ethernet     bool
	PDIn, Host   bool // linked
	HostVI, PDVI VI
}

type Power struct{ Host, PDADC, PDIn, Negotiated VI }

type Pomodoro struct {
	State, RemainingS, LengthS int
}

var usbNames = [5]string{"SD", "USB-C", "USB-A 1", "USB-A 2", "USB-A 3"}

func speedText(b int) string {
	switch {
	case b == 0:
		return ""
	case b&4 != 0:
		return "10 Gbps"
	case b&2 != 0:
		return "5 Gbps"
	case b&1 != 0:
		return "480 Mbps"
	}
	return fmt.Sprintf("0x%x", b)
}

func u16(b []byte, i int) int   { return int(binary.BigEndian.Uint16(b[i:])) }
func s16(b []byte, i int) int   { return int(int16(binary.BigEndian.Uint16(b[i:]))) }
func u32le(b []byte, i int) int { return int(binary.LittleEndian.Uint32(b[i:])) }
func cstr(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return string(bytes.TrimSpace(b))
}
func vi(mv, ma int) VI { return VI{float64(mv) / 1000, float64(ma) / 1000} }

func parseFirmware(f []byte) Firmware { return Firmware{cstr(f[2:10]), cstr(f[10:18])} }

func parseSettings(f []byte) Settings {
	return Settings{Brightness: int(f[2]), LockTime: int(f[3]), Language: int(f[4]), Screensaver: f[5] == 1}
}

func parsePortInfo(f []byte) PortInfo {
	display := func(q, edid, name int, bit byte) *Display {
		w, h := u16(f, q), u16(f, q+2)
		if w <= 0 || w > 7680 || h <= 0 || h > 4320 {
			return nil
		}
		d := &Display{Width: w, Height: h, Hz: int(f[q+4])}
		if f[23]&bit != 0 {
			d.EDID = fmt.Sprintf("%s%04X", f[edid:edid+3], u16(f, edid+3))
			d.Name = cstr(f[name : name+10])
		}
		return d
	}
	var p PortInfo
	for i := range p.USB {
		p.USB[i] = int(f[8+i])
	}
	p.DP, p.HDMI = display(13, 24, 34, 1), display(18, 29, 44, 2)
	p.Ethernet, p.PDIn, p.Host = f[3]&1 != 0, f[3]&2 != 0, f[3]&4 != 0
	p.HostVI, p.PDVI = vi(u16(f, 54), s16(f, 56)), vi(u16(f, 58), u16(f, 60))
	return p
}

func parsePower(f []byte) Power {
	return Power{
		Host: vi(u16(f, 2), s16(f, 4)), PDADC: vi(u16(f, 6), s16(f, 8)),
		PDIn: vi(u16(f, 10), u16(f, 12)), Negotiated: vi(int(f[14])*100, int(f[15])*50),
	}
}

// --- calls ---

func (d *Dock) Firmware() (Firmware, error) {
	f, err := d.cmd(cmdFirmware)
	if err != nil {
		return Firmware{}, err
	}
	return parseFirmware(f), nil
}

func (d *Dock) Settings() (Settings, error) {
	f, err := d.cmd(cmdSettings)
	if err != nil {
		return Settings{}, err
	}
	return parseSettings(f), nil
}

func (d *Dock) PortInfo() (PortInfo, error) {
	f, err := d.cmd(cmdPortInfo)
	if err != nil {
		return PortInfo{}, err
	}
	return parsePortInfo(f), nil
}

func (d *Dock) Power() (Power, error) {
	f, err := d.cmd(cmdPower)
	if err != nil {
		return Power{}, err
	}
	return parsePower(f), nil
}

func (d *Dock) Pomodoro() (Pomodoro, error) {
	st, err := d.cmd(cmdPomoStatus)
	if err != nil {
		return Pomodoro{}, err
	}
	ln, err := d.cmd(cmdPomoLength)
	if err != nil {
		return Pomodoro{}, err
	}
	return Pomodoro{State: int(st[2]), RemainingS: u32le(st, 3), LengthS: u32le(ln, 2)}, nil
}

// SetBrightness takes 20–100 in steps of 5, as the dock does.
func (d *Dock) SetBrightness(pct int) error {
	return d.set(cmdBrightness, byte(max(20, min(100, (pct+2)/5*5))))
}

func (d *Dock) SetScreensaver(on bool) error {
	var b byte
	if on {
		b = 1
	}
	return d.set(cmdScreensaver, b)
}

func (d *Dock) StartPomodoro() error {
	f, err := d.cmd(cmdPomoStart)
	if err == nil && f[2] == 0 {
		err = errors.New("dock refused to start the timer")
	}
	return err
}

// SetPomodoroLength takes 30–3600 seconds in steps of 30.
func (d *Dock) SetPomodoroLength(s int) error {
	if s < 30 || s > 3600 || s%30 != 0 {
		return fmt.Errorf("timer length %ds is not 30–3600 in steps of 30", s)
	}
	_, err := d.cmd(cmdPomoLength, binary.LittleEndian.AppendUint32(nil, uint32(s))...)
	return err
}
