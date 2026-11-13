package proto

import "testing"

var k86Screen = Screen{W: 240, H: 135, Slots: 5}

func TestScreenAnnounce(t *testing.T) {
	p, err := ScreenAnnounce(k86Screen, 0, k86Screen.FrameLen())
	if err != nil {
		t.Fatal(err)
	}
	// 64800 = 0xFD20; bbox (0,0,240,135); checksum over 0..6.
	want := [19]byte{0xA5, 0, 1, 0, 0x20, 0xFD, 0, 0, 0, 0, 240, 135}
	want[7] = Checksum(want[:7])
	if [19]byte(p[:19]) != want {
		t.Fatalf("got  % x\nwant % x", p[:19], want)
	}
	if _, err := ScreenAnnounce(k86Screen, 5, 100); err == nil {
		t.Error("slot 5 accepted on a 5-slot screen")
	}
	if _, err := ScreenAnnounce(Screen{W: 320, H: 170, Slots: 1}, 0, 100); err == nil {
		t.Error("320-wide screen accepted on yc500")
	}
}

func TestScreenPages(t *testing.T) {
	data := make([]byte, k86Screen.FrameLen())
	for i := range data {
		data[i] = byte(i)
	}
	pages, err := ScreenPages(2, data)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1158 {
		t.Fatalf("%d pages, want 1158", len(pages))
	}
	p := pages[1157] // last page carries the remaining 8 bytes
	want := [8]byte{0x25, 2, 1, 0, 0x85, 0x04, 8}
	want[7] = Checksum(want[:7])
	if [8]byte(p[:8]) != want {
		t.Fatalf("last header % x, want % x", p[:8], want)
	}
	off := 1157 * ScreenPageData
	for i := 0; i < 8; i++ {
		if p[8+i] != data[off+i] {
			t.Fatal("last page data mismatch")
		}
	}
	for _, b := range p[16:] {
		if b != 0 {
			t.Fatal("padding must be zero")
		}
	}
	if pages[0][8] != 0 || pages[1][8] != data[56] {
		t.Fatal("pages must be consecutive 56-byte chunks")
	}
	if err := CheckAllowed(OpScreenPage, GenYC500); err != nil {
		t.Error(err)
	}
	if CheckAllowed(OpScreenAnnounce, GenUnknown) == nil || CheckAllowed(OpScreenAnnounce, GenGen2) == nil {
		t.Error("screen upload must be yc500-only")
	}
}
