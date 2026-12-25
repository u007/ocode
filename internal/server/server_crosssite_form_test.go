package server

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// TestCORSCrossSiteFormPostRefused pins the refusal of a cross-site HTML form
// post to /api/. The route is reached through serveHandler, so the test covers
// the real boundary (gzip, then corsMiddleware, then the mux).
func TestCORSCrossSiteFormPostRefused(t *testing.T) {
	var logs bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(prev) })

	srv := New("127.0.0.1:0", "", "", nil)
	var hits atomic.Int32
	srv.mux.HandleFunc("/api/form-target", func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	})
	h := srv.serveHandler()

	do := func(method string, headers map[string]string) int {
		t.Helper()
		req := httptest.NewRequest(method, "/api/form-target", nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		return res.Code
	}

	navigate := func(site string) map[string]string {
		return map[string]string{"Sec-Fetch-Mode": "navigate", "Sec-Fetch-Dest": "document", "Sec-Fetch-Site": site}
	}

	// Refused: a state-changing top-level navigation from another site, for
	// every method that is not GET, HEAD or OPTIONS. The handler must not run.
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		logs.Reset()
		before := hits.Load()
		if got := do(method, navigate("cross-site")); got != http.StatusForbidden {
			t.Fatalf("cross-site %s navigation: status %d, want 403", method, got)
		}
		if n := hits.Load() - before; n != 0 {
			t.Fatalf("cross-site %s navigation reached the handler %d time(s)", method, n)
		}
		want := `api: refused cross-site form submission: method=` + method + ` path="/api/form-target"`
		if !strings.Contains(logs.String(), want) {
			t.Fatalf("refusal log = %q, want it to contain %q", logs.String(), want)
		}
	}

	// Unaffected: a cross-site GET navigation (the OAuth-style redirect back
	// into /api/ is a GET), a same-origin form post, a same-site form post, and
	// a plain non-browser POST. A cross-site cors POST without an allowed Origin
	// is refused by TestCORSCrossSiteWriteRefused, not here.
	allowed := []struct {
		name    string
		method  string
		headers map[string]string
	}{
		{"cross-site GET navigation", http.MethodGet, navigate("cross-site")},
		{"same-origin form post", http.MethodPost, navigate("same-origin")},
		{"same-site form post", http.MethodPost, navigate("same-site")},
		{"plain non-browser POST", http.MethodPost, nil},
	}
	for _, tc := range allowed {
		before := hits.Load()
		if got := do(tc.method, tc.headers); got != http.StatusNoContent {
			t.Fatalf("%s: status %d, want %d", tc.name, got, http.StatusNoContent)
		}
		if n := hits.Load() - before; n != 1 {
			t.Fatalf("%s: handler ran %d time(s), want 1", tc.name, n)
		}
	}
}

// TestCORSCrossSiteWriteRefused pins the refusal of a state-changing /api/
// request that a browser sends from another site with an Origin the CORS policy
// does not allow. A no-cors text/plain POST is not a navigation, so the form
// post check does not see it, yet the handler still runs without this guard.
func TestCORSCrossSiteWriteRefused(t *testing.T) {
	var logs bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(prev) })

	srv := New("127.0.0.1:0", "", "", nil)
	var hits atomic.Int32
	srv.mux.HandleFunc("/api/write-target", func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	})
	h := srv.serveHandler()

	do := func(method string, headers map[string]string) int {
		t.Helper()
		req := httptest.NewRequest(method, "/api/write-target", nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		return res.Code
	}
	headers := func(origin, site, mode string) map[string]string {
		m := map[string]string{"Sec-Fetch-Site": site, "Sec-Fetch-Mode": mode}
		if origin != "" {
			m["Origin"] = origin
		}
		return m
	}
	const evil = "https://evil.example"
	const hub = "https://hub.mercstudio.com"
	const localDev = "http://localhost:5173"

	// Refused: a cross-site unsafe write whose Origin is not allowed. The
	// handler must not run, and the refusal is logged.
	refused := []struct {
		name    string
		method  string
		headers map[string]string
	}{
		{"no-cors text/plain POST from evil origin", http.MethodPost, headers(evil, "cross-site", "no-cors")},
		{"cors POST from evil origin", http.MethodPost, headers(evil, "cross-site", "cors")},
		{"PUT from evil origin", http.MethodPut, headers(evil, "cross-site", "no-cors")},
		{"PATCH from evil origin", http.MethodPatch, headers(evil, "cross-site", "no-cors")},
		{"DELETE from evil origin", http.MethodDelete, headers(evil, "cross-site", "no-cors")},
		{"cross-site POST with null origin", http.MethodPost, headers("null", "cross-site", "no-cors")},
		{"cross-site POST without origin", http.MethodPost, headers("", "cross-site", "no-cors")},
		{"cross-site navigation POST from hub origin is still refused", http.MethodPost, headers(hub, "cross-site", "navigate")},
	}
	for _, tc := range refused {
		logs.Reset()
		before := hits.Load()
		if got := do(tc.method, tc.headers); got != http.StatusForbidden {
			t.Fatalf("%s: status %d, want 403", tc.name, got)
		}
		if n := hits.Load() - before; n != 0 {
			t.Fatalf("%s: handler ran %d time(s), want 0", tc.name, n)
		}
		want := `api: refused cross-site`
		if !strings.Contains(logs.String(), want) {
			t.Fatalf("%s: refusal log = %q, want it to contain %q", tc.name, logs.String(), want)
		}
	}

	// Unaffected: same-origin, same-site, no Sec-Fetch headers (CLI or curl),
	// the production hub origin on a cross-site fetch, an allowed localhost
	// origin on a cross-site fetch, and a cross-site GET (a safe method).
	allowed := []struct {
		name    string
		method  string
		headers map[string]string
	}{
		{"same-origin POST", http.MethodPost, headers("http://localhost:4096", "same-origin", "cors")},
		{"same-site localhost POST", http.MethodPost, headers(localDev, "same-site", "cors")},
		{"no Sec-Fetch headers and no origin (curl)", http.MethodPost, nil},
		{"hub origin cross-site POST", http.MethodPost, headers(hub, "cross-site", "cors")},
		{"allowed localhost origin cross-site POST", http.MethodPost, headers(localDev, "cross-site", "cors")},
		{"cross-site GET from evil origin", http.MethodGet, headers(evil, "cross-site", "cors")},
	}
	for _, tc := range allowed {
		before := hits.Load()
		if got := do(tc.method, tc.headers); got != http.StatusNoContent {
			t.Fatalf("%s: status %d, want %d", tc.name, got, http.StatusNoContent)
		}
		if n := hits.Load() - before; n != 1 {
			t.Fatalf("%s: handler ran %d time(s), want 1", tc.name, n)
		}
	}
}
