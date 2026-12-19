package hostipc

import (
	"encoding/binary"
	"errors"
	"math"
)

// Proto3 wire types (https://protobuf.dev/programming-guides/encoding/).
const (
	wireVarint  = 0
	wireFixed64 = 1
	wireBytes   = 2
	wireFixed32 = 5
)

var errMalformedProto = errors.New("hostipc: malformed protobuf wire data")

// ---- Low-level proto3 wire primitives ----

func appendTag(b []byte, field uint32, wt byte) []byte {
	return binary.AppendUvarint(b, uint64(field<<3)|uint64(wt))
}

func appendString(b []byte, field uint32, s string) []byte {
	if s == "" {
		return b
	}
	b = appendTag(b, field, wireBytes)
	b = binary.AppendUvarint(b, uint64(len(s)))
	return append(b, s...)
}

func appendBytes(b []byte, field uint32, v []byte) []byte {
	if len(v) == 0 {
		return b
	}
	b = appendTag(b, field, wireBytes)
	b = binary.AppendUvarint(b, uint64(len(v)))
	return append(b, v...)
}

func appendBool(b []byte, field uint32, v bool) []byte {
	if !v {
		return b
	}
	b = appendTag(b, field, wireVarint)
	return append(b, 1)
}

func appendInt32(b []byte, field uint32, v int32) []byte {
	if v == 0 {
		return b
	}
	b = appendTag(b, field, wireVarint)
	return binary.AppendUvarint(b, uint64(v))
}

func appendUint64(b []byte, field uint32, v uint64) []byte {
	if v == 0 {
		return b
	}
	b = appendTag(b, field, wireVarint)
	return binary.AppendUvarint(b, v)
}

func appendDouble(b []byte, field uint32, v float64) []byte {
	if v == 0 {
		return b
	}
	b = appendTag(b, field, wireFixed64)
	var tmp [8]byte
	binary.LittleEndian.PutUint64(tmp[:], math.Float64bits(v))
	return append(b, tmp[:]...)
}

func consumeTag(b []byte) (field uint32, wt byte, rest []byte, err error) {
	v, n := binary.Uvarint(b)
	if n <= 0 {
		return 0, 0, nil, errMalformedProto
	}
	return uint32(v >> 3), byte(v & 7), b[n:], nil
}

func consumeVarint(b []byte) (uint64, []byte, error) {
	v, n := binary.Uvarint(b)
	if n <= 0 {
		return 0, nil, errMalformedProto
	}
	return v, b[n:], nil
}

func consumeBytes(b []byte) ([]byte, []byte, error) {
	l, rest, err := consumeVarint(b)
	if err != nil || l > uint64(len(rest)) {
		return nil, nil, errMalformedProto
	}
	return rest[:l], rest[l:], nil
}

func consumeFixed64(b []byte) (uint64, []byte, error) {
	if len(b) < 8 {
		return 0, nil, errMalformedProto
	}
	return binary.LittleEndian.Uint64(b[:8]), b[8:], nil
}

func skipField(b []byte, wt byte) ([]byte, error) {
	switch wt {
	case wireVarint:
		_, rest, err := consumeVarint(b)
		return rest, err
	case wireFixed64:
		_, rest, err := consumeFixed64(b)
		return rest, err
	case wireBytes:
		_, rest, err := consumeBytes(b)
		return rest, err
	case wireFixed32:
		if len(b) < 4 {
			return nil, errMalformedProto
		}
		return b[4:], nil
	default:
		return nil, errMalformedProto
	}
}

// ---- Proto3 Messages (matching hostipc.proto) ----

type RequestHeader struct {
	Method string
	Params []byte
}

func (m *RequestHeader) MarshalVT() []byte {
	var b []byte
	b = appendString(b, 1, m.Method)
	b = appendBytes(b, 2, m.Params)
	return b
}

func (m *RequestHeader) UnmarshalVT(b []byte) error {
	for len(b) > 0 {
		f, wt, rest, err := consumeTag(b)
		if err != nil {
			return err
		}
		switch {
		case f == 1 && wt == wireBytes:
			v, r, err := consumeBytes(rest)
			if err != nil {
				return err
			}
			m.Method, b = string(v), r
		case f == 2 && wt == wireBytes:
			v, r, err := consumeBytes(rest)
			if err != nil {
				return err
			}
			m.Params, b = append([]byte(nil), v...), r
		default:
			if b, err = skipField(rest, wt); err != nil {
				return err
			}
		}
	}
	return nil
}

type ResponseHeader struct {
	Ok     bool
	Result []byte
	Error  string
}

func (m *ResponseHeader) MarshalVT() []byte {
	var b []byte
	b = appendBool(b, 1, m.Ok)
	b = appendBytes(b, 2, m.Result)
	b = appendString(b, 3, m.Error)
	return b
}

