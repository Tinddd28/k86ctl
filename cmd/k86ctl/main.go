// k86ctl configures the Attack Shark K86 over hidraw. Read-only for now.
package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"os"
	"strings"
	"time"

	"github.com/Tinddd28/k86ctl/internal/device"
	"github.com/Tinddd28/k86ctl/internal/hid"
	"github.com/Tinddd28/k86ctl/internal/proto"
	"github.com/Tinddd28/k86ctl/internal/screen"
	"github.com/Tinddd28/k86ctl/internal/tui"
)

const usage = `usage: k86ctl [-dev /dev/hidrawN] [-gen yc500|gen2] <command>
       k86ctl -tui [-dev /dev/hidrawN]     interactive terminal UI

commands:
  list        show K86 hidraw nodes (sysfs only, no I/O to the keyboard)
  info        identify (0x8F) and firmware revision (0x80)
  light get   main (0x87) and side (0x88) lighting
  light set [-zone main|side] [-n] [-mode N] [-speed 0..5] [-brightness 0..4] [-color NAME|#rrggbb|rainbow]
              write lighting: main 0x07 (modes 1..24) or side 0x08 (0 off, 1 static, 2 breathing,
              3 neon, 4 wave, 5 snake); yc500 only; unspecified fields keep their current value.
              Speed is the raw wire value 0..4 (5 freezes the animation). main: 0 is the fastest;
              side: 4 is the fastest. -n prints the packet without sending it.
              Colour names: red orange yellow green cyan blue magenta.
  keys show   per-key colours last written by k86ctl (the keyboard cannot report them)
  keys set [-n] [-fill #rrggbb] [-activate] [KEY=#rrggbb ...]
              per-key colours (0x0C, 7 pages to flash). KEY is a name from the keymap (esc, f1, a,
              space...) or sN for a slot. Unlisted keys keep the saved pattern. -activate switches
              the lighting to mode 13, which shows them. At most one write per 10 s.
  keymap get [-profile 0..2] [-fn] [-all] [-compare EXPORT.sharkfin.json]
              read keymap layers (0x89 base, 0x90 Fn; read-only). Slots run down the columns,
              6 rows each. -compare checks the read against a sharkfin export.
  screen upload [-slot 0..4] [-fit contain|cover|stretch] [-n] [-preview out.png] IMAGE
              upload a still picture (PNG/JPEG/GIF first frame) to a screen slot (0xA5/0x25).
              Writes the display flash, ~15 s. -n converts and writes the preview without
              touching the keyboard.
  screen clear [-slot 0..4] [-color #rrggbb] [-n] [-preview out.png]
              overwrite a slot with a solid colour. The default, all black, frees the slot: the K86
              drops it from the knob menu (verified). 0x2C is never used: it wipes all slots.
  time sync [-n]
              set the screen clock to the current local time (0x28). Write-only: check the screen.
`

func main() {
	devPath := flag.String("dev", "", "hidraw node (default: auto-detect the configuration interface)")
	genFlag := flag.String("gen", "", "firmware generation: yc500 or gen2 (default: unknown)")
	tuiFlag := flag.Bool("tui", false, "start the interactive terminal UI")
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	flag.Parse()

	gen, err := proto.ParseGeneration(*genFlag)
	if err != nil {
		fail(err)
	}
	args := flag.Args()
	if *tuiFlag {
		if len(args) > 0 {
			fail(fmt.Errorf("-tui takes no command (got %q)", args[0]))
		}
		if err := tui.Run(*devPath); err != nil {
			fail(err)
		}
		return
	}
	if len(args) == 0 {
		flag.Usage()
		os.Exit(2)
	}
	switch {
	case len(args) == 1 && args[0] == "list":
		err = cmdList()
	case len(args) == 1 && args[0] == "info":
		err = withDevice(*devPath, gen, cmdInfo)
	case len(args) == 2 && args[0] == "light" && args[1] == "get":
		err = withDevice(*devPath, gen, cmdLightGet)
	case len(args) >= 2 && args[0] == "time" && args[1] == "sync":
		var sync func(*device.Device) error
		if sync, err = parseTimeSync(args[2:]); err == nil {
			err = withDevice(*devPath, gen, sync)
		}
	case len(args) >= 1 && args[0] == "keys":
		err = cmdKeys(*devPath, gen, args[1:])
	case len(args) >= 2 && args[0] == "keymap" && args[1] == "get":
		err = cmdKeymapGet(*devPath, gen, args[2:])
	case len(args) >= 2 && args[0] == "screen" && args[1] == "upload":
		err = cmdScreenUpload(*devPath, gen, args[2:], false)
	case len(args) >= 2 && args[0] == "screen" && args[1] == "clear":
		err = cmdScreenUpload(*devPath, gen, args[2:], true)
	case len(args) >= 2 && args[0] == "light" && args[1] == "set":
		var set func(*device.Device) error
		if set, err = parseLightSet(args[2:]); err == nil {
			err = withDevice(*devPath, gen, set)
		}
	default:
		flag.Usage()
		os.Exit(2)
	}
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "k86ctl:", err)
	os.Exit(1)
}

