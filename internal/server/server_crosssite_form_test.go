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
	// into /api/ is a GET), a same-origin form post, a same-site form post, a
	// cross-site fetch (not a navigation), and a plain non-browser POST.
	allowed := []struct {
		name    string
		method  string
		headers map[string]string
	}{
		{"cross-site GET navigation", http.MethodGet, navigate("cross-site")},
		{"same-origin form post", http.MethodPost, navigate("same-origin")},
		{"same-site form post", http.MethodPost, navigate("same-site")},
		{"cross-site fetch POST", http.MethodPost, map[string]string{"Sec-Fetch-Mode": "cors", "Sec-Fetch-Site": "cross-site"}},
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
