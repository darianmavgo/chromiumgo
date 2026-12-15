package css

import (
	"image/color"
	"strconv"
	"strings"

	"github.com/darianmavgo/chromiumgo/blink/dom"
)

// Style is the computed style used by layout. Lengths that depend on the
// containing block stay unresolved; font-size is in pixels.
type Style struct {
	Display    string
	Color      color.NRGBA
	Background color.NRGBA
	HasBG      bool

	FontSize   float64
	FontWeight int
	FontStyle  string // normal or italic
	FontFamily string
	TextAlign  string // left, right, center
	WhiteSpace string // normal, pre, nowrap
	LineHeight Length

	Width, Height Length
	Margin        [4]Length // top right bottom left
	Padding       [4]Length
	BorderWidth   [4]float64 // pixels
	BorderColor   color.NRGBA
}

// Initial is the root style before the user-agent sheet (medium font, black).
func Initial() *Style {
	return &Style{
		Display:    "block",
		Color:      color.NRGBA{A: 255},
		FontSize:   16,
		FontWeight: 400,
		FontStyle:  "normal",
		FontFamily: "sans-serif",
		TextAlign:  "left",
		WhiteSpace: "normal",
		LineHeight: Length{Unit: UnitAuto},
	}
}

// Apply computes a style for every element, parent before child.
func Apply(doc *dom.Node, rules []Rule) map[*dom.Node]*Style {
	out := map[*dom.Node]*Style{}
	var walk func(*dom.Node, *Style)
	walk = func(n *dom.Node, parent *Style) {
		if parent == nil {
			parent = Initial()
		}
		next := parent
		if n.Type == dom.TypeElement {
			st := Compute(n, parent, rules)
			out[n] = st
			next = st
		}
		for _, c := range n.Children {
			walk(c, next)
		}
	}
	walk(doc, nil)
	return out
}

type winner struct {
	rank  int
	spec  [3]int
	order int
	val   string
}

func better(a, b winner) bool {
	if a.rank != b.rank {
		return a.rank > b.rank
	}
	if a.spec[0] != b.spec[0] {
		return a.spec[0] > b.spec[0]
	}
	if a.spec[1] != b.spec[1] {
		return a.spec[1] > b.spec[1]
	}
	if a.spec[2] != b.spec[2] {
		return a.spec[2] > b.spec[2]
	}
	return a.order > b.order
}

