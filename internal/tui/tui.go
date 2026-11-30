// Package tui is the terminal UI of k86ctl (k86ctl -tui): lighting, per-key
// paint, screen pictures, clock and a keymap viewer. Every write to the
// keyboard happens on an explicit key press; nothing is written while editing.
package tui

import (
	"fmt"
	"strings"
	"sync"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/Tinddd28/k86ctl/internal/device"
	"github.com/Tinddd28/k86ctl/internal/keystate"
	"github.com/Tinddd28/k86ctl/internal/layout"
	"github.com/Tinddd28/k86ctl/internal/proto"
)

// prog lets long device operations report progress.
var prog *tea.Program

// Run starts the UI; devPath is a hidraw node or "" to auto-detect.
func Run(devPath string) error {
	m := newModel(devPath)
	prog = tea.NewProgram(m, tea.WithAltScreen())
	_, err := prog.Run()
	if m.conn != nil && m.conn.dev != nil {
		m.conn.dev.Close()
	}
	return err
}

// conn is everything learned from the keyboard at connect time.
type conn struct {
	mu        sync.Mutex // serialises all device I/O
	dev       *device.Device
	ident     proto.Identify
	board     proto.Board
	revision  uint16
	keys      []layout.Key // placed from the base layer of profile 0
	extras    []layout.Key
	base      proto.Layer
	main      proto.Lighting
	side      proto.Lighting
	statePath string
	state     keystate.State
	stateOK   bool
}

// do runs f with exclusive access to the device.
func (c *conn) do(f func(*device.Device) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return f(c.dev)
}

type connectedMsg struct {
	c   *conn
	err error
}

// opMsg ends a device operation started with model.run.
type opMsg struct {
	note  string
	err   error
	apply func(*model) // runs on the UI goroutine, may be nil
}

type progressMsg struct{ sent, total int }

const (
	tabInfo = iota
	tabLight
	tabPaint
	tabScreen
	tabKeymap
	numTabs
)

var tabNames = [numTabs]string{"Info", "Lighting", "Keys", "Screen", "Keymap"}

type model struct {
	devPath   string
	w, h      int
	tab       int
	conn      *conn
	connErr   error
	busy      string
	status    string
	statusErr bool

	light  lightTab
	paint  paintTab
	screen screenTab
	keymap keymapTab
}

func newModel(devPath string) *model {
	m := &model{devPath: devPath, busy: "connecting"}
	m.screen = newScreenTab()
	m.paint = newPaintTab()
	return m
}

func (m *model) Init() tea.Cmd { return connect(m.devPath) }

func connect(path string) tea.Cmd {
	return func() tea.Msg {
		d, err := device.Open(path, proto.GenUnknown)
		if err != nil {
			return connectedMsg{err: err}
		}
		c := &conn{dev: d}
		fail := func(err error) tea.Msg { d.Close(); return connectedMsg{err: err} }
		if c.ident, c.board, err = d.Detect(); err != nil {
			return fail(err)
		}
		if r, err := d.Revision(); err == nil {
			c.revision, _ = proto.ParseRevisionYC500(r)
		}
		if c.base, err = d.ReadLayer(false, 0); err != nil {
			return fail(err)
		}
		c.keys, c.extras = layout.Build(&c.base)
		if c.main, _, err = d.Lighting(proto.MainZone); err != nil {
			return fail(err)
		}
		if c.side, _, err = d.Lighting(proto.SideZone); err != nil {
			return fail(err)
		}
		if c.statePath, err = keystate.Path(c.ident.ID); err != nil {
			return fail(err)
		}
		if c.state, c.stateOK, err = keystate.Load(c.statePath); err != nil {
			return fail(err)
		}
		return connectedMsg{c: c}
	}
}

// run starts a device operation unless one is already running.
func (m *model) run(label string, f func(*device.Device) opMsg) tea.Cmd {
	if m.conn == nil {
		m.setStatus("not connected", true)
		return nil
	}
	if m.busy != "" {
		m.setStatus("busy: "+m.busy, true)
		return nil
	}
	m.busy = label
	m.status, m.statusErr = "", false
	c := m.conn
	return func() tea.Msg {
		var out opMsg
		err := c.do(func(d *device.Device) error { out = f(d); return nil })
		if err != nil {
			out.err = err
		}
		return out
	}
}

