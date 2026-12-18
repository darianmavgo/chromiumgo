package content

import (
	"strings"

	"github.com/coregx/coregex"
)

var (
	reImportFrom     = coregex.MustCompile(`(?m)^\s*import\s+[^;'\n]+from\s+['"][^'"]+['"]\s*;?`)
	reImportSide     = coregex.MustCompile(`(?m)^\s*import\s+['"][^'"]+['"]\s*;?`)
	reExportDefNamed = coregex.MustCompile(`(?m)^\s*export\s+default\s+((?:async\s+)?function\s+\w+|class\s+\w+)`)
	reExportDef      = coregex.MustCompile(`(?m)^\s*export\s+default\s+`)
	reExportDecl     = coregex.MustCompile(`(?m)^\s*export\s+(async\s+function|function|class|const|let|var)\b`)
	reExportList     = coregex.MustCompile(`(?m)^\s*export\s*\{[^}]*\}(\s*from\s*['"][^'"]+['"])?\s*;?`)
	reExportStar     = coregex.MustCompile(`(?m)^\s*export\s*\*\s*(as\s+\w+\s*)?from\s*['"][^'"]+['"]\s*;?`)
)

// transformESModule rewrites top-level ES module import/export syntax into an
// IIFE-scoped ES2023 script that executes cleanly in QuickJS.
func transformESModule(code string) string {
	s := reImportFrom.ReplaceAllString(code, "/* import */")
	s = reImportSide.ReplaceAllString(s, "/* import */")
	s = reExportStar.ReplaceAllString(s, "/* export * */")
	s = reExportList.ReplaceAllString(s, "/* export {} */")
	s = reExportDecl.ReplaceAllString(s, "$1")
	s = reExportDefNamed.ReplaceAllString(s, "$1")
	s = reExportDef.ReplaceAllString(s, "var __default_export__ = ")
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return "(function(){\n" + s + "\n})();"
}
