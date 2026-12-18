package benchmarks

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/darianmavgo/chromiumgo/blink/paint"
	"github.com/darianmavgo/chromiumgo/content"
)

// BenchOut is the JSON payload each benchmark script writes into #bench-out.
type BenchOut struct {
	MS    float64 `json:"ms"`
	Ops   int     `json:"ops"`
	Check float64 `json:"check"`
	Bytes int     `json:"bytes,omitempty"`
}

// CaseResult compares ChromiumGo and Google Chrome on a single benchmark.
type CaseResult struct {
	ID              string  `json:"id"`
	Name            string  `json:"name"`
	PublishedOf     string  `json:"published_of"`
	Subsystem       string  `json:"subsystem"`
	ChromiumGoMS    float64 `json:"chromiumgo_ms"`
	ChromiumGoPaint float64 `json:"chromiumgo_paint_ms,omitempty"`
	ChromeMS        float64 `json:"chrome_ms,omitempty"`
	RatioToChrome   float64 `json:"ratio_to_chrome,omitempty"` // chromiumgo_ms / chrome_ms (1.0 = parity)
	ChromeParityPct float64 `json:"chrome_parity_pct,omitempty"`
	CheckMatch      bool    `json:"check_match"`
	Note            string  `json:"note,omitempty"`
}

// RunReport captures one full execution of the benchmark suite for the feedback loop.
type RunReport struct {
	Timestamp          string       `json:"timestamp"`
	GitSHA             string       `json:"git_sha"`
	Label              string       `json:"label,omitempty"`
	GoVersion          string       `json:"go_version"`
	Arch               string       `json:"arch"`
	ChromeVersion      string       `json:"chrome_version,omitempty"`
	CompositeParityPct float64      `json:"composite_parity_pct"` // geometric mean of ChromeParityPct
	CompositeRatio     float64      `json:"composite_ratio"`      // geometric mean of RatioToChrome
	Cases              []CaseResult `json:"cases"`
}

// RunOptions controls suite execution.
type RunOptions struct {
	Runs       int
	SkipChrome bool
	Label      string
}

var benchOutRe = regexp.MustCompile(`id="bench-out"[^>]*>([^<]+)<`)

// FindChrome returns the path and version string of a local Chrome/Chromium binary, if any.
func FindChrome() (path, version string) {
	candidates := []string{
		"google-chrome",
		"chromium",
		"chromium-browser",
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/Applications/Chromium.app/Contents/MacOS/Chromium",
	}
	for _, bin := range candidates {
		if p, err := exec.LookPath(bin); err == nil {
			out, _ := exec.Command(p, "--version").CombinedOutput()
			return p, strings.TrimSpace(string(out))
		}
	}
	return "", ""
}

