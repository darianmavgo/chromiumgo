package uilink

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"runtime"
	"testing"
	"time"
)

func TestUILinkSocketpairProtocol(t *testing.T) {
	var uiEnd, engEnd io.ReadWriteCloser
	if runtime.GOOS == "windows" {
		c1, c2 := net.Pipe()
		uiEnd, engEnd = c1, c2
	} else {
		var err error
		uiEnd, engEnd, err = Socketpair()
		if err != nil {
			t.Fatal(err)
		}
	}
	notices := make(chan Notice, 8)
	srv := &Server{
		Name:    "chromiumgo-test",
		Version: "0.1",
		Notices: notices,
		Handlers: map[string]Handler{
			"echo": func(ctx context.Context, c *Call) (any, error) {
				var in struct{ Text string }
				if err := c.Decode(&in); err != nil {
					return nil, err
				}
				_ = c.Emit(ctx, "chunk", map[string]string{"part": in.Text})
				return map[string]string{"echo": in.Text}, nil
			},
			"boom": func(context.Context, *Call) (any, error) {
				panic("kaboom")
			},
			"wait": func(ctx context.Context, _ *Call) (any, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			},
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srvDone := make(chan error, 1)
	go func() { srvDone <- srv.Serve(ctx, engEnd) }()

	gotNotice := make(chan string, 1)
	cli := NewClient(uiEnd)
	cli.OnNotice = func(method string, params json.RawMessage) {
		gotNotice <- method + ":" + string(params)
	}

	// Call before hello must fail.
	if err := cli.Call(ctx, "echo", nil, nil, nil); err == nil {
		t.Fatal("expected error before hello")
	}

	h, err := cli.Hello(ctx, "test-ui", "0.1")
	if err != nil || h.Proto != Proto || h.Name != "chromiumgo-test" {
		t.Fatalf("hello = %+v err=%v", h, err)
	}

	// Streamed call.
	var streamed string
	var out struct{ Echo string }
	if err := cli.Call(ctx, "echo", map[string]string{"Text": "hi"}, &out, func(m string, p json.RawMessage) {
		streamed = m + ":" + string(p)
	}); err != nil {
		t.Fatal(err)
	}
	if out.Echo != "hi" || streamed != `chunk:{"part":"hi"}` {
		t.Fatalf("echo=%q streamed=%q", out.Echo, streamed)
	}

	// Panicking handler becomes a RemoteError, keeping link alive.
	var re *RemoteError
	if err := cli.Call(ctx, "boom", nil, nil, nil); !errors.As(err, &re) {
		t.Fatalf("expected RemoteError on panic, got %v", err)
	}

	// Unsolicited notice (id 0).
	notices <- Notice{Method: "state", Params: map[string]int{"tabs": 2}}
	select {
	case n := <-gotNotice:
		if n != `state:{"tabs":2}` {
			t.Fatalf("notice = %q", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for notice")
	}

	// Cancellation.
	cctx, ccancel := context.WithTimeout(ctx, 30*time.Millisecond)
	defer ccancel()
	if err := cli.Call(cctx, "wait", nil, nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}

	// Closing UI end stops server cleanly via EOF.
	_ = cli.Close()
	select {
	case <-srvDone:
	case <-time.After(2 * time.Second):
		t.Fatal("server did not exit on UI EOF")
	}
}
