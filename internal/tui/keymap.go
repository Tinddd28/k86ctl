package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Tinddd28/k86ctl/internal/device"
	"github.com/Tinddd28/k86ctl/internal/layout"
	"github.com/Tinddd28/k86ctl/internal/proto"
)

// keymapTab shows a keymap layer on the drawing. Read-only.
type keymapTab struct {
	profile int
	fn      bool
	layers  map[[2]int]*proto.Layer // [profile, fn] -> layer
	cursor  int
}

func layerKey(p int, fn bool) [2]int {
	if fn {
		return [2]int{p, 1}
	}
	return [2]int{p, 0}
}

func (t *keymapTab) read(m *model) tea.Cmd {
	p, fn := t.profile, t.fn
	return m.run(fmt.Sprintf("reading profile %d %s layer", p, layerName(fn)), func(d *device.Device) opMsg {
		l, err := d.ReadLayer(fn, p)
		if err != nil {
			return opMsg{err: err}
		}
		return opMsg{apply: func(m *model) {
			if m.keymap.layers == nil {
				m.keymap.layers = map[[2]int]*proto.Layer{}
			}
			m.keymap.layers[layerKey(p, fn)] = &l
		}}
	})
}

func layerName(fn bool) string {
	if fn {
		return "Fn"
	}
	return "base"
}

func (t *keymapTab) update(m *model, msg tea.KeyMsg) tea.Cmd {
	keys := m.conn.keys
	switch s := msg.String(); s {
	case "left", "h":
		t.cursor = move(keys, t.cursor, -1, 0)
	case "right", "l":
		t.cursor = move(keys, t.cursor, 1, 0)
	case "up", "k":
		t.cursor = move(keys, t.cursor, 0, -1)
	case "down", "j":
		t.cursor = move(keys, t.cursor, 0, 1)
	case "1", "2", "3":
		if n := int(s[0] - '1'); n < m.conn.board.Profiles {
			t.profile = n
		}
	case "f":
		t.fn = !t.fn
	case "g":
		return t.read(m)
	}
	if t.layers[layerKey(t.profile, t.fn)] == nil && m.busy == "" {
		return t.read(m)
	}
	return nil
}

func (t *keymapTab) view(m *model) string {
	keys := m.conn.keys
	var b strings.Builder
	b.WriteString(styleTitle.Render(fmt.Sprintf("Keymap — profile %d, %s layer", t.profile, layerName(t.fn))) + "  " +
		styleDim.Render("(read-only)") + "\n\n")
	l := t.layers[layerKey(t.profile, t.fn)]
	if l == nil && !t.fn && t.profile == 0 {
		l = &m.conn.base
	}
	if l == nil {
		b.WriteString(styleDim.Render("press g to read this layer") + "\n")
	} else {
		b.WriteString(renderKeyboard(keys, func(i int, k layout.Key) cell {
			name := layout.SlotName(l.Slot(k.Slot))
			c := cell{label: name, marked: i == t.cursor}
			if name != "" {
				c.bg = "#3a3a3a"
				if t.fn || name != k.Name {
					c.bg = "#2f5f8f" // differs from the key's base meaning
				}
			}
			return c
		}))
		k := keys[t.cursor]
		s := l.Slot(k.Slot)
		fmt.Fprintf(&b, "\n%s  slot %d  % x  %s\n", styleTitle.Render(k.Name), k.Slot, s[:], s)
		if len(m.conn.extras) > 0 {
			var ex []string
			for _, e := range m.conn.extras {
				ex = append(ex, fmt.Sprintf("s%d %s", e.Slot, layout.SlotName(l.Slot(e.Slot))))
			}
			b.WriteString(styleDim.Render("other slots: "+strings.Join(ex, " · ")) + "\n")
		}
	}
	b.WriteString("\n" + styleDim.Render("arrows move · 1-3 profile · f base/Fn · g re-read") + "\n")
	return b.String()
}
