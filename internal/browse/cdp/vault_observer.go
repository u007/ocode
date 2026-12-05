package cdp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// Chrome-mode password autofill (spec §7). The observer runs in an isolated
// world, so page JavaScript cannot see its globals or call its bindings. It
// reports through two bindings that exist only in that world. The server
// trusts a report only when it comes from the top frame's vault world, and
// the SPA never receives a page-chosen URL.
const (
	// vaultWorldName is the isolated world the observer runs in.
	vaultWorldName = "ocode-vault"
	// vaultCaptureBinding carries a submitted login: JSON {username, password}.
	vaultCaptureBinding = "__ocodeVaultCapture"
	// vaultRequestFillBinding carries the in-field key icon click. Its payload
	// is ignored: it only asks the SPA to open the picker.
	vaultRequestFillBinding = "__ocodeVaultRequestFill"
	// vaultObserverAPI is the observer's fill/collect object in the vault world.
	vaultObserverAPI = "globalThis.__ocodeVaultObserver"
	// vaultPayloadMax bounds one capture report.
	vaultPayloadMax = 64 << 10
	// vaultCallTimeout bounds one vault-related CDP call.
	vaultCallTimeout = 5 * time.Second
)

var errVaultNotReady = errors.New("vault autofill is not ready in this tab")

// VaultSink is implemented by a frame sink that can carry vault events to the
// SPA. Optional, like FileChooserSink: a sink without it drops them.
type VaultSink interface {
	VaultCaptured(username, password string)
	VaultRequestFill()
}

