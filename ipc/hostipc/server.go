package hostipc

import (
	"context"
	"fmt"
	"io"
	"sync"
)

// Stream represents one multiplexed request/stream on a hostipc connection.
type Stream struct {
	ID     uint32
	Method string
	Params []byte
	send   func(Frame) error
}

// Reply sends a FrameResponse with ok=true and the protobuf-encoded result.
func (s *Stream) Reply(result []byte) error {
	hdr := ResponseHeader{Ok: true, Result: result}
	return s.send(Frame{StreamID: s.ID, Kind: FrameResponse, Payload: hdr.MarshalVT()})
}

// ReplyError sends a FrameResponse with ok=false and an error string.
func (s *Stream) ReplyError(err error) error {
	hdr := ResponseHeader{Ok: false, Error: err.Error()}
	return s.send(Frame{StreamID: s.ID, Kind: FrameResponse, Payload: hdr.MarshalVT()})
}

// SendData sends a FrameData carrying a protobuf-encoded event/frame.
func (s *Stream) SendData(payload []byte) error {
	return s.send(Frame{StreamID: s.ID, Kind: FrameData, Payload: payload})
}

// Handler handles one multiplexed hostipc request or subscription stream.
type Handler func(ctx context.Context, s *Stream)

// Server multiplexes binary protobuf streams over an io.ReadWriteCloser.
type Server struct {
	Handlers map[string]Handler
}

// Serve runs the multiplexed frame loop until rw closes (EOF) or ctx is cancelled.
func (srv *Server) Serve(ctx context.Context, rw io.ReadWriteCloser) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var writeMu sync.Mutex
	send := func(f Frame) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return WriteFrame(rw, f)
	}

	var (
		mu      sync.Mutex
		cancels = make(map[uint32]context.CancelFunc)
		wg      sync.WaitGroup
	)
	defer func() {
		mu.Lock()
		for _, fn := range cancels {
			fn()
		}
		mu.Unlock()
		wg.Wait()
	}()

	for {
		f, err := ReadFrame(rw)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		switch f.Kind {
		case FrameRequest:
			var req RequestHeader
			if err := req.UnmarshalVT(f.Payload); err != nil {
				_ = send(Frame{
					StreamID: f.StreamID,
					Kind:     FrameResponse,
					Payload:  (&ResponseHeader{Ok: false, Error: err.Error()}).MarshalVT(),
				})
				continue
			}
			h, ok := srv.Handlers[req.Method]
			if !ok {
				_ = send(Frame{
					StreamID: f.StreamID,
					Kind:     FrameResponse,
					Payload:  (&ResponseHeader{Ok: false, Error: fmt.Sprintf("unknown method %q", req.Method)}).MarshalVT(),
				})
				continue
			}
			sctx, scancel := context.WithCancel(ctx)
			mu.Lock()
			cancels[f.StreamID] = scancel
			mu.Unlock()
			st := &Stream{ID: f.StreamID, Method: req.Method, Params: req.Params, send: send}
			wg.Add(1)
			go func(id uint32) {
				defer wg.Done()
				defer func() {
					scancel()
					mu.Lock()
					delete(cancels, id)
					mu.Unlock()
				}()
				h(sctx, st)
			}(f.StreamID)
		case FrameCancel, FrameClose:
			mu.Lock()
			fn := cancels[f.StreamID]
			mu.Unlock()
			if fn != nil {
				fn()
			}
		}
	}
}
