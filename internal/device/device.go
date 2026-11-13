// Package device is the high-level API over the K86 configuration channel.
package device

import (
	"bytes"
	"fmt"
	"time"

	"keyboard-soft/internal/hid"
	"keyboard-soft/internal/proto"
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
	d.gen = b.Gen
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
