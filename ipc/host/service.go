package host

import (
	"context"
	"fmt"
	"image/png"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/darianmavgo/chromiumgo/browser"
	"github.com/darianmavgo/chromiumgo/ipc/uilink"
	"github.com/darianmavgo/chromiumgo/net/fetch"
	"github.com/darianmavgo/chromiumgo/store"
	"github.com/darianmavgo/chromiumgo/ui/markup"
)

// Options configures a browser host Service.
type Options struct {
	Fetcher        *fetch.Fetcher
	Store          *store.Store
	InitialURL     string
	Width          int
	Height         int
	Scale          float64
	FrameDir       string // defaults to private temp dir
	DevToolsSocket string // optional AF_UNIX socket path for live CLI/DevTools attachment
}

// Service owns a multi-tab browser.Session on a single goroutine and serves it
// to a native UI process over uilink.
type Service struct {
	session        *browser.Session
	notices        chan uilink.Notice
	ops            chan func()
	frameDir       string
	ownDir         bool
	devtoolsSocket string
	devtoolsLn     net.Listener
	frameSeq       uint64
	frameFiles     [2]*os.File
	frameSizes     [2]int
	framePaths     [2]string
	shutdown       context.CancelFunc
}

// NewService constructs a Service and creates the initial tab.
func NewService(ctx context.Context, opt Options) (*Service, error) {
	frameDir := opt.FrameDir
	ownDir := false
	if frameDir == "" {
		dir, err := os.MkdirTemp("", fmt.Sprintf("chromiumgo-ui-%d-", os.Getpid()))
		if err != nil {
			return nil, fmt.Errorf("host: frame dir: %w", err)
		}
		frameDir = dir
		ownDir = true
	} else {
		if err := os.MkdirAll(frameDir, 0o700); err != nil {
			return nil, fmt.Errorf("host: frame dir: %w", err)
		}
	}

	s := &Service{
		session:        browser.NewSession(ctx, opt.Fetcher, opt.Store, opt.Width, opt.Height, opt.Scale),
		notices:        make(chan uilink.Notice, 32),
		ops:            make(chan func(), 64),
		frameDir:       frameDir,
		ownDir:         ownDir,
		devtoolsSocket: opt.DevToolsSocket,
	}
	if opt.InitialURL == "" && opt.Store != nil {
		if saved, activeIdx := opt.Store.LoadSessionTabs(ctx); len(saved) > 0 {
			if activeIdx < 0 || activeIdx >= len(saved) {
				activeIdx = len(saved) - 1
			}
			for i, u := range saved {
				s.session.NewTab(u, i == activeIdx)
			}
		} else {
			s.session.NewTab("", true)
		}
	} else {
		s.session.NewTab(opt.InitialURL, true)
	}
	return s, nil
}

// Serve runs the browser owner loop and UILink server over rw until the UI
// closes the link (EOF), engine.shutdown is called, or ctx is cancelled.
func (s *Service) Serve(ctx context.Context, rw io.ReadWriteCloser) error {
	ctx, cancel := context.WithCancel(ctx)
	s.shutdown = cancel
	defer cancel()
	defer s.cleanup()

	ownerDone := make(chan struct{})
	go func() {
		defer close(ownerDone)
		s.ownerLoop(ctx)
	}()

	if s.devtoolsSocket != "" {
		s.startDevToolsSocket(ctx)
	}

	srv := &uilink.Server{
		Name:     "chromiumgo",
		Version:  EngineVersion,
		Notices:  s.notices,
		Handlers: s.handlers(),
	}
	err := srv.Serve(ctx, rw)
	cancel()
	<-ownerDone
	return err
}

