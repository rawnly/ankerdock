package main

// The Monitor tab and the settings view.

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
)

// --- Monitor ---

// monitor is a display on the hub, with its macOS display when found.
type monitor struct {
	port   string
	d      *Display
	screen Screen
	found  bool
}

func (a *app) tabMonitor(c *ui.Context, s Snapshot) {
	var mons []monitor
	for _, p := range []struct {
		name string
		d    *Display
	}{{"HDMI", s.Ports.HDMI}, {"DisplayPort", s.Ports.DP}} {
		if p.d == nil {
			continue
		}
		m := monitor{port: p.name, d: p.d}
		if p.d.EDID != "" {
			m.screen, m.found = a.screenFor(p.d.EDID)
		}
		mons = append(mons, m)
	}
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Gap(10).Children(func() {
			if len(mons) == 0 {
				card(c).Padding(24).Children(func() {
					ui.Column(c).Center().Gap(8).Children(func() {
						sym(c, "display", 22, colMuted, svgDisplay)
						ui.Text(c, "No monitor on the hub").FontSize(13).TextColor(colText2)
					})
				})
				return
			}
			for _, m := range mons {
				a.monitorCard(c, m)
			}
			ui.Text(c, "Changes last until you log out, as in Anker Dock Manager.").FontSize(11).TextColor(colMuted)
		})
	})
}

func (a *app) monitorCard(c *ui.Context, m monitor) {
	title := m.port
	if m.d.Name != "" {
		title = m.d.Name + " · " + m.port
	}
	card(c.Key(m.port)).Padding(12).Children(func() {
		ui.Column(c).Gap(10).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				sym(c, "display", 14, colText2, svgDisplay)
				ui.Text(c, title).FontSize(13).FontWeight(500).TextColor(colText).Grow(1).SingleLine()
				ui.Textf(c, "%d×%d · %d Hz", m.d.Width, m.d.Height, m.d.Hz).FontSize(11).FontFeatures("tnum").TextColor(colGreen)
			})
			if !m.found {
				ui.Text(c, "macOS doesn't list this monitor, so its settings can't be changed here.").FontSize(11).TextColor(colMuted).Wrap()
				return
			}
			modes := a.modesOf(m.screen.ID)
			cur := m.screen.Mode

			// Resolutions, and the rates of the one chosen.
			var sizes []string
			rates := map[string][]Mode{}
			for _, md := range modes {
				k := sizeText(md)
				if _, ok := rates[k]; !ok {
					sizes = append(sizes, k)
				}
				rates[k] = append(rates[k], md)
			}
			size := sizeText(cur)
			rate := rateText(cur)
			var rateNames []string
			for _, md := range rates[size] {
				rateNames = append(rateNames, rateText(md))
			}
			field(c, "Resolution", func() {
				dark(ui.Select(c.Key(m.port+"-size"), &size, sizes).Label("Resolution")).OnChange(func() {
					// The new size at the closest rate to the current one.
					best := rates[size][0]
					for _, md := range rates[size] {
						if abs(int(md.Hz-cur.Hz)) < abs(int(best.Hz-cur.Hz)) {
							best = md
						}
					}
					a.setMode(m.screen.ID, best)
				})
			})
			field(c, "Refresh rate", func() {
				dark(ui.Select(c.Key(m.port+"-rate"), &rate, rateNames).Label("Refresh rate")).OnChange(func() {
					for _, md := range rates[size] {
						if rateText(md) == rate {
							a.setMode(m.screen.ID, md)
						}
					}
				})
			})
			if a.hasBuiltin() {
				arr := int(ExtendBuiltinMain)
				switch {
				case m.screen.Mirrored:
					arr = int(Mirror)
				case m.screen.Main:
					arr = int(ExtendExternalMain)
				}
				before := arr
				segmented(c, m.port+"-arr", &arr, "Extend", "Main", "Mirror")
				if arr != before {
					id := m.screen.ID
					go func() {
						if err := Arrange(id, Arrangement(arr)); err != nil {
							a.hub.SetError(err.Error())
						}
						a.hub.Refresh()
					}()
				}
				ui.Text(c, []string{"Extended desktop, menu bar on the laptop.", "Extended desktop, menu bar on this monitor.", "The laptop shows the same as this monitor."}[arr]).
					FontSize(11).TextColor(colMuted)
			}
		})
	})
}

func sizeText(m Mode) string {
	s := fmt.Sprintf("%d×%d", m.W, m.H)
	if m.HiDPI() {
		s += " (HiDPI)"
	}
	return s
}

func rateText(m Mode) string {
	if m.Hz == 0 {
		return "Default"
	}
	return fmt.Sprintf("%g Hz", float64(int(m.Hz*100+0.5))/100)
}

// field is a label over a control, as in the Zucchetti settings card.
func field(c *ui.Context, label string, control func()) {
	ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Text(c, label).FontSize(13).TextColor(colText).Width(96)
		ui.Box(c).Grow(1).Children(control)
	})
}

func dark(e ui.Element) ui.Element {
	return e.FillWidth().Background(ui.Hex("#141414")).Border(1, ui.Hex("#262626")).Radius(7)
}

// setMode switches a monitor off the main thread: it blanks for a moment.
func (a *app) setMode(id uint32, m Mode) {
	go func() {
		if err := SetMode(id, m); err != nil {
			a.hub.SetError(err.Error())
		}
		a.hub.Refresh()
	}()
}

