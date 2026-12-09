---
type: Design
title: Embedded Browser Password Vault — Design
description: 'Browser password vault design, implemented in phases 1-3. Argon2id and AES-GCM vault in internal/vault, per-surface unlock, local iframe and Chrome/CDP autofill. As-built notes in section 13.'
tags:
  - browser
  - vault
  - passwords
  - crypto
  - autofill
  - design
  - superpowers
timestamp: 2026-12-05T13:59:00Z
---
# Embedded Browser Password Vault — Design

- **Date:** 2026-09-24
- **Status:** Implemented (phases 1–3). Where the text below differs from the code, §13 "As built" and the inline "As built" notes win.
- **Author:** ocode (build session)
- **Related:** `internal/browse/`, `web/src/components/Browser/`, `web/src/components/Settings/`

## 1. Problem

The embedded browser (full browser tab and the sidebar browser — both render
`BrowserPanel.tsx`) has no password manager. Users must re-type credentials
into every proxied login page, and there is no way to save them.

We want a built-in, Bitwarden-like vault:

1. Remember logins used in the browser surfaces and offer to save them.
2. Autofill saved logins, triggered by the user (toolbar button + in-field
   icon), never automatically on page load.
3. Manage (add/edit/delete/reveal) site-based credentials from the Settings UI.
4. Encrypt secrets at rest with AES using a user-chosen master password.

## 2. Decisions (locked with the user)

| Decision | Choice |
|---|---|
| Crypto location | **Server-side (Go)**. Go derives the key and does AES-GCM. The master password travels only over the local authenticated API and is never persisted. |
| Unlock model | **Per browser surface / tab** (and a separate `settings` surface). |
| Idle auto-lock | **None.** A surface stays unlocked until the user explicitly locks it or the surface is closed/revoked. |
| Autofill trigger | **Toolbar key button + in-field icon**, both requiring an explicit user click. No auto-fill on load. |
| Mode scope | **Local (iframe) mode AND Chrome (external) mode.** |
| Chrome-mode save | **Auto-detect submit too** — inject a persistent observer script via `Page.addScriptToEvaluateOnNewDocument`, mirroring local mode. |
| Vault scope | **Single global vault** per ocode server / data dir, shared across projects, browsers, and settings. |

## 3. Architecture

```
SPA (BrowserPanel / AddressBar / VaultForm / CredentialPicker)
  │  authenticated /api/vault/*  (global; local server)
  ▼
internal/server/handler_vault.go ──▶ internal/vault (crypto + store)
                                          │
                                          └─ <GlobalDataDir>/browse/vault.json (0600, AES-GCM)

Local mode:  SPA ──postMessage──▶ capture.js in iframe (fill / collect / detect)
Chrome mode: SPA ──CDP ws──▶ cdpsocket.go ──▶ cdp/vault_observer.go (injected observer)
```

The browse page runs on a **separate origin** (random `127.0.0.1:<port>`) from
the SPA, so local-mode autofill is cross-origin and must use `postMessage`
(already the transport for telemetry and scroll restore). Chrome mode has no
DOM in the SPA and must use CDP.

## 4. `internal/vault` package (new)

### 4.1 File format

Path: `<GlobalDataDir>/browse/vault.json`, mode `0600`, written atomically
(tmp file + `os.Rename`, matching `internal/config`).

```jsonc
{
  "version": 1,
  "kdf": { "algo": "argon2id", "salt": "<b64 16B>",
           "time": 3, "memory_kib": 65536, "threads": 4 },
  "wrapped_key": "<b64 AES-GCM(DK) under KEK, AAD=\"ocode-vault-key\">",
  "items": [
    {
      "id": "<uuid>",
      "blob": "<b64 AES-GCM(item JSON) under DK, AAD=id>"
    }
  ]
}
```

