package hid

import "fmt"

// Collection is a top-level (application) collection of a HID report descriptor
// together with the sizes of the reports declared inside it.
type Collection struct {
	UsagePage uint16
	Usage     uint16
	// Report sizes in bytes, keyed by report ID (0 = no report ID).
	Input   map[uint8]int
	Output  map[uint8]int
	Feature map[uint8]int
}

type globalState struct {
	usagePage   uint16
	reportSize  uint32
	reportCount uint32
	reportID    uint8
}

// ParseDescriptor extracts top-level collections from a raw HID report descriptor.
// It understands only what is needed to identify the configuration interface.
func ParseDescriptor(d []byte) ([]Collection, error) {
	var (
		cols   []Collection
		cur    *Collection
		depth  int
		g      globalState
		stack  []globalState
		usages []uint32 // local usages since the last main item
	)
	bits := map[string]map[uint8]int{}

	for i := 0; i < len(d); {
		prefix := d[i]
		if prefix == 0xFE { // long item: 0xFE, size, tag, data...
			if i+1 >= len(d) {
				return nil, fmt.Errorf("truncated long item at %d", i)
			}
			i += 3 + int(d[i+1])
			continue
		}
		size := int(prefix & 3)
		if size == 3 {
			size = 4
		}
		if i+1+size > len(d) {
			return nil, fmt.Errorf("truncated item 0x%02x at %d", prefix, i)
		}
		var val uint32
		for k := 0; k < size; k++ {
			val |= uint32(d[i+1+k]) << (8 * k)
		}
		typ, tag := (prefix>>2)&3, prefix>>4
		i += 1 + size

		switch typ {
		case 0: // main
			switch tag {
			case 0x8, 0x9, 0xB: // input, output, feature
				if cur != nil {
					kind := map[byte]string{0x8: "in", 0x9: "out", 0xB: "feat"}[tag]
					if bits[kind] == nil {
						bits[kind] = map[uint8]int{}
					}
					bits[kind][g.reportID] += int(g.reportSize * g.reportCount)
				}
			case 0xA: // collection
				if depth == 0 {
					cols = append(cols, Collection{UsagePage: g.usagePage})
					cur = &cols[len(cols)-1]
					bits = map[string]map[uint8]int{}
					if len(usages) > 0 {
						u := usages[0]
						if u > 0xFFFF { // extended usage carries its own page
							cur.UsagePage = uint16(u >> 16)
						}
						cur.Usage = uint16(u)
					}
				}
				depth++
			case 0xC: // end collection
				depth--
				if depth < 0 {
					return nil, fmt.Errorf("unbalanced end collection at %d", i-1-size)
				}
				if depth == 0 && cur != nil {
					cur.Input = toBytes(bits["in"])
					cur.Output = toBytes(bits["out"])
					cur.Feature = toBytes(bits["feat"])
					cur = nil
				}
			}
			usages = usages[:0]
		case 1: // global
			switch tag {
			case 0x0:
				g.usagePage = uint16(val)
			case 0x7:
				g.reportSize = val
			case 0x8:
				g.reportID = uint8(val)
			case 0x9:
				g.reportCount = val
			case 0xA:
				stack = append(stack, g)
			case 0xB:
				if len(stack) == 0 {
					return nil, fmt.Errorf("pop without push at %d", i-1-size)
				}
				g, stack = stack[len(stack)-1], stack[:len(stack)-1]
			}
		case 2: // local
			if tag == 0x0 {
				if size == 4 {
					usages = append(usages, val)
				} else {
					usages = append(usages, val&0xFFFF)
				}
			}
		}
	}
	if depth != 0 {
		return nil, fmt.Errorf("unterminated collection")
	}
	return cols, nil
}

func toBytes(m map[uint8]int) map[uint8]int {
	if len(m) == 0 {
		return nil
	}
	out := make(map[uint8]int, len(m))
	for id, b := range m {
		out[id] = (b + 7) / 8
	}
	return out
}
