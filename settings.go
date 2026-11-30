package main

// Hub settings beyond the web app's, from Anker Dock Manager 1.1.7: the
// eye-care reminder (focus recording + its interval) and factory reset.

import (
	"encoding/binary"
	"errors"
	"time"
)

const (
	cmdFocusRecord = 0x0A // reply 0x02
	cmdFocusGet    = 0x0B // reply 0x03
	cmdFocusSet    = 0x0C
	replyFocus     = 0x02
	replyFocusPrm  = 0x03
)

// Screen-off times and languages, by the values the hub takes.
var (
	lockTimes = []string{"30 s", "1 min", "5 min", "10 min", "30 min", "3 h"}
	languages = []string{"English", "中文", "日本語", "Deutsch"}
)

// call sends 02 c args and returns the reply frame 0A reply.
func (d *Dock) call(c, reply byte, args ...byte) ([]byte, error) {
	if err := d.send(c, args...); err != nil {
		return nil, err
	}
	return d.await(reply, 2*time.Second)
}

// Reminder is the eye-care reminder: the hub tells you to take a break
// after Minutes of focus.
type Reminder struct {
	On      bool
	Minutes int
}

// FocusParams are the hub's focus-tracking timings, in seconds.
type FocusParams struct{ BreakReset, NotifyMinFocus, TimeScale, L1ToL2, L2ToL3 uint32 }

func (d *Dock) focusParams() (FocusParams, error) {
	f, err := d.call(cmdFocusGet, replyFocusPrm)
	if err != nil {
		return FocusParams{}, err
	}
	u := func(i int) uint32 { return binary.LittleEndian.Uint32(f[i:]) }
	return FocusParams{u(2), u(6), u(10), u(14), u(18)}, nil
}

func (d *Dock) Reminder() (Reminder, error) {
	f, err := d.call(cmdFocusRecord, replyFocus)
	if err != nil {
		return Reminder{}, err
	}
	p, err := d.focusParams()
	if err != nil {
		return Reminder{}, err
	}
	return Reminder{On: f[2] != 0, Minutes: int(p.L1ToL2) / 60}, nil
}

func (d *Dock) SetReminder(on bool) error {
	var b byte
	if on {
		b = 1
	}
	f, err := d.call(cmdFocusRecord, replyFocus, b)
	if err == nil && (f[2] != 0) != on {
		err = errors.New("hub did not change the reminder")
	}
	return err
}

// SetReminderMinutes changes when the reminder comes, keeping the other timings.
func (d *Dock) SetReminderMinutes(min int) error {
	p, err := d.focusParams()
	if err != nil {
		return err
	}
	p.L1ToL2 = uint32(max(1, min) * 60)
	if p.L2ToL3 <= p.L1ToL2 { // the next level comes later, as Anker's 45/90 min defaults
		p.L2ToL3 = 2 * p.L1ToL2
	}
	b := make([]byte, 0, 20)
	for _, v := range []uint32{p.BreakReset, p.NotifyMinFocus, p.TimeScale, p.L1ToL2, p.L2ToL3} {
		b = binary.LittleEndian.AppendUint32(b, v)
	}
	return d.set(cmdFocusSet, b...)
}

// FactoryReset erases the hub's settings and images. The hub restarts.
func (d *Dock) FactoryReset() error {
	if err := d.write([]byte{3, 0x0A}); err != nil {
		return err
	}
	f, err := d.readFrame(0x0B, 0x0A, 3, 5*time.Second)
	if err != nil {
		return err
	}
	if f[2] != 0 && f[2] != 0xCE {
		return errors.New("hub refused the reset")
	}
	return nil
}
