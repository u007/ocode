package cdp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// passwordMask is what an agent-facing read returns in place of a password
// field's value. It is a fixed string, not bullets: Chrome's own bullets have
// one per character, which would leak the length.
const passwordMask = "[password hidden]"

// passwordMaskJS is passwordMask as a JavaScript string literal for the shims.
var passwordMaskJS = mustJSONString(passwordMask)

func mustJSONString(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		// A string always marshals; this keeps the shims' literal well-formed.
		panic(err)
	}
	return string(b)
}

// maskHelpersJS is the page-side masking logic, shared by the DOM-bundle shim
// and the read expressions. It declares MASK, liveNeedles (the password values
// in the document, raw and HTML-escaped, as substrings to replace) and
// maskValue (rewrites a JSON-like result). It is spliced into a function body,
// so it declares no globals.
//
// A page can copy the live value into the value attribute (React's controlled
// inputs do), so the escaped forms serialised HTML carries are masked too: text
// escapes &, <, >; attributes also escape ". Any password input's text, value
// and value attribute are masked directly, whatever the value.
const maskHelpersJS = `
  const MASK = __MASK__;
  const typeOf = (el) => String(el.getAttribute("type") || "").trim().toLowerCase();
  const escapeText = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
  const escapeAttr = (s) => escapeText(s).replace(/"/g, "&quot;");
  // Every input in the document and in every open shadow root beneath it. A
  // document query stops at a shadow boundary, so a password field inside a
  // shadow root would otherwise be missing from the needles.
  const allInputs = () => {
    const out = [];
    const walk = (root) => {
      for (const el of root.querySelectorAll("input")) out.push(el);
      for (const host of root.querySelectorAll("*")) if (host.shadowRoot) walk(host.shadowRoot);
    };
    walk(document);
    return out;
  };
  // A substring needle shorter than this would mask every occurrence of those
  // characters in every read. A shorter value is matched only as a whole string
  // (maskValue): that masks a bare value read of the field, which carries no
  // object for isPasswordInfo to key on, without masking unrelated text.
  const NEEDLE_MIN = 4;
  const liveNeedles = () => {
    const out = [];
    for (const el of allInputs()) {
      if (typeOf(el) !== "password" || el.value === "") continue;
      // The length floor is the raw value's: an escaped form of a short value is
      // not a substring needle, only the raw value is kept for a whole-string match.
      const forms = el.value.length < NEEDLE_MIN ? [el.value] : [el.value, escapeText(el.value), escapeAttr(el.value)];
      for (const v of forms) {
        if (out.indexOf(v) === -1) out.push(v);
      }
    }
    return out.sort((a, b) => b.length - a.length);
  };
  // A password input's value attribute, as serialised markup carries it (a page
  // mirrors the live value into the attribute). Masked in any string result, so a
  // short value copied into markup is masked even though it is no needle.
  const maskPasswordTags = (s) => s.replace(/<input\b[^>]*>/gi, (tag) =>
    /\btype\s*=\s*["']?\s*password\b/i.test(tag) ? tag.replace(/\svalue\s*=\s*(?:"[^"]*"|'[^']*'|[^\s>]*)/i, ' value="' + MASK + '"') : tag);
  const isPasswordInfo = (o) => String(o.tag || "").toLowerCase() === "input" && String(o.type || "").trim().toLowerCase() === "password";
  const maskValue = (v, ns) => {
    if (typeof v === "string") {
      let out = v;
      for (const n of ns) {
        if (n.length < NEEDLE_MIN) {
          if (v === n) return MASK;
          continue;
        }
        if (out.indexOf(n) !== -1) out = out.split(n).join(MASK);
      }
      return maskPasswordTags(out);
    }
    if (Array.isArray(v)) return v.map((x) => maskValue(x, ns));
    if (v === null || typeof v !== "object") return v;
    const pw = isPasswordInfo(v);
    const out = {};
    for (const key of Object.keys(v)) {
      const x = v[key];
      if (pw && (key === "value" || key === "text") && typeof x === "string" && x !== "") {
        out[key] = MASK;
      } else if (pw && key === "attributes" && x && typeof x === "object" && typeof x.value === "string" && x.value !== "") {
        out[key] = Object.assign({}, maskValue(x, ns), { value: MASK });
      } else {
        out[key] = maskValue(x, ns);
      }
    }
    return out;
  };
`

// domMaskShimSrc runs after the vendored DOM bundle in the same realm. It wraps
// window.__htrcliDom.exec, the one entry point every DOM-bundle read goes
// through (find, getValue, getText, getHTML, getAttribute, snapshot, ...), and
// rewrites the result with maskValue. The vendored bundle is not edited, and
// HTMLInputElement is not patched, so page scripts still see the real value.
const domMaskShimSrc = `(function () {
  "use strict";
` + maskHelpersJS + `
  const dom = window.__htrcliDom;
  if (!dom || typeof dom.exec !== "function" || dom.__ocodeMasked) return;
  const inner = dom.exec;
  dom.exec = async function (command) {
    const before = liveNeedles();
    const result = await inner.call(this, command);
    return maskValue(result, before.concat(liveNeedles()));
  };
  dom.__ocodeMasked = true;
})();`

