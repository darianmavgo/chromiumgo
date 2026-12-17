package dom

import (
	"errors"
	"strings"
	"testing"
)

func mustParse(t *testing.T, s string) *Node {
	t.Helper()
	doc, err := ParseString(s)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func errName(err error) string {
	var de *Error
	if errors.As(err, &de) {
		return de.Name
	}
	if err != nil {
		return "?" + err.Error()
	}
	return ""
}

func TestParseKeepsCommentsDoctypeAndTemplate(t *testing.T) {
	doc := mustParse(t, `<!DOCTYPE html><!--top--><html><body><!--c--><template id="t"><p>in</p></template></body></html>`)
	if doc.Children[0].Type != TypeDoctype || doc.Children[0].Tag != "html" {
		t.Fatalf("doctype %+v", doc.Children[0])
	}
	if doc.Children[1].Type != TypeComment || doc.Children[1].Text != "top" {
		t.Fatalf("comment %+v", doc.Children[1])
	}
	body := doc.First("body")
	if body.Children[0].Type != TypeComment || body.Children[0].Owner != doc {
		t.Fatal("body comment")
	}
	tpl := doc.ByID("t")
	if len(tpl.Children) != 0 || tpl.Content == nil || len(tpl.Content.Children) != 1 {
		t.Fatalf("template content not separate: %d %v", len(tpl.Children), tpl.Content)
	}
	if doc.First("p") != nil {
		t.Fatal("template content must not be in the tree")
	}
	if got := tpl.InnerHTML(); got != "<p>in</p>" {
		t.Fatalf("template innerHTML %q", got)
	}
}

func TestAttributeOrder(t *testing.T) {
	doc := mustParse(t, `<div b="2" a="1" C="3"></div>`)
	d := doc.First("div")
	if got := strings.Join(d.AttrNames(), ","); got != "b,a,c" {
		t.Fatalf("order %s", got)
	}
	d.SetAttr("z", "9")
	d.SetAttr("b", "x")
	d.RemoveAttr("a")
	if got := strings.Join(d.AttrNames(), ","); got != "b,c,z" {
		t.Fatalf("after edits %s", got)
	}
	d.Attr["direct"] = "1"
	if got := d.AttrNames(); got[len(got)-1] != "direct" {
		t.Fatalf("direct writes go last: %v", got)
	}
}

func TestNoScriptParsing(t *testing.T) {
	src := `<body><noscript><p id="n">no js</p></noscript></body>`
	on := mustParse(t, src)
	if on.ByID("n") != nil {
		t.Fatal("scripting on: noscript must stay raw text")
	}
	off, err := ParseNoScript(src)
	if err != nil {
		t.Fatal(err)
	}
	if off.ByID("n") == nil {
		t.Fatal("scripting off: noscript content is markup")
	}
}

func TestInsertMoveAndFragment(t *testing.T) {
	doc := mustParse(t, `<body><div id="a"><i></i></div><div id="b"></div></body>`)
	a, b := doc.ByID("a"), doc.ByID("b")
	i := a.Children[0]
	if err := b.InsertBefore(i, nil); err != nil {
		t.Fatal(err)
	}
	if len(a.Children) != 0 || i.Parent != b || b.Children[0] != i {
		t.Fatal("move")
	}
	frag := &Node{Type: TypeFragment, Owner: doc}
	x, y := NewElement(doc, "x"), NewElement(doc, "y")
	frag.Children = []*Node{x, y}
	x.Parent, y.Parent = frag, frag
	if err := b.InsertBefore(frag, i); err != nil {
		t.Fatal(err)
	}
	if len(frag.Children) != 0 || len(b.Children) != 3 || b.Children[0] != x || b.Children[1] != y || x.Parent != b {
		t.Fatalf("fragment insert: %d children", len(b.Children))
	}
	// Inserting a node before itself is a no-op.
	if err := b.InsertBefore(y, y); err != nil || b.Children[1] != y || len(b.Children) != 3 {
		t.Fatalf("self ref: %v", err)
	}
}

func TestInsertValidity(t *testing.T) {
	doc := mustParse(t, `<!DOCTYPE html><html><body><div id="a"><span id="s"></span></div></body></html>`)
	a, s := doc.ByID("a"), doc.ByID("s")
	html := doc.First("html")
	text := &Node{Type: TypeText, Text: "t", Owner: doc}
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"ancestor into descendant", s.InsertBefore(a, nil), "HierarchyRequestError"},
		{"self", a.InsertBefore(a, nil), "HierarchyRequestError"},
		{"into text", text.InsertBefore(NewElement(doc, "b"), nil), "HierarchyRequestError"},
		{"ref not child", a.InsertBefore(NewElement(doc, "b"), html), "NotFoundError"},
		{"document child", a.InsertBefore(doc, nil), "HierarchyRequestError"},
		{"text in document", doc.InsertBefore(text, nil), "HierarchyRequestError"},
		{"second element", doc.InsertBefore(NewElement(doc, "x"), nil), "HierarchyRequestError"},
		{"second doctype", doc.InsertBefore(&Node{Type: TypeDoctype, Tag: "html"}, nil), "HierarchyRequestError"},
		{"doctype in element", a.InsertBefore(&Node{Type: TypeDoctype, Tag: "html"}, nil), "HierarchyRequestError"},
		{"element before doctype", doc.ReplaceChild(NewElement(doc, "x"), html), ""},
	}
	for _, c := range cases {
		if got := errName(c.err); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
	// After the replace above, the document element is <x>.
	if doc.Children[1].Tag != "x" {
		t.Fatalf("replace document element: %v", doc.Children[1].Tag)
	}
	dt := doc.Children[0]
	if got := errName(doc.InsertBefore(NewElement(doc, "y"), dt)); got != "HierarchyRequestError" {
		t.Fatalf("element before doctype: %q", got)
	}
	// Doctype after the document element is invalid.
	dt.Remove()
	if got := errName(doc.InsertBefore(&Node{Type: TypeDoctype, Tag: "html"}, nil)); got != "HierarchyRequestError" {
		t.Fatalf("doctype after element: %q", got)
	}
	if err := doc.InsertBefore(&Node{Type: TypeDoctype, Tag: "html"}, doc.Children[0]); err != nil {
		t.Fatalf("doctype before element: %v", err)
	}
	// A template's content is not a descendant, but inserting the template
	// into its own content still forms a cycle.
	tpl := NewElement(doc, "template")
	if got := errName(tpl.Content.InsertBefore(tpl, nil)); got != "HierarchyRequestError" {
		t.Fatalf("template into own content: %q", got)
	}
}

