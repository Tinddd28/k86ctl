package device

import (
	"errors"
	"testing"
	"time"

	"github.com/Tinddd28/k86ctl/internal/hid"
	"github.com/Tinddd28/k86ctl/internal/proto"
)

type fakeTransport struct {
	sent    []proto.Packet
	replies []proto.Packet
}

func (f *fakeTransport) SetFeature(p [proto.PacketLen]byte) error {
	f.sent = append(f.sent, p)
	return nil
}

func (f *fakeTransport) GetFeature() ([proto.PacketLen]byte, error) {
	r := f.replies[0]
	f.replies = f.replies[1:]
	return r, nil
}

func (f *fakeTransport) Close() error { return nil }

func newTest(f *fakeTransport) *Device {
	d := New(f, proto.GenUnknown)
	d.sleep = func(time.Duration) {}
	return d
}

func TestIdentify(t *testing.T) {
	f := &fakeTransport{replies: []proto.Packet{{0x8F, 1, 0, 0, 0}}}
	id, err := newTest(f).Identify()
	if err != nil {
		t.Fatal(err)
	}
	if id.ID != 1 || f.sent[0][0] != 0x8F || f.sent[0][7] != 0x70 {
		t.Fatalf("id %+v, sent % x", id, f.sent[0][:8])
	}
}

func TestDetect(t *testing.T) {
	k86 := proto.Packet{0x8f, 0x90, 0x04, 0, 0, 0, 0, 0x70} // real reply
	d := newTest(&fakeTransport{replies: []proto.Packet{k86}})
	if _, b, err := d.Detect(); err != nil || b.Gen != proto.GenYC500 || d.Generation() != proto.GenYC500 {
		t.Fatalf("board %+v, err %v", b, err)
	}

	d = New(&fakeTransport{replies: []proto.Packet{k86}}, proto.GenGen2)
	d.sleep = func(time.Duration) {}
	if _, _, err := d.Detect(); err == nil {
		t.Fatal("expected conflict between -gen gen2 and registry")
	}

	d = newTest(&fakeTransport{replies: []proto.Packet{{0x8f, 0x01}}})
	if _, _, err := d.Detect(); err == nil || d.Generation() != proto.GenUnknown {
		t.Fatal("unknown id must leave generation unknown")
	}
}

func newYC500(f *fakeTransport) *Device {
	d := New(f, proto.GenYC500)
	d.sleep = func(time.Duration) {}
	return d
}

func setCyan(l proto.Lighting) proto.Lighting { l.Flags = 4; return l }

var magenta = proto.Packet{0x87, 0x01, 0x00, 0x04, 0x06, 0xb4, 0xb4, 0xb4} // real reply

func TestSetLightingWritesAndVerifies(t *testing.T) {
	cyan := proto.Packet{0x87, 0x01, 0x00, 0x04, 0x04, 0xb4, 0xb4, 0xb4}
	f := &fakeTransport{replies: []proto.Packet{magenta, {0x07}, cyan}}
	res, err := newYC500(f).SetLighting(proto.MainZone, setCyan, false)
	if err != nil || !res.Written {
		t.Fatalf("res %+v, err %v", res, err)
	}
	if len(f.sent) != 3 {
		t.Fatalf("sent %d packets, want read+write+read", len(f.sent))
	}
	w := f.sent[1]
	want := [9]byte{0x07, 0x01, 0x00, 0x04, 0x04, 0xb4, 0xb4, 0xb4}
	want[8] = proto.Checksum(want[:8])
	if [9]byte(w[:9]) != want {
		t.Fatalf("write packet % x, want % x", w[:9], want)
	}
}

func TestSetLightingUnchangedDoesNotWrite(t *testing.T) {
	f := &fakeTransport{replies: []proto.Packet{magenta}}
	res, err := newYC500(f).SetLighting(proto.MainZone, func(l proto.Lighting) proto.Lighting { return l }, false)
	if err != nil || res.Written || len(f.sent) != 1 {
		t.Fatalf("res %+v, err %v, sent %d", res, err, len(f.sent))
	}
}

