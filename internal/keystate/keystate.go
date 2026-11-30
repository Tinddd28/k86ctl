// Package keystate keeps the last per-key colour pattern written to a board.
// The keyboard cannot report it (GET 0x8C does not reflect writes), so the
// host is the only source of truth. It also records when the pattern was
// written, to keep flash writes at least device.FlashCooldown apart.
package keystate

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Tinddd28/k86ctl/internal/proto"
)

type State struct {
	DeviceID uint32
	Colors   proto.KeyColors
	Written  time.Time
}

type fileFormat struct {
	DeviceID uint32    `json:"deviceId"`
	Colors   string    `json:"colors"` // hex, 384 bytes
	Written  time.Time `json:"written"`
}

// Path is $XDG_STATE_HOME/k86ctl/keycolors-<id>.json (~/.local/state by default).
func Path(id uint32) (string, error) {
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(dir, "k86ctl", fmt.Sprintf("keycolors-%d.json", id)), nil
}

// Load reads a saved state; ok is false when there is none.
func Load(path string) (st State, ok bool, err error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return st, false, nil
	}
	if err != nil {
		return st, false, err
	}
	var f fileFormat
	if err := json.Unmarshal(b, &f); err != nil {
		return st, false, fmt.Errorf("%s: %w", path, err)
	}
	raw, err := hex.DecodeString(f.Colors)
	if err != nil || len(raw) != proto.KeyColorBytes {
		return st, false, fmt.Errorf("%s: colors must be %d hex bytes", path, proto.KeyColorBytes)
	}
	st.DeviceID, st.Written = f.DeviceID, f.Written
	copy(st.Colors[:], raw)
	return st, true, nil
}

// Save writes the state atomically.
func Save(path string, st State) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(fileFormat{st.DeviceID, hex.EncodeToString(st.Colors[:]), st.Written}, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
