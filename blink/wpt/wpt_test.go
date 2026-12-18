// Package wpt runs Web Platform Tests (WPT)-style testharness.js suites
// against live content.Page instances over httptest and checks every subtest
// against recorded expectations in expectations.json (M10).
package wpt

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/darianmavgo/chromiumgo/content"
	"github.com/darianmavgo/chromiumgo/net/fetch"
)

const testHarnessJS = `
(function() {
  const results = [];
  globalThis.__wptResults = results;
  globalThis.assert_true = function(v, msg) { if (v !== true) throw new Error(msg || ("expected true, got " + v)); };
  globalThis.assert_false = function(v, msg) { if (v !== false) throw new Error(msg || ("expected false, got " + v)); };
  globalThis.assert_equals = function(a, b, msg) { if (!Object.is(a, b)) throw new Error(msg || ("expected " + JSON.stringify(b) + ", got " + JSON.stringify(a))); };
  globalThis.assert_not_equals = function(a, b, msg) { if (Object.is(a, b)) throw new Error(msg || ("expected not " + JSON.stringify(b))); };
  globalThis.assert_array_equals = function(a, b, msg) {
    if (!a || !b || a.length !== b.length) throw new Error(msg || ("array length mismatch: " + JSON.stringify(a) + " vs " + JSON.stringify(b)));
    for (let i = 0; i < a.length; i++) if (!Object.is(a[i], b[i])) throw new Error(msg || ("at " + i + ": " + a[i] + " vs " + b[i]));
  };
  globalThis.test = function(fn, name) {
    try {
      fn();
      results.push({ name, status: "PASS", message: "" });
    } catch (e) {
      results.push({ name, status: "FAIL", message: String(e && e.message || e) });
    }
  };
})();
`

var wptFiles = map[string]string{
	"dom-nodes.html": `<!doctype html><html><body><div id="stage"></div><script src="/resources/testharness.js"></script><script>
		const stage = document.getElementById("stage");
		test(() => {
			const el = document.createElement("div");
			el.id = "n1";
			el.textContent = "hello";
			stage.appendChild(el);
			assert_equals(document.getElementById("n1").textContent, "hello");
		}, "createElement and appendChild");
		test(() => {
			const a = document.createElement("span");
			const b = document.createElement("span");
			stage.appendChild(b);
			stage.insertBefore(a, b);
			assert_equals(a.nextSibling, b);
			stage.removeChild(a);
			assert_equals(a.parentNode, null);
		}, "insertBefore and removeChild");
		test(() => {
			const f = document.createDocumentFragment();
			f.appendChild(document.createElement("i"));
			f.appendChild(document.createElement("b"));
			const box = document.createElement("div");
			box.appendChild(f);
			assert_equals(box.children.length, 2);
			assert_equals(f.childNodes.length, 0);
		}, "DocumentFragment moves children");
		test(() => {
			const el = document.createElement("div");
			el.classList.add("a");
			assert_true(el.classList.contains("a"));
			assert_false(el.classList.toggle("a"));
			assert_true(el.classList.toggle("b"));
			el.classList.remove("b");
			assert_false(el.classList.contains("b"));
		}, "classList add/remove/toggle");
		test(() => {
			const el = document.createElement("div");
			el.innerHTML = '<p class="x">hi <b>there</b></p>';
			assert_equals(el.querySelector("p.x b").textContent, "there");
		}, "innerHTML parse and serialize");
	</script></body></html>`,

	"dom-events.html": `<!doctype html><html><body><div id="outer"><button id="inner">go</button></div><script src="/resources/testharness.js"></script><script>
		const outer = document.getElementById("outer");
		const inner = document.getElementById("inner");
		test(() => {
			const order = [];
			outer.addEventListener("ping", () => order.push("outer-cap"), true);
			inner.addEventListener("ping", () => order.push("inner"));
			outer.addEventListener("ping", () => order.push("outer-bub"));
			inner.dispatchEvent(new Event("ping", { bubbles: true }));
			assert_array_equals(order, ["outer-cap", "inner", "outer-bub"]);
		}, "capture then bubble order");
		test(() => {
			let bubbled = false;
			const a = document.createElement("div"), b = document.createElement("span");
			a.appendChild(b);
			a.addEventListener("halt", () => { bubbled = true; });
			b.addEventListener("halt", (e) => e.stopPropagation());
			b.dispatchEvent(new Event("halt", { bubbles: true }));
			assert_false(bubbled);
		}, "stopPropagation halts bubbling");
		test(() => {
			const e = new Event("act", { cancelable: true });
			inner.addEventListener("act", (ev) => ev.preventDefault());
			const ok = inner.dispatchEvent(e);
			assert_false(ok);
			assert_true(e.defaultPrevented);
		}, "preventDefault sets defaultPrevented");
		test(() => {
			let n = 0;
			inner.addEventListener("one", () => n++, { once: true });
			inner.dispatchEvent(new Event("one"));
			inner.dispatchEvent(new Event("one"));
			assert_equals(n, 1);
		}, "once listener fires only once");
	</script></body></html>`,

	"selectors.html": `<!doctype html><html><body>
		<div id="s1"><ul class="list"><li id="a" data-role="nav-primary">A</li><li id="b" data-role="item">B</li><li id="c" class="end">C</li></ul></div>
		<ul class="list"><li id="out">Out</li></ul>
		<script src="/resources/testharness.js"></script><script>
		test(() => {
			const s1 = document.getElementById("s1");
			const hits = s1.querySelectorAll(":scope .list > li");
			assert_equals(hits.length, 3);
		}, ":scope matches only scoped descendants");
		test(() => {
			const hits = document.querySelectorAll("#s1 li:is(#a, .end):not(#b)");
			assert_equals(hits.length, 2);
		}, ":is and :not combinators");
		test(() => {
			assert_equals(document.querySelector('[data-role^="nav"]').id, "a");
			assert_equals(document.querySelector('[data-role$="mary"]').id, "a");
			assert_equals(document.querySelector('[data-role*="prim"]').id, "a");
		}, "attribute substring operators");
		test(() => {
			assert_equals(document.querySelector("#a + li").id, "b");
			assert_equals(document.querySelectorAll("#a ~ li").length, 2);
		}, "adjacent and general sibling combinators");
	</script></body></html>`,

	"css-layout.html": `<!doctype html><html><head><style>
		:root { --box-w: 240px; }
		* { margin: 0; padding: 0; }
		#bb { box-sizing: border-box; width: var(--box-w); padding: 10px; border: 5px solid #000; height: 60px; }
		#row { display: flex; width: 300px; }
		.slide { flex: 0 0 100%; height: 40px; }
	</style></head><body>
		<div id="bb">box</div>
		<div id="row"><div id="sl1" class="slide">1</div><div id="sl2" class="slide">2</div></div>
		<script src="/resources/testharness.js"></script><script>
		test(() => {
			const r = document.getElementById("bb").getBoundingClientRect();
			assert_equals(Math.round(r.width), 240);
		}, "border-box width includes padding and border");
		test(() => {
			const r1 = document.getElementById("sl1").getBoundingClientRect();
			const r2 = document.getElementById("sl2").getBoundingClientRect();
			assert_equals(Math.round(r1.width), 300);
			assert_equals(Math.round(r2.width), 300);
		}, "flex-shrink 0 preserves full item width");
		test(() => {
			const r = document.getElementById("bb").getBoundingClientRect();
			assert_equals(Math.round(r.height), 60);
		}, "CSS custom properties var() cascade");
	</script></body></html>`,
}