func TestSetLightingDryRun(t *testing.T) {
	f := &fakeTransport{replies: []proto.Packet{magenta}}
	res, err := newYC500(f).SetLighting(proto.MainZone, setCyan, true)
	if err != nil || res.Written || len(f.sent) != 1 || res.Packet[0] != 0x07 {
		t.Fatalf("res %+v, err %v, sent %d", res, err, len(f.sent))
	}
}

func TestSetLightingReadbackMismatch(t *testing.T) {
	f := &fakeTransport{replies: []proto.Packet{magenta, {0x07}, magenta}}
	res, err := newYC500(f).SetLighting(proto.MainZone, setCyan, false)
	if err == nil || !res.Written {
		t.Fatal("expected verification error")
	}
	if len(f.sent) != 3 {
		t.Fatalf("must not retry the write, sent %d", len(f.sent))
	}
}

func TestSetLightingRefusesUnknownGeneration(t *testing.T) {
	f := &fakeTransport{}
	if _, err := newTest(f).SetLighting(proto.MainZone, setCyan, false); err == nil || len(f.sent) != 0 {
		t.Fatal("must refuse before any I/O")
	}
}

func TestSetLightingRejectsInvalid(t *testing.T) {
	f := &fakeTransport{replies: []proto.Packet{magenta}}
	_, err := newYC500(f).SetLighting(proto.MainZone, func(l proto.Lighting) proto.Lighting { l.Brightness = 9; return l }, false)
	if err == nil || len(f.sent) != 1 {
		t.Fatalf("err %v, sent %d", err, len(f.sent))
	}
}

func TestStaleReply(t *testing.T) {
	prev := proto.Packet{0x8F, 1}
	f := &fakeTransport{replies: []proto.Packet{prev, prev}}
	d := newTest(f)
	if _, err := d.Identify(); err != nil {
		t.Fatal(err)
	}
	_, _, err := d.Lighting(proto.MainZone)
	var stale *ErrStale
	if !errors.As(err, &stale) || !stale.Same || stale.Op != 0x87 {
		t.Fatalf("got %v", err)
	}
}

func TestGateBlocksBeforeIO(t *testing.T) {
	f := &fakeTransport{}
	d := newTest(f)
	p, _ := proto.Command(0x7F)
	if _, err := d.Transact(p); err == nil {
		t.Fatal("forbidden opcode passed")
	}
	if len(f.sent) != 0 {
		t.Fatal("forbidden opcode reached the transport")
	}
}

func TestSetSideLighting(t *testing.T) {
	snake := proto.Packet{0x88, 0x05, 0x03, 0x04, 0x08, 0xff, 0xff, 0xff} // real reply
	off := proto.Packet{0x88, 0x00, 0x03, 0x04, 0x08, 0xff, 0xff, 0xff}
	f := &fakeTransport{replies: []proto.Packet{snake, {0x88}, off}}
	res, err := newYC500(f).SetLighting(proto.SideZone, func(l proto.Lighting) proto.Lighting { l.Mode = 0; return l }, false)
	if err != nil || !res.Written {
		t.Fatalf("res %+v, err %v", res, err)
	}
	if f.sent[0][0] != 0x88 || f.sent[2][0] != 0x88 {
		t.Fatal("side zone must read with 0x88")
	}
	want := [9]byte{0x08, 0x00, 0x03, 0x04, 0x08, 0xff, 0xff, 0xff}
	want[8] = proto.Checksum(want[:8])
	if [9]byte(f.sent[1][:9]) != want {
		t.Fatalf("write packet % x, want % x", f.sent[1][:9], want)
	}
}

func TestSideZoneRejectsMainOnlyMode(t *testing.T) {
	snake := proto.Packet{0x88, 0x05, 0x03, 0x04, 0x08, 0xff, 0xff, 0xff}
	f := &fakeTransport{replies: []proto.Packet{snake}}
	_, err := newYC500(f).SetLighting(proto.SideZone, func(l proto.Lighting) proto.Lighting { l.Mode = 14; return l }, false)
	if err == nil || len(f.sent) != 1 {
		t.Fatalf("err %v, sent %d", err, len(f.sent))
	}
}

