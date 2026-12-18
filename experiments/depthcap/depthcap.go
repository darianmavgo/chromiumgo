// Package depthcap implements an experiment that caps DOM nesting depth and
// per-element attribute count (default: 5 each) and audits what breaks on
// real-world websites.
package depthcap

import (
	"fmt"
	"sort"
	"strings"

	"github.com/darianmavgo/chromiumgo/blink/dom"
)

// Mode controls how nodes exceeding MaxDepth are handled.
type Mode string

const (
	ModePrune   Mode = "prune"   // drop subtrees deeper than MaxDepth
	ModeFlatten Mode = "flatten" // hoist children of over-deep elements up to MaxDepth
)

// Config controls the DOM cap transformation.
type Config struct {
	MaxDepth      int  // max nested node depth (default 5)
	MaxAttrs      int  // max attributes kept per element (default 5)
	Mode          Mode // ModePrune or ModeFlatten
	CountFromBody bool // if true, <body> is depth 0; otherwise document=0, html=1, body=2
}

// CapStats records what the transformation removed.
type CapStats struct {
	NodesDropped    int
	NodesFlattened  int
	AttrsDropped    int
	ElemsOverMaxAtt int
	DroppedAttrFreq map[string]int
}

// Apply clones doc while enforcing cfg.MaxDepth and cfg.MaxAttrs.
func Apply(doc *dom.Node, cfg Config) (*dom.Node, CapStats) {
	if cfg.MaxDepth <= 0 {
		cfg.MaxDepth = 5
	}
	if cfg.MaxAttrs <= 0 {
		cfg.MaxAttrs = 5
	}
	if cfg.Mode == "" {
		cfg.Mode = ModePrune
	}
	stats := CapStats{DroppedAttrFreq: map[string]int{}}
	out := &dom.Node{Type: dom.TypeDocument}

	var walk func(src, dstParent *dom.Node, depth int, inBody bool)
	walk = func(src, dstParent *dom.Node, depth int, inBody bool) {
		for _, c := range src.Children {
			childInBody := inBody
			childDepth := depth + 1
			if cfg.CountFromBody {
				if !inBody {
					// Don't penalize html/head/body wrapper depth before entering <body>.
					childDepth = 0
					if c.Type == dom.TypeElement && c.Tag == "body" {
						childInBody = true
					}
				}
			}

			if childDepth > cfg.MaxDepth {
				if cfg.Mode == ModeFlatten {
					if c.Type == dom.TypeElement {
						switch c.Tag {
						case "script", "style", "noscript", "template", "svg":
							stats.NodesDropped += countSubtree(c)
							continue
						}
						stats.NodesFlattened++
						walk(c, dstParent, depth, childInBody)
						continue
					}
					// Keep visible text nodes hoisted into the depth-capped parent.
					if c.Type == dom.TypeText {
						cp := &dom.Node{Type: dom.TypeText, Text: c.Text, Parent: dstParent, Owner: out}
						dstParent.Children = append(dstParent.Children, cp)
					} else {
						stats.NodesDropped++
					}
					continue
				}
				stats.NodesDropped += countSubtree(c)
				continue
			}

			switch c.Type {
			case dom.TypeElement:
				el := dom.NewElement(out, c.Tag)
				el.NS = c.NS
				el.Parent = dstParent
				names := c.AttrNames()
				if len(names) > cfg.MaxAttrs {
					stats.ElemsOverMaxAtt++
					for _, dropped := range names[cfg.MaxAttrs:] {
						stats.AttrsDropped++
						stats.DroppedAttrFreq[dropped]++
					}
					names = names[:cfg.MaxAttrs]
				}
				for _, k := range names {
					el.SetAttr(k, c.Get(k))
				}
				dstParent.Children = append(dstParent.Children, el)
				walk(c, el, childDepth, childInBody)
			case dom.TypeText:
				cp := &dom.Node{Type: dom.TypeText, Text: c.Text, Parent: dstParent, Owner: out}
				dstParent.Children = append(dstParent.Children, cp)
			case dom.TypeComment:
				cp := &dom.Node{Type: dom.TypeComment, Text: c.Text, Parent: dstParent, Owner: out}
				dstParent.Children = append(dstParent.Children, cp)
			case dom.TypeDoctype:
				cp := &dom.Node{Type: dom.TypeDoctype, Tag: c.Tag, Parent: dstParent, Owner: out}
				dstParent.Children = append(dstParent.Children, cp)
			}
		}
	}
	walk(doc, out, 0, false)
	return out, stats
}

