// Command chromiumgo-uictl is a Go UI & DevTools controller (mirroring
// godeep/tools/uictl) that can either:
//   - attach to a live running ChromiumGo instance over its DevTools AF_UNIX socket (--attach), OR
//   - spawn chromiumgo-engine over an inherited AF_UNIX socketpair (--engine PATH)
//
// Examples:
//
//	# Attach to a running ChromiumGo.app instance and inspect console, network, or evaluate JS:
//	go run ./cmd/chromiumgo-uictl --attach --console --network
//	go run ./cmd/chromiumgo-uictl --attach --eval 'document.title'
//	go run ./cmd/chromiumgo-uictl --attach --dom 'input, button'
//	go run ./cmd/chromiumgo-uictl --attach --repl
//	go run ./cmd/chromiumgo-uictl --attach --report
//
//	# Spawn headless chromiumgo-engine, navigate, inspect, and capture a screenshot:
//	go run ./cmd/chromiumgo-uictl --engine ./bin/chromiumgo-engine --url https://example.com --console --shot out.png
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/darianmavgo/chromiumgo/browser"
	"github.com/darianmavgo/chromiumgo/ipc/host"
	"github.com/darianmavgo/chromiumgo/ipc/uilink"
	"github.com/darianmavgo/chromiumgo/profiles"
	"github.com/darianmavgo/chromiumgo/store"
)

