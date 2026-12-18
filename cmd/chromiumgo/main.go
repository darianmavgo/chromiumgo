// Command chromiumgo is the headless shell for this engine
// (Chromium's content_shell, without a window).
//
//	chromiumgo render <url-or-path> -o out.png [--width 800] [--profile dir]
//	chromiumgo config get <key> [--profile dir]
//	chromiumgo config set <key> <value> [--profile dir]
package main

import (
	"context"
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/darianmavgo/chromiumgo/content"
	"github.com/darianmavgo/chromiumgo/net/fetch"
	profilepkg "github.com/darianmavgo/chromiumgo/profiles"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "render":
		os.Exit(runRender(os.Args[2:]))
	case "config":
		os.Exit(runConfig(os.Args[2:]))
	case "user-agent", "ua":
		os.Exit(runUserAgent(os.Args[2:]))
	case "-h", "--help", "help":
		usage()
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `chromiumgo — pure-Go browser engine (headless)

  chromiumgo render <url-or-path> -o out.png [--width N] [--user-agent UA] [--profile dir]
  chromiumgo user-agent [--profile dir]
  chromiumgo user-agent set <preset-or-string> [--profile dir]
  chromiumgo user-agent reset [--profile dir]
  chromiumgo user-agent presets
  chromiumgo config get <key> [--profile dir]
  chromiumgo config set <key> <value> [--profile dir]
  chromiumgo config unset <key> [--profile dir]
  chromiumgo config list [--profile dir]

The profile directory holds chromiumgo.db (settings, files, HTTP cache).
Default profile: $CHROMIUMGO_PROFILE or ~/.chromiumgo.
User-Agent override env var: $CHROMIUMGO_USER_AGENT (accepts preset names or a full UA string).
`)
}

