package main

// The popover, in the style of the Zucchetti app: dark layered surfaces,
// hairline cards, capsule pills and buttons, color only for status.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const panelW, panelH = 368, 708

// holdFor is how long a control keeps the user's value over the dock's.
const holdFor = 3 * time.Second

const (
	TabStatus = iota
	TabScreen
	TabMonitor
	TabFocus
)

var (
	colBg      = ui.Hex("#121212")
	colCard    = ui.Hex("#1a1a1a")
	colLine    = ui.Hex("#2a2a2a")
	colDivider = ui.Hex("#262626")
	colText    = ui.Hex("#f2f2f2")
	colText2   = ui.Hex("#a8a8a8")
	colMuted   = ui.Hex("#787878")
	colChrome  = ui.Hex("#e8e8e8")
	colBlue    = ui.Hex("#6ea8fe")
	colGreen   = ui.Hex("#4fd6a0")
	colRed     = ui.Hex("#ff6b81")
	colHover   = ui.RGBA(255, 255, 255, 0.045)
	colWell    = ui.Hex("#141414")
)

func (a *app) view(c *ui.Context) {
	theme := ui.DarkTheme()
	theme.Background, theme.Surface = colBg, colCard
	theme.SurfaceHover, theme.SurfacePressed = ui.Hex("#242424"), ui.Hex("#2c2c2c")
	theme.Border, theme.Text, theme.TextMuted = colLine, colText, colMuted
	theme.Accent, theme.Success, theme.Danger = colBlue, colGreen, colRed
	theme.Radius = 8
	c.SetTheme(theme)

	s := a.hub.Snapshot()
	if time.Since(a.touched) > holdFor && s.Connected {
		a.bright = float64(s.Settings.Brightness)
		a.screensaver = s.Settings.Screensaver
		if s.Pomodoro.LengthS > 0 {
			a.pomoMin = float64(s.Pomodoro.LengthS / 60)
		}
	}
	if a.quietNow() {
		a.screensaver = false
		if a.quietDim {
			a.bright = minBrightness
		}
	}

	c.OnShortcut(ui.Cmd, ui.KeyR, a.hub.Refresh)
	c.OnShortcut(ui.Cmd, ui.KeyQ, mygo.App.Quit)
	c.OnShortcut(ui.Cmd, ui.KeyComma, func() { a.settingsOpen = !a.settingsOpen })
	c.OnShortcut(0, ui.KeyEscape, func() {
		if a.settingsOpen {
			a.settingsOpen = false
		} else {
			a.close()
		}
	})

	// The column takes the width of the panel and the height of what it
	// holds: the flyout measures it, so a tab with little in it shows a short
	// panel rather than a card floating over a hole.
	ui.Column(c).Fill().Padding(12).Gap(12).Background(colBg).Children(func() {
		// The tab takes the space between the tabs and the footer, as in
		// the panels of macOS's menu bar apps.
		ui.Column(c).Gap(10).Grow(1).MinHeight(0).Children(func() {
			if !s.Connected {
				a.offline(c, s)
				return
			}
			if a.settingsOpen {
				a.banner(c, s)
				a.settingsView(c, s)
				return
			}
			segmented(c, "tabs", &a.tab, "Status", "Screen", "Monitor", "Focus")
			a.banner(c, s)
			switch a.tab {
			case TabScreen:
				a.tabScreen(c, s)
			case TabMonitor:
				a.tabMonitor(c, s)
			case TabFocus:
				a.tabFocus(c, s)
			default:
				a.tabStatus(c, s)
			}
		})
		a.footer(c, s)
	})
}

func (a *app) close() {
	if a.panel != nil {
		a.panel.Close()
	}
}

