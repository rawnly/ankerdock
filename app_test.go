package main

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"golang.org/x/sys/unix"
)

// Frames captured from a real A210C (fw v0.0.0.3 / ver0.1.0).
var (
	framePort  = mustHex("0a00000700010050020000000100000000000f0008709002000000000047534d780e000000000000000000004c4720554c54524147454d90015e4e200bb8c82d")
	framePower = mustHex("0a394d8a016e4d69021f4e200bb8c82d")
	frameFW    = mustHex("0a3076302e302e302e33766572302e312e30")
)

func mustHex(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

func TestParsers(t *testing.T) {
	p := parsePortInfo(framePort)
	if h := p.HDMI; h == nil || *h != (Display{3840, 2160, 144, "LG ULTRAGE", "GSM780E"}) {
		t.Errorf("hdmi %+v", p.HDMI)
	}
	if p.DP != nil || !p.Ethernet || speedText(p.USB[4]) != "480 Mbps" || speedText(p.USB[0]) != "5 Gbps" {
		t.Errorf("ports %+v", p)
	}
	if p.PDVI != (VI{20, 3}) {
		t.Errorf("pd in %+v", p.PDVI)
	}
	w := parsePower(framePower)
	if w.PDIn.W() != 60 || w.Negotiated != (VI{20, 2.25}) {
		t.Errorf("power %+v", w)
	}
}

// fakeDock is a Dock over a pipe, answering like the hub.
type sentLog struct {
	mu sync.Mutex
	b  []byte
}

func (l *sentLog) has(sub []byte) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return bytes.Contains(l.b, sub)
}

func fakeDock(t *testing.T) (*Dock, *sentLog) {
	toDock, fromApp, _ := os.Pipe()
	fromDock, toApp, _ := os.Pipe()
	sent := &sentLog{}
	go func() {
		b := make([]byte, 4096)
		upload := 0 // bytes of image packets still to come
		for {
			n, err := toDock.Read(b)
			if err != nil {
				return
			}
			sent.mu.Lock()
			sent.b = append(sent.b, b[:n]...)
			sent.mu.Unlock()
			if upload > 0 { // packets arrive back to back, without replies
				if upload -= n; upload <= 0 {
					toApp.Write(append([]byte{0x0a, cmdUploadChunk, 0x10}, make([]byte, 10)...))
				}
				continue
			}
			if b[1] == cmdUploadBegin {
				size, pkts := int(binary.BigEndian.Uint32(b[8:])), int(binary.BigEndian.Uint32(b[24:]))
				upload = size + 6*pkts
				toApp.Write([]byte{0x0a, cmdUploadBegin, 0})
				continue
			}
			toApp.Write(append([]byte{0xff, 0x0a}, fakeReply(b[:n])...)) // noise first, to check the reader resyncs
		}
	}()
	t.Cleanup(func() { fromApp.Close(); toApp.Close(); fromDock.Close(); toDock.Close() }) // keeps the files, and their fds, alive
	r, w := int(fromDock.Fd()), int(fromApp.Fd())
	unix.SetNonblock(r, true)
	return &Dock{fd: r, wfd: w}, sent
}

func TestHubPollsAndCommands(t *testing.T) {
	d, sent := fakeDock(t)
	changed := make(chan struct{}, 100)
	h := NewHub(func() { changed <- struct{}{} })
	h.open = func() (*Dock, error) { _, err := d.cmd(cmdConnect, 2); return d, err }
	stop, done := make(chan struct{}), make(chan struct{})
	go func() { h.Run(time.Hour, stop); close(done) }()
	// Stop before the pipes close, so Run doesn't close a reused fd number.
	defer func() { close(stop); <-done }()

	waitFor(t, changed, func() bool { return h.Snapshot().Connected })
	s := h.Snapshot()
	if s.Firmware.MCU != "v0.0.0.3" || s.Settings.Brightness != 80 || s.Pomodoro.LengthS != 1800 || s.Pomodoro.RemainingS != 300 {
		t.Fatalf("snapshot %+v", s)
	}
	h.Do(func(d *Dock) error { return d.SetBrightness(63) })
	waitFor(t, changed, func() bool { return sent.has([]byte{2, 0x12, 65}) })
}

