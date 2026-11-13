package proto

import "fmt"

// Keymap, yc500 (sharkfin docs/PROTOCOL.md "Keymap", [HW]):
// read 0x89 [profile, page] (Fn layer 0x90), page 0..7, raw 64-byte replies
// without an opcode echo. 128 slots × 4 bytes = 512 bytes per layer.
// On the K86 slots run down the keyboard columns, six rows each
// (slot 0 Esc, 1 `, 2 Tab, 3 Caps, 4 LShift, 5 LCtrl, 6 F1, ...).

const (
	OpReadKeymap  = 0x89
	OpReadFnLayer = 0x90

	KeymapPages    = 8
	KeymapSlots    = 128
	KeymapLayerLen = KeymapSlots * 4
)

// Layer is one keymap layer as stored on the board.
type Layer [KeymapLayerLen]byte

func (l *Layer) Slot(i int) Slot { return Slot(l[i*4 : i*4+4]) }

// Slot is one 4-byte key binding.
type Slot [4]byte

func (s Slot) IsZero() bool { return s == Slot{} }

// String describes a slot per the PROTOCOL.md "Slot values" table.
func (s Slot) String() string {
	switch s[0] {
	case 0x00:
		if s.IsZero() {
			return "-"
		}
		name := hidName(s[2])
		if s[1] != 0 || s[3] != 0 {
			return fmt.Sprintf("HID %s (combo % x)", name, s[:])
		}
		return "HID " + name
	case 0x01:
		return fmt.Sprintf("mouse % x", s[1:])
	case 0x03:
		u := uint16(s[3])<<8 | uint16(s[2])
		if n, ok := consumerNames[u]; ok {
			return "consumer " + n
		}
		return fmt.Sprintf("consumer 0x%04x", u)
	case 0x09:
		return fmt.Sprintf("macro %d (mode %d)", s[2], s[1])
	case 0x0A:
		switch s[1] {
		case 1:
			return "Fn"
		case 12:
			return "power save"
		case 17:
			return "Caps LED swap"
		}
		return fmt.Sprintf("special %d", s[1])
	}
	return fmt.Sprintf("type 0x%02x % x", s[0], s[1:])
}

// KeymapReadRequest builds the request for one page of a layer.
func KeymapReadRequest(fn bool, profile, page byte) (Packet, error) {
	if page >= KeymapPages {
		return Packet{}, fmt.Errorf("keymap page %d out of range 0..%d", page, KeymapPages-1)
	}
	op := byte(OpReadKeymap)
	if fn {
		op = OpReadFnLayer
	}
	return Command(op, profile, page)
}

var consumerNames = map[uint16]string{
	0xB5: "Next", 0xB6: "Prev", 0xB7: "Stop", 0xCD: "Play/Pause",
	0xE2: "Mute", 0xE9: "Vol+", 0xEA: "Vol-",
	0x18A: "Mail", 0x192: "Calculator", 0x194: "My Computer", 0x223: "WWW Home",
}

func hidName(u byte) string {
	switch {
	case u >= 0x04 && u <= 0x1D:
		return string(rune('A' + u - 0x04))
	case u >= 0x1E && u <= 0x26:
		return string(rune('1' + u - 0x1E))
	case u == 0x27:
		return "0"
	case u >= 0x3A && u <= 0x45:
		return fmt.Sprintf("F%d", u-0x3A+1)
	case u >= 0x68 && u <= 0x73:
		return fmt.Sprintf("F%d", u-0x68+13)
	}
	if n, ok := hidNames[u]; ok {
		return n
	}
	return fmt.Sprintf("0x%02x", u)
}

var hidNames = map[byte]string{
	0x28: "Enter", 0x29: "Esc", 0x2A: "Backspace", 0x2B: "Tab", 0x2C: "Space", 0x2D: "-", 0x2E: "=",
	0x2F: "[", 0x30: "]", 0x31: `\`, 0x32: "#(non-US)", 0x33: ";", 0x34: "'", 0x35: "`", 0x36: ",",
	0x37: ".", 0x38: "/", 0x39: "Caps", 0x46: "PrtSc", 0x47: "ScrLk", 0x48: "Pause", 0x49: "Ins",
	0x4A: "Home", 0x4B: "PgUp", 0x4C: "Del", 0x4D: "End", 0x4E: "PgDn", 0x4F: "Right", 0x50: "Left",
	0x51: "Down", 0x52: "Up", 0x53: "NumLk", 0x64: `\(non-US)`, 0x65: "Menu",
	0xE0: "LCtrl", 0xE1: "LShift", 0xE2: "LAlt", 0xE3: "LWin", 0xE4: "RCtrl", 0xE5: "RShift",
	0xE6: "RAlt", 0xE7: "RWin",
}
