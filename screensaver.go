package main

// The hub's screensaver: a 320×240 baseline JPEG of at most 64 KB−16,
// identified by its CRC-16. Recovered from Anker Dock Manager Web
// (uploadScreensaver, readScreensaverJpeg, VC, yN in its index-*.js).

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"time"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	saverW, saverH = 320, 240
	saverMax       = 64*1024 - 16
	chunkUp        = 55 // bytes per upload packet
	chunkDown      = 57 // bytes per download packet

	cmdSaverCurrent = 0x18
	cmdSaverSelect  = 0x19
	cmdSaverDelete  = 0x1A
	cmdCarouselMode = 0x1B
	cmdCarousel     = 0x1C
	cmdCarouselTime = 0x1D
	cmdSaverErase   = 0x29
	saverSlots      = 8 // images the hub stores
	cmdUploadBegin  = 0x20
	cmdUploadChunk  = 0x21
	cmdSaverRead    = 0x65
)

// The vignette Anker's app draws over every image, so the picture fades
// into the hub's bezel: black edges, transparent middle.
//
//go:embed assets/crop-frame.png
var cropFramePNG []byte

var cropFrame = func() image.Image {
	img, _, err := image.Decode(bytes.NewReader(cropFramePNG))
	if err != nil {
		panic(err)
	}
	return img
}()

// PrepareScreensaver turns a PNG, JPEG, GIF or WebP file's bytes into what
// the hub shows: cropped to fill 320×240 around the center, framed like
// Anker's app does, and encoded small enough to upload.
func PrepareScreensaver(src []byte) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, fmt.Errorf("not an image the app can read: %w", err)
	}
	// shortcut: always center-crops, add a crop/zoom control if users want to frame the picture.
	b := img.Bounds()
	crop := b
	if b.Dx()*saverH > b.Dy()*saverW { // wider than 4:3
		w := b.Dy() * saverW / saverH
		crop.Min.X += (b.Dx() - w) / 2
		crop.Max.X = crop.Min.X + w
	} else {
		h := b.Dx() * saverH / saverW
		crop.Min.Y += (b.Dy() - h) / 2
		crop.Max.Y = crop.Min.Y + h
	}
	dst := image.NewRGBA(image.Rect(0, 0, saverW, saverH))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, crop, draw.Src, nil)
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), cropFrame, cropFrame.Bounds(), draw.Over, nil)

	for q := 95; q >= 30; q -= 5 {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: q}); err != nil {
			return nil, err
		}
		out, err := stripJPEG(buf.Bytes())
		if err != nil {
			return nil, err
		}
		if len(out) <= saverMax {
			return out, nil
		}
	}
	return nil, errors.New("image does not fit in 64 KB")
}

// stripJPEG keeps only what the hub's decoder reads, in the order Anker's
// app writes it: SOI, SOF0, DQT, DHT, then the scan to the end.
func stripJPEG(b []byte) ([]byte, error) {
	var sof, scan []byte
	var dqt, dht [][]byte
	for i := 2; i < len(b)-1; {
		if b[i] != 0xFF {
			i++
			continue
		}
		m := b[i+1]
		if m == 0xD9 {
			break
		}
		if m == 0xDA {
			scan = b[i:]
			break
		}
		if i+4 > len(b) {
			break
		}
		n := int(binary.BigEndian.Uint16(b[i+2:]))
		seg := b[i:min(len(b), i+2+n)]
		switch m {
		case 0xC0:
			sof = seg
		case 0xDB:
			dqt = append(dqt, seg)
		case 0xC4:
			dht = append(dht, seg)
		}
		i += 2 + n
	}
	if sof == nil {
		return nil, errors.New("not a baseline JPEG")
	}
	if scan == nil {
		return nil, errors.New("JPEG has no image data")
	}
	out := append([]byte{0xFF, 0xD8}, sof...)
	for _, s := range append(dqt, dht...) {
		out = append(out, s...)
	}
	return append(out, scan...), nil
}

// crc16 is CRC-16/CCITT-FALSE, the hub's id for an image.
func crc16(b []byte) uint16 {
	c := uint16(0xFFFF)
	for _, x := range b {
		c ^= uint16(x) << 8
		for range 8 {
			if c&0x8000 != 0 {
				c = c<<1 ^ 0x1021
			} else {
				c <<= 1
			}
		}
	}
	return c
}

// --- dock calls ---

// CurrentScreensaver returns the CRC of the image the hub shows; 0 for none.
func (d *Dock) CurrentScreensaver() (uint16, error) {
	f, err := d.cmd(cmdSaverCurrent)
	if err != nil {
		return 0, err
	}
	return binary.BigEndian.Uint16(f[3:]), nil
}

type Carousel struct {
	Enabled   bool
	Count     int // images stored on the hub
	Bitmap    int // which of the 8 slots hold one
	IntervalS int
}

// Carousel is the slideshow Anker's desktop app sets up.
func (d *Dock) Carousel() (Carousel, error) {
	f, err := d.cmd(cmdCarousel)
	if err != nil {
		return Carousel{}, err
	}
	return Carousel{Enabled: f[2] == 1, Count: int(f[3]), Bitmap: int(f[5]), IntervalS: u16(f, 6)}, nil
}

// SetSlideshow turns the slideshow of every stored image on or off.
func (d *Dock) SetSlideshow(on bool) error {
	var b byte
	if on {
		if err := d.SetScreensaver(true); err != nil { // as Anker's app does first
			return err
		}
		b = 1
	}
	f, err := d.cmd(cmdCarouselMode, b)
	if err == nil && (f[2] == 1) != on {
		err = errors.New("hub did not change the slideshow")
	}
	return err
}

