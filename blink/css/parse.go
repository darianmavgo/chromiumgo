package css

import "strings"

// Origin is a cascade origin. Author beats user-agent at the same importance.
type Origin int

const (
	OriginUA Origin = iota
	OriginAuthor
)

// Decl is one longhand declaration.
type Decl struct {
	Prop      string
	Value     string
	Important bool
	Order     int

	parsed declParsed
}

// Rule is one selector plus its longhands.
type Rule struct {
	Sel    Selector
	Decls  []Decl
	Origin Origin
	Spec   [3]int
}

// Parse parses a stylesheet. Unknown at-rules and selectors outside the
// supported subset (see selector.go) are skipped.
// order is incremented for every emitted longhand so later declarations win.
func Parse(cssText string, origin Origin, order *int) []Rule {
	if order == nil {
		n := 0
		order = &n
	}
	s := stripComments(cssText)
	var rules []Rule
	i := 0
	for i < len(s) {
		for i < len(s) && isSpace(s[i]) {
			i++
		}
		if i >= len(s) {
			break
		}
		if s[i] == '@' {
			i = consumeAt(s, i, origin, order, &rules)
			continue
		}
		j := strings.IndexByte(s[i:], '{')
		if j < 0 {
			break
		}
		j += i
		prelude := s[i:j]
		body, after := readBlock(s, j)
		sels := parseSelectorList(prelude)
		if len(sels) > 0 {
			decls := parseDecls(body, order)
			for _, sel := range sels {
				rules = append(rules, Rule{Sel: sel, Decls: decls, Origin: origin, Spec: sel.Spec()})
			}
		}
		i = after
	}
	return rules
}

func consumeAt(s string, i int, origin Origin, order *int, rules *[]Rule) int {
	j := i + 1
	name, n := ident(s[j:])
	j += n
	k := j
	for k < len(s) && s[k] != '{' && s[k] != ';' {
		k++
	}
	if k >= len(s) {
		return len(s)
	}
	if s[k] == ';' {
		return k + 1
	}
	prelude := s[j:k]
	body, after := readBlock(s, k)
	if strings.EqualFold(name, "media") && mediaOK(prelude) {
		*rules = append(*rules, Parse(body, origin, order)...)
	}
	return after
}

func mediaOK(s string) bool {
	l := strings.ToLower(s)
	if strings.Contains(l, "print") && !strings.Contains(l, "screen") && !strings.Contains(l, "all") {
		return false
	}
	return true
}

func readBlock(s string, open int) (string, int) {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[open+1 : i], i + 1
			}
		}
	}
	return s[open+1:], len(s)
}

