// Package device is the high-level API over the K86 configuration channel.
package device

import (
	"bytes"
	"fmt"
	"time"

	"github.com/Tinddd28/k86ctl/internal/hid"
	"github.com/Tinddd28/k86ctl/internal/proto"
)

const (
	// MinRequestInterval is the verified minimum spacing between reports.
	MinRequestInterval = 12 * time.Millisecond
	// ReplyDelay is the pause between SET and GET of one request.
	ReplyDelay = 15 * time.Millisecond
)

// Transport is what Device needs from a hidraw node; *hid.Dev implements it.
type Transport interface {
	SetFeature([proto.PacketLen]byte) error
	GetFeature() ([proto.PacketLen]byte, error)
	Close() error
}

type Device struct {
	t         Transport
	lim       *hid.Limiter
	gen       proto.Generation
	board     proto.Board
	lastReply proto.Packet
	haveLast  bool
	sleep     func(time.Duration)
}

// Open opens the given hidraw path, or auto-detects the configuration node if path is empty.
func Open(path string, gen proto.Generation) (*Device, error) {
	if path == "" {
		n, err := hid.FindConfig()
		if err != nil {
			return nil, err
		}
		path = n.DevPath
	}
	d, err := hid.Open(path)
	if err != nil {
		return nil, err
	}
	return New(d, gen), nil
}

func New(t Transport, gen proto.Generation) *Device {
	return &Device{t: t, lim: hid.NewLimiter(MinRequestInterval), gen: gen, sleep: time.Sleep}
}

func (d *Device) Close() error { return d.t.Close() }

// ErrStale means the reply does not echo the opcode: the firmware likely
// did not understand the command and returned its previous reply.
type ErrStale struct {
	Op    byte
	Reply proto.Packet
	Same  bool // identical to the previous reply
}

func (e *ErrStale) Error() string {
	s := fmt.Sprintf("opcode 0x%02x: reply echoes 0x%02x", e.Op, e.Reply[0])
	if e.Same {
		s += " (same as previous reply; command likely unsupported)"
	}
	return s
}

// Transact sends one command and reads the reply. It enforces the opcode gate
// and rate limit and checks that the reply echoes the opcode.
func (d *Device) Transact(p proto.Packet) (proto.Packet, error) {
	if err := proto.CheckAllowed(p[0], d.gen); err != nil {
		return proto.Packet{}, err
	}
	var reply proto.Packet
	err := d.lim.Do(func() error {
		if err := d.t.SetFeature(p); err != nil {
			return err
		}
		d.sleep(ReplyDelay)
		var err error
		reply, err = d.t.GetFeature()
		return err
	})
	if err != nil {
		return reply, err
	}
	same := d.haveLast && bytes.Equal(reply[:], d.lastReply[:])
	d.lastReply, d.haveLast = reply, true
	if reply[0] != p[0] {
		return reply, &ErrStale{Op: p[0], Reply: reply, Same: same}
	}
	return reply, nil
}

// write sends a SET that has no acknowledgement: the GET that follows returns
// the previous reply on K86 (verified for 0x07/0x08), so it is returned for
// display only and not checked. sent reports whether the SET reached the device.
func (d *Device) write(p proto.Packet) (reply proto.Packet, sent bool, err error) {
	if err := proto.CheckAllowed(p[0], d.gen); err != nil {
		return reply, false, err
	}
	err = d.lim.Do(func() error {
		if err := d.t.SetFeature(p); err != nil {
			return err
		}
		sent = true
		d.sleep(ReplyDelay)
		var err error
		reply, err = d.t.GetFeature()
		return err
	})
	if err == nil {
		d.lastReply, d.haveLast = reply, true
	}
	return reply, sent, err
}

// send is a SET with no GET at all (screen pages). Gate and rate limit apply.
func (d *Device) send(p proto.Packet) error {
	if err := proto.CheckAllowed(p[0], d.gen); err != nil {
		return err
	}
	return d.lim.Do(func() error { return d.t.SetFeature(p) })
}

const (
	// ScreenReadyTries/Gap: how the vendor polls the announce (sharkfin commands.rs).
	ScreenReadyTries = 10
	ScreenReadyGap   = 100 * time.Millisecond
	// ScreenSettle is the pause after the last page (flash settle).
	ScreenSettle = 2 * time.Second
)

// ScreenResult reports what UploadScreen did.
type ScreenResult struct {
	Announce      proto.Packet
	AnnounceReply proto.Packet
	Tries         int
	Accepted      bool
	Pages, Sent   int
}

