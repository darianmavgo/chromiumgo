package css

// UserAgent is the default sheet: block boxes for the common HTML elements,
// a handful of margins, link color, and monospace for code. It is intentionally
// smaller than a browser's html.css.
const UserAgent = `
html, body, div, p, h1, h2, h3, h4, h5, h6,
ul, ol, li, section, article, header, footer, nav, main,
blockquote, pre, figure, figcaption, hr { display: block; }
head, style, script, link, meta, title, template { display: none; }
[hidden] { display: none; }
span, a, em, strong, b, i, code, small, label { display: inline; }
img, canvas { display: inline-block; }
h1 { font-size: 2em; font-weight: 700; margin: 0.67em 0; }
h2 { font-size: 1.5em; font-weight: 700; margin: 0.75em 0; }
h3 { font-size: 1.17em; font-weight: 700; margin: 0.83em 0; }
h4, h5, h6 { font-weight: 700; margin: 1.12em 0; }
p { margin: 1em 0; }
ul, ol { margin: 1em 0; padding-left: 40px; }
blockquote { margin: 1em 40px; }
pre { font-family: monospace; white-space: pre; margin: 1em 0; }
code { font-family: monospace; }
b, strong { font-weight: 700; }
body { margin: 8px; }
a[href] { color: #0000ee; }
hr { border: 1px solid #808080; margin: 0.5em 0; }
`

// ScriptingSheet is added to the user-agent sheet when scripting is on:
// <noscript> is hidden, as in Chromium's html.css. With scripting off the
// document is parsed so that <noscript> holds live markup, which renders.
const ScriptingSheet = `noscript { display: none !important; }`

// UserAgentSheet is the user-agent sheet for a document with scripting on
// or off.
func UserAgentSheet(scripting bool) string {
	if scripting {
		return UserAgent + ScriptingSheet
	}
	return UserAgent
}

// ParseUserAgent parses UserAgent with a fresh declaration order.
func ParseUserAgent() (rules []Rule, nextOrder int) {
	return Parse(UserAgent, OriginUA, &nextOrder), nextOrder
}
