package proto

import (
	"testing"
	"time"
)

func TestClockCommand(t *testing.T) {
	ts := time.Date(2026, time.November, 13, 21, 5, 9, 0, time.Local)
	p, err := ClockCommand(ts)
	if err != nil {
		t.Fatal(err)
	}
	want := [15]byte{0x28, 0, 0, 0, 0, 0, 0, 0xD7, 0x07, 0xEA, 11, 13, 21, 5, 9}
	if [15]byte(p[:15]) != want {
		t.Fatalf("got  % x\nwant % x", p[:15], want)
	}
	for _, b := range p[15:] {
		if b != 0 {
			t.Fatal("tail must be zero")
		}
	}
	if err := CheckAllowed(OpSetClock, GenYC500); err != nil {
		t.Error(err)
	}
	if CheckAllowed(OpSetClock, GenUnknown) == nil {
		t.Error("0x28 must need a known generation")
	}
}

func TestClockCommandRejectsBogusYear(t *testing.T) {
	if _, err := ClockCommand(time.Time{}); err == nil {
		t.Fatal("zero time accepted")
	}
}