// footer is the panel's last row: what the hub is doing and how old its
// software is on the left, the round buttons on the right.
func (a *app) footer(c *ui.Context, s Snapshot) {
	ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			label, col := "Connected", colGreen
			switch {
			case !s.Connected:
				label, col = "Offline", colRed
			case s.Upload >= 0:
				label, col = fmt.Sprintf("Uploading %d%%", int(s.Upload*100)), colBlue
			}
			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Box(c).Size(6, 6).Radius(999).Background(col)
				ui.Text(c, label).FontSize(11).FontWeight(500).TextColor(colText2)
			})
			if s.Firmware.MCU != "" {
				ui.Textf(c, "Firmware %s · UI %s", s.Firmware.MCU, s.Firmware.UI).
					FontSize(10).FontFeatures("tnum").TextColor(colMuted).SingleLine()
			}
		})
		if a.settingsOpen {
			primaryButton(c, "Done", false, func() { a.settingsOpen = false })
			return
		}
		iconButton(c, "arrow.clockwise", svgRefresh, 13, "Refresh", a.hub.Refresh)
		if s.Connected {
			iconButton(c, "gearshape", svgGear, 13, "Settings", func() { a.settingsOpen = !a.settingsOpen })
		}
		iconButton(c, "power", svgPower, 13, "Quit", mygo.App.Quit)
	})
}

func (a *app) offline(c *ui.Context, s Snapshot) {
	card(c).MinHeight(220).Children(func() {
		ui.Column(c).Fill().Center().Gap(10).Padding(24).Children(func() {
			sym(c, "cable.connector.slash", 22, colMuted, svgPort)
			ui.Text(c, "Hub not found").FontSize(13).FontWeight(500).TextColor(colText2).Center()
			ui.Text(c, "Plug in the Anker Desktop USB-C Hub and close Anker Dock Manager: only one app can talk to it.").
				FontSize(11).TextColor(colMuted).Center().Wrap().LineHeight(1.4)
			if s.Err != "" {
				ui.Text(c, s.Err).FontSize(11).TextColor(colRed).Center()
			}
		})
	})
}

// banner shows an upload in progress, a notice, or the last error.
func (a *app) banner(c *ui.Context, s Snapshot) {
	box := func(bg ui.Color) ui.Element { return ui.Box(c).Padding(10, 12).Radius(10).Background(bg) }
	switch {
	case s.Upload >= 0:
		box(ui.Hex("#17325c")).Children(func() {
			ui.Column(c).Gap(8).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
					ui.Spinner(c).Size(14, 14).TextColor(colBlue)
					ui.Text(c, "Sending to the hub…").FontSize(12).TextColor(colBlue).Grow(1)
					ui.Textf(c, "%d%%", int(s.Upload*100)).FontSize(12).FontFeatures("tnum").TextColor(colBlue)
				})
				ui.Progress(c, s.Upload).TextColor(colBlue).Background(ui.Hex("#22406e")).Label("Upload progress")
			})
		})
	case s.Err != "":
		box(ui.Hex("#3a1a24")).Border(1, ui.Hex("#7a2e44")).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Text(c, s.Err).FontSize(12).TextColor(colRed).Grow(1).Wrap().LineHeight(1.3)
				ghostButton(c, "Dismiss", a.hub.ClearError)
			})
		})
	case a.notice != "" && a.noticeUntil.After(c.Now()):
		box(ui.Hex("#17325c")).Children(func() {
			ui.Text(c, a.notice).FontSize(12).TextColor(colBlue)
		})
	}
}

// --- Status ---

