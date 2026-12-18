package layout

import (
	"testing"

	"github.com/darianmavgo/chromiumgo/blink/css"
	"github.com/darianmavgo/chromiumgo/blink/dom"
	"github.com/darianmavgo/chromiumgo/skia"
)

func styled(t *testing.T, html string) (*dom.Node, map[*dom.Node]*css.Style) {
	t.Helper()
	doc, err := dom.ParseString(html)
	if err != nil {
		t.Fatal(err)
	}
	order := 0
	rules := css.Parse(css.UserAgent, css.OriginUA, &order)
	if st := doc.First("style"); st != nil {
		rules = append(rules, css.Parse(st.TextContent(), css.OriginAuthor, &order)...)
	}
	return doc, css.Apply(doc, rules)
}

func TestBlockStackAndBoxModel(t *testing.T) {
	doc, styles := styled(t, `<body style="margin:0">
		<div id="a" style="height:30px"></div>
		<div id="b" style="height:10px;margin-top:5px"></div>
	</body>`)
	root := Layout(doc, styles, nil, skia.NewFonts(), 200)
	a := root.ByID("a")
	b := root.ByID("b")
	if a == nil || b == nil {
		t.Fatal("missing boxes")
	}
	if a.X != 0 || a.Y != 0 || a.H != 30 || a.W != 200 {
		t.Fatalf("a = %+v", *a)
	}
	if b.Y != 35 || b.H != 10 || b.X != 0 || b.W != 200 {
		t.Fatalf("b = x=%v y=%v w=%v h=%v", b.X, b.Y, b.W, b.H)
	}

	doc, styles = styled(t, `<body style="margin:0">
		<div id="o" style="width:100px;padding:10px;border:2px solid black;margin:0">
			<div id="i" style="height:20px"></div>
		</div>
	</body>`)
	root = Layout(doc, styles, nil, skia.NewFonts(), 300)
	o := root.ByID("o")
	in := root.ByID("i")
	if o.W != 124 || o.H != 44 || o.X != 0 || o.Y != 0 {
		t.Fatalf("outer x=%v y=%v w=%v h=%v", o.X, o.Y, o.W, o.H)
	}
	if in.X != 12 || in.Y != 12 || in.H != 20 || in.W != 100 {
		t.Fatalf("inner x=%v y=%v w=%v h=%v", in.X, in.Y, in.W, in.H)
	}
}

func TestInlineWrapAndCenter(t *testing.T) {
	doc, styles := styled(t, `<body style="margin:0">
		<p id="t" style="width:30px;margin:0">aa aa aa aa aa aa</p>
	</body>`)
	root := Layout(doc, styles, nil, skia.NewFonts(), 200)
	p := root.ByID("t")
	if p == nil {
		t.Fatal("p")
	}
	if len(p.Lines) < 4 {
		t.Fatalf("lines = %d, want several wrapped lines", len(p.Lines))
	}
	doc, styles = styled(t, `<body style="margin:0"><p id="c" style="width:200px;margin:0;text-align:center">Hi</p></body>`)
	root = Layout(doc, styles, nil, skia.NewFonts(), 400)
	c := root.ByID("c")
	if len(c.Lines) != 1 || len(c.Lines[0].Runs) == 0 {
		t.Fatalf("center lines %+v", c.Lines)
	}
	run := c.Lines[0].Runs[0]
	if run.X <= c.X+c.BorderW[3]+c.Pad[3] {
		t.Fatalf("centered run x=%v box x=%v", run.X, c.X)
	}
}

func TestBodyMargin(t *testing.T) {
	doc, styles := styled(t, `<div id="a" style="height:10px"></div>`)
	root := Layout(doc, styles, nil, skia.NewFonts(), 200)
	a := root.ByID("a")
	if a.X != 8 || a.Y != 8 || a.W != 184 {
		t.Fatalf("default body margin: x=%v y=%v w=%v", a.X, a.Y, a.W)
	}
}

func TestFlexBorderBoxVarsAndPosition(t *testing.T) {
	doc, styles := styled(t, `<style>
		:root { --col-w: 100px; --gap: 20px; }
		body { margin: 0; }
		#row { display: flex; gap: var(--gap); width: 320px; }
		#a { width: var(--col-w); padding: 10px; box-sizing: border-box; height: 40px; }
		#b { flex-grow: 1; height: 40px; }
		#rel { position: relative; left: 15px; top: 5px; width: 50px; height: 20px; }
	</style><body>
		<div id="row"><div id="a"></div><div id="b"></div></div>
		<div id="rel"></div>
	</body>`)
	root := Layout(doc, styles, nil, skia.NewFonts(), 400)
	a := root.ByID("a")
	b := root.ByID("b")
	rel := root.ByID("rel")
	if a == nil || b == nil || rel == nil {
		t.Fatal("missing flex/rel boxes")
	}
	if a.W != 100 || a.ContentW != 80 {
		t.Fatalf("border-box a: W=%v ContentW=%v, want 100 / 80", a.W, a.ContentW)
	}
	if b.X != 120 || b.W != 200 {
		t.Fatalf("flex item b: X=%v W=%v, want X=120 W=200", b.X, b.W)
	}
	if rel.X != 15 || rel.Y != 45 {
		t.Fatalf("relative rel: X=%v Y=%v, want X=15 Y=45", rel.X, rel.Y)
	}
}
