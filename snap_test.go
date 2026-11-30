package main

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestSnapshot writes each tab, from the live hub, to SNAP_DIR/<tab>.png.
func TestSnapshot(t *testing.T) {
	dir := os.Getenv("SNAP_DIR")
	if dir == "" {
		t.Skip("set SNAP_DIR")
	}
	a := newApp()
	a.hub = NewHub(nil)
	a.slides = Slides{Dir: filepath.Join(t.TempDir(), "slides")}
	for _, b := range [][]byte{testPNG(), solidPNG(70), solidPNG(160)} {
		if err := a.slides.Add(b); err != nil {
			t.Fatal(err)
		}
	}
	d, err := OpenDock()
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := a.hub.poll(d, true); err != nil {
		t.Fatal(err)
	}
	a.hub.snap.Connected = true
	tt := ui.NewTesterWith(a.view, panelW, panelH, ui.TesterOptions{Dark: true})
	tt.SetScale(2)
	for _, tab := range []string{"Status", "Screen", "Monitor", "Focus"} {
		if err := tt.Click(tab); err != nil {
			t.Fatal(err)
		}
		snap(t, tt, filepath.Join(dir, tab+".png"))
	}
	if err := tt.Click("Settings"); err != nil {
		t.Fatal(err)
	}
	snap(t, tt, filepath.Join(dir, "Settings.png"))
	if err := tt.Click("Done"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Screen"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Slideshow"); err != nil {
		t.Fatal(err)
	}
	snap(t, tt, filepath.Join(dir, "Slideshow.png"))
}

func snap(t *testing.T, tt *ui.Tester, path string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