func (m *ResponseHeader) UnmarshalVT(b []byte) error {
	for len(b) > 0 {
		f, wt, rest, err := consumeTag(b)
		if err != nil {
			return err
		}
		switch {
		case f == 1 && wt == wireVarint:
			v, r, err := consumeVarint(rest)
			if err != nil {
				return err
			}
			m.Ok, b = v != 0, r
		case f == 2 && wt == wireBytes:
			v, r, err := consumeBytes(rest)
			if err != nil {
				return err
			}
			m.Result, b = append([]byte(nil), v...), r
		case f == 3 && wt == wireBytes:
			v, r, err := consumeBytes(rest)
			if err != nil {
				return err
			}
			m.Error, b = string(v), r
		default:
			if b, err = skipField(rest, wt); err != nil {
				return err
			}
		}
	}
	return nil
}

type OKResult struct{ Ok bool }

func (m *OKResult) MarshalVT() []byte { return appendBool(nil, 1, m.Ok) }

type Subscribed struct{ Subscribed bool }

func (m *Subscribed) MarshalVT() []byte { return appendBool(nil, 1, m.Subscribed) }

type PingResult struct {
	Engine  string
	Version string
	Goos    string
	Goarch  string
}

func (m *PingResult) MarshalVT() []byte {
	var b []byte
	b = appendString(b, 1, m.Engine)
	b = appendString(b, 2, m.Version)
	b = appendString(b, 3, m.Goos)
	b = appendString(b, 4, m.Goarch)
	return b
}

func (m *PingResult) UnmarshalVT(b []byte) error {
	for len(b) > 0 {
		f, wt, rest, err := consumeTag(b)
		if err != nil {
			return err
		}
		switch {
		case f == 1 && wt == wireBytes:
			v, r, err := consumeBytes(rest)
			if err != nil {
				return err
			}
			m.Engine, b = string(v), r
		case f == 2 && wt == wireBytes:
			v, r, err := consumeBytes(rest)
			if err != nil {
				return err
			}
			m.Version, b = string(v), r
		case f == 3 && wt == wireBytes:
			v, r, err := consumeBytes(rest)
			if err != nil {
				return err
			}
			m.Goos, b = string(v), r
		case f == 4 && wt == wireBytes:
			v, r, err := consumeBytes(rest)
			if err != nil {
				return err
			}
			m.Goarch, b = string(v), r
		default:
			if b, err = skipField(rest, wt); err != nil {
				return err
			}
		}
	}
	return nil
}

type UIViewParams struct {
	View       string
	Format     string
	IntervalMs int32
}

func (m *UIViewParams) MarshalVT() []byte {
	var b []byte
	b = appendString(b, 1, m.View)
	b = appendString(b, 2, m.Format)
	b = appendInt32(b, 3, m.IntervalMs)
	return b
}

func (m *UIViewParams) UnmarshalVT(b []byte) error {
	for len(b) > 0 {
		f, wt, rest, err := consumeTag(b)
		if err != nil {
			return err
		}
		switch {
		case f == 1 && wt == wireBytes:
			v, r, err := consumeBytes(rest)
			if err != nil {
				return err
			}
			m.View, b = string(v), r
		case f == 2 && wt == wireBytes:
			v, r, err := consumeBytes(rest)
			if err != nil {
				return err
			}
			m.Format, b = string(v), r
		case f == 3 && wt == wireVarint:
			v, r, err := consumeVarint(rest)
			if err != nil {
				return err
			}
			m.IntervalMs, b = int32(v), r
		default:
			if b, err = skipField(rest, wt); err != nil {
				return err
			}
		}
	}
	return nil
}

type UIPatch struct {
	Op     string
	ID     string
	Prop   string
	Value  string
	Markup string
}

func (m *UIPatch) MarshalVT() []byte {
	var b []byte
	b = appendString(b, 1, m.Op)
	b = appendString(b, 2, m.ID)
	b = appendString(b, 3, m.Prop)
	b = appendString(b, 4, m.Value)
	b = appendString(b, 5, m.Markup)
	return b
}

type UIViewFrame struct {
	Version uint64
	Full    bool
	Markup  string
	Patches []UIPatch
	Error   string
}

func (m *UIViewFrame) MarshalVT() []byte {
	var b []byte
	b = appendUint64(b, 1, m.Version)
	b = appendBool(b, 2, m.Full)
	b = appendString(b, 3, m.Markup)
	for i := range m.Patches {
		b = appendBytes(b, 4, m.Patches[i].MarshalVT())
	}
	b = appendString(b, 5, m.Error)
	return b
}

