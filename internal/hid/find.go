package hid

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	VendorID      = 0x3151
	ProductID     = 0x4015
	BootloaderPID = 0x4016

	ConfigUsagePage = 0xFFFF
	ConfigUsage     = 0x0002
	ConfigReportLen = 64
)

// SysfsRoot is the sysfs mount point; overridable in tests.
var SysfsRoot = "/sys"

// Node describes one /dev/hidrawN node as seen in sysfs.
type Node struct {
	Name        string // hidrawN
	DevPath     string // /dev/hidrawN
	VendorID    uint16
	ProductID   uint16
	HIDName     string
	Phys        string // e.g. usb-0000:05:00.4-2/input2
	Collections []Collection
}

// Interface returns the USB interface number taken from Phys ("…/inputN"), or -1.
func (n Node) Interface() int {
	i := strings.LastIndex(n.Phys, "/input")
	if i < 0 {
		return -1
	}
	v, err := strconv.Atoi(n.Phys[i+len("/input"):])
	if err != nil {
		return -1
	}
	return v
}

// IsConfig reports whether the node exposes the 64-byte vendor feature report
// (usage page 0xFFFF, usage 2, no report ID) used for configuration.
func (n Node) IsConfig() bool {
	for _, c := range n.Collections {
		if c.UsagePage == ConfigUsagePage && c.Usage == ConfigUsage && c.Feature[0] == ConfigReportLen {
			return true
		}
	}
	return false
}

// List returns all hidraw nodes whose vendor ID is VendorID, sorted by name.
func List() ([]Node, error) {
	dir := filepath.Join(SysfsRoot, "class", "hidraw")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var nodes []Node
	for _, e := range entries {
		n, err := readNode(filepath.Join(dir, e.Name()), e.Name())
		if err != nil {
			continue // device may have gone away, or is not HID-over-USB
		}
		if n.VendorID == VendorID {
			nodes = append(nodes, n)
		}
	}
	sort.Slice(nodes, func(i, j int) bool { return nodeNum(nodes[i].Name) < nodeNum(nodes[j].Name) })
	return nodes, nil
}

// FindConfig locates the configuration node of a K86 in application mode.
// A device in bootloader mode is reported as an error and never returned.
func FindConfig() (Node, error) {
	nodes, err := List()
	if err != nil {
		return Node{}, err
	}
	var found []Node
	for _, n := range nodes {
		if n.ProductID == BootloaderPID {
			return Node{}, fmt.Errorf("%s: keyboard is in bootloader mode (PID %04x), refusing to touch it", n.Name, n.ProductID)
		}
		if n.ProductID == ProductID && n.IsConfig() {
			found = append(found, n)
		}
	}
	switch len(found) {
	case 0:
		return Node{}, fmt.Errorf("no %04x:%04x configuration interface found", VendorID, ProductID)
	case 1:
		return found[0], nil
	default:
		return Node{}, fmt.Errorf("found %d keyboards, pass the device explicitly", len(found))
	}
}

func readNode(sysPath, name string) (Node, error) {
	n := Node{Name: name, DevPath: "/dev/" + name}
	ue, err := os.ReadFile(filepath.Join(sysPath, "device", "uevent"))
	if err != nil {
		return n, err
	}
	sc := bufio.NewScanner(bytes.NewReader(ue))
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), "=")
		if !ok {
			continue
		}
		switch k {
		case "HID_ID": // bus:vendor:product, hex, e.g. 0003:00003151:00004015
			parts := strings.Split(v, ":")
			if len(parts) != 3 {
				return n, fmt.Errorf("bad HID_ID %q", v)
			}
			vid, err1 := strconv.ParseUint(parts[1], 16, 32)
			pid, err2 := strconv.ParseUint(parts[2], 16, 32)
			if err1 != nil || err2 != nil {
				return n, fmt.Errorf("bad HID_ID %q", v)
			}
			n.VendorID, n.ProductID = uint16(vid), uint16(pid)
		case "HID_NAME":
			n.HIDName = v
		case "HID_PHYS":
			n.Phys = v
		}
	}
	rd, err := os.ReadFile(filepath.Join(sysPath, "device", "report_descriptor"))
	if err != nil {
		return n, err
	}
	if n.Collections, err = ParseDescriptor(rd); err != nil {
		return n, fmt.Errorf("%s: %w", name, err)
	}
	return n, nil
}

func nodeNum(name string) int {
	v, _ := strconv.Atoi(strings.TrimPrefix(name, "hidraw"))
	return v
}