func main() {
	enginePath := flag.String("engine", "", "path to chromiumgo-engine binary (launches standalone instance)")
	attach := flag.Bool("attach", false, "attach to a running ChromiumGo instance via its devtools.sock")
	sockPath := flag.String("sock", "", "explicit DevTools AF_UNIX socket path (implies --attach)")
	profile := flag.String("profile", "", "profile directory (default $CHROMIUMGO_PROFILE or ~/.chromiumgo)")
	urlStr := flag.String("url", "", "URL or omnibox query to open")
	tabID := flag.Int("tab", 0, "target tab ID for DevTools commands (0 = active tab)")
	suggest := flag.String("suggest", "", "query omnibox suggestions and print them")
	shot := flag.String("shot", "", "save rendered viewport PNG to this path")
	showConsole := flag.Bool("console", false, "print JS console entries for the tab")
	showNetwork := flag.Bool("network", false, "print network requests for the tab")
	evalExpr := flag.String("eval", "", "evaluate a JavaScript expression in the tab and print the result")
	domSelector := flag.String("dom", "", "inspect DOM elements matching CSS selector (use \"*\" or --tree for full tree)")
	showTree := flag.Bool("tree", false, "print pretty-printed live DOM tree")
	showReport := flag.Bool("report", false, "print Markdown diagnostics bundle")
	replMode := flag.Bool("repl", false, "start an interactive JS console REPL against the tab")
	clearTarget := flag.String("clear", "", "clear telemetry before running (\"console\", \"network\", or \"all\")")
	userAgent := flag.String("user-agent", "", "set User-Agent preset or custom string (use \"default\" to reset)")
	clickXY := flag.String("click", "", "click at CSS coordinates x,y (e.g. 350,275)")
	doAutofill := flag.Bool("autofill", false, "query autofill suggestions for the focused field and apply the top match")
	fillSecret := flag.Bool("fill-secret", false, "fill saved encrypted SQLite credential for the active tab's origin")
	submitSecret := flag.Bool("submit-secret", false, "submit login form after --fill-secret")
	pressEnter := flag.Bool("press-enter", false, "send an Enter keypress after click/autofill")
	waitDur := flag.Duration("wait", 0, "extra duration to wait after page load before inspecting/screenshotting (e.g. 3s)")
	afterWait := flag.Duration("after-wait", 0, "duration to wait after click/autofill/eval before console/network/shot (e.g. 4s)")
	showBodies := flag.Bool("bodies", false, "include request/response body previews with --network")
	flag.Parse()

	useAttach := *attach || *sockPath != ""
	if !useAttach && *enginePath == "" {
		fmt.Fprintln(os.Stderr, "usage: chromiumgo-uictl (--attach [--sock PATH] | --engine PATH) [flags]")
		fmt.Fprintln(os.Stderr, "  flags: --url URL --console --network --eval JS --dom SELECTOR --tree --report --repl --shot out.png")
		os.Exit(2)
	}

	var rw io.ReadWriteCloser
	var cmd *exec.Cmd
	var err error

	if useAttach {
		p := *sockPath
		if p == "" {
			p = filepath.Join(profiles.Dir(*profile), "devtools.sock")
		}
		conn, derr := net.DialTimeout("unix", p, 5*time.Second)
		if derr != nil {
			fail(fmt.Errorf("attach %s: %w (is ChromiumGo running?)", p, derr))
		}
		rw = conn
	} else if runtime.GOOS == "windows" {
		args := []string{"--ui-stdio", "--devtools-sock", "none"}
		if *profile != "" {
			args = append(args, "--profile", *profile)
		}
		if *userAgent != "" {
			args = append(args, "--user-agent", *userAgent)
		}
		if *urlStr != "" {
			args = append(args, "--url", *urlStr)
		}
		cmd = exec.Command(*enginePath, args...)
		stdinPipe, perr := cmd.StdinPipe()
		if perr != nil {
			fail(perr)
		}
		stdoutPipe, perr := cmd.StdoutPipe()
		if perr != nil {
			fail(perr)
		}
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			_ = stdinPipe.Close()
			_ = stdoutPipe.Close()
			fail(err)
		}
		rw = uilink.WrapPipes(stdoutPipe, stdinPipe)
	} else {
		uiEnd, engEnd, serr := uilink.Socketpair()
		if serr != nil {
			fail(serr)
		}
		args := []string{"--ui-fd", "3", "--devtools-sock", "none"}
		if *profile != "" {
			args = append(args, "--profile", *profile)
		}
		if *userAgent != "" {
			args = append(args, "--user-agent", *userAgent)
		}
		if *urlStr != "" {
			args = append(args, "--url", *urlStr)
		}
		cmd = exec.Command(*enginePath, args...)
		cmd.ExtraFiles = []*os.File{engEnd} // inherited as fd 3
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			_ = uiEnd.Close()
			_ = engEnd.Close()
			fail(err)
		}
		_ = engEnd.Close() // Rule 2: only the child holds its end of the socketpair
		rw = uiEnd
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	if *replMode {
		cancel()
		ctx, cancel = context.WithCancel(context.Background())
	}
	defer cancel()

	stateCh := make(chan browser.StateSnapshot, 16)
	cli := uilink.NewClient(rw)
	cli.OnNotice = func(method string, params json.RawMessage) {
		if method == host.NoticeState {
			var st browser.StateSnapshot
			if json.Unmarshal(params, &st) == nil {
				select {
				case stateCh <- st:
				default:
				}
			}
		}
	}

	h, err := cli.Hello(ctx, "chromiumgo-uictl", "0.2")
	if err != nil {
		fail(err)
	}
	fmt.Printf("connected: engine=%s version=%s proto=%d\n", h.Name, h.Version, h.Proto)

	if useAttach && *userAgent != "" {
		var uaRes host.UserAgentResult
		if err := cli.Call(ctx, host.MethodSetUserAgent, host.SetUserAgentParams{UserAgent: *userAgent}, &uaRes, nil); err != nil {
			fail(err)
		}
		fmt.Printf("user_agent: %s\n", uaRes.UserAgent)
	}

	if useAttach && *urlStr != "" {
		if err := cli.Call(ctx, host.MethodNavGo, host.NavParams{TabID: *tabID, Input: *urlStr}, nil, nil); err != nil {
			fail(err)
		}
		waitUntilLoaded(ctx, cli, *tabID, 12*time.Second)
	} else if !useAttach {
		deadline := time.After(12 * time.Second)
	waitLoad:
		for {
			select {
			case st := <-stateCh:
				if len(st.Tabs) > 0 && !st.Tabs[0].Loading {
					break waitLoad
				}
			case <-deadline:
				break waitLoad
			}
		}
	}
	if *waitDur > 0 {
		time.Sleep(*waitDur)
	}

	var st browser.StateSnapshot
	if err := cli.Call(ctx, host.MethodStateGet, nil, &st, nil); err == nil {
		for _, t := range st.Tabs {
			if (*tabID == 0 && t.ID == st.ActiveTabID) || t.ID == *tabID {
				fmt.Printf("tab #%d: %q (%s) [console_errs=%d net_errs=%d commit=%s]\n",
					t.ID, t.Title, t.URL, t.ConsoleErrors, t.NetworkErrors, st.BuildCommit)
				break
			}
		}
	}

	if *clearTarget != "" {
		if err := cli.Call(ctx, host.MethodDevToolsClear, host.DevToolsClearParams{TabID: *tabID, Target: *clearTarget}, nil, nil); err != nil {
			fail(err)
		}
	}

	if *clickXY != "" {
		parts := strings.Split(*clickXY, ",")
		if len(parts) == 2 {
			var cx, cy float64
			fmt.Sscanf(strings.TrimSpace(parts[0]), "%f", &cx)
			fmt.Sscanf(strings.TrimSpace(parts[1]), "%f", &cy)
			if err := cli.Call(ctx, host.MethodInputClick, host.ClickParams{X: cx, Y: cy, Button: 1}, nil, nil); err != nil {
				fail(err)
			}
			fmt.Printf("clicked (%.0f, %.0f)\n", cx, cy)
		}
	}

	if *doAutofill {
		var items []store.AutofillEntry
		if err := cli.Call(ctx, host.MethodAutofillSuggest, nil, &items, nil); err != nil {
			fail(err)
		}
		fmt.Printf("autofill suggestions: %d\n", len(items))
		if len(items) > 0 {
			top := items[0]
			var ar host.OKResult
			if err := cli.Call(ctx, host.MethodAutofillApply, host.AutofillApplyParams{Value: top.Value}, &ar, nil); err != nil {
				fail(err)
			}
			fmt.Printf("autofill applied field=%q (matched %d suggestions)\n", top.Name, len(items))
		}
	}

	if *fillSecret || *submitSecret {
		var sr host.SecretsFillResult
		if err := cli.Call(ctx, host.MethodSecretsFill, host.SecretsFillParams{Submit: *submitSecret}, &sr, nil); err != nil {
			fail(err)
		}
		if sr.OK {
			fmt.Printf("filled encrypted secret for username=%q (submit=%v)\n", sr.Username, *submitSecret)
		} else {
			fmt.Fprintf(os.Stderr, "secrets fill: %s\n", sr.Error)
		}
	}

	if *pressEnter {
		if err := cli.Call(ctx, host.MethodInputKey, host.KeyParams{Name: "Enter"}, nil, nil); err != nil {
			fail(err)
		}
		fmt.Println("pressed Enter")
	}

	if *evalExpr != "" {
		var er browser.DevToolsEvalResult
		if err := cli.Call(ctx, host.MethodDevToolsEval, host.DevToolsEvalParams{TabID: *tabID, Expr: *evalExpr}, &er, nil); err != nil {
			fail(err)
		}
		if er.OK {
			fmt.Printf("< %s\n", er.Value)
		} else {
			fmt.Printf("ERR: %s\n", er.Error)
		}
	}

	if *afterWait > 0 {
		time.Sleep(*afterWait)
		var st2 browser.StateSnapshot
		if err := cli.Call(ctx, host.MethodStateGet, nil, &st2, nil); err == nil {
			for _, t := range st2.Tabs {
				if t.ID == st2.ActiveTabID {
					fmt.Printf("after-wait tab #%d: %q (%s) [console_errs=%d net_errs=%d]\n", t.ID, t.Title, t.URL, t.ConsoleErrors, t.NetworkErrors)
				}
			}
		}
	}

	if *showConsole || *showNetwork {
		var dt browser.DevToolsState
		if err := cli.Call(ctx, host.MethodDevToolsGet, host.TabIDParams{TabID: *tabID}, &dt, nil); err != nil {
			fail(err)
		}
		if *showConsole {
			fmt.Printf("--- Console (%d entries) ---\n", len(dt.Console))
			for _, c := range dt.Console {
				fmt.Printf("[%s] %s\n", c.Level, c.Text)
			}
		}
		if *showNetwork {
			fmt.Printf("--- Network (%d requests) ---\n", len(dt.Network))
			for _, n := range dt.Network {
				line := fmt.Sprintf("[%s] %s %d %dms %dB %s", n.Kind, n.Method, n.Status, n.DurationMS, n.Bytes, n.URL)
				if n.Error != "" {
					line += " ERR=" + n.Error
				}
				fmt.Println(line)
				if *showBodies {
					if n.ReqBody != "" {
						fmt.Printf("  req: %s\n", n.ReqBody)
					}
					if n.ResBody != "" {
						fmt.Printf("  res: %s\n", n.ResBody)
					}
				}
			}
		}
	}

	if *domSelector != "" || *showTree {
		sel := *domSelector
		if sel == "*" && *showTree {
			sel = ""
		}
		var dr browser.DevToolsDOMResult
		if err := cli.Call(ctx, host.MethodDevToolsDOM, host.DevToolsDOMParams{TabID: *tabID, Selector: sel, Limit: 80}, &dr, nil); err != nil {
			fail(err)
		}
		if dr.Error != "" {
			fmt.Fprintf(os.Stderr, "dom error: %s\n", dr.Error)
		} else {
			fmt.Printf("--- DOM (%d matched) ---\n", dr.Total)
			for _, el := range dr.Elements {
				rect := ""
				if el.Rect != nil {
					rect = fmt.Sprintf(" @ (%.0f,%.0f %.0fx%.0f)", el.Rect.X, el.Rect.Y, el.Rect.W, el.Rect.H)
				}
				idPart := ""
				if el.ID != "" {
					idPart = "#" + el.ID
				}
				clsPart := ""
				if el.Classes != "" {
					clsPart = " ." + strings.Join(strings.Fields(el.Classes), ".")
				}
				fmt.Printf("  <%s%s%s>%s %q\n", el.Tag, idPart, clsPart, rect, el.Text)
			}
			if *showTree && dr.Tree != "" {
				fmt.Println("--- DOM Tree ---")
				fmt.Print(dr.Tree)
			}
		}
	}

	if *showReport {
		var rep host.DevToolsReportResult
		if err := cli.Call(ctx, host.MethodDevToolsReport, host.TabIDParams{TabID: *tabID}, &rep, nil); err != nil {
			fail(err)
		}
		fmt.Print(rep.Markdown)
	}

	if *suggest != "" {
		var sr host.SuggestResult
		if err := cli.Call(ctx, host.MethodOmniboxSuggest, host.SuggestParams{Query: *suggest}, &sr, nil); err != nil {
			fail(err)
		}
		fmt.Printf("omnibox suggestions for %q (%d):\n", *suggest, len(sr.Suggestions))
		for _, sg := range sr.Suggestions {
			fmt.Printf("  [%s] %s -> %s\n", sg.Kind, sg.Title, sg.URL)
		}
	}

	if *shot != "" {
		var sr host.SnapshotResult
		if err := cli.Call(ctx, host.MethodFrameSnapshot, host.SnapshotParams{Path: *shot}, &sr, nil); err != nil {
			fail(err)
		}
		fmt.Printf("wrote %s (%dx%d)\n", sr.Path, sr.Width, sr.Height)
	}

	if *replMode {
		fmt.Println("Interactive JS console REPL (Ctrl-D or .exit to quit, .console, .network, .report):")
		sc := bufio.NewScanner(os.Stdin)
		for {
			fmt.Print("js> ")
			if !sc.Scan() {
				break
			}
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			if line == ".exit" || line == ".quit" {
				break
			}
			switch line {
			case ".console":
				var dt browser.DevToolsState
				if err := cli.Call(ctx, host.MethodDevToolsGet, host.TabIDParams{TabID: *tabID}, &dt, nil); err == nil {
					for _, c := range dt.Console {
						fmt.Printf("[%s] %s\n", c.Level, c.Text)
					}
				}
			case ".network":
				var dt browser.DevToolsState
				if err := cli.Call(ctx, host.MethodDevToolsGet, host.TabIDParams{TabID: *tabID}, &dt, nil); err == nil {
					for _, n := range dt.Network {
						fmt.Printf("[%s] %s %d %dms %dB %s %s\n", n.Kind, n.Method, n.Status, n.DurationMS, n.Bytes, n.URL, n.Error)
					}
				}
			case ".report":
				var rep host.DevToolsReportResult
				if err := cli.Call(ctx, host.MethodDevToolsReport, host.TabIDParams{TabID: *tabID}, &rep, nil); err == nil {
					fmt.Print(rep.Markdown)
				}
			default:
				var er browser.DevToolsEvalResult
				if err := cli.Call(ctx, host.MethodDevToolsEval, host.DevToolsEvalParams{TabID: *tabID, Expr: line}, &er, nil); err != nil {
					fmt.Printf("rpc error: %v\n", err)
				} else if er.OK {
					fmt.Printf("< %s\n", er.Value)
				} else {
					fmt.Printf("ERR: %s\n", er.Error)
				}
			}
		}
	}

	_ = cli.Close()
	if cmd != nil {
		if err := cmd.Wait(); err != nil {
			fail(fmt.Errorf("engine exit: %w", err))
		}
	}
}

func waitUntilLoaded(ctx context.Context, cli *uilink.Client, tabID int, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		var st browser.StateSnapshot
		if err := cli.Call(ctx, host.MethodStateGet, nil, &st, nil); err != nil {
			return
		}
		loading := false
		for _, t := range st.Tabs {
			if (tabID == 0 && t.ID == st.ActiveTabID) || t.ID == tabID {
				loading = t.Loading
				break
			}
		}
		if !loading {
			return
		}
		time.Sleep(120 * time.Millisecond)
	}
}

func fail(err error) {
	fmt.Fprintf(os.Stderr, "chromiumgo-uictl: %v\n", err)
	os.Exit(1)
}