func (a *app) tabStatus(c *ui.Context, s Snapshot) {
	p := s.Power
	card(c).Children(func() {
		ui.Column(c).Children(func() {
			ui.Row(c).Height(64).Dividers(1, ui.Hex("#262626")).Children(func() {
				stat(c, "Charger", wattsShort(p.PDIn))
				stat(c, "To laptop", wattsShort(p.Host))
				stat(c, "Hub & ports", wattsShort(p.PDADC))
			})
			ui.Divider(c).Height(1).Background(ui.Hex("#262626"))
			ui.Row(c).Height(36).Padding(0, 12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, volts(p.PDIn, "Charger")).FontSize(11).FontFeatures("tnum").TextColor(colMuted).Grow(1)
				if p.Negotiated.V > 0 {
					ui.Textf(c, "Laptop max %.0f W", p.Negotiated.W()).FontSize(11).FontFeatures("tnum").TextColor(colMuted)
				}
			})
		})
	})

	card(c).Grow(1).MinHeight(0).Clip().Children(func() {
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).Children(func() {
				groupHeader(c, "Displays")
				displayRow(c, "HDMI", s.Ports.HDMI)
				displayRow(c, "DisplayPort", s.Ports.DP)
				groupHeader(c, "Ports")
				icons := [5]struct {
					name string
					svg  *ui.SVG
				}{{"sdcard", svgCard}, {"cable.connector", svgPort}, {"cable.connector", svgPort}, {"cable.connector", svgPort}, {"cable.connector", svgPort}}
				for i, b := range s.Ports.USB {
					row(c, icons[i].name, icons[i].svg, usbNames[i], or(speedText(b), "Empty"), b != 0, true)
				}
				eth := "No link"
				if s.Ports.Ethernet {
					eth = "Linked"
				}
				row(c, "network", svgNetwork, "Ethernet", eth, s.Ports.Ethernet, false)
				if s.Ports.Ethernet {
					value := a.ethernetTest
					if a.ethernetTestRunning {
						value = "Testing…"
					} else if value == "" {
						value = "Not tested"
					}
					ui.Row(c).Height(40).Padding(0, 12).AlignItems(ui.Center).Gap(10).Children(func() {
						ui.Text(c, value).FontSize(11.5).FontFeatures("tnum").TextColor(colMuted).Grow(1)
						ghostButton(c, "Speed test", a.testEthernet)
					})
				}
			})
		})
	})
}

func (a *app) testEthernet() {
	if a.ethernetTestRunning {
		return
	}
	a.ethernetTestRunning = true
	if a.panel != nil {
		a.panel.Invalidate()
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "/usr/bin/networkQuality", "-I", "en10").CombinedOutput()
		result := "Speed test failed"
		if err == nil {
			var down, up string
			for _, line := range strings.Split(string(out), "\\n") {
				if strings.HasPrefix(line, "Downlink capacity:") {
					down = strings.TrimSpace(strings.TrimPrefix(line, "Downlink capacity:"))
				} else if strings.HasPrefix(line, "Uplink capacity:") {
					up = strings.TrimSpace(strings.TrimPrefix(line, "Uplink capacity:"))
				}
			}
			if down != "" && up != "" {
				result = fmt.Sprintf("↓ %s · ↑ %s", down, up)
			}
		}
		mygo.RunOnMain(func() {
			a.ethernetTest, a.ethernetTestRunning = result, false
			if a.panel != nil {
				a.panel.Invalidate()
			}
		})
	}()
}

func stat(c *ui.Context, label, value string) {
	ui.Column(c).Grow(1).Center().Gap(2).Children(func() {
		ui.Text(c, value).FontSize(20).FontWeight(600).FontFeatures("tnum").TextColor(colText).Center()
		ui.Text(c, label).FontSize(11).TextColor(colMuted).Center()
	})
}

func groupHeader(c *ui.Context, title string) {
	ui.Row(c).Padding(12, 12, 8, 12).Children(func() {
		ui.Text(c, title).FontSize(11.5).FontWeight(600).TextColor(colMuted)
	})
	ui.Divider(c).Height(1).Background(colDivider)
}

func displayRow(c *ui.Context, port string, d *Display) {
	if d == nil {
		row(c, "display", svgDisplay, port, "Not connected", false, true)
		return
	}
	title := port
	if d.Name != "" {
		title = d.Name + " · " + port
	}
	row(c, "display", svgDisplay, title, fmt.Sprintf("%d×%d · %d Hz", d.Width, d.Height, d.Hz), true, true)
}

