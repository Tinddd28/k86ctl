package main

import (
	"errors"
	"flag"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Tinddd28/k86ctl/internal/device"
	"github.com/Tinddd28/k86ctl/internal/keystate"
	"github.com/Tinddd28/k86ctl/internal/layout"
	"github.com/Tinddd28/k86ctl/internal/proto"
)

// keyNames maps lower-case key names from the board's base layer (profile 0)
// to matrix slots, so colours can be addressed as "esc" or "f1".
func keyNames(d *device.Device) (map[string]int, [proto.KeymapSlots]string, error) {
	var labels [proto.KeymapSlots]string
	l, err := d.ReadLayer(false, 0)
	if err != nil {
		return nil, labels, fmt.Errorf("read keymap for key names: %w", err)
	}
	names := map[string]int{}
	for i := 0; i < proto.KeymapSlots; i++ {
		s := l.Slot(i)
		labels[i] = layout.SlotName(s)
		if labels[i] == "" {
			continue
		}
		key := strings.ToLower(labels[i])
		if _, dup := names[key]; !dup {
			names[key] = i
		}
	}
	return names, labels, nil
}

// resolveKey accepts a key name from the keymap or a slot as "sN".
func resolveKey(names map[string]int, key string) (int, error) {
	k := strings.ToLower(key)
	if n, ok := strings.CutPrefix(k, "s"); ok {
		if v, err := strconv.Atoi(n); err == nil {
			if v < 0 || v >= proto.KeymapSlots {
				return 0, fmt.Errorf("slot %d out of range", v)
			}
			return v, nil
		}
	}
	if v, ok := names[k]; ok {
		return v, nil
	}
	return 0, fmt.Errorf("unknown key %q (use a name from `k86ctl keymap get` or sN for a slot)", key)
}

type keyAssign struct {
	key string
	rgb [3]byte
}

func cmdKeys(devPath string, gen proto.Generation, args []string) error {
	if len(args) == 0 {
		return errors.New("keys: want show or set")
	}
	switch args[0] {
	case "show":
		if len(args) > 1 {
			return fmt.Errorf("keys show: unexpected argument %q", args[1])
		}
		return withDevice(devPath, gen, keysShow)
	case "set":
		return keysSet(devPath, gen, args[1:])
	}
	return fmt.Errorf("keys: unknown command %q", args[0])
}

func keysShow(d *device.Device) error {
	id, _, err := d.Detect()
	if err != nil {
		return err
	}
	path, err := keystate.Path(id.ID)
	if err != nil {
		return err
	}
	st, ok, err := keystate.Load(path)
	if err != nil {
		return err
	}
	k := st.Colors
	if !ok {
		fmt.Printf("no pattern saved yet (%s); the keyboard cannot report its own\n", path)
		return nil
	}
	_, labels, err := keyNames(d)
	if err != nil {
		return err
	}
	fmt.Printf("saved pattern, written %s (%s):\n", st.Written.Local().Format("2006-01-02 15:04:05"), path)
	printKeyColors(&k, labels)
	return nil
}

func printKeyColors(k *proto.KeyColors, labels [proto.KeymapSlots]string) {
	for i := 0; i < proto.KeymapSlots; i++ {
		r, g, b := k.Get(i)
		if r == 0 && g == 0 && b == 0 && labels[i] == "" {
			continue
		}
		fmt.Printf("  s%-3d %-12s #%02x%02x%02x\n", i, labels[i], r, g, b)
	}
}

func keysSet(devPath string, gen proto.Generation, args []string) error {
	fs := flag.NewFlagSet("keys set", flag.ContinueOnError)
	dry := fs.Bool("n", false, "dry run: show the result, write nothing")
	fill := fs.String("fill", "", "start from this colour on every key instead of the saved pattern")
	activate := fs.Bool("activate", false, "switch the main lighting to mode 13 (per-key) afterwards")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var assigns []keyAssign
	for _, a := range fs.Args() {
		key, col, ok := strings.Cut(a, "=")
		if !ok || key == "" {
			return fmt.Errorf("keys set: %q: want KEY=#rrggbb", a)
		}
		c, err := parseHexColour(col)
		if err != nil {
			return err
		}
		assigns = append(assigns, keyAssign{key, [3]byte{c.R, c.G, c.B}})
	}
	var fillRGB *[3]byte
	if *fill != "" {
		c, err := parseHexColour(*fill)
		if err != nil {
			return err
		}
		fillRGB = &[3]byte{c.R, c.G, c.B}
	}
	if len(assigns) == 0 && fillRGB == nil && !*activate {
		return errors.New("keys set: nothing to change")
	}

	return withDevice(devPath, gen, func(d *device.Device) error {
		id, _, err := d.Detect()
		if err != nil {
			return err
		}
		path, err := keystate.Path(id.ID)
		if err != nil {
			return err
		}
		st, saved, err := keystate.Load(path)
		if err != nil {
			return err
		}
		cur := st.Colors
		names, labels, err := keyNames(d)
		if err != nil {
			return err
		}

		next := cur
		if fillRGB != nil {
			for i := 0; i < proto.KeymapSlots; i++ {
				next.Set(i, fillRGB[0], fillRGB[1], fillRGB[2])
			}
		} else if !saved {
			fmt.Println("no saved pattern: starting from black (the keyboard cannot report its own)")
		}
		slots := map[int]bool{}
		for _, a := range assigns {
			s, err := resolveKey(names, a.key)
			if err != nil {
				return err
			}
			next.Set(s, a.rgb[0], a.rgb[1], a.rgb[2])
			slots[s] = true
		}
		// List keys that change, plus every assigned key (useful without a saved pattern).
		var changed []int
		for i := 0; i < proto.KeymapSlots; i++ {
			r0, g0, b0 := cur.Get(i)
			r1, g1, b1 := next.Get(i)
			if slots[i] || (fillRGB == nil && (r0 != r1 || g0 != g1 || b0 != b1)) {
				changed = append(changed, i)
			}
		}
		for _, i := range changed {
			r, g, b := next.Get(i)
			fmt.Printf("  s%-3d %-12s -> #%02x%02x%02x\n", i, labels[i], r, g, b)
		}
		needWrite := !saved || next != cur
		if fillRGB != nil {
			fmt.Printf("fill: every key #%02x%02x%02x\n", fillRGB[0], fillRGB[1], fillRGB[2])
		}
		if *dry {
			fmt.Printf("dry run: would write %d pages to flash: %v; nothing sent\n", proto.KeyColorPages, needWrite)
			return nil
		}

		if needWrite {
			if wait := device.FlashCooldown - time.Since(st.Written); saved && wait > 0 {
				fmt.Printf("waiting %s since the last flash write\n", wait.Round(100*time.Millisecond))
				time.Sleep(wait)
			}
			if err := d.SetKeyColors(&next); err != nil {
				return err
			}
			if err := keystate.Save(path, keystate.State{DeviceID: id.ID, Colors: next, Written: time.Now()}); err != nil {
				return fmt.Errorf("written to the keyboard, but saving %s failed: %w", path, err)
			}
			fmt.Printf("written: %d pages; saved to %s\n", proto.KeyColorPages, path)
		} else {
			fmt.Println("pattern unchanged: nothing written")
		}

		if *activate {
			res, err := d.SetLighting(proto.MainZone, proto.PerKeyLighting, false)
			if err != nil {
				return fmt.Errorf("switch to mode 13: %w", err)
			}
			if res.Written {
				fmt.Println("lighting switched to mode 13 (per-key)")
			} else {
				fmt.Println("lighting already in mode 13")
			}
		}
		return nil
	})
}
