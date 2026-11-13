// Package proto builds and parses RongYuan/ROYUAN configuration packets.
// Source: sharkfin docs/PROTOCOL.md; anything not marked as verified must be
// checked against the real K86.
package proto

import (
	"encoding/binary"
	"fmt"
)

const PacketLen = 64

type Packet = [PacketLen]byte

// Checksum returns 0xFF - (sum(b) & 0xFF).
func Checksum(b []byte) byte {
	var s byte
	for _, v := range b {
		s += v
	}
	return 0xFF - s
}

// Command builds a regular command: opcode, up to 6 payload bytes,
// checksum of bytes 0..6 in byte 7.
func Command(op byte, payload ...byte) (Packet, error) {
	var p Packet
	if len(payload) > 6 {
		return p, fmt.Errorf("opcode 0x%02x: payload of %d bytes does not fit before the checksum", op, len(payload))
	}
	p[0] = op
	copy(p[1:], payload)
	p[7] = Checksum(p[0:7])
	return p, nil
}

// LEDCommand builds a 0x07/0x08 packet: opcode, 7 payload bytes,
// checksum of bytes 0..7 in byte 8.
func LEDCommand(op byte, payload [7]byte) Packet {
	var p Packet
	p[0] = op
	copy(p[1:], payload[:])
	p[8] = Checksum(p[0:8])
	return p
}

// Identify is the parsed reply to 0x8F.
type Identify struct {
	ID uint32
	// Gen2Revision is (reply[8]<<8)|reply[7]; meaningful only on gen2 firmware.
	Gen2Revision uint16
	Raw          Packet
}

func ParseIdentify(r Packet) (Identify, error) {
	if r[0] != OpIdentify {
		return Identify{}, fmt.Errorf("identify: reply starts with 0x%02x, want 0x%02x", r[0], OpIdentify)
	}
	return Identify{
		ID:           binary.LittleEndian.Uint32(r[1:5]),
		Gen2Revision: uint16(r[8])<<8 | uint16(r[7]),
		Raw:          r,
	}, nil
}

// ParseRevisionYC500 decodes the 0x80 reply as yc500 does: (reply[2]<<8)|reply[1].
// On gen2 the reply is all zeros over the cable.
func ParseRevisionYC500(r Packet) (uint16, error) {
	if r[0] != OpGetRevision {
		return 0, fmt.Errorf("revision: reply starts with 0x%02x, want 0x%02x", r[0], OpGetRevision)
	}
	return uint16(r[2])<<8 | uint16(r[1]), nil
}

// Lighting is the raw LEDPARAM layout: [op, mode, speed, brightness, option<<4|flags, R, G, B, ck8].
// Speed is kept as sent on the wire: its meaning (inverted, 1..5 vs 0..4)
// depends on the firmware generation.
type Lighting struct {
	Mode       byte
	WireSpeed  byte
	Brightness byte
	Option     byte // high nibble
	Flags      byte // low nibble; on GET 0..6 is a preset colour index that overrides RGB
	R, G, B    byte
}

const (
	FlagsCustomRGB = 7
	FlagsRainbow   = 8

	MaxBrightness = 4
)

// Zone is a lighting area with its own opcodes and mode list. Both use the LEDPARAM layout.
type Zone struct {
	Name  string
	GetOp byte
	SetOp byte
	Modes map[byte]string
	// SpeedInverted: wire 0 is the fastest.
	SpeedInverted bool
	MaxWireSpeed  byte
}

var (
	MainZone = Zone{
		// Inverted, verified on K86: 0 is the fastest (100% on the screen), 4 the slowest,
		// 5 freezes the animation. The board itself may report 5 (seen in static mode).
		Name: "main", GetOp: OpGetLighting, SetOp: OpSetLighting, SpeedInverted: true, MaxWireSpeed: 4,
		Modes: map[byte]string{
			1: "static", 2: "breathing", 3: "spectrum", 4: "wave", 5: "ripple", 6: "star dots", 7: "flow",
			8: "key shadow", 9: "layers", 10: "sine", 11: "spring", 12: "neon", 13: "per-key", 14: "radiant",
			15: "loop", 16: "colour grid", 17: "snowfall", 18: "meteor", 19: "silent snow", 23: "train", 24: "endless",
		},
	}
	// SideZone is the edge/underglow light. Present on K86 id 1168 (verified by reading 0x88 while switching it).
	SideZone = Zone{
		// Not inverted, verified on K86: 0 slowest, 4 fastest, 5 freezes the animation.
		Name: "side", GetOp: OpGetSideLight, SetOp: OpSetSideLight, MaxWireSpeed: 4,
		Modes: map[byte]string{0: "off", 1: "static", 2: "breathing", 3: "neon", 4: "wave", 5: "snake"},
	}
)

