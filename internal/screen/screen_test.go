package screen

import (
	"image"
	"image/color"
	"testing"
)

func TestEncodeColumnMajorRGB565(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.SetRGBA(0, 0, color.RGBA{0xFF, 0, 0, 0xFF}) // red   F800
	img.SetRGBA(1, 0, color.RGBA{0, 0xFF, 0, 0xFF}) // green 07E0
	img.SetRGBA(0, 1, color.RGBA{0, 0, 0xFF, 0xFF}) // blue  001F
	img.SetRGBA(1, 1, color.RGBA{0xFF, 0xFF, 0xFF, 0xFF})
	got := Encode(img)
	// Column-major: (0,0) (0,1) (1,0) (1,1), high byte first.
	want := []byte{0xF8, 0x00, 0x00, 0x1F, 0x07, 0xE0, 0xFF, 0xFF}
	if string(got) != string(want) {
		t.Fatalf("got % x, want % x", got, want)
	}
	back, err := Decode(got, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if back.RGBAAt(1, 0) != (color.RGBA{0, 0xFF, 0, 0xFF}) || back.RGBAAt(0, 1) != (color.RGBA{0, 0, 0xFF, 0xFF}) {
		t.Fatalf("round trip lost orientation: %v %v", back.RGBAAt(1, 0), back.RGBAAt(0, 1))
	}
}

func white(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 0xFF
	}
	return img
}

func TestScaleContainLetterboxes(t *testing.T) {
	// A square onto 240x135: 135x135 centred, black bars left and right.
	out := Scale(white(100, 100), 240, 135, Contain)
	if out.Bounds().Dx() != 240 || out.Bounds().Dy() != 135 {
		t.Fatal("wrong size")
	}
	if out.RGBAAt(5, 67).R != 0 || out.RGBAAt(234, 67).R != 0 {
		t.Error("expected black bars at the sides")
	}
	if out.RGBAAt(120, 67).R != 0xFF {
		t.Error("expected the picture in the middle")
	}
}

func TestScaleCoverAndStretchFill(t *testing.T) {
	for _, f := range []Fit{Cover, Stretch} {
		out := Scale(white(100, 100), 240, 135, f)
		if out.RGBAAt(1, 1).R != 0xFF || out.RGBAAt(238, 133).R != 0xFF {
			t.Errorf("fit %d left the corners black", f)
		}
	}
}

func TestParseFit(t *testing.T) {
	if _, err := ParseFit("zoom"); err == nil {
		t.Error("unknown fit accepted")
	}
}
