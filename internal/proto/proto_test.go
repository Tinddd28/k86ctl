package proto

import "testing"

func TestChecksum(t *testing.T) {
	if got := Checksum([]byte{0x8F, 0, 0, 0, 0, 0, 0}); got != 0x70 {
		t.Errorf("identify checksum = %#x, want 0x70", got)
	}
	if got := Checksum([]byte{0xFF, 0x02}); got != 0xFE { // wraps mod 256
		t.Errorf("wrapping checksum = %#x, want 0xfe", got)
	}
}

func TestCommand(t *testing.T) {
	p, err := Command(OpIdentify)
	if err != nil {
		t.Fatal(err)
	}
	if p[0] != 0x8F || p[7] != 0x70 {
		t.Fatalf("got % x", p[:8])
	}
	for _, b := range p[8:] {
		if b != 0 {
			t.Fatal("tail must be zero")
		}
	}
	if _, err := Command(0x28, 1, 2, 3, 4, 5, 6, 7); err == nil {
		t.Fatal("expected error for oversized payload")
	}
}

func TestLEDCommand(t *testing.T) {
	p := LEDCommand(0x07, [7]byte{1, 3, 4, 0x07, 0xFA, 0xFA, 0xFA})
	if p[8] != Checksum(p[:8]) || p[7] != 0xFA {
		t.Fatalf("got % x", p[:9])
	}
}

func TestParseIdentify(t *testing.T) {
	var r Packet
	r[0] = 0x8F
	r[1], r[2], r[3], r[4] = 0x78, 0x56, 0x34, 0x12
	r[7], r[8] = 0x15, 0x01
	id, err := ParseIdentify(r)
	if err != nil {
		t.Fatal(err)
	}
	if id.ID != 0x12345678 || id.Gen2Revision != 0x0115 {
		t.Fatalf("got %+v", id)
	}
	r[0] = 0x87
	if _, err := ParseIdentify(r); err == nil {
		t.Fatal("expected error for wrong opcode echo")
	}
}

// Replies captured from a real K86 on 2026-11-13. Bytes the firmware does not
// fill keep the request's content (byte 7 is the request checksum).
func TestRealK86Replies(t *testing.T) {
	id, err := ParseIdentify(Packet{0x8f, 0x90, 0x04, 0, 0, 0, 0, 0x70})
	if err != nil || id.ID != 0x490 {
		t.Fatalf("identify: %+v, %v", id, err)
	}
	rev, err := ParseRevisionYC500(Packet{0x80, 0x14, 0x01, 0, 0, 0, 0, 0x7f})
	if err != nil || rev != 0x0114 {
		t.Fatalf("revision: %#x, %v", rev, err)
	}
	l, err := ParseLighting(Packet{0x87, 0x01, 0x05, 0x04, 0x04, 0xb4, 0xb4, 0xb4}, OpGetLighting)
	want := Lighting{Mode: 1, WireSpeed: 5, Brightness: 4, Flags: 4, R: 0xb4, G: 0xb4, B: 0xb4}
	if err != nil || l != want {
		t.Fatalf("lighting: %+v, %v", l, err)
	}
	if got := l.ColourName(); got != "preset cyan" { // user confirmed cyan
		t.Fatalf("colour = %q", got)
	}
	l, _ = ParseLighting(Packet{0x87, 0x01, 0x00, 0x04, 0x06, 0xb4, 0xb4, 0xb4}, OpGetLighting)
	if l.WireSpeed != 0 || l.ColourName() != "preset magenta" {
		t.Fatalf("second snapshot: %+v %q", l, l.ColourName())
	}
}

func TestParseLighting(t *testing.T) {
	r := Packet{0x87, 13, 3, 4, 0x27, 0x10, 0x20, 0x30}
	l, err := ParseLighting(r, 0x87)
	if err != nil {
		t.Fatal(err)
	}
	want := Lighting{Mode: 13, WireSpeed: 3, Brightness: 4, Option: 2, Flags: 7, R: 0x10, G: 0x20, B: 0x30}
	if l != want {
		t.Fatalf("got %+v, want %+v", l, want)
	}
}

