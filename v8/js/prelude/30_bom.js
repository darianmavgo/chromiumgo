// BOM: Window event target, URL/URLSearchParams, location, history, navigator,
// screen, Storage, fetch/Headers/Request/Response/XHR, Blob/FormData, CSS,
// getComputedStyle, matchMedia, Observers, crypto, trustedTypes, Canvas2D,
// and WebRTC/Media/WebSocket foundations for Google Meet.
"use strict";
(function () {
  const g = globalThis;
  const define = g.__define;
  const host = (...a) => (typeof __host === "function" ? __host(...a) : null);

  // ---- Window as EventTarget ----------------------------------------------
  for (const m of ["addEventListener", "removeEventListener", "dispatchEvent"]) {
    define(g, m, EventTarget.prototype[m]);
  }
  g.__defineHandlers(g, g.__handlerNames.concat([
    "onhashchange", "onpopstate", "onunload", "onbeforeunload", "onmessage",
    "onmessageerror", "onstorage", "onpageshow", "onpagehide", "ononline",
    "onoffline", "onunhandledrejection", "onrejectionhandled", "onlanguagechange",
  ]));
  define(g, "Window", function Window() {});
  define(g, "isSecureContext", true);
  define(g, "crossOriginIsolated", false);

  // ---- URLSearchParams & URL ----------------------------------------------
  class URLSearchParams {
    constructor(init = "") {
      this._list = [];
      if (init instanceof URLSearchParams) {
        for (const [k, v] of init._list) this._list.push([k, v]);
      } else if (Array.isArray(init)) {
        for (const pair of init) this._list.push([String(pair[0]), String(pair[1])]);
      } else if (init && typeof init === "object") {
        for (const [k, v] of Object.entries(init)) this._list.push([String(k), String(v)]);
      } else if (typeof init === "string" && init !== "") {
        const s = init[0] === "?" ? init.slice(1) : init;
        for (const part of s.split("&")) {
          if (!part) continue;
          const eq = part.indexOf("=");
          const k = eq < 0 ? part : part.slice(0, eq);
          const v = eq < 0 ? "" : part.slice(eq + 1);
          this._list.push([dec(k), dec(v)]);
        }
      }
      this._onChange = null;
    }
    _notify() { if (this._onChange) this._onChange(); }
    append(k, v) { this._list.push([String(k), String(v)]); this._notify(); }
    delete(k, v) {
      k = String(k);
      this._list = this._list.filter(([ek, ev]) => ek !== k || (v !== undefined && ev !== String(v)));
      this._notify();
    }
    get(k) { k = String(k); const f = this._list.find(([ek]) => ek === k); return f ? f[1] : null; }
    getAll(k) { k = String(k); return this._list.filter(([ek]) => ek === k).map(([, ev]) => ev); }
    has(k, v) { k = String(k); return this._list.some(([ek, ev]) => ek === k && (v === undefined || ev === String(v))); }
    set(k, v) {
      k = String(k); v = String(v);
      let set = false;
      const out = [];
      for (const pair of this._list) {
        if (pair[0] === k) {
          if (!set) { out.push([k, v]); set = true; }
        } else out.push(pair);
      }
      if (!set) out.push([k, v]);
      this._list = out;
      this._notify();
    }
    sort() { this._list.sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0)); this._notify(); }
    get size() { return this._list.length; }
    toString() { return this._list.map(([k, v]) => enc(k) + "=" + enc(v)).join("&"); }
    forEach(fn, thisArg) { for (const [k, v] of this._list) fn.call(thisArg, v, k, this); }
    *entries() { for (const pair of this._list) yield [pair[0], pair[1]]; }
    *keys() { for (const [k] of this._list) yield k; }
    *values() { for (const [, v] of this._list) yield v; }
    [Symbol.iterator]() { return this.entries(); }
  }
  const dec = (s) => { try { return decodeURIComponent(s.replace(/\+/g, " ")); } catch (_) { return s; } };
  const enc = (s) => encodeURIComponent(s).replace(/%20/g, "+");

  function parseURL(raw, base) {
    let s = String(raw).trim();
    if (base !== undefined) {
      const b = base instanceof URL ? base : parseURL(String(base));
      if (!/^[a-zA-Z][a-zA-Z0-9+.-]*:/.test(s)) {
        if (s.startsWith("//")) s = b.protocol + s;
        else if (s.startsWith("/")) s = b.origin + s;
        else if (s.startsWith("?")) s = b.origin + b.pathname + s;
        else if (s.startsWith("#")) s = b.origin + b.pathname + b.search + s;
        else {
          const dir = b.pathname.replace(/[^/]*$/, "");
          s = b.origin + resolveDots(dir + s);
        }
      }
    }
    const m = /^([a-zA-Z][a-zA-Z0-9+.-]*:)(?:\/\/([^/?#]*))?([^?#]*)(\?[^#]*)?(#.*)?$/.exec(s);
    if (!m) throw new TypeError("Invalid URL: " + raw);
    const protocol = m[1].toLowerCase();
    const auth = m[2] || "";
    let username = "", password = "", hostport = auth;
    const at = auth.lastIndexOf("@");
    if (at >= 0) {
      const up = auth.slice(0, at);
      hostport = auth.slice(at + 1);
      const col = up.indexOf(":");
      if (col >= 0) { username = up.slice(0, col); password = up.slice(col + 1); }
      else username = up;
    }
    let hostname = hostport, port = "";
    const col = hostport.lastIndexOf(":");
    if (col >= 0 && !hostport.includes("]")) {
      hostname = hostport.slice(0, col);
      port = hostport.slice(col + 1);
    }
    const defPort = (protocol === "http:" && port === "80") || (protocol === "https:" && port === "443");
    if (defPort) port = "";
    const host = port ? hostname + ":" + port : hostname;
    const pathname = m[3] || (auth ? "/" : "");
    const search = m[4] || "";
    const hash = m[5] || "";
    const origin = (protocol === "http:" || protocol === "https:") ? protocol + "//" + host : "null";
    return { protocol, username, password, hostname, port, host, pathname, search, hash, origin };
  }
  function resolveDots(p) {
    const out = [];
    for (const seg of p.split("/")) {
      if (seg === "..") out.pop();
      else if (seg !== ".") out.push(seg);
    }
    return (p.startsWith("/") ? "/" : "") + out.filter((s, i) => !(i === 0 && s === "")).join("/");
  }

  class URL {
    constructor(url, base) {
      const p = parseURL(url, base);
      Object.assign(this, p);
      this._params = new URLSearchParams(this.search);
      this._params._onChange = () => {
        const s = this._params.toString();
        this.search = s ? "?" + s : "";
      };
    }
    get searchParams() { return this._params; }
    get href() {
      const auth = this.username ? this.username + (this.password ? ":" + this.password : "") + "@" : "";
      const slash = (this.protocol === "http:" || this.protocol === "https:" || this.protocol === "file:" || this.protocol === "ws:" || this.protocol === "wss:") ? "//" : "";
      return this.protocol + slash + auth + this.host + this.pathname + this.search + this.hash;
    }
    set href(v) { Object.assign(this, parseURL(v)); }
    toString() { return this.href; }
    toJSON() { return this.href; }
    static canParse(u, b) { try { new URL(u, b); return true; } catch (_) { return false; } }
    static createObjectURL(obj) { const id = "blob:" + (g.location ? g.location.origin : "null") + "/" + crypto.randomUUID(); objectURLs.set(id, obj); return id; }
    static revokeObjectURL(u) { objectURLs.delete(String(u)); }
  }
  const objectURLs = new Map();
  define(g, "URLSearchParams", URLSearchParams);
  define(g, "URL", URL);

  // ---- location & history -------------------------------------------------
  function makeLocation(initial) {
    let cur = parseURL(initial || "about:blank");
    const sync = () => {
      const u = host("url");
      if (u && u !== cur._raw) { try { cur = parseURL(u); cur._raw = u; } catch (_) {} }
    };
    return {
      get href() { sync(); return new URL(cur.protocol + (cur.host ? "//" + cur.host : "") + cur.pathname + cur.search + cur.hash).href; },
      set href(v) { const next = new URL(String(v), this.href); cur = parseURL(next.href); cur._raw = next.href; host("navigate", next.href); },
      get origin() { sync(); return cur.origin; },
      get protocol() { sync(); return cur.protocol; },
      get host() { sync(); return cur.host; },
      get hostname() { sync(); return cur.hostname; },
      get port() { sync(); return cur.port; },
      get pathname() { sync(); return cur.pathname; },
      get search() { sync(); return cur.search; },
      get hash() { sync(); return cur.hash; },
      set hash(v) { cur.hash = v ? (v[0] === "#" ? v : "#" + v) : ""; },
      assign(v) { this.href = v; },
      replace(v) { this.href = v; },
      reload() { host("reload"); },
      toString() { return this.href; },
      ancestorOrigins: [],
    };
  }
  define(g, "location", makeLocation(host("url") || "about:blank"));
  define(g, "origin", g.location.origin);

  const histStack = [{ state: null, url: g.location.href }];
  let histIdx = 0;
  define(g, "history", {
    get length() { return histStack.length; },
    get state() { return histStack[histIdx].state; },
    scrollRestoration: "auto",
    pushState(state, _title, url) {
      const next = url != null ? new URL(String(url), g.location.href).href : g.location.href;
      histStack.splice(histIdx + 1);
      histStack.push({ state, url: next });
      histIdx = histStack.length - 1;
      host("pushState", next);
    },
    replaceState(state, _title, url) {
      const next = url != null ? new URL(String(url), g.location.href).href : g.location.href;
      histStack[histIdx] = { state, url: next };
      host("replaceState", next);
    },
    back() { this.go(-1); },
    forward() { this.go(1); },
    go(delta = 0) {
      const ni = histIdx + Number(delta);
      if (ni >= 0 && ni < histStack.length) {
        histIdx = ni;
        g.dispatchEvent(new PopStateEvent("popstate", { state: histStack[histIdx].state }));
      }
    },
  });

  // ---- viewport, screen, scroll -------------------------------------------
  const vp = () => (typeof __dom === "function" ? __dom("viewport") : [1280, 720, 0, 0]) || [1280, 720, 0, 0];
  Object.defineProperties(g, {
    innerWidth: { get: () => vp()[0], configurable: true },
    innerHeight: { get: () => vp()[1], configurable: true },
    outerWidth: { get: () => vp()[0], configurable: true },
    outerHeight: { get: () => vp()[1], configurable: true },
    scrollX: { get: () => vp()[2], configurable: true },
    scrollY: { get: () => vp()[3], configurable: true },
    pageXOffset: { get: () => vp()[2], configurable: true },
    pageYOffset: { get: () => vp()[3], configurable: true },
    devicePixelRatio: { get: () => 1, configurable: true },
    screenX: { get: () => 0, configurable: true },
    screenY: { get: () => 0, configurable: true },
  });
  define(g, "scrollTo", (x, y) => {
    if (x && typeof x === "object") { y = x.top || 0; x = x.left || 0; }
    if (typeof __dom === "function") __dom("scrollTo", Number(x) || 0, Number(y) || 0);
  });
  define(g, "scroll", g.scrollTo);
  define(g, "scrollBy", (x, y) => {
    if (x && typeof x === "object") { y = x.top || 0; x = x.left || 0; }
    const [, , sx, sy] = vp();
    g.scrollTo(sx + (Number(x) || 0), sy + (Number(y) || 0));
  });
  define(g, "screen", {
    get width() { return vp()[0]; },
    get height() { return vp()[1]; },
    get availWidth() { return vp()[0]; },
    get availHeight() { return vp()[1]; },
    colorDepth: 24, pixelDepth: 24,
    orientation: { type: "landscape-primary", angle: 0, addEventListener() {}, removeEventListener() {} },
  });

  // ---- crypto (backed by Go crypto/rand + crypto/* via __crypto) ----------
  const cryptoHost = (...a) => (typeof __crypto === "function" ? __crypto(...a) : null);
  function bufToBytes(src) {
    if (src instanceof Uint8Array) return src;
    if (ArrayBuffer.isView(src)) return new Uint8Array(src.buffer, src.byteOffset, src.byteLength);
    if (src instanceof ArrayBuffer) return new Uint8Array(src);
    return new Uint8Array(0);
  }
  function bytesToB64(src) {
    const u8 = bufToBytes(src);
    let bin = "";
    for (let i = 0; i < u8.length; i++) bin += String.fromCharCode(u8[i]);
    return btoa(bin);
  }
  function b64ToBytes(b64) {
    const bin = atob(String(b64 || ""));
    const out = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
    return out;
  }
  function algName(alg) { return typeof alg === "string" ? alg : (alg && alg.name ? String(alg.name) : ""); }
  function hashName(alg) {
    if (typeof alg === "string") return alg;
    if (alg && alg.hash) return algName(alg.hash);
    return "SHA-256";
  }

  define(g, "crypto", {
    getRandomValues(arr) {
      if (!arr || !ArrayBuffer.isView(arr)) throw new TypeError("Expected TypedArray");
      const view = new Uint8Array(arr.buffer, arr.byteOffset, arr.byteLength);
      const b64 = cryptoHost("random", view.length);
      if (typeof b64 === "string") {
        const rnd = b64ToBytes(b64);
        view.set(rnd.subarray(0, view.length));
      } else {
        for (let i = 0; i < view.length; i++) view[i] = Math.floor(Math.random() * 256);
      }
      return arr;
    },
    randomUUID() {
      const b = new Uint8Array(16);
      this.getRandomValues(b);
      b[6] = (b[6] & 0x0f) | 0x40;
      b[8] = (b[8] & 0x3f) | 0x80;
      const h = Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("");
      return h.slice(0, 8) + "-" + h.slice(8, 12) + "-" + h.slice(12, 16) + "-" + h.slice(16, 20) + "-" + h.slice(20);
    },
    subtle: {
      digest(alg, data) {
        try {
          const b64 = cryptoHost("digest", algName(alg), bytesToB64(bufToBytes(data)));
          return Promise.resolve(b64ToBytes(b64).buffer);
        } catch (e) { return Promise.reject(e); }
      },
      generateKey(alg, extractable, usages) {
        try {
          const name = algName(alg).toUpperCase();
          const bits = (alg && alg.length) || (name === "HMAC" ? 256 : 256);
          const raw = new Uint8Array(Math.max(16, Math.floor(bits / 8)));
          g.crypto.getRandomValues(raw);
          return Promise.resolve({ type: "secret", extractable: !!extractable, algorithm: typeof alg === "string" ? { name: alg } : Object.assign({}, alg), usages: Array.from(usages || []), _raw: raw });
        } catch (e) { return Promise.reject(e); }
      },
      importKey(format, keyData, alg, extractable, usages) {
        try {
          let raw;
          if (format === "raw") raw = new Uint8Array(bufToBytes(keyData));
          else if (format === "jwk" && keyData && keyData.k) {
            const norm = String(keyData.k).replace(/-/g, "+").replace(/_/g, "/");
            raw = b64ToBytes(norm + "=".repeat((4 - (norm.length % 4)) % 4));
          } else raw = new Uint8Array(bufToBytes(keyData));
          return Promise.resolve({ type: "secret", extractable: !!extractable, algorithm: typeof alg === "string" ? { name: alg } : Object.assign({}, alg), usages: Array.from(usages || []), _raw: raw });
        } catch (e) { return Promise.reject(e); }
      },
      exportKey(format, key) {
        if (!key || !key._raw) return Promise.resolve(new ArrayBuffer(0));
        if (format === "raw") return Promise.resolve(key._raw.slice().buffer);
        if (format === "jwk") {
          const k = bytesToB64(key._raw).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
          return Promise.resolve({ kty: "oct", k, ext: !!key.extractable });
        }
        return Promise.resolve(key._raw.slice().buffer);
      },
      sign(alg, key, data) {
        try {
          const h = hashName(alg && alg.hash ? alg : (key && key.algorithm ? key.algorithm : alg));
          const b64 = cryptoHost("hmac", h, bytesToB64(key._raw || new Uint8Array(0)), bytesToB64(bufToBytes(data)));
          return Promise.resolve(b64ToBytes(b64).buffer);
        } catch (e) { return Promise.reject(e); }
      },
      verify(alg, key, sig, data) {
        return this.sign(alg, key, data).then((expected) => {
          const a = new Uint8Array(expected), b = bufToBytes(sig);
          if (a.length !== b.length) return false;
          let diff = 0;
          for (let i = 0; i < a.length; i++) diff |= a[i] ^ b[i];
          return diff === 0;
        });
      },
      encrypt(alg, key, data) {
        try {
          const iv = bufToBytes(alg && alg.iv);
          const aad = alg && alg.additionalData ? bytesToB64(bufToBytes(alg.additionalData)) : "";
          const b64 = cryptoHost("aesGcmEncrypt", bytesToB64(key._raw || new Uint8Array(0)), bytesToB64(iv), bytesToB64(bufToBytes(data)), aad);
          return Promise.resolve(b64ToBytes(b64).buffer);
        } catch (e) { return Promise.reject(e); }
      },
      decrypt(alg, key, data) {
        try {
          const iv = bufToBytes(alg && alg.iv);
          const aad = alg && alg.additionalData ? bytesToB64(bufToBytes(alg.additionalData)) : "";
          const b64 = cryptoHost("aesGcmDecrypt", bytesToB64(key._raw || new Uint8Array(0)), bytesToB64(iv), bytesToB64(bufToBytes(data)), aad);
          return Promise.resolve(b64ToBytes(b64).buffer);
        } catch (e) { return Promise.reject(e); }
      },
    },
  });

  // ---- navigator ----------------------------------------------------------
  const ua = host("userAgent") || "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 ChromiumGo/0.1";
  class MediaStreamTrack extends EventTarget {
    constructor(kind = "video", label = "") {
      super();
      this.id = crypto.randomUUID();
      this.kind = kind;
      this.label = label;
      this.enabled = true;
      this.muted = false;
      this.readyState = "live";
    }
    stop() { this.readyState = "ended"; }
    clone() { return new MediaStreamTrack(this.kind, this.label); }
    getSettings() { return this.kind === "video" ? { width: 640, height: 480, frameRate: 30 } : { sampleRate: 48000, channelCount: 1 }; }
    getCapabilities() { return {}; }
    getConstraints() { return {}; }
    applyConstraints() { return Promise.resolve(); }
  }
  class MediaStream extends EventTarget {
    constructor(tracks = []) {
      super();
      this.id = crypto.randomUUID();
      this._tracks = Array.from(tracks);
    }
    get active() { return this._tracks.some((t) => t.readyState === "live"); }
    getTracks() { return this._tracks.slice(); }
    getAudioTracks() { return this._tracks.filter((t) => t.kind === "audio"); }
    getVideoTracks() { return this._tracks.filter((t) => t.kind === "video"); }
    addTrack(t) { if (!this._tracks.includes(t)) this._tracks.push(t); }
    removeTrack(t) { const i = this._tracks.indexOf(t); if (i >= 0) this._tracks.splice(i, 1); }
    clone() { return new MediaStream(this._tracks.map((t) => t.clone())); }
  }
  define(g, "MediaStreamTrack", MediaStreamTrack);
  define(g, "MediaStream", MediaStream);

  const mediaDevices = Object.assign(new EventTarget(), {
    enumerateDevices() {
      return Promise.resolve([
        { deviceId: "default", groupId: "g1", kind: "audioinput", label: "ChromiumGo Virtual Mic", toJSON() { return this; } },
        { deviceId: "default", groupId: "g1", kind: "audiooutput", label: "ChromiumGo Virtual Speaker", toJSON() { return this; } },
        { deviceId: "cam0", groupId: "g2", kind: "videoinput", label: "ChromiumGo Virtual Camera", toJSON() { return this; } },
      ]);
    },
    getUserMedia(constraints = {}) {
      const tracks = [];
      if (constraints.audio) tracks.push(new MediaStreamTrack("audio", "ChromiumGo Virtual Mic"));
      if (constraints.video) tracks.push(new MediaStreamTrack("video", "ChromiumGo Virtual Camera"));
      return Promise.resolve(new MediaStream(tracks));
    },
    getDisplayMedia() { return Promise.reject(new DOMException("NotAllowedError", "NotAllowedError")); },
    getSupportedConstraints() { return { width: true, height: true, frameRate: true, facingMode: true, deviceId: true, echoCancellation: true, noiseSuppression: true }; },
  });

  define(g, "navigator", {
    userAgent: ua,
    appName: "Netscape",
    appVersion: ua.replace(/^Mozilla\//, ""),
    appCodeName: "Mozilla",
    product: "Gecko",
    vendor: "Google Inc.",
    platform: "Linux x86_64",
    language: "en-US",
    languages: ["en-US", "en"],
    onLine: true,
    cookieEnabled: true,
    hardwareConcurrency: 4,
    deviceMemory: 8,
    maxTouchPoints: 0,
    pdfViewerEnabled: false,
    webdriver: false,
    userAgentData: {
      brands: [{ brand: "Chromium", version: "131" }, { brand: "Google Chrome", version: "131" }, { brand: "ChromiumGo", version: "0.1" }],
      mobile: false,
      platform: "Linux",
      getHighEntropyValues: () => Promise.resolve({ architecture: "x86", bitness: "64", platform: "Linux", platformVersion: "6.0.0", uaFullVersion: "131.0.0.0" }),
    },
    mediaDevices,
    permissions: {
      query: ({ name }) => Promise.resolve(Object.assign(new EventTarget(), { name, state: "prompt", onchange: null })),
    },
    clipboard: {
      readText: () => Promise.resolve(""),
      writeText: () => Promise.resolve(),
    },
    storage: {
      estimate: () => Promise.resolve({ quota: 100 * 1024 * 1024, usage: 0 }),
      persisted: () => Promise.resolve(false),
    },
    locks: {
      request: (_name, cbOrOpts, cb) => Promise.resolve((typeof cbOrOpts === "function" ? cbOrOpts : cb)({})),
    },
    serviceWorker: Object.assign(new EventTarget(), {
      controller: null,
      ready: new Promise(() => {}),
      register: () => Promise.reject(new Error("serviceWorker not supported")),
      getRegistrations: () => Promise.resolve([]),
      getRegistration: () => Promise.resolve(undefined),
    }),
    sendBeacon: () => true,
    vibrate: () => false,
    connection: Object.assign(new EventTarget(), { effectiveType: "4g", downlink: 10, rtt: 50, saveData: false }),
    plugins: [],
    mimeTypes: [],
  });

  // ---- Storage (localStorage / sessionStorage) ----------------------------
  function makeStorage(kind) {
    const map = new Map();
    const s = {
      get length() { return map.size; },
      key(i) { return Array.from(map.keys())[i] ?? null; },
      getItem(k) {
        k = String(k);
        if (kind === "local") {
          const v = host("storageGet", k);
          if (v !== null && v !== undefined) return String(v);
        }
        return map.has(k) ? map.get(k) : null;
      },
      setItem(k, v) {
        k = String(k); v = String(v);
        map.set(k, v);
        if (kind === "local") host("storageSet", k, v);
      },
      removeItem(k) {
        k = String(k);
        map.delete(k);
        if (kind === "local") host("storageDel", k);
      },
      clear() {
        map.clear();
        if (kind === "local") host("storageClear");
      },
    };
    return new Proxy(s, {
      get(t, p) { if (p in t) return typeof t[p] === "function" ? t[p].bind(t) : t[p]; if (typeof p === "string") return t.getItem(p) ?? undefined; },
      set(t, p, v) { if (typeof p === "string") { t.setItem(p, v); return true; } return false; },
      deleteProperty(t, p) { if (typeof p === "string") t.removeItem(p); return true; },
    });
  }
  define(g, "Storage", function Storage() {});
  define(g, "localStorage", makeStorage("local"));
  define(g, "sessionStorage", makeStorage("session"));

  // ---- Blob / File / FileReader / FormData --------------------------------
  class Blob {
    constructor(parts = [], opts = {}) {
      this.type = String(opts.type || "").toLowerCase();
      const chunks = [];
      const enc = new TextEncoder();
      for (const p of parts) {
        if (p instanceof Blob) chunks.push(p._bytes);
        else if (p instanceof ArrayBuffer) chunks.push(new Uint8Array(p));
        else if (ArrayBuffer.isView(p)) chunks.push(new Uint8Array(p.buffer, p.byteOffset, p.byteLength));
        else chunks.push(enc.encode(String(p)));
      }
      const total = chunks.reduce((a, b) => a + b.length, 0);
      this._bytes = new Uint8Array(total);
      let off = 0;
      for (const c of chunks) { this._bytes.set(c, off); off += c.length; }
    }
    get size() { return this._bytes.length; }
    text() { return Promise.resolve(new TextDecoder().decode(this._bytes)); }
    arrayBuffer() { return Promise.resolve(this._bytes.buffer.slice(0)); }
    bytes() { return Promise.resolve(this._bytes.slice()); }
    slice(start = 0, end = this.size, type = "") { return new Blob([this._bytes.slice(start, end)], { type }); }
  }
  class File extends Blob {
    constructor(parts, name, opts = {}) { super(parts, opts); this.name = String(name); this.lastModified = opts.lastModified || Date.now(); }
  }
  class FileReader extends EventTarget {
    constructor() { super(); this.readyState = 0; this.result = null; this.error = null; }
    readAsText(blob) { blob.text().then((t) => { this.result = t; this.readyState = 2; this.dispatchEvent(new Event("load")); this.dispatchEvent(new Event("loadend")); }); }
    readAsArrayBuffer(blob) { blob.arrayBuffer().then((b) => { this.result = b; this.readyState = 2; this.dispatchEvent(new Event("load")); this.dispatchEvent(new Event("loadend")); }); }
    abort() {}
  }
  class FormData {
    constructor() { this._entries = []; }
    append(k, v) { this._entries.push([String(k), v]); }
    delete(k) { this._entries = this._entries.filter(([ek]) => ek !== String(k)); }
    get(k) { const f = this._entries.find(([ek]) => ek === String(k)); return f ? f[1] : null; }
    getAll(k) { return this._entries.filter(([ek]) => ek === String(k)).map(([, v]) => v); }
    has(k) { return this._entries.some(([ek]) => ek === String(k)); }
    set(k, v) { this.delete(k); this.append(k, v); }
    *entries() { for (const e of this._entries) yield e; }
    *keys() { for (const [k] of this._entries) yield k; }
    *values() { for (const [, v] of this._entries) yield v; }
    [Symbol.iterator]() { return this.entries(); }
  }
  define(g, "Blob", Blob);
  define(g, "File", File);
  define(g, "FileReader", FileReader);
  define(g, "FormData", FormData);

  // ---- Headers / Request / Response / fetch / XMLHttpRequest --------------
  class Headers {
    constructor(init) {
      this._map = new Map();
      if (init instanceof Headers) { for (const [k, v] of init._map) this._map.set(k, v); }
      else if (Array.isArray(init)) { for (const [k, v] of init) this.append(k, v); }
      else if (init && typeof init === "object") { for (const [k, v] of Object.entries(init)) this.append(k, v); }
    }
    append(k, v) { k = String(k).toLowerCase(); const cur = this._map.get(k); this._map.set(k, cur ? cur + ", " + String(v) : String(v)); }
    delete(k) { this._map.delete(String(k).toLowerCase()); }
    get(k) { const v = this._map.get(String(k).toLowerCase()); return v === undefined ? null : v; }
    has(k) { return this._map.has(String(k).toLowerCase()); }
    set(k, v) { this._map.set(String(k).toLowerCase(), String(v)); }
    forEach(fn, t) { for (const [k, v] of this._map) fn.call(t, v, k, this); }
    entries() { return this._map.entries(); }
    keys() { return this._map.keys(); }
    values() { return this._map.values(); }
    [Symbol.iterator]() { return this._map.entries(); }
  }
  class Request {
    constructor(input, init = {}) {
      if (input instanceof Request) {
        this.url = input.url; this.method = init.method || input.method;
        this.headers = new Headers(init.headers || input.headers);
        this._body = init.body !== undefined ? init.body : input._body;
      } else {
        this.url = new URL(String(input), g.location.href).href;
        this.method = String(init.method || "GET").toUpperCase();
        this.headers = new Headers(init.headers);
        this._body = init.body !== undefined ? init.body : null;
      }
      this.mode = init.mode || "cors";
      this.credentials = init.credentials || "same-origin";
      this.signal = init.signal || null;
    }
    clone() { return new Request(this); }
  }
  class ReadableStream {
    constructor(underlyingSource = {}) {
      this._chunks = [];
      this._closed = false;
      this._locked = false;
      const controller = {
        enqueue: (chunk) => { this._chunks.push(chunk); },
        close: () => { this._closed = true; },
        error: () => { this._closed = true; },
      };
      if (underlyingSource && typeof underlyingSource.start === "function") {
        try { underlyingSource.start(controller); } catch (_) {}
      }
    }
    get locked() { return this._locked; }
    getReader() {
      this._locked = true;
      let idx = 0;
      const chunks = this._chunks;
      return {
        read: () => {
          if (idx < chunks.length) return Promise.resolve({ value: chunks[idx++], done: false });
          return Promise.resolve({ value: undefined, done: true });
        },
        cancel: () => { idx = chunks.length; return Promise.resolve(); },
        releaseLock: () => { this._locked = false; },
        closed: Promise.resolve(),
      };
    }
    cancel() { this._chunks.length = 0; this._closed = true; return Promise.resolve(); }
  }
  define(g, "ReadableStream", ReadableStream);

  class Response {
    constructor(body = "", init = {}) {
      this.status = init.status != null ? Number(init.status) : 200;
      this.statusText = init.statusText || (this.status === 200 ? "OK" : "");
      this.ok = this.status >= 200 && this.status < 300;
      this.headers = new Headers(init.headers);
      this.url = init.url || "";
      this.type = init.type || "basic";
      this.redirected = !!init.redirected;
      this._body = body == null ? "" : String(body);
      this.bodyUsed = false;
      this._stream = null;
    }
    get body() {
      if (!this._stream) {
        const bytes = new TextEncoder().encode(this._body);
        this._stream = new ReadableStream({
          start(c) {
            if (bytes.length > 0) c.enqueue(bytes);
            c.close();
          },
        });
      }
      return this._stream;
    }
    text() { this.bodyUsed = true; return Promise.resolve(this._body); }
    json() { return this.text().then((t) => JSON.parse(t)); }
    arrayBuffer() { this.bodyUsed = true; return Promise.resolve(new TextEncoder().encode(this._body).buffer); }
    blob() { this.bodyUsed = true; return Promise.resolve(new Blob([this._body], { type: this.headers.get("content-type") || "" })); }
    clone() { return new Response(this._body, { status: this.status, statusText: this.statusText, headers: this.headers, url: this.url }); }
  }
  define(g, "Headers", Headers);
  define(g, "Request", Request);
  define(g, "Response", Response);

  let nextFetch = 1;
  const fetches = new Map();
  define(g, "__fetchDone", (id, ok, status, finalURL, headersJSON, bodyOrErr) => {
    const p = fetches.get(id);
    if (!p) return;
    fetches.delete(id);
    if (!ok) { p.reject(new TypeError(String(bodyOrErr || "fetch failed"))); return; }
    let hdrs = {};
    try { hdrs = headersJSON ? JSON.parse(headersJSON) : {}; } catch (_) {}
    p.resolve(new Response(bodyOrErr || "", { status: Number(status) || 200, headers: hdrs, url: finalURL || "" }));
  });
  define(g, "fetch", (input, init) => {
    const req = (input instanceof Request && init === undefined) ? input : new Request(input, init || {});
    return new Promise((resolve, reject) => {
      const id = nextFetch++;
      fetches.set(id, { resolve, reject });
      const hdrs = {};
      req.headers.forEach((v, k) => { hdrs[k] = v; });
      const res = host("fetch", id, req.method, req.url, JSON.stringify(hdrs), req._body == null ? "" : String(req._body));
      if (res === false) {
        fetches.delete(id);
        reject(new TypeError("fetch unavailable"));
      }
    });
  });

  class XMLHttpRequest extends EventTarget {
    constructor() {
      super();
      this.readyState = 0; this.status = 0; this.statusText = "";
      this.responseText = ""; this.response = ""; this.responseType = "";
      this.responseURL = ""; this.withCredentials = false; this.timeout = 0;
      this.upload = new EventTarget();
      this._method = "GET"; this._url = ""; this._headers = {}; this._respHeaders = new Headers();
    }
    open(method, url, async = true) {
      this._method = String(method).toUpperCase();
      this._url = new URL(String(url), g.location.href).href;
      this._async = async !== false;
      this.readyState = 1;
      this.dispatchEvent(new Event("readystatechange"));
    }
    setRequestHeader(k, v) { this._headers[k] = v; }
    getResponseHeader(k) { return this._respHeaders.get(k); }
    getAllResponseHeaders() {
      const lines = [];
      this._respHeaders.forEach((v, k) => lines.push(k + ": " + v));
      return lines.join("\r\n");
    }
    abort() { this.readyState = 0; this.dispatchEvent(new Event("abort")); }
    send(body = null) {
      fetch(this._url, { method: this._method, headers: this._headers, body }).then((resp) => {
        this.status = resp.status;
        this.statusText = resp.statusText;
        this.responseURL = resp.url;
        this._respHeaders = resp.headers;
        return resp.text();
      }).then((text) => {
        this.responseText = text;
        this.response = this.responseType === "json" ? JSON.parse(text) : text;
        this.readyState = 4;
        this.dispatchEvent(new Event("readystatechange"));
        this.dispatchEvent(new ProgressEvent("load"));
        this.dispatchEvent(new ProgressEvent("loadend"));
      }).catch(() => {
        this.readyState = 4;
        this.dispatchEvent(new Event("readystatechange"));
        this.dispatchEvent(new ProgressEvent("error"));
        this.dispatchEvent(new ProgressEvent("loadend"));
      });
    }
  }
  XMLHttpRequest.UNSENT = 0; XMLHttpRequest.OPENED = 1; XMLHttpRequest.HEADERS_RECEIVED = 2; XMLHttpRequest.LOADING = 3; XMLHttpRequest.DONE = 4;
  g.__defineHandlers(XMLHttpRequest.prototype, ["onreadystatechange", "onload", "onerror", "onabort", "onprogress", "onloadend", "ontimeout"]);
  define(g, "XMLHttpRequest", XMLHttpRequest);

  // ---- CSS, getComputedStyle, matchMedia, getSelection, Fonts, Sheets -----
  define(g, "CSS", {
    supports: (p, v) => {
      const s = String(p).toLowerCase();
      if (v === undefined) return !s.includes("unsupported");
      return ["display", "color", "background", "background-color", "width", "height", "margin", "padding", "border", "font-size", "flex", "position", "box-sizing", "opacity"].some((k) => s.startsWith(k));
    },
    escape: (s) => String(s).replace(/([^\w-])/g, "\\$1"),
  });
  define(g, "getComputedStyle", (el) => {
    const id = g.__idOf ? g.__idOf(el) : 0;
    const get = (prop) => (id && typeof __dom === "function" ? __dom("computed", id, prop) || "" : "");
    const obj = {
      getPropertyValue: (p) => get(String(p)),
      setProperty() {}, removeProperty() { return ""; },
      item: () => "", length: 0,
    };
    return new Proxy(obj, {
      get(t, p) {
        if (p in t) return t[p];
        if (typeof p === "string") return get(p.replace(/[A-Z]/g, (m) => "-" + m.toLowerCase()));
      },
    });
  });
  define(g, "matchMedia", (query) => {
    const q = String(query);
    let matches = false;
    const [w] = vp();
    const min = /min-width\s*:\s*(\d+)/.exec(q);
    const max = /max-width\s*:\s*(\d+)/.exec(q);
    if (min || max) {
      matches = (!min || w >= Number(min[1])) && (!max || w <= Number(max[1]));
    } else if (/prefers-color-scheme\s*:\s*dark/.test(q)) matches = false;
    else if (/prefers-color-scheme\s*:\s*light/.test(q)) matches = true;
    else if (/hover\s*:\s*hover|pointer\s*:\s*fine|screen|all/.test(q)) matches = true;
    return Object.assign(new EventTarget(), {
      media: q, matches, onchange: null,
      addListener(fn) { this.addEventListener("change", fn); },
      removeListener(fn) { this.removeEventListener("change", fn); },
    });
  });
  define(g, "getSelection", () => ({
    anchorNode: null, anchorOffset: 0, focusNode: null, focusOffset: 0, isCollapsed: true, rangeCount: 0,
    getRangeAt() { throw new DOMException("IndexSizeError", "IndexSizeError"); },
    addRange() {}, removeAllRanges() {}, collapse() {}, selectAllChildren() {}, toString() { return ""; },
  }));
  const fontFaceSet = Object.assign(new EventTarget(), {
    status: "loaded", size: 0,
    ready: Promise.resolve(),
    check: () => true,
    load: () => Promise.resolve([]),
    forEach() {},
    [Symbol.iterator]: function* () {},
  });
  define(g, "__fontFaceSet", fontFaceSet);
  define(g, "FontFace", class FontFace { constructor(f, s, d) { this.family = f; this.source = s; this.descriptors = d; this.status = "loaded"; this.loaded = Promise.resolve(this); } load() { return this.loaded; } });
  class CSSStyleSheet {
    constructor() { this.cssRules = []; this.rules = this.cssRules; this.disabled = false; this.href = null; }
    insertRule(rule, idx = 0) { this.cssRules.splice(idx, 0, { cssText: String(rule) }); return idx; }
    deleteRule(idx) { this.cssRules.splice(idx, 1); }
    replaceSync(text) { this.cssRules = [{ cssText: String(text) }]; }
    replace(text) { this.replaceSync(text); return Promise.resolve(this); }
  }
  define(g, "CSSStyleSheet", CSSStyleSheet);
  const sheetMap = new WeakMap();
  define(g, "__sheetFor", (el) => {
    let s = sheetMap.get(el);
    if (!s) { s = new CSSStyleSheet(); s.ownerNode = el; sheetMap.set(el, s); }
    return s;
  });
  define(g, "__styleSheets", () => {
    if (!g.document) return [];
    const list = [];
    for (const el of g.document.querySelectorAll("style,link[rel~='stylesheet']")) list.push(g.__sheetFor(el));
    return list;
  });

  // ---- Observers ----------------------------------------------------------
  class ResizeObserver {
    constructor(cb) { this._cb = cb; }
    observe() {} unobserve() {} disconnect() {}
  }
  class IntersectionObserver {
    constructor(cb, opts = {}) { this._cb = cb; this.root = opts.root || null; this.rootMargin = opts.rootMargin || "0px"; this.thresholds = Array.isArray(opts.threshold) ? opts.threshold : [opts.threshold || 0]; }
    observe() {} unobserve() {} disconnect() {} takeRecords() { return []; }
  }
  class PerformanceObserver {
    constructor(cb) { this._cb = cb; }
    observe() {} disconnect() {} takeRecords() { return []; }
  }
  PerformanceObserver.supportedEntryTypes = ["mark", "measure", "navigation", "resource"];
  class ReportingObserver { constructor(cb) { this._cb = cb; } observe() {} disconnect() {} takeRecords() { return []; } }
  define(g, "ResizeObserver", ResizeObserver);
  define(g, "IntersectionObserver", IntersectionObserver);
  define(g, "PerformanceObserver", PerformanceObserver);
  define(g, "ReportingObserver", ReportingObserver);

  // ---- Messaging / Channels / Workers -------------------------------------
  class MessagePort extends EventTarget {
    constructor() { super(); this._other = null; }
    postMessage(data) {
      const target = this._other;
      if (target) setTimeout(() => target.dispatchEvent(new MessageEvent("message", { data })), 0);
    }
    start() {} close() { this._other = null; }
  }
  g.__defineHandlers(MessagePort.prototype, ["onmessage", "onmessageerror"]);
  class MessageChannel {
    constructor() {
      this.port1 = new MessagePort();
      this.port2 = new MessagePort();
      this.port1._other = this.port2;
      this.port2._other = this.port1;
    }
  }
  class BroadcastChannel extends EventTarget {
    constructor(name) { super(); this.name = String(name); }
    postMessage() {} close() {}
  }
  class Worker extends EventTarget {
    constructor(url) { super(); this._url = String(url); }
    postMessage() {} terminate() {}
  }
  define(g, "MessagePort", MessagePort);
  define(g, "MessageChannel", MessageChannel);
  define(g, "BroadcastChannel", BroadcastChannel);
  define(g, "Worker", Worker);
  define(g, "postMessage", (data, targetOrigin) => {
    setTimeout(() => g.dispatchEvent(new MessageEvent("message", { data, origin: targetOrigin || g.location.origin, source: g })), 0);
  });

  // ---- Trusted Types (used heavily by Google Meet / Closure) --------------
  const policies = new Map();
  class TrustedHTML { constructor(v) { this._v = String(v); } toString() { return this._v; } toJSON() { return this._v; } }
  class TrustedScript { constructor(v) { this._v = String(v); } toString() { return this._v; } toJSON() { return this._v; } }
  class TrustedScriptURL { constructor(v) { this._v = String(v); } toString() { return this._v; } toJSON() { return this._v; } }
  define(g, "TrustedHTML", TrustedHTML);
  define(g, "TrustedScript", TrustedScript);
  define(g, "TrustedScriptURL", TrustedScriptURL);
  define(g, "trustedTypes", {
    defaultPolicy: null,
    createPolicy(name, rules = {}) {
      const p = {
        name: String(name),
        createHTML: (s, ...a) => new TrustedHTML(rules.createHTML ? rules.createHTML(s, ...a) : s),
        createScript: (s, ...a) => new TrustedScript(rules.createScript ? rules.createScript(s, ...a) : s),
        createScriptURL: (s, ...a) => new TrustedScriptURL(rules.createScriptURL ? rules.createScriptURL(s, ...a) : s),
      };
      if (name === "default") this.defaultPolicy = p;
      policies.set(name, p);
      return p;
    },
    isHTML: (v) => v instanceof TrustedHTML,
    isScript: (v) => v instanceof TrustedScript,
    isScriptURL: (v) => v instanceof TrustedScriptURL,
    emptyHTML: new TrustedHTML(""),
    emptyScript: new TrustedScript(""),
    getAttributeType: () => null,
    getPropertyType: () => null,
  });

  // ---- Canvas 2D Context --------------------------------------------------
  class CanvasRenderingContext2D {
    constructor(canvas) {
      this.canvas = canvas;
      this.fillStyle = "#000000";
      this.strokeStyle = "#000000";
      this.lineWidth = 1;
      this.font = "10px sans-serif";
      this.globalAlpha = 1;
      this.textAlign = "start";
      this.textBaseline = "alphabetic";
      this._id = g.__idOf ? g.__idOf(canvas) : 0;
    }
    fillRect(x, y, w, h) { host("canvas", "fillRect", this._id, Number(x) || 0, Number(y) || 0, Number(w) || 0, Number(h) || 0, String(this.fillStyle), Number(this.globalAlpha)); }
    clearRect(x, y, w, h) { host("canvas", "clearRect", this._id, Number(x) || 0, Number(y) || 0, Number(w) || 0, Number(h) || 0); }
    strokeRect(x, y, w, h) { host("canvas", "strokeRect", this._id, Number(x) || 0, Number(y) || 0, Number(w) || 0, Number(h) || 0, String(this.strokeStyle), Number(this.lineWidth)); }
    fillText() {} strokeText() {}
    measureText(s) { return { width: String(s).length * 7 }; }
    beginPath() {} closePath() {} moveTo() {} lineTo() {} arc() {} rect() {} fill() {} stroke() {} clip() {}
    save() {} restore() {} translate() {} scale() {} rotate() {} setTransform() {} resetTransform() {}
    drawImage() {}
    createImageData(w, h) { return { width: w, height: h, data: new Uint8ClampedArray(w * h * 4) }; }
    getImageData(x, y, w, h) { return this.createImageData(w || 1, h || 1); }
    putImageData() {}
  }
  define(g, "CanvasRenderingContext2D", CanvasRenderingContext2D);
  const canvasCtxs = new WeakMap();
  define(g, "__canvasContext", (canvas, kind) => {
    if (kind === "2d") {
      let c = canvasCtxs.get(canvas);
      if (!c) { c = new CanvasRenderingContext2D(canvas); canvasCtxs.set(canvas, c); }
      return c;
    }
    return null;
  });

  // ---- WebSocket / WebRTC / WebAudio Foundations (Google Meet targets) ----
  class WebSocket extends EventTarget {
    constructor(url, protocols = []) {
      super();
      this.url = String(url);
      this.protocol = "";
      this.readyState = 0;
      this.bufferedAmount = 0;
      this.binaryType = "blob";
      this._protocols = protocols;
    }
    send() {}
    close(code = 1000, reason = "") { this.readyState = 3; this.dispatchEvent(new CloseEvent("close", { code, reason, wasClean: true })); }
  }
  WebSocket.CONNECTING = 0; WebSocket.OPEN = 1; WebSocket.CLOSING = 2; WebSocket.CLOSED = 3;
  g.__defineHandlers(WebSocket.prototype, ["onopen", "onmessage", "onerror", "onclose"]);
  define(g, "WebSocket", WebSocket);

  class RTCSessionDescription { constructor(init = {}) { this.type = init.type || ""; this.sdp = init.sdp || ""; } toJSON() { return { type: this.type, sdp: this.sdp }; } }
  class RTCIceCandidate { constructor(init = {}) { this.candidate = init.candidate || ""; this.sdpMid = init.sdpMid ?? null; this.sdpMLineIndex = init.sdpMLineIndex ?? null; } toJSON() { return { candidate: this.candidate, sdpMid: this.sdpMid, sdpMLineIndex: this.sdpMLineIndex }; } }
  class RTCDataChannel extends EventTarget {
    constructor(label) { super(); this.label = String(label || ""); this.readyState = "connecting"; }
    send() {} close() { this.readyState = "closed"; }
  }
  class RTCPeerConnection extends EventTarget {
    constructor(cfg = {}) {
      super();
      this._cfg = cfg;
      this.signalingState = "stable";
      this.iceConnectionState = "new";
      this.iceGatheringState = "new";
      this.connectionState = "new";
      this.localDescription = null;
      this.remoteDescription = null;
      this._senders = [];
      this._receivers = [];
      this._transceivers = [];
    }
    createOffer() { return Promise.resolve(new RTCSessionDescription({ type: "offer", sdp: "v=0\r\no=- 0 2 IN IP4 127.0.0.1\r\ns=-\r\nt=0 0\r\n" })); }
    createAnswer() { return Promise.resolve(new RTCSessionDescription({ type: "answer", sdp: "v=0\r\no=- 0 2 IN IP4 127.0.0.1\r\ns=-\r\nt=0 0\r\n" })); }
    setLocalDescription(d) { this.localDescription = d ? new RTCSessionDescription(d) : null; return Promise.resolve(); }
    setRemoteDescription(d) { this.remoteDescription = d ? new RTCSessionDescription(d) : null; return Promise.resolve(); }
    addIceCandidate() { return Promise.resolve(); }
    addTrack(track, ...streams) { const s = { track, streams, replaceTrack: () => Promise.resolve(), getParameters: () => ({ encodings: [] }), setParameters: () => Promise.resolve() }; this._senders.push(s); return s; }
    removeTrack() {}
    addTransceiver(kind) { const t = { mid: null, sender: { track: null }, receiver: { track: new MediaStreamTrack(typeof kind === "string" ? kind : "video") }, direction: "sendrecv", stop() {} }; this._transceivers.push(t); return t; }
    createDataChannel(label) { return new RTCDataChannel(label); }
    getSenders() { return this._senders.slice(); }
    getReceivers() { return this._receivers.slice(); }
    getTransceivers() { return this._transceivers.slice(); }
    getStats() { return Promise.resolve(new Map()); }
    close() { this.signalingState = "closed"; this.connectionState = "closed"; this.iceConnectionState = "closed"; }
  }
  g.__defineHandlers(RTCPeerConnection.prototype, ["onicecandidate", "ontrack", "ondatachannel", "onnegotiationneeded", "oniceconnectionstatechange", "onconnectionstatechange", "onsignalingstatechange"]);
  define(g, "RTCSessionDescription", RTCSessionDescription);
  define(g, "RTCIceCandidate", RTCIceCandidate);
  define(g, "RTCDataChannel", RTCDataChannel);
  define(g, "RTCPeerConnection", RTCPeerConnection);
  define(g, "webkitRTCPeerConnection", RTCPeerConnection);
  define(g, "RTCRtpSender", { getCapabilities: () => ({ codecs: [{ mimeType: "video/VP8" }, { mimeType: "audio/opus" }], headerExtensions: [] }) });
  define(g, "RTCRtpReceiver", { getCapabilities: () => ({ codecs: [{ mimeType: "video/VP8" }, { mimeType: "audio/opus" }], headerExtensions: [] }) });

  class AudioContext extends EventTarget {
    constructor() { super(); this.state = "running"; this.sampleRate = 48000; this.currentTime = 0; this.destination = {}; }
    createGain() { return { gain: { value: 1, setValueAtTime() {} }, connect() {}, disconnect() {} }; }
    createAnalyser() { return { fftSize: 2048, frequencyBinCount: 1024, getByteFrequencyData() {}, getFloatTimeDomainData() {}, connect() {}, disconnect() {} }; }
    createMediaStreamSource() { return { connect() {}, disconnect() {} }; }
    createMediaStreamDestination() { return { stream: new MediaStream() }; }
    resume() { this.state = "running"; return Promise.resolve(); }
    suspend() { this.state = "suspended"; return Promise.resolve(); }
    close() { this.state = "closed"; return Promise.resolve(); }
  }
  define(g, "AudioContext", AudioContext);
  define(g, "webkitAudioContext", AudioContext);

  // ---- Misc window methods & Chrome globals -------------------------------
  define(g, "alert", (m) => console.log("[alert]", m));
  define(g, "confirm", () => false);
  define(g, "prompt", () => null);
  define(g, "open", () => null);
  define(g, "close", () => {});
  define(g, "focus", () => {});
  define(g, "blur", () => {});
  define(g, "print", () => {});
  define(g, "stop", () => {});
  define(g, "indexedDB", {
    open() {
      const req = Object.assign(new EventTarget(), { result: null, error: new DOMException("NotSupportedError", "NotSupportedError") });
      setTimeout(() => req.dispatchEvent(new Event("error")), 0);
      return req;
    },
  });
  define(g, "caches", { open: () => Promise.reject(new Error("caches unsupported")), keys: () => Promise.resolve([]) });

  // ---- WebAssembly JS API (backed by wazero via __wasm) -------------------
  class WasmModule {
    constructor(bytes) { this._b64 = bytesToB64(bytes); }
  }
  class WasmInstance {
    constructor(mod) {
      const m = mod instanceof WasmModule ? mod : new WasmModule(mod);
      const [id, fnNames] = __wasm("instantiate", m._b64);
      this._id = id;
      this.exports = {};
      for (const name of fnNames || []) {
        this.exports[name] = (...args) => __wasm("call", id, name, ...args);
      }
    }
  }
  class WasmMemory {
    constructor(desc = { initial: 1 }) { this.buffer = new ArrayBuffer((desc.initial || 1) * 65536); }
    grow(delta) { const old = this.buffer.byteLength / 65536; this.buffer = new ArrayBuffer((old + delta) * 65536); return old; }
  }
  define(g, "WebAssembly", {
    Module: WasmModule,
    Instance: WasmInstance,
    Memory: WasmMemory,
    CompileError: class CompileError extends Error {},
    LinkError: class LinkError extends Error {},
    RuntimeError: class RuntimeError extends Error {},
    validate: (bytes) => typeof __wasm === "function" && !!__wasm("validate", bytesToB64(bytes)),
    compile: (bytes) => Promise.resolve(new WasmModule(bytes)),
    instantiate: (src, imports) => {
      try {
        if (src instanceof WasmModule) {
          return Promise.resolve(new WasmInstance(src));
        }
        const mod = new WasmModule(src);
        const inst = new WasmInstance(mod);
        return Promise.resolve({ module: mod, instance: inst });
      } catch (e) {
        return Promise.reject(e);
      }
    },
    instantiateStreaming: (respPromise, imports) =>
      Promise.resolve(respPromise).then((r) => r.arrayBuffer()).then((buf) => g.WebAssembly.instantiate(buf, imports)),
  });
})();
