package css

import (
	"strings"
	"testing"

	"github.com/darianmavgo/chromiumgo/blink/dom"
)

const selDoc = `<!DOCTYPE html><html><body>
<ul id="list">
  <li id="l1" class="a" data-k="one two" lang="en-US"></li>
  <!-- comment between -->
  <li id="l2" class="b" data-k="three"></li>
  <li id="l3" class="a b"><span id="s"></span></li>
  <li id="l4" title="Hello"><p id="p1"></p><p id="p2">t</p><em id="e1"></em></li>
</ul>
<div id="weird.id"></div><div id="1st"></div>
<a id="link" href="/x"></a><a id="nolink"></a>
<input id="in" disabled checked><button id="btn"></button>
</body></html>`

func selectIDs(t *testing.T, doc *dom.Node, sel string) string {
	t.Helper()
	list, err := ParseSelectors(sel)
	if err != nil {
		t.Fatalf("%s: %v", sel, err)
	}
	var out []string
	doc.Walk(func(n *dom.Node) {
		if n.Type == dom.TypeElement && MatchAny(list, n) {
			out = append(out, n.Get("id"))
		}
	})
	return strings.Join(out, " ")
}

func TestSelectorMatching(t *testing.T) {
	doc, err := dom.ParseString(selDoc)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"li.a":                    "l1 l3",
		".a.b":                    "l3",
		"#l1 + li":                "l2",
		"#l1 ~ li":                "l2 l3 l4",
		"#l2 + li + li":           "l4",
		"[data-k]":                "l1 l2",
		"[data-k=three]":          "l2",
		`[data-k~="two"]`:         "l1",
		"[lang|=en]":              "l1",
		"[title^=He]":             "l4",
		"[title$=lo]":             "l4",
		"[title*=ell]":            "l4",
		"[title=hello i]":         "l4",
		"[title=hello]":           "",
		"[title^='']":             "",
		"li:first-child":          "l1",
		"li:last-child":           "l4",
		"li:nth-child(2n+1)":      "l1 l3",
		"li:nth-child(even)":      "l2 l4",
		"li:nth-last-child(1)":    "l4",
		"li:nth-child(-n+2)":      "l1 l2",
		"#l4 > :nth-of-type(2)":   "p2",
		"#l4 > :first-of-type":    "p1 e1",
		"#l4 > :last-of-type":     "p2 e1",
		"#l4 > :only-of-type":     "e1",
		"#l3 > :only-child":       "s",
		"p:empty":                 "p1",
		":root":                   "",
		"li:not(.a)":              "l2 l4",
		"li:not(.a, [title])":     "l2",
		":is(#l1, #s)":            "l1 s",
		"ul :where(span)":         "s",
		`#weird\.id`:              "weird.id",
		`#\31 st`:                 "1st",
		"a:link":                  "link",
		"a:any-link":              "link",
		"input:disabled":          "in",
		"button:enabled":          "btn",
		"input:checked":           "in",
		"li:hover":                "",
		"ul > li > span, #p2":     "s p2",
		"body   >   ul   li#l2.b": "l2",
		"*#e1":                    "e1",
	}
	for sel, want := range cases {
		if got := selectIDs(t, doc, sel); got != want {
			t.Errorf("%-22s got %q want %q", sel, got, want)
		}
	}
	if got := selectIDs(t, doc, "html:root"); got != "" {
		t.Errorf(":root has no id, want empty match list, got %q", got)
	}
	list, _ := ParseSelectors(":root")
	if !MatchAny(list, doc.First("html")) {
		t.Error(":root should match html")
	}
}

func TestSelectorErrors(t *testing.T) {
	for _, bad := range []string{
		"", " ", "div,", ",div", "div >", "> div", "a::before", "::after", ":nope", ":nth-child(x)",
		"[", "[a=]", "[a=b c]", "[=b]", "#", ".", ".1a", "#a#b", "div..a", ":not(", ":is(a,)",
		"a | b", "[a='x]", "-", ":nth-child(2n+)", ":nth-child(n- 1 2)",
	} {
		if _, err := ParseSelectors(bad); err == nil {
			t.Errorf("%q should be invalid", bad)
		}
	}
	for _, good := range []string{"div", "*", "a, b", "#a#a", "--x", "-x", "[a='x' s]", ":nth-child( 2n + 1 )", ":NOT(A)", ".\\31 a"} {
		if _, err := ParseSelectors(good); err != nil {
			t.Errorf("%q should parse: %v", good, err)
		}
	}
}

func TestSelectorSpecificity(t *testing.T) {
	for sel, want := range map[string][3]int{
		"*":                      {0, 0, 0},
		"li":                     {0, 0, 1},
		"#a .b [c] :first-child": {1, 3, 0},
		":not(#a, .b) p":         {1, 0, 1},
		":is(p, .b)":             {0, 1, 0},
		":where(#a) p":           {0, 0, 1},
		"ul li + li ~ li":        {0, 0, 4},
	} {
		s, err := parseSelector(sel)
		if err != nil {
			t.Fatalf("%s: %v", sel, err)
		}
		if got := s.Spec(); got != want {
			t.Errorf("%s: spec %v want %v", sel, got, want)
		}
	}
}

func TestStylesheetKeepsGoodSelectors(t *testing.T) {
	order := 0
	rules := Parse(`a::before, p, :bogus { color: red } li ~ li, li + li { color: blue }`, OriginAuthor, &order)
	if len(rules) != 3 {
		t.Fatalf("lenient stylesheet kept %d rules, want 3", len(rules))
	}
	doc, _ := dom.ParseString(selDoc)
	styles := Apply(doc, rules)
	if styles[doc.ByID("l2")].Color.B != 255 || styles[doc.ByID("l1")].Color.B == 255 {
		t.Fatal("sibling combinators in a stylesheet")
	}
}

func TestInlineAndSplitDecls(t *testing.T) {
	decls := Inline("margin: 1px 2px; color: red !important; background: url('a;b') blue; bogus")
	got := map[string]string{}
	for _, d := range decls {
		got[d.Prop] = d.Value
		if d.Prop == "color" && !d.Important {
			t.Error("important flag")
		}
	}
	if got["margin-top"] != "1px" || got["margin-right"] != "2px" || got["margin-left"] != "2px" || got["background-color"] != "blue" {
		t.Fatalf("inline %v", got)
	}
	parts := SplitDecls("a: b; c: url('x;y'); d: f(1;2)")
	if len(parts) != 3 || strings.TrimSpace(parts[1]) != "c: url('x;y')" {
		t.Fatalf("split %q", parts)
	}
}