func TestParseColour(t *testing.T) {
	cases := []struct {
		in          string
		flags       byte
		r, g, b     byte
		rgb, wantOK bool
	}{
		{"cyan", 4, 0, 0, 0, false, true},
		{"red", 0, 0, 0, 0, false, true},
		{"rainbow", 8, 0, 0, 0, false, true},
		{"#ff8000", 7, 0xff, 0x80, 0x00, true, true},
		{"00ff00", 7, 0, 0xff, 0, true, true},
		{"#ffffff", 7, 0xfa, 0xfa, 0xfa, true, true},
		{"pink", 0, 0, 0, 0, false, false},
		{"#12345", 0, 0, 0, 0, false, false},
		{"#zzzzzz", 0, 0, 0, 0, false, false},
	}
	for _, c := range cases {
		f, r, g, b, rgb, err := ParseColour(c.in)
		if (err == nil) != c.wantOK {
			t.Errorf("%q: err %v", c.in, err)
			continue
		}
		if c.wantOK && (f != c.flags || r != c.r || g != c.g || b != c.b || rgb != c.rgb) {
			t.Errorf("%q: got %d #%02x%02x%02x %v", c.in, f, r, g, b, rgb)
		}
	}
}

func TestLightingPayloadAndValidate(t *testing.T) {
	l := Lighting{Mode: 1, WireSpeed: 0, Brightness: 4, Flags: 6, R: 0xb4, G: 0xb4, B: 0xb4}
	// Must reproduce the real 0x87 reply bytes 1..7 for the same state.
	if p := l.Payload(); p != [7]byte{0x01, 0x00, 0x04, 0x06, 0xb4, 0xb4, 0xb4} {
		t.Fatalf("payload % x", p)
	}
	if err := l.Validate(MainZone); err != nil {
		t.Fatal(err)
	}
	bad := []Lighting{
		{Mode: 20, Brightness: 1},
		{Mode: 1, Brightness: 5},
		{Mode: 1, WireSpeed: 5},
		{Mode: 1, Flags: 9},
		{Mode: 1, Flags: 7, R: 7, G: 7, B: 7},
	}
	for _, b := range bad {
		if b.Validate(MainZone) == nil {
			t.Errorf("%+v passed validation", b)
		}
	}
}

func TestCheckAllowed(t *testing.T) {
	for _, op := range []byte{0x7F, 0xAC, 0x30, 0x2C, 0x1C, 0x1E, 0x01, 0x02} {
		for _, g := range []Generation{GenUnknown, GenYC500, GenGen2} {
			if CheckAllowed(op, g) == nil {
				t.Errorf("forbidden opcode %#x allowed for %s", op, g)
			}
		}
	}
	for _, op := range []byte{0x8F, 0x80, 0x87, 0x88} {
		if err := CheckAllowed(op, GenUnknown); err != nil {
			t.Errorf("read-only %#x rejected: %v", op, err)
		}
	}
	if CheckAllowed(OpSetLighting, GenUnknown) == nil || CheckAllowed(OpSetLighting, GenGen2) == nil {
		t.Error("0x07 must be allowed only on yc500")
	}
	if err := CheckAllowed(OpSetLighting, GenYC500); err != nil {
		t.Error(err)
	}
	// 0x09 collides between generations and must not pass while unknown.
	if CheckAllowed(0x09, GenUnknown) == nil {
		t.Error("0x09 allowed with unknown generation")
	}
}

func TestZones(t *testing.T) {
	off := Lighting{Mode: 0, WireSpeed: 3, Brightness: 4, Flags: FlagsRainbow}
	if err := off.Validate(SideZone); err != nil {
		t.Errorf("side mode 0 (off) rejected: %v", err)
	}
	if off.Validate(MainZone) == nil {
		t.Error("main mode 0 must be rejected")
	}
	if err := CheckAllowed(OpSetSideLight, GenYC500); err != nil {
		t.Error(err)
	}
	if CheckAllowed(OpSetSideLight, GenUnknown) == nil || CheckAllowed(OpSetSideLight, GenGen2) == nil {
		t.Error("0x08 must be allowed only on yc500")
	}
	for _, s := range []string{"", "main", "side"} {
		if _, err := ZoneByName(s); err != nil {
			t.Error(err)
		}
	}
	fast := Lighting{Mode: 4, WireSpeed: 4, Brightness: 4, Flags: FlagsRainbow}
	if err := fast.Validate(SideZone); err != nil {
		t.Errorf("side speed 4 rejected: %v", err)
	}
	fast.WireSpeed = 5 // freezes the side animation on K86
	if fast.Validate(SideZone) == nil {
		t.Error("side speed 5 must be rejected")
	}
	if fast.Validate(MainZone) == nil { // freezes the main animation on K86 too
		t.Error("main speed 5 must be rejected")
	}
	if _, err := ZoneByName("back"); err == nil {
		t.Error("unknown zone accepted")
	}
}