// vaultObserverSource is the observer injected into the vault world. It is a
// Go constant, not a go:embed file, so it needs no extra tracked file. It must
// stay free of backticks, since it is a raw string literal.
//
// Detection, icon, fill and capture follow internal/browse/capture.js (the
// local-mode observer), which runs in the page's main world and reports via
// postMessage. This copy runs in the isolated world and reports via bindings.
// The top frame only. The API is published once, on a non-writable global
// that page code cannot reach.
const vaultObserverSource = `(function () {
  if (window.top !== window) return;
  if (Object.prototype.hasOwnProperty.call(globalThis, "__ocodeVaultObserver")) return;

  var TEXT_LIKE = { text: true, email: true, tel: true };
  var CAPTURE_DEDUPE_MS = 5000;
  var lastCapture = { key: "", at: 0 };
  var iconHost = null;
  var iconTarget = null;
  var iconHideTimer = null;
  var ICON_SIZE = 20;
  var ICON_INSET = 4;
  var ICON_STYLE = "button{position:absolute;left:0;top:0;width:20px;height:20px;margin:0;padding:0;border:0;border-radius:4px;background:#2563eb;color:#fff;cursor:pointer;display:flex;align-items:center;justify-content:center;}svg{pointer-events:none;}";
  var ICON_KEY_PATH = "M7 14a5 5 0 1 1 4.9-6H22v3h-2v2h-2v-2h-2.1A5 5 0 0 1 7 14zm0-3a2 2 0 1 0 0-4 2 2 0 0 0 0 4z";

  function bindingFn(name) {
    var f = globalThis[name];
    return typeof f === "function" ? f : null;
  }

  function isShown(el) {
    for (var n = el; n && n.nodeType === 1; n = n.parentElement) {
      if (n.hidden) return false;
      var cs = window.getComputedStyle(n);
      if (cs.display === "none" || cs.visibility === "hidden") return false;
    }
    return true;
  }

  function isTextLike(el) {
    return el.tagName === "INPUT" && TEXT_LIKE[el.type] === true;
  }

  // Every element matching selector in the document and in every open shadow
  // root beneath it. A document query stops at a shadow boundary.
  function queryDeep(selector) {
    var out = [];
    (function walk(root) {
      var found = root.querySelectorAll(selector);
      for (var i = 0; i < found.length; i++) out.push(found[i]);
      var hosts = root.querySelectorAll("*");
      for (var j = 0; j < hosts.length; j++) {
        if (hosts[j].shadowRoot) walk(hosts[j].shadowRoot);
      }
    })(document);
    return out;
  }

  // The element an event came from. e.target is retargeted to a shadow host,
  // but composedPath()[0] keeps the input inside an open shadow root.
  function eventTarget(e) {
    var path = typeof e.composedPath === "function" ? e.composedPath() : null;
    return path && path.length ? path[0] : e.target;
  }

  // The focused element, looking into open shadow roots.
  function deepActiveElement() {
    var a = document.activeElement;
    while (a && a.shadowRoot && a.shadowRoot.activeElement) a = a.shadowRoot.activeElement;
    return a;
  }

  function passwordFields(scope) {
    var out = [];
    var all = queryDeep('input[type="password"]');
    for (var i = 0; i < all.length; i++) {
      if (scope && scope !== document && !scope.contains(all[i])) continue;
      if (isShown(all[i])) out.push(all[i]);
    }
    return out;
  }

  function usernameFor(pw) {
    if (pw.form) {
      var inForm = pw.form.querySelectorAll("input");
      for (var i = 0; i < inForm.length; i++) {
        if (inForm[i] !== pw && isTextLike(inForm[i]) && isShown(inForm[i])) return inForm[i];
      }
    }
    // The password's own tree (a shadow root, or the document), so an input in a
    // shadow root is found in document order too.
    var root = pw.getRootNode ? pw.getRootNode() : document;
    var all = root.querySelectorAll("input");
    var idx = Array.prototype.indexOf.call(all, pw);
    for (var j = idx - 1; j >= 0; j--) {
      if (isTextLike(all[j]) && isShown(all[j])) return all[j];
    }
    return null;
  }

  function loginFor(el) {
    if (!el || el.tagName !== "INPUT") return null;
    if (el.type === "password") return isShown(el) ? { password: el, username: usernameFor(el) } : null;
    if (!isTextLike(el)) return null;
    var pws = passwordFields(null);
    for (var i = 0; i < pws.length; i++) {
      if (usernameFor(pws[i]) === el) return { password: pws[i], username: el };
    }
    return null;
  }

  function activeLogin() {
    var fromFocus = loginFor(deepActiveElement());
    if (fromFocus) return fromFocus;
    var pws = passwordFields(null);
    return pws.length ? { password: pws[0], username: usernameFor(pws[0]) } : null;
  }

  // The native setter bypasses a framework's value tracker, so React or Vue
  // see the change when the bubbling input and change events fire.
  function setFieldValue(el, value) {
    var setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set;
    setter.call(el, value);
    el.dispatchEvent(new Event("input", { bubbles: true }));
    el.dispatchEvent(new Event("change", { bubbles: true }));
  }

  // The API the server calls. It throws with a fixed message when there is no
  // login to fill, so no page text reaches the error the server returns.
  // The origin check and the writes are one synchronous call, so the page cannot
  // move to another origin between the check and the fill. An opaque origin
  // ("null": about:blank, sandboxed or data: pages) never matches a saved login,
  // so it is refused outright. A refusal returns a fixed reply, not an error.
  function fillFromApi(username, password, origin) {
    if (typeof password !== "string" || password === "") throw new Error("no password to fill");
    if (typeof origin !== "string" || origin === "" || origin === "null" || origin !== location.origin) {
      return { filled: false, refused: "origin" };
    }
    var login = activeLogin();
    if (!login || !login.password) throw new Error("no login form on this page");
    if (login.username && typeof username === "string" && username !== "") setFieldValue(login.username, username);
    setFieldValue(login.password, password);
    return { filled: true };
  }

  function collectFromApi() {
    var login = activeLogin();
    if (!login || !login.password) return { username: "", password: "" };
    return {
      username: login.username ? String(login.username.value || "") : "",
      password: String(login.password.value || "")
    };
  }

  // A submitted login. The same pair is not reported again within
  // CAPTURE_DEDUPE_MS, so a form whose click and submit both fire yields one
  // save prompt.
  function captureLogin(scope) {
    var pws = passwordFields(scope);
    var pw = null;
    for (var i = 0; i < pws.length; i++) {
      if (pws[i].value !== "") { pw = pws[i]; break; }
    }
    if (!pw) return;
    var user = usernameFor(pw);
    var username = user ? String(user.value || "") : "";
    var password = String(pw.value);
    var key = username + "\u0000" + password;
    var now = Date.now();
    if (key === lastCapture.key && now - lastCapture.at < CAPTURE_DEDUPE_MS) return;
    lastCapture = { key: key, at: now };
    var report = bindingFn("__ocodeVaultCapture");
    if (report) report(JSON.stringify({ username: username, password: password }));
  }

  // The icon lives in a closed shadow root, so page CSS and script cannot
  // reach it. It is created once and then only shown or hidden.
  function ensureIcon() {
    if (!document.body) return null;
    if (iconHost) {
      if (iconHost.parentNode !== document.body) document.body.appendChild(iconHost);
      return iconHost;
    }
    var host = document.createElement("div");
    host.setAttribute("data-ocode-vault", "");
    host.style.cssText = "position:fixed;left:0;top:0;width:0;height:0;margin:0;padding:0;border:0;overflow:visible;z-index:2147483647;display:none;";
    var root = host.attachShadow({ mode: "closed" });
    var style = document.createElement("style");
    style.textContent = ICON_STYLE;
    var btn = document.createElement("button");
    btn.type = "button";
    btn.title = "Fill from saved login";
    btn.setAttribute("aria-label", "Fill from saved login");
    var svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("width", "14");
    svg.setAttribute("height", "14");
    svg.setAttribute("aria-hidden", "true");
    var path = document.createElementNS("http://www.w3.org/2000/svg", "path");
    path.setAttribute("fill", "currentColor");
    path.setAttribute("d", ICON_KEY_PATH);
    svg.appendChild(path);
    btn.appendChild(svg);
    // A press must not take focus from the field, or the blur hides the icon
    // before its click lands.
    btn.addEventListener("mousedown", function (e) { e.preventDefault(); });
    btn.addEventListener("click", function (e) {
      // Page script can dispatch a click; only the user's own click opens the picker.
      if (!e.isTrusted) return;
      e.preventDefault();
      var req = bindingFn("__ocodeVaultRequestFill");
      if (req) req("{}");
    });
    root.appendChild(style);
    root.appendChild(btn);
    document.body.appendChild(host);
    iconHost = host;
    return host;
  }

  function placeIcon() {
    if (!iconHost || !iconTarget) return;
    var r = iconTarget.getBoundingClientRect();
    iconHost.style.left = Math.round(r.right - ICON_SIZE - ICON_INSET) + "px";
    iconHost.style.top = Math.round(r.top + (r.height - ICON_SIZE) / 2) + "px";
    iconHost.style.display = "block";
  }

  function hideIcon() {
    clearTimeout(iconHideTimer);
    iconTarget = null;
    if (iconHost) iconHost.style.display = "none";
  }

  function showIconFor(el) {
    if (!loginFor(el) || !ensureIcon()) return;
    clearTimeout(iconHideTimer);
    iconTarget = el;
    placeIcon();
  }

  document.addEventListener("focusin", function (e) { showIconFor(eventTarget(e)); }, true);
  document.addEventListener("focusout", function (e) {
    if (!iconTarget || eventTarget(e) !== iconTarget) return;
    clearTimeout(iconHideTimer);
    iconHideTimer = setTimeout(hideIcon, 150);
  }, true);
  window.addEventListener("scroll", placeIcon, true);
  window.addEventListener("resize", placeIcon);
  window.addEventListener("pagehide", hideIcon);

  // Only the user's own submit and click capture a login. Page script can
  // dispatch a synthetic event (isTrusted false); it must not produce a save
  // prompt. The check is here, before anything is read from the page.
  document.addEventListener("submit", function (e) {
    if (!e.isTrusted) return;
    captureLogin(e.target);
  }, true);
  document.addEventListener("click", function (e) {
    if (!e.isTrusted) return;
    var t = eventTarget(e);
    var btn = t && t.closest ? t.closest('button, input[type="submit"]') : null;
    if (!btn) return;
    captureLogin(btn.form || document);
  }, true);

  Object.defineProperty(globalThis, "__ocodeVaultObserver", {
    value: Object.freeze({ fill: fillFromApi, collect: collectFromApi })
  });
})();`

