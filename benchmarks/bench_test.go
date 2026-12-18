package benchmarks

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func TestBenchmarkSuiteChromiumGoAndFeedback(t *testing.T) {
	rep, err := RunSuite(context.Background(), DefaultSuite(), RunOptions{
		Runs:       1,
		SkipChrome: true,
		Label:      "unit-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Cases) != len(DefaultSuite()) {
		t.Fatalf("got %d cases, want %d", len(rep.Cases), len(DefaultSuite()))
	}
	for _, c := range rep.Cases {
		if c.ChromiumGoMS < 0 {
			t.Fatalf("case %s negative ms: %v", c.ID, c.ChromiumGoMS)
		}
	}

	histPath := filepath.Join(t.TempDir(), "history.jsonl")
	if err := AppendHistory(histPath, rep); err != nil {
		t.Fatal(err)
	}
	hist, err := LoadHistory(histPath)
	if err != nil || len(hist) != 1 {
		t.Fatalf("LoadHistory len=%d err=%v", len(hist), err)
	}
	md := RenderProgressMarkdown(hist, rep)
	if !strings.Contains(md, "Speedometer 3.1") || !strings.Contains(md, "speedometer_todomvc") {
		t.Fatalf("markdown missing expected sections")
	}
}
