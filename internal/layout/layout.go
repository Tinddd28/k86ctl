// Package layout places keymap slots on a physical keyboard drawing.
//
// Geometry comes from a standard ANSI TKL keyed by what a key does (its name
// in the board's own keymap), so no slot numbers are guessed: whatever slot
// the board stores "Esc" in is drawn where Esc is. Slots with no place on an
// ANSI TKL (ISO keys, knob actions, unknown codes) are returned as extras.
package layout

import (
	"strings"

	"github.com/Tinddd28/k86ctl/internal/proto"
)

// Key is a slot placed on the drawing. Units are key widths (1u).
type Key struct {
	Slot    int
	Name    string
	X, Y, W float64
}

// Width and Height of the ANSI TKL drawing in units.
const (
	Width  = 18.25
	Height = 6.25
)

type geom struct{ x, y, w float64 }

// tkl is the ANSI tenkeyless plate. Row 0 is the function row; the others
// sit 0.25u lower, as on the real board.
var tkl = func() map[string]geom {
	m := map[string]geom{}
	row := func(y float64, keys ...any) {
		// keys: name, x, w triples
		for i := 0; i < len(keys); i += 3 {
			m[keys[i].(string)] = geom{keys[i+1].(float64), y, keys[i+2].(float64)}
		}
	}
	row(0, "Esc", 0.0, 1.0,
		"F1", 2.0, 1.0, "F2", 3.0, 1.0, "F3", 4.0, 1.0, "F4", 5.0, 1.0,
		"F5", 6.5, 1.0, "F6", 7.5, 1.0, "F7", 8.5, 1.0, "F8", 9.5, 1.0,
		"F9", 11.0, 1.0, "F10", 12.0, 1.0, "F11", 13.0, 1.0, "F12", 14.0, 1.0,
		"PrtSc", 15.25, 1.0, "ScrLk", 16.25, 1.0, "Pause", 17.25, 1.0)
	row(1.25, "`", 0.0, 1.0, "1", 1.0, 1.0, "2", 2.0, 1.0, "3", 3.0, 1.0, "4", 4.0, 1.0,
		"5", 5.0, 1.0, "6", 6.0, 1.0, "7", 7.0, 1.0, "8", 8.0, 1.0, "9", 9.0, 1.0, "0", 10.0, 1.0,
		"-", 11.0, 1.0, "=", 12.0, 1.0, "Backspace", 13.0, 2.0,
		"Ins", 15.25, 1.0, "Home", 16.25, 1.0, "PgUp", 17.25, 1.0)
	row(2.25, "Tab", 0.0, 1.5, "Q", 1.5, 1.0, "W", 2.5, 1.0, "E", 3.5, 1.0, "R", 4.5, 1.0,
		"T", 5.5, 1.0, "Y", 6.5, 1.0, "U", 7.5, 1.0, "I", 8.5, 1.0, "O", 9.5, 1.0, "P", 10.5, 1.0,
		"[", 11.5, 1.0, "]", 12.5, 1.0, `\`, 13.5, 1.5,
		"Del", 15.25, 1.0, "End", 16.25, 1.0, "PgDn", 17.25, 1.0)
	row(3.25, "Caps", 0.0, 1.75, "A", 1.75, 1.0, "S", 2.75, 1.0, "D", 3.75, 1.0, "F", 4.75, 1.0,
		"G", 5.75, 1.0, "H", 6.75, 1.0, "J", 7.75, 1.0, "K", 8.75, 1.0, "L", 9.75, 1.0,
		";", 10.75, 1.0, "'", 11.75, 1.0, "Enter", 12.75, 2.25)
	row(4.25, "LShift", 0.0, 2.25, "Z", 2.25, 1.0, "X", 3.25, 1.0, "C", 4.25, 1.0, "V", 5.25, 1.0,
		"B", 6.25, 1.0, "N", 7.25, 1.0, "M", 8.25, 1.0, ",", 9.25, 1.0, ".", 10.25, 1.0,
		"/", 11.25, 1.0, "RShift", 12.25, 2.75, "Up", 16.25, 1.0)
	row(5.25, "LCtrl", 0.0, 1.25, "LWin", 1.25, 1.25, "LAlt", 2.5, 1.25, "Space", 3.75, 6.25,
		"RAlt", 10.0, 1.25, "Fn", 11.25, 1.25, "Menu", 12.5, 1.25, "RCtrl", 13.75, 1.25,
		"Left", 15.25, 1.0, "Down", 16.25, 1.0, "Right", 17.25, 1.0)
	return m
}()

// SlotName is the display name of a slot as decoded from the keymap.
func SlotName(s proto.Slot) string {
	if s.IsZero() {
		return ""
	}
	return strings.TrimPrefix(s.String(), "HID ")
}

// Build places the slots of a keymap layer (use the base layer). Each
// position is used once; later duplicates become extras.
func Build(l *proto.Layer) (placed, extras []Key) {
	used := map[string]bool{}
	for i := 0; i < proto.KeymapSlots; i++ {
		name := SlotName(l.Slot(i))
		if name == "" {
			continue
		}
		if g, ok := tkl[name]; ok && !used[name] {
			used[name] = true
			placed = append(placed, Key{Slot: i, Name: name, X: g.x, Y: g.y, W: g.w})
			continue
		}
		extras = append(extras, Key{Slot: i, Name: name})
	}
	return placed, extras
}