func (m *model) setStatus(s string, isErr bool) { m.status, m.statusErr = s, isErr }

// editing reports whether a text field has the keyboard focus.
func (m *model) editing() bool {
	return (m.tab == tabScreen && m.screen.editing) || (m.tab == tabPaint && m.paint.editing) ||
		(m.tab == tabLight && m.light.editing)
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		return m, nil
	case connectedMsg:
		m.busy = ""
		if msg.err != nil {
			m.connErr = msg.err
			m.setStatus("connect: "+msg.err.Error()+"  (r to retry)", true)
			return m, nil
		}
		m.conn, m.connErr = msg.c, nil
		m.light.load(msg.c)
		m.paint.load(msg.c)
		m.setStatus(fmt.Sprintf("connected: %s", msg.c.board.Name), false)
		return m, nil
	case opMsg:
		m.busy = ""
		m.screen.progress = 0
		if msg.apply != nil {
			msg.apply(m)
		}
		if msg.err != nil {
			m.setStatus(msg.err.Error(), true)
		} else if msg.note != "" {
			m.setStatus(msg.note, false)
		}
		return m, nil
	case progressMsg:
		if msg.total > 0 {
			m.screen.progress = float64(msg.sent) / float64(msg.total)
		}
		return m, nil
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		if !m.editing() {
			switch msg.String() {
			case "q":
				if m.busy == "" {
					return m, tea.Quit
				}
				m.setStatus("busy: "+m.busy+" — wait for it to finish (ctrl+c aborts)", true)
				return m, nil
			case "tab":
				m.tab = (m.tab + 1) % numTabs
				return m, nil
			case "shift+tab":
				m.tab = (m.tab + numTabs - 1) % numTabs
				return m, nil
			case "r":
				if m.conn == nil && m.busy == "" {
					m.busy = "connecting"
					return m, connect(m.devPath)
				}
			}
		}
		if m.conn == nil {
			return m, nil
		}
		switch m.tab {
		case tabInfo:
			return m, m.updateInfo(msg)
		case tabLight:
			return m, m.light.update(m, msg)
		case tabPaint:
			return m, m.paint.update(m, msg)
		case tabScreen:
			return m, m.screen.update(m, msg)
		case tabKeymap:
			return m, m.keymap.update(m, msg)
		}
	}
	return m, nil
}

var (
	styleTab      = lipgloss.NewStyle().Padding(0, 2)
	styleTabOn    = styleTab.Bold(true).Reverse(true)
	styleDim      = lipgloss.NewStyle().Faint(true)
	styleErr      = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	styleOK       = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	styleTitle    = lipgloss.NewStyle().Bold(true)
	styleSelected = lipgloss.NewStyle().Reverse(true)
)

func (m *model) View() string {
	var b strings.Builder
	for i, n := range tabNames {
		if i == m.tab {
			b.WriteString(styleTabOn.Render(n))
		} else {
			b.WriteString(styleTab.Render(n))
		}
	}
	b.WriteString("\n\n")
	switch {
	case m.conn == nil && m.busy != "":
		b.WriteString("connecting to the keyboard…\n")
	case m.conn == nil:
		b.WriteString(styleErr.Render(fmt.Sprint(m.connErr)) + "\n\npress r to retry, q to quit\n")
	default:
		switch m.tab {
		case tabInfo:
			b.WriteString(m.viewInfo())
		case tabLight:
			b.WriteString(m.light.view(m))
		case tabPaint:
			b.WriteString(m.paint.view(m))
		case tabScreen:
			b.WriteString(m.screen.view(m))
		case tabKeymap:
			b.WriteString(m.keymap.view(m))
		}
	}
	b.WriteString("\n")
	switch {
	case m.busy != "":
		b.WriteString(styleDim.Render("… " + m.busy))
	case m.statusErr:
		b.WriteString(styleErr.Render(m.status))
	case m.status != "":
		b.WriteString(styleOK.Render(m.status))
	}
	b.WriteString("\n" + styleDim.Render("tab/shift+tab switch · q quit"))
	return b.String()
}
