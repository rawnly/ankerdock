package main

import (
	"os"
	"testing"
)

func TestEDIDID(t *testing.T) {
	// "GSM": G=7, S=19, M=13 packed 5 bits each.
	s := Screen{Vendor: 7<<10 | 19<<5 | 13, Model: 0x780E}
	if got := s.EDIDID(); got != "GSM780E" {
		t.Errorf("got %s", got)
	}
	if m := (Mode{W: 1920, H: 1080, PW: 3840, PH: 2160, Hz: 144}); m.String() != "1920×1080 HiDPI · 144 Hz" {
		t.Errorf("mode %s", m)
	}
}

// TestLiveDisplays only reads: ANKER_LIVE=1 go test -run LiveDisplays -v
func TestLiveDisplays(t *testing.T) {
	if os.Getenv("ANKER_LIVE") == "" {
		t.Skip("set ANKER_LIVE=1")
	}
	list, err := screens()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range list {
		t.Logf("%d %s builtin=%v main=%v mirror=%v at %d,%d mode %v", s.ID, s.EDIDID(), s.Builtin, s.Main, s.Mirrored, s.X, s.Y, s.Mode)
	}
	d, err := OpenDock()
	if err != nil {
		t.Fatal(err)
	}
	p, err := d.PortInfo()
	d.Close()
	if err != nil || p.HDMI == nil {
		t.Skip("no HDMI monitor on the hub")
	}
	s, ok := ScreenFor(p.HDMI.EDID)
	if !ok {
		t.Fatalf("no macOS display for hub id %s", p.HDMI.EDID)
	}
	modes := Modes(s.ID)
	t.Logf("%s: %d modes, first %v", p.HDMI.Name, len(modes), modes[:min(8, len(modes))])
	found := false
	for _, m := range modes {
		found = found || m == s.Mode
	}
	if !found {
		t.Errorf("current mode %v not among the modes", s.Mode)
	}
}

// TestLiveSetMode switches the hub's HDMI monitor to another refresh rate
// and back (the screen blanks twice): ANKER_LIVE=1 ANKER_DISPLAY=1 go test -run LiveSetMode -v
func TestLiveSetMode(t *testing.T) {
	if os.Getenv("ANKER_DISPLAY") == "" {
		t.Skip("set ANKER_DISPLAY=1: the monitor blanks")
	}
	d, err := OpenDock()
	if err != nil {
		t.Fatal(err)
	}
	p, _ := d.PortInfo()
	d.Close()
	if p.HDMI == nil {
		t.Skip("no HDMI monitor")
	}
	s, ok := ScreenFor(p.HDMI.EDID)
	if !ok {
		t.Fatal("no macOS display")
	}
	orig := s.Mode
	var other Mode
	for _, m := range Modes(s.ID) {
		if m.W == orig.W && m.H == orig.H && m.PW == orig.PW && m.Hz != orig.Hz && m.Hz >= 60 {
			other = m
			break
		}
	}
	if other.W == 0 {
		t.Skip("no other rate")
	}
	defer func() {
		if err := SetMode(s.ID, orig); err != nil {
			t.Error("restore: ", err)
		}
		now, _ := ScreenFor(p.HDMI.EDID)
		t.Logf("restored: %v", now.Mode)
		if now.Mode != orig {
			t.Errorf("mode %v, want %v", now.Mode, orig)
		}
	}()
	if err := SetMode(s.ID, other); err != nil {
		t.Fatal(err)
	}
	now, _ := ScreenFor(p.HDMI.EDID)
	t.Logf("%v → %v (hub sees %d Hz)", orig, now.Mode, func() int {
		d, _ := OpenDock()
		defer d.Close()
		p, _ := d.PortInfo()
		return p.HDMI.Hz
	}())
	if now.Mode != other {
		t.Errorf("mode %v, want %v", now.Mode, other)
	}
}
