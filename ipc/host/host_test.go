//go:build !windows

package host

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/darianmavgo/chromiumgo/browser"
	"github.com/darianmavgo/chromiumgo/ipc/uilink"
	"github.com/darianmavgo/chromiumgo/net/fetch"
	"github.com/darianmavgo/chromiumgo/store"
)

func testPair(t *testing.T) (io.ReadWriteCloser, io.ReadWriteCloser) {
	t.Helper()
	if runtime.GOOS == "windows" {
		return net.Pipe()
	}
	u, e, err := uilink.Socketpair()
	if err != nil {
		t.Fatal(err)
	}
	return u, e
}

func TestHostServiceTabsOmniboxAndFrameBuffer(t *testing.T) {
	srvHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/page2" {
			_, _ = w.Write([]byte(`<!doctype html><html><head><title>Second Page</title></head><body><h1>Page Two</h1></body></html>`))
			return
		}
		_, _ = w.Write([]byte(`<!doctype html><html><head><title>Home Page</title></head><body style="margin:0"><a href="/page2">Go Page 2</a></body></html>`))
	}))
	defer srvHTTP.Close()

	uiEnd, engEnd := testPair(t)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	svc, err := NewService(ctx, Options{
		InitialURL: srvHTTP.URL + "/",
		Width:      800,
		Height:     600,
		Scale:      2,
	})
	if err != nil {
		t.Fatal(err)
	}
	frameDir := svc.frameDir

	svcDone := make(chan error, 1)
	go func() { svcDone <- svc.Serve(ctx, engEnd) }()

	states := make(chan browser.StateSnapshot, 32)
	frames := make(chan FrameNotice, 32)
	cli := uilink.NewClient(uiEnd)
	cli.OnNotice = func(method string, params json.RawMessage) {
		switch method {
		case NoticeState:
			var st browser.StateSnapshot
			if json.Unmarshal(params, &st) == nil {
				states <- st
			}
		case NoticeFrame:
			var fr FrameNotice
			if json.Unmarshal(params, &fr) == nil {
				frames <- fr
			}
		}
	}

	h, err := cli.Hello(ctx, "test-mac-ui", "0.2")
	if err != nil || h.Name != "chromiumgo" {
		t.Fatalf("hello=%+v err=%v", h, err)
	}

	waitState := func(pred func(browser.StateSnapshot) bool) browser.StateSnapshot {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case st := <-states:
				if pred(st) {
					return st
				}
			case <-deadline:
				t.Fatal("timed out waiting for expected state notice")
			}
		}
	}

	// Tab 1 finishes loading Home Page.
	st := waitState(func(s browser.StateSnapshot) bool {
		return len(s.Tabs) == 1 && !s.Tabs[0].Loading && s.Tabs[0].Title == "Home Page"
	})
	tab1 := st.Tabs[0].ID

	// Verify double-buffered RGBA frame file exists with expected 1600x1200x4 bytes.
	var fr FrameNotice
	select {
	case fr = <-frames:
	case <-time.After(3 * time.Second):
		t.Fatal("missing frame notice")
	}
	if fr.Width != 1600 || fr.Height != 1200 || fr.Format != "rgba8" {
		t.Fatalf("unexpected frame notice: %+v", fr)
	}
	rawPix, err := os.ReadFile(fr.Path)
	if err != nil || len(rawPix) != fr.Stride*fr.Height {
		t.Fatalf("frame file len=%d want=%d err=%v", len(rawPix), fr.Stride*fr.Height, err)
	}

	// Open Tab 2 via IPC.
	var t2 TabResult
	if err := cli.Call(ctx, MethodTabNew, TabNewParams{URL: srvHTTP.URL + "/page2"}, &t2, nil); err != nil {
		t.Fatal(err)
	}
	st = waitState(func(s browser.StateSnapshot) bool {
		return len(s.Tabs) == 2 && s.ActiveTabID == t2.TabID && !s.Tabs[1].Loading && s.Tabs[1].Title == "Second Page"
	})

	// Omnibox suggestions over IPC should return both tab switch and search.
	var sug SuggestResult
	if err := cli.Call(ctx, MethodOmniboxSuggest, SuggestParams{Query: "Home"}, &sug, nil); err != nil {
		t.Fatal(err)
	}
	if len(sug.Suggestions) < 2 {
		t.Fatalf("expected >=2 suggestions, got %+v", sug.Suggestions)
	}

	// Switch back to tab 1, then close UI end -> engine exits and cleans temp frameDir.
	if err := cli.Call(ctx, MethodTabSelect, TabIDParams{TabID: tab1}, nil, nil); err != nil {
		t.Fatal(err)
	}
	_ = cli.Close()
	select {
	case <-svcDone:
	case <-time.After(3 * time.Second):
		t.Fatal("service did not exit on EOF")
	}
	if _, err := os.Stat(frameDir); !os.IsNotExist(err) {
		t.Fatalf("expected temp frameDir %s to be cleaned up on exit", frameDir)
	}
}

