package hostipc

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/darianmavgo/chromiumgo/browser"
	"github.com/darianmavgo/chromiumgo/net/fetch"
	"github.com/darianmavgo/chromiumgo/store"
	"github.com/darianmavgo/chromiumgo/ui/markup"
)

const EngineVersion = "0.2.0"

// Options configures a protobuf hostipc browser service.
type Options struct {
	Fetcher    *fetch.Fetcher
	Store      *store.Store
	InitialURL string
	Width      int
	Height     int
	Scale      float64
	FrameDir   string
}

// Service owns a multi-tab browser.Session and serves it to native UI hosts
// (Windows 11 WPF XAML / macOS SwiftUI) over GoDeep's binary protobuf hostipc.
type Service struct {
	session  *browser.Session
	frameDir string
	ownDir   bool
	frameSeq uint64
	lastF    FrameNotice
	hasFrame bool

	ops chan func()

	subMu     sync.Mutex
	viewSubs  map[chan struct{}]struct{}
	frameSubs map[chan FrameNotice]struct{}
}

// NewService creates a hostipc browser service.
func NewService(ctx context.Context, opts Options) (*Service, error) {
	dir := opts.FrameDir
	ownDir := false
	if dir == "" {
		var err error
		dir, err = os.MkdirTemp("", fmt.Sprintf("chromiumgo-hostipc-%d-", os.Getpid()))
		if err != nil {
			return nil, fmt.Errorf("hostipc: create frame dir: %w", err)
		}
		ownDir = true
	}
	if opts.Fetcher == nil {
		opts.Fetcher = fetch.New()
	}
	sess := browser.NewSession(ctx, opts.Fetcher, opts.Store, opts.Width, opts.Height, opts.Scale)
	sess.NewTab(opts.InitialURL, true)
	return &Service{
		session:   sess,
		frameDir:  dir,
		ownDir:    ownDir,
		ops:       make(chan func(), 64),
		viewSubs:  make(map[chan struct{}]struct{}),
		frameSubs: make(map[chan FrameNotice]struct{}),
	}, nil
}

// Serve runs the browser owner loop and binary protobuf hostipc Server over rw.
func (s *Service) Serve(ctx context.Context, rw io.ReadWriteCloser) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer s.cleanup()

	ownerDone := make(chan struct{})
	go func() {
		defer close(ownerDone)
		s.ownerLoop(ctx)
	}()

	srv := &Server{Handlers: s.handlers()}
	err := srv.Serve(ctx, rw)
	cancel()
	<-ownerDone
	return err
}

func (s *Service) cleanup() {
	if s.ownDir && s.frameDir != "" {
		_ = os.RemoveAll(s.frameDir)
	}
}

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
		case <-tickCh:
			tickTimer = nil
			s.session.TickJS()
		case jsFn := <-postedCh:
			s.session.RunPosted(jsFn)
		}
		s.flushNotices()
	}
}

func (s *Service) flushNotices() {
	if s.session.DirtyState() {
		s.notifyViews()
	}
	if s.session.DirtyFrame() {
		if img := s.session.PageFrame(); img != nil {
			s.frameSeq++
			slot := s.frameSeq & 1
			path := filepath.Join(s.frameDir, fmt.Sprintf("frame-%d.rgba", slot))
			if err := os.WriteFile(path, img.Pix, 0o600); err == nil {
				n := FrameNotice{
					Path:   path,
					Width:  int32(img.Rect.Dx()),
					Height: int32(img.Rect.Dy()),
					Stride: int32(img.Stride),
					Seq:    s.frameSeq,
				}
				s.notifyFrames(n)
			}
		}
	}
}

func (s *Service) notifyViews() {
	s.subMu.Lock()
	defer s.subMu.Unlock()
	for ch := range s.viewSubs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (s *Service) notifyFrames(n FrameNotice) {
	s.subMu.Lock()
	s.lastF = n
	s.hasFrame = true
	for ch := range s.frameSubs {
		select {
		case ch <- n:
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- n:
			default:
			}
		}
	}
	s.subMu.Unlock()
}