// The board reported wire speed 5 in static mode by itself; changing only the
// colour must still work and keep that speed.
func TestSetLightingKeepsOutOfRangeCurrentSpeed(t *testing.T) {
	static5 := proto.Packet{0x87, 0x01, 0x05, 0x04, 0x04, 0xb4, 0xb4, 0xb4} // real reply
	red5 := proto.Packet{0x87, 0x01, 0x05, 0x04, 0x00, 0xb4, 0xb4, 0xb4}
	f := &fakeTransport{replies: []proto.Packet{static5, {0x87}, red5}}
	res, err := newYC500(f).SetLighting(proto.MainZone, func(l proto.Lighting) proto.Lighting { l.Flags = 0; return l }, false)
	if err != nil || !res.Written || f.sent[1][2] != 5 {
		t.Fatalf("res %+v, err %v", res, err)
	}

	// Switching mode while the board holds 5 is allowed too: the speed is not being changed.
	wave5 := proto.Packet{0x87, 0x04, 0x05, 0x04, 0x04, 0xb4, 0xb4, 0xb4}
	f = &fakeTransport{replies: []proto.Packet{static5, {0x87}, wave5}}
	res, err = newYC500(f).SetLighting(proto.MainZone, func(l proto.Lighting) proto.Lighting { l.Mode = 4; return l }, false)
	if err != nil || !res.Written {
		t.Fatalf("res %+v, err %v", res, err)
	}
}

func TestSetLightingRejectsNewOutOfRangeSpeed(t *testing.T) {
	f := &fakeTransport{replies: []proto.Packet{magenta}} // speed 0
	_, err := newYC500(f).SetLighting(proto.MainZone, func(l proto.Lighting) proto.Lighting { l.WireSpeed = 5; return l }, false)
	if err == nil || len(f.sent) != 1 {
		t.Fatalf("err %v, sent %d", err, len(f.sent))
	}
}

func TestSyncClock(t *testing.T) {
	ts := time.Date(2026, time.November, 13, 21, 5, 9, 0, time.Local)
	// The GET after SET returns whatever was there before (stale): must not be an error.
	f := &fakeTransport{replies: []proto.Packet{{0x87, 1, 2, 3}}}
	p, err := newYC500(f).SyncClock(ts, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.sent) != 1 || f.sent[0] != p || p[0] != 0x28 || p[12] != 21 {
		t.Fatalf("sent %d packets, % x", len(f.sent), p[:15])
	}
}

func TestSyncClockDryRunAndGate(t *testing.T) {
	ts := time.Date(2026, time.November, 13, 21, 5, 9, 0, time.Local)
	f := &fakeTransport{}
	if _, err := newYC500(f).SyncClock(ts, true); err != nil || len(f.sent) != 0 {
		t.Fatalf("dry run: err %v, sent %d", err, len(f.sent))
	}
	if _, err := newTest(f).SyncClock(ts, false); err == nil || len(f.sent) != 0 {
		t.Fatal("unknown generation must be refused before I/O")
	}
}

func newK86(f *fakeTransport) *Device {
	d := newYC500(f)
	d.board = proto.KnownBoards[1168]
	d.lim = hid.NewLimiter(0)
	return d
}

func TestUploadScreen(t *testing.T) {
	f := &fakeTransport{replies: []proto.Packet{{0xA5, 0}, {0xA5, 1}}} // not ready, then ready
	data := make([]byte, 240*135*2)
	res, err := newK86(f).UploadScreen(0, data, nil)
	if err != nil || !res.Accepted || res.Tries != 2 || res.Sent != 1158 {
		t.Fatalf("res %+v, err %v", res, err)
	}
	if len(f.sent) != 2+1158 || f.sent[0][0] != 0xA5 || f.sent[2][0] != 0x25 || f.sent[len(f.sent)-1][4] != 0x85 {
		t.Fatalf("unexpected traffic: %d packets", len(f.sent))
	}
}

func TestUploadScreenNotAcceptedSendsNoPages(t *testing.T) {
	replies := make([]proto.Packet, ScreenReadyTries)
	for i := range replies {
		replies[i] = proto.Packet{0x87, 1} // stale reply from some other command
	}
	f := &fakeTransport{replies: replies}
	res, err := newK86(f).UploadScreen(0, make([]byte, 240*135*2), nil)
	if err == nil || res.Sent != 0 || len(f.sent) != ScreenReadyTries {
		t.Fatalf("res %+v, err %v, sent %d", res, err, len(f.sent))
	}
	for _, p := range f.sent {
		if p[0] != 0xA5 {
			t.Fatal("a page went out without acceptance")
		}
	}
}