type wptResult struct {
	Name    string `json:"name"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

func TestWPTConformance(t *testing.T) {
	expBytes, err := os.ReadFile("expectations.json")
	if err != nil {
		t.Fatalf("read expectations.json: %v", err)
	}
	var expected map[string]map[string]string
	if err := json.Unmarshal(expBytes, &expected); err != nil {
		t.Fatalf("parse expectations.json: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/resources/testharness.js" {
			w.Header().Set("Content-Type", "application/javascript")
			_, _ = w.Write([]byte(testHarnessJS))
			return
		}
		name := r.URL.Path[1:]
		if body, ok := wptFiles[name]; ok {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(body))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	for file, expMap := range expected {
		t.Run(file, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			p, err := content.LoadWithOptions(ctx, srv.URL+"/"+file, content.Options{
				Fetcher: fetch.New(),
			})
			if err != nil {
				t.Fatalf("load %s: %v", file, err)
			}
			defer p.Close()

			raw, err := p.Runtime.EvalValue(`JSON.stringify(globalThis.__wptResults || [])`, "wpt-collect.js")
			if err != nil {
				t.Fatalf("collect results: %v", err)
			}
			var jsonStr string
			if err := json.Unmarshal([]byte(raw), &jsonStr); err != nil {
				jsonStr = raw
			}
			var got []wptResult
			if err := json.Unmarshal([]byte(jsonStr), &got); err != nil {
				t.Fatalf("unmarshal results %q: %v", jsonStr, err)
			}
			seen := map[string]string{}
			for _, r := range got {
				seen[r.Name] = r.Status
				want, ok := expMap[r.Name]
				if !ok {
					t.Errorf("unexpected subtest %q (%s)", r.Name, r.Status)
					continue
				}
				if r.Status != want {
					t.Errorf("subtest %q: got %s (msg=%q), want %s", r.Name, r.Status, r.Message, want)
				}
			}
			for name := range expMap {
				if _, ok := seen[name]; !ok {
					t.Errorf("missing expected subtest %q", name)
				}
			}
		})
	}
}
