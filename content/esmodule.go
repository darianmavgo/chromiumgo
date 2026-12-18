package content

import (
	"strings"

	"github.com/coregx/coregex"
)

var (
	reImportFrom     = coregex.MustCompile(`(?m)(^|[;}\n])\s*import\s+[^;'\n]+from\s+['"][^'"]+['"]\s*;?`)
	reImportSide     = coregex.MustCompile(`(?m)(^|[;}\n])\s*import\s+['"][^'"]+['"]\s*;?`)
	reExportDefNamed = coregex.MustCompile(`(?m)(^|[;}\n])\s*export\s+default\s+((?:async\s+)?function\s+\w+|class\s+\w+)`)
	reExportDef      = coregex.MustCompile(`(?m)(^|[;}\n])\s*export\s+default\s+`)
	reExportDecl     = coregex.MustCompile(`(?m)(^|[;}\n])\s*export\s+(async\s+function|function|class|const|let|var)\b`)
	reExportList     = coregex.MustCompile(`(?m)(^|[;}\n])\s*export\s*\{[^}]*\}(\s*from\s*['"][^'"]+['"])?\s*;?`)
	reExportStar     = coregex.MustCompile(`(?m)(^|[;}\n])\s*export\s*\*\s*(as\s+\w+\s*)?from\s*['"][^'"]+['"]\s*;?`)
	reImportMeta     = coregex.MustCompile(`\bimport\.meta\b`)
)

// transformESModule rewrites top-level ES module import/export syntax (both
// multi-line and minified single-line bundles) into an IIFE-scoped ES2023
// script that executes cleanly in QuickJS.
func transformESModule(code string) string {
	s := reImportFrom.ReplaceAllString(code, "$1")
	s = reImportSide.ReplaceAllString(s, "$1")
	s = reExportStar.ReplaceAllString(s, "$1")
	s = reExportList.ReplaceAllString(s, "$1")
	s = reExportDecl.ReplaceAllString(s, "$1 $2")
	s = reExportDefNamed.ReplaceAllString(s, "$1 $2")
	s = reExportDef.ReplaceAllString(s, "$1 var __default_export__ = ")
	s = reImportMeta.ReplaceAllString(s, `({url:(typeof location!=="undefined"?location.href:"")})`)
	if strings.TrimSpace(s) == "" {
		return ""
	}
	return "(function(){\n" + s + "\n})();"
}
