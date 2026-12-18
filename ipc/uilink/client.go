package uilink

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
)

// Client is the Go-side UILink client (mirroring Swift's UILinkClient and used
// by tests and cmd/chromiumgo-uictl).
type Client struct {
	rw  io.ReadWriteCloser
	wmu sync.Mutex

	mu      sync.Mutex
	next    uint64
	pending map[uint64]*pendingCall
	err     error
	done    chan struct{}

	// OnNotice receives unsolicited id-0 events on the read loop; must not block.
	OnNotice func(method string, params json.RawMessage)
}

type pendingCall struct {
	onEvent func(method string, params json.RawMessage)
	reply   chan Msg
}

// RemoteError is returned when the engine replies with an error string.
type RemoteError struct{ Msg string }

func (e *RemoteError) Error() string { return e.Msg }

// NewClient starts reading frames from rw.
func NewClient(rw io.ReadWriteCloser) *Client {
	c := &Client{rw: rw, pending: map[uint64]*pendingCall{}, done: make(chan struct{})}
	go c.readLoop()
	return c
}

func (c *Client) readLoop() {
	var err error
	for {
		var m Msg
		m, err = ReadFrame(c.rw)
		if err != nil {
			break
		}
		if m.T != TEvent && m.T != TReply {
			continue
		}
		if m.ID == 0 {
			if m.T == TEvent && c.OnNotice != nil {
				c.OnNotice(m.M, m.P)
			}
			continue
		}
		c.mu.Lock()
		p := c.pending[m.ID]
		if p != nil && m.T == TReply {
			delete(c.pending, m.ID)
		}
		c.mu.Unlock()
		if p == nil {
			continue
		}
		if m.T == TEvent {
			if p.onEvent != nil {
				p.onEvent(m.M, m.P)
			}
			continue
		}
		p.reply <- m
	}
	c.mu.Lock()
	if errors.Is(err, io.EOF) {
		err = ErrClosed
	}
	c.err = err
	c.mu.Unlock()
	close(c.done)
}

// Hello performs the required protocol handshake.
func (c *Client) Hello(ctx context.Context, name, version string) (Hello, error) {
	var h Hello
	err := c.Call(ctx, "hello", Hello{Proto: Proto, Name: name, Version: version}, &h, nil)
	return h, err
}

// Call invokes method with params, decodes reply into result, and forwards any
// call-scoped events to onEvent.
func (c *Client) Call(ctx context.Context, method string, params, result any, onEvent func(string, json.RawMessage)) error {
	var p json.RawMessage
	if params != nil {
		var err error
		if p, err = json.Marshal(params); err != nil {
			return err
		}
	}
	pd := &pendingCall{onEvent: onEvent, reply: make(chan Msg, 1)}
	c.mu.Lock()
	if c.err != nil {
		err := c.err
		c.mu.Unlock()
		return err
	}
	c.next++
	id := c.next
	c.pending[id] = pd
	c.mu.Unlock()

	if err := c.write(Msg{T: TCall, ID: id, M: method, P: p}); err != nil {
		c.forget(id)
		return err
	}
	select {
	case m := <-pd.reply:
		if m.E != "" {
			return &RemoteError{m.E}
		}
		if result != nil && len(m.R) > 0 {
			return json.Unmarshal(m.R, result)
		}
		return nil
	case <-ctx.Done():
		c.forget(id)
		_ = c.write(Msg{T: TCancel, ID: id})
		return ctx.Err()
	case <-c.done:
		c.mu.Lock()
		err := c.err
		c.mu.Unlock()
		return err
	}
}

func (c *Client) forget(id uint64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

func (c *Client) write(m Msg) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return WriteFrame(c.rw, m)
}

// Close closes the underlying link, delivering EOF to the engine.
func (c *Client) Close() error { return c.rw.Close() }

// Done closes when the link terminates.
func (c *Client) Done() <-chan struct{} { return c.done }

// Err returns the reason the link ended.
func (c *Client) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}
