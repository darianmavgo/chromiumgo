package css

import "github.com/darianmavgo/chromiumgo/blink/dom"

// Match reports whether sel matches element n.
func Match(sel Selector, n *dom.Node) bool {
	if n == nil || n.Type != dom.TypeElement || len(sel.Parts) == 0 {
		return false
	}
	if !matchCompound(sel.Parts[len(sel.Parts)-1], n) {
		return false
	}
	cur := n
	for i := len(sel.Parts) - 2; i >= 0; i-- {
		comb := byte(' ')
		if i < len(sel.Combs) {
			comb = sel.Combs[i]
		}
		if comb == '>' {
			p := cur.Parent
			if !matchCompound(sel.Parts[i], p) {
				return false
			}
			cur = p
			continue
		}
		found := false
		for p := cur.Parent; p != nil; p = p.Parent {
			if matchCompound(sel.Parts[i], p) {
				cur = p
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func matchCompound(c Compound, n *dom.Node) bool {
	if n == nil || n.Type != dom.TypeElement {
		return false
	}
	if c.Tag != "" && c.Tag != "*" && c.Tag != n.Tag {
		return false
	}
	if c.ID != "" && n.Get("id") != c.ID {
		return false
	}
	if len(c.Classes) > 0 {
		have := map[string]struct{}{}
		for _, cl := range n.Classes() {
			have[cl] = struct{}{}
		}
		for _, cl := range c.Classes {
			if _, ok := have[cl]; !ok {
				return false
			}
		}
	}
	return true
}