// SiteAudit compares an original DOM against its capped version.
type SiteAudit struct {
	Site                  string   `json:"site"`
	URL                   string   `json:"url"`
	Mode                  string   `json:"mode"`
	HTMLBytes             int      `json:"html_bytes"`
	OrigNodes             int      `json:"orig_nodes"`
	CappedNodes           int      `json:"capped_nodes"`
	NodeSurvivalPct       float64  `json:"node_survival_pct"`
	OrigMaxDepth          int      `json:"orig_max_depth"`
	OrigMaxAttrs          int      `json:"orig_max_attrs"`
	ElemsOver5Attrs       int      `json:"elems_over_5_attrs"`
	AttrsDropped          int      `json:"attrs_dropped"`
	OrigVisibleWords      int      `json:"orig_visible_words"`
	CappedVisibleWords    int      `json:"capped_visible_words"`
	TextSurvivalPct       float64  `json:"text_survival_pct"`
	OrigLinks             int      `json:"orig_links"`
	CappedLinksWithHref   int      `json:"capped_links_with_href"`
	LinkSurvivalPct       float64  `json:"link_survival_pct"`
	LinksLostHrefToAttr5  int      `json:"links_lost_href_to_attr5"`
	OrigImages            int      `json:"orig_images"`
	CappedImagesWithSrc   int      `json:"capped_images_with_src"`
	ImagesLostSrcToAttr5  int      `json:"images_lost_src_to_attr5"`
	OrigInputs            int      `json:"orig_inputs"`
	CappedInputs          int      `json:"capped_inputs"`
	OrigScripts           int      `json:"orig_scripts"`
	CappedScriptsWithSrc  int      `json:"capped_scripts_with_src"`
	ScriptsLostSrcToAttr5 int      `json:"scripts_lost_src_to_attr5"`
	TopDroppedAttrs       []string `json:"top_dropped_attrs"`
	Verdict               string   `json:"verdict"`
	FailureReasons        []string `json:"failure_reasons"`
}

// Audit compares orig and capped and classifies breakage.
func Audit(site, urlStr string, htmlBytes int, orig, capped *dom.Node, cfg Config, stats CapStats) SiteAudit {
	om := inspect(orig)
	cm := inspect(capped)

	a := SiteAudit{
		Site:                  site,
		URL:                   urlStr,
		Mode:                  string(cfg.Mode),
		HTMLBytes:             htmlBytes,
		OrigNodes:             om.nodes,
		CappedNodes:           cm.nodes,
		NodeSurvivalPct:       pct(cm.nodes, om.nodes),
		OrigMaxDepth:          om.maxDepth,
		OrigMaxAttrs:          om.maxAttrs,
		ElemsOver5Attrs:       stats.ElemsOverMaxAtt,
		AttrsDropped:          stats.AttrsDropped,
		OrigVisibleWords:      om.visibleWords,
		CappedVisibleWords:    cm.visibleWords,
		TextSurvivalPct:       pct(cm.visibleWords, om.visibleWords),
		OrigLinks:             om.linksWithHref,
		CappedLinksWithHref:   cm.linksWithHref,
		LinkSurvivalPct:       pct(cm.linksWithHref, om.linksWithHref),
		LinksLostHrefToAttr5:  cm.linksMissingHref - om.linksMissingHref,
		OrigImages:            om.imgsWithSrc,
		CappedImagesWithSrc:   cm.imgsWithSrc,
		ImagesLostSrcToAttr5:  cm.imgsMissingSrc - om.imgsMissingSrc,
		OrigInputs:            om.inputs,
		CappedInputs:          cm.inputs,
		OrigScripts:           om.scriptsWithSrc,
		CappedScriptsWithSrc:  cm.scriptsWithSrc,
		ScriptsLostSrcToAttr5: cm.scriptsMissingSrc - om.scriptsMissingSrc,
		TopDroppedAttrs:       topKeys(stats.DroppedAttrFreq, 5),
	}
	if a.LinksLostHrefToAttr5 < 0 {
		a.LinksLostHrefToAttr5 = 0
	}
	if a.ImagesLostSrcToAttr5 < 0 {
		a.ImagesLostSrcToAttr5 = 0
	}
	if a.ScriptsLostSrcToAttr5 < 0 {
		a.ScriptsLostSrcToAttr5 = 0
	}

	// Classify breakage verdict.
	switch {
	case om.visibleWords > 0 && a.TextSurvivalPct < 5:
		a.Verdict = "BLANK"
	case (om.visibleWords > 0 && a.TextSurvivalPct < 40) || (om.linksWithHref > 5 && a.LinkSurvivalPct < 30):
		a.Verdict = "BROKEN"
	case (om.visibleWords > 0 && a.TextSurvivalPct < 90) || (om.linksWithHref > 5 && a.LinkSurvivalPct < 85) || a.ScriptsLostSrcToAttr5 > 0 || a.ImagesLostSrcToAttr5 > 0:
		a.Verdict = "DEGRADED"
	default:
		a.Verdict = "INTACT"
	}

	if om.maxDepth > cfg.MaxDepth {
		if cfg.Mode == ModePrune {
			a.FailureReasons = append(a.FailureReasons, fmt.Sprintf("max depth %d > %d pruned %.0f%% of DOM nodes", om.maxDepth, cfg.MaxDepth, 100-a.NodeSurvivalPct))
		} else {
			a.FailureReasons = append(a.FailureReasons, fmt.Sprintf("max depth %d > %d flattened %d wrapper elements", om.maxDepth, cfg.MaxDepth, stats.NodesFlattened))
		}
	}
	if a.LinksLostHrefToAttr5 > 0 {
		a.FailureReasons = append(a.FailureReasons, fmt.Sprintf("%d <a> links lost href past 5-attr cap", a.LinksLostHrefToAttr5))
	}
	if a.ImagesLostSrcToAttr5 > 0 {
		a.FailureReasons = append(a.FailureReasons, fmt.Sprintf("%d <img> lost src past 5-attr cap", a.ImagesLostSrcToAttr5))
	}
	if a.ScriptsLostSrcToAttr5 > 0 {
		a.FailureReasons = append(a.FailureReasons, fmt.Sprintf("%d <script> lost src past 5-attr cap", a.ScriptsLostSrcToAttr5))
	}
	if om.inputs > 0 && cm.inputs < om.inputs {
		a.FailureReasons = append(a.FailureReasons, fmt.Sprintf("%d/%d form controls dropped", om.inputs-cm.inputs, om.inputs))
	}
	if len(a.FailureReasons) == 0 {
		a.FailureReasons = []string{"survived cap cleanly"}
	}
	return a
}

