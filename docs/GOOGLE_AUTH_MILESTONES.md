# Google Account Login Milestones (GA1–GA7)

Concrete milestones for signing into a real Google Account (`accounts.google.com` → Gmail / Google Meet / Drive / YouTube) inside ChromiumGo. **GA1–GA4 directly overlap with Google Meet milestones GM4 & GM5.**

---

## Status Summary

| Milestone | Scope | Status | Verification / Exit Criteria |
|---|---|---|---|
| **GA1** | Full HTTP Client (`POST`, Custom Headers, Bodies, Redirect URLs) | **DONE** | [`Fetcher.Do`](../net/fetch/fetch.go) + JS `fetch()`/`XHR` in [`content/js.go`](../content/js.go); `TestFetcherDoPOSTHeadersRedirectAndCookies` passes |
| **GA2** | Persistent SQLite RFC 6265 Cookie Jar (`HttpOnly`/`Secure`/`Domain`/`Path`) & Origin `localStorage` | **DONE** | [`OpenCookieJar`](../net/fetch/cookies.go) + `local_storage` table in [`store.Store`](../store/store.go) wired via [`profiles.Open`](../profiles/profile.go); survives DB reopen |
| **GA3** | Live Per-Tab Async JS Event Loop (`fetch`/Timers/Promises) & `window.location` Navigation | **DONE** | [`Session.ActivePosted`](../browser/session.go), [`Session.TickJS`](../browser/session.go), [`Service.ownerLoop`](../ipc/host/service.go), `location.href`/`reload`/`history.pushState` in [`content/js.go`](../content/js.go); `TestSessionGA3AsyncFetchAndLocationNav` passes |
| **GA4** | Complete Login Form UX (Password Masking, Focus Ring/Caret, Checkbox, `Tab` Cycling, Native `<form>` Submit, macOS `Cmd+V` Paste) | **DONE** | [`layoutInput`](../blink/layout/layout.go), [`painter.box`](../blink/paint/paint.go), [`Session.Paste`](../browser/session.go), `input.paste` over UILink; `TestSessionGA4PasswordCheckboxTabPasteAndFormSubmit` passes |
| **GA5** | Real `crypto.getRandomValues` / `crypto.subtle`, `<iframe>` JS Execution & BotGuard Telemetry | **DONE** | Go-backed [`v8/js/crypto.go`](../v8/js/crypto.go) (`getRandomValues`, SHA-1/256/384/512, HMAC, AES-GCM) + `HTMLIFrameElement.contentDocument`/`contentWindow` + `src`/`srcdoc` execution in [`content/js.go`](../content/js.go); `TestGA5WebCryptoAndIframe` passes |
| **GA6** | Interactive 2-Step Verification (TOTP / Google Prompt / SMS) & Post-Auth Redirect Chain | **Next** | User completes interactive sign-in & 2FA in `ChromiumGo.app` (`make macos-run`) and lands signed-in on `myaccount.google.com` / `meet.google.com` |
| **GA7** | Optional: Native macOS Passkeys / WebAuthn (`navigator.credentials`) via `AuthenticationServices` | Planned | UILink bridge to `ASAuthorizationPlatformPublicKeyCredentialProvider` in `mac-app/` |

---

## Live Baseline Probe (`cmd/authprobe`)

Run with:
```bash
CGO_ENABLED=0 go run ./cmd/authprobe
```

Observed on `2026-12-18` (post-GA3 + GA5):
```text
Target:      https://accounts.google.com
Final URL:   https://accounts.google.com/v3/signin/identifier?continue=https://accounts.google.com/&followup=https://accounts.google.com/&passive=1209600&flowName=GlifWebSignIn&flowEntry=ServiceLogin&dsh=...
Title:       "Sign in - Google Accounts"
Elapsed:     2.68s
Layout:      1280x896
Cookies:     3 stored (22 bytes visible to document.cookie)
Scripts run: 39
Iframes:     2
Warnings:    1
JS errors:   0
Visible inputs (3):
  <input type="text" name="identifier" id="identifierId" placeholder="" aria-label="Email or phone">
  <input type="password" name="hiddenPassword" id="" placeholder="" aria-label="">
  <input type="text" name="ca" id="ca" placeholder="" aria-label="Type the text you hear or see">
Buttons (3): [Forgot email? Next Create account]
```

### Completed Engine Work (GA1–GA5) & Next Step (GA6)
1. **GA1–GA5 are all implemented and verified (`CGO_ENABLED=0`):** full `POST`/headers/redirect `fetch`/`XHR`, persistent SQLite RFC 6265 cookies & `localStorage`, live per-tab async JS pump (`ActivePosted` + dynamic timer wakeup + `location.href` / `history.pushState`), complete login form UX (password masking, caret/focus ring, `el.focus()`/`blur()` syncing `document.activeElement`, `pointerdown`/`mousedown`/`pointerup`/`mouseup`/`click`, `keyCode: 13` Enter, `Tab` cycling, macOS `Cmd+V` paste), Go-backed WebCrypto (`crypto.getRandomValues` + `crypto.subtle` SHA/HMAC/AES-GCM), and `<iframe>` `contentDocument`/`contentWindow` + `src`/`srcdoc` execution.
2. **GA6 (Next — Live Interactive Sign-In on macOS):** Run `make macos-run`, navigate to `https://accounts.google.com`, enter your email, click **Next**, complete password + any interactive 2FA prompt, and inspect any real-world edge cases on the post-identifier / password / redirect screens.
3. **Honest anti-abuse note:** If Google presents a 2FA prompt, phone verification, or CAPTCHA, the user completes it interactively inside ChromiumGo's window (ChromiumGo never bypasses CAPTCHAs or anti-bot checks).
