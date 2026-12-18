// Package benchmarks implements a browser benchmark suite modeled on published
// industry benchmarks (Speedometer 3.1, JetStream 3.0, MotionMark 1.3, Dromaeo,
// and Chromium Blink perf_tests) and a feedback loop that tracks ChromiumGo's
// progress toward Google Chrome performance.
package benchmarks

// PublishedBenchmark documents a real, published browser benchmark used to
// compare Chrome, Safari, and Firefox.
type PublishedBenchmark struct {
	Name             string `json:"name"`
	URL              string `json:"url"`
	Maintainer       string `json:"maintainer"`
	Focus            string `json:"focus"`
	ChromePublished  string `json:"chrome_published"`
	ChromiumGoMapped string `json:"chromiumgo_mapped"`
}

// PublishedCatalog lists the published benchmarks this suite tracks against.
var PublishedCatalog = []PublishedBenchmark{
	{
		Name:             "Speedometer 3.1",
		URL:              "https://browserbench.org/Speedometer3.1/",
		Maintainer:       "BrowserBench (Apple / Google / Mozilla)",
		Focus:            "Web app responsiveness: DOM mutations, style recalc, layout, paint, JS frameworks",
		ChromePublished:  "61.0 (MacBook Pro M5, Jun 2026); 19.4 (Win x64) / 55.3 (macOS ARM) Browserating Dec 2026",
		ChromiumGoMapped: "speedometer_todomvc",
	},
	{
		Name:             "JetStream 3.0",
		URL:              "https://browserbench.org/JetStream/",
		Maintainer:       "BrowserBench (Apple / Google / Mozilla)",
		Focus:            "JavaScript & WebAssembly compute, parsing, RegExp, JSON, GC, classes",
		ChromePublished:  "469 (MacBook Pro M5, Jun 2026)",
		ChromiumGoMapped: "jetstream_compute, jetstream_regexp_json",
	},
	{
		Name:             "MotionMark 1.3",
		URL:              "https://browserbench.org/MotionMark1.3/",
		Maintainer:       "BrowserBench / WebKit Open Governance",
		Focus:            "Graphics pipeline & Canvas 2D / DOM rasterization throughput at 60 FPS",
		ChromePublished:  "~1800–3500+ (hardware-dependent, 900x600)",
		ChromiumGoMapped: "motionmark_canvas",
	},
	{
		Name:             "Dromaeo DOM Suite",
		URL:              "https://en.wikipedia.org/wiki/List_of_web_browser_performance_tests",
		Maintainer:       "Mozilla (classic DOM microbenchmark)",
		Focus:            "DOM querying (querySelectorAll, getElementsByClassName, getElementById) and traversal",
		ChromePublished:  "Sub-millisecond per 100 selector queries in Blink",
		ChromiumGoMapped: "dromaeo_dom_query",
	},
	{
		Name:             "Blink perf_tests & DebugBear HTML Parser Throughput",
		URL:              "https://www.debugbear.com/blog/html-parser-throughput",
		Maintainer:       "Chromium Blink / DebugBear",
		Focus:            "HTML tokenization & DOM tree building (MB/s), CSS cascade, block/inline layout",
		ChromePublished:  "~50–150 MB/s HTML parse throughput in Blink",
		ChromiumGoMapped: "blink_html_parse, blink_style_layout",
	},
}

// Case defines a single runnable HTML/CSS/JS benchmark workload that executes
// identically in both ChromiumGo and Google Chrome.
type Case struct {
	ID          string
	Name        string
	PublishedOf string
	Subsystem   string
	HTML        string
	// PaintAfter indicates ChromiumGo should also measure layout+paint after JS finishes.
	PaintAfter bool
}