func TestViewShowsDock(t *testing.T) {
	d, sent := fakeDock(t)
	a := testApp(t)
	a.hub = NewHub(nil)
	if err := a.hub.poll(d, true); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.view, panelW, panelH)
	expect := func(want ...string) {
		t.Helper()
		for _, w := range want {
			if !tt.HasText(w) {
				t.Errorf("missing %q in %q", w, tt.Texts())
			}
		}
	}
	expect("Connected", "60.0 W", "Laptop max 45 W", "LG ULTRAGE · HDMI", "3840×2160 · 144 Hz", "Linked", "Firmware v0.0.0.3 · UI ver0.1.0")

	must(t, tt.Click("Screen"))
	expect("Screensaver", fmt.Sprintf("Image %04X", crc16(fakeSaver)), "80%", "Choose image…", "Quiet hours")
	if tt.HasText("Dim brightness") {
		t.Error("dim shows before quiet hours are on")
	}
	if _, ok := tt.Find("Screensaver image"); !ok {
		t.Error("no preview image")
	}
	// Delete asks again before it deletes.
	must(t, tt.Click("Delete"))
	if sent.has([]byte{2, cmdSaverDelete}) {
		t.Error("deleted on the first click")
	}
	expect("Confirm delete")

	must(t, tt.Click("Focus"))
	expect("5:00", "30 min", "Start")

	off := testApp(t)
	off.hub = NewHub(nil)
	off.hub.snap.Err = "hub not connected"
	tt = ui.NewTester(off.view, panelW, panelH)
	if !tt.HasText("Offline") || !tt.HasText("Hub not found") || !tt.HasText("hub not connected") {
		t.Errorf("disconnected view %q", tt.Texts())
	}
}

// TestChooseImageUploads runs Choose image… against the fake hub: the file
// is prepared, sent in packets, selected and shown.
func TestChooseImageUploads(t *testing.T) {
	d, sent := fakeDock(t)
	path := filepath.Join(t.TempDir(), "pic.png")
	must(t, os.WriteFile(path, testPNG(), 0o644))
	changed := make(chan struct{}, 1000)
	a := testApp(t)
	a.pickFiles = func(*mygo.Window, bool) ([]string, error) { return []string{path}, nil }
	a.hub = NewHub(func() { changed <- struct{}{} })
	a.hub.open = func() (*Dock, error) { return d, nil }
	stop, done := make(chan struct{}), make(chan struct{})
	go func() { a.hub.Run(time.Hour, stop); close(done) }()
	defer func() { close(stop); <-done }()
	waitFor(t, changed, func() bool { return a.hub.Snapshot().Connected })

	tt := ui.NewTester(a.view, panelW, panelH)
	must(t, tt.Click("Screen"))
	must(t, tt.Click("Choose image…"))
	img := fakeSaver // the same picture, prepared the same way
	crc := crc16(img)
	waitFor(t, changed, func() bool { return sent.has([]byte{2, cmdSaverSelect, byte(crc >> 8), byte(crc)}) })
	waitFor(t, changed, func() bool { return a.hub.Snapshot().Upload < 0 && sent.has([]byte{2, cmdScreensaver, 1}) })
	lastPkt := img[(len(img)-1)/chunkUp*chunkUp:]
	if !sent.has(img[:chunkUp]) || !sent.has(lastPkt) {
		t.Error("image bytes not sent")
	}
	if s := a.hub.Snapshot(); s.Err != "" || !bytes.Equal(s.Preview, img) {
		t.Errorf("err %q, preview %d bytes", s.Err, len(s.Preview))
	}
}