// UploadScreen writes one still frame (already encoded, column-major RGB565)
// into a picture slot. It announces the frame, polls until the board answers
// reply[1] == 1, sends every page once and waits for the flash to settle.
// If the board never accepts, no page is sent. There is no read-back.
func (d *Device) UploadScreen(slot byte, data []byte, progress func(sent, total int)) (ScreenResult, error) {
	var res ScreenResult
	if d.gen != proto.GenYC500 {
		return res, fmt.Errorf("screen upload is implemented only for yc500 (generation: %s)", d.gen)
	}
	s := d.board.Screen
	if s == nil {
		return res, fmt.Errorf("board %q has no supported screen; run identify first", d.board.Name)
	}
	if len(data) != s.FrameLen() {
		return res, fmt.Errorf("frame is %d bytes, the %dx%d screen needs %d", len(data), s.W, s.H, s.FrameLen())
	}
	ann, err := proto.ScreenAnnounce(*s, slot, len(data))
	if err != nil {
		return res, err
	}
	pages, err := proto.ScreenPages(slot, data)
	if err != nil {
		return res, err
	}
	res.Announce, res.Pages = ann, len(pages)

	for res.Tries < ScreenReadyTries {
		if res.Tries > 0 {
			d.sleep(ScreenReadyGap)
		}
		res.Tries++
		reply, _, err := d.write(ann)
		if err != nil {
			return res, fmt.Errorf("screen announce: %w", err)
		}
		res.AnnounceReply = reply
		if reply[0] == proto.OpScreenAnnounce && reply[1] == 1 {
			res.Accepted = true
			break
		}
	}
	if !res.Accepted {
		return res, fmt.Errorf("the display did not accept the frame after %d tries; no pages sent", res.Tries)
	}
	for i, p := range pages {
		if err := d.send(p); err != nil {
			return res, fmt.Errorf("screen page %d/%d: %w", i, len(pages), err)
		}
		res.Sent++
		if progress != nil {
			progress(res.Sent, len(pages))
		}
	}
	d.sleep(ScreenSettle)
	return res, nil
}

// readRaw sends a request whose reply is a raw data page (no opcode echo).
func (d *Device) readRaw(p proto.Packet) (proto.Packet, error) {
	if err := proto.CheckAllowed(p[0], d.gen); err != nil {
		return proto.Packet{}, err
	}
	var reply proto.Packet
	err := d.lim.Do(func() error {
		if err := d.t.SetFeature(p); err != nil {
			return err
		}
		d.sleep(ReplyDelay)
		var err error
		reply, err = d.t.GetFeature()
		return err
	})
	if err == nil {
		d.lastReply, d.haveLast = reply, true
	}
	return reply, err
}

// ReadLayer reads a whole keymap layer (base or Fn) of a profile. Read-only.
func (d *Device) ReadLayer(fn bool, profile int) (proto.Layer, error) {
	var l proto.Layer
	if d.gen != proto.GenYC500 {
		return l, fmt.Errorf("keymap read is implemented only for yc500 (generation: %s)", d.gen)
	}
	if profile < 0 || profile >= d.board.Profiles {
		return l, fmt.Errorf("profile %d out of range 0..%d", profile, d.board.Profiles-1)
	}
	for page := 0; page < proto.KeymapPages; page++ {
		req, err := proto.KeymapReadRequest(fn, byte(profile), byte(page))
		if err != nil {
			return l, err
		}
		r, err := d.readRaw(req)
		if err != nil {
			return l, fmt.Errorf("keymap page %d: %w", page, err)
		}
		copy(l[page*64:], r[:])
	}
	return l, nil
}

const (
	// FlashPageGap/FlashSettle: pacing for flash uploads (sharkfin; an X86
	// stalled at faster rates and recovered only after USB re-enumeration).
	FlashPageGap = 100 * time.Millisecond
	FlashSettle  = 2 * time.Second
	// FlashCooldown is the minimum time between two flash uploads.
	FlashCooldown = 10 * time.Second
)

// SetKeyColors writes the per-key colour blob (7 pages to flash). The
// caller is responsible for FlashCooldown between calls across processes.
// There is no read-back: GET 0x8C does not reflect the write.
func (d *Device) SetKeyColors(k *proto.KeyColors) error {
	if d.gen != proto.GenYC500 {
		return fmt.Errorf("per-key colours are implemented only for yc500 (generation: %s)", d.gen)
	}
	pages, err := proto.UserPicPackets(k)
	if err != nil {
		return err
	}
	for i, p := range pages {
		if i > 0 {
			d.sleep(FlashPageGap)
		}
		if err := d.send(p); err != nil {
			return fmt.Errorf("per-key page %d: %w", i, err)
		}
	}
	d.sleep(FlashSettle)
	return nil
}