// SetSlideshowInterval sets the seconds per image, 3–3600, and returns what the hub applied.
func (d *Dock) SetSlideshowInterval(s int) (int, error) {
	s = max(3, min(3600, s))
	f, err := d.cmd(cmdCarouselTime, byte(s>>8), byte(s))
	if err != nil {
		return 0, err
	}
	return u16(f, 2), nil
}

// EraseScreensavers deletes every image the hub stores.
func (d *Dock) EraseScreensavers() error {
	if err := d.send(cmdSaverErase); err != nil {
		return err
	}
	f, err := d.await(cmdSaverErase, 10*time.Second)
	if err != nil {
		return err
	}
	switch f[2] {
	case 0:
		return nil
	case 2:
		return errors.New("hub is busy, try again")
	}
	return fmt.Errorf("hub could not erase every image (slots %08b)", f[3])
}

func (d *Dock) SelectScreensaver(crc uint16) error {
	return d.set(cmdSaverSelect, byte(crc>>8), byte(crc))
}

func (d *Dock) DeleteScreensaver(crc uint16) error {
	f, err := d.cmd(cmdSaverDelete, byte(crc>>8), byte(crc))
	if err == nil && f[2] > 1 {
		err = fmt.Errorf("hub refused to delete the image (0x%02x)", f[2])
	}
	return err
}

// pad64 makes the 64-byte requests of the image download.
func pad64(b ...byte) []byte { return append(b, make([]byte, 64-len(b))...) }

// ReadScreensaver downloads the image the hub shows; nil if it has none.
func (d *Dock) ReadScreensaver() ([]byte, error) {
	time.Sleep(300 * time.Millisecond)
	d.buf = d.buf[:0]
	if err := d.write(pad64(3, cmdSaverRead)); err != nil {
		return nil, err
	}
	f, err := d.readFrame(0x0B, cmdSaverRead, 3, 5*time.Second)
	if err != nil {
		return nil, err
	}
	if f[2] != 0 {
		return nil, fmt.Errorf("hub is busy (0x%02x)", f[2])
	}
	if err := d.write(pad64(2, cmdSaverRead)); err != nil {
		return nil, err
	}
	if f, err = d.readFrame(0x0A, cmdSaverRead, 11, 8*time.Second); err != nil {
		return nil, err
	}
	size, pkts := int(binary.BigEndian.Uint32(f[3:])), int(binary.BigEndian.Uint32(f[7:]))
	if f[2] == 1 || size == 0 {
		return nil, nil
	}
	if f[2] != 0 || size > saverMax || pkts != (size+chunkDown-1)/chunkDown {
		return nil, fmt.Errorf("bad image header (status 0x%02x, %d bytes, %d packets)", f[2], size, pkts)
	}
	out := make([]byte, 0, size)
	for i := range pkts {
		if err := d.write(pad64(2, cmdSaverRead, 1, byte(i>>24), byte(i>>16), byte(i>>8), byte(i))); err != nil {
			return nil, err
		}
		n := min(chunkDown, size-i*chunkDown)
		f, err := d.readFrame(0x0A, cmdSaverRead, 7+n, 8*time.Second)
		if err != nil {
			return nil, err
		}
		if f[2] != 0 || int(binary.BigEndian.Uint32(f[3:])) != i {
			return nil, fmt.Errorf("bad image packet %d", i)
		}
		out = append(out, f[7:]...)
	}
	return out, nil
}

// UploadScreensaver stores img, from PrepareScreensaver, on the hub and
// shows it. progress gets 0–1 as packets go out.
func (d *Dock) UploadScreensaver(img []byte, progress func(float64)) error {
	if len(img) == 0 || len(img) > saverMax {
		return fmt.Errorf("image is %d bytes; the hub takes 1–%d", len(img), saverMax)
	}
	crc := crc16(img)
	pkts := (len(img) + chunkUp - 1) / chunkUp
	time.Sleep(300 * time.Millisecond)
	d.buf = d.buf[:0]

	// A TLV header: size, packet size and count, CRC.
	h := []byte{2, cmdUploadBegin, 0xA1, 1, 0xFF, 0xA2, 5, 3}
	h = binary.BigEndian.AppendUint32(h, uint32(len(img)))
	h = append(h, 0xA3, 2, 1, 0, 0xA4, 3, 2, 0, chunkUp, 0xA5, 5, 3)
	h = binary.BigEndian.AppendUint32(h, uint32(pkts))
	h = append(h, 0xA6, 2, byte(crc>>8), byte(crc))
	if err := d.write(h); err != nil {
		return err
	}
	f, err := d.readFrame(0x0A, cmdUploadBegin, 3, time.Minute) // the hub may back up the old image first
	if err != nil {
		return err
	}
	if f[2] != 0 {
		return fmt.Errorf("hub refused the upload: %s", map[byte]string{1: "busy", 2: "backup failed", 3: "CRC error"}[f[2]])
	}
	for i := range pkts {
		p := binary.BigEndian.AppendUint32([]byte{2, cmdUploadChunk}, uint32(i))
		if err := d.write(append(p, img[i*chunkUp:min(len(img), (i+1)*chunkUp)]...)); err != nil {
			return err
		}
		if progress != nil {
			progress(float64(i+1) / float64(pkts))
		}
	}
	if f, err = d.readFrame(0x0A, cmdUploadChunk, 13, 30*time.Second); err != nil {
		return err
	}
	if f[2] != 0x10 {
		return fmt.Errorf("hub could not store the image (0x%02x)", f[2])
	}
	time.Sleep(300 * time.Millisecond)
	return d.SelectScreensaver(crc)
}
