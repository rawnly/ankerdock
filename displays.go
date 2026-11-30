package main

// Monitor settings, as Anker Dock Manager changes them: with macOS's
// CoreGraphics, not the hub. Its display-manager module wraps the same
// calls (CGDisplayCopyAllDisplayModes, CGConfigureDisplayWithDisplayMode,
// CGConfigureDisplayMirrorOfDisplay, CGConfigureDisplayOrigin).

/*
#cgo LDFLAGS: -framework CoreGraphics -framework CoreFoundation
#include <CoreGraphics/CoreGraphics.h>

static CFDictionaryRef dupModesOption(void) {
	const void *k[] = { kCGDisplayShowDuplicateLowResolutionModes };
	const void *v[] = { kCFBooleanTrue };
	return CFDictionaryCreate(NULL, k, v, 1, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
}
*/
import "C"

import (
	"fmt"
	"math"
	"sort"
	"unsafe"
)

// Screen is a display macOS has online.
type Screen struct {
	ID       uint32
	Vendor   uint32 // EDID manufacturer id, as CGDisplayVendorNumber
	Model    uint32 // EDID product code
	Builtin  bool
	Main     bool
	Mirrored bool // in a mirror set
	X, Y     int
	Mode     Mode
}

// Mode is a resolution in points, its pixels, and a refresh rate.
type Mode struct {
	W, H   int     // points: the size the desktop has
	PW, PH int     // pixels sent to the monitor
	Hz     float64 // 0 when the display doesn't say
}

func (m Mode) HiDPI() bool { return m.PW > m.W }

func (m Mode) String() string {
	s := fmt.Sprintf("%d×%d", m.W, m.H)
	if m.HiDPI() {
		s += " HiDPI"
	}
	if m.Hz > 0 {
		s += fmt.Sprintf(" · %g Hz", math.Round(m.Hz*100)/100)
	}
	return s
}

// EDIDID is the id the hub reports for a monitor, as "GSM780E": the
// three-letter manufacturer and the product code in hex.
func (s Screen) EDIDID() string {
	v := s.Vendor
	l := func(sh uint) byte { return byte('A' - 1 + (v>>sh)&31) }
	return fmt.Sprintf("%c%c%c%04X", l(10), l(5), l(0), s.Model)
}

func screens() ([]Screen, error) {
	var ids [32]C.CGDirectDisplayID
	var n C.uint32_t
	if err := C.CGGetOnlineDisplayList(32, &ids[0], &n); err != 0 {
		return nil, fmt.Errorf("listing displays: error %d", err)
	}
	out := make([]Screen, 0, n)
	for _, id := range ids[:n] {
		b := C.CGDisplayBounds(id)
		s := Screen{
			ID: uint32(id), Vendor: uint32(C.CGDisplayVendorNumber(id)), Model: uint32(C.CGDisplayModelNumber(id)),
			Builtin: C.CGDisplayIsBuiltin(id) != 0, Main: C.CGDisplayIsMain(id) != 0,
			Mirrored: C.CGDisplayIsInMirrorSet(id) != 0,
			X:        int(b.origin.x), Y: int(b.origin.y),
		}
		if m := C.CGDisplayCopyDisplayMode(id); m != 0 {
			s.Mode = modeOf(m)
			C.CGDisplayModeRelease(m)
		}
		out = append(out, s)
	}
	return out, nil
}

func modeOf(m C.CGDisplayModeRef) Mode {
	return Mode{
		W: int(C.CGDisplayModeGetWidth(m)), H: int(C.CGDisplayModeGetHeight(m)),
		PW: int(C.CGDisplayModeGetPixelWidth(m)), PH: int(C.CGDisplayModeGetPixelHeight(m)),
		Hz: float64(C.CGDisplayModeGetRefreshRate(m)),
	}
}

// withModes calls fn with each desktop mode of display id; fn returns true to stop.
func withModes(id uint32, fn func(Mode, C.CGDisplayModeRef) bool) {
	opts := C.dupModesOption()
	defer C.CFRelease(C.CFTypeRef(opts))
	arr := C.CGDisplayCopyAllDisplayModes(C.CGDirectDisplayID(id), opts)
	if arr == 0 {
		return
	}
	defer C.CFRelease(C.CFTypeRef(arr))
	for i := range int(C.CFArrayGetCount(arr)) {
		m := C.CGDisplayModeRef(unsafe.Pointer(C.CFArrayGetValueAtIndex(arr, C.CFIndex(i))))
		if !C.CGDisplayModeIsUsableForDesktopGUI(m) {
			continue
		}
		if fn(modeOf(m), m) {
			return
		}
	}
}

