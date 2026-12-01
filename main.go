// Anker Hub is a menu bar app for the Anker Desktop USB-C Hub (A210C): it
// shows what is plugged in and the power flowing, and sets the hub's screen.
//
//	go tool mygo dev
package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// app's fields are read and changed on the main thread only.
type app struct {
	hub   *Hub
	tray  *mygo.Tray
	panel *mygo.Window // the open panel, or nil

	// The controls' values. They follow the dock, except for a moment after
	// the user changes one, so a poll doesn't snap a dragged slider back.
	bright      float64
	screensaver bool
	pomoMin     float64
	touched     time.Time

	tab           int
	notice        string
	noticeUntil   time.Time
	confirmDelete time.Time // the Delete button asks again until then

	previewBmp *ui.Bitmap // the decoded preview, made once per image
	previewCRC uint16

	saverMode   int // ModeImage or ModeSlideshow; -1 until the hub is read
	slides      Slides
	thumbs      map[string]*ui.Bitmap
	intervalIdx float64 // into intervals; -1 until the hub is read

	settingsOpen bool
	lockSel      string
	langSel      string
	reminderOn   bool
	reminderMin  float64
	confirmReset time.Time

	quietOn              bool
	ethernetTest         string
	ethernetTestRunning  bool
	quietDim             bool
	quietStart, quietEnd time.Time

	screenList []Screen // macOS's displays, read at most once a second
	screensAt  time.Time
	modes      map[uint32][]Mode
	// macOS's display calls; swapped in tests.
	listScreens func() ([]Screen, error)
	listModes   func(uint32) []Mode

	pickFiles   func(parent *mygo.Window, multiple bool) ([]string, error) // the image dialog; swapped in tests
	pickingFile atomic.Bool
}

func newApp() *app {
	q := defaultQuiet()
	return &app{saverMode: -1, intervalIdx: -1, slides: defaultSlides(), thumbs: map[string]*ui.Bitmap{}, modes: map[uint32][]Mode{}, reminderMin: 45, pickFiles: pickImages, listScreens: screens, listModes: Modes, quietStart: clock(q.Start), quietEnd: clock(q.End)}
}

func (a *app) useQuiet(q quietFile) {
	a.quietOn, a.quietDim = q.Enabled, q.Dim
	a.quietStart, a.quietEnd = clock(q.Start), clock(q.End)
	a.hub.mu.Lock()
	a.hub.quiet = q
	a.hub.mu.Unlock()
}

func (a *app) pushQuiet() {
	a.hub.SetQuiet(QuietHours{Enabled: a.quietOn, Start: minutesOf(a.quietStart), End: minutesOf(a.quietEnd), Dim: a.quietDim})
}

func (a *app) quietNow() bool {
	return QuietHours{Enabled: a.quietOn, Start: minutesOf(a.quietStart), End: minutesOf(a.quietEnd)}.Active(time.Now())
}

// pickImages asks for pictures to show on the hub.
func pickImages(parent *mygo.Window, multiple bool) ([]string, error) {
	return mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:   parent,
		Title:    "Choose screensaver images",
		Filters:  []mygo.FileFilter{{Name: "Images", Extensions: []string{"png", "jpg", "jpeg", "gif", "webp"}}},
		Multiple: multiple,
	})
}

func (a *app) toggle() {
	if a.panel != nil {
		a.panel.Close()
		return
	}
	// Not a system popover: that one draws an arrow at the tray icon. A
	// plain flyout with rounded corners sits under the menu bar as the
	// panels of the other menu bar apps do.
	//
	// The panel is as tall as the tab it shows, between a bound either way:
	// Fill and Grow measure as their content here, so a short tab shows a
	// short panel, and one that needs more than MaxHeight scrolls instead.
	a.panel = mygo.NewFlyout(mygo.FlyoutOptions{
		Tray:         a.tray,
		Placement:    mygo.PlacementBottom,
		Gap:          6,
		Width:        panelW,
		Height:       panelH, // until the content is measured
		FitContent:   true,
		MinWidth:     panelW,
		MaxWidth:     panelW,
		MinHeight:    220,
		MaxHeight:    720,
		Focusable:    true,
		Shadow:       true,
		CornerRadius: 16,
		Content:      ui.View(a.view),
	})
	a.panel.OnClose(func(e *mygo.CloseEvent) {
		if a.pickingFile.Load() {
			e.PreventDefault()
		}
	})
	a.panel.OnClosed(func() { a.panel = nil })
}

func (a *app) ready() {
	a.useQuiet(loadQuiet())
	var err error
	a.tray, err = mygo.NewTray(mygo.TrayOptions{Icon: trayIcon(), IconIsTemplate: true, ToolTip: "Anker Hub"})
	if err != nil {
		log.Fatal("tray: ", err)
	}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: "Open Anker Hub", Click: func(*mygo.MenuItem, *mygo.Window) { a.toggle() }},
		{Label: "Start focus timer", Click: func(*mygo.MenuItem, *mygo.Window) { a.hub.Do((*Dock).StartPomodoro) }},
		mygo.Separator(),
		{Role: mygo.RoleQuit},
	})
	if runtime.GOOS == "linux" {
		a.tray.SetMenu(menu)
	} else {
		a.tray.OnClick(a.toggle)
		a.tray.OnRightClick(func() {
			if a.panel != nil {
				a.panel.Close()
			}
			a.tray.SetMenu(menu)
			defer a.tray.SetMenu(nil)
			a.tray.PopUpMenu()
		})
	}

	if dir := os.Getenv("ANKER_SHOT"); dir != "" { // mise run shot
		a.shots(dir)
	}

	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { a.hub.Run(time.Second, stop); close(done) }()
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		close(stop)
		<-done // releases the dock's "connected" screen
		a.tray.Destroy()
	})
}

// trayIcon draws a hub: a rounded slab with three ports, black for macOS to tint.
func trayIcon() []byte {
	const s = 36
	img := image.NewNRGBA(image.Rect(0, 0, s, s))
	ink := color.NRGBA{A: 255}
	if runtime.GOOS != "darwin" {
		ink = color.NRGBA{R: 79, G: 124, B: 255, A: 255}
	}
	in := func(x, y, x0, y0, x1, y1, r float64) bool {
		cx, cy := max(x0+r, min(x, x1-r)), max(y0+r, min(y, y1-r))
		return (x-cx)*(x-cx)+(y-cy)*(y-cy) <= r*r
	}
	for y := range s {
		for x := range s {
			px, py := float64(x)+.5, float64(y)+.5
			body := in(px, py, 3, 10, 33, 26, 4) && !in(px, py, 5.5, 12.5, 30.5, 23.5, 2)
			port := in(px, py, 8, 16, 13, 20, 1) || in(px, py, 15.5, 16, 20.5, 20, 1) || in(px, py, 23, 16, 28, 20, 1)
			if body || port {
				img.Set(x, y, ink)
			}
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func main() {
	a := newApp()
	a.hub = NewHub(func() {
		mygo.RunOnMain(func() {
			if a.panel != nil {
				a.panel.Invalidate()
			}
		})
	})
	mygo.App.SetName("Anker Hub")
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.WhenReady(a.ready)
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