func TestReplaceChild(t *testing.T) {
	doc := mustParse(t, `<body><p id="a"></p><p id="b"></p><p id="c"></p></body>`)
	body := doc.First("body")
	a, b, c := doc.ByID("a"), doc.ByID("b"), doc.ByID("c")
	if err := body.ReplaceChild(c, a); err != nil {
		t.Fatal(err)
	}
	if len(body.Children) != 2 || body.Children[0] != c || body.Children[1] != b || a.Parent != nil {
		t.Fatalf("replace with sibling: %v", ids(body))
	}
	if err := body.ReplaceChild(c, c); err != nil || len(body.Children) != 2 {
		t.Fatal("replace with itself")
	}
	if got := errName(body.ReplaceChild(NewElement(doc, "x"), a)); got != "NotFoundError" {
		t.Fatalf("detached old child: %q", got)
	}
	// Replacing b with its previous sibling c.
	if err := body.ReplaceChild(c, b); err != nil || len(body.Children) != 1 || body.Children[0] != c {
		t.Fatalf("replace next with prev: %v", ids(body))
	}
}

func ids(n *Node) []string {
	var out []string
	for _, c := range n.Children {
		out = append(out, c.Get("id"))
	}
	return out
}

func TestCloneAndAdopt(t *testing.T) {
	doc := mustParse(t, `<body><div id="a" class="k"><b>x</b><template><i>t</i></template></div></body>`)
	a := doc.ByID("a")
	shallow := a.Clone(false)
	if shallow.Parent != nil || len(shallow.Children) != 0 || shallow.Get("class") != "k" || shallow.Owner != doc {
		t.Fatal("shallow clone")
	}
	deep := a.Clone(true)
	if deep.OuterHTML() != a.OuterHTML() {
		t.Fatalf("deep clone html\n%s\n%s", deep.OuterHTML(), a.OuterHTML())
	}
	if deep.Children[0] == a.Children[0] || deep.Children[0].Parent != deep {
		t.Fatal("deep clone shares nodes")
	}
	deep.SetAttr("class", "z")
	if a.Get("class") != "k" {
		t.Fatal("clone shares attribute map")
	}
	other := mustParse(t, `<body></body>`)
	if err := other.First("body").InsertBefore(deep, nil); err != nil {
		t.Fatal(err)
	}
	ok := true
	deep.Walk(func(n *Node) { ok = ok && n.Owner == other })
	if !ok || deep.First("template").Content.Owner != other {
		t.Fatal("insert into another document adopts the subtree")
	}
	dc := doc.Clone(true)
	if dc.Type != TypeDocument || dc.First("body").Owner != dc {
		t.Fatal("cloned document owns its nodes")
	}
}

