// Package paginate implements database-style cursor pagination for large HTML
// documents: instead of parsing, styling, laying out, and painting an entire
// multi-thousand-node DOM up front, it scans <head> once and streams fixed-size
// slices (default 100 nodes) on demand using a resumable byte-offset + ancestor
// stack cursor.
package paginate

import (
	"bytes"
	"fmt"
	"image"
	"io"
	"strings"

	"github.com/darianmavgo/chromiumgo/blink/css"
	"github.com/darianmavgo/chromiumgo/blink/dom"
	"github.com/darianmavgo/chromiumgo/blink/layout"
	"github.com/darianmavgo/chromiumgo/blink/paint"
	"github.com/darianmavgo/chromiumgo/skia"
	"golang.org/x/net/html"
)

// DefaultPageSize is the number of body DOM nodes loaded per page slice.
const DefaultPageSize = 100

// TagFrame records an open ancestor element across page boundaries so CSS
// descendant/child selectors continue to match on subsequent pages.
type TagFrame struct {
	Tag   string
	Attrs [][2]string
}

// Cursor is a database-style keyset cursor pointing to the exact byte offset
// and open-element stack in the source HTML stream.
type Cursor struct {
	PageNum      int
	ByteOffset   int
	NodesEmitted int
	OpenStack    []TagFrame
	Done         bool
}

// PageSlice is one paginated slice of a document (up to PageSize body nodes).
type PageSlice struct {
	PageNum      int
	NodeCount    int
	ByteStart    int
	ByteEnd      int
	Doc          *dom.Node
	CursorBefore Cursor
	CursorAfter  Cursor
	HasMore      bool
}

// Paginator streams an HTML document in fixed-node-count slices.
type Paginator struct {
	raw      []byte
	pageSize int
	title    string
	sheets   []string
	rules    []css.Rule
	fonts    *skia.Fonts

	cursor  Cursor
	cursors []Cursor // bookmarked cursor per 1-based page index
}

var voidElements = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true,
	"hr": true, "img": true, "input": true, "link": true, "meta": true,
	"param": true, "source": true, "track": true, "wbr": true,
}

var rawSkipElements = map[string]bool{
	"script": true, "style": true, "noscript": true, "template": true,
}

// Open initializes a Paginator over raw HTML with the given pageSize (defaults to 100).
// It scans only up to <body> (collecting <title> and inline <style> sheets) so
// initialization is O(head) rather than O(document).
func Open(raw []byte, pageSize int) (*Paginator, error) {
	if pageSize <= 0 {
		pageSize = DefaultPageSize
	}
	p := &Paginator{
		raw:      raw,
		pageSize: pageSize,
		fonts:    skia.NewFonts(),
	}
	bodyOffset, err := p.scanHead()
	if err != nil {
		return nil, err
	}
	order := 0
	p.rules = css.Parse(css.UserAgent, css.OriginUA, &order)
	for _, s := range p.sheets {
		p.rules = append(p.rules, css.Parse(s, css.OriginAuthor, &order)...)
	}
	p.cursor = Cursor{
		PageNum:    0,
		ByteOffset: bodyOffset,
		OpenStack:  []TagFrame{{Tag: "html"}, {Tag: "body"}},
	}
	p.cursors = []Cursor{p.cursor}
	return p, nil
}

// Title returns the document's <title> discovered during head scan.
func (p *Paginator) Title() string { return p.title }

// Cursor returns a copy of the current stream cursor.
func (p *Paginator) Cursor() Cursor { return cloneCursor(p.cursor) }

