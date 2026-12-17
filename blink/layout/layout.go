// Package layout builds a block and inline box tree from a DOM and computed
// styles. Floats, flex, grid, absolute positioning, and margin collapsing
// are not implemented. A specified height is a minimum so overflow stays visible.
package layout

import (
	"image"
	"image/color"
	"strconv"
	"strings"
	"unicode"

	"github.com/darianmavgo/chromiumgo/blink/css"
	"github.com/darianmavgo/chromiumgo/blink/dom"
	"github.com/darianmavgo/chromiumgo/skia"
)

// Box is a border box in document coordinates.
type Box struct {
	Node     *dom.Node
	Style    *css.Style
	X, Y     float64
	W, H     float64
	ContentW float64
	ContentH float64
	Pad      [4]float64 // top right bottom left
	BorderW  [4]float64
	Margin   [4]float64

	Children []*Box
	Lines    []Line
	Image    image.Image
}

// Line is one line box. Y is the top of the line in document coordinates.
type Line struct {
	Y, H, Baseline float64
	Runs           []Run
}

// Run is text or an atomic image on a line. Node is the text node or the
// replaced element it came from.
type Run struct {
	Node       *dom.Node
	Text       string
	X, W       float64
	Face       *skia.Face
	Color      color.NRGBA
	Img        image.Image
	ImgW, ImgH float64
}

// ByID finds a box whose element has id.
func (b *Box) ByID(id string) *Box {
	if b == nil {
		return nil
	}
	if b.Node != nil && b.Node.Get("id") == id {
		return b
	}
	for _, c := range b.Children {
		if f := c.ByID(id); f != nil {
			return f
		}
	}
	return nil
}

// Layout lays out the document at the given viewport width.
func Layout(doc *dom.Node, styles map[*dom.Node]*css.Style, replaced map[*dom.Node]image.Image, fonts *skia.Fonts, viewport float64) *Box {
	if fonts == nil {
		fonts = skia.NewFonts()
	}
	if viewport < 1 {
		viewport = 1
	}
	el := doc
	if doc != nil && doc.Type == dom.TypeDocument {
		if h := doc.First("html"); h != nil {
			el = h
		}
	}
	e := &engine{styles: styles, replaced: replaced, fonts: fonts}
	return e.layoutBlock(el, 0, 0, viewport, -1)
}

type engine struct {
	styles   map[*dom.Node]*css.Style
	replaced map[*dom.Node]image.Image
	fonts    *skia.Fonts
}

func (e *engine) style(n *dom.Node) *css.Style {
	if n != nil {
		if s, ok := e.styles[n]; ok && s != nil {
			return s
		}
	}
	return css.Initial()
}

