package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/Tinddd28/k86ctl/internal/device"
	"github.com/Tinddd28/k86ctl/internal/proto"
)

// lightTab edits both lighting zones locally; Enter writes the zone under
// the cursor (one flash write), r reloads from the keyboard.
type lightTab struct {
	zones   [2]proto.Zone
	cur     [2]proto.Lighting // as on the keyboard
	edit    [2]proto.Lighting // being edited
	row     int               // 0..7: zone*4 + field
	editing bool
	input   textinput.Model
}

const (
	fieldMode = iota
	fieldSpeed
	fieldBright
	fieldColour
	numFields
)

var fieldNames = [numFields]string{"mode", "speed", "brightness", "colour"}

// colour choices cycled with ←/→: presets 0..6, rainbow, custom RGB.
var colourCycle = []byte{0, 1, 2, 3, 4, 5, 6, proto.FlagsRainbow, proto.FlagsCustomRGB}

func (t *lightTab) load(c *conn) {
	t.zones = [2]proto.Zone{proto.MainZone, proto.SideZone}
	t.cur = [2]proto.Lighting{c.main, c.side}
	t.edit = t.cur
	t.input = textinput.New()
	t.input.Placeholder = "#rrggbb"
	t.input.CharLimit = 7
}

func sortedModes(z proto.Zone) []byte {
	var ms []byte
	for k := range z.Modes {
		ms = append(ms, k)
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i] < ms[j] })
	return ms
}

func step(list []byte, v byte, d int) byte {
	for i, x := range list {
		if x == v {
			return list[(i+d+len(list))%len(list)]
		}
	}
	return list[0]
}

func (t *lightTab) update(m *model, msg tea.KeyMsg) tea.Cmd {
	zi, field := t.row/numFields, t.row%numFields
	z, e := t.zones[zi], &t.edit[zi]
	if t.editing {
		switch msg.String() {
		case "esc":
			t.editing = false
			t.input.Blur()
		case "enter":
			r, g, b, ok := parseHexStrict(t.input.Value())
			if !ok {
				m.setStatus("colour must be #rrggbb", true)
				return nil
			}
			if r == 0xFF && g == 0xFF && b == 0xFF {
				r, g, b = 0xFA, 0xFA, 0xFA // the vendor sends white as #fafafa
			}
			e.Flags, e.R, e.G, e.B = proto.FlagsCustomRGB, r, g, b
			t.editing = false
			t.input.Blur()
		default:
			var cmd tea.Cmd
			t.input, cmd = t.input.Update(msg)
			return cmd
		}
		return nil
	}
	perKey := zi == 0 && e.Mode == proto.PerKeyMode
	switch msg.String() {
	case "up", "k":
		t.row = (t.row + 2*numFields - 1) % (2 * numFields)
	case "down", "j":
		t.row = (t.row + 1) % (2 * numFields)
	case "left", "h", "right", "l":
		d := 1
		if s := msg.String(); s == "left" || s == "h" {
			d = -1
		}
		switch field {
		case fieldMode:
			e.Mode = step(sortedModes(z), e.Mode, d)
		case fieldSpeed:
			e.WireSpeed = byte((int(e.WireSpeed) + d + int(z.MaxWireSpeed) + 1) % (int(z.MaxWireSpeed) + 1))
		case fieldBright:
			e.Brightness = byte((int(e.Brightness) + d + proto.MaxBrightness + 1) % (proto.MaxBrightness + 1))
		case fieldColour:
			if perKey {
				m.setStatus("mode 13 shows the per-key colours: paint them on the Keys tab", true)
				return nil
			}
			e.Flags = step(colourCycle, e.Flags, d)
			if e.Flags == proto.FlagsCustomRGB && e.R < 8 && e.G < 8 && e.B < 8 {
				e.R, e.G, e.B = 0xFA, 0xFA, 0xFA
			}
		}
	case "c":
		if field == fieldColour && !perKey {
			t.editing = true
			t.input.SetValue(hexOf(e.R, e.G, e.B))
			t.input.Focus()
			return textinput.Blink
		}
	case "esc":
		t.edit[zi] = t.cur[zi]
		m.setStatus(z.Name+": changes discarded", false)
	case "r":
		return m.run("reading lighting", func(d *device.Device) opMsg {
			mainL, _, err := d.Lighting(proto.MainZone)
			if err != nil {
				return opMsg{err: err}
			}
			sideL, _, err := d.Lighting(proto.SideZone)
			if err != nil {
				return opMsg{err: err}
			}
			return opMsg{note: "lighting reloaded", apply: func(m *model) {
				m.light.cur = [2]proto.Lighting{mainL, sideL}
				m.light.edit = m.light.cur
			}}
		})
	case "enter":
		want := *e // SetLighting validates (keeping a speed the board already holds)
		return m.run("writing "+z.Name+" lighting", func(d *device.Device) opMsg {
			res, err := d.SetLighting(z, func(proto.Lighting) proto.Lighting { return want }, false)
			if err != nil {
				return opMsg{err: err}
			}
			note := z.Name + ": already set, nothing written"
			if res.Written {
				note = z.Name + ": written and verified"
			}
			after := res.After
			return opMsg{note: note, apply: func(m *model) {
				m.light.cur[zi], m.light.edit[zi] = after, after
			}}
		})
	}
	return nil
}

func parseHexStrict(s string) (r, g, b byte, ok bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return 0, 0, 0, false
	}
	for _, c := range s {
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return 0, 0, 0, false
		}
	}
	r, g, b = parseHex(s)
	return r, g, b, true
}

func (t *lightTab) view(m *model) string {
	var b strings.Builder
	for zi, z := range t.zones {
		e, c := t.edit[zi], t.cur[zi]
		title := "Main lighting (0x07)"
		hint := "0 = fastest"
		if zi == 1 {
			title, hint = "Side / underglow (0x08)", fmt.Sprintf("%d = fastest", z.MaxWireSpeed)
		}
		if e != c {
			title += styleErr.Render("  • unsaved, enter to write")
		}
		b.WriteString(styleTitle.Render(title) + "\n")
		vals := [numFields]string{
			fmt.Sprintf("%d %s", e.Mode, z.Modes[e.Mode]),
			fmt.Sprintf("%d / %d   (%s)", e.WireSpeed, z.MaxWireSpeed, hint),
			fmt.Sprintf("%d / %d", e.Brightness, proto.MaxBrightness),
			colourLabel(zi, e),
		}
		for f := 0; f < numFields; f++ {
			line := fmt.Sprintf("  %-11s %s", fieldNames[f], vals[f])
			if t.row == zi*numFields+f {
				line = styleSelected.Render(line)
				if f == fieldColour && t.editing {
					line = fmt.Sprintf("  %-11s %s", fieldNames[f], t.input.View())
				}
			}
			b.WriteString(line + "\n")
		}
		b.WriteString("\n")
	}
	b.WriteString(styleDim.Render("↑↓ field · ←→ change · c type #rrggbb · enter write zone · esc discard · r reload") + "\n")
	return b.String()
}

func colourLabel(zi int, l proto.Lighting) string {
	if zi == 0 && l.Mode == proto.PerKeyMode {
		return "per-key pattern (Keys tab)"
	}
	name := l.ColourName()
	switch {
	case l.Flags == proto.FlagsCustomRGB:
		return lipgloss.NewStyle().Background(lipgloss.Color(hexOf(l.R, l.G, l.B))).Render("    ") + " " + name
	case l.Flags < 7:
		return name
	}
	return name
}
