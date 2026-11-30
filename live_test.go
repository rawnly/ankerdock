package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// TestLive talks to a plugged-in hub: ANKER_LIVE=1 go test -run Live -v
func TestLive(t *testing.T) {
	if os.Getenv("ANKER_LIVE") == "" {
		t.Skip("set ANKER_LIVE=1 with the hub plugged in")
	}
	d, err := OpenDock()
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := OpenDock(); err != errPortBusy {
		t.Errorf("second open: %v, want errPortBusy", err)
	}
	h := NewHub(nil)
	if err := h.poll(d, true); err != nil {
		t.Fatal(err)
	}
	s := h.Snapshot()
	t.Logf("%+v", s)
	before := s.Settings.Brightness
	if err := d.SetBrightness(40); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.Settings(); got.Brightness != 40 {
		t.Errorf("brightness %d after setting 40", got.Brightness)
	}
	_ = d.SetBrightness(before)
	if got, _ := d.Settings(); got.Brightness != before {
		t.Errorf("brightness %d, not restored to %d", got.Brightness, before)
	}
}

// TestLiveScreensaver uploads a test image, reads it back, deletes it and
// puts the original back: ANKER_LIVE=1 go test -run LiveScreensaver -v
func TestLiveScreensaver(t *testing.T) {
	if os.Getenv("ANKER_LIVE") == "" {
		t.Skip("set ANKER_LIVE=1 with the hub plugged in")
	}
	d, err := OpenDock()
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	orig, err := d.CurrentScreensaver()
	if err != nil {
		t.Fatal(err)
	}
	backup, err := d.ReadScreensaver()
	if err != nil {
		t.Fatal(err)
	}
	if backup != nil && crc16(backup) != orig {
		t.Fatalf("read back crc %04x, hub says %04x", crc16(backup), orig)
	}
	saveBackup(t, backup)
	t.Logf("original %04x, %d bytes", orig, len(backup))

	img, err := PrepareScreensaver(testPNG())
	if err != nil {
		t.Fatal(err)
	}
	last := 0.0
	if err := d.UploadScreensaver(img, func(p float64) { last = p }); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.CurrentScreensaver(); got != crc16(img) || last != 1 {
		t.Errorf("current %04x after upload of %04x, progress %v", got, crc16(img), last)
	}
	if got, err := d.ReadScreensaver(); err != nil || !bytes.Equal(got, img) {
		t.Errorf("read back %d bytes (err %v), uploaded %d", len(got), err, len(img))
	}
	if err := d.DeleteScreensaver(crc16(img)); err != nil {
		t.Error(err)
	}
	if backup != nil {
		_ = d.SelectScreensaver(orig)
		if got, _ := d.CurrentScreensaver(); got != orig {
			// The hub dropped the original: upload it again.
			if err := d.UploadScreensaver(backup, nil); err != nil {
				t.Fatal("restore: ", err)
			}
		}
		if got, _ := d.CurrentScreensaver(); got != orig {
			t.Errorf("current %04x, original %04x not restored", got, orig)
		}
	}
}

func testPNG() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 640, 400))
	for y := range 400 {
		for x := range 640 {
			img.Set(x, y, color.RGBA{uint8(x / 3), uint8(y / 2), 160, 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// TestLiveSlideshow fills two slots, runs them as a slideshow, then erases
// them and puts the original image back: ANKER_LIVE=1 go test -run LiveSlideshow -v
func TestLiveSlideshow(t *testing.T) {
	if os.Getenv("ANKER_LIVE") == "" {
		t.Skip("set ANKER_LIVE=1 with the hub plugged in")
	}
	d, err := OpenDock()
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	orig, _ := d.CurrentScreensaver()
	before, _ := d.Carousel()
	backup, err := d.ReadScreensaver()
	if err != nil || (orig != 0 && crc16(backup) != orig) {
		t.Fatalf("no backup of %04x: %v", orig, err)
	}
	saveBackup(t, backup)
	t.Logf("before: current %04x, %+v", orig, before)
	defer func() { // restore, whatever happened
		_ = d.SetSlideshow(false)
		_ = d.EraseScreensavers()
		if backup != nil {
			if err := d.UploadScreensaver(backup, nil); err != nil {
				t.Error("restore: ", err)
			}
		}
		_, _ = d.SetSlideshowInterval(before.IntervalS)
		cur, _ := d.CurrentScreensaver()
		c, _ := d.Carousel()
		t.Logf("after: current %04x, %+v", cur, c)
		if cur != orig || c.Count != before.Count || c.Enabled != before.Enabled {
			t.Errorf("not restored: current %04x (was %04x), %+v (was %+v)", cur, orig, c, before)
		}
	}()

	if err := d.EraseScreensavers(); err != nil {
		t.Fatal(err)
	}
	if c, _ := d.Carousel(); c.Count != 0 {
		t.Fatalf("after erase %+v", c)
	}
	for _, shade := range []uint8{40, 200} {
		img, err := PrepareScreensaver(solidPNG(shade))
		if err != nil {
			t.Fatal(err)
		}
		if err := d.UploadScreensaver(img, nil); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := d.SetSlideshowInterval(5); err != nil || got != 5 {
		t.Errorf("interval %d, %v", got, err)
	}
	if err := d.SetSlideshow(true); err != nil {
		t.Fatal(err)
	}
	c, _ := d.Carousel()
	t.Logf("slideshow: %+v", c)
	if !c.Enabled || c.Count != 2 || c.IntervalS != 5 {
		t.Errorf("slideshow %+v", c)
	}
}

func solidPNG(v uint8) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 320, 240))
	for i := range img.Pix {
		img.Pix[i] = v
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// saveBackup keeps the hub's image where a reboot doesn't wipe it.
func saveBackup(t *testing.T, img []byte) {
	if img == nil {
		return
	}
	dir, _ := os.UserConfigDir()
	path := fmt.Sprintf("%s/Anker Hub/screensaver-backup-%04x.jpg", dir, crc16(img))
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, img, 0o644); err != nil {
		t.Fatal("backup: ", err)
	}
	t.Log("backup: ", path)
}

// TestLiveReminder turns the eye-care reminder on at 30 min, then puts it
// back: ANKER_LIVE=1 go test -run LiveReminder -v
func TestLiveReminder(t *testing.T) {
	if os.Getenv("ANKER_LIVE") == "" {
		t.Skip("set ANKER_LIVE=1 with the hub plugged in")
	}
	d, err := OpenDock()
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	before, err := d.Reminder()
	if err != nil {
		t.Fatal(err)
	}
	p0, _ := d.focusParams()
	defer func() {
		_ = d.SetReminder(before.On)
		_ = d.SetReminderMinutes(before.Minutes)
		got, _ := d.Reminder()
		p1, _ := d.focusParams()
		if got != before || p1 != p0 {
			t.Errorf("not restored: %+v %+v, was %+v %+v", got, p1, before, p0)
		}
	}()
	if err := d.SetReminder(true); err != nil {
		t.Fatal(err)
	}
	if err := d.SetReminderMinutes(30); err != nil {
		t.Fatal(err)
	}
	got, err := d.Reminder()
	t.Logf("before %+v, now %+v", before, got)
	if err != nil || got != (Reminder{On: true, Minutes: 30}) {
		t.Errorf("reminder %+v, %v", got, err)
	}
}
