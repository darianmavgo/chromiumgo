// Package hostipc implements GoDeep's framed, multiplexed binary protobuf IPC
// protocol between chromiumgo-engine and native UI hosts (Windows 11 WPF XAML
// and macOS SwiftUI).
//
// Wire format (matching github.com/darianmavgo/godeep/pkg/hostipc):
//
//	[uint32be Length][uint32be StreamID][uint8 Kind][Payload]
//
// Structured payloads are encoded as standard proto3 wire messages defined in
// hostipc.proto.
package hostipc

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// MaxFrameSize bounds a single IPC frame payload (16 MiB).
const MaxFrameSize = 16 << 20

// FrameKind identifies the role of a frame on a multiplexed stream.
type FrameKind byte

const (
	FrameRequest  FrameKind = 1 // protobuf RequestHeader (client -> server)
	FrameResponse FrameKind = 2 // protobuf ResponseHeader (server -> client)
	FrameData     FrameKind = 3 // protobuf stream message (bidirectional)
	FrameResize   FrameKind = 4 // protobuf resize payload (client -> server)
	FrameCancel   FrameKind = 5 // cooperative cancellation of StreamID (client -> server)
	FrameClose    FrameKind = 6 // half-close / EOF of stream (bidirectional)
)

const frameHeaderLen = 9

// Frame is one multiplexed wire message.
type Frame struct {
	StreamID uint32
	Kind     FrameKind
	Payload  []byte
}

// WriteFrame writes f as [uint32be len][uint32be streamID][uint8 kind][payload].
func WriteFrame(w io.Writer, f Frame) error {
	if len(f.Payload) > MaxFrameSize {
		return fmt.Errorf("hostipc: payload %d exceeds max %d", len(f.Payload), MaxFrameSize)
	}
	var hdr [frameHeaderLen]byte
	binary.BigEndian.PutUint32(hdr[0:4], uint32(len(f.Payload)))
	binary.BigEndian.PutUint32(hdr[4:8], f.StreamID)
	hdr[8] = byte(f.Kind)
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	if len(f.Payload) > 0 {
		if _, err := w.Write(f.Payload); err != nil {
			return err
		}
	}
	return nil
}

// ReadFrame reads the next multiplexed frame from r.
func ReadFrame(r io.Reader) (Frame, error) {
	var hdr [frameHeaderLen]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return Frame{}, err
	}
	length := binary.BigEndian.Uint32(hdr[0:4])
	if length > MaxFrameSize {
		return Frame{}, fmt.Errorf("hostipc: frame length %d exceeds max %d", length, MaxFrameSize)
	}
	f := Frame{
		StreamID: binary.BigEndian.Uint32(hdr[4:8]),
		Kind:     FrameKind(hdr[8]),
	}
	if length > 0 {
		f.Payload = make([]byte, length)
		if _, err := io.ReadFull(r, f.Payload); err != nil {
			return Frame{}, err
		}
	}
	return f, nil
}

var ErrClosed = errors.New("hostipc: connection closed")