func (s *Service) handlers() map[string]Handler {
	return map[string]Handler{
		"ping": func(_ context.Context, st *Stream) {
			res := PingResult{
				Engine:  "chromiumgo",
				Version: EngineVersion,
				Goos:    runtime.GOOS,
				Goarch:  runtime.GOARCH,
			}
			_ = st.Reply(res.MarshalVT())
		},
		"ui.view": func(ctx context.Context, st *Stream) {
			var p UIViewParams
			if err := p.UnmarshalVT(st.Params); err != nil {
				_ = st.ReplyError(err)
				return
			}
			format := strings.ToLower(strings.TrimSpace(p.Format))
			if format == "" {
				format = "xaml"
			}
			if format != "xaml" && format != "swiftui" {
				_ = st.ReplyError(fmt.Errorf("ui.view: unsupported format %q (want xaml or swiftui)", format))
				return
			}
			_ = st.Reply((&Subscribed{Subscribed: true}).MarshalVT())

			kick := make(chan struct{}, 1)
			s.subMu.Lock()
			s.viewSubs[kick] = struct{}{}
			s.subMu.Unlock()
			defer func() {
				s.subMu.Lock()
				delete(s.viewSubs, kick)
				s.subMu.Unlock()
			}()

			var version uint64
			var lastMarkup string
			sendCurrent := func() error {
				var snap browser.StateSnapshot
				if err := s.do(ctx, func() { snap = s.session.Snapshot() }); err != nil {
					return err
				}
				var m string
				if format == "swiftui" {
					m = markup.RenderSwiftUI(snap)
				} else {
					m = markup.RenderXAML(snap)
				}
				if m == lastMarkup {
					return nil
				}
				lastMarkup = m
				version++
				f := UIViewFrame{Version: version, Full: true, Markup: m}
				return st.SendData(f.MarshalVT())
			}

			if err := sendCurrent(); err != nil {
				return
			}
			for {
				select {
				case <-ctx.Done():
					return
				case <-kick:
					if err := sendCurrent(); err != nil {
						return
					}
				}
			}
		},
		"frame.subscribe": func(ctx context.Context, st *Stream) {
			_ = st.Reply((&Subscribed{Subscribed: true}).MarshalVT())

			ch := make(chan FrameNotice, 2)
			s.subMu.Lock()
			s.frameSubs[ch] = struct{}{}
			if s.hasFrame {
				ch <- s.lastF
			}
			s.subMu.Unlock()
			defer func() {
				s.subMu.Lock()
				delete(s.frameSubs, ch)
				s.subMu.Unlock()
			}()

			for {
				select {
				case <-ctx.Done():
					return
				case n := <-ch:
					if err := st.SendData(n.MarshalVT()); err != nil {
						return
					}
				}
			}
		},
		"ui.input": func(ctx context.Context, st *Stream) {
			var p UIInputParams
			if err := p.UnmarshalVT(st.Params); err != nil {
				_ = st.ReplyError(err)
				return
			}
			if err := s.do(ctx, func() {
				switch {
				case p.ID == "nav_back":
					s.session.Back(0)
				case p.ID == "nav_forward":
					s.session.Forward(0)
				case p.ID == "nav_reload":
					if t := s.session.ActiveTab(); t != nil && t.Loading {
						s.session.Stop(0)
					} else {
						s.session.Reload(0)
					}
				case p.ID == "tab_new":
					s.session.NewTab("", true)
				case p.ID == "omnibox" || p.ID == "nav_go":
					if strings.TrimSpace(p.Value) != "" {
						s.session.NavigateTab(0, p.Value)
					}
				case strings.HasPrefix(p.ID, "tab_select_"):
					if id, err := strconv.Atoi(strings.TrimPrefix(p.ID, "tab_select_")); err == nil {
						s.session.SelectTab(id)
					}
				case strings.HasPrefix(p.ID, "tab_close_"):
					if id, err := strconv.Atoi(strings.TrimPrefix(p.ID, "tab_close_")); err == nil {
						s.session.CloseTab(id)
					}
				}
			}); err != nil {
				_ = st.ReplyError(err)
				return
			}
			_ = st.Reply((&UIInputResult{}).MarshalVT())
		},
		"viewport.resize": func(ctx context.Context, st *Stream) {
			var p ViewportResizeParams
			if err := p.UnmarshalVT(st.Params); err != nil {
				_ = st.ReplyError(err)
				return
			}
			if err := s.do(ctx, func() {
				s.session.Resize(int(p.Width), int(p.Height), p.Scale)
			}); err != nil {
				_ = st.ReplyError(err)
				return
			}
			_ = st.Reply((&OKResult{Ok: true}).MarshalVT())
		},
		"input.click": func(ctx context.Context, st *Stream) {
			var p InputClickParams
			if err := p.UnmarshalVT(st.Params); err != nil {
				_ = st.ReplyError(err)
				return
			}
			if err := s.do(ctx, func() {
				s.session.Click(p.X, p.Y, int(p.Button), false)
			}); err != nil {
				_ = st.ReplyError(err)
				return
			}
			_ = st.Reply((&OKResult{Ok: true}).MarshalVT())
		},
		"input.hover": func(ctx context.Context, st *Stream) {
			var p InputHoverParams
			if err := p.UnmarshalVT(st.Params); err != nil {
				_ = st.ReplyError(err)
				return
			}
			if err := s.do(ctx, func() {
				s.session.Hover(p.X, p.Y)
			}); err != nil {
				_ = st.ReplyError(err)
				return
			}
			_ = st.Reply((&OKResult{Ok: true}).MarshalVT())
		},
		"input.scroll": func(ctx context.Context, st *Stream) {
			var p InputScrollParams
			if err := p.UnmarshalVT(st.Params); err != nil {
				_ = st.ReplyError(err)
				return
			}
			if err := s.do(ctx, func() {
				s.session.Scroll(p.DY)
			}); err != nil {
				_ = st.ReplyError(err)
				return
			}
			_ = st.Reply((&OKResult{Ok: true}).MarshalVT())
		},
		"input.key": func(ctx context.Context, st *Stream) {
			var p InputKeyParams
			if err := p.UnmarshalVT(st.Params); err != nil {
				_ = st.ReplyError(err)
				return
			}
			var r rune
			if p.Rune != "" {
				r, _ = utf8.DecodeRuneInString(p.Rune)
			}
			k := browser.Key{Rune: r, Name: p.Name, Ctrl: p.Ctrl, Alt: p.Alt, Shift: p.Shift, Meta: p.Meta}
			if err := s.do(ctx, func() {
				s.session.KeyPress(k)
			}); err != nil {
				_ = st.ReplyError(err)
				return
			}
			_ = st.Reply((&OKResult{Ok: true}).MarshalVT())
		},
		"input.paste": func(ctx context.Context, st *Stream) {
			var p InputPasteParams
			if err := p.UnmarshalVT(st.Params); err != nil {
				_ = st.ReplyError(err)
				return
			}
			if err := s.do(ctx, func() {
				s.session.Paste(p.Text)
			}); err != nil {
				_ = st.ReplyError(err)
				return
			}
			_ = st.Reply((&OKResult{Ok: true}).MarshalVT())
		},
		"autofill.apply_top": func(ctx context.Context, st *Stream) {
			var applied bool
			if err := s.do(ctx, func() {
				items := s.session.AutofillSuggestions()
				if len(items) > 0 {
					applied = s.session.ApplyAutofill(items[0].Value)
				}
			}); err != nil {
				_ = st.ReplyError(err)
				return
			}
			_ = st.Reply((&OKResult{Ok: applied}).MarshalVT())
		},
	}
}
