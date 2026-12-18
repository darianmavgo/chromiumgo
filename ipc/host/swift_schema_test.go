package host

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSwiftProtocolSchemaParity verifies that every Go IPC method, notice, and
// critical JSON field name is declared in mac-app/Sources/ChromiumGoKit/Protocol.swift
// (mirroring godeep/pkg/hostipc/swift_schema_test.go).
func TestSwiftProtocolSchemaParity(t *testing.T) {
	swiftPath := filepath.Join("..", "..", "mac-app", "Sources", "ChromiumGoKit", "Protocol.swift")
	raw, err := os.ReadFile(swiftPath)
	if err != nil {
		t.Fatalf("read %s: %v", swiftPath, err)
	}
	src := string(raw)

	methods := []string{
		MethodPing, MethodStateGet,
		MethodTabNew, MethodTabClose, MethodTabReopen, MethodTabDuplicate, MethodTabSelect, MethodTabSelectIndex, MethodTabNext, MethodTabPrev,
		MethodZoomIn, MethodZoomOut, MethodZoomReset,
		MethodNavGo, MethodNavBack, MethodNavForward, MethodNavReload, MethodNavStop,
		MethodOmniboxSuggest, MethodViewportResize,
		MethodInputClick, MethodInputHover, MethodInputScroll, MethodInputKey, MethodInputPaste,
		MethodFrameSnapshot,
		MethodDevToolsGet, MethodDevToolsEval, MethodDevToolsDOM, MethodDevToolsClear, MethodDevToolsReport,
		MethodSetUserAgent,
		MethodEngineShutdown,
	}
	for _, m := range methods {
		if !strings.Contains(src, `"`+m+`"`) {
			t.Errorf("Protocol.swift missing method %q", m)
		}
	}

	for _, n := range []string{NoticeState, NoticeFrame} {
		if !strings.Contains(src, `"`+n+`"`) {
			t.Errorf("Protocol.swift missing notice %q", n)
		}
	}

	jsonKeys := []string{
		"can_go_back", "can_go_forward", "scroll_y", "doc_height",
		"active_tab_id", "hover_url", "viewport_w", "viewport_h",
		"tab_id", "open_in_new_tab", "link_url",
		"devtools_rev", "console_errors", "network_errors",
		"time_ms", "duration_ms", "req_body", "res_body",
		"local_storage", "dom_nodes", "layout_boxes", "scripts_run", "js_error_count",
		"user_agent",
	}
	for _, k := range jsonKeys {
		if !strings.Contains(src, `"`+k+`"`) {
			t.Errorf("Protocol.swift missing JSON CodingKey %q", k)
		}
	}
}