// scanHead extracts <title> and <style> blocks until <body> opens (or returns 0 if no <body>).
func (p *Paginator) scanHead() (int, error) {
	z := html.NewTokenizer(bytes.NewReader(p.raw))
	offset := 0
	inTitle := false
	inStyle := false
	var styleBuf strings.Builder
	var titleBuf strings.Builder

	for {
		tt := z.Next()
		tokLen := len(z.Raw())
		offset += tokLen

		switch tt {
		case html.ErrorToken:
			if z.Err() == io.EOF {
				return 0, nil
			}
			return 0, z.Err()
		case html.StartTagToken:
			tn, hasAttr := z.TagName()
			tag := strings.ToLower(string(tn))
			if tag == "body" {
				// Consume body attributes if any, then start paginating right after <body>.
				for hasAttr {
					_, _, hasAttr = z.TagAttr()
				}
				return offset, nil
			}
			switch tag {
			case "title":
				inTitle = true
				titleBuf.Reset()
			case "style":
				inStyle = true
				styleBuf.Reset()
			}
		case html.EndTagToken:
			tn, _ := z.TagName()
			tag := strings.ToLower(string(tn))
			if tag == "title" && inTitle {
				inTitle = false
				if p.title == "" {
					p.title = strings.Join(strings.Fields(titleBuf.String()), " ")
				}
			} else if tag == "style" && inStyle {
				inStyle = false
				p.sheets = append(p.sheets, styleBuf.String())
			}
		case html.TextToken:
			if inTitle {
				titleBuf.Write(z.Text())
			} else if inStyle {
				styleBuf.Write(z.Text())
			}
		}
	}
}

// NextPage advances the cursor by up to PageSize body DOM nodes and returns a
// self-contained DOM slice with reconstructed open ancestors.
func (p *Paginator) NextPage() (*PageSlice, error) {
	return p.FetchFrom(p.cursor)
}

// FetchPage jumps directly to a previously seen 1-based page number, or streams
// forward until pageNum is reached.
func (p *Paginator) FetchPage(pageNum int) (*PageSlice, error) {
	if pageNum < 1 {
		return nil, fmt.Errorf("paginate: page %d < 1", pageNum)
	}
	if pageNum-1 < len(p.cursors) {
		return p.FetchFrom(p.cursors[pageNum-1])
	}
	var sl *PageSlice
	var err error
	for len(p.cursors) < pageNum {
		sl, err = p.NextPage()
		if err != nil {
			return nil, err
		}
		if !sl.HasMore && sl.PageNum < pageNum {
			return nil, fmt.Errorf("paginate: page %d out of range (last page %d)", pageNum, sl.PageNum)
		}
	}
	return p.FetchFrom(p.cursors[pageNum-1])
}

