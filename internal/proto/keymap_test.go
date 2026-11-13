package proto

import "testing"

func TestKeymapReadRequest(t *testing.T) {
	p, err := KeymapReadRequest(false, 2, 7)
	if err != nil {
		t.Fatal(err)
	}
	want := [8]byte{0x89, 2, 7}
	want[7] = Checksum(want[:7])
	if [8]byte(p[:8]) != want {
		t.Fatalf("got % x, want % x", p[:8], want)
	}
	if p, _ := KeymapReadRequest(true, 0, 0); p[0] != 0x90 {
		t.Fatal("Fn layer must use 0x90")
	}
	if _, err := KeymapReadRequest(false, 0, 8); err == nil {
		t.Fatal("page 8 accepted")
	}
	if err := CheckAllowed(OpReadKeymap, GenYC500); err != nil {
		t.Error(err)
	}
	if CheckAllowed(OpReadKeymap, GenUnknown) == nil || CheckAllowed(OpReadFnLayer, GenGen2) == nil {
		t.Error("keymap reads must be yc500-only")
	}
}

// Slot values seen in a sharkfin export of the K86.
func TestSlotString(t *testing.T) {
	cases := map[Slot]string{
		{0, 0, 0x29, 0}: "HID Esc",
		{0, 0, 0x04, 0}: "HID A",
		{0, 0, 0x1E, 0}: "HID 1",
		{0, 0, 0x3A, 0}: "HID F1",
		{0, 0, 0xE1, 0}: "HID LShift",
		{10, 1, 0, 0}:   "Fn",
		{3, 0, 0xE2, 0}: "consumer Mute",
		{3, 0, 0xE9, 0}: "consumer Vol+",
		{3, 0, 0x6F, 0}: "consumer 0x006f",
		{0, 0, 0, 0}:    "-",
		{9, 0, 4, 0}:    "macro 4 (mode 0)",
	}
	for s, want := range cases {
		if got := s.String(); got != want {
			t.Errorf("% x: got %q, want %q", s[:], got, want)
		}
	}
}