- **Key hierarchy (wrapped data key — no separate verifier):**
  - On `Init` generate a random 32-byte **data key (DK)**.
  - Derive a **KEK** from the master password + Argon2id salt; wrap DK with
    AES-256-GCM (fresh 12-byte nonce; AAD `"ocode-vault-key"`) → `wrapped_key`.
  - `Unlock` re-derives the KEK and unwraps DK. A wrong master password fails
    the GCM tag check ⇒ `ErrWrongMaster`. There is no verifier blob.
  - `ChangeMaster` only re-derives a KEK from the new password/salt and
    re-wraps the **same** DK — item blobs are never re-encrypted (atomic,
    32-byte rewrite).
- **Item sealing (authenticated as a whole):** the entire item
  (`site, url, title, username, password, notes, created, updated`) is
  JSON-encoded and sealed as **one** AES-256-GCM blob under DK with the item
  `id` as **AAD**. Binding the blob to `id` prevents an attacker with write
  access from moving a credential blob onto a different item, and sealing the
  item as a whole prevents swapping individual fields.
- **KDF:** Argon2id (`golang.org/x/crypto/argon2`, promote the indirect dep to
  direct). Defaults: time=3, memory=64 MiB, threads=4, keyLen=32. Salt 16
  random bytes, regenerated on `ChangeMaster`.
- **Cipher:** AES-256-GCM, `nonce || ciphertext || tag`, base64.
- **Zeroing is best-effort:** Go `string`/`[]byte` semantics mean the master
  password and decrypted values cannot be guaranteed wiped; `Lock` zeroes the
  DK byte slice and drops references, and the spec makes no stronger claim.
- While locked the file exposes only item `id`s (opaque UUIDs) — no site,
  username, or title.

### 4.2 API

```go
type Vault struct{ /* mu sync.Mutex; dk []byte; items []Item; path string */ }

func New(path string) *Vault
func (v *Vault) Exists() bool
func (v *Vault) Init(master string) error          // generate DK, wrap, create file, unlock
func (v *Vault) Unlock(master string) error        // unwrap DK; ErrWrongMaster on tag mismatch
func (v *Vault) Lock()                             // zero DK, drop decrypted buffers
func (v *Vault) Unlocked() bool
func (v *Vault) List(sort string, limit, offset int) []ItemMeta // no secrets; sorted + paginated
func (v *Vault) Reveal(id string) (Item, error)    // ErrLocked when locked
func (v *Vault) Create(Item) (Item, error)
func (v *Vault) Update(id string, Item) (Item, error)
func (v *Vault) Delete(id string) error
func (v *Vault) MatchForURL(rawURL string) []ItemMeta
func (v *Vault) ChangeMaster(old, new string) error // re-wraps DK only; blobs untouched
func GeneratePassword(opts GenOptions) string
```

- `Lock` zeroes the **data key** (DK) and clears decrypted buffers; the
  password-derived KEK is never retained.
- `List` returns metadata only, **sorted by `site` then `username`** (stable,
  case-insensitive) and paginated via `limit`/`offset`.
- `MatchForURL` compares registrable host (eTLD+1 is out of scope; use exact
  host, then parent-domain suffix match), preferring path-prefix matches.
- **Concurrency:** an in-process mutex plus an OS **file lock** on the vault
  path; every mutating op re-reads the file under the lock before writing, so
  two ocode processes cannot clobber each other (same hazard as the
  concurrent-config-write issue).
- `ErrLocked`, `ErrWrongMaster`, `ErrNoVault`, `ErrExists` sentinel errors.

## 5. Server endpoints

New `internal/server/handler_vault.go`, routes registered in
`registerRoutes()` under the auth middleware. All are **global** (no `host`
parameter) — the vault belongs to the local server the SPA talks to.

