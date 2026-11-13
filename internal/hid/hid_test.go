package hid

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Report descriptors captured from a real K86 (3151:4015, bcdDevice 1.14) on 2026-11-13.
const (
	descIf0 = "05010906a1010508150025011901290575019505910295039101050719e029e775019508810295088101150026ff0019002aff00750895068100c0"
	descIf1 = "050c0901a101850319002a3c031500263c03950175108100c005010980a101850205011981298315002501950375018102950175058101c005010906a101850105071500250119002977957875018102c005010902a10185060901a1000509150025011901290575019505810295038101050116018026ff7f093009317510950281061581257f0938750895018106050c0a380295018106c0c006ffff0901a10185050901150026ff00750895038102c0"
	descIf2 = "06ffff0902a10109021580257f95407508b102c0"
)

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseDescriptorConfig(t *testing.T) {
	cols, err := ParseDescriptor(mustHex(t, descIf2))
	if err != nil {
		t.Fatal(err)
	}
	if len(cols) != 1 {
		t.Fatalf("got %d collections, want 1", len(cols))
	}
	c := cols[0]
	if c.UsagePage != 0xFFFF || c.Usage != 2 || c.Feature[0] != 64 || c.Input != nil || c.Output != nil {
		t.Fatalf("unexpected collection %+v", c)
	}
}

func TestParseDescriptorIf1(t *testing.T) {
	cols, err := ParseDescriptor(mustHex(t, descIf1))
	if err != nil {
		t.Fatal(err)
	}
	type want struct {
		page, usage uint16
		id          uint8
		inBytes     int
	}
	wants := []want{
		{0x000C, 0x01, 3, 2},  // consumer
		{0x0001, 0x80, 2, 1},  // system control
		{0x0001, 0x06, 1, 15}, // NKRO keyboard bitmap
		{0x0001, 0x02, 6, 7},  // mouse
		{0xFFFF, 0x01, 5, 3},  // vendor notifications
	}
	if len(cols) != len(wants) {
		t.Fatalf("got %d collections, want %d: %+v", len(cols), len(wants), cols)
	}
	for i, w := range wants {
		c := cols[i]
		if c.UsagePage != w.page || c.Usage != w.usage || c.Input[w.id] != w.inBytes {
			t.Errorf("collection %d = %04x:%04x in=%v, want %04x:%04x in[%d]=%d",
				i, c.UsagePage, c.Usage, c.Input, w.page, w.usage, w.id, w.inBytes)
		}
		if c.Feature != nil {
			t.Errorf("collection %d has unexpected feature reports %v", i, c.Feature)
		}
	}
}

func TestParseDescriptorBootKeyboard(t *testing.T) {
	cols, err := ParseDescriptor(mustHex(t, descIf0))
	if err != nil {
		t.Fatal(err)
	}
	if len(cols) != 1 || cols[0].UsagePage != 1 || cols[0].Usage != 6 || cols[0].Input[0] != 8 || cols[0].Output[0] != 1 {
		t.Fatalf("unexpected %+v", cols)
	}
}

func TestParseDescriptorMalformed(t *testing.T) {
	for _, s := range []string{"06ff", "a101", "c0"} {
		if _, err := ParseDescriptor(mustHex(t, s)); err == nil {
			t.Errorf("%s: expected error", s)
		}
	}
}

func writeNode(t *testing.T, root, name, uevent, desc string) {
	t.Helper()
	dir := filepath.Join(root, "class", "hidraw", name, "device")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "uevent"), []byte(uevent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "report_descriptor"), mustHex(t, desc), 0o644); err != nil {
		t.Fatal(err)
	}
}

func uevent(pid string, iface int) string {
	return "DRIVER=hid-generic\nHID_ID=0003:00003151:0000" + pid + "\nHID_NAME=ROYUAN Gaming Keyboard\n" +
		"HID_PHYS=usb-0000:05:00.4-2/input" + string(rune('0'+iface)) + "\n"
}

func withSysfs(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	old := SysfsRoot
	SysfsRoot = root
	t.Cleanup(func() { SysfsRoot = old })
	return root
}

func TestFindConfig(t *testing.T) {
	root := withSysfs(t)
	writeNode(t, root, "hidraw1", uevent("4015", 0), descIf0)
	writeNode(t, root, "hidraw4", uevent("4015", 1), descIf1)
	writeNode(t, root, "hidraw5", uevent("4015", 2), descIf2)
	writeNode(t, root, "hidraw0", "HID_ID=0003:0000046D:0000C52B\nHID_PHYS=x/input0\n", descIf2) // another vendor

	n, err := FindConfig()
	if err != nil {
		t.Fatal(err)
	}
	if n.DevPath != "/dev/hidraw5" || n.Interface() != 2 {
		t.Fatalf("got %+v", n)
	}
	nodes, err := List()
	if err != nil || len(nodes) != 3 || nodes[0].Name != "hidraw1" {
		t.Fatalf("List = %v, %v", nodes, err)
	}
}

func TestFindConfigRefusesBootloader(t *testing.T) {
	root := withSysfs(t)
	writeNode(t, root, "hidraw5", uevent("4016", 0), descIf2)
	if _, err := FindConfig(); err == nil {
		t.Fatal("expected error for bootloader PID")
	}
}

func TestFindConfigNone(t *testing.T) {
	root := withSysfs(t)
	writeNode(t, root, "hidraw4", uevent("4015", 1), descIf1)
	if _, err := FindConfig(); err == nil {
		t.Fatal("expected error")
	}
}

func TestIoctlNumbers(t *testing.T) {
	// Values from <linux/hidraw.h> for len = 65 on x86_64.
	if got := hidiocsfeature(65); got != 0xC0414806 {
		t.Errorf("HIDIOCSFEATURE(65) = %#x", got)
	}
	if got := hidiocgfeature(65); got != 0xC0414807 {
		t.Errorf("HIDIOCGFEATURE(65) = %#x", got)
	}
}

func TestLimiter(t *testing.T) {
	now := time.Unix(0, 0)
	var slept []time.Duration
	l := NewLimiter(12 * time.Millisecond)
	l.now = func() time.Time { return now }
	l.sleep = func(d time.Duration) { slept = append(slept, d); now = now.Add(d) }

	nop := func() error { return nil }
	l.Do(nop) // first call never waits
	now = now.Add(5 * time.Millisecond)
	l.Do(nop) // must wait the remaining 7 ms
	now = now.Add(20 * time.Millisecond)
	l.Do(nop) // interval already passed

	if len(slept) != 1 || slept[0] != 7*time.Millisecond {
		t.Fatalf("slept %v, want [7ms]", slept)
	}
}
