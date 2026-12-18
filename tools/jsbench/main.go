// jsbench: compare pure-Go JS engines on Google Meet's real bundle.
// usage: jsbench DIR   (DIR holds main.js and inline*.js)
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/fastschema/qjs"
	mq "modernc.org/quickjs"
)

// prelude: permissive stubs for browser globals so the bundle runs as far as
// it can without a DOM. Counts how many stub accesses happen.
const prelude = `
globalThis.__stubHits = 0;
(function(){
  const handler = {
    get(t, p) {
      if (p === Symbol.toPrimitive) return () => '';
      if (p === 'then') return undefined;
      if (p in t) return t[p];
      globalThis.__stubHits++;
      const s = stub(); t[p] = s; return s;
    },
    apply() { globalThis.__stubHits++; return stub(); },
    construct() { globalThis.__stubHits++; return stub(); },
  };
  function stub() { return new Proxy(function(){}, handler); }
  for (const n of ['document','navigator','location','performance','localStorage',
    'sessionStorage','XMLHttpRequest','MutationObserver','IntersectionObserver',
    'ResizeObserver','HTMLElement','Element','Node','Event','CustomEvent',
    'addEventListener','removeEventListener','requestAnimationFrame','fetch',
    'Image','screen','history','crypto','indexedDB','Worker','MessageChannel',
    'getComputedStyle','matchMedia','CSS','WebSocket','RTCPeerConnection',
    'AudioContext','MediaStream','HTMLCanvasElement','DOMParser','Blob','URL',
    'TextEncoder','TextDecoder','AbortController','Headers','Request','Response',
    'FormData','URLSearchParams','trustedTypes','chrome','console'])
    if (!(n in globalThis)) globalThis[n] = stub();
  globalThis.window = globalThis; globalThis.self = globalThis;
  globalThis.top = globalThis; globalThis.parent = globalThis;
  globalThis.setTimeout = (f) => 0; globalThis.clearTimeout = () => {};
  globalThis.setInterval = (f) => 0; globalThis.clearInterval = () => {};
})();
`

// cpu: a fixed workload of the kinds Closure apps do (objects, closures,
// strings, arrays, JSON, regexp, classes).
const cpu = `
(function(){
  let acc = 0;
  class P { constructor(x,y){this.x=x;this.y=y} add(o){return new P(this.x+o.x,this.y+o.y)} }
  let p = new P(0,0);
  for (let i = 0; i < 300000; i++) p = p.add(new P(i&7, i&3));
  acc += p.x + p.y;
  const m = new Map();
  for (let i = 0; i < 100000; i++) m.set('k'+(i%5000), i);
  acc += m.size;
  let s = [];
  for (let i = 0; i < 50000; i++) s.push(String(i).padStart(6,'0'));
  const j = JSON.stringify(s.map((v,i)=>({v, i, ok: i%2===0})));
  acc += JSON.parse(j).length;
  const re = /(\d+)-(\w+)/g; let str = '';
  for (let i = 0; i < 20000; i++) str += i + '-ab ';
  acc += [...str.matchAll(re)].length;
  const arr = Array.from({length: 200000}, (_, i) => (i*7919)%100003);
  arr.sort((a,b)=>a-b);
  acc += arr[1000];
  const fib = n => n < 2 ? n : fib(n-1) + fib(n-2);
  acc += fib(25);
  return acc;
})()
`

type engine struct {
	name    string
	compile func(name, src string) error
	run     func(srcs []string, names []string) (string, error) // runs in order, returns summary
	cpu     func() (string, error)
}

func gojaEngine() engine {
	return engine{
		name: "goja",
		compile: func(name, src string) error {
			_, err := goja.Compile(name, src, false)
			return err
		},
		run: func(srcs, names []string) (string, error) {
			vm := goja.New()
			for i, s := range srcs {
				if _, err := vm.RunScript(names[i], s); err != nil {
					return "", fmt.Errorf("%s: %v", names[i], trim(err.Error()))
				}
			}
			return fmt.Sprint("stubHits=", vm.Get("__stubHits")), nil
		},
		cpu: func() (string, error) {
			v, err := goja.New().RunString(cpu)
			if err != nil {
				return "", err
			}
			return v.String(), nil
		},
	}
}

