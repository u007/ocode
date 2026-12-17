package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestServeRemoteFileRangeUnreadableFileIsAnError: a file the remote user cannot
// read passes the stat, so the range read starts, but tail fails and head still
// exits 0. The handler must answer with the error, not 200 with no body. A 500 is
// the status: the client only retries 502/503/504, so a permission error would
// otherwise loop forever.
func TestServeRemoteFileRangeUnreadableFileIsAnError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a mode 000 file")
	}
	installFakeSSH(t)
	dir := t.TempDir()
	abs := filepath.Join(dir, "secret.txt")
	if err := os.WriteFile(abs, []byte("hello world"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(abs, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(abs, 0o600) })
	rw := remoteTestWork(t, "alice@example.test", dir)

	rec := httptest.NewRecorder()
	serveRemoteFileRange(rec, httptest.NewRequest(http.MethodGet, "/?offset=0", nil), rw, abs, "text/plain", 0)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 (body %q)", rec.Code, rec.Body.String())
	}
	if cl := rec.Header().Get("Content-Length"); cl != "" {
		t.Fatalf("Content-Length %q sent with an error", cl)
	}
	if !strings.Contains(rec.Body.String(), "Permission denied") {
		t.Fatalf("body = %q, want the remote read error", rec.Body.String())
	}
}

// TestServeRemoteFileRangeReadableFileStreams: the same path serves the bytes
// from the offset when the file can be read.
func TestServeRemoteFileRangeReadableFileStreams(t *testing.T) {
	installFakeSSH(t)
	dir := t.TempDir()
	abs := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(abs, []byte("hello world"), 0o600); err != nil {
		t.Fatal(err)
	}
	rw := remoteTestWork(t, "alice@example.test", dir)

	rec := httptest.NewRecorder()
	serveRemoteFileRange(rec, httptest.NewRequest(http.MethodGet, "/?offset=6", nil), rw, abs, "text/plain", 0)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != "world" {
		t.Fatalf("body = %q, want %q", got, "world")
	}
	if cl := rec.Header().Get("Content-Length"); cl != "5" {
		t.Fatalf("Content-Length = %q, want 5", cl)
	}
}
