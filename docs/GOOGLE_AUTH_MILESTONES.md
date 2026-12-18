# Google Account Login Milestones (GA1–GA7)

Concrete milestones for signing into a real Google Account (`accounts.google.com` → Gmail / Google Meet / Drive / YouTube) inside ChromiumGo. **GA1–GA4 directly overlap with Google Meet milestones GM4 & GM5.**

---

## Status Summary

| Milestone | Scope | Status | Verification / Exit Criteria |
|---|---|---|---|
| **GA1** | Full HTTP Client (`POST`, Custom Headers, Bodies, Redirect URLs) | **DONE** | [`Fetcher.Do`](../net/fetch/fetch.go) + JS `fetch()`/`XHR` in [`content/js.go`](../content/js.go); `TestFetcherDoPOSTHeadersRedirectAndCookies` passes |
| **GA2** | Persistent SQLite RFC 6265 Cookie Jar (`HttpOnly`/`Secure`/`Domain`/`Path`) & Origin `localStorage` | **DONE** | [`OpenCookieJar`](../net/fetch/cookies.go) + `local_storage` table in [`store.Store`](../store/store.go) wired via [`profiles.Open`](../profiles/profile.go); survives DB reopen |
| **GA3** | Live Per-Tab Async JS Event Loop (`fetch`/Timers/Promises) & `window.location` Navigation | **Next** | Clicking **"Next"** posts email asynchronously, pumps `__fetchDone` + microtasks + timers live, and transitions to the password step |
| **GA4** | Complete Login Form UX (Password Masking, Focus Ring/Caret, Checkbox, `Tab` Cycling, Native `<form>` Submit, macOS `Cmd+V` Paste) | **DONE** | [`layoutInput`](../blink/layout/layout.go), [`painter.box`](../blink/paint/paint.go), [`Session.Paste`](../browser/session.go), `input.paste` over UILink; `TestSessionGA4PasswordCheckboxTabPasteAndFormSubmit` passes |
| **GA5** | Real `crypto.getRandomValues` / `crypto.subtle`, `<iframe>` JS Execution & BotGuard Telemetry | Planned | Hidden `<iframe>` scripts (2 observed on `accounts.google.com`) and WebCrypto execute cleanly |
| **GA6** | Interactive 2-Step Verification (TOTP / Google Prompt / SMS) & Post-Auth Redirect Chain | Planned | User completes 2FA interactively inside ChromiumGo window and lands signed-in on `myaccount.google.com` / `meet.google.com` |
| **GA7** | Optional: Native macOS Passkeys / WebAuthn (`navigator.credentials`) via `AuthenticationServices` | Planned | UILink bridge to `ASAuthorizationPlatformPublicKeyCredentialProvider` in `mac-app/` |

---

## Live Baseline Probe (`cmd/authprobe`)

Run with:
```bash
CGO_ENABLED=0 go run ./cmd/authprobe
```

Observed on `2026-12-18`:
```text
Target:      https://accounts.google.com
Final URL:   https://accounts.google.com/v3/signin/identifier?continue=https://accounts.google.com/&followup=https://accounts.google.com/&passive=1209600&flowName=GlifWebSignIn&flowEntry=ServiceLogin&dsh=...
Title:       "Sign in - Google Accounts"
Elapsed:     2.042s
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

### Key Findings for Next Steps (GA3 & GA5)
1. `accounts.google.com` already redirects cleanly to `/v3/signin/identifier`, executes **39 scripts with 0 JS errors**, sets **3 cookies** (2 `HttpOnly` + 1 JS-visible), and renders the `#identifierId` input and **Next** button.
2. **GA3 (Next):** Clicking **Next** triggers an asynchronous `XMLHttpRequest`/`fetch` `POST` and DOM state transition. `browser.Session` needs a live per-tab runtime event pump (listening on `Page.Runtime.Posted()` and timer ticks) plus `window.location` navigation hooks so the password screen appears live after clicking **Next**.
3. **GA5 (After GA3):** The page creates **2 `<iframe>` elements** (used by Google BotGuard / account-lookup frames). Same-origin/`srcdoc` iframe execution + real `crypto.subtle` (`SHA-256`, `HMAC`, `AES-GCM`) will be needed for full BotGuard attestation.
4. **Honest anti-abuse note:** If Google presents a 2FA prompt, phone verification, or CAPTCHA, the user completes it interactively inside ChromiumGo's window (ChromiumGo never bypasses CAPTCHAs or anti-bot checks).
