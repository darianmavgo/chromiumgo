package main

import (
	"strings"
	"testing"
)

func TestSplitFlagsAllowsFlagsAfterURL(t *testing.T) {
	flags, pos := splitFlags(
		[]string{"examples/hello/index.html", "-o", "out.png", "--no-js", "--width", "800", "--profile=dir"},
		[]string{"o", "width", "profile"},
		[]string{"no-js"},
	)
	if len(pos) != 1 || pos[0] != "examples/hello/index.html" {
		t.Fatalf("pos %v", pos)
	}
	if strings.Join(flags, " ") != "-o out.png --no-js --width 800 --profile=dir" {
		t.Fatalf("flags %v", flags)
	}
}
