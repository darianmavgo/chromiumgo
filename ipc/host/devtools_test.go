//go:build !windows

package host

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/darianmavgo/chromiumgo/browser"
	"github.com/darianmavgo/chromiumgo/ipc/uilink"
	"github.com/darianmavgo/chromiumgo/net/fetch"
)

func TestDevToolsRPCAndAttachSocket(t *testing.T) {
	httpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<!doctype html><html><head><title>Attach Page</title></head><body><h1 id="hdr">Hi</h1><script>console.log("attach-ready");</script></body></html>`))
	}))
	defer httpSrv.Close()

	// Use a short /tmp directory on Unix so the AF_UNIX path stays under macOS's 104-byte sun_path limit.
	baseTmp := "/tmp"
	if runtime.GOOS == "windows" {
		baseTmp = ""
	}
	sockDir, err := os.MkdirTemp(baseTmp, "cgo-dt-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockDir) })
	sockPath := filepath.Join(sockDir, "dt.sock")
	uiEnd, engEnd := testPair(t)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	svc, err := NewService(ctx, Options{
		Fetcher:        fetch.New(),
		InitialURL:     httpSrv.URL,
		Width:          640,
		Height:         480,
		Scale:          1.0,
		DevToolsSocket: sockPath,
	})
	if err != nil {
		t.Fatal(err)
	}

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- svc.Serve(ctx, engEnd)
	}()

	primary := uilink.NewClient(uiEnd)
	if _, err := primary.Hello(ctx, "test-ui", "0.2"); err != nil {
		t.Fatalf("primary hello: %v", err)
	}

	// Wait for initial load and devtools.sock creation.
	deadline := time.Now().Add(5 * time.Second)
	var attachConn net.Conn
	for time.Now().Before(deadline) {
		var st browser.StateSnapshot
		if err := primary.Call(ctx, MethodStateGet, nil, &st, nil); err == nil && len(st.Tabs) > 0 && !st.Tabs[0].Loading {
			if c, derr := net.DialTimeout("unix", sockPath, time.Second); derr == nil {
				attachConn = c
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
	}
	if attachConn == nil {
		t.Fatalf("failed to attach to %s", sockPath)
	}

	// Second concurrent CLI client attaches over devtools.sock.
	dev := uilink.NewClient(attachConn)
	h, err := dev.Hello(ctx, "test-cli", "0.2")
	if err != nil {
		t.Fatalf("devtools hello: %v", err)
	}
	if h.Name != "chromiumgo-devtools" {
		t.Fatalf("unexpected devtools server name: %q", h.Name)
	}

	var dt browser.DevToolsState
	if err := dev.Call(ctx, MethodDevToolsGet, TabIDParams{}, &dt, nil); err != nil {
		t.Fatalf("devtools.get: %v", err)
	}
	if len(dt.Console) == 0 || !strings.Contains(dt.Console[0].Text, "attach-ready") {
		t.Fatalf("unexpected console over attach socket: %+v", dt.Console)
	}

	var ev browser.DevToolsEvalResult
	if err := dev.Call(ctx, MethodDevToolsEval, DevToolsEvalParams{Expr: `document.getElementById("hdr").textContent = "Updated"; 2 + 2`}, &ev, nil); err != nil {
		t.Fatalf("devtools.eval: %v", err)
	}
	if !ev.OK || ev.Value != "4" {
		t.Fatalf("unexpected eval result: %+v", ev)
	}

	var domRes browser.DevToolsDOMResult
	if err := dev.Call(ctx, MethodDevToolsDOM, DevToolsDOMParams{Selector: "#hdr"}, &domRes, nil); err != nil {
		t.Fatalf("devtools.dom: %v", err)
	}
	if domRes.Total != 1 || domRes.Elements[0].Text != "Updated" {
		t.Fatalf("unexpected dom result: %+v", domRes)
	}

	var rep DevToolsReportResult
	if err := dev.Call(ctx, MethodDevToolsReport, TabIDParams{}, &rep, nil); err != nil {
		t.Fatalf("devtools.report: %v", err)
	}
	if !strings.Contains(rep.Markdown, "Attach Page") {
		t.Fatalf("unexpected report: %s", rep.Markdown)
	}

	// Closing attached CLI must NOT shut down the primary browser engine!
	_ = dev.Close()
	var ping PingResult
	if err := primary.Call(ctx, MethodPing, nil, &ping, nil); err != nil || !ping.OK {
		t.Fatalf("primary link broken after devtools client disconnect: err=%v ping=%+v", err, ping)
	}

	// Clean shutdown via primary UI link close.
	_ = primary.Close()
	select {
	case <-serveErr:
	case <-time.After(5 * time.Second):
		t.Fatal("Service.Serve did not exit after primary UI close")
	}
}