| Method & path | Body / result |
|---|---|
| `GET /api/vault/status?surface=` | `{exists, unlocked}` — `unlocked` is the per-surface grant |
| `POST /api/vault/init` | `{master, surface}` → creates + unlocks; 409 if exists |
| `POST /api/vault/unlock` | `{master, surface}` → 401 `ErrWrongMaster`; grants surface |
| `POST /api/vault/lock` | `{surface}` → drops that grant; **omitted/empty ⇒ locks all surfaces** |
| `GET /api/vault/items?sort=&limit=&offset=` | metadata list (default sort `site`, limit 200 max 1000); 403 when surface not unlocked |
| `GET /api/vault/items/{id}/reveal` | full item; 403 when surface not unlocked |
| `POST /api/vault/items` | **create**; 403 when surface not unlocked |
| `PUT /api/vault/items/{id}` | **update**; 403 when surface not unlocked |
| `DELETE /api/vault/items/{id}` | delete; 403 when surface not unlocked |
| `POST /api/vault/match` | `{url, surface}` → matching metadata; 403 when surface not unlocked |
| `POST /api/vault/change-master` | `{old, new}` → requires **any** live surface grant (normally `settings`); 403 if none |
| `POST /api/vault/generate` | `{length, upper, digits, symbols}` → password (no grant needed) |

### 5.1 Per-surface unlock grants

The handler owns `map[surface]grant` where `surface` is a browser `stateKey`
or the literal `"settings"`. There is **no idle timeout** (per decision);
grants are dropped by:

- explicit `POST /api/vault/lock` for that surface,
- browser-surface close: `handleBrowseRevoke` (the existing
  `POST /api/browse/revoke` handler the SPA calls when a browser tab is
  closed) additionally calls `LockSurface(stateKey)`,
- process exit (the key is memory-only anyway).

Unlock attempts are serialized and lightly throttled (a fixed minimum
interval between failed attempts) on top of Argon2id's own cost, so a stuck
client cannot hammer the KDF. No attempt counters or lockout state are
persisted.

The vault's data key is held while **at least one** grant is live. The
handler reads the requesting `surface` from the JSON body / query. Missing or
unknown surface ⇒ 403 for secret-bearing calls.

**`surface` is client-supplied and is a UX affordance, not a security
boundary** — any authenticated SPA caller could claim any surface id. The real
boundary is the API auth token (untrusted proxied pages are cross-origin and
hold no token). The per-surface model exists so each browser tab prompts once
and closes locked; it does not defend against a compromised SPA.

## 6. Autofill — local (iframe) mode

Extend `internal/browse/capture.js` (injected first in `<head>` of every
local-mode document):

- **Detection:** a password field (`input[type=password]`, visible) plus the
  nearest username field (same `<form>`: first `text`/`email`/`tel` input, or
  the closest preceding text input). Heuristic, no framework coupling.
- **In-field icon:** an absolutely-positioned key button anchored to the
  focused password field. Clicking posts
  `{type:"ocode:browse:request-fill", stateKey}` to the SPA — the icon itself
  never receives secrets.
- **Fill:** on `{type:"ocode:browse:fill-credentials", origin, username, password}`
  from the SPA origin, set both fields via the native value setter and dispatch
  bubbling `input` + `change` events (so React/Vue register the change). The
  SPA posts with `targetOrigin = browseOrigin` and `origin` = the site of the page
  the picker was opened for. capture.js fills **only in the page frame**
  (`isPageFrame()`, see the as-built note below) **and only when `origin` is the
  site the frame is actually showing** (§13.5). The in-field icon is a *hint*
  only: the authoritative fill is always initiated from SPA chrome (toolbar
  button / picker), so a page cannot silently trigger a fill.
- **Capture:** on `submit` of a detected login form (capture phase), send
  `{type:"ocode:browse:credentials-captured", stateKey, username, password}` on the
  private login port the SPA hands each load (§13.5), never a window `postMessage`.
  Capture is **only** on submit (and on the `pagehide`/`beforeunload` that
  follows a successful submit) — never on a bare field `change`, which would
  prompt to save half-typed passwords. The payload intentionally omits any
  page-reported URL/site: the SPA matches and saves against the host the
  **proxy actually fetched** for this surface, never a page-supplied value.