// row is a list row: an icon, a title, and a status in green when on.
func row(c *ui.Context, symName string, svg *ui.SVG, title, value string, on, divider bool) {
	r := ui.Row(c).Height(42).Padding(0, 12).AlignItems(ui.Center).Gap(10)
	if r.Hovered() {
		r.Background(colHover)
	}
	iconCol, valCol := colMuted, colMuted
	if on {
		iconCol, valCol = colText2, colGreen
	}
	r.Children(func() {
		sym(c, symName, 14, iconCol, svg)
		ui.Text(c, title).FontSize(13.5).FontWeight(500).TextColor(colText).Grow(1).MinWidth(0).SingleLine()
		ui.Text(c, value).FontSize(12).FontFeatures("tnum").TextColor(valCol)
	})
	if divider {
		ui.Divider(c).Height(1).Background(colDivider).Margin(0, 12)
	}
}

// --- Screen ---

const (
	ModeImage = iota
	ModeSlideshow
)

func (a *app) tabScreen(c *ui.Context, s Snapshot) {
	if a.saverMode < 0 { // first look: the mode the hub is in
		a.saverMode = ModeImage
		if s.Carousel.Enabled {
			a.saverMode = ModeSlideshow
		}
	}
	busy := s.Upload >= 0
	ui.Column(c).Gap(10).Grow(1).MinHeight(0).Children(func() {
		segmented(c, "saver-mode", &a.saverMode, "Image", "Slideshow")
		ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).Gap(10).Grow(1).MinHeight(0).Children(func() {
				if a.saverMode == ModeSlideshow {
					a.slideshowCard(c, s, busy)
				} else {
					a.imageCard(c, s, busy)
				}
				// Quiet hours stay under the picture, in the same scroll, so
				// they are never cut off with no way to reach them.
				a.screenCard(c, s)
			})
		})
	})
}

func (a *app) imageCard(c *ui.Context, s Snapshot, busy bool) {
	card(c).Padding(12).Children(func() {
		ui.Column(c).Gap(10).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "Screensaver").FontSize(13).FontWeight(500).TextColor(colText).Grow(1)
				sub := "No image"
				switch {
				case s.Carousel.Enabled:
					sub = fmt.Sprintf("Slideshow on · %d images", s.Carousel.Count)
				case s.SaverCRC != 0:
					sub = fmt.Sprintf("Image %04X", s.SaverCRC)
				}
				ui.Text(c, sub).FontSize(11).FontFeatures("tnum").TextColor(colMuted)
			})
			a.preview(c, s)
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				if s.SaverCRC != 0 && !s.Carousel.Enabled {
					if a.confirmDelete.After(c.Now()) {
						dangerButton(c, "Confirm delete", busy, func() {
							a.confirmDelete = time.Time{}
							a.hub.DeleteScreensaver()
							a.screensaver, a.touched = false, time.Now()
						})
					} else {
						ghostButtonIcon(c, "trash", svgTrash, "Delete", busy, func() { a.confirmDelete = time.Now().Add(4 * time.Second) })
					}
				}
				ui.Spacer(c)
				primaryButton(c, "Choose image…", busy, a.chooseImage)
			})
			if s.Carousel.Enabled {
				ui.Text(c, "A new image replaces the slideshow.").FontSize(11).TextColor(colMuted)
			}
		})
	})
}

