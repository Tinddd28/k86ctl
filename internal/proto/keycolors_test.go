package proto

import "testing"

func TestUserPicPackets(t *testing.T) {
	var k KeyColors
	for i := range k {
		k[i] = byte(i)
	}
	if err := k.Set(127, 0xAA, 0xBB, 0xCC); err != nil {
		t.Fatal(err)
	}
	pages, err := UserPicPackets(&k)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 7 {
		t.Fatalf("%d pages, want 7", len(pages))
	}
	// Header: [0x0C, 0, len lo, len hi, page, 0, 0, ck]; 384 = 0x0180.
	want := [8]byte{0x0C, 0, 0x80, 0x01, 6, 0, 0}
	want[7] = Checksum(want[:7])
	last := pages[6]
	if [8]byte(last[:8]) != want {
		t.Fatalf("last header % x, want % x", last[:8], want)
	}
	// Page 6 carries bytes 336..383 (48 bytes); slot 127 is the last RGB.
	if last[8] != k[336] || last[8+45] != 0xAA || last[8+47] != 0xCC || last[8+48] != 0 {
		t.Fatalf("last page data % x", last[8:60])
	}
	if pages[1][8] != k[56] {
		t.Fatal("pages must carry consecutive 56-byte chunks")
	}
	if k.Set(128, 1, 2, 3) == nil {
		t.Fatal("slot 128 accepted")
	}
	if err := CheckAllowed(OpSetUserPic, GenYC500); err != nil {
		t.Error(err)
	}
	if CheckAllowed(OpSetUserPic, GenUnknown) == nil || CheckAllowed(OpSetUserPic, GenGen2) == nil {
		t.Error("0x0C must be yc500-only (gen2 has a different header)")
	}
}

func TestPerKeyLighting(t *testing.T) {
	l := PerKeyLighting(Lighting{Mode: 1, WireSpeed: 2, Brightness: 3, Option: 4, Flags: 7, R: 1, G: 2, B: 3})
	want := Lighting{Mode: 13, WireSpeed: 2, Brightness: 3, R: 0, G: 200, B: 200}
	if l != want {
		t.Fatalf("got %+v, want %+v", l, want)
	}
	if err := l.Validate(MainZone); err != nil {
		t.Fatal(err)
	}
}

func TestColourNamePerKey(t *testing.T) {
	l := Lighting{Mode: PerKeyMode, Flags: 0}
	if got := l.ColourName(); got != "per-key pattern (set with keys set)" {
		t.Fatalf("got %q", got)
	}
}
