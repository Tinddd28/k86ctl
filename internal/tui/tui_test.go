package tui

import (
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Tinddd28/k86ctl/internal/layout"
	"github.com/Tinddd28/k86ctl/internal/proto"
)

var ansi = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func plain(s string) string { return ansi.ReplaceAllString(s, "") }

// offline builds a connected model without a keyboard (conn.dev is nil, so
// any device operation would panic: the tests prove editing starts none).
func offline(t *testing.T) *model {
	t.Helper()
	c := &conn{board: proto.KnownBoards[1168], base: *layout.SampleK86()}
	c.ident.ID = 1168
	c.keys, c.extras = layout.Build(&c.base)
	c.main = proto.Lighting{Mode: 1, WireSpeed: 2, Brightness: 4, Flags: 7, R: 0xd8, G: 0xad, B: 0xe0}
	c.side = proto.Lighting{Mode: 4, WireSpeed: 0, Brightness: 4, Flags: 7, R: 0xd8, G: 0xad, B: 0xe0}
	m := newModel("")
	m.Update(connectedMsg{c: c})
	return m
}

func press(m *model, keys ...string) {
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "up":
			msg = tea.KeyMsg{Type: tea.KeyUp}
		case "down":
			msg = tea.KeyMsg{Type: tea.KeyDown}
		case "left":
			msg = tea.KeyMsg{Type: tea.KeyLeft}
		case "right":
			msg = tea.KeyMsg{Type: tea.KeyRight}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case " ":
			msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		m.Update(msg)
	}
}

func TestKeyboardDrawing(t *testing.T) {
	m := offline(t)
	m.tab = tabPaint
	out := plain(m.View())
	lines := strings.Split(out, "\n")
	find := func(prefix string) string {
		for _, l := range lines {
			if strings.HasPrefix(strings.TrimRight(l, " "), prefix) {
				return l
			}
		}
		t.Fatalf("no line starting with %q in:\n%s", prefix, out)
		return ""
	}
	fn := find("Es")
	if !strings.Contains(fn, "F12") || !strings.Contains(fn, "Pau") {
		t.Errorf("function row: %q", fn)
	}
	bottom := find("LCt")
	if !strings.Contains(bottom, "Space") || !strings.Contains(bottom, "Rig") {
		t.Errorf("bottom row: %q", bottom)
	}
	// Space starts at 3.75u.
	if i := strings.Index(bottom, "  Space"); i < 0 {
		t.Errorf("Space not drawn: %q", bottom)
	}
	if testing.Verbose() {
		t.Log("\n" + out)
	}
}

func TestPaintIsLocalUntilWrite(t *testing.T) {
	m := offline(t)
	m.tab = tabPaint
	// Esc is the first placed key; paint it with palette 4 (green), move right, fill-free.
	press(m, "4", " ", "right", "1", " ")
	if m.busy != "" {
		t.Fatalf("painting started a device op: %q", m.busy)
	}
	esc := m.conn.keys[0]
	if r, g, b := m.paint.colors.Get(esc.Slot); [3]byte{r, g, b} != palette[3] {
		t.Fatalf("Esc = %02x%02x%02x", r, g, b)
	}
	if m.paint.colors == m.paint.saved {
		t.Fatal("expected unsaved changes")
	}
	if !strings.Contains(plain(m.View()), "unsaved") {
		t.Error("unsaved marker missing")
	}
	press(m, "u")
	if m.paint.colors != m.paint.saved {
		t.Fatal("u must revert")
	}
}

func TestPaintNavigation(t *testing.T) {
	m := offline(t)
	m.tab = tabPaint
	name := func() string { return m.conn.keys[m.paint.cursor].Name }
	if name() != "Esc" {
		t.Fatalf("start at %s", name())
	}
	press(m, "down")
	if name() != "`" {
		t.Errorf("down from Esc: %s", name())
	}
	press(m, "down", "down", "down", "down")
	if name() != "LCtrl" {
		t.Errorf("down to bottom: %s", name())
	}
	press(m, "right", "right", "right")
	if name() != "Space" {
		t.Errorf("right along the bottom row: %s", name())
	}
	press(m, "up")
	if n := name(); n != "V" && n != "B" && n != "C" {
		t.Errorf("up from Space: %s", n)
	}
}

func TestLightingEditIsLocal(t *testing.T) {
	m := offline(t)
	m.tab = tabLight
	press(m, "right") // mode 1 -> 2
	if m.light.edit[0].Mode != 2 || m.light.cur[0].Mode != 1 || m.busy != "" {
		t.Fatalf("edit %d cur %d busy %q", m.light.edit[0].Mode, m.light.cur[0].Mode, m.busy)
	}
	press(m, "esc")
	if m.light.edit[0] != m.light.cur[0] {
		t.Fatal("esc must discard")
	}
	// Side zone speed cycles within 0..4.
	press(m, "down", "down", "down", "down", "down", "left")
	if m.light.edit[1].WireSpeed != 4 {
		t.Fatalf("side speed wrapped to %d, want 4", m.light.edit[1].WireSpeed)
	}
}

func TestTabsAndQuitGuard(t *testing.T) {
	m := offline(t)
	press(m, "tab", "tab", "tab", "tab")
	if m.tab != tabKeymap {
		t.Fatalf("tab %d", m.tab)
	}
	m.busy = "uploading"
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if cmd != nil {
		t.Fatal("q must not quit while a device op runs")
	}
}