// MaskedReadExpression wraps a read expression the agent's read actions run in
// the main document (value, attr, html, find_all, extract, ...) so its result
// goes through the same masking as the DOM bundle. expr must be one JavaScript
// expression.
func MaskedReadExpression(expr string) string {
	return "(function () {\n\"use strict\";\n" + shimWithMask(maskHelpersJS) +
		"\n  const before = liveNeedles();\n  const result = (" + expr + ");\n  return maskValue(result, before.concat(liveNeedles()));\n})()"
}

// formKitMaskShimSrc runs after the form kit. It masks readField for a password
// field and adds passwordState, which reports what a fill or type did to a
// password field without returning the value: the length, whether it contains
// the text, and whether it equals the text. Go uses those booleans to verify a
// write, and the value itself never leaves the page.
const formKitMaskShimSrc = `(function () {
  "use strict";
  const MASK = __MASK__;
  const kit = window.__htrcliFormKit;
  if (!kit || typeof kit !== "object" || kit.__ocodeMasked) return;
  const typeOf = (el) => String(el.getAttribute("type") || "").trim().toLowerCase();
  // passwordAt resolves path the way the kit's readField does (kit.el, a document
  // query), so the mask and the read always name the same element. The kit cannot
  // address an element inside a shadow root, so such a field is never read or
  // written through a path; a missing or unaddressable path is null, not a guess.
  const passwordAt = (path) => {
    let el = null;
    try { el = kit.el(path); } catch (e) { el = null; }
    return el && el instanceof HTMLInputElement && typeOf(el) === "password" ? el : null;
  };
  const innerRead = kit.readField;
  kit.readField = function (path, kind) {
    const out = innerRead.call(this, path, kind);
    if (kind === "text" && out !== "" && passwordAt(path)) return MASK;
    return out;
  };
  kit.passwordState = function (path, text) {
    const el = passwordAt(path);
    if (!el) throw new Error("not a password field: " + path);
    const v = el.value;
    return { length: v.length, has: v.indexOf(text) !== -1, eq: v === text };
  };
  kit.__ocodeMasked = true;
})();`

func shimWithMask(src string) string {
	return strings.ReplaceAll(src, "__MASK__", passwordMaskJS)
}

// domBundleWithMask is the vendored DOM bundle followed by the mask shim. It is
// installed as one script per realm.
func domBundleWithMask() string {
	return domBundleSrc + "\n" + shimWithMask(domMaskShimSrc)
}

// formKitWithMask is the form kit followed by its mask shim. The semicolon
// after the parenthesised assignment keeps the shim from being parsed as a call
// on it.
func formKitWithMask() string {
	return "window.__htrcliFormKit = (\n" + strings.TrimRight(strings.TrimSpace(formKitSrc), ";") + "\n);\n" + shimWithMask(formKitMaskShimSrc)
}

// passwordState is what the form kit's passwordState reports about a password
// field. It carries no value.
type passwordState struct {
	Length int  `json:"length"`
	Has    bool `json:"has"`
	Eq     bool `json:"eq"`
}

// passwordState asks the page about a password field's value against text.
func (t *Target) passwordState(ctx context.Context, contextID int64, path, text string) (passwordState, error) {
	raw, err := t.callKitIn(ctx, contextID, "passwordState", path, text)
	if err != nil {
		return passwordState{}, err
	}
	var st passwordState
	if err := json.Unmarshal(raw, &st); err != nil {
		return passwordState{}, fmt.Errorf("decoding password state: %w", err)
	}
	return st, nil
}

// isPasswordProbe reports whether a probed element is an <input type=password>.
// The probe reads the type attribute, lowercased, as the page shims do.
func isPasswordProbe(p elementProbe) bool {
	return p.Tag == "input" && p.Type == "password"
}

// attrsSayPassword reports whether a DOM.describeNode attribute list (flat
// name, value pairs) names type=password.
func attrsSayPassword(attrs []string) bool {
	for i := 0; i+1 < len(attrs); i += 2 {
		if strings.EqualFold(attrs[i], "type") && strings.EqualFold(strings.TrimSpace(attrs[i+1]), "password") {
			return true
		}
	}
	return false
}

// maskPasswordNodes replaces the value of every textbox in nodes that holds one
// and that isPassword reports as a password field. The text of such a textbox
// is its child node (Chrome's bullets), so the children are dropped as well. A
// textbox with no backend node cannot be checked, so it is masked: unknown is
// treated as a password.
func maskPasswordNodes(nodes []axNode, isPassword func(backendID int64) bool) {
	for i := range nodes {
		n := &nodes[i]
		if axString(n.Role) != "textbox" || axString(n.Value) == "" {
			continue
		}
		if n.BackendDOMNodeID != 0 && !isPassword(n.BackendDOMNodeID) {
			continue
		}
		n.Value = axValue{Value: passwordMask}
		n.ChildIDs = nil
	}
}

// maskPasswordAX masks the password fields in an accessibility tree. Chrome
// reports a password field as an ordinary textbox (editable=plaintext), with
// its value and its bullets, so the field type is read from the DOM node.
func (t *Target) maskPasswordAX(ctx context.Context, nodes []axNode) {
	maskPasswordNodes(nodes, func(backendID int64) bool {
		var res struct {
			Node struct {
				Attributes []string `json:"attributes"`
			} `json:"node"`
		}
		if err := t.conn.Call(ctx, t.sessionID, "DOM.describeNode", map[string]any{"backendNodeId": backendID, "depth": 0}, &res); err != nil {
			return true
		}
		return attrsSayPassword(res.Node.Attributes)
	})
}
