package main

// Capturing the panel, for looking at the UI without a pointer: run the app
// with ANKER_SHOT set to a directory and it opens the panel, writes a PNG
// and the size of every tab there, and quits. mise run shot does that.
//
// The view runs headless in tests (TestSnapshot), but only a flyout measures
// its content, so this is how the panel's height per tab is checked.

import (
	"log"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/egoist/mygo"
)

// shot is one capture: a tab, in the mode of the Screen tab it shows, or the
// settings view over it.
type shot struct {
	name     string
	tab      int
	saver    int
	settings bool
}

var shotsToTake = []shot{
	{name: "Status", tab: TabStatus},
	{name: "Screen", tab: TabScreen, saver: ModeImage},
	{name: "Slideshow", tab: TabScreen, saver: ModeSlideshow},
	{name: "Monitor", tab: TabMonitor},
	{name: "Focus", tab: TabFocus},
	{name: "Settings", tab: TabStatus, settings: true},
}

func (a *app) shots(dir string) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Print("shots: ", err)
		return
	}
	a.toggle()
	go func() {
		time.Sleep(2 * time.Second) // the first poll fills the snapshot
		for _, s := range shotsToTake {
			mygo.RunOnMain(func() {
				if a.panel == nil { // a focusable panel closes as the app loses the keyboard
					a.toggle()
				}
				a.tab, a.saverMode, a.settingsOpen = s.tab, s.saver, s.settings
				if a.panel != nil {
					a.panel.Invalidate()
				}
			})
			time.Sleep(700 * time.Millisecond) // two frames: one to measure
			var png []byte
			var w, h int
			mygo.RunOnMain(func() {
				if a.panel == nil {
					return
				}
				w, h = a.panel.ContentSize()
				png, _ = a.panel.CapturePage()
			})
			if png == nil {
				continue
			}
			_ = os.WriteFile(filepath.Join(dir, s.name+".png"), png, 0o644)
			_ = os.WriteFile(filepath.Join(dir, s.name+".size"), []byte(strconv.Itoa(w)+"x"+strconv.Itoa(h)), 0o644)
		}
		mygo.RunOnMain(mygo.App.Quit)
	}()
}