func ZoneByName(s string) (Zone, error) {
	switch s {
	case "", "main":
		return MainZone, nil
	case "side":
		return SideZone, nil
	}
	return Zone{}, fmt.Errorf("unknown zone %q (want main or side)", s)
}

// Payload returns bytes 1..7 of a LEDPARAM packet.
func (l Lighting) Payload() [7]byte {
	return [7]byte{l.Mode, l.WireSpeed, l.Brightness, l.Option<<4 | l.Flags&0x0F, l.R, l.G, l.B}
}

// Validate checks ranges for the given zone before anything is sent.
func (l Lighting) Validate(z Zone) error {
	if _, ok := z.Modes[l.Mode]; !ok {
		return fmt.Errorf("mode %d is not a known %s lighting mode", l.Mode, z.Name)
	}
	if l.WireSpeed > z.MaxWireSpeed {
		return fmt.Errorf("%s speed %d out of range 0..%d", z.Name, l.WireSpeed, z.MaxWireSpeed)
	}
	if l.Brightness > MaxBrightness {
		return fmt.Errorf("brightness %d out of range 0..%d", l.Brightness, MaxBrightness)
	}
	if l.Option > 0x0F || l.Flags > FlagsRainbow {
		return fmt.Errorf("option %d / flags %d out of range", l.Option, l.Flags)
	}
	if l.Flags == FlagsCustomRGB && l.R < 8 && l.G < 8 && l.B < 8 {
		return fmt.Errorf("colour #%02x%02x%02x is below 0x080808 and will not light", l.R, l.G, l.B)
	}
	return nil
}

// ParseColour turns a preset name, "rainbow" or "#rrggbb" into flags and RGB.
// For presets and rainbow ok RGB is false: the caller keeps the current RGB.
// Pure white is sent as #fafafa, as the vendor software does.
func ParseColour(s string) (flags, r, g, b byte, rgb bool, err error) {
	for i, name := range presetColours {
		if s == name {
			return byte(i), 0, 0, 0, false, nil
		}
	}
	if s == "rainbow" {
		return FlagsRainbow, 0, 0, 0, false, nil
	}
	h := s
	if len(h) == 7 && h[0] == '#' {
		h = h[1:]
	}
	var v uint32
	if len(h) != 6 {
		return 0, 0, 0, 0, false, fmt.Errorf("colour %q: want a preset (%v), rainbow or #rrggbb", s, presetColours)
	}
	if _, err := fmt.Sscanf(h, "%06x", &v); err != nil {
		return 0, 0, 0, 0, false, fmt.Errorf("colour %q: %v", s, err)
	}
	if v == 0xFFFFFF {
		v = 0xFAFAFA
	}
	return FlagsCustomRGB, byte(v >> 16), byte(v >> 8), byte(v), true, nil
}

// presetColours are the flag values 0..6 that select a built-in colour.
// Verified on K86: 4 = cyan. The rest follow PROTOCOL.md.
var presetColours = [...]string{"red", "orange", "yellow", "green", "cyan", "blue", "magenta"}

// ColourName describes what colour source the flags nibble selects.
func (l Lighting) ColourName() string {
	switch {
	case l.Mode == PerKeyMode:
		return "per-key pattern (set with keys set)"
	case int(l.Flags) < len(presetColours):
		return "preset " + presetColours[l.Flags]
	case l.Flags == 7:
		return fmt.Sprintf("rgb #%02x%02x%02x", l.R, l.G, l.B)
	case l.Flags == 8:
		return "rainbow"
	}
	return fmt.Sprintf("unknown flags %d", l.Flags)
}

func ParseLighting(r Packet, op byte) (Lighting, error) {
	if r[0] != op {
		return Lighting{}, fmt.Errorf("lighting: reply starts with 0x%02x, want 0x%02x", r[0], op)
	}
	return Lighting{
		Mode: r[1], WireSpeed: r[2], Brightness: r[3],
		Option: r[4] >> 4, Flags: r[4] & 0x0F,
		R: r[5], G: r[6], B: r[7],
	}, nil
}
