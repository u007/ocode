package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newTestPrintDocs() *printDocumentServer {
	return &printDocumentServer{docs: map[string]pendingPrintDocument{}}
}

func TestPrintDocumentServedOnceFromLoopbackURL(t *testing.T) {
	s := newTestPrintDocs()
	t.Cleanup(func() {
		if s.server != nil {
			_ = s.server.Close()
		}
	})

	docURL, token, err := s.Add("<p>hello — 世界</p>")
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if !strings.HasPrefix(docURL, "http://127.0.0.1:") || !strings.HasSuffix(docURL, printDocumentPath+token) {
		t.Fatalf("URL = %q, want a loopback URL ending in %q", docURL, printDocumentPath+token)
	}
	if len(token) != 64 {
		t.Fatalf("token length = %d, want 64 hex chars", len(token))
	}
	client := &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 5 * time.Second}
	resp, err := client.Get(docURL)
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if string(body) != "<p>hello — 世界</p>" {
		t.Fatalf("body = %q", body)
	}
	for header, want := range map[string]string{
		"Content-Type":           "text/html; charset=utf-8",
		"Cache-Control":          "no-store",
		"Referrer-Policy":        "no-referrer",
		"X-Content-Type-Options": "nosniff",
	} {
		if got := resp.Header.Get(header); got != want {
			t.Fatalf("%s = %q, want %q", header, got, want)
		}
	}
	second, err := client.Get(docURL)
	if err != nil {
		t.Fatalf("second GET: %v", err)
	}
	second.Body.Close()
	if second.StatusCode != http.StatusNotFound {
		t.Fatalf("second GET status = %d, want 404 (one-shot document)", second.StatusCode)
	}
}

func TestPrintDocumentHandlerRefusals(t *testing.T) {
	s := newTestPrintDocs()
	s.docs["tok"] = pendingPrintDocument{html: "<p>x</p>", created: time.Now()}
	cases := []struct {
		name   string
		method string
		path   string
		want   int
	}{
		{"unknown token", http.MethodGet, "/p/nope", http.StatusNotFound},
		{"empty token", http.MethodGet, "/p/", http.StatusNotFound},
		{"other path", http.MethodGet, "/x/tok", http.StatusNotFound},
		{"post refused", http.MethodPost, "/p/tok", http.StatusMethodNotAllowed},
		{"head refused", http.MethodHead, "/p/tok", http.StatusMethodNotAllowed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			s.serveHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
			if rec.Code != tc.want {
				t.Fatalf("%s %s = %d, want %d", tc.method, tc.path, rec.Code, tc.want)
			}
		})
	}
	// None of the refused requests consumed the pending token.
	if _, ok := s.docs["tok"]; !ok {
		t.Fatal("refused requests consumed the pending document")
	}
}

func TestPrintDocumentDropAndCap(t *testing.T) {
	s := newTestPrintDocs()
	var tokens []string
	for i := 0; i < maxPrintDocuments; i++ {
		_, token, err := s.Add("<p>doc</p>")
		if err != nil {
			t.Fatalf("Add %d: %v", i, err)
		}
		tokens = append(tokens, token)
	}
	if _, _, err := s.Add("<p>overflow</p>"); err == nil {
		t.Fatal("Add accepted a document past the pending cap")
	}
	s.Drop(tokens[0])
	if _, ok := s.docs[tokens[0]]; ok {
		t.Fatal("Drop left the document pending")
	}
	// Dropping the oldest entry makes room again.
	if _, _, err := s.Add("<p>next</p>"); err != nil {
		t.Fatalf("Add after Drop: %v", err)
	}
	// Expired documents are pruned by Add before the cap is checked.
	s.mu.Lock()
	for token := range s.docs {
		s.docs[token] = pendingPrintDocument{html: "<p>old</p>", created: time.Now().Add(-printDocumentTTL - time.Minute)}
	}
	s.mu.Unlock()
	if _, _, err := s.Add("<p>fresh</p>"); err != nil {
		t.Fatalf("Add did not prune expired documents: %v", err)
	}
	s.mu.Lock()
	count := len(s.docs)
	s.mu.Unlock()
	if count != 1 {
		t.Fatalf("pending documents after prune + Add = %d, want 1", count)
	}
	t.Cleanup(func() {
		if s.server != nil {
			_ = s.server.Close()
		}
	})
}

func TestOpenPrintWindowRefusesWithoutApplication(t *testing.T) {
	if err := openPrintWindow("<p>x</p>"); err == nil {
		t.Fatal("openPrintWindow accepted a document with no application")
	}
	printDocuments.mu.Lock()
	pending := len(printDocuments.docs)
	printDocuments.mu.Unlock()
	if pending != 0 {
		t.Fatalf("refused openPrintWindow left %d pending print document(s)", pending)
	}
}
