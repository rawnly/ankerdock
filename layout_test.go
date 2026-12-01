package main

import (
	"image"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestViewFitsThePanel squeezes the view the way a display with little room
// does, across and down: the flyout measures the view and is as tall as the
// tab it shows, so these are the sizes it can still be forced into. Every tab
// keeps its tabs, its footer and its controls inside the panel, and draws the
// same frame twice, so nothing moves on its own.
func TestViewFitsThePanel(t *testing.T) {
	d, _ := fakeDock(t)
	a := testApp(t)
	a.hub = NewHub(nil)
	if err := a.hub.poll(d, true); err != nil {
		t.Fatal(err)
	}
	a.hub.snap.Connected = true
	sizes := [][2]int{{368, 708}, {368, 520}, {368, 360}, {320, 708}, {280, 480}}
	for _, size := range sizes {
		tt := ui.NewTester(a.view, size[0], size[1])
		for _, tab := range []string{"Status", "Screen", "Monitor", "Focus"} {
			if err := tt.Click(tab); err != nil {
				t.Fatal(err)
			}
			for _, label := range []string{"Status", "Focus", "Connected", "Firmware v0.0.0.3 · UI ver0.1.0"} {
				inPanel(t, tt, size, tab, label)
			}
			if first, second := tt.Image(), tt.Image(); !sameImage(first, second) {
				t.Errorf("%dx%d %s: the frame changed on its own", size[0], size[1], tab)
			}
		}
	}

	// The slideshow's tiles are as wide as the panel leaves them: a full row
	// of four, the add button last, stays inside at any width.
	for range 3 {
		if err := a.slides.Add(testPNG()); err != nil {
			t.Fatal(err)
		}
	}
	for _, w := range []int{368, 320, 280} {
		size := [2]int{w, 708}
		tt := ui.NewTester(a.view, w, size[1])
		for _, label := range []string{"Screen", "Slideshow"} {
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
		}
		inPanel(t, tt, size, "Slideshow", "Add images")
	}
}

// inPanel fails when what label names is not drawn inside the panel.
func inPanel(t *testing.T, tt *ui.Tester, size [2]int, tab, label string) {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("%dx%d %s: no %q", size[0], size[1], tab, label)
	}
	// 8 DIPs in: the panel pads its content, so nothing it draws sits on the edge.
	if w, h := float32(size[0]), float32(size[1]); r.X < 8 || r.Y < 8 || r.X+r.W > w-8 || r.Y+r.H > h-8 {
		t.Errorf("%dx%d %s: %q at %+v is off the panel", size[0], size[1], tab, label, r)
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
