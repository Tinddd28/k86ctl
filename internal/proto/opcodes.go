package proto

import "fmt"

// Opcodes that mean the same thing on yc500 and gen2.
const (
	OpGetRevision  = 0x80
	OpGetLighting  = 0x87
	OpGetSideLight = 0x88
	OpIdentify     = 0x8F

	OpSetLighting  = 0x07 // LEDPARAM, checksum in byte 8; verified on K86
	OpSetSideLight = 0x08 // SLEDPARAM, same layout and checksum
	OpSetClock     = 0x28 // screen clock; write-only, stored in RAM, both families per PROTOCOL.md
)

// yc500Reads are generation-specific read opcodes allowed on yc500.
var yc500Reads = map[byte]bool{
	OpReadKeymap:  true,
	OpReadFnLayer: true,
}

// yc500Writes are write opcodes implemented and allowed on yc500.
var yc500Writes = map[byte]bool{
	OpSetLighting:  true,
	OpSetSideLight: true,
	OpSetClock:     true,
	// Screen upload: writes the display flash. Rate-limited and gated in device.UploadScreen.
	OpScreenAnnounce: true,
	OpScreenPage:     true,
	// Per-key colours: flash, 7 pages; paced in device.SetKeyColors.
	OpSetUserPic: true,
}

// Generation is the firmware command set. It cannot be derived from the USB PID.
type Generation int

const (
	GenUnknown Generation = iota
	GenYC500
	GenGen2
)

func (g Generation) String() string {
	switch g {
	case GenYC500:
		return "yc500"
	case GenGen2:
		return "gen2"
	default:
		return "unknown"
	}
}

// Board is an entry of the device-id registry.
type Board struct {
	Name     string
	Gen      Generation
	Screen   *Screen // nil: no screen, or the upload path is not supported
	Profiles int     // onboard profiles (keymap layers per kind)
}

// KnownBoards maps the id from the 0x8F reply to a board. Source: sharkfin docs/BOARDS.md.
var KnownBoards = map[uint32]Board{
	// Verified on hardware 2026-11-13. Screen from sharkfin data/devices.json:
	// w 240, h 135, mode 16, layers 5.
	1168: {"Attack Shark K86 (3151:4015, yc3121)", GenYC500, &Screen{W: 240, H: 135, Slots: 5}, 3},
	2730: {"Attack Shark K86 (3151:5002, yc3123)", GenGen2, nil, 3},
	4094: {"Attack Shark K86 (3151:5056, ry6602)", GenGen2, nil, 3},
}

func ParseGeneration(s string) (Generation, error) {
	switch s {
	case "", "unknown":
		return GenUnknown, nil
	case "yc500":
		return GenYC500, nil
	case "gen2":
		return GenGen2, nil
	}
	return GenUnknown, fmt.Errorf("unknown generation %q (want yc500 or gen2)", s)
}

// forbidden opcodes erase flash, enter a bootloader, calibrate or factory-reset.
// They are never sent by this tool.
var forbidden = map[byte]string{
	0x7F: "enter bootloader / erase",
	0xAC: "erase flash",
	0x30: "display chip bootloader",
	0x2C: "erase display (yc500)",
	0x1C: "calibration",
	0x1E: "calibration",
	0x01: "factory reset",
	0x02: "factory reset",
}

// readOnlyShared are opcodes that are safe to send before the generation is known.
var readOnlyShared = map[byte]bool{
	OpIdentify:     true,
	OpGetRevision:  true,
	OpGetLighting:  true,
	OpGetSideLight: true,
}

// CheckAllowed is the single gate every outgoing packet passes through.
// Forbidden opcodes are always rejected; with an unknown generation only
// shared read-only opcodes are allowed, because opcodes collide between
// generations (0x09 writes the keymap on yc500 and options on gen2).
func CheckAllowed(op byte, gen Generation) error {
	if why, ok := forbidden[op]; ok {
		return fmt.Errorf("opcode 0x%02x (%s) is forbidden", op, why)
	}
	if gen == GenUnknown && !readOnlyShared[op] {
		return fmt.Errorf("opcode 0x%02x needs a known firmware generation", op)
	}
	if gen == GenYC500 && (yc500Writes[op] || yc500Reads[op]) {
		return nil
	}
	if gen != GenUnknown && !readOnlyShared[op] {
		// Generation-specific tables are not implemented yet; refuse until they are.
		return fmt.Errorf("opcode 0x%02x is not implemented for %s", op, gen)
	}
	return nil
}
