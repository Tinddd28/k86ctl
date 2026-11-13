package layout

import (
	"sort"
	"testing"
)

func TestBuildK86(t *testing.T) {
	placed, extras := Build(SampleK86())
	if len(placed) != len(tkl) {
		t.Fatalf("placed %d keys, want all %d TKL positions", len(placed), len(tkl))
	}
	bySlot := map[int]Key{}
	for _, k := range placed {
		bySlot[k.Slot] = k
	}
	// Spot checks against the matrix (slots run down the columns, 6 each).
	for slot, name := range map[int]string{0: "Esc", 4: "LShift", 41: "Space", 65: "Fn", 87: "Pause", 88: "Up", 95: "Right"} {
		if bySlot[slot].Name != name {
			t.Errorf("slot %d placed as %q, want %q", slot, bySlot[slot].Name, name)
		}
	}
	var ex []int
	for _, k := range extras {
		ex = append(ex, k.Slot)
	}
	sort.Ints(ex)
	// ISO keys (10, 75) and the knob (78 press, 96/97 turn) have no ANSI position.
	want := []int{10, 75, 78, 96, 97}
	if len(ex) != len(want) {
		t.Fatalf("extras %v, want %v", ex, want)
	}
	for i := range want {
		if ex[i] != want[i] {
			t.Fatalf("extras %v, want %v", ex, want)
		}
	}
}

func TestGeometryFits(t *testing.T) {
	for name, g := range tkl {
		if g.x < 0 || g.x+g.w > Width+1e-9 || g.y < 0 || g.y+1 > Height+1e-9 {
			t.Errorf("%s at %+v outside %vx%v", name, g, Width, Height)
		}
	}
}
