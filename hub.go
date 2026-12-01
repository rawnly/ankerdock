package main

import (
	"fmt"
	"sync"
	"time"
)

// Snapshot is everything the view shows, read from the dock.
type Snapshot struct {
	Connected bool
	Err       string
	Firmware  Firmware
	Settings  Settings
	Ports     PortInfo
	Power     Power
	Pomodoro  Pomodoro
	At        time.Time

	SaverCRC uint16 // the image the hub shows; 0 for none
	Carousel Carousel
	// Preview is the JPEG of SaverCRC, read from the hub; nil until read.
	Preview  []byte
	Reminder Reminder
	// Upload is the progress of an image going to the hub, 0–1; -1 when idle.
	Upload float64
}

// Hub owns the serial port on one goroutine: it polls the dock and runs
// the user's commands in order, so the UI thread never waits on the port.
type Hub struct {
	mu    sync.Mutex
	snap  Snapshot
	quiet quietFile

	ops      chan func(*Dock) error
	onChange func()
	open     func() (*Dock, error)
}

func NewHub(onChange func()) *Hub {
	return &Hub{ops: make(chan func(*Dock) error, 32), onChange: onChange, open: OpenDock, snap: Snapshot{Upload: -1}, quiet: defaultQuiet()}
}

func (h *Hub) Quiet() quietFile {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.quiet
}

// SetQuiet keeps the schedule and applies it on the next pass over the port.
func (h *Hub) SetQuiet(q QuietHours) {
	h.mu.Lock()
	h.quiet.Enabled, h.quiet.Start, h.quiet.End, h.quiet.Dim = q.Enabled, q.Start, q.End, q.Dim
	saved := h.quiet
	h.mu.Unlock()
	if err := saveQuiet(saved); err != nil {
		h.SetError(err.Error())
	}
	h.Refresh()
}

func (h *Hub) Snapshot() Snapshot {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.snap
}

// Do queues a command; it runs after the commands queued before it.
func (h *Hub) Do(op func(*Dock) error) {
	select {
	case h.ops <- op:
	default: // full queue: drop it, the user can retry
	}
}

func (h *Hub) update(fn func(*Snapshot)) {
	h.mu.Lock()
	fn(&h.snap)
	h.mu.Unlock()
	if h.onChange != nil {
		h.onChange()
	}
}

