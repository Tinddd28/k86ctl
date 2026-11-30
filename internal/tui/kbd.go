package tui

import (
	"math"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/Tinddd28/k86ctl/internal/layout"
)

// colsPerUnit is how many terminal columns one key width (1u) takes.
const colsPerUnit = 4

// cell is how one key is drawn.
type cell struct {
	label  string
	bg     string // "#rrggbb" or "" for the terminal default
	marked bool   // the cursor is on this key
}

// line maps a key's y (0, 1.25, 2.25, …) to a terminal line, keeping a gap
// under the function row as on the real board.
func line(y float64) int {
	if y == 0 {
		return 0
	}
	return int(math.Round(y)) + 1
}

// renderKeyboard draws the keys; draw describes each one.
func renderKeyboard(keys []layout.Key, draw func(i int, k layout.Key) cell) string {
	rows := map[int][]int{}
	maxLine := 0
	for i, k := range keys {
		l := line(k.Y)
		rows[l] = append(rows[l], i)
		maxLine = max(maxLine, l)
	}
	var b strings.Builder
	for l := 0; l <= maxLine; l++ {
		idx := rows[l]
		sort.Slice(idx, func(a, c int) bool { return keys[idx[a]].X < keys[idx[c]].X })
		col := 0
		for _, i := range idx {
			k := keys[i]
			start := int(math.Round(k.X * colsPerUnit))
			width := int(math.Round(k.W*colsPerUnit)) - 1
			if start > col {
				b.WriteString(strings.Repeat(" ", start-col))
				col = start
			}
			b.WriteString(renderCell(draw(i, k), width))
			col += width
		}
		b.WriteString("\n")
	}
	return b.String()
}

func renderCell(c cell, width int) string {
	label := []rune(c.label)
	if len(label) > width {
		label = label[:width]
	}
	pad := width - len(label)
	text := strings.Repeat(" ", pad/2) + string(label) + strings.Repeat(" ", pad-pad/2)
	st := lipgloss.NewStyle()
	if c.bg != "" {
		st = st.Background(lipgloss.Color(c.bg)).Foreground(lipgloss.Color(contrast(c.bg)))
	} else {
		st = st.Faint(true)
	}
	if c.marked {
		st = st.Reverse(true).Bold(true)
		if c.bg == "" {
			st = st.Faint(false)
		}
	}
	return st.Render(text) + " "
}

// contrast picks black or white text for a background.
func contrast(hex string) string {
	r, g, b := parseHex(hex)
	if 0.299*float64(r)+0.587*float64(g)+0.114*float64(b) > 140 {
		return "#000000"
	}
	return "#ffffff"
}

func parseHex(h string) (r, g, b byte) {
	h = strings.TrimPrefix(h, "#")
	if len(h) != 6 {
		return
	}
	var v [3]byte
	for i := 0; i < 3; i++ {
		v[i] = hexByte(h[i*2])<<4 | hexByte(h[i*2+1])
	}
	return v[0], v[1], v[2]
}

func hexByte(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10
	}
	return 0
}

// move returns the key nearest to cur in a direction (dx, dy are -1, 0 or 1).
func move(keys []layout.Key, cur, dx, dy int) int {
	if cur < 0 || cur >= len(keys) {
		return 0
	}
	cx, cy := keys[cur].X+keys[cur].W/2, keys[cur].Y
	best, bestScore := cur, math.Inf(1)
	for i, k := range keys {
		if i == cur {
			continue
		}
		kx, ky := k.X+k.W/2, k.Y
		ddx, ddy := kx-cx, ky-cy
		var primary, secondary float64
		switch {
		case dx != 0:
			primary, secondary = ddx*float64(dx), math.Abs(ddy)
		default:
			primary, secondary = ddy*float64(dy), math.Abs(ddx)
		}
		if primary <= 0.01 {
			continue
		}
		score := primary + 10*secondary // strongly prefer staying in the row/column
		if score < bestScore {
			best, bestScore = i, score
		}
	}
	return best
}

func hexOf(r, g, b byte) string {
	const digits = "0123456789abcdef"
	out := []byte{'#', 0, 0, 0, 0, 0, 0}
	for i, v := range []byte{r, g, b} {
		out[1+i*2], out[2+i*2] = digits[v>>4], digits[v&15]
	}
	return string(out)
}