// Modes lists display id's resolutions, largest first, each with its rates.
func Modes(id uint32) []Mode {
	seen := map[Mode]bool{}
	var out []Mode
	withModes(id, func(m Mode, _ C.CGDisplayModeRef) bool {
		if !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
		return false
	})
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.W*a.H != b.W*b.H {
			return a.W*a.H > b.W*b.H
		}
		if a.HiDPI() != b.HiDPI() {
			return a.HiDPI()
		}
		return a.Hz > b.Hz
	})
	return out
}

// SetMode switches display id to want, for this login session.
func SetMode(id uint32, want Mode) error {
	var err error = fmt.Errorf("display has no mode %v", want)
	withModes(id, func(m Mode, ref C.CGDisplayModeRef) bool {
		if m != want {
			return false
		}
		err = configure(func(cfg C.CGDisplayConfigRef) C.CGError {
			return C.CGConfigureDisplayWithDisplayMode(cfg, C.CGDirectDisplayID(id), ref, 0)
		})
		return true
	})
	return err
}

// Arrangement is how the external monitor sits with the built-in one; the
// values are Anker Dock Manager's.
type Arrangement int

const (
	ExtendBuiltinMain  Arrangement = iota // extended, menu bar on the laptop
	ExtendExternalMain                    // extended, menu bar on the monitor
	Mirror                                // the laptop mirrors the monitor
)

// Arrange sets how the monitor external sits with the built-in display, as
// Anker's configureDisplayModeMac does.
func Arrange(external uint32, a Arrangement) error {
	list, err := screens()
	if err != nil {
		return err
	}
	var ext, in *Screen
	for i := range list {
		switch {
		case list[i].ID == external:
			ext = &list[i]
		case list[i].Builtin:
			in = &list[i]
		}
	}
	if ext == nil || in == nil {
		return fmt.Errorf("needs the laptop's display and the monitor online")
	}
	return configure(func(cfg C.CGDisplayConfigRef) C.CGError {
		if a == Mirror {
			if e := C.CGConfigureDisplayOrigin(cfg, C.CGDirectDisplayID(ext.ID), 0, 0); e != 0 {
				return e
			}
			return C.CGConfigureDisplayMirrorOfDisplay(cfg, C.CGDirectDisplayID(in.ID), C.CGDirectDisplayID(ext.ID))
		}
		for _, s := range []*Screen{ext, in} {
			if s.Mirrored {
				if e := C.CGConfigureDisplayMirrorOfDisplay(cfg, C.CGDirectDisplayID(s.ID), C.kCGNullDirectDisplay); e != 0 {
					return e
				}
			}
		}
		if ext.Mirrored || in.Mirrored { // mirrored displays overlap: put them side by side
			in.X, in.Y, ext.X, ext.Y = 0, 0, in.Mode.W, 0
		}
		main := in
		if a == ExtendExternalMain {
			main = ext
		}
		// The display at the origin is the main one: shift everyone so it is.
		dx, dy := main.X, main.Y
		for _, s := range list {
			x, y := s.X, s.Y
			if s.ID == ext.ID {
				x, y = ext.X, ext.Y
			} else if s.ID == in.ID {
				x, y = in.X, in.Y
			}
			if e := C.CGConfigureDisplayOrigin(cfg, C.CGDirectDisplayID(s.ID), C.int32_t(x-dx), C.int32_t(y-dy)); e != 0 {
				return e
			}
		}
		return 0
	})
}

// configure runs fn in a display configuration, kept for the login session.
func configure(fn func(C.CGDisplayConfigRef) C.CGError) error {
	var cfg C.CGDisplayConfigRef
	if e := C.CGBeginDisplayConfiguration(&cfg); e != 0 {
		return fmt.Errorf("display configuration: error %d", e)
	}
	if e := fn(cfg); e != 0 {
		C.CGCancelDisplayConfiguration(cfg)
		return fmt.Errorf("display configuration: error %d", e)
	}
	if e := C.CGCompleteDisplayConfiguration(cfg, C.kCGConfigureForSession); e != 0 {
		return fmt.Errorf("display configuration: error %d", e)
	}
	return nil
}

// ScreenFor finds the macOS display of a monitor on the hub, by the EDID id
// the hub reports.
func ScreenFor(edid string) (Screen, bool) {
	list, _ := screens()
	for _, s := range list {
		if !s.Builtin && s.EDIDID() == edid {
			return s, true
		}
	}
	return Screen{}, false
}