// TestSlideshowSends adds two pictures, then sends them as a slideshow
// to the fake hub: erase, two uploads, interval, slideshow on.
func TestSlideshowSends(t *testing.T) {
	d, sent := fakeDock(t)
	changed := make(chan struct{}, 1000)
	a := testApp(t)
	dir := t.TempDir()
	var files []string
	for i, b := range [][]byte{testPNG(), solidPNG(90)} {
		files = append(files, filepath.Join(dir, fmt.Sprintf("%d.png", i)))
		must(t, os.WriteFile(files[i], b, 0o644))
	}
	a.pickFiles = func(_ *mygo.Window, multiple bool) ([]string, error) {
		if !multiple {
			t.Error("slideshow dialog takes one file")
		}
		return files, nil
	}
	a.hub = NewHub(func() { changed <- struct{}{} })
	a.hub.open = func() (*Dock, error) { return d, nil }
	stop, done := make(chan struct{}), make(chan struct{})
	go func() { a.hub.Run(time.Hour, stop); close(done) }()
	defer func() { close(stop); <-done }()
	waitFor(t, changed, func() bool { return a.hub.Snapshot().Connected })

	tt := ui.NewTester(a.view, panelW, panelH)
	must(t, tt.Click("Screen"))
	must(t, tt.Click("Slideshow"))
	must(t, tt.Click("Add images"))
	waitFor(t, changed, func() bool { return len(a.slides.List()) == 2 })
	// The app redraws when the hub reports; a new tester rebuilds the view (tab and mode live on the app).
	tt = ui.NewTester(a.view, panelW, panelH)
	if _, ok := tt.Find("Slide 2"); !ok {
		t.Errorf("no tiles: %q", tt.Texts())
	}
	a.intervalIdx = float64(intervalIndex(10))
	must(t, tt.Click("Send to hub"))
	waitFor(t, changed, func() bool { return sent.has([]byte{2, cmdCarouselMode, 1}) })
	imgs, _ := a.slides.Images()
	for _, img := range imgs {
		if !sent.has(img[:chunkUp]) {
			t.Error("an image was not sent")
		}
	}
	for _, want := range [][]byte{{2, cmdSaverErase}, {2, cmdCarouselTime, 0, 10}} {
		if !sent.has(want) {
			t.Errorf("did not send % x", want)
		}
	}
	if e := a.hub.Snapshot().Err; e != "" && !strings.Contains(e, "stored") { // the fake always reports 1 image stored
		t.Error(e)
	}
}

func testApp(t *testing.T) *app {
	a := newApp()
	a.slides = Slides{Dir: filepath.Join(t.TempDir(), "slides")}
	a.listScreens = func() ([]Screen, error) {
		lg := Screen{ID: 4, Vendor: 7<<10 | 19<<5 | 13, Model: 0x780E, Main: true, Mode: Mode{W: 3840, H: 2160, PW: 3840, PH: 2160, Hz: 144}}
		return []Screen{lg, {ID: 1, Builtin: true, Mode: Mode{W: 1512, H: 982, PW: 3024, PH: 1964, Hz: 120}}}, nil
	}
	a.listModes = func(uint32) []Mode {
		return []Mode{{W: 3840, H: 2160, PW: 3840, PH: 2160, Hz: 144}, {W: 3840, H: 2160, PW: 3840, PH: 2160, Hz: 60}, {W: 1920, H: 1080, PW: 3840, PH: 2160, Hz: 144}}
	}
	return a
}

