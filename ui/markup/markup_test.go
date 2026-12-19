package markup

import (
	"encoding/xml"
	"io"
	"strings"
	"testing"

	"github.com/darianmavgo/chromiumgo/browser"
)

func sampleState() browser.StateSnapshot {
	return browser.StateSnapshot{
		ActiveTabID: 1,
		HoverURL:    "https://example.com/a&b?q={1}",
		Tabs: []browser.TabInfo{
			{
				ID:           1,
				Title:        `Example & <"Docs">`,
				URL:          "https://example.com/?a=1&b=2",
				CanGoBack:    true,
				CanGoForward: false,
			},
			{
				ID:      2,
				Title:   "{Binding} Test",
				URL:     "chromiumgo://newtab",
				Loading: true,
			},
		},
	}
}

func TestRenderXAMLValidXML(t *testing.T) {
	xaml := RenderXAML(sampleState())
	dec := xml.NewDecoder(strings.NewReader(xaml))
	dec.Strict = true
	for {
		_, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("RenderXAML produced invalid XML: %v\n%s", err, xaml)
		}
	}
	for _, want := range []string{
		`x:Name="tab_select_1"`,
		`x:Name="tab_close_1"`,
		`x:Name="tab_new"`,
		`x:Name="nav_back"`,
		`x:Name="nav_forward"`,
		`x:Name="nav_reload"`,
		`x:Name="omnibox"`,
		`x:Name="viewport_host"`,
		`x:Name="viewport_image"`,
		`x:Name="status_text"`,
		`Text="https://example.com/?a=1&amp;b=2"`,
	} {
		if !strings.Contains(xaml, want) {
			t.Errorf("RenderXAML missing %q", want)
		}
	}
}

func TestEscapeXAMLAttrMarkupExtension(t *testing.T) {
	if got := EscapeXAMLAttr("{Binding Foo}"); got != "{}{Binding Foo}" {
		t.Fatalf("EscapeXAMLAttr = %q", got)
	}
}

func TestRenderSwiftUI(t *testing.T) {
	s := RenderSwiftUI(sampleState())
	for _, want := range []string{
		`send("tab_select_1")`,
		`send("tab_new")`,
		`send("nav_back")`,
		`send("omnibox"`,
		`ViewportImage(id: "viewport_image")`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("RenderSwiftUI missing %q", want)
		}
	}
}
