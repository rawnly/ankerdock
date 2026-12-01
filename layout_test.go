package main

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestViewFitsThePanel resizes the view to the heights the panel takes on
// a display with less room: every tab keeps its footer and its tabs in
// sight, and draws the same frame twice, so nothing moves on its own.
func TestViewFitsThePanel(t *testing.T) {
	d, _ := fakeDock(t)
	a := testApp(t)
	a.hub = NewHub(nil)
	if err := a.hub.poll(d, true); err != nil {
		t.Fatal(err)
	}
	a.hub.snap.Connected = true
	for _, size := range [][2]int{{368, 708}, {368, 520}, {368, 360}} {
		w, h := float32(size[0]), float32(size[1])
		tt := ui.NewTester(a.view, size[0], size[1])
		for _, tab := range []string{"Status", "Screen", "Monitor", "Focus"} {
			if err := tt.Click(tab); err != nil {
				t.Fatal(err)
			}
			for _, label := range []string{"Status", "Focus", "Connected", "Firmware v0.0.0.3 · UI ver0.1.0"} {
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("%dx%d %s: no %q", size[0], size[1], tab, label)
				}
				if r.X < 0 || r.Y < 0 || r.X+r.W > w || r.Y+r.H > h {
					t.Errorf("%dx%d %s: %q at %+v is off the panel", size[0], size[1], tab, label, r)
				}
			}
			if first, second := tt.Image(), tt.Image(); !sameImage(first, second) {
				t.Errorf("%dx%d %s: the frame changed on its own", size[0], size[1], tab)
			}
		}
	}
}

// sameImage tells two frames apart, pixel for pixel.
func sameImage(a, b *image.RGBA) bool {
	if a.Bounds() != b.Bounds() {
		return false
	}
	for y := a.Bounds().Min.Y; y < a.Bounds().Max.Y; y++ {
		for x := a.Bounds().Min.X; x < a.Bounds().Max.X; x++ {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				return false
			}
		}
	}
	return true
}