type domMetrics struct {
	nodes             int
	maxDepth          int
	maxAttrs          int
	visibleWords      int
	linksWithHref     int
	linksMissingHref  int
	imgsWithSrc       int
	imgsMissingSrc    int
	inputs            int
	scriptsWithSrc    int
	scriptsMissingSrc int
}

func inspect(doc *dom.Node) domMetrics {
	var m domMetrics
	var walk func(n *dom.Node, depth int, hidden bool)
	walk = func(n *dom.Node, depth int, hidden bool) {
		if n == nil {
			return
		}
		m.nodes++
		if depth > m.maxDepth {
			m.maxDepth = depth
		}
		h := hidden
		if n.Type == dom.TypeElement {
			if len(n.Attr) > m.maxAttrs {
				m.maxAttrs = len(n.Attr)
			}
			switch n.Tag {
			case "head", "script", "style", "noscript", "template", "svg":
				h = true
			case "a":
				if n.Get("href") != "" {
					m.linksWithHref++
				} else {
					m.linksMissingHref++
				}
			case "img":
				if n.Get("src") != "" {
					m.imgsWithSrc++
				} else {
					m.imgsMissingSrc++
				}
			case "input", "button", "select", "textarea":
				m.inputs++
			}
			if n.Tag == "script" {
				if n.Get("src") != "" {
					m.scriptsWithSrc++
				} else if strings.TrimSpace(n.TextContent()) == "" {
					m.scriptsMissingSrc++
				}
			}
		} else if n.Type == dom.TypeText && !h {
			m.visibleWords += len(strings.Fields(n.Text))
		}
		for _, c := range n.Children {
			walk(c, depth+1, h)
		}
	}
	walk(doc, 0, false)
	return m
}

func countSubtree(n *dom.Node) int {
	if n == nil {
		return 0
	}
	c := 1
	for _, ch := range n.Children {
		c += countSubtree(ch)
	}
	return c
}

func pct(part, whole int) float64 {
	if whole <= 0 {
		return 100.0
	}
	return float64(part) * 100.0 / float64(whole)
}

func topKeys(freq map[string]int, limit int) []string {
	type kv struct {
		k string
		v int
	}
	var list []kv
	for k, v := range freq {
		list = append(list, kv{k, v})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].v != list[j].v {
			return list[i].v > list[j].v
		}
		return list[i].k < list[j].k
	})
	out := make([]string, 0, limit)
	for i := 0; i < len(list) && i < limit; i++ {
		out = append(out, fmt.Sprintf("%s(%d)", list[i].k, list[i].v))
	}
	return out
}
