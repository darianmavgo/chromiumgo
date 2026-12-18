// Command chromiumgo-bench runs the published-benchmark feedback loop,
// comparing ChromiumGo against local Google Chrome and tracking history.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/darianmavgo/chromiumgo/benchmarks"
)

func main() {
	runs := flag.Int("runs", 3, "median runs per benchmark")
	skipChrome := flag.Bool("no-chrome", false, "skip local Google Chrome comparison")
	record := flag.Bool("record", false, "append run to history.jsonl and regenerate PROGRESS.md")
	label := flag.String("label", "", "short description for this run (e.g. 'baseline', 'selector-cache')")
	dir := flag.String("dir", "docs", "directory for benchmarks-progress.md and data/benchmarks-history.jsonl")
	maxReg := flag.Float64("max-regression", 0, "fail with exit 1 if any benchmark regresses by more than this % vs previous recorded run")
	flag.Parse()

	ctx := context.Background()
	rep, err := benchmarks.RunSuite(ctx, benchmarks.DefaultSuite(), benchmarks.RunOptions{
		Runs:       *runs,
		SkipChrome: *skipChrome,
		Label:      *label,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "chromiumgo-bench: %v\n", err)
		os.Exit(1)
	}

	histPath := filepath.Join(*dir, "data", "benchmarks-history.jsonl")
	hist, err := benchmarks.LoadHistory(histPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "chromiumgo-bench: load history: %v\n", err)
		os.Exit(1)
	}

	var prev *benchmarks.RunReport
	if len(hist) > 0 {
		prev = &hist[len(hist)-1]
	}

	fmt.Printf("ChromiumGo Benchmark Feedback Loop (%s, git=%s)\n", rep.Arch, rep.GitSHA)
	if rep.ChromeVersion != "" {
		fmt.Printf("Reference: %s | Composite Chrome Parity: %.2f%% (%.2fx slower)\n\n",
			rep.ChromeVersion, rep.CompositeParityPct, rep.CompositeRatio)
	}
	fmt.Printf("%-24s %10s %10s %9s %9s\n", "BENCHMARK", "CGO (ms)", "CHROME", "RATIO", "PARITY")
	for _, c := range rep.Cases {
		if c.ChromeMS > 0 {
			fmt.Printf("%-24s %10.2f %10.2f %8.2fx %8.2f%%\n",
				c.ID, c.ChromiumGoMS, c.ChromeMS, c.RatioToChrome, c.ChromeParityPct)
		} else {
			fmt.Printf("%-24s %10.2f %10s %9s %9s\n", c.ID, c.ChromiumGoMS, "n/a", "n/a", "n/a")
		}
	}

	var regressions []benchmarks.Delta
	if prev != nil {
		thresh := *maxReg
		if thresh <= 0 {
			thresh = 10.0
		}
		deltas, regs := benchmarks.CompareRuns(prev, rep, thresh)
		regressions = regs
		if len(deltas) > 0 {
			fmt.Println("\nDelta vs previous recorded run:")
			for _, d := range deltas {
				fmt.Printf("  %-24s %8.2f ms -> %8.2f ms (%+.1f%%) [%s]\n",
					d.ID, d.PrevMS, d.CurrMS, d.ChangePct, d.Status)
			}
		}
	}

	if *record {
		if err := benchmarks.AppendHistory(histPath, rep); err != nil {
			fmt.Fprintf(os.Stderr, "chromiumgo-bench: append history: %v\n", err)
			os.Exit(1)
		}
		hist = append(hist, *rep)
		md := benchmarks.RenderProgressMarkdown(hist, rep)
		mdPath := filepath.Join(*dir, "benchmarks-progress.md")
		if err := os.WriteFile(mdPath, []byte(md), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "chromiumgo-bench: write %s: %v\n", mdPath, err)
			os.Exit(1)
		}
		fmt.Printf("\nRecorded run #%d to %s and updated %s\n", len(hist), histPath, mdPath)
	}

	if *maxReg > 0 && len(regressions) > 0 {
		fmt.Fprintf(os.Stderr, "\nFAILED: %d benchmark(s) regressed by >%.1f%%\n", len(regressions), *maxReg)
		os.Exit(1)
	}
}