func runRender(args []string) int {
	fs := flag.NewFlagSet("render", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	out := fs.String("o", "", "output PNG path")
	width := fs.Float64("width", 0, "layout width in CSS pixels (0: profile or 800)")
	profile := fs.String("profile", "", "profile directory")
	userAgent := fs.String("user-agent", "", "User-Agent preset name or custom string (overrides profile/env)")
	noJS := fs.Bool("no-js", false, "disable JavaScript execution")
	settle := fs.Duration("settle", 0, "virtual clock settle time for page scripts (e.g. 200ms)")
	flags, pos := splitFlags(args, []string{"o", "width", "profile", "user-agent", "settle"}, []string{"no-js"})
	if err := fs.Parse(flags); err != nil {
		return 2
	}
	if len(pos) != 1 || *out == "" {
		usage()
		return 2
	}
	ctx := context.Background()
	prof, err := profilepkg.Open(ctx, profilepkg.Dir(*profile))
	if err != nil {
		fmt.Fprintf(os.Stderr, "chromiumgo: %v\n", err)
		return 1
	}
	defer prof.Close()
	st := prof.Store

	vw := *width
	if vw <= 0 {
		if v, ok, _ := st.Get(ctx, "viewport_width"); ok {
			if n, err := strconv.ParseFloat(v, 64); err == nil && n > 0 {
				vw = n
			}
		}
	}
	f := prof.Fetcher
	if strings.TrimSpace(*userAgent) != "" {
		f.SetUserAgent(*userAgent)
	}
	res, err := content.Render(ctx, pos[0], content.Options{
		ViewportWidth: vw,
		Fetcher:       f,
		NoJS:          *noJS,
		Settle:        *settle,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "chromiumgo: %v\n", err)
		return 1
	}
	for _, w := range res.Warnings {
		fmt.Fprintf(os.Stderr, "chromiumgo: %s\n", w)
	}
	if err := writePNG(*out, res.Image); err != nil {
		fmt.Fprintf(os.Stderr, "chromiumgo: %v\n", err)
		return 1
	}
	fmt.Printf("wrote %s (%dx%d)\n", *out, res.Image.Bounds().Dx(), res.Image.Bounds().Dy())
	return 0
}

func runConfig(args []string) int {
	if len(args) < 1 {
		usage()
		return 2
	}
	cmd := args[0]
	rest := args[1:]
	fs := flag.NewFlagSet("config", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	profile := fs.String("profile", "", "profile directory")
	flags, pos := splitFlags(rest, []string{"profile"}, nil)
	if err := fs.Parse(flags); err != nil {
		return 2
	}
	ctx := context.Background()
	prof, err := profilepkg.Open(ctx, profilepkg.Dir(*profile))
	if err != nil {
		fmt.Fprintf(os.Stderr, "chromiumgo: %v\n", err)
		return 1
	}
	defer prof.Close()
	st := prof.Store
	switch cmd {
	case "get":
		if len(pos) != 1 {
			usage()
			return 2
		}
		v, ok, err := st.Get(ctx, pos[0])
		if err != nil {
			fmt.Fprintf(os.Stderr, "chromiumgo: %v\n", err)
			return 1
		}
		if !ok {
			fmt.Fprintf(os.Stderr, "chromiumgo: no setting %q\n", pos[0])
			return 1
		}
		fmt.Println(v)
	case "set":
		if len(pos) != 2 {
			usage()
			return 2
		}
		val := pos[1]
		if pos[0] == profilepkg.SettingUserAgent {
			val = fetch.ResolveUserAgent(val)
		}
		if err := st.Set(ctx, pos[0], val); err != nil {
			fmt.Fprintf(os.Stderr, "chromiumgo: %v\n", err)
			return 1
		}
	case "unset", "delete":
		if len(pos) != 1 {
			usage()
			return 2
		}
		if err := st.Delete(ctx, pos[0]); err != nil {
			fmt.Fprintf(os.Stderr, "chromiumgo: %v\n", err)
			return 1
		}
	case "list":
		keys, err := st.Keys(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "chromiumgo: %v\n", err)
			return 1
		}
		for _, k := range keys {
			v, ok, err := st.Get(ctx, k)
			if err != nil {
				fmt.Fprintf(os.Stderr, "chromiumgo: %v\n", err)
				return 1
			}
			if ok {
				fmt.Printf("%s=%s\n", k, v)
			}
		}
	default:
		usage()
		return 2
	}
	return 0
}

func runUserAgent(args []string) int {
	fs := flag.NewFlagSet("user-agent", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	profile := fs.String("profile", "", "profile directory")
	flags, pos := splitFlags(args, []string{"profile"}, nil)
	if err := fs.Parse(flags); err != nil {
		return 2
	}
	if len(pos) > 0 && pos[0] == "presets" {
		for _, p := range fetch.UserAgentPresets() {
			fmt.Printf("%-14s %-22s %s\n", p.ID, p.Label, p.Value)
		}
		return 0
	}
	ctx := context.Background()
	prof, err := profilepkg.Open(ctx, profilepkg.Dir(*profile))
	if err != nil {
		fmt.Fprintf(os.Stderr, "chromiumgo: %v\n", err)
		return 1
	}
	defer prof.Close()

	if len(pos) == 0 || pos[0] == "get" {
		fmt.Println(prof.UserAgent())
		return 0
	}
	switch pos[0] {
	case "set":
		if len(pos) < 2 {
			usage()
			return 2
		}
		raw := strings.Join(pos[1:], " ")
		ua, err := prof.SetUserAgent(ctx, raw)
		if err != nil {
			fmt.Fprintf(os.Stderr, "chromiumgo: %v\n", err)
			return 1
		}
		fmt.Println(ua)
	case "reset", "unset":
		ua, err := prof.SetUserAgent(ctx, "")
		if err != nil {
			fmt.Fprintf(os.Stderr, "chromiumgo: %v\n", err)
			return 1
		}
		fmt.Println(ua)
	default:
		usage()
		return 2
	}
	return 0
}

// splitFlags pulls known flags (and their values) out of args so they may
// appear before or after positional arguments.
func splitFlags(args, valueNames, boolNames []string) (flags, pos []string) {
	valKnown := map[string]bool{}
	for _, n := range valueNames {
		valKnown[n] = true
	}
	boolKnown := map[string]bool{}
	for _, n := range boolNames {
		boolKnown[n] = true
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		name := strings.TrimLeft(a, "-")
		if cut, _, ok := strings.Cut(name, "="); ok {
			name = cut
		}
		if strings.HasPrefix(a, "-") && boolKnown[name] {
			flags = append(flags, a)
			continue
		}
		if strings.HasPrefix(a, "-") && valKnown[name] {
			flags = append(flags, a)
			if !strings.Contains(a, "=") && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		pos = append(pos, a)
	}
	return flags, pos
}

func writePNG(path string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil && filepath.Dir(path) != "." {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}