func stripComments(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if i+1 < len(s) && s[i] == '/' && s[i+1] == '*' {
			j := strings.Index(s[i+2:], "*/")
			if j < 0 {
				break
			}
			i += 2 + j + 2
			b.WriteByte(' ')
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func parseDecls(s string, order *int) []Decl {
	var out []Decl
	for _, part := range splitSemi(s) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		prop, val, ok := strings.Cut(part, ":")
		if !ok {
			continue
		}
		prop = strings.TrimSpace(prop)
		if !strings.HasPrefix(prop, "--") {
			prop = strings.ToLower(prop)
		}
		val = strings.TrimSpace(val)
		imp := false
		if i := strings.LastIndex(strings.ToLower(val), "!important"); i >= 0 {
			imp = true
			val = strings.TrimSpace(val[:i])
		}
		expand(prop, val, imp, order, &out)
	}
	return out
}

func expand(prop, val string, imp bool, order *int, out *[]Decl) {
	if strings.HasPrefix(prop, "--") {
		emit(prop, val, imp, order, out)
		return
	}
	switch prop {
	case "margin", "padding":
		sides := boxSides(val)
		if sides == nil {
			return
		}
		names := [4]string{prop + "-top", prop + "-right", prop + "-bottom", prop + "-left"}
		for i, name := range names {
			emit(name, sides[i], imp, order, out)
		}
	case "margin-top", "margin-right", "margin-bottom", "margin-left",
		"padding-top", "padding-right", "padding-bottom", "padding-left",
		"width", "height", "min-width", "max-width", "min-height", "max-height",
		"display", "color", "background-color", "background-image", "opacity", "visibility", "pointer-events", "transform",
		"box-sizing", "position", "z-index", "top", "right", "bottom", "left",
		"flex", "flex-direction", "flex-wrap", "justify-content", "align-items", "align-self", "flex-grow", "flex-basis", "order",
		"gap", "column-gap", "row-gap",
		"grid-template-columns", "border-radius", "overflow", "aspect-ratio", "object-fit",
		"font-size", "font-weight", "font-style", "font-family",
		"text-align", "text-decoration", "line-height", "white-space",
		"border-color", "border-top-color", "border-right-color", "border-bottom-color", "border-left-color":
		emit(prop, val, imp, order, out)
	case "flex-flow":
		for _, tok := range strings.Fields(strings.ToLower(val)) {
			switch tok {
			case "row", "column", "row-reverse", "column-reverse":
				emit("flex-direction", tok, imp, order, out)
			case "nowrap", "wrap", "wrap-reverse":
				emit("flex-wrap", tok, imp, order, out)
			}
		}
	case "inset":
		sides := boxSides(val)
		if sides != nil {
			names := [4]string{"top", "right", "bottom", "left"}
			for i, name := range names {
				emit(name, sides[i], imp, order, out)
			}
		}
	case "background":
		lowVal := strings.ToLower(strings.TrimSpace(val))
		if lowVal == "none" || lowVal == "0 0" || lowVal == "0" || lowVal == "transparent" {
			emit("background-color", "transparent", imp, order, out)
			return
		}
		if strings.Contains(lowVal, "radial-gradient(") {
			emit("background-image", val, imp, order, out)
			return
		}
		for _, tok := range tokenize(val) {
			if strings.Contains(tok, "var(") {
				emit("background-color", tok, imp, order, out)
				return
			}
			if _, _, ok := ParseColor(tok); ok {
				emit("background-color", tok, imp, order, out)
				return
			}
		}
	case "border":
		expandBorder(val, imp, order, out)
	case "border-top", "border-right", "border-bottom", "border-left":
		expandSideBorder(prop, val, imp, order, out)
	case "border-width":
		sides := boxSides(val)
		if sides == nil {
			return
		}
		names := [4]string{"border-top-width", "border-right-width", "border-bottom-width", "border-left-width"}
		for i, name := range names {
			emit(name, sides[i], imp, order, out)
		}
	case "border-top-width", "border-right-width", "border-bottom-width", "border-left-width":
		emit(prop, val, imp, order, out)
	}
}

func parseBorderShorthand(val string) (width, col string) {
	style := ""
	for _, tok := range tokenize(val) {
		low := strings.ToLower(tok)
		switch {
		case isBorderStyle(low):
			style = low
		case isBorderWidth(low):
			width = low
		default:
			if strings.Contains(tok, "var(") {
				col = tok
			} else if _, _, ok := ParseColor(tok); ok {
				col = tok
			}
		}
	}
	if style == "" {
		style = "none"
	}
	if style == "none" || style == "hidden" {
		width = "0"
	}
	if width == "" {
		width = "medium"
	}
	if col == "" {
		col = "currentcolor"
	}
	return width, col
}

func expandBorder(val string, imp bool, order *int, out *[]Decl) {
	width, col := parseBorderShorthand(val)
	for _, name := range []string{"border-top-width", "border-right-width", "border-bottom-width", "border-left-width"} {
		emit(name, width, imp, order, out)
	}
	emit("border-color", col, imp, order, out)
	for _, name := range []string{"border-top-color", "border-right-color", "border-bottom-color", "border-left-color"} {
		emit(name, col, imp, order, out)
	}
}

func expandSideBorder(side, val string, imp bool, order *int, out *[]Decl) {
	width, col := parseBorderShorthand(val)
	emit(side+"-width", width, imp, order, out)
	emit(side+"-color", col, imp, order, out)
}

func isBorderStyle(s string) bool {
	switch s {
	case "none", "hidden", "solid", "dashed", "dotted", "double", "groove", "ridge", "inset", "outset":
		return true
	}
	return false
}

func isBorderWidth(s string) bool {
	switch s {
	case "thin", "medium", "thick":
		return true
	}
	_, ok := parseLen(s)
	return ok
}

func boxSides(val string) []string {
	parts := tokenize(val)
	switch len(parts) {
	case 1:
		return []string{parts[0], parts[0], parts[0], parts[0]}
	case 2:
		return []string{parts[0], parts[1], parts[0], parts[1]}
	case 3:
		return []string{parts[0], parts[1], parts[2], parts[1]}
	case 4:
		return []string{parts[0], parts[1], parts[2], parts[3]}
	default:
		return nil
	}
}

func emit(prop, val string, imp bool, order *int, out *[]Decl) {
	*order++
	*out = append(*out, Decl{
		Prop:      prop,
		Value:     val,
		Important: imp,
		Order:     *order,
		parsed:    preparseDecl(prop, val),
	})
}

func tokenize(s string) []string {
	var out []string
	i := 0
	for i < len(s) {
		if isSpace(s[i]) {
			i++
			continue
		}
		if s[i] == '"' || s[i] == '\'' {
			q := s[i]
			j := i + 1
			for j < len(s) && s[j] != q {
				j++
			}
			if j < len(s) {
				j++
			}
			out = append(out, s[i:j])
			i = j
			continue
		}
		j := i
		depth := 0
		for j < len(s) {
			if s[j] == '(' {
				depth++
			} else if s[j] == ')' && depth > 0 {
				depth--
			} else if depth == 0 && isSpace(s[j]) {
				break
			}
			j++
		}
		out = append(out, s[i:j])
		i = j
	}
	return out
}

func splitSemi(s string) []string {
	var out []string
	start := 0
	depth := 0
	inStr := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inStr != 0 {
			if c == inStr {
				inStr = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			inStr = c
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ';':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	out = append(out, s[start:])
	return out
}

func ident(s string) (string, int) {
	i := 0
	for i < len(s) {
		c := s[i]
		if c == '-' || c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80 {
			i++
			continue
		}
		break
	}
	return s[:i], i
}

func isIdentStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

// Inline returns the declarations of a style attribute, expanded to longhands.
func Inline(style string) []Decl {
	n := 0
	return parseDecls(style, &n)
}

// SplitDecls splits a declaration list on top-level semicolons.
func SplitDecls(s string) []string { return splitSemi(s) }
