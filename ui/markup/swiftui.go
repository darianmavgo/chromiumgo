package markup

import (
	"fmt"
	"strings"

	"github.com/darianmavgo/chromiumgo/browser"
)

// EscapeSwiftString escapes a string literal for SwiftUI markup.
func EscapeSwiftString(s string) string {
	r := strings.NewReplacer(
		`\`, `\\`,
		`"`, `\"`,
		"\n", `\n`,
		"\r", `\r`,
		"\t", `\t`,
	)
	return r.Replace(s)
}

// RenderSwiftUI emits declarative SwiftUI markup describing the current
// browser chrome state (matching the same action IDs as RenderXAML).
func RenderSwiftUI(state browser.StateSnapshot) string {
	act := activeTab(state)

	var b strings.Builder
	b.WriteString("VStack(spacing: 0) {\n")

	// Tab strip
	b.WriteString("  HStack(spacing: 4) {\n")
	for _, t := range state.Tabs {
		title := strings.TrimSpace(t.Title)
		if title == "" {
			title = t.URL
		}
		if title == "" {
			title = "New Tab"
		}
		fmt.Fprintf(&b, "    Button(\"%s\") { send(\"tab_select_%d\") }\n", EscapeSwiftString(title), t.ID)
		fmt.Fprintf(&b, "    Button(\"×\") { send(\"tab_close_%d\") }\n", t.ID)
	}
	b.WriteString("    Button(\"+\") { send(\"tab_new\") }\n")
	b.WriteString("  }\n")

	// Navigation toolbar
	b.WriteString("  HStack(spacing: 8) {\n")
	fmt.Fprintf(&b, "    Button(\"←\") { send(\"nav_back\") }.disabled(%t)\n", !act.CanGoBack)
	fmt.Fprintf(&b, "    Button(\"→\") { send(\"nav_forward\") }.disabled(%t)\n", !act.CanGoForward)
	b.WriteString("    Button(\"↻\") { send(\"nav_reload\") }\n")
	fmt.Fprintf(&b, "    TextField(\"URL\", text: \"%s\").onSubmit { send(\"omnibox\", $0) }\n", EscapeSwiftString(act.URL))
	b.WriteString("  }\n")

	// Viewport
	b.WriteString("  ViewportImage(id: \"viewport_image\")\n")

	// Status bar
	status := state.HoverURL
	if status == "" && act.Loading {
		status = "Loading " + act.URL
	}
	fmt.Fprintf(&b, "  Text(\"%s\").font(.caption)\n", EscapeSwiftString(status))
	b.WriteString("}\n")
	return b.String()
}
