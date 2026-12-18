// Package uilink implements the GoDeep UILink IPC paradigm (framed JSON
// messages over an inherited private AF_UNIX socketpair) between the pure-Go
// ChromiumGo browser engine process and a native UI process (macOS Darwin
// SwiftUI/AppKit).
//
// Wire format (protocol v1, matching github.com/darianmavgo/godeep/pkg/uilink):
//   - Each frame is a 4-byte big-endian uint32 length followed by that many
//     bytes of JSON encoding one Msg (max 16 MiB).
//   - The UI sends "call" and "cancel"; the engine sends "reply" and "event".
//   - Events with id == 0 are unsolicited notices (state updates, new frames).
//   - The UI owns the engine's lifetime: closing the socketpair sends EOF,
//     prompting the engine to shut down cleanly.
package uilink

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Proto is the UILink protocol version.
const Proto = 1

// MaxFrame bounds a single JSON control message. Bulk pixel buffers are
// delivered via double-buffered shared files/mmap paths rather than inline frames.
const MaxFrame = 16 << 20

// Message types (Msg.T).
const (
	TCall   = "call"   // UI -> engine: invoke method M with params P under id ID
	TReply  = "reply"  // engine -> UI: final result R or error E for call ID
	TCancel = "cancel" // UI -> engine: cancel call ID's context
	TEvent  = "event"  // engine -> UI: M with P (id > 0: stream item; id == 0: unsolicited notice)
)

// Msg is one framed UILink message.
type Msg struct {
	T  string          `json:"t"`
	ID uint64          `json:"id,omitempty"`
	M  string          `json:"m,omitempty"`
	P  json.RawMessage `json:"p,omitempty"`
	R  json.RawMessage `json:"r,omitempty"`
	E  string          `json:"e,omitempty"`
}

// Hello is the required first call ("hello") and its reply.
type Hello struct {
	Proto   int    `json:"proto"`
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

// ErrFrameTooBig is returned when a frame exceeds MaxFrame.
var ErrFrameTooBig = errors.New("uilink: frame too big")

// WriteFrame writes m as one length-prefixed frame in a single Write call.
func WriteFrame(w io.Writer, m Msg) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if len(b) > MaxFrame {
		return ErrFrameTooBig
	}
	buf := make([]byte, 4+len(b))
	binary.BigEndian.PutUint32(buf, uint32(len(b)))
	copy(buf[4:], b)
	_, err = w.Write(buf)
	return err
}

// ReadFrame reads one length-prefixed JSON frame. io.EOF indicates a clean
// peer disconnect between frames; io.ErrUnexpectedEOF indicates a truncated frame.
func ReadFrame(r io.Reader) (Msg, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return Msg{}, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n > MaxFrame {
		return Msg{}, ErrFrameTooBig
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return Msg{}, err
	}
	var m Msg
	if err := json.Unmarshal(b, &m); err != nil {
		return Msg{}, fmt.Errorf("uilink: bad frame: %w", err)
	}
	return m, nil
}