// registerVaultObserver installs the observer on one page session. Bindings
// come first, so a world created below already has them. The script is then
// added for future documents, and the current document gets it through one
// explicit isolated world. A failure leaves the tab working with no vault
// capture, so the caller logs it and does not close the tab.
func (m *Manager) registerVaultObserver(ctx context.Context, conn *Conn, sessionID string) error {
	for _, name := range []string{vaultCaptureBinding, vaultRequestFillBinding} {
		if err := vaultCall(ctx, conn, sessionID, "Runtime.addBinding", map[string]string{
			"name":                 name,
			"executionContextName": vaultWorldName,
		}, nil); err != nil {
			return err
		}
	}
	if err := vaultCall(ctx, conn, sessionID, "Page.addScriptToEvaluateOnNewDocument", map[string]any{
		"source":    vaultObserverSource,
		"worldName": vaultWorldName,
	}, nil); err != nil {
		return err
	}
	var tree struct {
		FrameTree struct {
			Frame struct {
				ID string `json:"id"`
			} `json:"frame"`
		} `json:"frameTree"`
	}
	if err := vaultCall(ctx, conn, sessionID, "Page.getFrameTree", nil, &tree); err != nil {
		return err
	}
	frameID := tree.FrameTree.Frame.ID
	if frameID == "" {
		return nil
	}
	var world struct {
		ExecutionContextID int64 `json:"executionContextId"`
	}
	if err := vaultCall(ctx, conn, sessionID, "Page.createIsolatedWorld", map[string]any{
		"frameId":   frameID,
		"worldName": vaultWorldName,
	}, &world); err != nil {
		return err
	}
	// Never evaluate into the default world: a 0 context id would run the
	// observer in page JavaScript's realm.
	if world.ExecutionContextID == 0 {
		return errors.New("browser returned no vault world context")
	}
	var res struct {
		ExceptionDetails json.RawMessage `json:"exceptionDetails"`
	}
	if err := vaultCall(ctx, conn, sessionID, "Runtime.evaluate", map[string]any{
		"expression":    vaultObserverSource,
		"contextId":     world.ExecutionContextID,
		"returnByValue": true,
	}, &res); err != nil {
		return err
	}
	// The exception text is page-visible, so only its presence is reported.
	if len(res.ExceptionDetails) > 0 && string(res.ExceptionDetails) != "null" {
		return errors.New("vault observer threw on the current document")
	}
	return nil
}