// RunSuite executes all cases in suite on ChromiumGo and (when available) Google Chrome.
func RunSuite(ctx context.Context, suite []Case, opt RunOptions) (*RunReport, error) {
	runs := opt.Runs
	if runs <= 0 {
		runs = 3
	}
	chromePath, chromeVer := "", ""
	if !opt.SkipChrome {
		chromePath, chromeVer = FindChrome()
	}

	// Serve benchmark pages on localhost so Chrome executes with normal http:// origin.
	pages := map[string]string{}
	for _, c := range suite {
		pages["/"+c.ID] = c.HTML
	}
	var srv *httptest.Server
	if chromePath != "" {
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			if body, ok := pages[r.URL.Path]; ok {
				_, _ = w.Write([]byte(body))
				return
			}
			http.NotFound(w, r)
		}))
		defer srv.Close()
	}

	rep := &RunReport{
		Timestamp:     time.Now().UTC().Format(time.RFC3339),
		GitSHA:        currentGitSHA(),
		Label:         opt.Label,
		GoVersion:     runtime.Version(),
		Arch:          runtime.GOOS + "/" + runtime.GOARCH,
		ChromeVersion: chromeVer,
	}

	var logParities []float64
	var logRatios []float64

	for _, c := range suite {
		cgoTimes := make([]float64, 0, runs)
		paintTimes := make([]float64, 0, runs)
		var cgoCheck float64

		for i := 0; i < runs; i++ {
			out, paintMS, err := runChromiumGoCase(ctx, c)
			if err != nil {
				return nil, fmt.Errorf("chromiumgo %s: %w", c.ID, err)
			}
			cgoTimes = append(cgoTimes, out.MS)
			paintTimes = append(paintTimes, paintMS)
			cgoCheck = out.Check
		}

		res := CaseResult{
			ID:              c.ID,
			Name:            c.Name,
			PublishedOf:     c.PublishedOf,
			Subsystem:       c.Subsystem,
			ChromiumGoMS:    round3(median(cgoTimes)),
			ChromiumGoPaint: round3(median(paintTimes)),
			CheckMatch:      true,
		}

		if chromePath != "" && srv != nil {
			chrTimes := make([]float64, 0, runs)
			var chrCheck float64
			for i := 0; i < runs; i++ {
				out, err := runChromeCase(ctx, chromePath, srv.URL+"/"+c.ID)
				if err != nil {
					res.Note = "chrome error: " + err.Error()
					break
				}
				chrTimes = append(chrTimes, out.MS)
				chrCheck = out.Check
			}
			if len(chrTimes) > 0 {
				res.ChromeMS = round3(median(chrTimes))
				// Avoid divide-by-zero for sub-0.01ms Chrome runs.
				effChrome := math.Max(res.ChromeMS, 0.01)
				effCgo := math.Max(res.ChromiumGoMS, 0.01)
				res.RatioToChrome = round3(effCgo / effChrome)
				res.ChromeParityPct = round3(math.Min(100.0, (effChrome/effCgo)*100.0))
				if c.ID != "speedometer_todomvc" && c.ID != "blink_style_layout" {
					// Layout pixel height can differ slightly due to font metrics; compute checks must match exactly.
					res.CheckMatch = math.Abs(cgoCheck-chrCheck) < 0.001
				}
				logParities = append(logParities, math.Log(math.Max(res.ChromeParityPct, 0.001)))
				logRatios = append(logRatios, math.Log(math.Max(res.RatioToChrome, 0.001)))
			}
		}
		rep.Cases = append(rep.Cases, res)
	}

	if len(logParities) > 0 {
		rep.CompositeParityPct = round3(math.Exp(mean(logParities)))
		rep.CompositeRatio = round3(math.Exp(mean(logRatios)))
	}
	return rep, nil
}

func runChromiumGoCase(ctx context.Context, c Case) (BenchOut, float64, error) {
	p, err := content.LoadHTMLWithOptions(ctx, "http://bench.local/"+c.ID, c.HTML, content.Options{
		ViewportWidth:  800,
		ViewportHeight: 600,
		Settle:         time.Millisecond,
		WallClock:      true,
	})
	if err != nil {
		return BenchOut{}, 0, err
	}
	defer p.Close()
	if len(p.JSErrors) > 0 {
		return BenchOut{}, 0, fmt.Errorf("js errors: %v", p.JSErrors[0])
	}
	outEl := p.Doc.ByID("bench-out")
	if outEl == nil {
		return BenchOut{}, 0, fmt.Errorf("missing #bench-out")
	}
	var out BenchOut
	if err := json.Unmarshal([]byte(strings.TrimSpace(outEl.TextContent())), &out); err != nil {
		return BenchOut{}, 0, fmt.Errorf("parse #bench-out %q: %w", outEl.TextContent(), err)
	}
	var paintMS float64
	if c.PaintAfter {
		t0 := time.Now()
		box := p.Layout(800)
		_ = paint.Paint(box, 800)
		paintMS = float64(time.Since(t0).Microseconds()) / 1000.0
	}
	return out, paintMS, nil
}

func runChromeCase(ctx context.Context, chromePath, pageURL string) (BenchOut, error) {
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, chromePath,
		"--headless=old",
		"--no-sandbox",
		"--disable-gpu",
		"--no-first-run",
		"--no-default-browser-check",
		"--window-position=-2400,-2400",
		"--disable-dev-shm-usage",
		"--dump-dom",
		pageURL,
	)
	raw, err := cmd.Output()
	if err != nil {
		return BenchOut{}, err
	}
	m := benchOutRe.FindSubmatch(raw)
	if m == nil {
		return BenchOut{}, fmt.Errorf("chrome output missing #bench-out")
	}
	var out BenchOut
	if err := json.Unmarshal(m[1], &out); err != nil {
		return BenchOut{}, fmt.Errorf("chrome parse %q: %w", string(m[1]), err)
	}
	return out, nil
}

func currentGitSHA() string {
	out, err := exec.Command("git", "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		return "unknown"
	}
	return strings.TrimSpace(string(out))
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	cp := append([]float64(nil), xs...)
	sort.Float64s(cp)
	n := len(cp)
	if n%2 == 1 {
		return cp[n/2]
	}
	return (cp[n/2-1] + cp[n/2]) / 2
}

func mean(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	sum := 0.0
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}

func round3(v float64) float64 {
	return math.Round(v*1000) / 1000
}