// Run polls every interval until stop closes.
func (h *Hub) Run(interval time.Duration, stop <-chan struct{}) {
	var d *Dock
	defer func() {
		if d != nil {
			h.leaveQuiet(d) // don't leave the dock dimmed after quit
			d.Close()
		}
	}()
	tick := time.NewTicker(interval)
	defer tick.Stop()
	fail := func(err error) {
		if d != nil {
			d.Close()
			d = nil
		}
		h.update(func(s *Snapshot) { s.Connected, s.Err = false, err.Error() })
	}
	for {
		if d == nil {
			var err error
			if d, err = h.open(); err != nil {
				d = nil
				fail(err)
			} else if err := h.poll(d, true); err != nil {
				fail(err)
			} else {
				h.enforceQuiet(d, time.Now())
			}
		}
		select {
		case <-stop:
			return
		case op := <-h.ops:
			if d == nil {
				continue
			}
			err := op(d)
			if err == errTimeout {
				fail(err)
				continue
			}
			h.update(func(s *Snapshot) { s.Err = errText(err) })
			if err := h.poll(d, false); err != nil {
				fail(err)
			} else {
				h.enforceQuiet(d, time.Now())
			}
		case <-tick.C:
			if d != nil {
				if err := h.poll(d, false); err != nil {
					fail(err)
				} else {
					h.enforceQuiet(d, time.Now())
				}
			}
		}
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// poll reads the live state; full also reads what rarely changes.
func (h *Hub) poll(d *Dock, full bool) error {
	var s Snapshot
	var err error
	if full {
		if s.Firmware, err = d.Firmware(); err != nil {
			return err
		}
	}
	if s.Settings, err = d.Settings(); err != nil {
		return err
	}
	if s.Ports, err = d.PortInfo(); err != nil {
		return err
	}
	if s.Power, err = d.Power(); err != nil {
		return err
	}
	if s.Pomodoro, err = d.Pomodoro(); err != nil {
		return err
	}
	if s.Reminder, err = d.Reminder(); err != nil {
		return err
	}
	if s.SaverCRC, err = d.CurrentScreensaver(); err != nil {
		return err
	}
	if s.Carousel, err = d.Carousel(); err != nil {
		return err
	}
	cur := h.Snapshot()
	s.Preview = cur.Preview
	if s.SaverCRC == 0 {
		s.Preview = nil
	} else if s.Preview == nil || crc16(s.Preview) != s.SaverCRC {
		// A new image on the hub: read it back for the preview (about 0.1 s).
		if s.Preview, err = d.ReadScreensaver(); err != nil {
			return err
		}
	}
	h.update(func(cur *Snapshot) {
		s.Upload = cur.Upload
		if !full {
			s.Firmware = cur.Firmware
		}
		if cur.Connected {
			s.Err = cur.Err // keep a command's error until the next one
		}
		s.Connected, s.At = true, time.Now()
		*cur = s
	})
	return nil
}

// sendImages erases the hub's images and uploads imgs, reporting progress
// over all of them.
func (h *Hub) sendImages(d *Dock, imgs [][]byte) error {
	if err := d.EraseScreensavers(); err != nil {
		return err
	}
	for i, img := range imgs {
		err := d.UploadScreensaver(img, func(p float64) {
			h.update(func(s *Snapshot) { s.Upload = (float64(i) + p) / float64(len(imgs)) })
		})
		if err != nil {
			return fmt.Errorf("image %d of %d: %w", i+1, len(imgs), err)
		}
	}
	return nil
}

// SetImage makes img, from PrepareScreensaver, the hub's only screensaver,
// in place of any slideshow.
func (h *Hub) SetImage(img []byte) {
	h.update(func(s *Snapshot) { s.Upload = 0 })
	h.Do(func(d *Dock) error {
		defer h.update(func(s *Snapshot) { s.Upload = -1 })
		if err := d.SetSlideshow(false); err != nil {
			return err
		}
		if err := h.sendImages(d, [][]byte{img}); err != nil {
			return err
		}
		h.update(func(s *Snapshot) { s.SaverCRC, s.Preview = crc16(img), img })
		return d.SetScreensaver(true)
	})
}

// SendSlideshow replaces the hub's images with imgs and shows them in turn,
// each for interval seconds.
func (h *Hub) SendSlideshow(imgs [][]byte, interval int) {
	if len(imgs) == 0 || len(imgs) > saverSlots {
		h.SetError(fmt.Sprintf("a slideshow has 1–%d images", saverSlots))
		return
	}
	h.update(func(s *Snapshot) { s.Upload = 0 })
	h.Do(func(d *Dock) error {
		defer h.update(func(s *Snapshot) { s.Upload = -1 })
		if err := d.SetSlideshow(false); err != nil {
			return err
		}
		if err := h.sendImages(d, imgs); err != nil {
			return err
		}
		if _, err := d.SetSlideshowInterval(interval); err != nil {
			return err
		}
		if err := d.SetSlideshow(true); err != nil {
			return err
		}
		if c, err := d.Carousel(); err == nil && c.Count != len(imgs) {
			return fmt.Errorf("hub stored %d of %d images", c.Count, len(imgs))
		}
		return nil
	})
}

// StopSlideshow goes back to showing one image.
func (h *Hub) StopSlideshow() { h.Do(func(d *Dock) error { return d.SetSlideshow(false) }) }

// SetSlideshowInterval changes how long each image shows.
func (h *Hub) SetSlideshowInterval(sec int) {
	h.Do(func(d *Dock) error { _, err := d.SetSlideshowInterval(sec); return err })
}

// DeleteScreensaver removes the image the hub shows and turns the
// screensaver off, which has nothing left to show.
func (h *Hub) DeleteScreensaver() {
	h.Do(func(d *Dock) error {
		crc, err := d.CurrentScreensaver()
		if err != nil || crc == 0 {
			return err
		}
		if err := d.DeleteScreensaver(crc); err != nil {
			return err
		}
		return d.SetScreensaver(false)
	})
}

// Refresh reads the hub now rather than at the next tick.
func (h *Hub) Refresh() { h.Do(func(*Dock) error { return nil }) }

func (h *Hub) SetError(msg string) { h.update(func(s *Snapshot) { s.Err = msg }) }
func (h *Hub) ClearError()         { h.SetError("") }
