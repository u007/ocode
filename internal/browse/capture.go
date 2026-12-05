package browse

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
)

//go:embed capture.js
var captureJS []byte

//go:embed capture_lib.js
var captureLibJS []byte

// captureJSVersion and captureLibVersion cache-bust the two capture bundles by
// content. A browse tab origin keeps the same 127.0.0.1:<port> across server
// restarts, so a browser can hold a pre-upgrade capture.js for the whole
// max-age window. The URL changes whenever the bytes change, so the max-age is
// safe. The version of capture_lib.js travels in the bootstrap (libV) because
// capture.js builds the lazy library URL from it.
var (
	captureJSVersion  = contentVersion(captureJS)
	captureLibVersion = contentVersion(captureLibJS)
)

// contentVersion is the first 12 hex chars of sha256(b).
func contentVersion(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:12]
}

// injectCapture inserts the bootstrap + capture <script> as the first children
// of <head> so wrapping happens before any page script runs. Falls back to
// before </body>, </html>, or append so capture is never silently skipped.
//
// basePath is the mount prefix the origin is served under ("" = root-mounted).
// The capture script is fetched by an absolute root-relative path, so a
// non-root mount MUST prefix it or the browser fetches the WRONG origin's
// capture bundle. See basepath.go.
func injectCapture(html []byte, t target, spaOrigin string, basePath string) []byte {
	// json.Marshal of a plain string cannot fail; err intentionally not logged.
	sk, _ := json.Marshal(t.StateKey)
	so, _ := json.Marshal(spaOrigin)
	var b strings.Builder
	b.WriteString("<script>window.__OCODE_BROWSE__={stateKey:")
	b.Write(sk)
	b.WriteString(",spaOrigin:")
	b.Write(so)
	// Hex digits only, so no JSON escaping is needed.
	b.WriteString(`,libV:"` + captureLibVersion + `"`)
	if t.RootMounted {
		// Root mode: the script needs the binding to tell same-upstream URLs
		// (routable by path) from foreign ones. Prefix mode omits these.
		bScheme, bHost := t.binding()
		sc, _ := json.Marshal(bScheme)
		sh, _ := json.Marshal(bHost)
		b.WriteString(",rootMode:true,scheme:")
		b.Write(sc)
		b.WriteString(",host:")
		b.Write(sh)
	}
	b.WriteString("};</script>")
	b.WriteString(`<script src="` + withBasePath(basePath, "/__ocode_capture.js") + "?v=" + captureJSVersion + `"></script>`)
	snippet := []byte(b.String())

	lower := bytes.ToLower(html)
	// Prefer insertion as the FIRST child of <head> (spec § capture script):
	// wrapping must precede inline <body> scripts that a deferred parser may
	// execute before the trailing </head> insert point is reached.
	head := bytes.Index(lower, []byte("<head>"))
	if head == -1 {
		if i := bytes.Index(lower, []byte("<head")); i != -1 {
			if end := bytes.IndexByte(html[i:], '>'); end != -1 && end < len(html)-i {
				// Only treat it as the open tag when it terminates (avoids a
				// bogus match on "<headless-thing").
				head = i + end + 1
			}
		}
	}
	if head != -1 {
		at := head
		if bytes.Equal(lower[head:head+6], []byte("<head>")) {
			at = head + len("<head>")
		}
		return concat(html[:at], snippet, html[at:])
	}
	if i := bytes.Index(lower, []byte("</head>")); i != -1 {
		return concat(html[:i], snippet, html[i:])
	}
	if i := bytes.Index(lower, []byte("<body")); i != -1 {
		return concat(html[:i], snippet, html[i:])
	}
	if i := bytes.Index(lower, []byte("<html")); i != -1 {
		if end := bytes.IndexByte(html[i:], '>'); end != -1 {
			at := i + end + 1
			return concat(html[:at], snippet, html[at:])
		}
	}
	return concat(html, snippet, nil)
}

func concat(a, b, c []byte) []byte {
	out := make([]byte, 0, len(a)+len(b)+len(c))
	out = append(out, a...)
	out = append(out, b...)
	out = append(out, c...)
	return out
}

// serveCapture returns the embedded capture bundle from the browse origin.
// It carries no secrets — the per-panel identity lives in the inline bootstrap
// and the HttpOnly cookie — so it is served unauthenticated for cacheability.
func (s *Server) serveCapture(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	if _, err := w.Write(captureJS); err != nil {
		s.log.Printf("browse: serve capture bundle: %v", err)
	}
}

// serveCaptureLib returns the vendored html-to-image bundle. capture.js loads
// it lazily (only for a local-mode annotation screenshot), so it is a separate
// request rather than part of the always-injected bundle. Like capture.js it
// carries no secrets and is served unauthenticated for cacheability.
func (s *Server) serveCaptureLib(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	if _, err := w.Write(captureLibJS); err != nil {
		s.log.Printf("browse: serve capture lib: %v", err)
	}
}
