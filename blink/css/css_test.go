package css

import (
	"image/color"
	"testing"

	"github.com/darianmavgo/chromiumgo/blink/dom"
)

func TestSpecificityAndCascade(t *testing.T) {
	doc, err := dom.ParseString(`
		<style>
			p { color: blue; }
			p { color: green; }
			p.note { color: #010101; }
			#a { color: #020202; }
			div.card > p.note { color: #030303; }
			p.imp { color: blue !important; }
			@media print { p { color: white; } }
			@media screen { .screen { color: #040404; } }
		</style>
		<body>
			<p id="a" class="note">x</p>
			<div class="card"><p class="note">y</p><div><p class="note" id="nested">z</p></div></div>
			<p id="b" class="imp" style="color: white">w</p>
			<p id="s" class="screen">s</p>
		</body>`)
	if err != nil {
		t.Fatal(err)
	}
	order := 0
	rules := Parse(UserAgent, OriginUA, &order)
	rules = append(rules, Parse(doc.First("style").TextContent(), OriginAuthor, &order)...)
	styles := Apply(doc, rules)

	a := styles[doc.ByID("a")]
	if a.Color != (color.NRGBA{R: 2, G: 2, B: 2, A: 255}) {
		t.Fatalf("id should beat class, got %+v", a.Color)
	}
	y := doc.First("div").First("p")
	if styles[y].Color != (color.NRGBA{R: 3, G: 3, B: 3, A: 255}) {
		t.Fatalf("child combinator, got %+v", styles[y].Color)
	}
	nested := styles[doc.ByID("nested")]
	if nested.Color != (color.NRGBA{R: 1, G: 1, B: 1, A: 255}) {
		t.Fatalf("grandchild should miss child combinator, got %+v", nested.Color)
	}
	b := styles[doc.ByID("b")]
	if b.Color != (color.NRGBA{R: 0, G: 0, B: 255, A: 255}) {
		t.Fatalf("important beats inline, got %+v", b.Color)
	}
	s := styles[doc.ByID("s")]
	if s.Color != (color.NRGBA{R: 4, G: 4, B: 4, A: 255}) {
		t.Fatalf("screen media, got %+v", s.Color)
	}

	sel, err := parseSelector("div.card > p.note")
	if err != nil {
		t.Fatal(err)
	}
	spec := sel.Spec()
	if spec != [3]int{0, 2, 2} {
		t.Fatalf("spec %v", spec)
	}
}

func TestShorthandAndNamedColor(t *testing.T) {
	doc, err := dom.ParseString(`<div id="o" style="margin: 1px 2px 3px 4px; padding: 5px; border: 2px solid steelblue; font-size: 1.5em; width: 50%"></div>`)
	if err != nil {
		t.Fatal(err)
	}
	order := 0
	rules := Parse(UserAgent, OriginUA, &order)
	styles := Apply(doc, rules)
	o := styles[doc.ByID("o")]
	if o.Margin[0].Value != 1 || o.Margin[1].Value != 2 || o.Margin[2].Value != 3 || o.Margin[3].Value != 4 {
		t.Fatalf("margin %+v", o.Margin)
	}
	if o.Padding[0].Value != 5 || o.Padding[1].Value != 5 {
		t.Fatalf("padding %+v", o.Padding)
	}
	if o.BorderWidth[0] != 2 || o.BorderColor != (color.NRGBA{R: 0x46, G: 0x82, B: 0xb4, A: 255}) {
		t.Fatalf("border %v %+v", o.BorderWidth, o.BorderColor)
	}
	if o.FontSize != 24 { // 1.5em of 16
		t.Fatalf("font %v", o.FontSize)
	}
	if o.Width.Unit != UnitPercent || o.Width.Value != 50 {
		t.Fatalf("width %+v", o.Width)
	}
	if o.Display != "block" {
		t.Fatalf("display %s", o.Display)
	}
}

func TestLaterDeclarationWins(t *testing.T) {
	order := 0
	rules := Parse(`p { color: red } p { color: blue }`, OriginAuthor, &order)
	doc, err := dom.ParseString(`<p id="p">t</p>`)
	if err != nil {
		t.Fatal(err)
	}
	st := Compute(doc.ByID("p"), Initial(), rules)
	if st.Color.B != 255 || st.Color.R != 0 {
		t.Fatalf("%+v", st.Color)
	}
}

func TestParseColor(t *testing.T) {
	c, cur, ok := ParseColor("#abc")
	if !ok || cur || c != (color.NRGBA{R: 0xaa, G: 0xbb, B: 0xcc, A: 255}) {
		t.Fatalf("%+v %v %v", c, cur, ok)
	}
	c, _, ok = ParseColor("rgb(15, 23, 42)")
	if !ok || c != (color.NRGBA{R: 15, G: 23, B: 42, A: 255}) {
		t.Fatalf("rgb %+v", c)
	}
	c, _, ok = ParseColor("rebeccapurple")
	if !ok || c != (color.NRGBA{R: 0x66, G: 0x33, B: 0x99, A: 255}) {
		t.Fatalf("named %+v", c)
	}
}

func TestNoScriptAndHiddenInUASheet(t *testing.T) {
	doc, err := dom.ParseNoScript(`<body><noscript><p id="n">x</p></noscript><p id="h" hidden>y</p></body>`)
	if err != nil {
		t.Fatal(err)
	}
	ns := doc.First("noscript")
	for _, c := range []struct {
		scripting bool
		want      string
	}{{true, "none"}, {false, "inline"}} {
		order := 0
		styles := Apply(doc, Parse(UserAgentSheet(c.scripting), OriginUA, &order))
		if got := styles[ns].Display; got != c.want {
			t.Errorf("scripting=%v: noscript display %q want %q", c.scripting, got, c.want)
		}
		if got := styles[doc.ByID("h")].Display; got != "none" {
			t.Errorf("[hidden] display %q", got)
		}
	}
}