func (m *UIViewFrame) UnmarshalVT(b []byte) error {
	for len(b) > 0 {
		f, wt, rest, err := consumeTag(b)
		if err != nil {
			return err
		}
		switch {
		case f == 1 && wt == wireVarint:
			v, r, err := consumeVarint(rest)
			if err != nil {
				return err
			}
			m.Version, b = v, r
		case f == 2 && wt == wireVarint:
			v, r, err := consumeVarint(rest)
			if err != nil {
				return err
			}
			m.Full, b = v != 0, r
		case f == 3 && wt == wireBytes:
			v, r, err := consumeBytes(rest)
			if err != nil {
				return err
			}
			m.Markup, b = string(v), r
		case f == 5 && wt == wireBytes:
			v, r, err := consumeBytes(rest)
			if err != nil {
				return err
			}
			m.Error, b = string(v), r
		default:
			if b, err = skipField(rest, wt); err != nil {
				return err
			}
		}
	}
	return nil
}

type UIInputParams struct {
	View  string
	ID    string
	Event string
	Value string
}

func (m *UIInputParams) MarshalVT() []byte {
	var b []byte
	b = appendString(b, 1, m.View)
	b = appendString(b, 2, m.ID)
	b = appendString(b, 3, m.Event)
	b = appendString(b, 4, m.Value)
	return b
}

func (m *UIInputParams) UnmarshalVT(b []byte) error {
	for len(b) > 0 {
		f, wt, rest, err := consumeTag(b)
		if err != nil {
			return err
		}
		switch {
		case f == 1 && wt == wireBytes:
			v, r, err := consumeBytes(rest)
			if err != nil {
				return err
			}
			m.View, b = string(v), r
		case f == 2 && wt == wireBytes:
			v, r, err := consumeBytes(rest)
			if err != nil {
				return err
			}
			m.ID, b = string(v), r
		case f == 3 && wt == wireBytes:
			v, r, err := consumeBytes(rest)
			if err != nil {
				return err
			}
			m.Event, b = string(v), r
		case f == 4 && wt == wireBytes:
			v, r, err := consumeBytes(rest)
			if err != nil {
				return err
			}
			m.Value, b = string(v), r
		default:
			if b, err = skipField(rest, wt); err != nil {
				return err
			}
		}
	}
	return nil
}

type UIInputResult struct{ Note string }

func (m *UIInputResult) MarshalVT() []byte { return appendString(nil, 1, m.Note) }

type FrameNotice struct {
	Path   string
	Width  int32
	Height int32
	Stride int32
	Seq    uint64
}

func (m *FrameNotice) MarshalVT() []byte {
	var b []byte
	b = appendString(b, 1, m.Path)
	b = appendInt32(b, 2, m.Width)
	b = appendInt32(b, 3, m.Height)
	b = appendInt32(b, 4, m.Stride)
	b = appendUint64(b, 5, m.Seq)
	return b
}

func (m *FrameNotice) UnmarshalVT(b []byte) error {
	for len(b) > 0 {
		f, wt, rest, err := consumeTag(b)
		if err != nil {
			return err
		}
		switch {
		case f == 1 && wt == wireBytes:
			v, r, err := consumeBytes(rest)
			if err != nil {
				return err
			}
			m.Path, b = string(v), r
		case f == 2 && wt == wireVarint:
			v, r, err := consumeVarint(rest)
			if err != nil {
				return err
			}
			m.Width, b = int32(v), r
		case f == 3 && wt == wireVarint:
			v, r, err := consumeVarint(rest)
			if err != nil {
				return err
			}
			m.Height, b = int32(v), r
		case f == 4 && wt == wireVarint:
			v, r, err := consumeVarint(rest)
			if err != nil {
				return err
			}
			m.Stride, b = int32(v), r
		case f == 5 && wt == wireVarint:
			v, r, err := consumeVarint(rest)
			if err != nil {
				return err
			}
			m.Seq, b = v, r
		default:
			if b, err = skipField(rest, wt); err != nil {
				return err
			}
		}
	}
	return nil
}

type ViewportResizeParams struct {
	Width  int32
	Height int32
	Scale  float64
}

func (m *ViewportResizeParams) UnmarshalVT(b []byte) error {
	for len(b) > 0 {
		f, wt, rest, err := consumeTag(b)
		if err != nil {
			return err
		}
		switch {
		case f == 1 && wt == wireVarint:
			v, r, err := consumeVarint(rest)
			if err != nil {
				return err
			}
			m.Width, b = int32(v), r
		case f == 2 && wt == wireVarint:
			v, r, err := consumeVarint(rest)
			if err != nil {
				return err
			}
			m.Height, b = int32(v), r
		case f == 3 && wt == wireFixed64:
			v, r, err := consumeFixed64(rest)
			if err != nil {
				return err
			}
			m.Scale, b = math.Float64frombits(v), r
		default:
			if b, err = skipField(rest, wt); err != nil {
				return err
			}
		}
	}
	return nil
}