func withDevice(path string, gen proto.Generation, f func(*device.Device) error) error {
	d, err := device.Open(path, gen)
	if err != nil {
		return err
	}
	defer d.Close()
	return f(d)
}

func cmdList() error {
	nodes, err := hid.List()
	if err != nil {
		return err
	}
	if len(nodes) == 0 {
		fmt.Println("no devices with vendor 3151 found")
		return nil
	}
	for _, n := range nodes {
		role := ""
		switch {
		case n.ProductID == hid.BootloaderPID:
			role = "  BOOTLOADER MODE"
		case n.IsConfig():
			role = "  <- configuration"
		}
		fmt.Printf("%-10s %04x:%04x  if%d  %s%s\n", n.DevPath, n.VendorID, n.ProductID, n.Interface(), n.HIDName, role)
		for _, c := range n.Collections {
			fmt.Printf("    usage %04x:%04x  in=%v out=%v feature=%v\n", c.UsagePage, c.Usage, c.Input, c.Output, c.Feature)
		}
	}
	return nil
}

func cmdInfo(d *device.Device) error {
	id, board, err := d.Detect()
	printRaw("identify 0x8F", id.Raw)
	fmt.Printf("  id            %d (0x%x)\n", id.ID, id.ID)
	if err != nil {
		return err
	}
	fmt.Printf("  board         %s\n  generation    %s\n", board.Name, board.Gen)
	// Gen2Revision is not printed: on this K86 reply bytes 7..8 echo the request (byte 7 = its checksum).

	r, err := d.Revision()
	printRaw("revision 0x80", r)
	if err != nil {
		return err
	}
	if rev, err := proto.ParseRevisionYC500(r); err == nil {
		fmt.Printf("  yc500 revision 0x%04x (all zeros is typical for gen2)\n", rev)
	}
	return nil
}

func cmdLightGet(d *device.Device) error {
	for _, z := range []proto.Zone{proto.MainZone, proto.SideZone} {
		l, raw, err := d.Lighting(z)
		printRaw(fmt.Sprintf("%s lighting 0x%02x", z.Name, z.GetOp), raw)
		var stale *device.ErrStale
		if errors.As(err, &stale) {
			fmt.Println("  ", err)
			continue
		}
		if err != nil {
			return err
		}
		printLighting(" ", z, l)
	}
	return nil
}

