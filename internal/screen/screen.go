// Package screen converts images to the K86 display format and back.
//
// The display takes RGB565, high byte first, in column-major order
// (x outer, y inner); a row-major frame comes out sheared.
package screen

import (
	"fmt"
	"image"
	"image/color"
	stddraw "image/draw"

	"golang.org/x/image/draw"
)

// Fit says how a picture of another aspect ratio is mapped onto the panel.
type Fit int

const (
	Contain Fit = iota // whole picture visible, black bars
	Cover              // fill the panel, crop the overflow
	Stretch            // fill the panel, distort
)

func ParseFit(s string) (Fit, error) {
	switch s {
	case "", "contain":
		return Contain, nil
	case "cover":
		return Cover, nil
	case "stretch":
		return Stretch, nil
	}
	return 0, fmt.Errorf("unknown fit %q (want contain, cover or stretch)", s)
}

// Scale renders src onto a w×h black canvas.
func Scale(src image.Image, w, h int, fit Fit) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	stddraw.Draw(dst, dst.Bounds(), image.NewUniform(color.Black), image.Point{}, stddraw.Src)
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw == 0 || sh == 0 {
		return dst
	}
	target := dst.Bounds()
	from := sb
	switch fit {
	case Contain:
		// Largest rectangle with the source aspect that fits the panel.
		tw, th := w, sh*w/sw
		if th > h {
			tw, th = sw*h/sh, h
		}
		x0, y0 := (w-tw)/2, (h-th)/2
		target = image.Rect(x0, y0, x0+tw, y0+th)
	case Cover:
		// Largest source rectangle with the panel aspect, centred.
		cw, ch := sw, sw*h/w
		if ch > sh {
			cw, ch = sh*w/h, sh
		}
		x0, y0 := sb.Min.X+(sw-cw)/2, sb.Min.Y+(sh-ch)/2
		from = image.Rect(x0, y0, x0+cw, y0+ch)
	}
	draw.CatmullRom.Scale(dst, target, src, from, draw.Over, nil)
	return dst
}

// Encode packs a w×h image as RGB565 big-endian, column-major.
func Encode(img *image.RGBA) []byte {
	b := img.Bounds()
	out := make([]byte, 0, b.Dx()*b.Dy()*2)
	for x := b.Min.X; x < b.Max.X; x++ {
		for y := b.Min.Y; y < b.Max.Y; y++ {
			c := img.RGBAAt(x, y)
			v := uint16(c.R>>3)<<11 | uint16(c.G>>2)<<5 | uint16(c.B>>3)
			out = append(out, byte(v>>8), byte(v))
		}
	}
	return out
}

// Decode is the inverse of Encode, for previews and tests.
func Decode(data []byte, w, h int) (*image.RGBA, error) {
	if len(data) != w*h*2 {
		return nil, fmt.Errorf("got %d bytes, want %d for %dx%d", len(data), w*h*2, w, h)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	i := 0
	for x := 0; x < w; x++ {
		for y := 0; y < h; y++ {
			v := uint16(data[i])<<8 | uint16(data[i+1])
			i += 2
			r, g, b := byte(v>>11), byte(v>>5&0x3F), byte(v&0x1F)
			img.SetRGBA(x, y, color.RGBA{r<<3 | r>>2, g<<2 | g>>4, b<<3 | b>>2, 0xFF})
		}
	}
	return img, nil
}
