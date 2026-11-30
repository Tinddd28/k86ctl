package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Tinddd28/k86ctl/internal/device"
)

func (m *model) updateInfo(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "t":
		return m.run("syncing the clock", func(d *device.Device) opMsg {
			now := time.Now()
			if _, err := d.SyncClock(now, false); err != nil {
				return opMsg{err: err}
			}
			return opMsg{note: "clock set to " + now.Format("2006-01-02 15:04:05")}
		})
	}
	return nil
}

func (m *model) viewInfo() string {
	c := m.conn
	var b strings.Builder
	row := func(k, v string) { fmt.Fprintf(&b, "  %-12s %s\n", k, v) }
	b.WriteString(styleTitle.Render("Keyboard") + "\n")
	row("board", c.board.Name)
	row("device id", fmt.Sprintf("%d (0x%x)", c.ident.ID, c.ident.ID))
	row("generation", c.board.Gen.String())
	row("revision", fmt.Sprintf("0x%04x", c.revision))
	row("profiles", fmt.Sprint(c.board.Profiles))
	if s := c.board.Screen; s != nil {
		row("screen", fmt.Sprintf("%d×%d RGB565, %d slots", s.W, s.H, s.Slots))
	}
	row("keys", fmt.Sprintf("%d placed, %d other slots (ISO, knob)", len(c.keys), len(c.extras)))
	b.WriteString("\n" + styleDim.Render("t  set the screen clock to the local time") + "\n")
	return b.String()
}
