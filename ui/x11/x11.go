// Package x11 shows the browser in an X11 window, in pure Go (jezek/xgb).
// On Wayland desktops it runs through XWayland. It draws with PutImage
// (no shared memory) and translates key, button and resize events.
package x11

import (
	"errors"
	"fmt"
	"image"
	"os"
	"strconv"
	"strings"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"

	"github.com/darianmavgo/chromiumgo/browser"
)

// Event is one of Resize, KeyPress, Button, Motion, Expose or Closed.
type Event any

// Resize: the window is now W×H device pixels.
type Resize struct{ W, H int }

// KeyPress is a key press, already translated.
type KeyPress struct{ Key browser.Key }

// Button is a mouse button press: 1 left, 2 middle, 3 right, 4/5 wheel.
type Button struct{ X, Y, Button int }

// Motion: the pointer moved to (X, Y).
type Motion struct{ X, Y int }

// Expose: part of the window must be drawn again.
type Expose struct{}

// Closed: the window manager asked to close the window, or the connection ended.
type Closed struct{ Err error }

// Window is one top-level window.
type Window struct {
	conn   *xgb.Conn
	screen *xproto.ScreenInfo
	win    xproto.Window
	gc     xproto.Gcontext
	events chan Event

	wmDelete, wmProtocols, netWMName, utf8String xproto.Atom

	minCode  xproto.Keycode
	perCode  int
	keysyms  []xproto.Keysym
	maxBytes int
	buf      []byte
}

// Open connects to $DISPLAY and maps a w×h window.
func Open(title string, w, h int) (*Window, error) {
	if os.Getenv("DISPLAY") == "" {
		return nil, errors.New("x11: DISPLAY is not set")
	}
	conn, err := xgb.NewConn()
	if err != nil {
		return nil, fmt.Errorf("x11: %w", err)
	}
	setup := xproto.Setup(conn)
	scr := setup.DefaultScreen(conn)
	if scr.RootDepth != 24 && scr.RootDepth != 32 {
		conn.Close()
		return nil, fmt.Errorf("x11: root depth %d not supported (need 24 or 32)", scr.RootDepth)
	}
	x := &Window{conn: conn, screen: scr, events: make(chan Event, 64)}
	x.maxBytes = int(setup.MaximumRequestLength)*4 - 64

	if x.win, err = xproto.NewWindowId(conn); err != nil {
		conn.Close()
		return nil, err
	}
	mask := uint32(xproto.EventMaskExposure | xproto.EventMaskKeyPress | xproto.EventMaskButtonPress |
		xproto.EventMaskPointerMotion | xproto.EventMaskStructureNotify)
	err = xproto.CreateWindowChecked(conn, scr.RootDepth, x.win, scr.Root, 0, 0, uint16(w), uint16(h), 0,
		xproto.WindowClassInputOutput, scr.RootVisual,
		xproto.CwBackPixel|xproto.CwEventMask, []uint32{0xffffff, mask}).Check()
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("x11: create window: %w", err)
	}
	if x.gc, err = xproto.NewGcontextId(conn); err != nil {
		conn.Close()
		return nil, err
	}
	xproto.CreateGC(conn, x.gc, xproto.Drawable(x.win), 0, nil)

	x.wmProtocols = x.atom("WM_PROTOCOLS")
	x.wmDelete = x.atom("WM_DELETE_WINDOW")
	x.netWMName = x.atom("_NET_WM_NAME")
	x.utf8String = x.atom("UTF8_STRING")
	xproto.ChangeProperty(conn, xproto.PropModeReplace, x.win, x.wmProtocols, xproto.AtomAtom, 32, 1, atomBytes(x.wmDelete))
	class := "chromiumgo\x00ChromiumGo\x00"
	xproto.ChangeProperty(conn, xproto.PropModeReplace, x.win, xproto.AtomWmClass, xproto.AtomString, 8, uint32(len(class)), []byte(class))
	x.SetTitle(title)
	if err := x.loadKeymap(setup); err != nil {
		conn.Close()
		return nil, err
	}
	xproto.MapWindow(conn, x.win)
	go x.read()
	return x, nil
}

func (x *Window) atom(name string) xproto.Atom {
	r, err := xproto.InternAtom(x.conn, false, uint16(len(name)), name).Reply()
	if err != nil {
		return 0
	}
	return r.Atom
}

func atomBytes(a xproto.Atom) []byte {
	return []byte{byte(a), byte(a >> 8), byte(a >> 16), byte(a >> 24)}
}

// Events delivers input and window events.
func (x *Window) Events() <-chan Event { return x.events }

// SetTitle sets the window title.
func (x *Window) SetTitle(s string) {
	xproto.ChangeProperty(x.conn, xproto.PropModeReplace, x.win, x.netWMName, x.utf8String, 8, uint32(len(s)), []byte(s))
	xproto.ChangeProperty(x.conn, xproto.PropModeReplace, x.win, xproto.AtomWmName, xproto.AtomString, 8, uint32(len(s)), []byte(s))
}

