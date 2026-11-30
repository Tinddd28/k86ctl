package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/Tinddd28/k86ctl/internal/device"
	"github.com/Tinddd28/k86ctl/internal/keystate"
	"github.com/Tinddd28/k86ctl/internal/layout"
	"github.com/Tinddd28/k86ctl/internal/proto"
)

// paintTab edits the per-key colours locally. w writes the whole pattern
// (seven flash pages) and saves it; nothing is written while painting.
type paintTab struct {
	colors  proto.KeyColors // being painted
	saved   proto.KeyColors // last written (from the state file)
	savedOK bool
	written time.Time
	cursor  int
	brush   [3]byte
	editing bool
	input   textinput.Model
}

var palette = [][3]byte{
	{0xff, 0x00, 0x00}, {0xff, 0x80, 0x00}, {0xff, 0xff, 0x00}, {0x00, 0xff, 0x00},
	{0x00, 0xff, 0xff}, {0x00, 0x00, 0xff}, {0xff, 0x00, 0xff}, {0xfa, 0xfa, 0xfa}, {0x00, 0x00, 0x00},
}

func newPaintTab() paintTab {
	in := textinput.New()
	in.Placeholder = "#rrggbb"
	in.CharLimit = 7
	return paintTab{brush: palette[0], input: in}
}

func (t *paintTab) load(c *conn) {
	t.saved, t.savedOK, t.written = c.state.Colors, c.stateOK, c.state.Written
	t.colors = t.saved
}

func (t *paintTab) slot(m *model) int { return m.conn.keys[t.cursor].Slot }

func (t *paintTab) update(m *model, msg tea.KeyMsg) tea.Cmd {
	keys := m.conn.keys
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
			t.brush = [3]byte{r, g, b}
			t.editing = false
			t.input.Blur()
		default:
			var cmd tea.Cmd
			t.input, cmd = t.input.Update(msg)
			return cmd
		}
		return nil
	}
	switch s := msg.String(); s {
	case "left", "h":
		t.cursor = move(keys, t.cursor, -1, 0)
	case "right", "l":
		t.cursor = move(keys, t.cursor, 1, 0)
	case "up", "k":
		t.cursor = move(keys, t.cursor, 0, -1)
	case "down", "j":
		t.cursor = move(keys, t.cursor, 0, 1)
	case " ", "enter":
		t.colors.Set(t.slot(m), t.brush[0], t.brush[1], t.brush[2])
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		t.brush = palette[s[0]-'1']
	case "c":
		t.editing = true
		t.input.SetValue(hexOf(t.brush[0], t.brush[1], t.brush[2]))
		t.input.Focus()
		return textinput.Blink
	case "p":
		r, g, b := t.colors.Get(t.slot(m))
		t.brush = [3]byte{r, g, b}
	case "f":
		for _, k := range keys {
			t.colors.Set(k.Slot, t.brush[0], t.brush[1], t.brush[2])
		}
	case "u":
		t.colors = t.saved
		m.setStatus("reverted to the last written pattern", false)
	case "a":
		return m.run("switching to mode 13", func(d *device.Device) opMsg {
			res, err := d.SetLighting(proto.MainZone, proto.PerKeyLighting, false)
			if err != nil {
				return opMsg{err: err}
			}
			after := res.After
			note := "lighting already in mode 13"
			if res.Written {
				note = "lighting switched to mode 13 (per-key)"
			}
			return opMsg{note: note, apply: func(m *model) {
				m.light.cur[0], m.light.edit[0] = after, after
			}}
		})
	case "w":
		if t.savedOK && t.colors == t.saved {
			m.setStatus("pattern unchanged: nothing to write", false)
			return nil
		}
		next, c, last := t.colors, m.conn, t.written
		return m.run("writing key colours (7 flash pages)", func(d *device.Device) opMsg {
			if wait := device.FlashCooldown - time.Since(last); !last.IsZero() && wait > 0 {
				time.Sleep(wait) // keep flash writes 10 s apart
			}
			if err := d.SetKeyColors(&next); err != nil {
				return opMsg{err: err}
			}
			st := keystate.State{DeviceID: c.ident.ID, Colors: next, Written: time.Now()}
			saveErr := keystate.Save(c.statePath, st)
			return opMsg{err: saveErr, note: "key colours written", apply: func(m *model) {
				m.paint.saved, m.paint.savedOK, m.paint.written = next, true, st.Written
				m.conn.state, m.conn.stateOK = st, true
			}}
		})
	}
	return nil
}

func (t *paintTab) view(m *model) string {
	keys := m.conn.keys
	var b strings.Builder
	title := "Per-key colours"
	if t.colors != t.saved || !t.savedOK && t.colors != (proto.KeyColors{}) {
		title += styleErr.Render("  • unsaved, w to write")
	}
	if !t.savedOK {
		title += styleDim.Render("  (no saved pattern: the keyboard cannot report its own)")
	}
	b.WriteString(styleTitle.Render(title) + "\n\n")
	b.WriteString(renderKeyboard(keys, func(i int, k layout.Key) cell {
		r, g, bb := t.colors.Get(k.Slot)
		return cell{label: k.Name, bg: hexOf(r, g, bb), marked: i == t.cursor}
	}))
	k := keys[t.cursor]
	r, g, bb := t.colors.Get(k.Slot)
	fmt.Fprintf(&b, "\n%s s%d  %s    brush %s %s\n",
		styleTitle.Render(k.Name), k.Slot, hexOf(r, g, bb),
		lipgloss.NewStyle().Background(lipgloss.Color(hexOf(t.brush[0], t.brush[1], t.brush[2]))).Render("    "),
		hexOf(t.brush[0], t.brush[1], t.brush[2]))
	var pal strings.Builder
	for i, p := range palette {
		pal.WriteString(fmt.Sprintf("%d", i+1))
		pal.WriteString(lipgloss.NewStyle().Background(lipgloss.Color(hexOf(p[0], p[1], p[2]))).Render("  ") + " ")
	}
	b.WriteString("palette " + pal.String() + "\n")
	if t.editing {
		b.WriteString("brush colour: " + t.input.View() + "\n")
	}
	if m.light.cur[0].Mode != proto.PerKeyMode {
		b.WriteString(styleDim.Render("lighting is not in mode 13: press a to show the pattern") + "\n")
	}
	b.WriteString("\n" + styleDim.Render("arrows move · space paint · 1-9 palette · c brush #rrggbb · p pick · f fill all\nw write to keyboard · a show (mode 13) · u revert") + "\n")
	return b.String()
}