func (s *Service) startDevToolsSocket(ctx context.Context) {
	if err := os.MkdirAll(filepath.Dir(s.devtoolsSocket), 0o700); err != nil {
		return
	}
	_ = os.Remove(s.devtoolsSocket)
	ln, err := net.Listen("unix", s.devtoolsSocket)
	if err != nil {
		return
	}
	_ = os.Chmod(s.devtoolsSocket, 0o600)
	s.devtoolsLn = ln
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				h := s.handlers()
				delete(h, MethodEngineShutdown) // attached CLI tools inspect/drive without terminating the browser
				sub := &uilink.Server{
					Name:     "chromiumgo-devtools",
					Version:  EngineVersion,
					Handlers: h,
				}
				_ = sub.Serve(ctx, c)
			}(conn)
		}
	}()
}

func (s *Service) cleanup() {
	if s.devtoolsLn != nil {
		_ = s.devtoolsLn.Close()
		s.devtoolsLn = nil
	}
	if s.devtoolsSocket != "" {
		_ = os.Remove(s.devtoolsSocket)
	}
	for i, f := range s.frameFiles {
		if f != nil {
			_ = f.Close()
			s.frameFiles[i] = nil
		}
	}
	s.session.Close()
	if s.ownDir && s.frameDir != "" {
		_ = os.RemoveAll(s.frameDir)
	}
}

// do runs fn synchronously on the session owner goroutine.
func (s *Service) do(ctx context.Context, fn func()) error {
	done := make(chan struct{})
	wrapped := func() {
		defer close(done)
		fn()
	}
	select {
	case s.ops <- wrapped:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) ownerLoop(ctx context.Context) {
	// Emit initial state & frame right after startup (queued until UI reads).
	s.flushNotices()
	var tickTimer *time.Timer
	stopTimer := func() {
		if tickTimer != nil {
			if !tickTimer.Stop() {
				select {
				case <-tickTimer.C:
				default:
				}
			}
			tickTimer = nil
		}
	}
	defer stopTimer()

	for {
		var tickCh <-chan time.Time
		if d, ok := s.session.NextTickDelay(); ok {
			stopTimer()
			tickTimer = time.NewTimer(d)
			tickCh = tickTimer.C
		} else {
			stopTimer()
		}
		postedCh := s.session.ActivePosted()

		select {
		case <-ctx.Done():
			return
		case fn := <-s.ops:
			fn()
		case r := <-s.session.Loads():
			s.session.Finish(r)
		case jsFn := <-postedCh:
			s.session.RunPosted(jsFn)
		case <-tickCh:
			tickTimer = nil
			s.session.TickJS()
		}
		// Coalesce bursts of queued input, load completions, or JS tasks before rendering.
	drain:
		for i := 0; i < 64; i++ {
			postedCh = s.session.ActivePosted()
			select {
			case fn := <-s.ops:
				fn()
			case r := <-s.session.Loads():
				s.session.Finish(r)
			case jsFn := <-postedCh:
				s.session.RunPosted(jsFn)
			default:
				break drain
			}
		}
		s.flushNotices()
	}
}

func (s *Service) writeFrameSlot(slot uint64, pix []byte) (string, error) {
	if s.frameFiles[slot] == nil {
		path := filepath.Join(s.frameDir, fmt.Sprintf("frame-%d.rgba", slot))
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			return "", err
		}
		s.frameFiles[slot] = f
		s.framePaths[slot] = path
		s.frameSizes[slot] = -1
	}
	f := s.frameFiles[slot]
	if _, err := f.WriteAt(pix, 0); err != nil {
		return "", err
	}
	if s.frameSizes[slot] != len(pix) {
		if err := f.Truncate(int64(len(pix))); err != nil {
			return "", err
		}
		s.frameSizes[slot] = len(pix)
	}
	return s.framePaths[slot], nil
}

