package content

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func (p *Page) ensureModuleLoader() {
	if p.esmLoaded != nil {
		return
	}
	p.esmLoaded = map[string]bool{}
	p.Runtime.SetModuleLoader(
		func(moduleName string) (string, error) {
			if p.skipExternalScripts {
				return "", nil
			}
			ctx := p.ctxOrBG()
			start := time.Now()
			b, err := readRef(ctx, p.Base, moduleName, p.fetcher)
			dur := time.Since(start)
			if err != nil {
				p.AddNetwork(NetworkEntry{
					Kind:       "script",
					Method:     "GET",
					URL:        moduleName,
					Status:     0,
					DurationMS: dur.Milliseconds(),
					Error:      err.Error(),
				})
				return "", err
			}
			p.AddNetwork(NetworkEntry{
				Kind:       "script",
				Method:     "GET",
				URL:        moduleName,
				Status:     200,
				DurationMS: dur.Milliseconds(),
				Bytes:      len(b),
			})
			p.ScriptsRun++
			return strings.ReplaceAll(string(b), "import.meta.url", strconv.Quote(moduleName)), nil
		},
		func(baseName, moduleName string) (string, error) {
			return p.resolveModuleSpec(baseName, moduleName), nil
		},
	)
}

func (p *Page) resolveModuleSpec(baseName, spec string) string {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return ""
	}
	su, err := url.Parse(spec)
	if err != nil {
		return spec
	}
	if su.IsAbs() {
		return su.String()
	}
	if baseName != "" && !strings.HasPrefix(baseName, "<") {
		if bu, err := url.Parse(baseName); err == nil && bu.Scheme != "" {
			return bu.ResolveReference(su).String()
		}
	}
	if p.esmBase != "" {
		if bu, err := url.Parse(p.esmBase); err == nil && bu.Scheme != "" {
			return bu.ResolveReference(su).String()
		}
	}
	if p.Base != nil {
		return p.Base.ResolveReference(su).String()
	}
	return spec
}

// executeESModule evaluates an ES2023 module natively in QuickJS with full
// support for static/dynamic import, export, live bindings, circular modules,
// top-level await, and import.meta.
func (p *Page) executeESModule(ctx context.Context, code, modURL string) error {
	if p == nil || p.Runtime == nil || strings.TrimSpace(code) == "" {
		return nil
	}
	p.ensureModuleLoader()
	if modURL != "" && strings.Contains(modURL, "://") {
		p.esmBase = modURL
	}
	p.ScriptsRun++
	if modURL != "" {
		code = strings.ReplaceAll(code, "import.meta.url", strconv.Quote(modURL))
	} else if p.URL != "" {
		code = strings.ReplaceAll(code, "import.meta.url", strconv.Quote(p.URL))
	}
	return p.Runtime.EvalModule(code, modURL)
}

func resolveModuleURL(baseURL, spec string) string {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return ""
	}
	su, err := url.Parse(spec)
	if err != nil {
		return spec
	}
	if su.IsAbs() {
		return su.String()
	}
	if baseURL != "" {
		if bu, err := url.Parse(baseURL); err == nil {
			return bu.ResolveReference(su).String()
		}
	}
	return spec
}