// installVaultObserver is registerVaultObserver for a tab that is still
// usable without it. A failure costs that tab its vault capture only, so it is
// logged and the tab stays open. The error text comes from the browser, never
// from the page.
func (m *Manager) installVaultObserver(ctx context.Context, conn *Conn, sessionID string) {
	if err := m.registerVaultObserver(ctx, conn, sessionID); err != nil && m.opts.Log != nil {
		m.opts.Log.Printf("browse: vault autofill observer not installed on a tab: %v", err)
	}
}

func vaultCall(ctx context.Context, conn *Conn, sessionID, method string, params any, out any) error {
	cctx, cancel := context.WithTimeout(ctx, vaultCallTimeout)
	defer cancel()
	return conn.Call(cctx, sessionID, method, params, out)
}

// vaultTopFrameContext reports whether contextID is the vault world of the top
// frame. A context not yet announced, or announced for another frame or world,
// is not. So is every context while the top frame is not known.
func (t *Target) vaultTopFrameContext(contextID int64) bool {
	meta, ok := t.frameCtx.metaOf(contextID)
	if !ok || meta.name != vaultWorldName {
		return false
	}
	t.mu.Lock()
	top := t.mainFrameID
	t.mu.Unlock()
	return top != "" && meta.frameID == top
}

// vaultWorldContext returns the execution context of the top frame's vault
// world, the only realm the fill and collect calls run in.
func (t *Target) vaultWorldContext() (int64, error) {
	t.mu.Lock()
	top := t.mainFrameID
	t.mu.Unlock()
	if top == "" {
		return 0, errVaultNotReady
	}
	id, ok := t.frameCtx.isolatedIn(top, vaultWorldName)
	if !ok {
		return 0, errVaultNotReady
	}
	return id, nil
}

