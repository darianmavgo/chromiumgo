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
	"github.com/darianmavgo/chromiumgo/net/cache"
	"github.com/darianmavgo/chromiumgo/net/fetch"
	"github.com/darianmavgo/chromiumgo/store"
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
	case "-h", "--help", "help":
		usage()
	default:
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `chromiumgo — pure-Go browser engine (headless)

  chromiumgo render <url-or-path> -o out.png [--width N] [--profile dir]
  chromiumgo config get <key> [--profile dir]
  chromiumgo config set <key> <value> [--profile dir]

The profile directory holds chromiumgo.db (settings, files, HTTP cache).
Default profile: $CHROMIUMGO_PROFILE or ~/.chromiumgo.
`)
}

func runRender(args []string) int {
	fs := flag.NewFlagSet("render", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	out := fs.String("o", "", "output PNG path")
	width := fs.Float64("width", 0, "layout width in CSS pixels (0: profile or 800)")
	profile := fs.String("profile", "", "profile directory")
	flags, pos := splitFlags(args, []string{"o", "width", "profile"})
	if err := fs.Parse(flags); err != nil {
		return 2
	}
	if len(pos) != 1 || *out == "" {
		usage()
		return 2
	}
	ctx := context.Background()
	dir := profileDir(*profile)
	st, c, err := openProfile(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "chromiumgo: %v\n", err)
		return 1
	}
	defer st.Close()

	vw := *width
	if vw <= 0 {
		if v, ok, _ := st.Get(ctx, "viewport_width"); ok {
			if n, err := strconv.ParseFloat(v, 64); err == nil && n > 0 {
				vw = n
			}
		}
	}
	f := fetch.New()
	f.Cache = c
	if ua, ok, _ := st.Get(ctx, "user_agent"); ok && ua != "" {
		f.UserAgent = ua
	}
	if v, ok, _ := st.Get(ctx, "cache.max_bytes"); ok {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			c.MaxBytes = n
		}
	}
	res, err := content.Render(ctx, pos[0], content.Options{ViewportWidth: vw, Fetcher: f})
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
	flags, pos := splitFlags(rest, []string{"profile"})
	if err := fs.Parse(flags); err != nil {
		return 2
	}
	st, _, err := openProfile(profileDir(*profile))
	if err != nil {
		fmt.Fprintf(os.Stderr, "chromiumgo: %v\n", err)
		return 1
	}
	defer st.Close()
	ctx := context.Background()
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
		if err := st.Set(ctx, pos[0], pos[1]); err != nil {
			fmt.Fprintf(os.Stderr, "chromiumgo: %v\n", err)
			return 1
		}
	default:
		usage()
		return 2
	}
	return 0
}

// splitFlags pulls known flags (and their values) out of args so they may
// appear before or after positional arguments.
func splitFlags(args, names []string) (flags, pos []string) {
	known := map[string]bool{}
	for _, n := range names {
		known[n] = true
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
		if strings.HasPrefix(a, "-") && known[name] {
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

func profileDir(flag string) string {
	if flag != "" {
		return flag
	}
	if p := os.Getenv("CHROMIUMGO_PROFILE"); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ".chromiumgo"
	}
	return filepath.Join(home, ".chromiumgo")
}

func openProfile(dir string) (*store.Store, *cache.Cache, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, nil, err
	}
	st, err := store.Open(filepath.Join(dir, "chromiumgo.db"))
	if err != nil {
		return nil, nil, err
	}
	c, err := cache.Open(st.DB())
	if err != nil {
		st.Close()
		return nil, nil, err
	}
	return st, c, nil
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