// Compute returns the computed style of element n.
func Compute(n *dom.Node, parent *Style, rules []Rule) *Style {
	if parent == nil {
		parent = Initial()
	}
	st := &Style{
		Display:    "inline",
		Color:      parent.Color,
		FontSize:   parent.FontSize,
		FontWeight: parent.FontWeight,
		FontStyle:  parent.FontStyle,
		FontFamily: parent.FontFamily,
		TextAlign:  parent.TextAlign,
		WhiteSpace: parent.WhiteSpace,
		LineHeight: parent.LineHeight,
		Width:      Length{Unit: UnitAuto},
		Height:     Length{Unit: UnitAuto},
		Margin: [4]Length{
			{Unit: UnitPx}, {Unit: UnitPx}, {Unit: UnitPx}, {Unit: UnitPx},
		},
		Padding: [4]Length{
			{Unit: UnitPx}, {Unit: UnitPx}, {Unit: UnitPx}, {Unit: UnitPx},
		},
	}
	wins := map[string]winner{}
	consider := func(prop, val string, important bool, origin Origin, spec [3]int, order int) {
		rank := 1
		if origin == OriginAuthor {
			rank = 2
		}
		if important {
			if origin == OriginAuthor {
				rank = 4
			} else {
				rank = 3
			}
		}
		w := winner{rank, spec, order, val}
		if old, ok := wins[prop]; !ok || better(w, old) {
			wins[prop] = w
		}
	}
	for _, r := range rules {
		if !Match(r.Sel, n) {
			continue
		}
		for _, d := range r.Decls {
			consider(d.Prop, d.Value, d.Important, r.Origin, r.Spec, d.Order)
		}
	}
	if inline := strings.TrimSpace(n.Get("style")); inline != "" {
		ord := 0
		for _, d := range parseDecls(inline, &ord) {
			consider(d.Prop, d.Value, d.Important, OriginAuthor, [3]int{1, 0, 0}, 1<<30+d.Order)
		}
	}

	if w, ok := wins["font-size"]; ok {
		st.FontSize = resolveFontSize(w.val, parent.FontSize)
		if st.FontSize < 0 {
			st.FontSize = 0
		}
	}
	if w, ok := wins["font-weight"]; ok {
		st.FontWeight = resolveWeight(w.val, parent.FontWeight)
	}
	if w, ok := wins["font-style"]; ok {
		switch strings.ToLower(strings.TrimSpace(w.val)) {
		case "italic", "oblique":
			st.FontStyle = "italic"
		default:
			st.FontStyle = "normal"
		}
	}
	if w, ok := wins["font-family"]; ok {
		st.FontFamily = firstFamily(w.val)
	}
	if w, ok := wins["color"]; ok {
		if c, current, ok := ParseColor(w.val); ok && !current {
			st.Color = c
		}
	}
	if w, ok := wins["background-color"]; ok {
		if c, current, ok := ParseColor(w.val); ok {
			if current {
				c = st.Color
			}
			st.Background = c
			st.HasBG = c.A > 0
		}
	}
	if w, ok := wins["display"]; ok {
		switch strings.ToLower(strings.TrimSpace(w.val)) {
		case "block", "inline", "inline-block", "none":
			st.Display = strings.ToLower(strings.TrimSpace(w.val))
		default:
			st.Display = "inline"
		}
	}
	if w, ok := wins["text-align"]; ok {
		switch strings.ToLower(strings.TrimSpace(w.val)) {
		case "right", "end":
			st.TextAlign = "right"
		case "center":
			st.TextAlign = "center"
		default:
			st.TextAlign = "left"
		}
	}
	if w, ok := wins["white-space"]; ok {
		switch strings.ToLower(strings.TrimSpace(w.val)) {
		case "pre", "pre-wrap":
			// pre-wrap is preserved but not wrapped yet (same as pre).
			st.WhiteSpace = "pre"
		case "nowrap":
			st.WhiteSpace = "nowrap"
		default:
			st.WhiteSpace = "normal"
		}
	}
	if w, ok := wins["line-height"]; ok {
		st.LineHeight = parseLineHeight(w.val, st.FontSize)
	}
	if w, ok := wins["width"]; ok {
		if l, ok := parseLen(w.val); ok {
			st.Width = l
		}
	}
	if w, ok := wins["height"]; ok {
		if l, ok := parseLen(w.val); ok {
			st.Height = l
		}
	}
	for i, name := range [4]string{"margin-top", "margin-right", "margin-bottom", "margin-left"} {
		if w, ok := wins[name]; ok {
			if l, ok := parseLen(w.val); ok {
				st.Margin[i] = l
			}
		}
	}
	for i, name := range [4]string{"padding-top", "padding-right", "padding-bottom", "padding-left"} {
		if w, ok := wins[name]; ok {
			if l, ok := parseLen(w.val); ok {
				st.Padding[i] = l
			}
		}
	}
	for i, name := range [4]string{"border-top-width", "border-right-width", "border-bottom-width", "border-left-width"} {
		if w, ok := wins[name]; ok {
			st.BorderWidth[i] = parseBorderWidth(w.val, st.FontSize)
		}
	}
	st.BorderColor = st.Color
	if w, ok := wins["border-color"]; ok {
		if c, current, ok := ParseColor(w.val); ok && !current {
			st.BorderColor = c
		}
	}
	return st
}

func resolveFontSize(s string, parent float64) float64 {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "xx-small":
		return 9
	case "x-small":
		return 10
	case "small":
		return 13
	case "medium":
		return 16
	case "large":
		return 18
	case "x-large":
		return 24
	case "xx-large":
		return 32
	case "xxx-large":
		return 48
	case "smaller":
		return parent / 1.2
	case "larger":
		return parent * 1.2
	}
	if l, ok := parseLen(s); ok {
		switch l.Unit {
		case UnitPx:
			return l.Value
		case UnitEm:
			return l.Value * parent
		case UnitPercent:
			return l.Value / 100 * parent
		}
	}
	return parent
}

func resolveWeight(s string, parent int) int {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "normal":
		return 400
	case "bold":
		return 700
	case "bolder":
		if parent >= 600 {
			return 900
		}
		return 700
	case "lighter":
		if parent <= 500 {
			return 300
		}
		return 400
	default:
		v, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil {
			return 400
		}
		return v
	}
}

func parseLineHeight(s string, font float64) Length {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "normal" {
		return Length{Unit: UnitAuto}
	}
	if strings.HasSuffix(s, "%") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
		if err != nil {
			return Length{Unit: UnitAuto}
		}
		return Length{Unit: UnitPx, Value: font * v / 100}
	}
	if l, ok := parseLen(s); ok {
		if l.Unit == UnitEm {
			return Length{Unit: UnitPx, Value: l.Value * font}
		}
		return l
	}
	if v, err := strconv.ParseFloat(s, 64); err == nil {
		return Length{Unit: UnitNumber, Value: v}
	}
	return Length{Unit: UnitAuto}
}

func parseBorderWidth(s string, font float64) float64 {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "thin":
		return 1
	case "medium":
		return 3
	case "thick":
		return 5
	case "0":
		return 0
	}
	if l, ok := parseLen(s); ok {
		if v, ok := Resolve(l, font, -1); ok {
			if v < 0 {
				return 0
			}
			return v
		}
	}
	return 0
}

func firstFamily(s string) string {
	for _, t := range tokenize(s) {
		t = strings.Trim(t, `"' ,`)
		if t == "" {
			continue
		}
		return strings.ToLower(t)
	}
	return "sans-serif"
}