> **As built (page-frame gate).** The design's `window.top === window` gate is
> wrong and is not what shipped. capture.js always runs inside the SPA's iframe,
> so `window.top` is the SPA, and that check made fill, the icon and capture dead
> in real use. Found live; the jsdom tests missed it because jsdom is unframed.
> The as-built gate is `isPageFrame()` = `window.parent !== window && window.parent === window.top`
> (`internal/browse/capture.js`): the page the SPA embeds directly, never a nested
> sub-frame. The Chrome-mode observer (`internal/browse/cdp/vault_observer.go`) runs
> in a real top-level page, so `window.top === window` is correct there.
> Gotcha: `docs/gotchas/capture-js-runs-framed-never-top.md`.

`useBrowserMessages.ts` gains a handler for `request-fill`, gated by the existing
origin + `stateKey` checks. It has no `credentials-captured` case: captures come
only over the private port (§13.5). `BrowserPanel.tsx` takes them from that port, then:

- a captured login → shows a **Save login?** banner (proxy host,
  username, masked password) → `api.vaultCreate`.
- `request-fill` → opens `CredentialPicker` filtered by `api.vaultMatch(url)`
  → on pick, `postMessage(fill-credentials)` to the iframe. If the vault is
  locked, the picker first shows the unlock prompt.

The toolbar **key button** in `AddressBar.tsx` triggers the same picker (and,
in local mode, the same fill message; in Chrome mode, the CDP fill below).

## 7. Autofill — Chrome (external) mode

Chrome renders through a CDP screencast (canvas), so the SPA has no DOM.

- > **As built:** no `Target.Evaluate` wrapper was added. The observer
  > installs itself through a private `vaultCall` helper that issues
  > `Runtime.evaluate` directly (`internal/browse/cdp/vault_observer.go`).
- Add two **dedicated** client messages to `cdpsocket.go` — `{t:"vaultFill",
  username, password}` and `{t:"vaultCollect"}` — handled server-side by
  building a fixed JS IIFE template with the values JSON-encoded. We do **not**
  expose a generic `Runtime.evaluate` passthrough from the SPA: the wire
  surface stays narrow and the SPA cannot execute arbitrary page JS.
- **Observer injection:** at target attach the server calls
  `Page.addScriptToEvaluateOnNewDocument` with a compact observer script
  (same detection/icon logic as `capture.js`). This mirrors the existing
  select-picker injection at `internal/browse/cdp/manager.go:1155`.
- **Capture channel:** the observer calls a bound function registered with
  `Runtime.addBinding("__ocodeVaultCapture")`; the server subscribes to
  `Runtime.bindingCalled` (via `conn.Subscribe`, the established event path)
  and forwards captures to the SPA as a `vaultCaptured` message. The existing
  console handler is not reused (keeps the DevConsole clean). A second binding,
  `__ocodeVaultRequestFill`, carries the in-field icon click (the observer
  cannot reach the SPA directly) so the SPA can open the picker and reply with
  `vaultFill`. **As built, the bindings are not page-callable at all:** they are
  registered with `executionContextName` set to the isolated world `ocode-vault`
  (the login-seed precedent in `internal/browse/cdp/attach_storage.go`), so
  main-world page JS cannot reach them. `handleBindingCalled` in `attach_storage.go`
  is the one `Runtime.bindingCalled` consumer and branches on the binding name;
  vault events are accepted only from a context recorded as `ocode-vault` in the
  main frame. The design's "forgeable" assumption was stronger than needed. The
  server must still resolve the frame/URL from the event's `executionContextId`
  (via `Runtime.executionContextCreated` / `Page.frameNavigated`), never trust
  a URL in the payload, and match/save against the proxy-known host. Bindings
  are registered on **every auto-attached session** (`manager.go` auto-attach),
  and `Runtime.enable` must be active on that session for `bindingCalled` to
  arrive.