// SyncClock sets the screen clock to t. There is no read command, so it
// cannot be verified by the host: check the screen. Only on yc500 for now.
func (d *Device) SyncClock(t time.Time, dryRun bool) (proto.Packet, error) {
	if d.gen != proto.GenYC500 {
		return proto.Packet{}, fmt.Errorf("time sync is implemented only for yc500 (generation: %s)", d.gen)
	}
	p, err := proto.ClockCommand(t)
	if err != nil || dryRun {
		return p, err
	}
	if _, _, err := d.write(p); err != nil {
		return p, fmt.Errorf("write clock: %w", err)
	}
	return p, nil
}

func (d *Device) simple(op byte) (proto.Packet, error) {
	p, err := proto.Command(op)
	if err != nil {
		return proto.Packet{}, err
	}
	return d.Transact(p)
}

func (d *Device) Identify() (proto.Identify, error) {
	r, err := d.simple(proto.OpIdentify)
	if err != nil {
		return proto.Identify{Raw: r}, err
	}
	return proto.ParseIdentify(r)
}

func (d *Device) Generation() proto.Generation { return d.gen }

// Detect runs identify and resolves the firmware generation from the board registry.
// An explicitly given generation must agree with the registry.
func (d *Device) Detect() (proto.Identify, proto.Board, error) {
	id, err := d.Identify()
	if err != nil {
		return id, proto.Board{}, err
	}
	b, ok := proto.KnownBoards[id.ID]
	switch {
	case !ok:
		return id, b, fmt.Errorf("unknown device id %d (0x%x); pass -gen explicitly only if you are sure", id.ID, id.ID)
	case d.gen != proto.GenUnknown && d.gen != b.Gen:
		return id, b, fmt.Errorf("device id %d is %s, but %s was requested", id.ID, b.Gen, d.gen)
	}
	d.gen, d.board = b.Gen, b
	return id, b, nil
}

// Revision returns the raw 0x80 reply; decode it with proto.ParseRevisionYC500 on yc500.
func (d *Device) Revision() (proto.Packet, error) { return d.simple(proto.OpGetRevision) }

// Lighting reads the current state of a lighting zone.
func (d *Device) Lighting(z proto.Zone) (proto.Lighting, proto.Packet, error) {
	r, err := d.simple(z.GetOp)
	if err != nil {
		return proto.Lighting{}, r, err
	}
	l, err := proto.ParseLighting(r, z.GetOp)
	return l, r, err
}

// LightingResult reports what SetLighting did.
type LightingResult struct {
	Before, Want, After proto.Lighting
	Packet              proto.Packet
	Written             bool
	WriteReply          proto.Packet
}

// SetLighting writes a lighting zone once, if it differs from the current state,
// then reads it back. It never retries: the write may go to flash.
// change receives the current state and returns the desired one.
// With dryRun the packet is built but not sent.
func (d *Device) SetLighting(z proto.Zone, change func(proto.Lighting) proto.Lighting, dryRun bool) (LightingResult, error) {
	var res LightingResult
	if d.gen != proto.GenYC500 {
		return res, fmt.Errorf("light set is implemented only for yc500 (generation: %s)", d.gen)
	}
	cur, _, err := d.Lighting(z)
	if err != nil {
		return res, fmt.Errorf("read current %s lighting: %w", z.Name, err)
	}
	res.Before = cur
	res.Want = change(cur)
	if z.SetOp == proto.OpSetLighting && res.Want.Mode == proto.PerKeyMode {
		// Mode 13 takes its colours from the per-key blob; send the fields the
		// way sharkfin does (verified to show the pattern on the K86).
		res.Want = proto.PerKeyLighting(res.Want)
	}
	// A speed the board already holds is kept as is, even if out of the writable
	// range (K86 reports wire speed 5 in static mode on its own); only a new value is checked.
	check := res.Want
	if check.WireSpeed == cur.WireSpeed {
		check.WireSpeed = 0
	}
	if err := check.Validate(z); err != nil {
		return res, err
	}
	res.Packet = proto.LEDCommand(z.SetOp, res.Want.Payload())
	if res.Want == cur || dryRun {
		res.After = cur
		return res, nil
	}
	res.WriteReply, res.Written, err = d.write(res.Packet)
	if err != nil {
		return res, fmt.Errorf("write %s lighting: %w", z.Name, err)
	}
	res.After, _, err = d.Lighting(z)
	if err != nil {
		return res, fmt.Errorf("read back %s lighting: %w", z.Name, err)
	}
	if !lightingMatches(res.Want, res.After) {
		return res, fmt.Errorf("%s readback differs from what was written", z.Name)
	}
	return res, nil
}

// lightingMatches compares fields that the board is expected to keep.
// RGB is compared only for custom colours: with a preset it does not define the colour.
func lightingMatches(want, got proto.Lighting) bool {
	if want.Flags != proto.FlagsCustomRGB {
		want.R, want.G, want.B = got.R, got.G, got.B
	}
	return want == got
}