// FetchFrom streams one PageSize slice starting from the given cursor without
// scanning earlier bytes of the document.
func (p *Paginator) FetchFrom(start Cursor) (*PageSlice, error) {
	if start.Done || start.ByteOffset >= len(p.raw) {
		return &PageSlice{
			PageNum:      start.PageNum,
			ByteStart:    start.ByteOffset,
			ByteEnd:      start.ByteOffset,
			CursorBefore: cloneCursor(start),
			CursorAfter:  Cursor{PageNum: start.PageNum, ByteOffset: len(p.raw), NodesEmitted: start.NodesEmitted, Done: true},
			HasMore:      false,
		}, nil
	}

	doc := &dom.Node{Type: dom.TypeDocument}
	// Reconstruct the ancestor chain from the cursor's OpenStack so CSS
	// selectors and layout containment match the original document.
	stack := cloneStack(start.OpenStack)
	if len(stack) == 0 {
		stack = []TagFrame{{Tag: "html"}, {Tag: "body"}}
	}
	nodeStack := make([]*dom.Node, 0, len(stack)+8)
	parent := doc
	for _, f := range stack {
		el := dom.NewElement(doc, f.Tag)
		for _, kv := range f.Attrs {
			el.SetAttr(kv[0], kv[1])
		}
		el.Parent = parent
		parent.Children = append(parent.Children, el)
		nodeStack = append(nodeStack, el)
		parent = el
	}

	z := html.NewTokenizer(bytes.NewReader(p.raw[start.ByteOffset:]))
	offset := start.ByteOffset
	emitted := 0
	done := false
	skipDepth := 0
	skipTag := ""

	for emitted < p.pageSize {
		tt := z.Next()
		rawTok := z.Raw()
		offset += len(rawTok)

		switch tt {
		case html.ErrorToken:
			if z.Err() == io.EOF {
				done = true
				break
			}
			return nil, z.Err()

		case html.StartTagToken, html.SelfClosingTagToken:
			tn, hasAttr := z.TagName()
			tag := strings.ToLower(string(tn))
			var attrs [][2]string
			for hasAttr {
				k, v, more := z.TagAttr()
				attrs = append(attrs, [2]string{strings.ToLower(string(k)), string(v)})
				hasAttr = more
			}
			if skipDepth > 0 {
				if tt == html.StartTagToken && tag == skipTag {
					skipDepth++
				}
				continue
			}
			if rawSkipElements[tag] {
				if tt == html.StartTagToken {
					skipDepth = 1
					skipTag = tag
				}
				continue
			}
			el := dom.NewElement(doc, tag)
			for _, kv := range attrs {
				el.SetAttr(kv[0], kv[1])
			}
			curParent := nodeStack[len(nodeStack)-1]
			el.Parent = curParent
			curParent.Children = append(curParent.Children, el)
			emitted++

			if tt == html.StartTagToken && !voidElements[tag] {
				stack = append(stack, TagFrame{Tag: tag, Attrs: attrs})
				nodeStack = append(nodeStack, el)
			}

		case html.EndTagToken:
			tn, _ := z.TagName()
			tag := strings.ToLower(string(tn))
			if skipDepth > 0 {
				if tag == skipTag {
					skipDepth--
					if skipDepth == 0 {
						skipTag = ""
					}
				}
				continue
			}
			if tag == "body" || tag == "html" {
				done = true
				break
			}
			// Pop back to matching tag (keeping html & body on stack).
			for i := len(stack) - 1; i >= 2; i-- {
				if stack[i].Tag == tag {
					stack = stack[:i]
					nodeStack = nodeStack[:i]
					break
				}
			}

		case html.TextToken:
			if skipDepth > 0 {
				continue
			}
			txt := string(z.Text())
			if strings.TrimSpace(txt) == "" {
				continue
			}
			curParent := nodeStack[len(nodeStack)-1]
			curParent.Children = append(curParent.Children, &dom.Node{
				Type:   dom.TypeText,
				Text:   txt,
				Parent: curParent,
				Owner:  doc,
			})
			emitted++
		}
		if done {
			break
		}
	}

	if offset >= len(p.raw) {
		done = true
	}
	nextCursor := Cursor{
		PageNum:      start.PageNum + 1,
		ByteOffset:   offset,
		NodesEmitted: start.NodesEmitted + emitted,
		OpenStack:    cloneStack(stack),
		Done:         done,
	}
	p.cursor = nextCursor
	if nextCursor.PageNum == len(p.cursors) {
		p.cursors = append(p.cursors, cloneCursor(nextCursor))
	}

	return &PageSlice{
		PageNum:      start.PageNum + 1,
		NodeCount:    emitted,
		ByteStart:    start.ByteOffset,
		ByteEnd:      offset,
		Doc:          doc,
		CursorBefore: cloneCursor(start),
		CursorAfter:  cloneCursor(nextCursor),
		HasMore:      !done,
	}, nil
}

// RenderSlice cascades CSS, lays out, and paints ONLY the nodes in sl.
func (p *Paginator) RenderSlice(sl *PageSlice, viewportWidth float64) (*image.NRGBA, *layout.Box) {
	if sl == nil || sl.Doc == nil {
		return nil, nil
	}
	if viewportWidth <= 0 {
		viewportWidth = 800
	}
	styles := css.Apply(sl.Doc, p.rules)
	box := layout.Layout(sl.Doc, styles, nil, p.fonts, viewportWidth)
	img := paint.Paint(box, viewportWidth)
	return img, box
}

func cloneStack(in []TagFrame) []TagFrame {
	out := make([]TagFrame, len(in))
	for i, f := range in {
		cp := make([][2]string, len(f.Attrs))
		copy(cp, f.Attrs)
		out[i] = TagFrame{Tag: f.Tag, Attrs: cp}
	}
	return out
}

func cloneCursor(c Cursor) Cursor {
	c.OpenStack = cloneStack(c.OpenStack)
	return c
}