- **Current document:** `Page.addScriptToEvaluateOnNewDocument` only affects
  *future* navigations; at attach the server also performs one explicit
  `Runtime.evaluate` to install the observer into the already-loaded document.
- **Fill:** the SPA sends `vaultFill`; the server evaluates the fill IIFE.
- **Save:** the `vaultCaptured` event reaches the SPA, which shows the same
  **Save login?** banner as local mode.

## 8. Settings UI — `VaultForm.tsx`

New settings group `vault` labelled **"Passwords"** in `SettingsPanel.tsx`
(`OCODE_GROUPS` + `renderGroup` switch case). States:

- **No vault:** master password + confirm → `api.vaultInit`.
- **Locked:** master password prompt → `api.vaultUnlock("settings")` + a
  "Forget / Lock" button.
- **Unlocked:** item table (site, username, URL) with add/edit/delete,
  per-row reveal/hide password toggle, copy, password generator
  (length/upper/digits/symbols), and change-master. The add/edit dialog's
  password field also carries a show/hide toggle. `CredentialPicker` is reused
  by the browser surfaces.

## 9. Security properties & threat model

- **At rest:** AES-256-GCM; Argon2id (per-vault random salt) wrapping a random
  data key; one random nonce per item blob; file mode `0600`; atomic writes
  under an OS file lock.
- **Integrity:** each item blob is sealed with its `id` as AAD, so a
  write-access attacker cannot move a credential to another item; the item is
  sealed whole, so fields cannot be swapped.
- **Master password:** never written to disk, never logged, never sent into a
  page/iframe; only over the authenticated local API (or the authenticated
  remote proxy). Zeroing is best-effort (Go strings).
- **Data key:** memory only; zeroed on `Lock`; dropped when the last surface
  grant is released.
- **Untrusted page:** can observe its own filled input values (unavoidable —
  identical to typing) but never receives the master password, and receives
  credentials only after an explicit user click (no auto-fill on load).
- **No local-mode origin isolation:** every proxied site shares one browse
  origin, so page JS in that surface can read filled inputs and can forge
  `request-fill` window messages (harmless: they only open the picker). It can
  no longer forge `credentials-captured`, because captures travel on a private
  port (§13.5). The design therefore (a) matches/saves against the proxy-known
  host, never the page-reported URL, (b) fills only the page frame
  (`isPageFrame()`, §6), (c) posts with `targetOrigin = browseOrigin`, (d) treats
  the in-field icon as a hint whose fill still requires an SPA-chrome click,
  (e) fills only into the site the frame is showing (§13.5), and (f) accepts
  captured logins only over the private port (§13.5).
- **Cross-origin:** all `postMessage` traffic keeps the existing hard origin +
  `stateKey` gates.
- **Wrong password:** GCM tag failure ⇒ generic 401; no oracle beyond
  success/failure.
- **Per-surface grants are UX, not a boundary** (§5.1).
- **No leak to telemetry/logs:** vault request bodies are excluded from the
  debuglog, `/api/logs`, and access logs; captured passwords are never placed
  in browse console/network/POST-body telemetry (the agent can read that);
  no agent tool can reach `/api/vault/*`; reuse the redaction patterns in
  `internal/tui/redaction.go` where values could surface in logs.
  **As built:** the original claim that captured passwords never reach browse
  telemetry is only partly true. Local mode blanks password-field values from
  captured form postData (`requestBodyText` in `internal/browse/capture.js`).
  Chrome-mode CDP postData is **not** redacted yet (TODO). Passwords under 4
  characters are not blanked from local postData either (§13.5).

### Known limitations (accepted)

- **Subdomain over-match:** `MatchForURL` uses exact-host then parent-domain
  suffix matching (no public-suffix list), so a credential for `example.com`
  is offered on `anything.example.com`. This matches normal browser password
  managers; a full eTLD+1 resolver is out of scope.
