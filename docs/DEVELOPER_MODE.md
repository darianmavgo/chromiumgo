# ChromiumGo Developer Mode & DevTools

ChromiumGo includes both a **native macOS Developer Tools drawer** and a **live attachable CLI/IPC DevTools interface** so both developers and automation/AI tools can inspect the JavaScript console, network traffic, DOM/CSS layout, cookies, and storage in real time.

## Native macOS Developer Tools (`ChromiumGo.app`)

Open Developer Mode from the toolbar `</>` button (which displays a live red badge count whenever JS console or network errors occur) or via the **Developer** menu:

| Shortcut | Action |
|---|---|
| `⌥⌘I` | Toggle Developer Tools drawer |
| `⌥⌘J` | Open JavaScript Console and focus the REPL |
| `⌥⌘C` | Open Elements / DOM & CSS Selector Inspector |
| `⌥⌘E` | Open Network Request/Response Inspector |
| `⇧⌘D` | Copy Markdown Diagnostics Report to clipboard |

### Panels
- **Console**: Live color-coded `console.log`/`info`/`warn`/`error` + uncaught JS exceptions, level/text filters, copy-line buttons, and an interactive **JS REPL** (Up/Down command history, evaluates in the active tab's QuickJS runtime with circular-reference-safe value formatting, and triggers live DOM/CSS repaint).
- **Network**: Live log of document, `fetch()` / `XMLHttpRequest`, and script requests showing HTTP status, method, kind, URL, size, duration (`ms`), error string, and expandable request/response body previews.
- **Elements**: CSS selector query (`input`, `button`, `#identifierId`, etc.) returning matched elements with live layout bounding rectangles `(x, y, w×h)` and computed styles (`display`, `position`, `zIndex`, `color`, `fontSize`, `visibility`, `pointerEvents`), alongside a live pretty-printed DOM tree.
- **Diagnostics**: Build commit, DOM node count, layout box count, scripts run, JS errors, cookies, `localStorage`, engine warnings, and one-click **Copy Report**.

## Live Attachable CLI & Automation (`chromiumgo-uictl`)

Whenever `chromiumgo-engine` runs (including inside `ChromiumGo.app`), it exposes a private `0600` Unix domain socket at `<profile>/devtools.sock` (default `~/.chromiumgo/devtools.sock`; pass `--devtools-sock=none` to disable) speaking the same `uilink` JSON-RPC protocol:

```bash
# Inspect the live running ChromiumGo macOS app:
go run ./cmd/chromiumgo-uictl --attach --console --network
go run ./cmd/chromiumgo-uictl --attach --eval 'document.title'
go run ./cmd/chromiumgo-uictl --attach --dom 'input, button'
go run ./cmd/chromiumgo-uictl --attach --report
go run ./cmd/chromiumgo-uictl --attach --shot /tmp/live.png
go run ./cmd/chromiumgo-uictl --attach --repl

# Or launch a standalone headless engine for automated debugging:
go build -o bin/chromiumgo-engine ./cmd/chromiumgo-engine
go run ./cmd/chromiumgo-uictl --engine ./bin/chromiumgo-engine \
  --url https://accounts.google.com/ \
  --console --network --dom 'input, button' --report
```

## UILink DevTools RPC Methods

| Method | Params | Result |
|---|---|---|
| `devtools.get` | `{tab_id}` | `browser.DevToolsState` (console, network, cookies, `local_storage`, stats) |
| `devtools.eval` | `{tab_id, expr}` | `browser.DevToolsEvalResult` (`ok`, `value`, `error`, updated `console`) |
| `devtools.dom` | `{tab_id, selector, limit}` | `browser.DevToolsDOMResult` (matched elements with `rect` + `computed`, `tree`) |
| `devtools.clear` | `{tab_id, target}` | `{ok: true}` (`target`: `"console"`, `"network"`, or `"all"`) |
| `devtools.report` | `{tab_id}` | `{tab_id, markdown}` paste-ready Markdown diagnostics bundle |