func parseLightSet(args []string) (func(*device.Device) error, error) {
	fs := flag.NewFlagSet("light set", flag.ContinueOnError)
	zoneName := fs.String("zone", "main", "main or side")
	dry := fs.Bool("n", false, "dry run: print the packet, send nothing")
	mode := fs.Int("mode", -1, "lighting mode")
	speed := fs.Int("speed", -1, "wire speed (main: 0 fastest, side: 4 fastest)")
	bright := fs.Int("brightness", -1, "brightness 0..4")
	colour := fs.String("color", "", "preset name, rainbow or #rrggbb")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() > 0 {
		return nil, fmt.Errorf("light set: unexpected argument %q", fs.Arg(0))
	}
	zone, err := proto.ZoneByName(*zoneName)
	if err != nil {
		return nil, err
	}
	if *mode < 0 && *speed < 0 && *bright < 0 && *colour == "" {
		return nil, errors.New("light set: nothing to change")
	}
	for _, v := range []struct {
		name string
		val  int
	}{{"mode", *mode}, {"speed", *speed}, {"brightness", *bright}} {
		if v.val > 255 {
			return nil, fmt.Errorf("light set: %s %d out of range", v.name, v.val)
		}
	}
	var (
		flags, r, g, b byte
		hasRGB         bool
	)
	if *colour != "" {
		var err error
		if flags, r, g, b, hasRGB, err = proto.ParseColour(*colour); err != nil {
			return nil, err
		}
	}
	if zone.SetOp == proto.OpSetLighting && *colour != "" && *mode == proto.PerKeyMode {
		return nil, errors.New("light set: mode 13 shows the per-key colours; set them with `keys set`")
	}
	change := func(l proto.Lighting) proto.Lighting {
		if *mode >= 0 {
			l.Mode = byte(*mode)
		}
		if *speed >= 0 {
			l.WireSpeed = byte(*speed)
		}
		if *bright >= 0 {
			l.Brightness = byte(*bright)
		}
		if *colour != "" {
			l.Flags = flags
			if hasRGB {
				l.R, l.G, l.B = r, g, b
			}
		}
		return l
	}
	return func(d *device.Device) error {
		_, board, err := d.Detect()
		if err != nil {
			return err
		}
		fmt.Printf("board: %s, generation %s\n", board.Name, board.Gen)
		if zone.SetOp == proto.OpSetLighting && *colour != "" && *mode < 0 {
			if cur, _, err := d.Lighting(zone); err == nil && cur.Mode == proto.PerKeyMode {
				return errors.New("light set: the lighting is in mode 13 (per-key); pass -mode to leave it, or use `keys set`")
			}
		}
		res, err := d.SetLighting(zone, change, *dry)
		printLighting("before", zone, res.Before)
		if res.Packet != (proto.Packet{}) {
			fmt.Printf("packet 0x%02x:\n  %s\n", zone.SetOp, hex.EncodeToString(res.Packet[:16]))
		}
		switch {
		case err != nil && !res.Written:
			return err
		case *dry:
			fmt.Println("dry run: nothing sent")
			return nil
		case !res.Written:
			fmt.Println("already set: nothing written")
			return nil
		}
		// On K86 the GET after SET 0x07 returns the previous 0x87 reply: not an acknowledgement.
		fmt.Printf("reply after SET (stale, not an ack):\n  %s\n", hex.EncodeToString(res.WriteReply[:16]))
		printLighting("after ", zone, res.After)
		if err != nil {
			return err
		}
		fmt.Println("verified: readback matches")
		return nil
	}, nil
}

// cmdScreenUpload uploads an image file, or with clear a solid colour frame.
// There is no erase command we may use (0x2C wipes the display flash), so
// "clear" overwrites the slot with a uniform picture.
func cmdKeymapGet(devPath string, gen proto.Generation, args []string) error {
	fs := flag.NewFlagSet("keymap get", flag.ContinueOnError)
	profile := fs.Int("profile", 0, "profile 0..2")
	fn := fs.Bool("fn", false, "read the Fn layer instead of the base layer")
	all := fs.Bool("all", false, "read base and Fn layers of every profile")
	compare := fs.String("compare", "", "sharkfin export to compare against")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("keymap get: unexpected argument %q", fs.Arg(0))
	}
	var ref *sharkfinExport
	if *compare != "" {
		var err error
		if ref, err = loadSharkfinExport(*compare); err != nil {
			return err
		}
	}
	type job struct {
		profile int
		fn      bool
	}
	var jobs []job
	return withDevice(devPath, gen, func(d *device.Device) error {
		_, board, err := d.Detect()
		if err != nil {
			return err
		}
		if *all {
			for p := 0; p < board.Profiles; p++ {
				jobs = append(jobs, job{p, false}, job{p, true})
			}
		} else {
			jobs = append(jobs, job{*profile, *fn})
		}
		mismatches := 0
		for _, j := range jobs {
			l, err := d.ReadLayer(j.fn, j.profile)
			if err != nil {
				return err
			}
			kind := "base"
			if j.fn {
				kind = "fn"
			}
			fmt.Printf("profile %d, %s layer:\n", j.profile, kind)
			if ref == nil {
				printLayer(&l)
				continue
			}
			want, err := ref.layer(j.fn, j.profile)
			if err != nil {
				return err
			}
			n := 0
			for i := 0; i < proto.KeymapSlots; i++ {
				got, exp := l.Slot(i), want.Slot(i)
				if got != exp {
					n++
					fmt.Printf("  slot %3d: board % x (%s), export % x (%s)\n", i, got[:], got, exp[:], exp)
				}
			}
			if n == 0 {
				fmt.Printf("  matches the export (%d slots)\n", proto.KeymapSlots)
			}
			mismatches += n
		}
		if ref != nil && mismatches > 0 {
			return fmt.Errorf("%d slots differ from the export", mismatches)
		}
		return nil
	})
}

