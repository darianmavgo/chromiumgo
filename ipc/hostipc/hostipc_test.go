package hostipc

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

func TestHostIPCProtobufStreams(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	svc, err := NewService(ctx, Options{
		Width:  640,
		Height: 400,
		Scale:  1,
	})
	if err != nil {
		t.Fatal(err)
	}

	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	done := make(chan error, 1)
	go func() { done <- svc.Serve(ctx, c2) }()

	// 1. Ping over binary protobuf RequestHeader / ResponseHeader
	req := RequestHeader{Method: "ping"}
	if err := WriteFrame(c1, Frame{StreamID: 1, Kind: FrameRequest, Payload: req.MarshalVT()}); err != nil {
		t.Fatal(err)
	}
	rf, err := ReadFrame(c1)
	if err != nil {
		t.Fatal(err)
	}
	if rf.StreamID != 1 || rf.Kind != FrameResponse {
		t.Fatalf("ping frame = %+v", rf)
	}
	var resp ResponseHeader
	if err := resp.UnmarshalVT(rf.Payload); err != nil || !resp.Ok {
		t.Fatalf("ping resp = %+v err=%v", resp, err)
	}
	var ping PingResult
	if err := ping.UnmarshalVT(resp.Result); err != nil || ping.Engine != "chromiumgo" {
		t.Fatalf("ping result = %+v err=%v", ping, err)
	}

	// 2. Subscribe to ui.view (XAML) stream on StreamID 2
	vp := UIViewParams{View: "browser", Format: "xaml"}
	vreq := RequestHeader{Method: "ui.view", Params: vp.MarshalVT()}
	if err := WriteFrame(c1, Frame{StreamID: 2, Kind: FrameRequest, Payload: vreq.MarshalVT()}); err != nil {
		t.Fatal(err)
	}
	var gotView UIViewFrame
	for i := 0; i < 4 && gotView.Markup == ""; i++ {
		f, err := ReadFrame(c1)
		if err != nil {
			t.Fatal(err)
		}
		if f.StreamID == 2 && f.Kind == FrameData {
			if err := gotView.UnmarshalVT(f.Payload); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !gotView.Full || !strings.Contains(gotView.Markup, `x:Name="omnibox"`) {
		t.Fatalf("unexpected UIViewFrame: %+v", gotView)
	}

	// 3. Send ui.input (tab_new) on StreamID 3 and expect updated UIViewFrame on StreamID 2
	inp := UIInputParams{View: "browser", ID: "tab_new", Event: "click"}
	ireq := RequestHeader{Method: "ui.input", Params: inp.MarshalVT()}
	if err := WriteFrame(c1, Frame{StreamID: 3, Kind: FrameRequest, Payload: ireq.MarshalVT()}); err != nil {
		t.Fatal(err)
	}
	var updated UIViewFrame
	for i := 0; i < 6 && updated.Version <= gotView.Version; i++ {
		f, err := ReadFrame(c1)
		if err != nil {
			t.Fatal(err)
		}
		if f.StreamID == 2 && f.Kind == FrameData {
			if err := updated.UnmarshalVT(f.Payload); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !strings.Contains(updated.Markup, `x:Name="tab_select_2"`) {
		t.Fatalf("expected tab_select_2 after tab_new, got:\n%s", updated.Markup)
	}

	_ = c1.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("server did not exit on EOF")
	}
}