func TestSpawnedEngineProcessOverInheritedFD(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "chromiumgo-engine")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-o", bin, "../../cmd/chromiumgo-engine")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build chromiumgo-engine: %v\n%s", err, out)
	}

	profDir := t.TempDir()
	var cmd *exec.Cmd
	var uiEnd io.ReadWriteCloser
	if runtime.GOOS == "windows" {
		cmd = exec.Command(bin, "--ui-stdio", "--devtools-sock", "none", "--profile", profDir, "--width", "640", "--height", "480", "--scale", "1")
		inPipe, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		outPipe, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		uiEnd = uilink.WrapPipes(outPipe, inPipe)
	} else {
		var engEnd *os.File
		var err error
		uiEnd, engEnd, err = uilink.Socketpair()
		if err != nil {
			t.Fatal(err)
		}
		cmd = exec.Command(bin, "--ui-fd", "3", "--profile", profDir, "--width", "640", "--height", "480", "--scale", "1")
		cmd.ExtraFiles = []*os.File{engEnd} // inherited as fd 3
		if err := cmd.Start(); err != nil {
			_ = uiEnd.Close()
			_ = engEnd.Close()
			t.Fatal(err)
		}
		_ = engEnd.Close()
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cli := uilink.NewClient(uiEnd)
	h, err := cli.Hello(ctx, "spawn-test", "0.2")
	if err != nil || h.Proto != uilink.Proto || h.Name != "chromiumgo" {
		t.Fatalf("spawned engine hello=%+v err=%v", h, err)
	}

	var ping PingResult
	if err := cli.Call(ctx, MethodPing, nil, &ping, nil); err != nil || !ping.OK {
		t.Fatalf("ping=%+v err=%v", ping, err)
	}

	// Open a new tab to chromiumgo://about and snapshot its rendered PNG.
	var tabRes TabResult
	if err := cli.Call(ctx, MethodTabNew, TabNewParams{URL: browser.URLAbout}, &tabRes, nil); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)

	var st browser.StateSnapshot
	if err := cli.Call(ctx, MethodStateGet, nil, &st, nil); err != nil {
		t.Fatal(err)
	}
	if len(st.Tabs) != 2 || !strings.Contains(st.Tabs[1].URL, "chromiumgo://about") {
		t.Fatalf("unexpected tabs: %+v", st.Tabs)
	}

	shotPath := filepath.Join(t.TempDir(), "snap.png")
	var snap SnapshotResult
	if err := cli.Call(ctx, MethodFrameSnapshot, SnapshotParams{Path: shotPath}, &snap, nil); err != nil {
		t.Fatal(err)
	}
	if snap.Width != 640 || snap.Height != 480 {
		t.Fatalf("unexpected snapshot size: %+v", snap)
	}
	if info, err := os.Stat(shotPath); err != nil || info.Size() == 0 {
		t.Fatalf("missing snapshot file %s: %v", shotPath, err)
	}

	// Closing UI end must cleanly terminate child process with exit 0.
	_ = cli.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatalf("engine did not exit cleanly on UI EOF: %v", err)
	}
}

func TestIPCSetUserAgentReportsToServer(t *testing.T) {
	var lastUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastUA = r.Header.Get("User-Agent")
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte("<!doctype html><title>UA</title><p>ok</p>"))
	}))
	defer srv.Close()

	st, err := store.Open(filepath.Join(t.TempDir(), "chromiumgo.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	uiEnd, engEnd := testPair(t)
	defer uiEnd.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	svc, err := NewService(ctx, Options{
		Fetcher:    fetch.New(),
		Store:      st,
		InitialURL: browser.URLAbout,
		Width:      640,
		Height:     480,
		Scale:      1,
	})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- svc.Serve(ctx, engEnd) }()

	cli := uilink.NewClient(uiEnd)
	if _, err := cli.Hello(ctx, "ua-test", "0.2"); err != nil {
		t.Fatal(err)
	}

	var uaRes UserAgentResult
	if err := cli.Call(ctx, MethodSetUserAgent, SetUserAgentParams{UserAgent: "safari"}, &uaRes, nil); err != nil {
		t.Fatal(err)
	}
	wantSafari := fetch.ResolveUserAgent("safari")
	if uaRes.UserAgent != wantSafari {
		t.Fatalf("SetUserAgent(safari) = %q, want %q", uaRes.UserAgent, wantSafari)
	}

	if err := cli.Call(ctx, MethodNavGo, NavParams{Input: srv.URL}, nil, nil); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		var snap browser.StateSnapshot
		if err := cli.Call(ctx, MethodStateGet, nil, &snap, nil); err == nil {
			if len(snap.Tabs) > 0 && !snap.Tabs[0].Loading && snap.Tabs[0].URL == srv.URL {
				if snap.UserAgent != wantSafari {
					t.Fatalf("StateSnapshot.UserAgent = %q, want %q", snap.UserAgent, wantSafari)
				}
				break
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	if lastUA != wantSafari {
		t.Fatalf("server received User-Agent %q, want %q", lastUA, wantSafari)
	}

	_ = cli.Call(ctx, MethodEngineShutdown, nil, nil, nil)
	<-done
}
