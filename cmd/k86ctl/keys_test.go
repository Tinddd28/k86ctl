package main

import "testing"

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
