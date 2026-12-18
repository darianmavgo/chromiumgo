package js_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/darianmavgo/chromiumgo/blink/dom"
	"github.com/darianmavgo/chromiumgo/v8/js"
)

type stubHost struct {
	changed int
	sx, sy  float64
}

func (s *stubHost) Rect(*dom.Node) (float64, float64, float64, float64, bool) {
	return 10, 20, 100, 40, true
}
func (s *stubHost) ComputedStyle(_ *dom.Node, prop string) string {
	if prop == "color" {
		return "rgb(1, 2, 3)"
	}
	return ""
}
func (s *stubHost) Viewport() (float64, float64, float64, float64) { return 800, 600, s.sx, s.sy }
func (s *stubHost) ScrollTo(x, y float64)                          { s.sx, s.sy = x, y }
func (s *stubHost) Changed()                                       { s.changed++ }

func newTestRuntime(t *testing.T, html string) (*js.Runtime, *dom.Node, *stubHost, *[]string) {
	t.Helper()
	doc, err := dom.ParseString(html)
	if err != nil {
		t.Fatal(err)
	}
	var logs []string
	rt, err := js.New(js.Options{
		Virtual: true,
		Console: func(level, msg string) { logs = append(logs, level+":"+msg) },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.Close() })
	h := &stubHost{}
	js.BindDOM(rt, doc, h)
	rt.Register("__host", func(a []any) (any, error) {
		if len(a) > 0 && a[0] == "url" {
			return "https://example.test/room?a=1#top", nil
		}
		return nil, nil
	})
	if err := rt.RunPrelude(); err != nil {
		t.Fatalf("RunPrelude: %v", err)
	}
	return rt, doc, h, &logs
}

func TestPreludeDOMAndEvents(t *testing.T) {
	rt, doc, h, logs := newTestRuntime(t, `<!doctype html><html><body><div id="app" class="a"><span class="x">hi</span></div></body></html>`)
	err := rt.Eval(`
		const app = document.getElementById("app");
		const p = document.createElement("p");
		p.textContent = "hello world";
		p.classList.add("item");
		app.appendChild(p);
		let order = [];
		app.addEventListener("click", () => order.push("capture"), true);
		p.addEventListener("click", () => order.push("target"));
		app.addEventListener("click", () => order.push("bubble"));
		p.dispatchEvent(new MouseEvent("click", { bubbles: true }));
		console.log("order=" + order.join(","));
		console.log("rect=" + p.getBoundingClientRect().width);
		console.log("color=" + getComputedStyle(p).color);
	`, "test.js")
	if err != nil {
		t.Fatalf("Eval: %v", err)
	}
	if h.changed == 0 {
		t.Fatal("expected Host.Changed to be called")
	}
	if got := doc.ByID("app").TextContent(); !strings.Contains(got, "hello world") {
		t.Fatalf("DOM not mutated: %q", got)
	}
	joined := strings.Join(*logs, "\n")
	for _, want := range []string{"log:order=capture,target,bubble", "log:rect=100", "log:color=rgb(1, 2, 3)"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in logs:\n%s", want, joined)
		}
	}
}

func TestPreludeBOMAndTimers(t *testing.T) {
	rt, _, _, logs := newTestRuntime(t, `<!doctype html><html><body></body></html>`)
	err := rt.Eval(`
		const u = new URL("/meet/abc-defg-hij?authuser=0", location.href);
		console.log("url=" + u.origin + u.pathname + "|" + u.searchParams.get("authuser"));
		const pol = trustedTypes.createPolicy("meet", { createHTML: s => s });
		console.log("tt=" + trustedTypes.isHTML(pol.createHTML("<b>ok</b>")));
		localStorage.setItem("k", "v1");
		console.log("ls=" + localStorage.getItem("k"));
		const pc = new RTCPeerConnection();
		pc.createOffer().then(o => console.log("sdp=" + o.type));
		setTimeout(() => console.log("timer=fired"), 50);
	`, "bom.js")
	if err != nil {
		t.Fatalf("Eval: %v", err)
	}
	if err := rt.Settle(context.Background(), 200*time.Millisecond, time.Second); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	joined := strings.Join(*logs, "\n")
	for _, want := range []string{
		"log:url=https://example.test/meet/abc-defg-hij|0",
		"log:tt=true",
		"log:ls=v1",
		"log:sdp=offer",
		"log:timer=fired",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in logs:\n%s", want, joined)
		}
	}
}