// TestMonitorAndSettings: the Monitor tab finds the hub's LG among macOS's
// displays; the settings view reads the hub's settings and reminder.
func TestMonitorAndSettings(t *testing.T) {
	d, sent := fakeDock(t)
	a := testApp(t)
	a.hub = NewHub(nil)
	if err := a.hub.poll(d, true); err != nil {
		t.Fatal(err)
	}
	a.hub.snap.Connected = true
	tt := ui.NewTester(a.view, panelW, panelH)
	must(t, tt.Click("Monitor"))
	for _, w := range []string{"LG ULTRAGE · HDMI", "3840×2160", "144 Hz", "Extend", "Main", "Mirror", "Extended desktop, menu bar on this monitor."} {
		if !tt.HasText(w) {
			t.Errorf("monitor: missing %q in %q", w, tt.Texts())
		}
	}
	must(t, tt.Click("Settings"))
	for _, w := range []string{"English", "1 min", "Eye-care reminder", "The hub reminds you to rest after 30 min of focus.", "Standard", "v0.0.0.3", "Done"} {
		if !tt.HasText(w) {
			t.Errorf("settings: missing %q in %q", w, tt.Texts())
		}
	}
	// The closed selects show the hub's values; opening one lists the rest.
	if _, ok := tt.Find("5 min"); ok {
		t.Error("the options show while the select is closed")
	}
	must(t, tt.Click("1 min")) // the closed select shows the hub's value
	if !tt.HasText("5 min") {
		t.Errorf("no options: %q", tt.Texts())
	}
	must(t, tt.Click("5 min"))
	if !tt.HasText("5 min") || tt.HasText("1 min") {
		t.Errorf("the choice did not stick: %q", tt.Texts())
	}
	must(t, tt.Click("Reset…"))
	if sent.has([]byte{3, 0x0A}) {
		t.Error("reset on the first click")
	}
	must(t, tt.Click("Done"))
	if !tt.HasText("Monitor") {
		t.Error("Done did not close the settings")
	}
	if !valorant("ver1.0.2") || valorant("ver0.1.0") || valorant("") {
		t.Error("valorant edition check")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

var fakeSaver = func() []byte {
	img, err := PrepareScreensaver(testPNG())
	if err != nil {
		panic(err)
	}
	return img
}()

// fakeReply is what the hub answers to one request.
func fakeReply(b []byte) []byte {
	be32 := func(v int) []byte { return binary.BigEndian.AppendUint32(nil, uint32(v)) }
	crc := crc16(fakeSaver)
	switch {
	case b[0] == 3 && b[1] == cmdSaverRead:
		return []byte{0x0b, cmdSaverRead, 0}
	case b[1] == cmdSaverRead && b[2] == 0:
		n := len(fakeSaver)
		return append(append([]byte{0x0a, cmdSaverRead, 0}, be32(n)...), be32((n+chunkDown-1)/chunkDown)...)
	case b[1] == cmdSaverRead:
		i := int(binary.BigEndian.Uint32(b[3:]))
		return append(append([]byte{0x0a, cmdSaverRead, 0}, be32(i)...), fakeSaver[i*chunkDown:min(len(fakeSaver), (i+1)*chunkDown)]...)
	}
	return map[byte][]byte{
		cmdConnect: {0x0a, 0x38, 2}, cmdFirmware: frameFW, cmdPortInfo: framePort, cmdPower: framePower,
		cmdSettings:     {0x0a, 0x16, 80, 1, 0, 1, 0},
		cmdPomoStatus:   {0x0a, 0x2b, 1, 0x2c, 1, 0, 0, 0, 0, 0, 0},
		cmdPomoLength:   {0x0a, 0x2a, 0x08, 0x07, 0, 0},
		cmdSaverCurrent: {0x0a, 0x18, 0, byte(crc >> 8), byte(crc)},
		cmdCarousel:     {0x0a, 0x1c, 0, 1, 0, 1, 0, 60},
		cmdCarouselMode: {0x0a, 0x1b, b[min(2, len(b)-1)]},
		cmdCarouselTime: {0x0a, 0x1d, b[min(2, len(b)-1)], b[min(3, len(b)-1)]},
		cmdSaverErase:   {0x0a, 0x29, 0, 0},
		cmdFocusRecord:  append([]byte{0x0a, replyFocus, 1}, make([]byte, 39)...),
		cmdFocusGet:     {0x0a, replyFocusPrm, 120, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0x08, 0x07, 0, 0, 0x10, 0x0e, 0, 0},
	}[b[1]]
}

func TestPrepareScreensaver(t *testing.T) {
	img := fakeSaver
	if len(img) > saverMax || !bytes.HasPrefix(img, []byte{0xFF, 0xD8, 0xFF, 0xC0}) {
		t.Fatalf("%d bytes, starts % x", len(img), img[:4])
	}
	dec, err := jpeg.Decode(bytes.NewReader(img))
	if err != nil {
		t.Fatal(err)
	}
	if b := dec.Bounds(); b.Dx() != saverW || b.Dy() != saverH {
		t.Errorf("size %v", b)
	}
	// The frame darkens the corner; the middle keeps the picture.
	if r, _, _, _ := dec.At(1, 1).RGBA(); r > 0x2000 {
		t.Errorf("corner not darkened: %x", r)
	}
	if _, g, _, _ := dec.At(160, 120).RGBA(); g < 0x4000 {
		t.Errorf("middle lost the picture: %x", g)
	}
	if crc16([]byte("123456789")) != 0x29B1 {
		t.Error("crc16 is not CCITT-FALSE")
	}
}

func waitFor(t *testing.T, ch <-chan struct{}, ok func() bool) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for !ok() {
		select {
		case <-ch:
		case <-deadline:
			t.Fatal("timed out")
		}
	}
}