func (s *Service) flushNotices() {
	if s.session.DirtyState() {
		snap := s.session.Snapshot()
		s.emitLatest(uilink.Notice{Method: NoticeState, Params: snap})
	}
	if s.session.DirtyFrame() {
		img := s.session.PageFrame()
		s.frameSeq++
		slot := s.frameSeq % 2
		if path, err := s.writeFrameSlot(slot, img.Pix); err == nil {
			activeID := 0
			if t := s.session.ActiveTab(); t != nil {
				activeID = t.ID
			}
			b := img.Bounds()
			s.emitLatest(uilink.Notice{
				Method: NoticeFrame,
				Params: FrameNotice{
					Seq:    s.frameSeq,
					TabID:  activeID,
					Width:  b.Dx(),
					Height: b.Dy(),
					Stride: img.Stride,
					Scale:  s.session.Scale(),
					Format: "rgba8",
					Path:   path,
				},
			})
		}
	}
}

// emitLatest pushes a notice without letting a slow UI block the engine loop
// (Rule 5 of godeep/docs/os/UILink.md: merge/drop stale updates if queue full).
func (s *Service) emitLatest(n uilink.Notice) {
	select {
	case s.notices <- n:
	default:
		select {
		case <-s.notices:
		default:
		}
		select {
		case s.notices <- n:
		default:
		}
	}
}