func (a *app) slideshowCard(c *ui.Context, s Snapshot, busy bool) {
	paths := a.slides.List()
	if a.intervalIdx < 0 {
		a.intervalIdx = float64(intervalIndex(s.Carousel.IntervalS))
	}
	card(c).Padding(12).Children(func() {
		ui.Column(c).Gap(10).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "Slideshow").FontSize(13).FontWeight(500).TextColor(colText).Grow(1)
				if s.Carousel.Enabled {
					pill(c, fmt.Sprintf("On hub · %d · every %s", s.Carousel.Count, intervalText(s.Carousel.IntervalS)), "success")
				} else {
					ui.Textf(c, "%d of %d images", len(paths), saverSlots).FontSize(11).FontFeatures("tnum").TextColor(colMuted)
				}
			})
			// Four tiles a row, as wide as the card leaves them and as tall as
			// the hub's 4:3 screen, whatever width the panel gets.
			ui.Grid(c).Columns(4).Gap(8).Children(func() {
				for i := 0; i < len(paths) && i < saverSlots; i++ {
					a.slideTile(c, paths[i], i, busy)
				}
				if len(paths) < saverSlots {
					a.addTile(c, busy)
				}
			})
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Text(c, "Each image").FontSize(13).TextColor(colText).Width(78)
				sl := ui.StepSlider(c.Key("interval"), &a.intervalIdx, 0, float64(len(intervals)-1), 1).Label("Seconds per image").Grow(1)
				if sl.Changed() && s.Carousel.Enabled {
					a.hub.SetSlideshowInterval(intervals[int(a.intervalIdx)])
				}
				ui.Text(c, intervalText(intervals[int(a.intervalIdx)])).FontSize(11.5).FontFeatures("tnum").TextColor(colText2).Width(44)
			})
			ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
				if s.Carousel.Enabled {
					ghostButton(c, "Stop slideshow", a.hub.StopSlideshow)
				}
				ui.Spacer(c)
				primaryButton(c, "Send to hub", busy || len(paths) == 0, a.sendSlideshow)
			})
			ui.Text(c, "Sending replaces every image on the hub.").FontSize(11).TextColor(colMuted)
		})
	})
}

// tileAspect is the hub screen's 4:3, which the slideshow's tiles keep
// whichever width the grid gives them.
const tileAspect = 4.0 / 3.0

func (a *app) slideTile(c *ui.Context, path string, i int, busy bool) {
	bmp := a.thumbs[path]
	if bmp == nil {
		if b, err := os.ReadFile(path); err == nil {
			if bmp, err = ui.DecodeBitmap(b); err == nil {
				a.thumbs[path] = bmp
			}
		}
	}
	tile := ui.Box(c.Key(path)).FillWidth().AspectRatio(tileAspect).Radius(8).Background(colWell).Border(1, colDivider).Clip()
	hovered := tile.Hovered()
	tile.Children(func() {
		if bmp != nil {
			ui.Image(c, bmp).Fill().Fit(ui.Cover).Label(fmt.Sprintf("Slide %d", i+1))
		}
		if hovered && !busy {
			ui.Box(c).Absolute().Top(4).Right(4).Children(func() {
				ui.ButtonBase(c).Size(20, 20).Radius(999).Background(ui.RGBA(0, 0, 0, 0.6)).Label(fmt.Sprintf("Remove slide %d", i+1)).
					OnClick(func() {
						if err := a.slides.Remove(path); err != nil {
							a.hub.SetError(err.Error())
						}
						delete(a.thumbs, path)
					}).Children(func() { sym(c, "xmark", 9, colChrome, svgClose) })
			})
		}
	})
}

func (a *app) addTile(c *ui.Context, busy bool) {
	ui.ButtonBase(c.Key("add-slide")).FillWidth().AspectRatio(tileAspect).Radius(8).Border(1, ui.Hex("#2e2e2e")).Label("Add images").Disabled(busy).
		OnClick(a.addSlides).Children(func() { sym(c, "plus", 14, colText2, svgPlus) })
}

