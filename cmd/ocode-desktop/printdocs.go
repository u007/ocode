package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/u007/ocode/internal/crashguard"
)

// Print documents are handed to the print window by URL instead of Wails'
// WebviewWindowOptions.HTML: on macOS Wails v3.1.0 setHTML leaks the document's
// C.CString on every print, and on Windows it loads through WebView2
// NavigateToString, which is capped at ~2 MB. The document is served from its
// own loopback listener (127.0.0.1:0, one route, one document per token path),
// so the untrusted HTML gets an origin separate from the ocode server: it
// cannot read the app's storage, cookies or authenticated API.
const (
	printDocumentPath = "/p/"
	// printDocumentTTL bounds how long a document waits for its window's first
	// load before Add prunes it.
	printDocumentTTL = 10 * time.Minute
	// maxPrintDocuments caps pending documents (one per print window not yet
	// loaded).
	maxPrintDocuments = 4
)

type pendingPrintDocument struct {
	html    string
	created time.Time
}

// printDocumentServer serves each finished print document once from a
// dedicated loopback listener. The listener starts on first use and lives for
// the process; a document is dropped after one GET, on print-window close, or
// by the TTL in Add.
type printDocumentServer struct {
	mu      sync.Mutex
	baseURL string
	server  *http.Server
	docs    map[string]pendingPrintDocument
}

var printDocuments = &printDocumentServer{docs: map[string]pendingPrintDocument{}}

// Add registers html under a fresh one-shot token and returns the URL the
// print window should load and the token, so the caller can Drop it if the
// window closes before loading. Every refusal leaves nothing registered.
func (s *printDocumentServer) Add(html string) (url, token string, err error) {
	base, err := s.ensureListener()
	if err != nil {
		return "", "", err
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("print document token: %w", err)
	}
	token = hex.EncodeToString(buf)
	s.mu.Lock()
	now := time.Now()
	for t, d := range s.docs {
		if now.Sub(d.created) > printDocumentTTL {
			delete(s.docs, t)
		}
	}
	if len(s.docs) >= maxPrintDocuments {
		s.mu.Unlock()
		return "", "", fmt.Errorf("%d print documents already pending", maxPrintDocuments)
	}
	s.docs[token] = pendingPrintDocument{html: html, created: now}
	s.mu.Unlock()
	return base + printDocumentPath + token, token, nil
}

// Drop removes a pending document, e.g. when its print window closes before it
// loaded. Dropping a served or unknown token is a no-op.
func (s *printDocumentServer) Drop(token string) {
	s.mu.Lock()
	delete(s.docs, token)
	s.mu.Unlock()
}

// ensureListener starts the loopback listener on first use.
func (s *printDocumentServer) ensureListener() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.baseURL != "" {
		return s.baseURL, nil
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("print document listen: %w", err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(s.serveHTTP), ReadHeaderTimeout: 5 * time.Second}
	s.baseURL = "http://" + ln.Addr().String()
	s.server = srv
	crashguard.Go(func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("ocode-desktop: print document listener stopped: %v", err)
			s.mu.Lock()
			if s.server == srv {
				s.baseURL = ""
				s.server = nil
			}
			s.mu.Unlock()
		}
	})
	return s.baseURL, nil
}

// serveHTTP serves one pending document on a GET of its token path and
// consumes the token: a second GET, an unknown token or a non-GET gets a bare
// 404/405. The token is never logged and the document is never logged.
func (s *printDocumentServer) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	token, ok := strings.CutPrefix(r.URL.Path, printDocumentPath)
	if !ok || token == "" {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	doc, found := s.docs[token]
	if found {
		delete(s.docs, token)
	}
	s.mu.Unlock()
	if !found {
		http.NotFound(w, r)
		return
	}
	// No CSP here: the print window needs its inline bootstrap and the
	// app-injected Wails bridge; the separate listener origin is the
	// isolation boundary. No caching or referrer leak either.
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.WriteString(w, doc.html)
}
