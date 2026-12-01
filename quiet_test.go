package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestQuietWindow(t *testing.T) {
	night := time.Date(2026, 1, 2, 23, 30, 0, 0, time.Local)
	morning := time.Date(2026, 1, 2, 6, 59, 0, 0, time.Local)
	day := time.Date(2026, 1, 2, 12, 0, 0, 0, time.Local)
	end := time.Date(2026, 1, 2, 7, 0, 0, 0, time.Local)
	q := QuietHours{Enabled: true, Start: 22 * 60, End: 7 * 60}
	if !q.Active(night) || !q.Active(morning) || q.Active(day) || q.Active(end) {
		t.Fatalf("overnight: night %v morning %v day %v end %v", q.Active(night), q.Active(morning), q.Active(day), q.Active(end))
	}
	work := QuietHours{Enabled: true, Start: 9 * 60, End: 17 * 60}
	if work.Active(time.Date(2026, 1, 2, 8, 59, 0, 0, time.Local)) || !work.Active(time.Date(2026, 1, 2, 9, 0, 0, 0, time.Local)) || work.Active(time.Date(2026, 1, 2, 17, 0, 0, 0, time.Local)) {
		t.Fatal("day window")
	}
	if (QuietHours{Enabled: true, Start: 10, End: 10}).Active(day) || (QuietHours{Start: 22 * 60, End: 7 * 60}).Active(night) {
		t.Fatal("equal times or a disabled schedule should not run")
	}
}

func useQuietDir(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	old := quietConfigPath
	quietConfigPath = func() string { return filepath.Join(dir, "quiet.json") }
	t.Cleanup(func() { quietConfigPath = old })
}

// sentHas waits until the fake hub's reader has copied the bytes off the pipe.
func sentHas(t *testing.T, sent *sentLog, sub []byte) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for !sent.has(sub) {
		if time.Now().After(deadline) {
			t.Fatalf("missing %x", sub)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestQuietAppliesAndRestores(t *testing.T) {
	useQuietDir(t)
	d, sent := fakeDock(t)
	h := NewHub(nil)
	if err := h.poll(d, true); err != nil {
		t.Fatal(err)
	}
	h.quiet = quietFile{Enabled: true, Start: 22 * 60, End: 7 * 60, Dim: true}
	h.enforceQuiet(d, time.Date(2026, 6, 1, 23, 0, 0, 0, time.Local))
	sentHas(t, sent, []byte{2, cmdScreensaver, 0})
	sentHas(t, sent, []byte{2, cmdBrightness, minBrightness})
	if q := h.Quiet(); !q.Held || q.Bright != 80 || !q.Saver || !q.Dimmed {
		t.Fatalf("held %+v", q)
	}
	// The next poll would see the dimmed dock. The fake keeps answering 80 / on.
	h.mu.Lock()
	h.snap.Settings.Screensaver = false
	h.snap.Settings.Brightness = minBrightness
	h.mu.Unlock()
	h.enforceQuiet(d, time.Date(2026, 6, 2, 8, 0, 0, 0, time.Local))
	sentHas(t, sent, []byte{2, cmdScreensaver, 1})
	sentHas(t, sent, []byte{2, cmdBrightness, 80})
	if h.Quiet().Held {
		t.Fatal("still held")
	}
	if got := loadQuiet(); !got.Enabled || got.Start != 22*60 || !got.Dim || got.Held {
		t.Fatalf("load %+v", got)
	}
}

func TestQuietWithoutDimLeavesBrightness(t *testing.T) {
	useQuietDir(t)
	d, sent := fakeDock(t)
	h := NewHub(nil)
	if err := h.poll(d, true); err != nil {
		t.Fatal(err)
	}
	h.quiet = quietFile{Enabled: true, Start: 0, End: 60, Dim: false}
	h.enforceQuiet(d, time.Date(2026, 6, 1, 0, 30, 0, 0, time.Local))
	sentHas(t, sent, []byte{2, cmdScreensaver, 0})
	if sent.has([]byte{2, cmdBrightness}) {
		t.Error("brightness changed without the dim toggle")
	}
}
