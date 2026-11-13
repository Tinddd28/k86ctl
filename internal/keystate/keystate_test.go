package keystate

import (
	"path/filepath"
	"testing"
	"time"
)

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "k86ctl", "keycolors-1168.json")
	if _, ok, err := Load(path); ok || err != nil {
		t.Fatalf("missing file: ok %v err %v", ok, err)
	}
	st := State{DeviceID: 1168, Written: time.Now().Round(time.Second)}
	st.Colors.Set(65, 1, 2, 3)
	if err := Save(path, st); err != nil {
		t.Fatal(err)
	}
	got, ok, err := Load(path)
	if err != nil || !ok || got.Colors != st.Colors || !got.Written.Equal(st.Written) || got.DeviceID != 1168 {
		t.Fatalf("round trip: %+v ok %v err %v", got.DeviceID, ok, err)
	}
}

func TestPathHonoursXDG(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/x")
	p, err := Path(7)
	if err != nil || p != "/x/k86ctl/keycolors-7.json" {
		t.Fatalf("%s %v", p, err)
	}
}