func (e *engine) layoutBlock(n *dom.Node, x, y, cbW, cbH float64) *Box {
	if n == nil || n.Type != dom.TypeElement {
		return nil
	}
	st := e.style(n)
	if st.Display == "none" {
		return nil
	}
	font := st.FontSize
	pad := resolveSides(st.Padding, font, cbW)
	bw := st.BorderWidth

	ml, mlAuto := marginUsed(st.Margin[3], font, cbW)
	mr, mrAuto := marginUsed(st.Margin[1], font, cbW)
	mt, _ := marginUsed(st.Margin[0], font, cbW)
	mb, _ := marginUsed(st.Margin[2], font, cbW)

	widthSet := false
	var contentW float64
	if st.Width.Unit != css.UnitAuto {
		if w, ok := css.Resolve(st.Width, font, cbW); ok {
			contentW = w
			widthSet = true
		}
	}
	heightSet := false
	var specH float64
	if st.Height.Unit != css.UnitAuto {
		if h, ok := css.Resolve(st.Height, font, cbH); ok {
			specH = h
			heightSet = true
		}
	}

	repl, isRepl := e.replacedElem(n)
	if isRepl {
		contentW, specH = replacedSize(n, repl, contentW, specH, widthSet, heightSet)
		widthSet, heightSet = true, true
	}

	if !widthSet {
		if mlAuto {
			ml = 0
		}
		if mrAuto {
			mr = 0
		}
		contentW = cbW - ml - mr - bw[3] - bw[1] - pad[3] - pad[1]
		if contentW < 0 {
			contentW = 0
		}
	} else {
		leftover := cbW - contentW - pad[3] - pad[1] - bw[3] - bw[1]
		if !mlAuto {
			leftover -= ml
		}
		if !mrAuto {
			leftover -= mr
		}
		switch {
		case mlAuto && mrAuto && leftover > 0:
			ml = leftover / 2
			mr = leftover - ml
		case mlAuto && leftover > 0:
			ml = leftover
		case mrAuto && leftover > 0:
			mr = leftover
		}
	}

	b := &Box{
		Node: n, Style: st,
		X: x + ml, Y: y + mt,
		Pad: pad, BorderW: bw, ContentW: contentW,
		Margin: [4]float64{mt, mr, mb, ml},
	}
	if isRepl {
		b.ContentH = specH
		b.W = contentW + pad[1] + pad[3] + bw[1] + bw[3]
		b.H = specH + pad[0] + pad[2] + bw[0] + bw[2]
		b.Image = repl
		return b
	}

	contentX := b.X + bw[3] + pad[3]
	contentY := b.Y + bw[0] + pad[0]
	var contentH float64
	segs := e.partition(n)
	if len(segs) == 1 && segs[0].block == nil {
		b.Lines = e.wrapLines(segs[0].inlines, st, contentX, contentY, contentW)
		for _, ln := range b.Lines {
			if bottom := ln.Y + ln.H - contentY; bottom > contentH {
				contentH = bottom
			}
		}
	} else {
		cy := contentY
		for _, seg := range segs {
			if seg.block != nil {
				child := e.layoutBlock(seg.block, contentX, cy, contentW, -1)
				if child == nil {
					continue
				}
				b.Children = append(b.Children, child)
				cy += child.Margin[0] + child.H + child.Margin[2]
				continue
			}
			lines := e.wrapLines(seg.inlines, st, contentX, cy, contentW)
			if len(lines) == 0 {
				continue
			}
			var h float64
			for _, ln := range lines {
				if bottom := ln.Y + ln.H - cy; bottom > h {
					h = bottom
				}
			}
			anon := &Box{Style: st, X: contentX, Y: cy, W: contentW, H: h, ContentW: contentW, ContentH: h, Lines: lines}
			b.Children = append(b.Children, anon)
			cy += h
		}
		contentH = cy - contentY
	}
	if heightSet && specH > contentH {
		contentH = specH
	}
	b.ContentH = contentH
	b.W = contentW + pad[1] + pad[3] + bw[1] + bw[3]
	b.H = contentH + pad[0] + pad[2] + bw[0] + bw[2]
	return b
}

func (e *engine) replacedElem(n *dom.Node) (image.Image, bool) {
	if n.Tag != "img" && n.Tag != "canvas" {
		return nil, false
	}
	return e.replaced[n], true
}

func replacedSize(n *dom.Node, img image.Image, specW, specH float64, wSet, hSet bool) (float64, float64) {
	iw, ih := intrinsic(n, img)
	switch {
	case wSet && hSet:
		return specW, specH
	case wSet && iw > 0 && ih > 0:
		return specW, ih * specW / iw
	case hSet && iw > 0 && ih > 0:
		return iw * specH / ih, specH
	case wSet:
		if ih == 0 {
			ih = specW
		}
		return specW, ih
	case hSet:
		if iw == 0 {
			iw = specH
		}
		return iw, specH
	default:
		return iw, ih
	}
}

func intrinsic(n *dom.Node, img image.Image) (float64, float64) {
	aw, aok := attrPx(n, "width")
	ah, bok := attrPx(n, "height")
	var iw, ih float64
	if img != nil {
		b := img.Bounds()
		iw, ih = float64(b.Dx()), float64(b.Dy())
	}
	if n.Tag == "canvas" {
		if !aok {
			aw, aok = 300, true
		}
		if !bok {
			ah, bok = 150, true
		}
	}
	switch {
	case aok && bok:
		return aw, ah
	case img != nil && aok && iw > 0:
		return aw, ih * aw / iw
	case img != nil && bok && ih > 0:
		return iw * ah / ih, ah
	case img != nil && (iw > 0 || ih > 0):
		return iw, ih
	case n.Tag == "canvas":
		return 300, 150
	case aok:
		return aw, aw
	case bok:
		return ah, ah
	default:
		return 0, 0
	}
}