// handleVaultBinding routes one vault binding. A binding from any context that
// is not the top frame's vault world is dropped, and the drop logs no payload.
func (t *Target) handleVaultBinding(name, payload string, contextID int64) {
	if !t.vaultTopFrameContext(contextID) {
		t.vaultLogf("dropped a %s binding from a context that is not the top frame's vault world", name)
		return
	}
	t.mu.Lock()
	sink := t.sink
	t.mu.Unlock()
	vs, ok := sink.(VaultSink)
	if !ok {
		return
	}
	switch name {
	case vaultRequestFillBinding:
		vs.VaultRequestFill()
	case vaultCaptureBinding:
		user, pass, ok := parseVaultCapture(payload)
		if !ok {
			t.vaultLogf("dropped a malformed or empty vault capture")
			return
		}
		vs.VaultCaptured(user, pass)
	}
}

func (t *Target) vaultLogf(format string, args ...any) {
	if t.manager != nil && t.manager.opts.Log != nil {
		t.manager.opts.Log.Printf("browse cdp: "+format, args...)
	}
}

// parseVaultCapture decodes the observer's capture report strictly. Both keys
// must be strings, no other key is allowed, and the password must not be
// empty. The payload is never echoed into an error, since it holds the
// password.
func parseVaultCapture(payload string) (username, password string, ok bool) {
	if payload == "" || len(payload) > vaultPayloadMax {
		return "", "", false
	}
	dec := json.NewDecoder(strings.NewReader(payload))
	dec.DisallowUnknownFields()
	var v struct {
		Username *string `json:"username"`
		Password *string `json:"password"`
	}
	if err := dec.Decode(&v); err != nil {
		return "", "", false
	}
	if _, err := dec.Token(); err != io.EOF {
		return "", "", false
	}
	if v.Username == nil || v.Password == nil || *v.Password == "" {
		return "", "", false
	}
	return *v.Username, *v.Password, true
}

// ErrVaultOriginMismatch is returned by VaultFill when the page is not the origin
// the user opened the picker for (or the origin is empty or opaque). Nothing is
// filled. Its text is fixed and carries no page content.
var ErrVaultOriginMismatch = errors.New("vault fill refused: the page origin does not match the request")

// VaultFill fills the top frame's login with username (when non-empty) and
// password, but only while the page's origin is origin (scheme://host[:port]).
// The comparison runs inside the observer, in the same call as the writes, so
// there is no window between checking the origin and filling. The values are
// passed as JSON arguments to a fixed observer function, so they are never
// spliced into the source. A page with no login form is an error.
func (t *Target) VaultFill(ctx context.Context, username, password, origin string) error {
	if password == "" {
		return errors.New("vault fill: password is empty")
	}
	if origin == "" {
		return ErrVaultOriginMismatch
	}
	ctxID, err := t.vaultWorldContext()
	if err != nil {
		return err
	}
	raw, err := t.runScopedIn(ctx, ctxID, vaultObserverAPI+".fill", username, password, origin)
	if err != nil {
		return fmt.Errorf("vault fill: %w", err)
	}
	var reply struct {
		Filled  bool   `json:"filled"`
		Refused string `json:"refused"`
	}
	if err := json.Unmarshal(raw, &reply); err != nil {
		return errors.New("vault fill: unexpected reply from the page")
	}
	if reply.Refused == "origin" {
		return ErrVaultOriginMismatch
	}
	if !reply.Filled {
		return errors.New("vault fill: the page did not confirm the fill")
	}
	return nil
}

// VaultCollect reads the top frame's current login values. The caller decides
// whether a password is worth sending on.
func (t *Target) VaultCollect(ctx context.Context) (username, password string, err error) {
	ctxID, err := t.vaultWorldContext()
	if err != nil {
		return "", "", err
	}
	raw, err := t.runScopedIn(ctx, ctxID, vaultObserverAPI+".collect")
	if err != nil {
		return "", "", fmt.Errorf("vault collect: %w", err)
	}
	var v struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		// The decoder's message could quote the value, so none of it is kept.
		return "", "", errors.New("vault collect: unexpected reply from the page")
	}
	return v.Username, v.Password, nil
}