func TestUploadScreenRefusals(t *testing.T) {
	f := &fakeTransport{}
	if _, err := newK86(f).UploadScreen(0, make([]byte, 10), nil); err == nil {
		t.Error("wrong frame size accepted")
	}
	if _, err := newK86(f).UploadScreen(5, make([]byte, 240*135*2), nil); err == nil {
		t.Error("slot 5 accepted")
	}
	if _, err := newTest(f).UploadScreen(0, make([]byte, 240*135*2), nil); err == nil {
		t.Error("unknown generation accepted")
	}
	if len(f.sent) != 0 {
		t.Fatal("refusals must not touch the device")
	}
}

func TestReadLayer(t *testing.T) {
	var replies []proto.Packet
	for page := 0; page < 8; page++ {
		var r proto.Packet
		r[0], r[2] = 0, byte(0x29+page) // raw page data, no opcode echo
		replies = append(replies, r)
	}
	f := &fakeTransport{replies: replies}
	l, err := newK86(f).ReadLayer(true, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.sent) != 8 {
		t.Fatalf("sent %d requests, want 8", len(f.sent))
	}
	for page, p := range f.sent {
		if p[0] != 0x90 || p[1] != 2 || p[2] != byte(page) {
			t.Fatalf("request %d: % x", page, p[:8])
		}
	}
	if l.Slot(0) != (proto.Slot{0, 0, 0x29, 0}) || l.Slot(16) != (proto.Slot{0, 0, 0x2A, 0}) {
		t.Fatalf("pages not laid out in order: %v %v", l.Slot(0), l.Slot(16))
	}
}

func TestReadLayerRefusals(t *testing.T) {
	f := &fakeTransport{}
	if _, err := newK86(f).ReadLayer(false, 3); err == nil {
		t.Error("profile 3 accepted on a 3-profile board")
	}
	if _, err := newTest(f).ReadLayer(false, 0); err == nil {
		t.Error("unknown generation accepted")
	}
	if len(f.sent) != 0 {
		t.Fatal("refusals must not touch the device")
	}
}

func TestSetKeyColors(t *testing.T) {
	f := &fakeTransport{}
	var k proto.KeyColors
	k.Set(0, 0xFF, 0, 0)
	if err := newK86(f).SetKeyColors(&k); err != nil {
		t.Fatal(err)
	}
	if len(f.sent) != 7 {
		t.Fatalf("sent %d packets, want 7 (SET only, no GET)", len(f.sent))
	}
	for i, p := range f.sent {
		if p[0] != 0x0C || p[4] != byte(i) {
			t.Fatalf("page %d: % x", i, p[:8])
		}
	}
	if f.sent[0][8] != 0xFF {
		t.Fatal("slot 0 red missing")
	}
	f = &fakeTransport{}
	if err := newTest(f).SetKeyColors(&k); err == nil || len(f.sent) != 0 {
		t.Fatal("unknown generation must be refused before I/O")
	}
}

// Mode 13 must go out the way sharkfin sends it, whatever colour was merged in.
func TestSetLightingNormalisesPerKeyMode(t *testing.T) {
	// Real reply after `light set -color #d8ade0` in mode 13.
	cur := proto.Packet{0x87, 0x0d, 0x01, 0x04, 0x07, 0xd8, 0xad, 0xe0}
	fixed := proto.Packet{0x87, 0x0d, 0x01, 0x04, 0x00, 0x00, 0xc8, 0xc8}
	f := &fakeTransport{replies: []proto.Packet{cur, {0x87}, fixed}}
	res, err := newYC500(f).SetLighting(proto.MainZone, func(l proto.Lighting) proto.Lighting { return l }, false)
	if err != nil || !res.Written {
		t.Fatalf("res %+v, err %v", res, err)
	}
	if w := f.sent[1]; w[4] != 0 || w[5] != 0 || w[6] != 200 || w[7] != 200 {
		t.Fatalf("mode 13 packet % x", w[:9])
	}
}