// screenFor and modesOf read macOS's displays at most once a second and once per display.
func (a *app) screenFor(edid string) (Screen, bool) {
	if time.Since(a.screensAt) > time.Second {
		a.screenList, _ = a.listScreens()
		a.screensAt = time.Now()
	}
	for _, s := range a.screenList {
		if !s.Builtin && s.EDIDID() == edid {
			return s, true
		}
	}
	return Screen{}, false
}

func (a *app) hasBuiltin() bool {
	return slices.ContainsFunc(a.screenList, func(s Screen) bool { return s.Builtin })
}

func (a *app) modesOf(id uint32) []Mode {
	if m, ok := a.modes[id]; ok {
		return m
	}
	a.modes[id] = a.listModes(id)
	return a.modes[id]
}

// --- Settings ---

func (a *app) settingsView(c *ui.Context, s Snapshot) {
	if time.Since(a.touched) > holdFor {
		a.lockSel = lockTimes[min(s.Settings.LockTime, len(lockTimes)-1)]
		a.langSel = languages[min(s.Settings.Language, len(languages)-1)]
		a.reminderOn = s.Reminder.On
		if s.Reminder.Minutes > 0 {
			a.reminderMin = float64(s.Reminder.Minutes)
		}
	}
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Gap(10).Children(func() {
			card(c).Padding(12).Children(func() {
				ui.Column(c).Gap(10).Children(func() {
					ui.Text(c, "Hub screen").FontSize(12).FontWeight(600).TextColor(colText2)
					field(c, "Language", func() {
						dark(ui.Select(c.Key("lang"), &a.langSel, languages).Label("Language")).OnChange(func() {
							a.touched = time.Now()
							v := slices.Index(languages, a.langSel)
							a.hub.Do(func(d *Dock) error { return d.set(cmdLanguage, byte(v)) })
						})
					})
					field(c, "Screen off after", func() {
						dark(ui.Select(c.Key("lock"), &a.lockSel, lockTimes).Label("Screen off after")).OnChange(func() {
							a.touched = time.Now()
							v := slices.Index(lockTimes, a.lockSel)
							a.hub.Do(func(d *Dock) error { return d.set(cmdLockTime, byte(v)) })
						})
					})
				})
			})

			card(c).Padding(12).Children(func() {
				ui.Column(c).Gap(10).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Grow(1).Gap(2).Children(func() {
							ui.Text(c, "Eye-care reminder").FontSize(13).FontWeight(500).TextColor(colText)
							ui.Textf(c, "The hub reminds you to rest after %d min of focus.", int(a.reminderMin)).FontSize(11).TextColor(colMuted)
						})
						ui.Switch(c.Key("reminder"), &a.reminderOn).Label("Eye-care reminder").OnChange(func() {
							a.touched = time.Now()
							on := a.reminderOn
							a.hub.Do(func(d *Dock) error { return d.SetReminder(on) })
						})
					})
					ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
						ui.Text(c, "After").FontSize(13).TextColor(colText).Width(96)
						if ui.StepSlider(c.Key("reminder-min"), &a.reminderMin, 15, 120, 15).Label("Reminder after").Grow(1).Changed() {
							a.touched = time.Now()
							v := int(a.reminderMin)
							a.hub.Do(func(d *Dock) error { return d.SetReminderMinutes(v) })
						}
						ui.Textf(c, "%d min", int(a.reminderMin)).FontSize(11.5).FontFeatures("tnum").TextColor(colText2).Width(48)
					})
				})
			})

			card(c).Children(func() {
				ui.Column(c).Children(func() {
					edition := "Standard"
					if valorant(s.Firmware.UI) {
						edition = "VALORANT Limited Edition"
					}
					infoRow(c, "Edition", edition, true)
					infoRow(c, "Firmware", s.Firmware.MCU, true)
					infoRow(c, "Screen UI", s.Firmware.UI, false)
				})
			})
			ui.Text(c, "Firmware updates and VALORANT themes rewrite the hub's memory: use Anker Dock Manager for those.").
				FontSize(11).TextColor(colMuted).Wrap().LineHeight(1.4)

			card(c).Padding(12).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
					ui.Column(c).Grow(1).Gap(2).Children(func() {
						ui.Text(c, "Factory reset").FontSize(13).FontWeight(500).TextColor(colText)
						ui.Text(c, "Erases the hub's settings and screensavers.").FontSize(11).TextColor(colMuted)
					})
					if a.confirmReset.After(c.Now()) {
						dangerButton(c, "Reset hub", false, func() {
							a.confirmReset = time.Time{}
							a.hub.Do((*Dock).FactoryReset)
							a.say("Hub reset: it restarts")
						})
					} else {
						ghostButton(c, "Reset…", func() { a.confirmReset = time.Now().Add(4 * time.Second) })
					}
				})
			})
		})
	})
}

func infoRow(c *ui.Context, label, value string, divider bool) {
	ui.Row(c).Height(36).Padding(0, 12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(colText2).Grow(1)
		ui.Text(c, value).FontSize(12).FontFeatures("tnum").TextColor(colText)
	})
	if divider {
		ui.Divider(c).Height(1).Background(colDivider).Margin(0, 12)
	}
}

// valorant tells the VALORANT edition by its screen UI, ver1 and up, as
// Anker Dock Manager does.
func valorant(ui string) bool {
	var major int
	_, err := fmt.Sscanf(ui, "ver%d", &major)
	return err == nil && major >= 1
}