func printLayer(l *proto.Layer) {
	for i := 0; i < proto.KeymapSlots; i++ {
		s := l.Slot(i)
		if s.IsZero() {
			continue
		}
		fmt.Printf("  slot %3d  col %2d row %d  % x  %s\n", i, i/6, i%6, s[:], s)
	}
}

// sharkfinExport is the part of a sharkfin JSON export we read.
type sharkfinExport struct {
	DeviceID uint32  `json:"deviceId"`
	Profiles [][]int `json:"profiles"`
	FnLayers [][]int `json:"fnLayers"`
}

func loadSharkfinExport(path string) (*sharkfinExport, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var e sharkfinExport
	if err := json.Unmarshal(b, &e); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &e, nil
}

func (e *sharkfinExport) layer(fn bool, profile int) (proto.Layer, error) {
	var l proto.Layer
	src := e.Profiles
	if fn {
		src = e.FnLayers
	}
	if profile >= len(src) || len(src[profile]) != proto.KeymapLayerLen {
		return l, fmt.Errorf("export has no %d-byte layer for profile %d", proto.KeymapLayerLen, profile)
	}
	for i, v := range src[profile] {
		if v < 0 || v > 255 {
			return l, fmt.Errorf("export: byte %d of profile %d is %d", i, profile, v)
		}
		l[i] = byte(v)
	}
	return l, nil
}

