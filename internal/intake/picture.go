package intake

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
)

// Picture is an upright picture without the hidden data of its file.
type Picture struct {
	W, H  int // size of the upright original in pixels
	Data  []byte
	Print Print
}

const (
	maxPixels = 24_000_000
	longest   = 1600 // pixels of the stored copy
)

var decoding = make(chan struct{}, 2) // two pictures at a time, because an open picture needs much memory

// ReadPicture opens a JPEG or PNG file, turns it upright, makes it smaller when it is large and drops everything
// that is not picture, such as the place where it was taken.
func ReadPicture(b []byte) (Picture, error) {
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || kind != "jpeg" && kind != "png" {
		return Picture{}, errors.New("only JPEG and PNG pictures can be read")
	}
	if cfg.Width < 8 || cfg.Height < 8 || cfg.Width > 20000 || cfg.Height > 20000 || cfg.Width*cfg.Height > maxPixels {
		return Picture{}, errors.New("a picture needs at least 8 pixels on each side and at most 24 million in all")
	}
	decoding <- struct{}{}
	defer func() { <-decoding }()
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return Picture{}, errors.New("the picture is damaged")
	}
	turn := 1
	if kind == "jpeg" {
		turn = orientation(b)
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	k := 1.0
	if m := max(w, h); m > longest {
		k = float64(longest) / float64(m)
	}
	small := shrink(src, max(1, int(float64(w)*k+.5)), max(1, int(float64(h)*k+.5)))
	up := upright(small, turn)
	if turn > 4 {
		w, h = h, w
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, up, &jpeg.Options{Quality: 88}); err != nil {
		return Picture{}, errors.New("the picture could not be stored")
	}
	sum := sha256.Sum256(up.Pix)
	return Picture{w, h, out.Bytes(), Print{Equal: hex.EncodeToString(sum[:12]), Near: gradient(up)}}, nil
}

// shrink averages the pixels that fall into each new one. Transparent parts become white.
func shrink(src image.Image, w, h int) *image.RGBA {
	b := src.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	sw, sh := b.Dx(), b.Dy()
	strip := image.NewRGBA(image.Rect(0, 0, sw, 1)) // one line of the original at a time
	sum, n := make([]int, w*3), make([]int, w)
	flush := func(y int) {
		for x := range w {
			d := max(1, n[x])
			out.SetRGBA(x, y, color.RGBA{uint8(sum[3*x] / d), uint8(sum[3*x+1] / d), uint8(sum[3*x+2] / d), 255})
		}
		clear(sum)
		clear(n)
	}
	at := 0
	for y := range sh {
		if t := y * h / sh; t != at {
			flush(at)
			at = t
		}
		draw.Draw(strip, strip.Bounds(), image.White, image.Point{}, draw.Src)
		draw.Draw(strip, strip.Bounds(), src, image.Pt(b.Min.X, b.Min.Y+y), draw.Over)
		for x := range sw {
			t, p := x*w/sw, strip.Pix[4*x:]
			sum[3*t] += int(p[0])
			sum[3*t+1] += int(p[1])
			sum[3*t+2] += int(p[2])
			n[t]++
		}
	}
	flush(at)
	return out
}

// upright undoes the turn that a camera has noted in the file.
func upright(s *image.RGBA, turn int) *image.RGBA {
	if turn < 2 || turn > 8 {
		return s
	}
	w, h := s.Rect.Dx(), s.Rect.Dy()
	ow, oh := w, h
	if turn > 4 {
		ow, oh = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, ow, oh))
	for y := range h {
		for x := range w {
			nx, ny := x, y
			switch turn {
			case 2:
				nx = w - 1 - x
			case 3:
				nx, ny = w-1-x, h-1-y
			case 4:
				ny = h - 1 - y
			case 5:
				nx, ny = y, x
			case 6:
				nx, ny = h-1-y, x
			case 7:
				nx, ny = h-1-y, w-1-x
			case 8:
				nx, ny = y, w-1-x
			}
			out.SetRGBA(nx, ny, s.RGBAAt(x, y))
		}
	}
	return out
}

// orientation finds the note about the turn in a JPEG file. 1 means upright.
func orientation(b []byte) int {
	for i := 2; i+4 <= len(b) && b[i] == 0xFF; {
		m, n := b[i+1], int(binary.BigEndian.Uint16(b[i+2:]))
		if m == 0xDA || n < 2 || i+2+n > len(b) {
			return 1
		}
		p := b[i+4 : i+2+n]
		if m == 0xE1 && len(p) > 14 && string(p[:6]) == "Exif\x00\x00" {
			return exif(p[6:])
		}
		i += 2 + n
	}
	return 1
}

func exif(t []byte) int {
	var o binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		o = binary.LittleEndian
	case "MM":
		o = binary.BigEndian
	default:
		return 1
	}
	at := int64(o.Uint32(t[4:]))
	if at < 8 || at+2 > int64(len(t)) {
		return 1
	}
	n := int64(o.Uint16(t[at:]))
	for i := range n {
		e := at + 2 + 12*i
		if e+12 > int64(len(t)) {
			return 1
		}
		if o.Uint16(t[e:]) == 0x0112 {
			if v := int(o.Uint16(t[e+8:])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}

// gradient is a fingerprint of the picture itself: for 64 places it notes whether the picture gets brighter to the right.
func gradient(s *image.RGBA) uint64 {
	small := shrink(s, 9, 8)
	g := func(x, y int) int {
		c := small.RGBAAt(x, y)
		return 299*int(c.R) + 587*int(c.G) + 114*int(c.B)
	}
	var p uint64
	for y := range 8 {
		for x := range 8 {
			if g(x+1, y) > g(x, y) {
				p |= 1 << (8*y + x)
			}
		}
	}
	return p
}

var _ = png.Decode // registers the format
