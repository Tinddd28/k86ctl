package proto

import (
	"fmt"
	"time"
)

// ClockCommand builds the 0x28 packet from the wall-clock fields of t
// (pass local time: the board shows exactly what it receives).
//
// Layout per PROTOCOL.md "Clock [FW] [HW]": regular checksum of bytes 0..6
// in byte 7, then the fields past it: year big-endian in 8..9, month 10,
// day 11, hour (0..23) 12, minute 13, second 14. Bytes 1..6 are zero.
func ClockCommand(t time.Time) (Packet, error) {
	if y := t.Year(); y < 2000 || y > 2099 {
		return Packet{}, fmt.Errorf("clock: year %d looks wrong, refusing to send", y)
	}
	p, err := Command(OpSetClock)
	if err != nil {
		return p, err
	}
	y := t.Year()
	p[8], p[9] = byte(y>>8), byte(y)
	p[10] = byte(t.Month())
	p[11] = byte(t.Day())
	p[12] = byte(t.Hour())
	p[13] = byte(t.Minute())
	p[14] = byte(t.Second())
	return p, nil
}