func cmdScreenUpload(devPath string, gen proto.Generation, args []string, clear bool) error {
	name := "screen upload"
	if clear {
		name = "screen clear"
	}
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	slot := fs.Int("slot", 0, "picture slot")
	fill := fs.String("color", "#000000", "screen clear: fill colour #rrggbb")
	fitName := fs.String("fit", "contain", "contain, cover or stretch")
	dry := fs.Bool("n", false, "dry run: convert only, do not open the keyboard")
	preview := fs.String("preview", "", "write the converted frame as PNG (decoded back from the wire bytes)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if clear && fs.NArg() != 0 {
		return errors.New("screen clear: takes no file")
	}
	if !clear && fs.NArg() != 1 {
		return errors.New("screen upload: need exactly one image file")
	}
	fit, err := screen.ParseFit(*fitName)
	if err != nil {
		return err
	}
	if *slot < 0 || *slot > 255 {
		return fmt.Errorf("screen upload: slot %d out of range", *slot)
	}
	var src image.Image
	if clear {
		c, err := parseHexColour(*fill)
		if err != nil {
			return err
		}
		px := image.NewRGBA(image.Rect(0, 0, 1, 1)) // image.Uniform has unbounded bounds: unscalable
		px.SetRGBA(0, 0, c)
		src = px
		fit = screen.Stretch
	} else if src, err = loadImage(fs.Arg(0)); err != nil {
		return err
	}

	// Geometry: from the board once identified; the dry run uses the K86 entry.
	convert := func(s proto.Screen) ([]byte, error) {
		data := screen.Encode(screen.Scale(src, s.W, s.H, fit))
		if *preview != "" {
			img, err := screen.Decode(data, s.W, s.H)
			if err != nil {
				return nil, err
			}
			if err := writePNG(*preview, img); err != nil {
				return nil, err
			}
			fmt.Printf("preview: %s\n", *preview)
		}
		return data, nil
	}

	if *dry {
		s := *proto.KnownBoards[1168].Screen
		data, err := convert(s)
		if err != nil {
			return err
		}
		ann, err := proto.ScreenAnnounce(s, byte(*slot), len(data))
		if err != nil {
			return err
		}
		pages, _ := proto.ScreenPages(byte(*slot), data)
		fmt.Printf("screen %dx%d, %d bytes, %d pages\nannounce 0xa5:\n  %s\nfirst page:\n  %s\n",
			s.W, s.H, len(data), len(pages), hex.EncodeToString(ann[:20]), hex.EncodeToString(pages[0][:16]))
		fmt.Println("dry run: keyboard not opened")
		return nil
	}

	return withDevice(devPath, gen, func(d *device.Device) error {
		_, board, err := d.Detect()
		if err != nil {
			return err
		}
		if board.Screen == nil {
			return fmt.Errorf("%s: no supported screen", board.Name)
		}
		data, err := convert(*board.Screen)
		if err != nil {
			return err
		}
		fmt.Printf("board: %s, screen %dx%d, slot %d\n", board.Name, board.Screen.W, board.Screen.H, *slot)
		res, err := d.UploadScreen(byte(*slot), data, func(sent, total int) {
			if sent%50 == 0 || sent == total {
				fmt.Printf("\rpages %d/%d", sent, total)
			}
		})
		if res.Sent > 0 {
			fmt.Println()
		}
		fmt.Printf("announce: %s\nreply (try %d): %s\n",
			hex.EncodeToString(res.Announce[:20]), res.Tries, hex.EncodeToString(res.AnnounceReply[:20]))
		if err != nil {
			return err
		}
		fmt.Printf("done: %d pages sent; no read-back exists, check the screen\n", res.Sent)
		return nil
	})
}

func parseHexColour(s string) (color.RGBA, error) {
	var v uint32
	h := strings.TrimPrefix(s, "#")
	if len(h) != 6 {
		return color.RGBA{}, fmt.Errorf("colour %q: want #rrggbb", s)
	}
	if _, err := fmt.Sscanf(h, "%06x", &v); err != nil {
		return color.RGBA{}, fmt.Errorf("colour %q: %v", s, err)
	}
	return color.RGBA{byte(v >> 16), byte(v >> 8), byte(v), 0xFF}, nil
}

func loadImage(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return img, nil
}

func writePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func parseTimeSync(args []string) (func(*device.Device) error, error) {
	fs := flag.NewFlagSet("time sync", flag.ContinueOnError)
	dry := fs.Bool("n", false, "dry run: print the packet, send nothing")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	if fs.NArg() > 0 {
		return nil, fmt.Errorf("time sync: unexpected argument %q", fs.Arg(0))
	}
	return func(d *device.Device) error {
		if _, _, err := d.Detect(); err != nil {
			return err
		}
		now := time.Now()
		p, err := d.SyncClock(now, *dry)
		if err != nil {
			return err
		}
		fmt.Printf("time:   %s\npacket 0x28:\n  %s\n", now.Format("2006-01-02 15:04:05 MST"), hex.EncodeToString(p[:16]))
		if *dry {
			fmt.Println("dry run: nothing sent")
		} else {
			fmt.Println("sent (no read command exists: check the clock on the screen)")
		}
		return nil
	}, nil
}

func printLighting(label string, z proto.Zone, l proto.Lighting) {
	fmt.Printf("%s: mode %d (%s), wire speed %d, brightness %d, option %d, flags %d, rgb #%02x%02x%02x -> %s\n",
		label, l.Mode, z.Modes[l.Mode], l.WireSpeed, l.Brightness, l.Option, l.Flags, l.R, l.G, l.B, l.ColourName())
}

func printRaw(name string, p proto.Packet) {
	fmt.Printf("%s:\n  %s\n  %s\n", name, hex.EncodeToString(p[:32]), hex.EncodeToString(p[32:]))
}
