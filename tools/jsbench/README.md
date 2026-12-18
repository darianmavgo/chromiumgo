# jsbench: which JS engine can run Google Meet

A separate module, so the engines it compares don't end up in chromiumgo's `go.mod`.

## Getting the input (not checked in: it is Google's code)

Signed out, `https://meet.google.com/landing` redirects to sign-in, but a meeting URL (any `xxx-xxxx-xxx` code) serves the real app: `boq-rtc.MeetingsDesktopUi_default`, built for ES2020.

```bash
mkdir meet && cd meet
UA='Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36'
curl -sSL -A "$UA" -o page.html https://meet.google.com/abc-defg-hij
src=$(grep -o '<script[^>]*src="[^"]*"' page.html | head -1 | sed 's/.*src="//;s/"$//;s/&amp;/\&/g')
curl -sSL -A "$UA" -o main.js "https://meet.google.com$src"
# then save each inline <script> body as inline0.js, inline1.js, ... in page order
```

`go run . ../meet [goja|modernc/quickjs|"qjs (wazero)"]`

## Results, 2026-12-17 (Linux arm64, this Mac under Asahi, 10 cores)

Input: main.js 1449 KB, plus 27 inline scripts (154 KB).

| Engine | Compile main.js | Run inline + main | CPU workload | ES level | Builds for GOOS=godeep |
|---|---|---|---|---|---|
| V8 (node 26, reference only) | 28 ms | n/a | 121 ms (217 ms `--jitless`) | all | n/a |
| **modernc.org/quickjs v0.28** (QuickJS transpiled to Go) | 252 ms | 347 ms | **508 ms** | ES2023 | no: needs `modernc.org/libc` and `modernc.org/memory` ported |
| github.com/fastschema/qjs v0.0.6 (QuickJS on wazero) | 345 ms (+473 ms one-time module JIT) | 380 ms | 790 ms | ES2023 (quickjs-ng) | compiles (wazero's JIT already runs on godeep) |
| github.com/dop251/goja | 287 ms | 660 ms | 2453 ms | ES2015+, partial | yes (godeep already uses it) |

- All three parse the whole bundle and run it into Meet's own `initialize()`. Each stops at the same place, `throw Error("Ea")`: the module loader looks for its script URL (`_F_jsUrl` or the `base-js` element), which the stub globals don't provide. So the engines aren't what stops it; the missing DOM is.
- The CPU workload is `cpu` in `main.go` (classes, Map, strings, JSON, regexp, sort, recursion). modernc QuickJS is 4.2× slower than V8 with JIT and 2.3× slower than V8 without it. goja is 20× slower than V8.
- The Meet page also lazy-loads WebAssembly audio modules (`loadAudioEncoder`, `loadNetEqWrapper`, `loadAudioAnalyzer`), so the wazero side (`v8/wasm`) is needed for the call itself, not only for canvas demos.

## Decision

The engine is **modernc.org/quickjs**: it's the fastest pure-Go option, covers ES2023 (BigInt, Proxy, modules, async generators) and is maintained by the author of modernc.org/sqlite. Developing on a host needs nothing more. Running it in godeep needs a `GOOS=godeep` port of `modernc.org/libc`. Its syscalls all go through `syscall_musl.go` and `libc_musl_linux_arm64.go`, about 70 `unix.Syscall*` sites, most of which can return ENOSYS for a JS engine. It also needs an allocator in `modernc.org/memory` that doesn't use mmap. The fallback, if that port stalls, is QuickJS on wazero: same engine semantics, about 1.5× slower.
