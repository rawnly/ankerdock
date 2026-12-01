package main

// Quiet hours are this Mac's schedule, not the hub's: while Anker Hub is
// running, the dock's screensaver stays off, and brightness can sit at its
// lowest. The saved brightness and screensaver are what was showing when
// the window began, so a restart mid-window does not restore the dim.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

const minBrightness = 20

// QuietHours is a daily window. Start and End are minutes from midnight;
// an end before the start runs overnight. Equal times never begin.
type QuietHours struct {
	Enabled bool
	Start   int
	End     int
	Dim     bool
}

func (q QuietHours) Active(now time.Time) bool {
	if !q.Enabled || q.Start == q.End {
		return false
	}
	m := minutesOf(now)
	if q.Start < q.End {
		return m >= q.Start && m < q.End
	}
	return m >= q.Start || m < q.End
}

func minutesOf(t time.Time) int { return t.Hour()*60 + t.Minute() }

func clock(min int) time.Time {
	min = ((min % 1440) + 1440) % 1440
	return time.Date(2000, 1, 1, min/60, min%60, 0, 0, time.Local)
}

// quietFile is QuietHours plus the values to put back when the window ends.
type quietFile struct {
	Enabled bool `json:"enabled"`
	Start   int  `json:"start"`
	End     int  `json:"end"`
	Dim     bool `json:"dim"`
	Held    bool `json:"held"`
	Bright  int  `json:"bright"`
	Saver   bool `json:"saver"`
	Dimmed  bool `json:"dimmed"`
}

func (q quietFile) hours() QuietHours {
	return QuietHours{Enabled: q.Enabled, Start: q.Start, End: q.End, Dim: q.Dim}
}

func defaultQuiet() quietFile {
	return quietFile{Start: 22 * 60, End: 7 * 60}
}

var quietConfigPath = func() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "Anker Hub", "quiet.json")
}

func loadQuiet() quietFile {
	q := defaultQuiet()
	b, err := os.ReadFile(quietConfigPath())
	if err != nil {
		return q
	}
	if json.Unmarshal(b, &q) != nil {
		return defaultQuiet()
	}
	q.Start, q.End = minutesOf(clock(q.Start)), minutesOf(clock(q.End))
	if q.Bright == 0 {
		q.Bright = minBrightness
	}
	return q
}

// enforceQuiet applies the schedule after a poll, or puts the dock back
// when the window has ended. It sends a setter only when the dock differs.
func (h *Hub) enforceQuiet(d *Dock, now time.Time) {
	h.mu.Lock()
	q := h.quiet
	h.mu.Unlock()
	before := q
	s := h.Snapshot()
	want := q.hours().Active(now)
	if want && !q.Held {
		q.Held = true
		q.Bright = s.Settings.Brightness
		q.Saver = s.Settings.Screensaver
		q.Dimmed = false
	}
	if want && q.Dim && !q.Dimmed {
		// Remember the brightness before the first dim, not the 20% we set.
		if s.Settings.Brightness != minBrightness {
			q.Bright = s.Settings.Brightness
		}
		q.Dimmed = true
	}
	if heldChanged(before, q) {
		h.storeQuietHeld(q)
	}
	err := h.applyQuiet(d, q, s, want)
	if err != nil {
		h.SetError(err.Error())
		return
	}
	if !want && q.Held {
		q.Held, q.Dimmed = false, false
		h.storeQuietHeld(q)
	}
}

func heldChanged(a, b quietFile) bool {
	return a.Held != b.Held || a.Bright != b.Bright || a.Saver != b.Saver || a.Dimmed != b.Dimmed
}

func (h *Hub) applyQuiet(d *Dock, q quietFile, s Snapshot, want bool) error {
	switch {
	case want:
		if s.Settings.Screensaver {
			if err := d.SetScreensaver(false); err != nil {
				return err
			}
		}
		if q.Dim && s.Settings.Brightness != minBrightness {
			return d.SetBrightness(minBrightness)
		}
		if !q.Dim && q.Dimmed {
			if s.Settings.Brightness != q.Bright {
				if err := d.SetBrightness(q.Bright); err != nil {
					return err
				}
			}
			q.Dimmed = false
			h.storeQuietHeld(q)
		}
	case q.Held:
		if s.Settings.Screensaver != q.Saver {
			if err := d.SetScreensaver(q.Saver); err != nil {
				return err
			}
		}
		if q.Dimmed && s.Settings.Brightness != q.Bright {
			return d.SetBrightness(q.Bright)
		}
	}
	return nil
}

func (h *Hub) storeQuietHeld(q quietFile) {
	h.mu.Lock()
	h.quiet.Held, h.quiet.Bright, h.quiet.Saver, h.quiet.Dimmed = q.Held, q.Bright, q.Saver, q.Dimmed
	saved := h.quiet
	h.mu.Unlock()
	if err := saveQuiet(saved); err != nil {
		h.SetError(err.Error())
	}
}

// leaveQuiet puts the dock back when the app quits during the window.
func (h *Hub) leaveQuiet(d *Dock) {
	h.mu.Lock()
	if !h.quiet.Held {
		h.mu.Unlock()
		return
	}
	q := h.quiet
	h.quiet.Enabled = false
	h.mu.Unlock()
	h.enforceQuiet(d, time.Now())
	h.mu.Lock()
	h.quiet.Enabled = q.Enabled
	saved := h.quiet
	h.mu.Unlock()
	_ = saveQuiet(saved)
}

func saveQuiet(q quietFile) error {
	b, err := json.Marshal(q)
	if err != nil {
		return err
	}
	path := quietConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}