func (a *app) screenCard(c *ui.Context, s Snapshot) {
	quiet := a.quietNow()
	card(c).Padding(0, 0, 6, 0).Children(func() {
		ui.Column(c).Children(func() {
			ui.Row(c).Height(44).Padding(0, 12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, "Show screensaver").FontSize(13).TextColor(colText).Grow(1)
				if quiet {
					ui.Text(c, "Quiet hours").FontSize(11).TextColor(colMuted).Margin(0, 8, 0, 0)
				}
				ui.Switch(c.Key("saver"), &a.screensaver).Label("Show screensaver").Disabled(quiet || (s.SaverCRC == 0 && !s.Carousel.Enabled)).OnChange(func() {
					if a.quietNow() {
						a.screensaver = false
						return
					}
					a.touched = time.Now()
					on := a.screensaver
					a.hub.Do(func(d *Dock) error { return d.SetScreensaver(on) })
				})
			})
			ui.Divider(c).Height(1).Background(colDivider).Margin(0, 12)
			ui.Row(c).Height(48).Padding(0, 12).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Text(c, "Brightness").FontSize(13).TextColor(colText).Width(78)
				sl := ui.StepSlider(c.Key("bright"), &a.bright, 20, 100, 5).Label("Brightness").Grow(1).Disabled(quiet && a.quietDim)
				if sl.Changed() && !(a.quietNow() && a.quietDim) {
					a.touched = time.Now()
					v := int(a.bright)
					a.hub.Do(func(d *Dock) error { return d.SetBrightness(v) })
				}
				ui.Textf(c, "%d%%", int(a.bright)).FontSize(11.5).FontFeatures("tnum").TextColor(colText2).Width(34)
			})
			a.quietRows(c)
		})
	})
}

func (a *app) quietRows(c *ui.Context) {
	ui.Divider(c).Height(1).Background(colDivider).Margin(0, 12)
	ui.Row(c).Padding(8, 12).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, "Quiet hours").FontSize(13).TextColor(colText)
			ui.Text(c, "Screensaver off between these times.").FontSize(11).TextColor(colMuted)
		})
		ui.Switch(c.Key("quiet"), &a.quietOn).Label("Quiet hours").OnChange(a.pushQuiet)
	})
	if !a.quietOn {
		return
	}
	ui.Row(c).Height(40).Padding(0, 12).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, "From").FontSize(13).TextColor(colText).Width(40)
		dark(ui.TimeInput(c, &a.quietStart).Label("From")).Grow(1).OnChange(a.pushQuiet)
	})
	ui.Row(c).Height(40).Padding(0, 12).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, "Until").FontSize(13).TextColor(colText).Width(40)
		dark(ui.TimeInput(c, &a.quietEnd).Label("Until")).Grow(1).OnChange(a.pushQuiet)
	})
	if minutesOf(a.quietStart) == minutesOf(a.quietEnd) {
		ui.Text(c, "Start and end are the same, so this never begins.").FontSize(11).TextColor(colMuted).Padding(0, 12, 8, 12).Wrap()
	}
	ui.Row(c).Padding(8, 12).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, "Dim brightness").FontSize(13).TextColor(colText)
			ui.Textf(c, "Lowest, %d%%, during quiet hours.", minBrightness).FontSize(11).TextColor(colMuted)
		})
		ui.Switch(c.Key("quiet-dim"), &a.quietDim).Label("Dim brightness").OnChange(a.pushQuiet)
	})
}

// preview shows the hub's image at its real size, 320×240, the card's width.
func (a *app) preview(c *ui.Context, s Snapshot) {
	if s.Preview != nil && crc16(s.Preview) != a.previewCRC {
		if bmp, err := ui.DecodeBitmap(s.Preview); err == nil {
			a.previewBmp, a.previewCRC = bmp, crc16(s.Preview)
		}
	}
	// The picture is 4:3 as the hub's screen is, at whatever width the card
	// has: the panel measures this, so it needs a height of its own.
	well := ui.Box(c).FillWidth().AspectRatio(tileAspect).Radius(10).Background(colWell).Border(1, colDivider).Clip()
	well.Children(func() {
		switch {
		case s.SaverCRC != 0 && a.previewBmp != nil && a.previewCRC == s.SaverCRC:
			ui.Image(c, a.previewBmp).Fill().Fit(ui.Contain).Label("Screensaver image")
		case s.SaverCRC != 0:
			ui.Column(c).Fill().Center().Children(func() { ui.Spinner(c).TextColor(colBlue).Label("Loading image") })
		default:
			ui.Column(c).Fill().Center().Gap(8).Children(func() {
				sym(c, "photo", 22, colMuted, svgPhoto)
				ui.Text(c, "PNG, JPEG, GIF or WebP · cropped to 4:3").FontSize(11).TextColor(colMuted)
			})
		}
	})
}