- **Chrome-mode vault features are local-only in the SPA:** the original claim
  that remote browsing has no CDP target is outdated. Remote hosts can now stream
  Chrome through the main origin (`getBrowseStreamViaMain`). `BrowserPanel.tsx`
  therefore gates every Chrome-mode vault feature on `host === ""` (this machine,
  `vaultOnThisMachine`). A remote host never gets `vaultFill`, because that would
  send plaintext to the remote server.
- **Agent-visible password residuals:** agent reads mask password fields, but a
  few paths still expose them. See §13 "Password masking".

### Non-goals (v1)

OS keychain / biometric unlock, cross-machine sync (the vault is local to the
server the SPA talks to), breach checking, TOTP/2FA generation, browser
extension import/export, per-project vaults.

## 10. Testing

- **Go unit (`internal/vault`)**: init/unlock round-trip; wrong master
  (unwrap tag failure); tamper detection (flip a blob byte); **AAD binding**
  (moving an item's blob to another `id` fails to open); lock zeroes the DK
  and blocks `Reveal`; `ChangeMaster` **re-wraps the DK only** — item blobs
  are byte-identical before/after and the old password no longer unwraps;
  `List` sort/pagination; `MatchForURL` host/path precedence; file mode 0600;
  atomic write; **file lock** (two `Vault` instances serialize).
- **Go handler**: status/init/unlock/lock/items/reveal/create/update/delete/
  match/generate/change-master; 403 when surface not unlocked (items, reveal,
  create, update, delete, match); 401 wrong master; 409 double-init;
  `lock` with no surface clears all grants; `LockSurface` on
  `handleBrowseRevoke`; change-master needs a live grant.
- **Go CDP**: the `vaultFill`/`vaultCollect` templates via the stub chrome,
  including **JSON-escaping of hostile values** (quotes, backslashes,
  `</script>`, newlines) so the built expression cannot break out; binding
  events resolve the frame from `executionContextId`.
- **Web**: `capture.js` fill/collect/detect via the existing jsdom
  `(0,eval)(bundle)` harness (`browseCapture.smoke.test.ts`); capture fires
  only on submit, never on a bare field change; `VaultForm`
  (create/unlock/CRUD/change-master); `CredentialPicker`; `BrowserPanel`
  save-prompt + fill flow; `AddressBar` key button.
- **Gates**: `go build ./...`, `go vet`, `gofmt`, `go test` for touched
  packages; `cd web && bun check . && npm run build && npm test`. (As built, the
  web `typecheck` script is `bun check .`, not `npm run typecheck`.)

## 11. Phasing

Three independently shippable phases (each with its own tests + gates). **All three
are implemented;** the as-built notes are in §13:

1. **Vault core + API + Settings UI** — `internal/vault`, `handler_vault.go`,
   routes, `VaultForm`, `CredentialPicker`. No browser integration; usable as
   a password list immediately.
2. **Local autofill + save** — `capture.js` detection/fill/capture,
   `useBrowserMessages` handlers, `BrowserPanel` save banner + picker,
   `AddressBar` key button (local mode).
3. **Chrome-mode autofill + save** — `Target.Evaluate`, `vaultFill`/
   `vaultCollect`, observer injection + bindings, toolbar/menu save.

## 12. Rollout

Desktop/headless app must be rebuilt to ship the new `capture.js` and
`web/dist`. Existing users see no vault until they create one; the feature is
inert otherwise.

## 13. As built (phases 1–3)

Phases 1–3 are implemented. The corrections above are the authoritative
state; the sections they touch are marked "As built".

### 13.1 Chrome mode

- The bindings `__ocodeVaultCapture` and `__ocodeVaultRequestFill` are
  isolated-world bindings (§7). `handleBindingCalled` is the only
  `Runtime.bindingCalled` consumer on a tab.
- Socket messages (`internal/browse/cdpsocket.go`): client `vaultFill`
  (`username`, `password`) and `vaultCollect`; server `vaultCaptured` and
  `vaultRequestFill`.
- The observer's detection and icon logic duplicates `capture.js`. That is a
  drift risk (TODO).
- Chrome-mode CDP postData is not redacted (TODO, §9).

### 13.2 Local mode

- `capture.js` and `capture_lib.js` URLs carry `?v=<sha256 prefix>`
  (`internal/browse/capture.go`, `contentVersion`). Tab origins keep their port
  across restarts, and the 1h max-age served a stale script after an upgrade
  (reproduced live).
- The page-frame gate is in §6. Gotcha:
  `docs/gotchas/capture-js-runs-framed-never-top.md`.

### 13.3 Password masking in agent reads

- Agent read tools mask password fields as `[password hidden]`, hiding both the
  value and its length.
- Page side: a shim wraps the vendored htrcli bundle `exec`
  (`internal/browse/cdp/pagedom_mask.go`). Never edit `bundle/htrcli-dom.js`.
- Go side: `axNodesFor` (`internal/browse/cdp/pagedom_read.go`) masks AX nodes
  using `DOM.describeNode`. Chrome reports password inputs as plain textboxes
  with bullet values, which leaks the length.
- Server-authored reads run through `cdp.MaskedReadExpression`
  (`internal/server/browser_surfaces.go`).
- **Still unmasked:** screenshots (the bullet count is visible), the
  human-gated `eval` and `cdp` actions, the htr extension transport, and the
  show-password toggle (the input type flips to text).

### 13.4 Verification recipe

- **Local-mode live check.** Open the SPA at `http://127.0.0.1:<vite-port>`, not
  `localhost`. The browse origin is `127.0.0.1` on its own port, so the SPA and
  browse origin must share a site. Otherwise the browse grant cookie is
  third-party and the iframe shows "browse: unauthorized".
- **Real-Chrome Go tests.** `OCODE_CHROME_PATH=<chrome> go test ./internal/browse/cdp/ -run RealChrome`
  (includes `TestVaultObserverRealChrome`).
- **jsdom web tests are unframed by default.** To exercise framed behaviour, use
  the `embedIn(parent, top)` helper in
  `web/src/components/Browser/browseCaptureVault.test.ts`.

### 13.5 Review hardenings

Verified by unit tests and a real-Chrome run; the last two items (fill site check,
private login port) are verified by unit tests only, not yet in a real Chrome run.
Each item is a shipped behaviour, not a plan.

- **Origin-pinned Chrome fill.** The Chrome fill carries the picker page's
  origin. The observer (`internal/browse/cdp/vault_observer.go`) fills only when
  `location.origin` matches that origin, checked in the same synchronous call as
  the fill. An opaque origin (`"null"`) is refused.
- **Live URL recheck.** After the async credential reveal, the SPA re-reads the
  live URL. It refuses to fill if the picker was cancelled in the meantime.
- **http(s) pages only.** A non-http(s) page never opens the picker and never
  stores a capture.
- **Save banner per login.** The save banner is keyed per login. It refuses to
  update an item that belongs to a different username.
- **Open shadow roots.** Open shadow roots are walked (`queryDeep`) when locating
  password and username fields, in both `internal/browse/capture.js` and the
  Chrome observer.
- **Untrusted events ignored.** Both observers ignore untrusted events
  (`isTrusted` false), so a page's synthetic click or submit cannot raise a save
  prompt. A main-world `form.requestSubmit()` still dispatches a trusted submit,
  so page script can still raise one. Tracked as a TODO (`TODO.md`,
  password-vault entry on `requestSubmit()`).
- **Ordered input queue.** `vaultFill` and `vaultCollect` run on the ordered
  user-input queue in `internal/browse/cdpsocket.go`, the same queue as mouse and
  key input.
- **Password masking threshold.** Substring masking of a password needs at least
  4 characters. The agent-read mask (`internal/browse/cdp/pagedom_mask.go`)
  matches a shorter password only as the whole string. The local request-body
  redaction (`redactPasswordValues`, `internal/browse/capture.js`) skips a
  password under 4 characters entirely, with no whole-string match. So a short
  password can still appear in a captured local request body. Open gap.
- **Fill verifies the site it lands in.** Local mode has one browse origin for
  every proxied site, so the origin check alone cannot tell `bank.example` from
  `evil.example`. The picker sends `origin`, the site of the page it was opened
  for (`vaultPageOf(target.url).origin`), and `capture.js` fills only when that
  equals `new URL(originalURL()).origin`, the site the frame shows. A missing or
  non-string `origin`, a route `originalURL()` cannot read, or an unparseable URL
  refuses. Both sides normalise through `URL().origin`, so host case and default
  ports agree. The SPA refuses (`console.warn`, nothing filled) when the picked
  page has no site. Tests: `browseCaptureVault.test.ts` (prefix mode, explicit
  port, default port and host case, a different site on the same route, a missing
  origin), `browseCaptureVaultRoot.test.ts` (root mode), `BrowserPanel.test.tsx`
  (`origin` in the fill message).
- **Captured logins arrive on a private port.** The SPA no longer accepts
  `credentials-captured` from a window `message`, so a page cannot forge a save
  prompt by posting one. On every iframe `load`, `BrowserPanel.tsx` opens a fresh
  `MessageChannel`, keeps `port1` (closing the previous one), and posts
  `{type:"ocode:browse:vault-port", stateKey}` to the page origin (never `"*"`)
  with `port2` transferred. The SPA never accepts a port from the frame. At
  bootstrap, before any page script runs, `capture.js` saves its intrinsics
  (`Reflect.apply`, `MessagePort.prototype.postMessage`, the `MessageEvent`
  getters, `Event.prototype.stopImmediatePropagation`) and registers a
  capture-phase listener. The listener accepts exactly one `vault-port` that comes
  from the SPA window at the SPA origin, for this stateKey, in a page frame, and
  stops that event before any page listener runs. Captures go out through the saved
  `postMessage` on that port, so a page that patches the prototype afterwards does
  not intercept them. A capture made before the port arrives is held and sent once.
  Tests: `browseCaptureVaultPort.test.ts`, `BrowserPanel.test.tsx` (login autofill),
  `useBrowserMessages.vault.test.tsx`.
- **Site pinned at bootstrap (prefix mode).** Every proxied site shares one browse
  origin, so the route is the only thing that tells sites apart, and page script can
  `pushState` its URL onto another site's `/b/` route. `capture.js` reads the route it
  was served for once, at bootstrap (`bootSite`), before page script runs. `fillSiteMatches`
  compares the SPA's claimed origin to `bootSite` and refuses when `bootSite` is empty, never
  re-reading the live location. A captured login carries `site: bootSite`. In
  `BrowserPanel`, a port capture is offered for saving only when `site` equals the origin of
  the panel's current URL; a mismatch or a missing `site` is dropped with a console warning.
  The pushState hint still moves the panel's URL, but it can no longer make a login offered
  against another site. Chrome mode is unaffected: its page origin is the browser's own and
  cannot change under the page, so its captures pass no site. Tests:
  `browseCaptureVault.test.ts` (pushState cases), `browseCaptureVaultBoot.test.ts`,
  `browseCaptureVaultNoRoute.test.ts`, `browseCaptureVaultPort.test.ts`, `BrowserPanel.test.tsx`.
  `originOf` parses with the `URL` constructor saved at bootstrap (`URLCtor`), like the other
  intrinsics, so a page that replaces `window.URL` after bootstrap cannot change what a claim
  parses to (`browseCaptureVault.test.ts`).
