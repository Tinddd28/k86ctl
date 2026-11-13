package proto

import "fmt"

// Per-key colours ("USERPIC"), yc500. Source: sharkfin protocol/mod.rs
// userpic_write_packet and commands.rs write_per_key; PROTOCOL.md "by eye".
//
// SET 0x0C, 7 pages: [op, 0, len lo, len hi, page, 0, 0, ck] + 56 data bytes
// at byte 8. The blob is 128 slots × RGB in keymap (matrix) slot order.
// Lands in flash; shown in lighting mode 13. GET 0x8C does not reflect
// the write, so the host has to keep the pattern itself.

const (
	OpSetUserPic = 0x0C

	KeyColorBytes = KeymapSlots * 3
	userPicData   = 56
	KeyColorPages = (KeyColorBytes + userPicData - 1) / userPicData // 7

	// PerKeyMode is the lighting mode that shows the per-key colours.
	PerKeyMode = 13
)

// KeyColors is the per-key colour blob.
type KeyColors [KeyColorBytes]byte

func (k *KeyColors) Set(slot int, r, g, b byte) error {
	if slot < 0 || slot >= KeymapSlots {
		return fmt.Errorf("slot %d out of range 0..%d", slot, KeymapSlots-1)
	}
	k[slot*3], k[slot*3+1], k[slot*3+2] = r, g, b
	return nil
}

func (k *KeyColors) Get(slot int) (r, g, b byte) {
	return k[slot*3], k[slot*3+1], k[slot*3+2]
}

// UserPicPackets splits the blob into the seven 0x0C pages.
func UserPicPackets(k *KeyColors) ([]Packet, error) {
	pages := make([]Packet, 0, KeyColorPages)
	for page := 0; page < KeyColorPages; page++ {
		n := KeyColorBytes
		p, err := Command(OpSetUserPic, 0, byte(n), byte(n>>8), byte(page), 0, 0)
		if err != nil {
			return nil, err
		}
		start := page * userPicData
		end := min(start+userPicData, KeyColorBytes)
		copy(p[8:], k[start:end])
		pages = append(pages, p)
	}
	return pages, nil
}

// PerKeyLighting is what sharkfin sends to show the per-key pattern on yc500:
// mode 13, option (pattern slot) 0, flags 0, RGB forced to (0, 200, 200).
func PerKeyLighting(l Lighting) Lighting {
	l.Mode, l.Option, l.Flags = PerKeyMode, 0, 0
	l.R, l.G, l.B = 0, 200, 200
	return l
}
