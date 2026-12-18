package benchmarks

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Delta summarizes change between the current run and the previous recorded run.
type Delta struct {
	ID         string
	PrevMS     float64
	CurrMS     float64
	ChangePct  float64 // negative = faster (improved), positive = slower (regressed)
	Status     string  // IMPROVED, REGRESSED, STABLE
}

// LoadHistory reads all previous RunReports from a JSONL file.
func LoadHistory(path string) ([]RunReport, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []RunReport
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var r RunReport
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, sc.Err()
}

// AppendHistory appends rep as a JSONL line to path.
func AppendHistory(path string, rep *RunReport) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(rep)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(b, '\n'))
	return err
}

// CompareRuns computes per-benchmark deltas between prev and curr.
func CompareRuns(prev, curr *RunReport, regressionThresholdPct float64) (deltas []Delta, regressions []Delta) {
	if prev == nil || curr == nil {
		return nil, nil
	}
	pmap := map[string]CaseResult{}
	for _, c := range prev.Cases {
		pmap[c.ID] = c
	}
	for _, c := range curr.Cases {
		p, ok := pmap[c.ID]
		if !ok || p.ChromiumGoMS <= 0 {
			continue
		}
		pct := ((c.ChromiumGoMS - p.ChromiumGoMS) / p.ChromiumGoMS) * 100.0
		status := "STABLE"
		if pct <= -3.0 {
			status = "IMPROVED"
		} else if pct >= regressionThresholdPct {
			status = "REGRESSED"
		}
		d := Delta{
			ID:        c.ID,
			PrevMS:    p.ChromiumGoMS,
			CurrMS:    c.ChromiumGoMS,
			ChangePct: round3(pct),
			Status:    status,
		}
		deltas = append(deltas, d)
		if status == "REGRESSED" {
			regressions = append(regressions, d)
		}
	}
	return deltas, regressions
}

// RenderProgressMarkdown generates a human-readable progress tracker markdown report.
func RenderProgressMarkdown(history []RunReport, curr *RunReport) string {
	var b strings.Builder
	b.WriteString("# ChromiumGo vs Google Chrome — Performance Feedback Loop\n\n")
	b.WriteString("Automated tracking of ChromiumGo against published web browser benchmarks and local Google Chrome executions on the same machine.\n\n")

	b.WriteString("## 1. Published Web Browser Benchmarks\n\n")
	b.WriteString("| Published Benchmark | Maintainer | Focus | Published Chrome Reference | ChromiumGo Harness Workload |\n")
	b.WriteString("|---|---|---|---|---|\n")
	for _, p := range PublishedCatalog {
		fmt.Fprintf(&b, "| [%s](%s) | %s | %s | %s | `%s` |\n",
			p.Name, p.URL, p.Maintainer, p.Focus, p.ChromePublished, p.ChromiumGoMapped)
	}
	b.WriteString("\n")

	if curr != nil {
		b.WriteString("## 2. Latest Run: ChromiumGo vs Google Chrome\n\n")
		fmt.Fprintf(&b, "- **Timestamp:** `%s`\n", curr.Timestamp)
		fmt.Fprintf(&b, "- **Git SHA:** `%s`", curr.GitSHA)
		if curr.Label != "" {
			fmt.Fprintf(&b, " (%s)", curr.Label)
		}
		b.WriteString("\n")
		fmt.Fprintf(&b, "- **Environment:** `%s`, `%s`\n", curr.Arch, curr.GoVersion)
		if curr.ChromeVersion != "" {
			fmt.Fprintf(&b, "- **Reference Browser:** `%s`\n", curr.ChromeVersion)
			fmt.Fprintf(&b, "- **Composite Chrome Parity Index (geometric mean):** **%.2f%%** (median **%.2fx** slower than Chrome)\n",
				curr.CompositeParityPct, curr.CompositeRatio)
		}
		b.WriteString("\n")

		b.WriteString("| Benchmark | Published Suite | Subsystem | ChromiumGo (ms) | Chrome (ms) | Slowdown Ratio | Chrome Parity | Check |\n")
		b.WriteString("|---|---|---|---:|---:|---:|---:|---|\n")
		for _, c := range curr.Cases {
			chrStr := "n/a"
			ratioStr := "n/a"
			parityStr := "n/a"
			if c.ChromeMS > 0 {
				chrStr = fmt.Sprintf("%.2f", c.ChromeMS)
				ratioStr = fmt.Sprintf("%.2fx", c.RatioToChrome)
				parityStr = fmt.Sprintf("%.2f%%", c.ChromeParityPct)
			}
			chk := "PASS"
			if !c.CheckMatch {
				chk = "DIFF"
			}
			fmt.Fprintf(&b, "| `%s` | %s | %s | %.2f | %s | %s | %s | %s |\n",
				c.ID, c.PublishedOf, c.Subsystem, c.ChromiumGoMS, chrStr, ratioStr, parityStr, chk)
		}
		b.WriteString("\n")

		// Rank biggest gaps to Chrome so the feedback loop drives concrete optimization work.
		ranked := append([]CaseResult(nil), curr.Cases...)
		sort.Slice(ranked, func(i, j int) bool { return ranked[i].RatioToChrome > ranked[j].RatioToChrome })
		b.WriteString("## 3. Top Bottlenecks Ranked by Gap to Chrome\n\n")
		for i, c := range ranked {
			if c.RatioToChrome <= 0 {
				continue
			}
			fmt.Fprintf(&b, "%d. **`%s`** (%s): **%.2fx** slower than Chrome (%.2f ms vs %.2f ms, parity %.2f%%)\n",
				i+1, c.ID, c.Subsystem, c.RatioToChrome, c.ChromiumGoMS, c.ChromeMS, c.ChromeParityPct)
		}
		b.WriteString("\n")
	}

	if len(history) > 0 {
		b.WriteString("## 4. Feedback Loop History\n\n")
		b.WriteString("| # | Timestamp | Git SHA | Label | Composite Parity | Composite Ratio | Speedometer (ms) | JetStream Compute (ms) | HTML Parse (ms) |\n")
		b.WriteString("|---:|---|---|---|---:|---:|---:|---:|---:|\n")
		for i, h := range history {
			byID := map[string]float64{}
			for _, c := range h.Cases {
				byID[c.ID] = c.ChromiumGoMS
			}
			fmt.Fprintf(&b, "| %d | %s | `%s` | %s | %.2f%% | %.2fx | %.2f | %.2f | %.2f |\n",
				i+1, h.Timestamp, h.GitSHA, h.Label, h.CompositeParityPct, h.CompositeRatio,
				byID["speedometer_todomvc"], byID["jetstream_compute"], byID["blink_html_parse"])
		}
		b.WriteString("\n")
	}

	b.WriteString("## 5. Running the Feedback Loop\n\n")
	b.WriteString("```bash\n")
	b.WriteString("# Run suite vs local Google Chrome, append to docs/data/benchmarks-history.jsonl, update docs/benchmarks-progress.md:\n")
	b.WriteString("CGO_ENABLED=0 go run ./cmd/chromiumgo-bench --record --label \"after optimization\"\n\n")
	b.WriteString("# Run CI regression check (fails if any benchmark regresses >15% vs last recorded run):\n")
	b.WriteString("CGO_ENABLED=0 go run ./cmd/chromiumgo-bench --max-regression 15\n")
	b.WriteString("```\n")
	return b.String()
}