// chooseImage asks for a picture, then prepares and sends it off the main thread.
func (a *app) chooseImage() {
	a.pickingFile.Store(true)
	go func() {
		defer a.pickingFile.Store(false)
		paths, err := a.pickFiles(a.panel, false)
		if err != nil || len(paths) == 0 {
			if err != nil {
				a.hub.SetError(err.Error())
			}
			return
		}
		src, err := os.ReadFile(paths[0])
		if err == nil {
			var img []byte
			if img, err = PrepareScreensaver(src); err == nil {
				a.hub.SetImage(img)
				return
			}
		}
		a.hub.SetError(err.Error())
	}()
}

// addSlides asks for pictures and adds them to the slideshow, up to 8.
func (a *app) addSlides() {
	a.pickingFile.Store(true)
	go func() {
		defer a.pickingFile.Store(false)
		paths, err := a.pickFiles(a.panel, true)
		if err != nil {
			a.hub.SetError(err.Error())
			return
		}
		for _, p := range paths {
			src, err := os.ReadFile(p)
			if err == nil {
				err = a.slides.Add(src)
			}
			if err != nil {
				a.hub.SetError(filepath.Base(p) + ": " + err.Error())
				return
			}
		}
		a.hub.Refresh() // redraws with the new tiles
	}()
}

func (a *app) sendSlideshow() {
	imgs, err := a.slides.Images()
	if err != nil {
		a.hub.SetError(err.Error())
		return
	}
	a.hub.SendSlideshow(imgs, intervals[int(a.intervalIdx)])
}

// --- Focus ---

func (a *app) tabFocus(c *ui.Context, s Snapshot) {
	p := s.Pomodoro
	running := p.State != 0 && p.RemainingS > 0
	mins := p.LengthS / 60
	if mins == 0 {
		mins = int(a.pomoMin)
	}
	face, note, size := fmt.Sprintf("%d min", mins), "Ready when you are", float32(64)
	switch {
	case running:
		face = fmt.Sprintf("%d:%02d", p.RemainingS/60, p.RemainingS%60)
		note = "Time left on the hub's screen"
	case mins == 0: // the hub has not said how long it runs yet
		face, size = "Not started", 20
	}
	// A timer face the height of the tab, not of the window: the panel is as
	// tall as this, so the card says how much room it wants.
	card(c).Height(196).Children(func() {
		ui.Column(c).Fill().Center().Gap(2).Children(func() {
			ui.Text(c, face).FontSize(size).FontWeight(600).FontFeatures("tnum").TextColor(colText).Center()
			ui.Text(c, note).FontSize(11.5).TextColor(colMuted).Center()
			ui.Box(c).Height(14)
			primaryButton(c, "Start", running, func() {
				a.hub.Do((*Dock).StartPomodoro)
				a.say("Timer started")
			})
		})
	})
	card(c).Children(func() {
		ui.Row(c).Height(48).Padding(0, 12).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, "Length").FontSize(13).TextColor(colText).Width(78)
			sl := ui.StepSlider(c.Key("pomo"), &a.pomoMin, 5, 60, 5).Label("Timer length").Grow(1)
			if sl.Changed() {
				a.touched = time.Now()
				secs := int(a.pomoMin) * 60
				a.hub.Do(func(d *Dock) error { return d.SetPomodoroLength(secs) })
			}
			ui.Textf(c, "%d min", int(a.pomoMin)).FontSize(11.5).FontFeatures("tnum").TextColor(colText2).Width(44)
		})
	})
}