func TestReplaceChildrenAndRoot(t *testing.T) {
	doc := mustParse(t, `<body><p>a</p><p>b</p></body>`)
	body := doc.First("body")
	old := body.Children[0]
	frag, err := ParseFragment(body, `<i>1</i>2`)
	if err != nil {
		t.Fatal(err)
	}
	body.ReplaceChildren(frag)
	if old.Parent != nil || body.InnerHTML() != "<i>1</i>2" {
		t.Fatalf("replaceChildren %q", body.InnerHTML())
	}
	if old.Root() != old || body.Root() != doc || !doc.Contains(body) || body.Contains(doc) {
		t.Fatal("root/contains")
	}
	if doc.First("i").Sibling(1).Text != "2" || doc.First("i").Sibling(-1) != nil {
		t.Fatal("sibling")
	}
}

func TestSerialize(t *testing.T) {
	doc := mustParse(t, "<!DOCTYPE html><body><p title='a\"b&c\u00a0'>x &lt; y &amp; z\u00a0&gt;</p><br><script>if (a < b) {}</script><!--note--><svg><circle r=\"1\"></circle></svg></body>")
	body := doc.First("body")
	want := `<p title="a&quot;b&amp;c&nbsp;">x &lt; y &amp; z&nbsp;&gt;</p><br><script>if (a < b) {}</script><!--note--><svg><circle r="1"></circle></svg>`
	if got := body.InnerHTML(); got != want {
		t.Fatalf("innerHTML\n got %s\nwant %s", got, want)
	}
	if got := doc.Children[0].OuterHTML(); got != "<!DOCTYPE html>" {
		t.Fatalf("doctype %q", got)
	}
	if got := doc.First("br").OuterHTML(); got != "<br>" {
		t.Fatalf("void %q", got)
	}
}

func TestParseFragmentContext(t *testing.T) {
	doc := mustParse(t, `<table><tbody id="tb"></tbody></table>`)
	frag, err := ParseFragment(doc.ByID("tb"), `<tr><td>1</td></tr>`)
	if err != nil {
		t.Fatal(err)
	}
	if len(frag.Children) != 1 || frag.Children[0].Tag != "tr" || frag.Owner != doc {
		t.Fatalf("tbody context: %+v", frag.Children)
	}
	frag, err = ParseFragment(nil, `<tr><td>1</td></tr>text`)
	if err != nil {
		t.Fatal(err)
	}
	// In a body context, table rows are dropped and only text remains.
	if frag.OuterHTML() != "1text" {
		t.Fatalf("body context: %q", frag.OuterHTML())
	}
}