func TestWebAssemblyJSBridge(t *testing.T) {
	rt, _, _, logs := newTestRuntime(t, `<!doctype html><html><body></body></html>`)
	// Minimal valid wasm module exporting add(i32, i32) -> i32
	err := rt.Eval(`
		const bytes = new Uint8Array([
			0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00,
			0x01, 0x07, 0x01, 0x60, 0x02, 0x7f, 0x7f, 0x01, 0x7f,
			0x03, 0x02, 0x01, 0x00,
			0x07, 0x07, 0x01, 0x03, 0x61, 0x64, 0x64, 0x00, 0x00,
			0x0a, 0x09, 0x01, 0x07, 0x00, 0x20, 0x00, 0x20, 0x01, 0x6a, 0x0b
		]);
		console.log("valid=" + WebAssembly.validate(bytes));
		WebAssembly.instantiate(bytes).then(({ instance }) => {
			console.log("sum=" + instance.exports.add(19, 23));
		});
	`, "wasm.js")
	if err != nil {
		t.Fatalf("Eval: %v", err)
	}
	if err := rt.Settle(context.Background(), 50*time.Millisecond, time.Second); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	joined := strings.Join(*logs, "\n")
	if !strings.Contains(joined, "log:valid=true") || !strings.Contains(joined, "log:sum=42") {
		t.Fatalf("unexpected wasm logs:\n%s", joined)
	}
}

func TestGA5WebCryptoAndIframe(t *testing.T) {
	rt, _, _, logs := newTestRuntime(t, `<!doctype html><html><body></body></html>`)
	err := rt.Eval(`
		const enc = new TextEncoder();
		const dec = new TextDecoder();
		const rnd = new Uint8Array(16);
		crypto.getRandomValues(rnd);
		const nonZero = rnd.some(x => x !== 0);
		console.log("rnd=" + nonZero);

		// SHA-256("abc") == ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad
		crypto.subtle.digest("SHA-256", enc.encode("abc")).then(buf => {
			const hex = Array.from(new Uint8Array(buf), b => b.toString(16).padStart(2, "0")).join("");
			console.log("sha256=" + hex);
		});

		// HMAC-SHA256 sign + verify roundtrip
		crypto.subtle.importKey("raw", enc.encode("secret-key"), { name: "HMAC", hash: "SHA-256" }, false, ["sign", "verify"])
			.then(k => crypto.subtle.sign("HMAC", k, enc.encode("payload"))
				.then(sig => crypto.subtle.verify("HMAC", k, sig, enc.encode("payload"))))
			.then(ok => console.log("hmac=" + ok));

		// AES-GCM encrypt + decrypt roundtrip
		const iv = new Uint8Array(12);
		crypto.getRandomValues(iv);
		crypto.subtle.generateKey({ name: "AES-GCM", length: 256 }, true, ["encrypt", "decrypt"])
			.then(k => crypto.subtle.encrypt({ name: "AES-GCM", iv }, k, enc.encode("hello-google-auth"))
				.then(ct => crypto.subtle.decrypt({ name: "AES-GCM", iv }, k, ct)))
			.then(pt => console.log("aes=" + dec.decode(pt)));

		// Iframe contentDocument & contentWindow
		const f = document.createElement("iframe");
		f.setAttribute("srcdoc", "<div id='inner'>hi</div>");
		document.body.appendChild(f);
		console.log("iframeDoc=" + (f.contentDocument && f.contentDocument.getElementById("inner") ? f.contentDocument.getElementById("inner").textContent : "none"));
		f.contentWindow.addEventListener("message", e => console.log("iframeMsg=" + e.data));
		f.contentWindow.postMessage("ping-bg", "*");
	`, "crypto_iframe.js")
	if err != nil {
		t.Fatalf("Eval: %v", err)
	}
	if err := rt.Settle(context.Background(), 100*time.Millisecond, time.Second); err != nil {
		t.Fatalf("Settle: %v", err)
	}
	joined := strings.Join(*logs, "\n")
	for _, want := range []string{
		"log:rnd=true",
		"log:sha256=ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
		"log:hmac=true",
		"log:aes=hello-google-auth",
		"log:iframeDoc=hi",
		"log:iframeMsg=ping-bg",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in logs:\n%s", want, joined)
		}
	}
}