func (a *app) say(msg string) { a.notice, a.noticeUntil = msg, time.Now().Add(3*time.Second) }

// --- pieces ---

func card(c *ui.Context) ui.Element {
	return ui.Box(c).Background(colCard).Border(1, colLine).Radius(14)
}

func pill(c *ui.Context, text, kind string) {
	bg, col := ui.Hex("#123a2a"), colGreen
	p := ui.Box(c).Padding(4, 10).Radius(999)
	switch kind {
	case "info":
		bg, col = ui.Hex("#17325c"), colBlue
	case "error":
		bg, col = ui.Hex("#3a1a24"), colRed
		p = p.Border(1, ui.Hex("#7a2e44"))
	}
	p.Background(bg).Children(func() {
		ui.Text(c, text).FontSize(11).FontWeight(600).TextColor(col)
	})
}

func iconButton(c *ui.Context, symName string, svg *ui.SVG, size float32, label string, action func()) {
	ui.ButtonBase(c).Size(26, 26).Radius(999).Background(ui.Hex("#1e1e1e")).Border(1, colLine).Label(label).OnClick(action).Children(func() {
		sym(c, symName, size, colText2, svg)
	})
}

func ghostButton(c *ui.Context, label string, action func()) {
	ui.ButtonBase(c).Padding(6, 12).Radius(999).Border(1, ui.Hex("#2e2e2e")).Label(label).OnClick(action).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(colChrome)
	})
}

func ghostButtonIcon(c *ui.Context, symName string, svg *ui.SVG, label string, disabled bool, action func()) {
	ui.ButtonBase(c).Padding(6, 12).Radius(999).Border(1, ui.Hex("#2e2e2e")).Label(label).Disabled(disabled).OnClick(action).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
			sym(c, symName, 12, colChrome, svg)
			ui.Text(c, label).FontSize(12).TextColor(colChrome)
		})
	})
}

func dangerButton(c *ui.Context, label string, disabled bool, action func()) {
	ui.ButtonBase(c).Padding(6, 12).Radius(999).Background(ui.Hex("#3a1a24")).Border(1, ui.Hex("#7a2e44")).Label(label).Disabled(disabled).OnClick(action).Children(func() {
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(colRed)
	})
}

func primaryButton(c *ui.Context, label string, disabled bool, action func()) {
	b := ui.ButtonBase(c).Padding(6, 12).Radius(999).Background(ui.Hex("#f5f5f5")).Label(label).Disabled(disabled).OnClick(action)
	if disabled {
		b.Opacity(0.4)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(ui.Hex("#111111"))
	})
}

// segmented is the dark segmented control: a tall track with the chosen
// segment raised, as the menu bar apps draw theirs.
func segmented(c *ui.Context, key string, sel *int, labels ...string) {
	seg := ui.SegmentedBase(c.Key(key), sel, len(labels))
	seg.Track.FillWidth().Height(36).Padding(3).Gap(3).Background(colWell).Border(1, colLine).Radius(11).
		Children(func() {
			for i, label := range labels {
				s := seg.Segment(i).Radius(8).FillHeight()
				if i == *sel {
					s.Background(ui.Hex("#2f2f2f")).Border(1, ui.Hex("#3d3d3d"))
				}
				s.Children(func() {
					t := ui.Text(c, label).FontSize(13).Center()
					if i == *sel {
						t.FontWeight(600).TextColor(colText)
					} else {
						t.FontWeight(500).TextColor(colText2)
					}
				})
			}
		})
	seg.Track.FillEqually()
}

func wattsShort(v VI) string {
	if v.V <= 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f W", v.W())
}

func volts(v VI, label string) string {
	if v.V <= 0 {
		return label + " not connected"
	}
	return fmt.Sprintf("%s %.1f V · %.2f A", label, v.V, v.A)
}

func or(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}