func modernc() engine {
	return engine{
		name: "modernc/quickjs",
		compile: func(name, src string) error {
			vm, err := mq.NewVM()
			if err != nil {
				return err
			}
			defer vm.Close()
			_, err = vm.Compile(src, mq.EvalGlobal)
			return err
		},
		run: func(srcs, names []string) (string, error) {
			vm, err := mq.NewVM()
			if err != nil {
				return "", err
			}
			defer vm.Close()
			for i, s := range srcs {
				if _, err := vm.Eval(s, mq.EvalGlobal); err != nil {
					return "", fmt.Errorf("%s: %v", names[i], trim(err.Error()))
				}
			}
			v, err := vm.Eval("__stubHits", mq.EvalGlobal)
			return fmt.Sprint("stubHits=", v), err
		},
		cpu: func() (string, error) {
			vm, err := mq.NewVM()
			if err != nil {
				return "", err
			}
			defer vm.Close()
			v, err := vm.Eval(cpu, mq.EvalGlobal)
			return fmt.Sprint(v), err
		},
	}
}

func qjsWazero() engine {
	return engine{
		name: "qjs (wazero)",
		compile: func(name, src string) error {
			rt, err := qjs.New()
			if err != nil {
				return err
			}
			defer rt.Close()
			_, err = rt.Compile(name, qjs.Code(src))
			return err
		},
		run: func(srcs, names []string) (string, error) {
			rt, err := qjs.New()
			if err != nil {
				return "", err
			}
			defer rt.Close()
			for i, s := range srcs {
				v, err := rt.Eval(names[i], qjs.Code(s))
				if err != nil {
					return "", fmt.Errorf("%s: %v", names[i], trim(err.Error()))
				}
				v.Free()
			}
			v, err := rt.Eval("hits.js", qjs.Code("String(__stubHits)"))
			if err != nil {
				return "", err
			}
			defer v.Free()
			return "stubHits=" + v.String(), nil
		},
		cpu: func() (string, error) {
			rt, err := qjs.New()
			if err != nil {
				return "", err
			}
			defer rt.Close()
			v, err := rt.Eval("cpu.js", qjs.Code(cpu))
			if err != nil {
				return "", err
			}
			defer v.Free()
			return v.String(), nil
		},
	}
}

func trim(s string) string {
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return strings.ReplaceAll(s, "\n", " | ")
}

func main() {
	dir := os.Args[1]
	inl, _ := filepath.Glob(filepath.Join(dir, "inline*.js"))
	sort.Slice(inl, func(a, b int) bool { return num(inl[a]) < num(inl[b]) })
	files := append(inl, filepath.Join(dir, "main.js"))
	var srcs, names []string
	srcs = append(srcs, prelude)
	names = append(names, "prelude.js")
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			panic(err)
		}
		// inline data blocks (ds:*) and JSON-ish ones are still JS (AF_initDataCallback calls).
		srcs = append(srcs, string(b))
		names = append(names, filepath.Base(f))
	}
	main, _ := os.ReadFile(filepath.Join(dir, "main.js"))
	which := map[string]bool{}
	for _, a := range os.Args[2:] {
		which[a] = true
	}
	for _, e := range []engine{gojaEngine(), modernc(), qjsWazero()} {
		if len(which) > 0 && !which[e.name] {
			continue
		}
		fmt.Printf("== %s\n", e.name)
		t := time.Now()
		err := e.compile("main.js", string(main))
		fmt.Printf("  compile main.js (%d KB): %v err=%v\n", len(main)/1024, time.Since(t).Round(time.Millisecond), err)
		t = time.Now()
		sum, err := e.run(srcs, names)
		fmt.Printf("  run inline+main: %v %s err=%v\n", time.Since(t).Round(time.Millisecond), sum, err)
		t = time.Now()
		r, err := e.cpu()
		fmt.Printf("  cpu workload: %v result=%s err=%v\n", time.Since(t).Round(time.Millisecond), r, err)
	}
}

func num(p string) int {
	var n int
	fmt.Sscanf(strings.TrimSuffix(strings.TrimPrefix(filepath.Base(p), "inline"), ".js"), "%d", &n)
	return n
}
