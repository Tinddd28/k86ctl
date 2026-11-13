package proto

import "fmt"

// Screen upload, mode 16 (RGB565). Source: sharkfin app/src-tauri
// (protocol/mod.rs screen_*_packet, commands.rs write_screen_image) and
// docs/PROTOCOL.md "Displays"; evidenced on yc500 firmware (RT100).
//
// Announce 0xA5: [op, slot, frames, delay, len lo, len hi, 0, ck]
//   + bbox low bytes at 8..11 (left, top, right, bottom), high bytes at 12..15,
//   len bytes 2..3 at 16..17, layer at 18. The board answers reply[1] == 1
//   when it is ready for the pages.
// Page 0x25: [op, slot, frames, delay, page lo, page hi, chunk len, ck]
//   + up to 56 data bytes at 8. Sent without reading a reply.
// yc500 reads the length as u16 and the bbox from its low bytes only.

const (
	OpScreenAnnounce = 0xA5
	OpScreenPage     = 0x25

	ScreenPageData = 56
	// MaxScreenFrame is the largest frame yc500 firmware can count (u16 length).
	MaxScreenFrame = 0xFFFF
	// MaxScreenDim is the largest side the yc500 bbox (low bytes) can address.
	MaxScreenDim = 255
)

// Screen describes a board's display.
type Screen struct {
	W, H  int
	Slots int // picture slots ("layers" in the vendor record)
}

func (s Screen) FrameLen() int { return s.W * s.H * 2 }

func (s Screen) Validate() error {
	if s.W <= 0 || s.H <= 0 || s.W > MaxScreenDim || s.H > MaxScreenDim {
		return fmt.Errorf("screen %dx%d cannot be addressed on yc500", s.W, s.H)
	}
	if s.FrameLen() > MaxScreenFrame {
		return fmt.Errorf("screen frame of %d bytes exceeds the yc500 u16 length", s.FrameLen())
	}
	return nil
}

// ScreenAnnounce builds the 0xA5 packet for one still frame in slot.
func ScreenAnnounce(s Screen, slot byte, frameLen int) (Packet, error) {
	if err := s.Validate(); err != nil {
		return Packet{}, err
	}
	if int(slot) >= s.Slots {
		return Packet{}, fmt.Errorf("slot %d out of range 0..%d", slot, s.Slots-1)
	}
	if frameLen <= 0 || frameLen > MaxScreenFrame {
		return Packet{}, fmt.Errorf("frame length %d out of range", frameLen)
	}
	p, err := Command(OpScreenAnnounce, slot, 1, 0, byte(frameLen), byte(frameLen>>8), 0)
	if err != nil {
		return p, err
	}
	// bbox (0, 0, W, H): low bytes then high bytes; past the checksum.
	p[10], p[11] = byte(s.W), byte(s.H)
	p[14], p[15] = byte(s.W>>8), byte(s.H>>8)
	// length bytes 2..3 (zero for u16 lengths) at 16..17, layer 0 at 18.
	return p, nil
}

// ScreenPages splits frame data into 0x25 packets for slot.
func ScreenPages(slot byte, data []byte) ([]Packet, error) {
	if len(data) == 0 || len(data) > MaxScreenFrame {
		return nil, fmt.Errorf("frame length %d out of range", len(data))
	}
	n := (len(data) + ScreenPageData - 1) / ScreenPageData
	pages := make([]Packet, 0, n)
	for i := 0; i < n; i++ {
		chunk := data[i*ScreenPageData : min((i+1)*ScreenPageData, len(data))]
		p, err := Command(OpScreenPage, slot, 1, 0, byte(i), byte(i>>8), byte(len(chunk)))
		if err != nil {
			return nil, err
		}
		copy(p[8:], chunk)
		pages = append(pages, p)
	}
	return pages, nil
}
