package layout

import (
	"testing"

	"github.com/darianmavgo/chromiumgo/skia"
)

func TestHitTestAndGeometry(t *testing.T) {
	doc, styles := styled(t, `<body style="margin:0">
		<div id="a" style="height:20px"></div>
		<p id="p" style="margin:0">hello <a id="l" href="#">link</a> tail</p>
		<div id="hid" style="display:none">x</div>
		<img id="i" width="10" height="10">
	</body>`)
	root := Layout(doc, styles, nil, skia.NewFonts(), 300)
	geo := NewGeometry(root)

	if n := root.HitTest(5, 5); n == nil || n.Get("id") != "a" {
		t.Fatalf("hit a: %v", n)
	}
	lr, ok := geo.Rect(doc.ByID("l"))
	if !ok || lr.W <= 0 || lr.Y < 20 {
		t.Fatalf("link rect %+v %v", lr, ok)
	}
	if n := root.HitTest(lr.X+lr.W/2, lr.Y+lr.H/2); n == nil || n.Get("id") != "l" {
		t.Fatalf("hit link: %v", n)
	}
	if n := root.HitTest(1, lr.Y+1); n == nil || n.Get("id") != "p" {
		t.Fatalf("hit paragraph text: %v", n)
	}
	pr, _ := geo.Rect(doc.ByID("p"))
	if lr.X <= pr.X || lr.X+lr.W > pr.X+pr.W {
		t.Fatalf("inline inside block: %+v in %+v", lr, pr)
	}
	if _, ok := geo.Rect(doc.ByID("hid")); ok {
		t.Fatal("display:none has no rect")
	}
	ir, ok := geo.Rect(doc.ByID("i"))
	if !ok || ir.W != 10 || ir.H != 10 {
		t.Fatalf("img rect %+v", ir)
	}
	if n := root.HitTest(-5, -5); n != nil && n.Tag != "html" {
		t.Fatalf("outside: %v", n.Tag)
	}
	if geo.Box(doc.ByID("a")) == nil || geo.Box(doc.ByID("l")) != nil {
		t.Fatal("Box is for block boxes only")
	}
}

func TestCommentsDoNotAffectLayout(t *testing.T) {
	plain := `<body style="margin:0"><div id="d">a b<span>c</span></div><p id="q">x</p></body>`
	commented := `<body style="margin:0"><!--x--><div id="d"><!--y-->a b<!--z--><span>c</span><!--w--></div><!--v--><p id="q">x</p></body>`
	measure := func(src string) (float64, float64, int) {
		doc, styles := styled(t, src)
		root := Layout(doc, styles, nil, skia.NewFonts(), 300)
		d, q := root.ByID("d"), root.ByID("q")
		return d.H, q.Y, len(d.Lines[0].Runs)
	}
	h1, y1, r1 := measure(plain)
	h2, y2, r2 := measure(commented)
	if h1 != h2 || y1 != y2 || r1 != r2 {
		t.Fatalf("comments changed layout: h %v/%v y %v/%v runs %d/%d", h1, h2, y1, y2, r1, r2)
	}
}