// DefaultSuite returns the complete set of benchmark cases.
func DefaultSuite() []Case {
	return []Case{
		{
			ID:          "speedometer_todomvc",
			Name:        "Speedometer 3.1-style TodoMVC (DOM + Style + Layout)",
			PublishedOf: "Speedometer 3.1",
			Subsystem:   "JS + DOM + CSS + Layout",
			PaintAfter:  true,
			HTML: `<!doctype html><html><head><style>
body { font-family: sans-serif; background: #f5f5f5; color: #111; margin: 16px; }
.todo-app { width: 640px; margin: 0 auto; background: #fff; padding: 12px; border: 1px solid #ddd; }
.todo-list { margin: 0; padding: 0; }
.todo-item { display: block; padding: 6px 8px; border-bottom: 1px solid #eee; }
.todo-item.completed { color: #888; background: #fafafa; }
.todo-label { display: inline; font-size: 14px; }
</style></head><body>
<div class="todo-app"><h1>Todos</h1><div id="list" class="todo-list"></div><div id="count"></div></div>
<div id="bench-out"></div>
<script>
const list = document.getElementById("list");
const count = document.getElementById("count");
function runOnce() {
  list.innerHTML = "";
  const items = [];
  for (let i = 0; i < 100; i++) {
    const li = document.createElement("div");
    li.className = "todo-item";
    li.setAttribute("data-id", String(i));
    const lbl = document.createElement("span");
    lbl.className = "todo-label";
    lbl.textContent = "Todo item #" + i + " - ship faster browser";
    li.appendChild(lbl);
    list.appendChild(li);
    items.push(li);
  }
  count.textContent = items.length + " items left";
  for (let i = 0; i < items.length; i++) {
    items[i].classList.add("completed");
  }
  const rect = list.getBoundingClientRect();
  for (let i = items.length - 1; i >= 0; i--) {
    list.removeChild(items[i]);
  }
  count.textContent = "0 items left";
  return Math.round(rect.height);
}
runOnce(); // warmup
const t0 = performance.now();
let check = 0;
for (let r = 0; r < 5; r++) check += runOnce();
const ms = performance.now() - t0;
document.getElementById("bench-out").textContent = JSON.stringify({ ms, ops: 5, check });
</script></body></html>`,
		},
		{
			ID:          "jetstream_compute",
			Name:        "JetStream 3.0-style JS Compute (Classes, Map, Sort, Fib)",
			PublishedOf: "JetStream 3.0",
			Subsystem:   "JS Engine (QuickJS vs V8)",
			HTML: `<!doctype html><html><body><div id="bench-out"></div><script>
function runOnce() {
  let acc = 0;
  class Vec { constructor(x, y) { this.x = x; this.y = y; } add(o) { return new Vec(this.x + o.x, this.y + o.y); } }
  let v = new Vec(0, 0);
  for (let i = 0; i < 40000; i++) v = v.add(new Vec(i & 7, i & 3));
  acc += v.x + v.y;
  const m = new Map();
  for (let i = 0; i < 20000; i++) m.set("k" + (i % 2000), i);
  acc += m.size;
  const arr = Array.from({ length: 30000 }, (_, i) => (i * 7919) % 100003);
  arr.sort((a, b) => a - b);
  acc += arr[500];
  const fib = (n) => (n < 2 ? n : fib(n - 1) + fib(n - 2));
  acc += fib(22);
  return acc;
}
runOnce(); // warmup
const t0 = performance.now();
const check = runOnce();
const ms = performance.now() - t0;
document.getElementById("bench-out").textContent = JSON.stringify({ ms, ops: 1, check });
</script></body></html>`,
		},
		{
			ID:          "jetstream_regexp_json",
			Name:        "JetStream 3.0-style JSON & RegExp Workload",
			PublishedOf: "JetStream 3.0",
			Subsystem:   "JS Engine (JSON/RegExp)",
			HTML: `<!doctype html><html><body><div id="bench-out"></div><script>
function runOnce() {
  const rows = [];
  for (let i = 0; i < 4000; i++) {
    rows.push({ id: i, slug: "meeting-" + i + "-room", active: (i & 1) === 0, tags: ["rtc", "p" + (i % 10)] });
  }
  const encoded = JSON.stringify(rows);
  const decoded = JSON.parse(encoded);
  const re = /meeting-(\d+)-([a-z]+)/g;
  let matches = 0;
  for (let i = 0; i < decoded.length; i += 2) {
    re.lastIndex = 0;
    const m = re.exec(decoded[i].slug);
    if (m) matches += Number(m[1]);
  }
  return matches + decoded.length;
}
runOnce(); // warmup
const t0 = performance.now();
const check = runOnce();
const ms = performance.now() - t0;
document.getElementById("bench-out").textContent = JSON.stringify({ ms, ops: 1, check });
</script></body></html>`,
		},
		{
			ID:          "motionmark_canvas",
			Name:        "MotionMark 1.3-style Canvas 2D Rects (2000 draws)",
			PublishedOf: "MotionMark 1.3",
			Subsystem:   "Canvas 2D + Skia Raster",
			PaintAfter:  true,
			HTML: `<!doctype html><html><body><canvas id="c" width="600" height="400"></canvas><div id="bench-out"></div><script>
const canvas = document.getElementById("c");
const ctx = canvas.getContext("2d");
const palette = ["#e11d48", "#2563eb", "#16a34a", "#d97706", "#7c3aed", "#0891b2"];
function runOnce() {
  ctx.clearRect(0, 0, 600, 400);
  for (let i = 0; i < 2000; i++) {
    ctx.fillStyle = palette[i % palette.length];
    const x = (i * 37) % 560;
    const y = (i * 23) % 360;
    ctx.fillRect(x, y, 28, 18);
  }
  return 2000;
}
runOnce(); // warmup
const t0 = performance.now();
const check = runOnce();
const ms = performance.now() - t0;
document.getElementById("bench-out").textContent = JSON.stringify({ ms, ops: 2000, check });
</script></body></html>`,
		},
		{
			ID:          "dromaeo_dom_query",
			Name:        "Dromaeo-style DOM Query & Selector Matching",
			PublishedOf: "Dromaeo DOM Suite",
			Subsystem:   "blink/dom + blink/css Selector Match",
			HTML: `<!doctype html><html><body><div id="root"></div><div id="bench-out"></div><script>
const root = document.getElementById("root");
let h = "";
for (let i = 0; i < 400; i++) {
  h += '<section class="card p' + (i % 5) + '" data-idx="' + i + '"><h2 id="h' + i + '" class="title">Card ' + i + '</h2><p class="body">text ' + i + '</p></section>';
}
root.innerHTML = h;
function runOnce() {
  let sum = 0;
  for (let i = 0; i < 25; i++) {
    sum += root.querySelectorAll("section.card > p.body").length;
    sum += root.querySelectorAll(".p0 .title").length;
    sum += document.getElementById("h" + (i * 10)).textContent.length;
  }
  return sum;
}
runOnce(); // warmup
const t0 = performance.now();
const check = runOnce();
const ms = performance.now() - t0;
document.getElementById("bench-out").textContent = JSON.stringify({ ms, ops: 75, check });
</script></body></html>`,
		},
		{
			ID:          "blink_html_parse",
			Name:        "Blink perf_tests-style HTML Parse (2500 elements)",
			PublishedOf: "Blink perf_tests / DebugBear HTML Parse",
			Subsystem:   "blink/dom HTML Parser",
			HTML: `<!doctype html><html><body><div id="stage"></div><div id="bench-out"></div><script>
let chunk = "";
for (let i = 0; i < 500; i++) {
  chunk += '<article class="post" data-id="' + i + '"><header><h3>Title ' + i + '</h3></header><p>Paragraph content with <a href="/p/' + i + '">link ' + i + '</a> and <b>bold</b>.</p></article>';
}
const docHTML = "<!doctype html><html><body><main>" + chunk + "</main></body></html>";
const parser = new DOMParser();
function runOnce() {
  const d = parser.parseFromString(docHTML, "text/html");
  return d.getElementsByTagName("article").length;
}
runOnce(); // warmup
const t0 = performance.now();
let check = 0;
for (let r = 0; r < 5; r++) check += runOnce();
const ms = performance.now() - t0;
document.getElementById("bench-out").textContent = JSON.stringify({ ms, ops: 5, check, bytes: docHTML.length * 5 });
</script></body></html>`,
		},
		{
			ID:          "blink_style_layout",
			Name:        "Blink perf_tests-style CSS Cascade & Layout (600 boxes)",
			PublishedOf: "Blink perf_tests Layout",
			Subsystem:   "blink/css + blink/layout + blink/paint",
			PaintAfter:  true,
			HTML: `<!doctype html><html><head><style>
body { margin: 8px; font-size: 14px; color: #1f2937; }
.grid { width: 760px; }
.row { display: block; margin: 4px 0; padding: 6px; border: 1px solid #cbd5e1; background: #f8fafc; }
.row.even { background: #eff6ff; border-color: #93c5fd; }
.row .tag { display: inline; color: #1d4ed8; font-weight: bold; }
.row .desc { display: inline; color: #334155; }
.row.active { background: #dcfce7; }
</style></head><body><div id="grid" class="grid"></div><div id="bench-out"></div><script>
const grid = document.getElementById("grid");
let s = "";
for (let i = 0; i < 200; i++) {
  s += '<div class="row' + (i % 2 === 0 ? ' even' : '') + '"><span class="tag">[' + i + ']</span> <span class="desc">Layout box sample text for row ' + i + '</span></div>';
}
grid.innerHTML = s;
const rows = grid.querySelectorAll(".row");
function runOnce() {
  for (let i = 0; i < rows.length; i += 4) rows[i].classList.toggle("active");
  const r = grid.getBoundingClientRect();
  return Math.round(r.height);
}
runOnce(); // warmup
const t0 = performance.now();
let check = 0;
for (let i = 0; i < 5; i++) check += runOnce();
const ms = performance.now() - t0;
document.getElementById("bench-out").textContent = JSON.stringify({ ms, ops: 5, check });
</script></body></html>`,
		},
	}
}