func attrPx(n *dom.Node, name string) (float64, bool) {
	s := strings.TrimSpace(strings.TrimSuffix(strings.ToLower(n.Get(name)), "px"))
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

type segment struct {
	block   *dom.Node
	inlines []*dom.Node
}

func (e *engine) partition(n *dom.Node) []segment {
	hasBlock := false
	for _, c := range n.Children {
		if e.isBlock(c) {
			hasBlock = true
			break
		}
	}
	var segs []segment
	var inl []*dom.Node
	flush := func() {
		if len(inl) == 0 {
			return
		}
		segs = append(segs, segment{inlines: append([]*dom.Node(nil), inl...)})
		inl = nil
	}
	for _, c := range n.Children {
		if e.isBlock(c) {
			flush()
			segs = append(segs, segment{block: c})
			continue
		}
		if c.Type != dom.TypeElement && c.Type != dom.TypeText {
			continue // comments and doctypes take no space
		}
		if c.Type == dom.TypeElement && e.style(c).Display == "none" {
			continue
		}
		if hasBlock && c.Type == dom.TypeText && strings.TrimSpace(c.Text) == "" {
			continue
		}
		inl = append(inl, c)
	}
	flush()
	return segs
}

func (e *engine) isBlock(n *dom.Node) bool {
	return n != nil && n.Type == dom.TypeElement && e.style(n).Display == "block"
}

func resolveSides(sides [4]css.Length, font, cbW float64) [4]float64 {
	var out [4]float64
	for i, l := range sides {
		if l.Unit == css.UnitAuto {
			continue
		}
		if v, ok := css.Resolve(l, font, cbW); ok {
			out[i] = v
		}
	}
	return out
}

func marginUsed(l css.Length, font, cbW float64) (v float64, auto bool) {
	if l.Unit == css.UnitAuto {
		return 0, true
	}
	v, _ = css.Resolve(l, font, cbW)
	return v, false
}

const (
	atomWord = iota
	atomSpace
	atomBreak
	atomImage
)

type atom struct {
	kind    int
	node    *dom.Node
	text    string
	st      *css.Style
	img     image.Image
	w, h    float64
	face    *skia.Face
	advance float64
}

func (e *engine) wrapLines(nodes []*dom.Node, block *css.Style, x, y, maxW float64) []Line {
	atoms := e.collect(nodes)
	if len(atoms) == 0 {
		return nil
	}
	limit := maxW
	if block.WhiteSpace == "pre" || block.WhiteSpace == "nowrap" {
		limit = 1e12
	}
	strutH, strutA, strutD := e.strut(block)
	var lines []built
	var cur built
	cur.ascent, cur.descent, cur.height = strutA, strutD, strutH
	flush := func() {
		cur.trimSpace()
		if len(cur.runs) == 0 {
			cur = built{ascent: strutA, descent: strutD, height: strutH}
			return
		}
		if cur.height < cur.ascent+cur.descent {
			cur.height = cur.ascent + cur.descent
		}
		lines = append(lines, cur)
		cur = built{ascent: strutA, descent: strutD, height: strutH}
	}
	for _, a := range atoms {
		switch a.kind {
		case atomBreak:
			flush()
		case atomSpace:
			if len(cur.runs) == 0 {
				continue
			}
			if cur.width+a.advance > limit && cur.width > 0 {
				flush()
				continue
			}
			cur.add(Run{Node: a.node, Text: " ", X: 0, W: a.advance, Face: a.face, Color: a.st.Color}, a.advance, a.face, 0)
		case atomWord:
			if cur.width > 0 && cur.width+a.advance > limit {
				flush()
			}
			cur.add(Run{Node: a.node, Text: a.text, W: a.advance, Face: a.face, Color: a.st.Color}, a.advance, a.face, 0)
		case atomImage:
			if cur.width > 0 && cur.width+a.w > limit {
				flush()
			}
			cur.add(Run{Node: a.node, Img: a.img, W: a.w, ImgW: a.w, ImgH: a.h}, a.w, nil, a.h)
		}
	}
	flush()

	var out []Line
	penY := y
	for _, ln := range lines {
		shift := 0.0
		switch block.TextAlign {
		case "center":
			if maxW > ln.width {
				shift = (maxW - ln.width) / 2
			}
		case "right":
			if maxW > ln.width {
				shift = maxW - ln.width
			}
		}
		line := Line{
			Y:        penY,
			H:        ln.height,
			Baseline: penY + ln.ascent,
		}
		px := x + shift
		for _, r := range ln.runs {
			r.X = px
			px += r.W
			line.Runs = append(line.Runs, r)
		}
		out = append(out, line)
		penY += ln.height
	}
	return out
}

type built struct {
	runs            []Run
	width           float64
	ascent, descent float64
	height          float64
}

func (b *built) add(r Run, w float64, face *skia.Face, imgH float64) {
	b.runs = append(b.runs, r)
	b.width += w
	if face != nil {
		if face.Ascent > b.ascent {
			b.ascent = face.Ascent
		}
		if face.Descent > b.descent {
			b.descent = face.Descent
		}
		h := face.Ascent + face.Descent + face.LineGap
		if h > b.height {
			b.height = h
		}
	}
	if imgH > b.height {
		b.height = imgH
	}
}

func (b *built) trimSpace() {
	for len(b.runs) > 0 {
		last := b.runs[len(b.runs)-1]
		if last.Text != " " || last.Img != nil {
			return
		}
		b.width -= last.W
		b.runs = b.runs[:len(b.runs)-1]
	}
}

func (e *engine) strut(st *css.Style) (h, ascent, descent float64) {
	face := e.fonts.Face(st.FontFamily, st.FontSize, st.FontWeight, st.FontStyle == "italic")
	switch st.LineHeight.Unit {
	case css.UnitPx:
		h = st.LineHeight.Value
	case css.UnitNumber:
		h = st.LineHeight.Value * st.FontSize
	default:
		h = face.Ascent + face.Descent + face.LineGap
	}
	if h < 0 {
		h = 0
	}
	extra := h - (face.Ascent + face.Descent)
	if extra < 0 {
		extra = 0
		h = face.Ascent + face.Descent
	}
	return h, face.Ascent + extra/2, face.Descent + extra/2
}

func (e *engine) collect(nodes []*dom.Node) []atom {
	var out []atom
	for _, n := range nodes {
		e.collectOne(n, &out)
	}
	return out
}

func (e *engine) collectOne(n *dom.Node, out *[]atom) {
	if n == nil {
		return
	}
	if n.Type == dom.TypeText {
		st := e.style(n.Parent)
		e.appendText(n, st, out)
		return
	}
	if n.Type != dom.TypeElement {
		return
	}
	st := e.style(n)
	if st.Display == "none" {
		return
	}
	if n.Tag == "br" {
		*out = append(*out, atom{kind: atomBreak, st: st})
		return
	}
	if n.Tag == "img" || n.Tag == "canvas" {
		if st.Display == "block" {
			return
		}
		img := e.replaced[n]
		w, h := replacedSize(n, img, 0, 0, false, false)
		if st.Width.Unit != css.UnitAuto || st.Height.Unit != css.UnitAuto {
			ws := st.Width.Unit != css.UnitAuto
			hs := st.Height.Unit != css.UnitAuto
			var sw, sh float64
			if ws {
				sw, _ = css.Resolve(st.Width, st.FontSize, 1e9)
			}
			if hs {
				sh, _ = css.Resolve(st.Height, st.FontSize, -1)
			}
			w, h = replacedSize(n, img, sw, sh, ws, hs)
		}
		*out = append(*out, atom{kind: atomImage, node: n, st: st, img: img, w: w, h: h})
		return
	}
	for _, c := range n.Children {
		e.collectOne(c, out)
	}
}

func (e *engine) appendText(n *dom.Node, st *css.Style, out *[]atom) {
	text := n.Text
	face := e.fonts.Face(st.FontFamily, st.FontSize, st.FontWeight, st.FontStyle == "italic")
	if st.WhiteSpace == "pre" {
		parts := strings.Split(text, "\n")
		for i, line := range parts {
			if i > 0 {
				*out = append(*out, atom{kind: atomBreak, st: st})
			}
			if line == "" {
				continue
			}
			*out = append(*out, atom{kind: atomWord, node: n, text: line, st: st, face: face, advance: face.Measure(line)})
		}
		return
	}
	var word strings.Builder
	flush := func() {
		if word.Len() == 0 {
			return
		}
		s := word.String()
		*out = append(*out, atom{kind: atomWord, node: n, text: s, st: st, face: face, advance: face.Measure(s)})
		word.Reset()
	}
	inSpace := false
	for _, r := range text {
		if unicode.IsSpace(r) {
			flush()
			inSpace = true
			continue
		}
		if inSpace {
			sp := face.Measure(" ")
			*out = append(*out, atom{kind: atomSpace, node: n, text: " ", st: st, face: face, advance: sp})
			inSpace = false
		}
		word.WriteRune(r)
	}
	flush()
	if inSpace {
		sp := face.Measure(" ")
		*out = append(*out, atom{kind: atomSpace, node: n, text: " ", st: st, face: face, advance: sp})
	}
}
