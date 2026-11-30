package tui

import (
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/Tinddd28/k86ctl/internal/device"
	"github.com/Tinddd28/k86ctl/internal/proto"
	"github.com/Tinddd28/k86ctl/internal/screen"
)

// screenTab uploads a still picture into a display slot. The preview is
// decoded back from the exact bytes that would be sent.
type screenTab struct {
	input    textinput.Model
	editing  bool
	path     string
	src      image.Image
	fit      screen.Fit
	slot     int
	frame    []byte // encoded frame for the current src/fit
	preview  string // rendered preview of frame
	confirm  bool   // waiting for y to clear the slot
	progress float64
}

var fitNames = []string{"contain", "cover", "stretch"}

func newScreenTab() screenTab {
	in := textinput.New()
	in.Placeholder = "/path/to/picture.png"
	in.Width = 60
	return screenTab{input: in}
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func (t *screenTab) convert(s proto.Screen) {
	t.frame, t.preview = nil, ""
	if t.src == nil {
		return
	}
	t.frame = screen.Encode(screen.Scale(t.src, s.W, s.H, t.fit))
	if img, err := screen.Decode(t.frame, s.W, s.H); err == nil {
		t.preview = halfBlocks(img, 80)
	}
}

// halfBlocks draws an image with ▀ cells: two pixel rows per text line.
func halfBlocks(img *image.RGBA, cols int) string {
	b := img.Bounds()
	scale := float64(b.Dx()) / float64(cols)
	rows := int(float64(b.Dy())/scale) / 2 * 2
	var out strings.Builder
	at := func(x, y int) string {
		px := img.RGBAAt(b.Min.X+int(float64(x)*scale), b.Min.Y+int(float64(y)*scale))
		return hexOf(px.R, px.G, px.B)
	}
	for y := 0; y < rows; y += 2 {
		for x := 0; x < cols; x++ {
			out.WriteString(lipgloss.NewStyle().
				Foreground(lipgloss.Color(at(x, y))).
				Background(lipgloss.Color(at(x, y+1))).Render("▀"))
		}
		out.WriteString("\n")
	}
	return out.String()
}

func (t *screenTab) update(m *model, msg tea.KeyMsg) tea.Cmd {
	scr := m.conn.board.Screen
	if scr == nil {
		return nil
	}
	if t.editing {
		switch msg.String() {
		case "esc":
			t.editing = false
			t.input.Blur()
		case "enter":
			p := expandHome(strings.TrimSpace(t.input.Value()))
			f, err := os.Open(p)
			if err != nil {
				m.setStatus(err.Error(), true)
				return nil
			}
			img, _, err := image.Decode(f)
			f.Close()
			if err != nil {
				m.setStatus(fmt.Sprintf("%s: %v", p, err), true)
				return nil
			}
			t.path, t.src = p, img
			t.convert(*scr)
			t.editing = false
			t.input.Blur()
			m.setStatus("loaded "+filepath.Base(p), false)
		default:
			var cmd tea.Cmd
			t.input, cmd = t.input.Update(msg)
			return cmd
		}
		return nil
	}
	if t.confirm {
		t.confirm = false
		if msg.String() != "y" {
			m.setStatus("clear cancelled", false)
			return nil
		}
		black := make([]byte, scr.FrameLen())
		slot := t.slot
		return m.run(fmt.Sprintf("clearing slot %d", slot), func(d *device.Device) opMsg {
			if _, err := d.UploadScreen(byte(slot), black, sendProgress); err != nil {
				return opMsg{err: err}
			}
			return opMsg{note: fmt.Sprintf("slot %d cleared (black frames drop out of the knob menu)", slot)}
		})
	}
	switch msg.String() {
	case "o", "/":
		t.editing = true
		if t.path != "" {
			t.input.SetValue(t.path)
		}
		t.input.Focus()
		return textinput.Blink
	case "left", "h":
		t.slot = (t.slot + scr.Slots - 1) % scr.Slots
	case "right", "l":
		t.slot = (t.slot + 1) % scr.Slots
	case "f":
		t.fit = (t.fit + 1) % 3
		t.convert(*scr)
	case "x":
		t.confirm = true
		m.setStatus(fmt.Sprintf("clear slot %d with a black frame? y to confirm", t.slot), true)
	case "u":
		if t.frame == nil {
			m.setStatus("open a picture first (o)", true)
			return nil
		}
		frame, slot, name := t.frame, t.slot, filepath.Base(t.path)
		return m.run(fmt.Sprintf("uploading %s to slot %d (~15 s, keep the cable in)", name, slot), func(d *device.Device) opMsg {
			if _, err := d.UploadScreen(byte(slot), frame, sendProgress); err != nil {
				return opMsg{err: err}
			}
			return opMsg{note: fmt.Sprintf("%s uploaded to slot %d", name, slot)}
		})
	}
	return nil
}

func sendProgress(sent, total int) {
	if prog != nil && (sent%25 == 0 || sent == total) {
		prog.Send(progressMsg{sent, total})
	}
}

func (t *screenTab) view(m *model) string {
	scr := m.conn.board.Screen
	if scr == nil {
		return "this board has no supported screen\n"
	}
	var b strings.Builder
	b.WriteString(styleTitle.Render(fmt.Sprintf("Screen %d×%d", scr.W, scr.H)) + "\n")
	file := t.path
	if file == "" {
		file = styleDim.Render("none")
	}
	fmt.Fprintf(&b, "  picture  %s\n  slot     %d of 0..%d\n  fit      %s\n", file, t.slot, scr.Slots-1, fitNames[t.fit])
	if t.editing {
		b.WriteString("  open: " + t.input.View() + "\n")
	}
	b.WriteString("\n")
	if t.preview != "" {
		b.WriteString(t.preview)
	} else {
		b.WriteString(styleDim.Render("  (no picture)") + "\n")
	}
	if m.busy != "" && t.progress > 0 {
		w := 40
		n := int(t.progress * float64(w))
		fmt.Fprintf(&b, "\n  [%s%s] %3.0f%%\n", strings.Repeat("█", n), strings.Repeat("·", w-n), t.progress*100)
	}
	b.WriteString("\n" + styleDim.Render("o open file · ←→ slot · f fit · u upload · x clear slot") + "\n")
	return b.String()
}
