package uilink

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

// Handler answers one UILink call. Its ctx is cancelled if the UI sends cancel
// or closes the link.
type Handler func(ctx context.Context, c *Call) (any, error)

// Call is an active request from the native UI.
type Call struct {
	ID     uint64
	Method string
	Params json.RawMessage
	s      *session
}

// Decode unmarshals the call's JSON params into v.
func (c *Call) Decode(v any) error {
	if len(c.Params) == 0 {
		return nil
	}
	if err := json.Unmarshal(c.Params, v); err != nil {
		return fmt.Errorf("%s: bad params: %w", c.Method, err)
	}
	return nil
}

// Emit sends an event belonging to this call's stream (blocks on backpressure).
func (c *Call) Emit(ctx context.Context, method string, v any) error {
	p, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.s.send(ctx, Msg{T: TEvent, ID: c.ID, M: method, P: p})
}

// Notice is an unsolicited id-0 event sent from the Go engine to the native UI.
type Notice struct {
	Method string
	Params any
}

// Server serves one UILink connection.
type Server struct {
	Name, Version string
	Handlers      map[string]Handler
	Notices       <-chan Notice
	// Go launches worker goroutines (defaults to standard `go fn()`).
	Go func(func()) bool
}

// ErrClosed is returned when writing to a closed UILink.
var ErrClosed = errors.New("uilink: link closed")

type session struct {
	out  chan Msg
	done <-chan struct{}

	mu    sync.Mutex
	calls map[uint64]context.CancelFunc
}

func (s *session) send(ctx context.Context, m Msg) error {
	select {
	case s.out <- m:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-s.done:
		return ErrClosed
	}
}

// Serve runs the UILink read/write loops on rw until EOF, error, or ctx done.
func (srv *Server) Serve(ctx context.Context, rw io.ReadWriteCloser) error {
	goFn := srv.Go
	if goFn == nil {
		goFn = func(fn func()) bool { go fn(); return true }
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = rw.Close() })
	defer stop()
	defer rw.Close()

	s := &session{out: make(chan Msg, 64), done: ctx.Done(), calls: map[uint64]context.CancelFunc{}}
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()

	var writeErr error
	wg.Add(1)
	if !goFn(func() {
		defer wg.Done()
		for {
			select {
			case m := <-s.out:
				if err := WriteFrame(rw, m); err != nil {
					writeErr = err
					cancel()
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}) {
		wg.Done()
		return errors.New("uilink: cannot start writer")
	}

	if srv.Notices != nil {
		wg.Add(1)
		if !goFn(func() {
			defer wg.Done()
			for {
				select {
				case n, ok := <-srv.Notices:
					if !ok {
						return
					}
					p, err := json.Marshal(n.Params)
					if err != nil {
						continue
					}
					if s.send(ctx, Msg{T: TEvent, M: n.Method, P: p}) != nil {
						return
					}
				case <-ctx.Done():
					return
				}
			}
		}) {
			wg.Done()
			return errors.New("uilink: cannot start notice forwarder")
		}
	}

	helloDone := false
	for {
		m, err := ReadFrame(rw)
		if err != nil {
			if ctx.Err() != nil {
				wg.Wait()
				if writeErr != nil {
					return writeErr
				}
				return ctx.Err()
			}
			return err
		}
		switch m.T {
		case TCall:
			if m.ID == 0 {
				continue
			}
			if !helloDone {
				if m.M != "hello" {
					_ = s.send(ctx, Msg{T: TReply, ID: m.ID, E: "hello first"})
					continue
				}
				var h Hello
				if err := json.Unmarshal(m.P, &h); err != nil || h.Proto != Proto {
					_ = s.send(ctx, Msg{T: TReply, ID: m.ID, E: fmt.Sprintf("protocol %d not supported (engine speaks %d)", h.Proto, Proto)})
					continue
				}
				helloDone = true
				r, _ := json.Marshal(Hello{Proto: Proto, Name: srv.Name, Version: srv.Version})
				_ = s.send(ctx, Msg{T: TReply, ID: m.ID, R: r})
				continue
			}
			srv.start(ctx, s, &wg, goFn, m)
		case TCancel:
			s.mu.Lock()
			if c := s.calls[m.ID]; c != nil {
				c()
			}
			s.mu.Unlock()
		}
	}
}

func (srv *Server) start(ctx context.Context, s *session, wg *sync.WaitGroup, goFn func(func()) bool, m Msg) {
	h := srv.Handlers[m.M]
	if h == nil {
		_ = s.send(ctx, Msg{T: TReply, ID: m.ID, E: "unknown method " + m.M})
		return
	}
	cctx, ccancel := context.WithCancel(ctx)
	s.mu.Lock()
	if _, dup := s.calls[m.ID]; dup {
		s.mu.Unlock()
		ccancel()
		_ = s.send(ctx, Msg{T: TReply, ID: m.ID, E: "call id in use"})
		return
	}
	s.calls[m.ID] = ccancel
	s.mu.Unlock()

	done := func() {
		s.mu.Lock()
		delete(s.calls, m.ID)
		s.mu.Unlock()
		ccancel()
	}
	c := &Call{ID: m.ID, Method: m.M, Params: m.P, s: s}
	wg.Add(1)
	ok := goFn(func() {
		defer wg.Done()
		defer done()
		res, err := runSafe(cctx, h, c)
		reply := Msg{T: TReply, ID: m.ID}
		if err == nil {
			reply.R, err = json.Marshal(res)
		}
		if err != nil {
			reply.R, reply.E = nil, err.Error()
		}
		_ = s.send(ctx, reply)
	})
	if !ok {
		wg.Done()
		done()
		_ = s.send(ctx, Msg{T: TReply, ID: m.ID, E: "engine busy: too many calls"})
	}
}

func runSafe(ctx context.Context, h Handler, c *Call) (res any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%s: panic: %v", c.Method, r)
		}
	}()
	return h(ctx, c)
}
