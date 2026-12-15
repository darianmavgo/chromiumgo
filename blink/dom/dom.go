// Package dom is a small document tree built from golang.org/x/net/html,
// the HTML parser Blink-shaped code in this repo stands in for.
package dom

import (
	"io"
	"strings"

	"golang.org/x/net/html"
)

// Type discriminates nodes we keep. Comments and the doctype are dropped.
type Type int

const (
	TypeDocument Type = iota
	TypeElement
	TypeText
)

// Node is an element, a text node, or the document.
type Node struct {
	Type     Type
	Tag      string
	Attr     map[string]string
	Text     string
	Parent   *Node
	Children []*Node
}

// Parse reads an HTML document.
func Parse(r io.Reader) (*Node, error) {
	root, err := html.Parse(r)
	if err != nil {
		return nil, err
	}
	return convert(nil, root), nil
}

// ParseString parses an HTML document from s.
func ParseString(s string) (*Node, error) {
	return Parse(strings.NewReader(s))
}

func convert(parent *Node, n *html.Node) *Node {
	switch n.Type {
	case html.DocumentNode:
		d := &Node{Type: TypeDocument, Parent: parent}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if ch := convert(d, c); ch != nil {
				d.Children = append(d.Children, ch)
			}
		}
		return d
	case html.ElementNode:
		el := &Node{
			Type:   TypeElement,
			Tag:    strings.ToLower(n.Data),
			Attr:   map[string]string{},
			Parent: parent,
		}
		for _, a := range n.Attr {
			el.Attr[strings.ToLower(a.Key)] = a.Val
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if ch := convert(el, c); ch != nil {
				el.Children = append(el.Children, ch)
			}
		}
		return el
	case html.TextNode:
		return &Node{Type: TypeText, Text: n.Data, Parent: parent}
	default:
		return nil
	}
}

// Get returns an attribute. Missing attributes are empty.
func (n *Node) Get(key string) string {
	if n == nil || n.Attr == nil {
		return ""
	}
	return n.Attr[strings.ToLower(key)]
}

// Classes returns the class attribute split on whitespace.
func (n *Node) Classes() []string {
	if n == nil {
		return nil
	}
	return strings.Fields(n.Get("class"))
}

// ByID walks the subtree for an element with that id.
func (n *Node) ByID(id string) *Node {
	if n == nil {
		return nil
	}
	if n.Type == TypeElement && n.Get("id") == id {
		return n
	}
	for _, c := range n.Children {
		if f := c.ByID(id); f != nil {
			return f
		}
	}
	return nil
}

// First returns the first element with the given tag.
func (n *Node) First(tag string) *Node {
	if n == nil {
		return nil
	}
	tag = strings.ToLower(tag)
	if n.Type == TypeElement && n.Tag == tag {
		return n
	}
	for _, c := range n.Children {
		if f := c.First(tag); f != nil {
			return f
		}
	}
	return nil
}

// TextContent concatenates descendant text.
func (n *Node) TextContent() string {
	if n == nil {
		return ""
	}
	if n.Type == TypeText {
		return n.Text
	}
	var b strings.Builder
	for _, c := range n.Children {
		b.WriteString(c.TextContent())
	}
	return b.String()
}

// Walk visits n and every descendant, preorder.
func (n *Node) Walk(fn func(*Node)) {
	if n == nil {
		return
	}
	fn(n)
	for _, c := range n.Children {
		c.Walk(fn)
	}
}
