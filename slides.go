package main

// The slideshow's images live on this Mac, as Anker's app keeps them: the
// hub can't list what it stores, only count it. Sending the slideshow
// erases the hub's images and uploads these.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Slides is a folder of prepared screensaver JPEGs, in order.
type Slides struct{ Dir string }

func defaultSlides() Slides {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = os.TempDir()
	}
	return Slides{Dir: filepath.Join(dir, "Anker Hub", "slideshow")}
}

// List returns the images' paths, oldest first.
func (s Slides) List() []string {
	paths, _ := filepath.Glob(filepath.Join(s.Dir, "*.jpg"))
	sort.Strings(paths)
	return paths
}

// Add prepares a picture and saves it, if there is room on the hub.
func (s Slides) Add(src []byte) error {
	if len(s.List()) >= saverSlots {
		return fmt.Errorf("the hub holds %d images", saverSlots)
	}
	img, err := PrepareScreensaver(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o755); err != nil {
		return err
	}
	// The time keeps the order; the CRC tells images apart.
	name := fmt.Sprintf("%d-%04x.jpg", time.Now().UnixNano(), crc16(img))
	return os.WriteFile(filepath.Join(s.Dir, name), img, 0o644)
}

func (s Slides) Remove(path string) error {
	if filepath.Dir(path) != s.Dir {
		return fmt.Errorf("%s is not a slideshow image", path)
	}
	return os.Remove(path)
}

// Images reads them all, for sending.
func (s Slides) Images() ([][]byte, error) {
	var out [][]byte
	for _, p := range s.List() {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

// intervals are the slideshow's choices, in seconds.
var intervals = []int{3, 5, 10, 15, 30, 60, 120, 300, 600, 1800, 3600}

func intervalText(s int) string {
	switch {
	case s < 60:
		return fmt.Sprintf("%d s", s)
	case s < 3600:
		return fmt.Sprintf("%d min", s/60)
	}
	return fmt.Sprintf("%d h", s/3600)
}

// intervalIndex is the closest choice to s.
func intervalIndex(s int) int {
	best := 0
	for i, v := range intervals {
		if abs(v-s) < abs(intervals[best]-s) {
			best = i
		}
	}
	return best
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
