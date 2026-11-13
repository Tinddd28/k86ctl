package main

import (
	"encoding/hex"
	"path/filepath"
	"testing"
	"time"

	"keyboard-soft/internal/proto"
)

func TestKeyStateRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "k86ctl", "keycolors-1168.json")
	if _, _, ok, err := loadKeyState(path); ok || err != nil {
		t.Fatalf("missing file: ok %v err %v", ok, err)
	}
	var k proto.KeyColors
	k.Set(65, 1, 2, 3)
	now := time.Now().Round(time.Second)
	st := keyState{DeviceID: 1168, Colors: hex.EncodeToString(k[:]), Written: now}
	if err := saveKeyState(path, st); err != nil {
		t.Fatal(err)
	}
	got, st2, ok, err := loadKeyState(path)
	if err != nil || !ok || got != k || !st2.Written.Equal(now) {
		t.Fatalf("round trip: ok %v err %v", ok, err)
	}
}

func TestResolveKey(t *testing.T) {
	names := map[string]int{"esc": 0, "f1": 6, "space": 40}
	for in, want := range map[string]int{"Esc": 0, "F1": 6, "space": 40, "s65": 65, "S3": 3} {
		got, err := resolveKey(names, in)
		if err != nil || got != want {
			t.Errorf("%s: got %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"s128", "nope", "s-1"} {
		if _, err := resolveKey(names, bad); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}