func (s *Service) handlers() map[string]uilink.Handler {
	return map[string]uilink.Handler{
		MethodPing: func(context.Context, *uilink.Call) (any, error) {
			return PingResult{OK: true, Engine: "chromiumgo", Version: EngineVersion}, nil
		},
		MethodStateGet: func(ctx context.Context, _ *uilink.Call) (any, error) {
			var snap browser.StateSnapshot
			if err := s.do(ctx, func() { snap = s.session.Snapshot() }); err != nil {
				return nil, err
			}
			return snap, nil
		},
		MethodUIView: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p UIViewParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			format := strings.ToLower(strings.TrimSpace(p.Format))
			if format == "" {
				format = "xaml"
			}
			var snap browser.StateSnapshot
			if err := s.do(ctx, func() { snap = s.session.Snapshot() }); err != nil {
				return nil, err
			}
			var rendered string
			switch format {
			case "xaml":
				rendered = markup.RenderXAML(snap)
			case "swiftui":
				rendered = markup.RenderSwiftUI(snap)
			default:
				return nil, fmt.Errorf("ui.view: unsupported format %q (want xaml or swiftui)", format)
			}
			return UIViewResult{Format: format, Markup: rendered, State: snap}, nil
		},
		MethodUIInput: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p UIInputParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			var snap browser.StateSnapshot
			if err := s.do(ctx, func() {
				switch {
				case p.Target == "nav_back":
					s.session.Back(0)
				case p.Target == "nav_forward":
					s.session.Forward(0)
				case p.Target == "nav_reload":
					if t := s.session.ActiveTab(); t != nil && t.Loading {
						s.session.Stop(0)
					} else {
						s.session.Reload(0)
					}
				case p.Target == "tab_new":
					s.session.NewTab("", true)
				case p.Target == "omnibox" || p.Target == "nav_go":
					if strings.TrimSpace(p.Value) != "" {
						s.session.NavigateTab(0, p.Value)
					}
				case strings.HasPrefix(p.Target, "tab_select_"):
					if id, err := strconv.Atoi(strings.TrimPrefix(p.Target, "tab_select_")); err == nil {
						s.session.SelectTab(id)
					}
				case strings.HasPrefix(p.Target, "tab_close_"):
					if id, err := strconv.Atoi(strings.TrimPrefix(p.Target, "tab_close_")); err == nil {
						s.session.CloseTab(id)
					}
				}
				snap = s.session.Snapshot()
			}); err != nil {
				return nil, err
			}
			return UIViewResult{Format: "xaml", Markup: markup.RenderXAML(snap), State: snap}, nil
		},
		MethodTabNew: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p TabNewParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			activate := true
			if p.Activate != nil {
				activate = *p.Activate
			}
			var id int
			if err := s.do(ctx, func() { id = s.session.NewTab(p.URL, activate).ID }); err != nil {
				return nil, err
			}
			return TabResult{TabID: id}, nil
		},
		MethodTabClose: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p TabIDParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			var ok bool
			if err := s.do(ctx, func() {
				id := p.TabID
				if id == 0 {
					if t := s.session.ActiveTab(); t != nil {
						id = t.ID
					}
				}
				ok = s.session.CloseTab(id)
			}); err != nil {
				return nil, err
			}
			return OKResult{OK: ok}, nil
		},
		MethodTabReopen: func(ctx context.Context, _ *uilink.Call) (any, error) {
			var id int
			if err := s.do(ctx, func() {
				if t := s.session.ReopenClosedTab(); t != nil {
					id = t.ID
				}
			}); err != nil {
				return nil, err
			}
			return TabResult{TabID: id}, nil
		},
		MethodTabDuplicate: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p TabIDParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			var id int
			if err := s.do(ctx, func() {
				if t := s.session.DuplicateTab(p.TabID); t != nil {
					id = t.ID
				}
			}); err != nil {
				return nil, err
			}
			return TabResult{TabID: id}, nil
		},
		MethodTabSelect: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p TabIDParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			var ok bool
			if err := s.do(ctx, func() { ok = s.session.SelectTab(p.TabID) }); err != nil {
				return nil, err
			}
			return OKResult{OK: ok}, nil
		},
		MethodTabSelectIndex: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p TabIndexParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			var ok bool
			if err := s.do(ctx, func() { ok = s.session.SelectTabIndex(p.Index) }); err != nil {
				return nil, err
			}
			return OKResult{OK: ok}, nil
		},
		MethodTabNext: func(ctx context.Context, _ *uilink.Call) (any, error) {
			if err := s.do(ctx, func() { s.session.NextTab() }); err != nil {
				return nil, err
			}
			return OKResult{OK: true}, nil
		},
		MethodTabPrev: func(ctx context.Context, _ *uilink.Call) (any, error) {
			if err := s.do(ctx, func() { s.session.PrevTab() }); err != nil {
				return nil, err
			}
			return OKResult{OK: true}, nil
		},
		MethodZoomIn: func(ctx context.Context, _ *uilink.Call) (any, error) {
			var z float64
			if err := s.do(ctx, func() { z = s.session.ZoomIn() }); err != nil {
				return nil, err
			}
			return ZoomResult{Zoom: z}, nil
		},
		MethodZoomOut: func(ctx context.Context, _ *uilink.Call) (any, error) {
			var z float64
			if err := s.do(ctx, func() { z = s.session.ZoomOut() }); err != nil {
				return nil, err
			}
			return ZoomResult{Zoom: z}, nil
		},
		MethodZoomReset: func(ctx context.Context, _ *uilink.Call) (any, error) {
			var z float64
			if err := s.do(ctx, func() { z = s.session.ZoomReset() }); err != nil {
				return nil, err
			}
			return ZoomResult{Zoom: z}, nil
		},
		MethodNavGo: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p NavParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			if err := s.do(ctx, func() { s.session.NavigateTab(p.TabID, p.Input) }); err != nil {
				return nil, err
			}
			return OKResult{OK: true}, nil
		},
		MethodNavBack: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p TabIDParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			if err := s.do(ctx, func() { s.session.Back(p.TabID) }); err != nil {
				return nil, err
			}
			return OKResult{OK: true}, nil
		},
		MethodNavForward: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p TabIDParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			if err := s.do(ctx, func() { s.session.Forward(p.TabID) }); err != nil {
				return nil, err
			}
			return OKResult{OK: true}, nil
		},
		MethodNavReload: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p TabIDParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			if err := s.do(ctx, func() { s.session.Reload(p.TabID) }); err != nil {
				return nil, err
			}
			return OKResult{OK: true}, nil
		},
		MethodNavStop: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p TabIDParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			if err := s.do(ctx, func() { s.session.Stop(p.TabID) }); err != nil {
				return nil, err
			}
			return OKResult{OK: true}, nil
		},
		MethodOmniboxSuggest: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p SuggestParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			var sugs []browser.OmniboxSuggestion
			if err := s.do(ctx, func() { sugs = s.session.Suggest(p.Query) }); err != nil {
				return nil, err
			}
			return SuggestResult{Suggestions: sugs}, nil
		},
		MethodViewportResize: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p ResizeParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			if err := s.do(ctx, func() { s.session.Resize(p.Width, p.Height, p.Scale) }); err != nil {
				return nil, err
			}
			return OKResult{OK: true}, nil
		},
		MethodInputClick: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p ClickParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			btn := p.Button
			if btn == 0 {
				btn = 1
			}
			if err := s.do(ctx, func() { s.session.Click(p.X, p.Y, btn, p.OpenInNewTab) }); err != nil {
				return nil, err
			}
			return OKResult{OK: true}, nil
		},
		MethodInputHover: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p HoverParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			var res HoverResult
			if err := s.do(ctx, func() { res.LinkURL, res.Cursor = s.session.Hover(p.X, p.Y) }); err != nil {
				return nil, err
			}
			return res, nil
		},
		MethodInputScroll: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p ScrollParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			if err := s.do(ctx, func() { s.session.Scroll(p.DY) }); err != nil {
				return nil, err
			}
			return OKResult{OK: true}, nil
		},
		MethodInputKey: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p KeyParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			var r rune
			if p.Rune != "" {
				r, _ = utf8.DecodeRuneInString(p.Rune)
			}
			k := browser.Key{Rune: r, Name: p.Name, Ctrl: p.Ctrl, Alt: p.Alt, Shift: p.Shift, Meta: p.Meta}
			if err := s.do(ctx, func() { s.session.KeyPress(k) }); err != nil {
				return nil, err
			}
			return OKResult{OK: true}, nil
		},
		MethodInputPaste: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p PasteParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			if err := s.do(ctx, func() { s.session.Paste(p.Text) }); err != nil {
				return nil, err
			}
			return OKResult{OK: true}, nil
		},
		MethodFrameSnapshot: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p SnapshotParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			if p.Path == "" {
				return nil, fmt.Errorf("frame.snapshot: path required")
			}
			var res SnapshotResult
			var writeErr error
			if err := s.do(ctx, func() {
				img := s.session.PageFrame()
				if err := os.MkdirAll(filepath.Dir(p.Path), 0o755); err != nil && filepath.Dir(p.Path) != "." {
					writeErr = err
					return
				}
				f, err := os.Create(p.Path)
				if err != nil {
					writeErr = err
					return
				}
				err = png.Encode(f, img)
				if cerr := f.Close(); err == nil {
					err = cerr
				}
				if err != nil {
					writeErr = err
					return
				}
				res = SnapshotResult{Path: p.Path, Width: img.Bounds().Dx(), Height: img.Bounds().Dy()}
			}); err != nil {
				return nil, err
			}
			if writeErr != nil {
				return nil, writeErr
			}
			return res, nil
		},
		MethodDevToolsGet: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p TabIDParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			var out browser.DevToolsState
			if err := s.do(ctx, func() { out = s.session.DevToolsSnapshot(p.TabID) }); err != nil {
				return nil, err
			}
			return out, nil
		},
		MethodDevToolsEval: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p DevToolsEvalParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			var out browser.DevToolsEvalResult
			if err := s.do(ctx, func() { out = s.session.DevToolsEval(p.TabID, p.Expr) }); err != nil {
				return nil, err
			}
			return out, nil
		},
		MethodDevToolsDOM: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p DevToolsDOMParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			var out browser.DevToolsDOMResult
			if err := s.do(ctx, func() { out = s.session.DevToolsDOM(p.TabID, p.Selector, p.Limit) }); err != nil {
				return nil, err
			}
			return out, nil
		},
		MethodDevToolsClear: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p DevToolsClearParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			if err := s.do(ctx, func() { s.session.DevToolsClear(p.TabID, p.Target) }); err != nil {
				return nil, err
			}
			return OKResult{OK: true}, nil
		},
		MethodDevToolsReport: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p TabIDParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			var md string
			var tid int
			if err := s.do(ctx, func() {
				md = s.session.DevToolsReport(p.TabID)
				if p.TabID > 0 {
					tid = p.TabID
				} else if t := s.session.ActiveTab(); t != nil {
					tid = t.ID
				}
			}); err != nil {
				return nil, err
			}
			return DevToolsReportResult{TabID: tid, Markdown: md}, nil
		},
		MethodFindQuery: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p FindQueryParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			var out browser.FindResult
			if err := s.do(ctx, func() { out = s.session.FindInPage(p.Query, p.Step) }); err != nil {
				return nil, err
			}
			return out, nil
		},
		MethodBookmarkToggle: func(ctx context.Context, _ *uilink.Call) (any, error) {
			var on bool
			if err := s.do(ctx, func() { on = s.session.ToggleBookmark() }); err != nil {
				return nil, err
			}
			return ToggleResult{Enabled: on}, nil
		},
		MethodAutofillSuggest: func(ctx context.Context, _ *uilink.Call) (any, error) {
			var items any
			if err := s.do(ctx, func() { items = s.session.AutofillSuggestions() }); err != nil {
				return nil, err
			}
			return items, nil
		},
		MethodAutofillApply: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p AutofillApplyParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			var ok bool
			if err := s.do(ctx, func() { ok = s.session.ApplyAutofill(p.Value) }); err != nil {
				return nil, err
			}
			return OKResult{OK: ok}, nil
		},
		MethodSecretsFill: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p SecretsFillParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			var res SecretsFillResult
			if err := s.do(ctx, func() {
				user, err := s.session.FillSavedCredential(p.Username, p.Submit)
				if err != nil {
					res.Error = err.Error()
				} else {
					res.OK = true
					res.Username = user
				}
			}); err != nil {
				return nil, err
			}
			return res, nil
		},
		MethodPageCopyText: func(ctx context.Context, _ *uilink.Call) (any, error) {
			var txt string
			if err := s.do(ctx, func() { txt = s.session.CopyText() }); err != nil {
				return nil, err
			}
			return CopyTextResult{Text: txt}, nil
		},
		MethodToggleDark: func(ctx context.Context, _ *uilink.Call) (any, error) {
			var on bool
			if err := s.do(ctx, func() { on = s.session.ToggleDarkMode() }); err != nil {
				return nil, err
			}
			return ToggleResult{Enabled: on}, nil
		},
		MethodToggleReader: func(ctx context.Context, _ *uilink.Call) (any, error) {
			var on bool
			if err := s.do(ctx, func() { on = s.session.ToggleReaderMode() }); err != nil {
				return nil, err
			}
			return ToggleResult{Enabled: on}, nil
		},
		MethodToggleAdBlock: func(ctx context.Context, _ *uilink.Call) (any, error) {
			var on bool
			if err := s.do(ctx, func() { on = s.session.ToggleAdBlock() }); err != nil {
				return nil, err
			}
			return ToggleResult{Enabled: on}, nil
		},
		MethodSetUserAgent: func(ctx context.Context, c *uilink.Call) (any, error) {
			var p SetUserAgentParams
			if err := c.Decode(&p); err != nil {
				return nil, err
			}
			var ua string
			if err := s.do(ctx, func() { ua = s.session.SetUserAgent(p.UserAgent) }); err != nil {
				return nil, err
			}
			return UserAgentResult{UserAgent: ua}, nil
		},
		MethodEngineShutdown: func(context.Context, *uilink.Call) (any, error) {
			if s.shutdown != nil {
				defer s.shutdown()
			}
			return OKResult{OK: true}, nil
		},
	}
}