type InputClickParams struct {
	X      float64
	Y      float64
	Button int32
}

func (m *InputClickParams) UnmarshalVT(b []byte) error {
	for len(b) > 0 {
		f, wt, rest, err := consumeTag(b)
		if err != nil {
			return err
		}
		switch {
		case f == 1 && wt == wireFixed64:
			v, r, err := consumeFixed64(rest)
			if err != nil {
				return err
			}
			m.X, b = math.Float64frombits(v), r
		case f == 2 && wt == wireFixed64:
			v, r, err := consumeFixed64(rest)
			if err != nil {
				return err
			}
			m.Y, b = math.Float64frombits(v), r
		case f == 3 && wt == wireVarint:
			v, r, err := consumeVarint(rest)
			if err != nil {
				return err
			}
			m.Button, b = int32(v), r
		default:
			if b, err = skipField(rest, wt); err != nil {
				return err
			}
		}
	}
	return nil
}

type InputHoverParams struct {
	X float64
	Y float64
}

func (m *InputHoverParams) UnmarshalVT(b []byte) error {
	for len(b) > 0 {
		f, wt, rest, err := consumeTag(b)
		if err != nil {
			return err
		}
		switch {
		case f == 1 && wt == wireFixed64:
			v, r, err := consumeFixed64(rest)
			if err != nil {
				return err
			}
			m.X, b = math.Float64frombits(v), r
		case f == 2 && wt == wireFixed64:
			v, r, err := consumeFixed64(rest)
			if err != nil {
				return err
			}
			m.Y, b = math.Float64frombits(v), r
		default:
			if b, err = skipField(rest, wt); err != nil {
				return err
			}
		}
	}
	return nil
}

type InputScrollParams struct {
	DX float64
	DY float64
}

func (m *InputScrollParams) UnmarshalVT(b []byte) error {
	for len(b) > 0 {
		f, wt, rest, err := consumeTag(b)
		if err != nil {
			return err
		}
		switch {
		case f == 1 && wt == wireFixed64:
			v, r, err := consumeFixed64(rest)
			if err != nil {
				return err
			}
			m.DX, b = math.Float64frombits(v), r
		case f == 2 && wt == wireFixed64:
			v, r, err := consumeFixed64(rest)
			if err != nil {
				return err
			}
			m.DY, b = math.Float64frombits(v), r
		default:
			if b, err = skipField(rest, wt); err != nil {
				return err
			}
		}
	}
	return nil
}

type InputKeyParams struct {
	Name  string
	Rune  string
	Ctrl  bool
	Alt   bool
	Shift bool
	Meta  bool
}

func (m *InputKeyParams) UnmarshalVT(b []byte) error {
	for len(b) > 0 {
		f, wt, rest, err := consumeTag(b)
		if err != nil {
			return err
		}
		switch {
		case f == 1 && wt == wireBytes:
			v, r, err := consumeBytes(rest)
			if err != nil {
				return err
			}
			m.Name, b = string(v), r
		case f == 2 && wt == wireBytes:
			v, r, err := consumeBytes(rest)
			if err != nil {
				return err
			}
			m.Rune, b = string(v), r
		case f == 3 && wt == wireVarint:
			v, r, err := consumeVarint(rest)
			if err != nil {
				return err
			}
			m.Ctrl, b = v != 0, r
		case f == 4 && wt == wireVarint:
			v, r, err := consumeVarint(rest)
			if err != nil {
				return err
			}
			m.Alt, b = v != 0, r
		case f == 5 && wt == wireVarint:
			v, r, err := consumeVarint(rest)
			if err != nil {
				return err
			}
			m.Shift, b = v != 0, r
		case f == 6 && wt == wireVarint:
			v, r, err := consumeVarint(rest)
			if err != nil {
				return err
			}
			m.Meta, b = v != 0, r
		default:
			if b, err = skipField(rest, wt); err != nil {
				return err
			}
		}
	}
	return nil
}

type InputPasteParams struct {
	Text string
}

func (m *InputPasteParams) UnmarshalVT(b []byte) error {
	for len(b) > 0 {
		f, wt, rest, err := consumeTag(b)
		if err != nil {
			return err
		}
		switch {
		case f == 1 && wt == wireBytes:
			v, r, err := consumeBytes(rest)
			if err != nil {
				return err
			}
			m.Text, b = string(v), r
		default:
			if b, err = skipField(rest, wt); err != nil {
				return err
			}
		}
	}
	return nil
}