// Close destroys the window and closes the connection.
func (x *Window) Close() {
	xproto.DestroyWindow(x.conn, x.win)
	x.conn.Close()
}

// Show draws img at the window's top-left corner.
func (x *Window) Show(img *image.NRGBA) {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return
	}
	rows := x.maxBytes / (w * 4)
	if rows < 1 {
		rows = 1
	}
	for y0 := 0; y0 < h; y0 += rows {
		n := min(rows, h-y0)
		need := w * 4 * n
		if cap(x.buf) < need {
			x.buf = make([]byte, need)
		}
		out := x.buf[:need]
		for y := 0; y < n; y++ {
			src := img.Pix[img.PixOffset(b.Min.X, b.Min.Y+y0+y):]
			dst := out[y*w*4:]
			for i := 0; i < w*4; i += 4 { // NRGBA (opaque) → BGRX, the 24/32-bit ZPixmap order
				dst[i], dst[i+1], dst[i+2], dst[i+3] = src[i+2], src[i+1], src[i], 0xff
			}
		}
		xproto.PutImage(x.conn, xproto.ImageFormatZPixmap, xproto.Drawable(x.win), x.gc,
			uint16(w), uint16(n), 0, int16(y0), 0, x.screen.RootDepth, out)
	}
	x.conn.Sync()
}

func (x *Window) send(e Event) { x.events <- e }

func (x *Window) read() {
	for {
		ev, err := x.conn.WaitForEvent()
		if ev == nil && err == nil {
			x.send(Closed{})
			return
		}
		if err != nil {
			continue // a reply error for a request we didn't check
		}
		switch e := ev.(type) {
		case xproto.ExposeEvent:
			if e.Count == 0 {
				x.send(Expose{})
			}
		case xproto.ConfigureNotifyEvent:
			x.send(Resize{W: int(e.Width), H: int(e.Height)})
		case xproto.ButtonPressEvent:
			x.send(Button{X: int(e.EventX), Y: int(e.EventY), Button: int(e.Detail)})
		case xproto.MotionNotifyEvent:
			x.send(Motion{X: int(e.EventX), Y: int(e.EventY)})
		case xproto.KeyPressEvent:
			if k, ok := x.translate(e.Detail, e.State); ok {
				x.send(KeyPress{Key: k})
			}
		case xproto.MappingNotifyEvent:
			x.loadKeymap(xproto.Setup(x.conn))
		case xproto.ClientMessageEvent:
			if e.Type == x.wmProtocols && xproto.Atom(e.Data.Data32[0]) == x.wmDelete {
				x.send(Closed{})
				return
			}
		}
	}
}

func (x *Window) loadKeymap(setup *xproto.SetupInfo) error {
	count := byte(setup.MaxKeycode - setup.MinKeycode + 1)
	r, err := xproto.GetKeyboardMapping(x.conn, setup.MinKeycode, count).Reply()
	if err != nil {
		return fmt.Errorf("x11: keyboard mapping: %w", err)
	}
	x.minCode, x.perCode, x.keysyms = setup.MinKeycode, int(r.KeysymsPerKeycode), r.Keysyms
	return nil
}

var named = map[xproto.Keysym]string{
	0xff08: "Backspace", 0xff09: "Tab", 0xff0d: "Enter", 0xff8d: "Enter", 0xff1b: "Escape",
	0xffff: "Delete", 0xff50: "Home", 0xff51: "Left", 0xff52: "Up", 0xff53: "Right", 0xff54: "Down",
	0xff55: "PageUp", 0xff56: "PageDown", 0xff57: "End", 0xffc2: "F5",
}

func (x *Window) translate(code xproto.Keycode, state uint16) (browser.Key, bool) {
	k := browser.Key{
		Shift: state&xproto.ModMaskShift != 0,
		Ctrl:  state&xproto.ModMaskControl != 0,
		Alt:   state&xproto.ModMask1 != 0,
	}
	i := int(code-x.minCode) * x.perCode
	if i < 0 || i >= len(x.keysyms) {
		return k, false
	}
	sym := x.keysyms[i]
	if x.perCode > 1 && x.keysyms[i+1] != 0 && (k.Shift != (state&xproto.ModMaskLock != 0)) {
		sym = x.keysyms[i+1]
	}
	if n, ok := named[sym]; ok {
		k.Name = n
		return k, true
	}
	switch {
	case sym >= 0x20 && sym <= 0x7e, sym >= 0xa0 && sym <= 0xff: // Latin-1 keysyms are the code points
		k.Rune = rune(sym)
	case sym&0xff000000 == 0x01000000: // Unicode keysyms
		k.Rune = rune(sym & 0xffffff)
	default:
		return k, false // modifiers and keys we don't use
	}
	return k, true
}

// DisplayScale guesses the device scale factor: $CHROMIUMGO_SCALE, then
// $GDK_SCALE, then 1.
func DisplayScale() float64 {
	for _, v := range []string{"CHROMIUMGO_SCALE", "GDK_SCALE"} {
		if s, err := strconv.ParseFloat(strings.TrimSpace(os.Getenv(v)), 64); err == nil && s > 0 {
			return s
		}
	}
	return 1
}
