package localhub

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// testData returns n deterministic, non-repeating bytes.
func testData(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i ^ (i >> 8) ^ (i >> 16) ^ (i * 31))
	}
	return b
}

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// fakeFile is a mutable remote file. It serves itself with http.ServeContent,
// which implements Range, If-Range and 416 correctly.
type fakeFile struct {
	mu   sync.Mutex
	data []byte
	etag string
}

func (f *fakeFile) set(data []byte, etag string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.data, f.etag = data, etag
}

func (f *fakeFile) snapshot() ([]byte, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.data, f.etag
}

func (f *fakeFile) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	data, etag := f.snapshot()
	w.Header().Set("ETag", etag)
	http.ServeContent(w, r, "m.gguf", time.Time{}, bytes.NewReader(data))
}

// requestLog records the headers of every request a test server receives.
type requestLog struct {
	mu   sync.Mutex
	reqs []http.Header
}

func (l *requestLog) add(r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reqs = append(l.reqs, r.Header.Clone())
}

func (l *requestLog) all() []http.Header {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]http.Header(nil), l.reqs...)
}

// partialServer sends cut bytes of the current file with a full Content-Length,
// then blocks until the client goes away. It stands in for a dropped connection.
func partialServer(t *testing.T, f *fakeFile, cut int, rec *requestLog) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		if r.Header.Get("Range") != "" {
			f.ServeHTTP(w, r)
			return
		}
		data, etag := f.snapshot()
		w.Header().Set("ETag", etag)
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data[:cut])
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
}

// interruptFirstAttempt starts Download, waits until the part holds cut bytes,
// then cancels. It returns the error from the cancelled call.
func interruptFirstAttempt(t *testing.T, client *http.Client, spec DownloadSpec, cut int64) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errc := make(chan error, 1)
	go func() { errc <- Download(ctx, client, spec, nil) }()
	waitForSize(t, spec.Dest+".part", cut)
	cancel()
	if err := <-errc; err == nil {
		t.Fatal("cancelled download returned nil error")
	}
}

func waitForSize(t *testing.T, path string, n int64) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		fi, err := os.Stat(path)
		if err == nil && fi.Size() >= n {
			if fi.Size() != n {
				t.Fatalf("%s is %d bytes, want exactly %d", path, fi.Size(), n)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s to reach %d bytes", path, n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func assertFile(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s: got %d bytes, want %d matching bytes", path, len(got), len(want))
	}
}

func assertNoFile(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err == nil {
		t.Fatalf("%s exists, want it removed", path)
	}
}

func TestDownloadFreshWithHash(t *testing.T) {
	data := testData(300_000)
	f := &fakeFile{data: data, etag: `"v1"`}
	srv := httptest.NewServer(f)
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "sub", "model.gguf")
	type call struct{ done, total int64 }
	var calls []call
	progress := func(done, total int64) { calls = append(calls, call{done, total}) }

	spec := DownloadSpec{URL: srv.URL + "/m.gguf", Dest: dest, SHA256: sha256Hex(data)}
	if err := Download(context.Background(), srv.Client(), spec, progress); err != nil {
		t.Fatalf("Download: %v", err)
	}
	assertFile(t, dest, data)
	assertNoFile(t, dest+".part")
	assertNoFile(t, dest+".part.etag")
	if len(calls) == 0 {
		t.Fatal("progress was never called")
	}
	if last := calls[len(calls)-1]; last.done != int64(len(data)) || last.total != int64(len(data)) {
		t.Fatalf("final progress = %+v, want (%d,%d)", last, len(data), len(data))
	}
}

func TestDownloadResumesAfterCancel(t *testing.T) {
	data := testData(200_000)
	const cut = 80_000
	f := &fakeFile{data: data, etag: `"v1"`}
	var rec requestLog
	srv := partialServer(t, f, cut, &rec)
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "m.gguf")
	spec := DownloadSpec{URL: srv.URL + "/m.gguf", Dest: dest, SHA256: sha256Hex(data)}
	interruptFirstAttempt(t, srv.Client(), spec, cut)

	if etag := mustRead(t, dest+".part.etag"); etag != `"v1"` {
		t.Fatalf("saved etag = %q, want %q", etag, `"v1"`)
	}
	if err := Download(context.Background(), srv.Client(), spec, nil); err != nil {
		t.Fatalf("resumed Download: %v", err)
	}
	reqs := rec.all()
	if len(reqs) != 2 {
		t.Fatalf("got %d requests, want 2", len(reqs))
	}
	if got := reqs[1].Get("Range"); got != "bytes=80000-" {
		t.Fatalf("resume Range = %q, want bytes=80000-", got)
	}
	if got := reqs[1].Get("If-Range"); got != `"v1"` {
		t.Fatalf("resume If-Range = %q, want %q", got, `"v1"`)
	}
	assertFile(t, dest, data)
	assertNoFile(t, dest+".part")
	assertNoFile(t, dest+".part.etag")
}

func TestDownloadETagChangedRestartsFully(t *testing.T) {
	v1 := testData(150_000)
	v2 := testData(150_000)
	for i := range v2 {
		v2[i] ^= 0x5a
	}
	const cut = 50_000
	f := &fakeFile{data: v1, etag: `"v1"`}
	var rec requestLog
	srv := partialServer(t, f, cut, &rec)
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "m.gguf")
	spec := DownloadSpec{URL: srv.URL + "/m.gguf", Dest: dest, SHA256: sha256Hex(v2)}
	interruptFirstAttempt(t, srv.Client(), spec, cut)

	f.set(v2, `"v2"`)
	if err := Download(context.Background(), srv.Client(), spec, nil); err != nil {
		t.Fatalf("Download after ETag change: %v", err)
	}
	reqs := rec.all()
	if got := reqs[1].Get("If-Range"); got != `"v1"` {
		t.Fatalf("If-Range = %q, want the stale %q", got, `"v1"`)
	}
	assertFile(t, dest, v2)
	assertNoFile(t, dest+".part")
}

func TestDownloadServerIgnoringRangeRestarts(t *testing.T) {
	data := testData(120_000)
	const cut = 40_000
	var rec requestLog
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		w.Header().Set("ETag", `"v1"`)
		if r.Header.Get("Range") == "" {
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data[:cut])
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		// Ignore Range entirely and send the whole file with 200.
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "m.gguf")
	spec := DownloadSpec{URL: srv.URL + "/m.gguf", Dest: dest, SHA256: sha256Hex(data)}
	interruptFirstAttempt(t, srv.Client(), spec, cut)
	if err := Download(context.Background(), srv.Client(), spec, nil); err != nil {
		t.Fatalf("Download: %v", err)
	}
	reqs := rec.all()
	if got := reqs[1].Get("Range"); got != "bytes=40000-" {
		t.Fatalf("Range = %q, want bytes=40000-", got)
	}
	assertFile(t, dest, data)
	assertNoFile(t, dest+".part")
}

func TestDownloadHashMismatchDeletesPart(t *testing.T) {
	data := testData(10_000)
	f := &fakeFile{data: data, etag: `"v1"`}
	srv := httptest.NewServer(f)
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "m.gguf")
	wrong := sha256Hex([]byte("something else"))
	spec := DownloadSpec{URL: srv.URL + "/m.gguf", Dest: dest, SHA256: wrong}
	err := Download(context.Background(), srv.Client(), spec, nil)
	if err == nil {
		t.Fatal("hash mismatch returned nil error")
	}
	if !strings.Contains(err.Error(), wrong) || !strings.Contains(err.Error(), sha256Hex(data)) {
		t.Fatalf("error %q does not show both hashes", err)
	}
	assertNoFile(t, dest)
	assertNoFile(t, dest+".part")
	assertNoFile(t, dest+".part.etag")
}

func TestDownloadExistingDest(t *testing.T) {
	data := testData(4_000)
	var hits hitCounter
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.add()
		http.Error(w, "unexpected request", http.StatusInternalServerError)
	}))
	defer srv.Close()

	dir := t.TempDir()
	dest := filepath.Join(dir, "m.gguf")
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		t.Fatal(err)
	}
	spec := DownloadSpec{URL: srv.URL + "/m.gguf", Dest: dest, SHA256: sha256Hex(data)}

	if err := Download(context.Background(), srv.Client(), spec, nil); err != nil {
		t.Fatalf("matching existing file: %v", err)
	}
	if err := Download(context.Background(), srv.Client(), DownloadSpec{URL: spec.URL, Dest: dest}, nil); err != nil {
		t.Fatalf("existing file with no hash: %v", err)
	}
	if n := hits.get(); n != 0 {
		t.Fatalf("existing Dest made %d requests, want 0", n)
	}

	bad := DownloadSpec{URL: spec.URL, Dest: dest, SHA256: sha256Hex([]byte("other"))}
	if err := Download(context.Background(), srv.Client(), bad, nil); err == nil {
		t.Fatal("mismatching existing file returned nil error")
	}
	assertFile(t, dest, data) // the user's file is untouched
}

func TestDownload416CompletePartFinishes(t *testing.T) {
	data := testData(60_000)
	f := &fakeFile{data: data, etag: `"v1"`}
	var rec requestLog
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		f.ServeHTTP(w, r)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "m.gguf")
	mustWrite(t, dest+".part", data)
	mustWrite(t, dest+".part.etag", []byte(`"v1"`))

	spec := DownloadSpec{URL: srv.URL + "/m.gguf", Dest: dest, SHA256: sha256Hex(data)}
	if err := Download(context.Background(), srv.Client(), spec, nil); err != nil {
		t.Fatalf("Download: %v", err)
	}
	if got := rec.all()[0].Get("Range"); got != "bytes="+strconv.Itoa(len(data))+"-" {
		t.Fatalf("Range = %q", got)
	}
	assertFile(t, dest, data)
	assertNoFile(t, dest+".part")
	assertNoFile(t, dest+".part.etag")
}

func TestDownload416WrongSizePartDiscarded(t *testing.T) {
	data := testData(30_000)
	f := &fakeFile{data: data, etag: `"v1"`}
	srv := httptest.NewServer(f)
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "m.gguf")
	mustWrite(t, dest+".part", append(append([]byte{}, data...), make([]byte, 10)...))
	mustWrite(t, dest+".part.etag", []byte(`"v1"`))

	spec := DownloadSpec{URL: srv.URL + "/m.gguf", Dest: dest, SHA256: sha256Hex(data)}
	if err := Download(context.Background(), srv.Client(), spec, nil); err == nil {
		t.Fatal("oversized part returned nil error")
	}
	assertNoFile(t, dest)
	assertNoFile(t, dest+".part")
	assertNoFile(t, dest+".part.etag")
}

func TestDownloadAuthErrorsWrapErrUnauthorized(t *testing.T) {
	for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "nope", code)
		}))
		dest := filepath.Join(t.TempDir(), "m.gguf")
		spec := DownloadSpec{
			URL:    srv.URL + "/m.gguf",
			Dest:   dest,
			Header: http.Header{"Authorization": {"Bearer secret-token"}},
		}
		err := Download(context.Background(), srv.Client(), spec, nil)
		srv.Close()
		if !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("HTTP %d: error %v does not wrap ErrUnauthorized", code, err)
		}
		if strings.Contains(err.Error(), "secret-token") {
			t.Fatalf("HTTP %d: error leaks the header value: %v", code, err)
		}
	}
}

func TestDownloadShortBodyKeepsPart(t *testing.T) {
	data := testData(90_000)
	const cut = 30_000
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data[:cut]) // handler returns early; the connection closes short
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "m.gguf")
	spec := DownloadSpec{URL: srv.URL + "/m.gguf", Dest: dest}
	if err := Download(context.Background(), srv.Client(), spec, nil); err == nil {
		t.Fatal("short body returned nil error")
	}
	if fi, err := os.Stat(dest + ".part"); err != nil || fi.Size() != cut {
		t.Fatalf("part after short body: err=%v, want %d bytes kept", err, cut)
	}
	if got := mustRead(t, dest+".part.etag"); got != `"v1"` {
		t.Fatalf("etag after short body = %q", got)
	}
	assertNoFile(t, dest)
}

func TestDownloadRejectsBadSpecWithoutRequest(t *testing.T) {
	var hits hitCounter
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.add()
	}))
	defer srv.Close()
	abs := filepath.Join(t.TempDir(), "m.gguf")
	cases := map[string]DownloadSpec{
		"relative dest":   {URL: srv.URL + "/m", Dest: "m.gguf"},
		"ftp scheme":      {URL: "ftp://example.test/m", Dest: abs},
		"empty URL":       {Dest: abs},
		"upper-case hash": {URL: srv.URL + "/m", Dest: abs, SHA256: strings.ToUpper(sha256Hex(nil))},
		"short hash":      {URL: srv.URL + "/m", Dest: abs, SHA256: "abc"},
	}
	for name, spec := range cases {
		if err := Download(context.Background(), srv.Client(), spec, nil); err == nil {
			t.Errorf("%s: returned nil error", name)
		}
	}
	if n := hits.get(); n != 0 {
		t.Fatalf("invalid specs made %d requests", n)
	}
}

func TestDownloadProgressReportsEnd(t *testing.T) {
	data := testData(1_000_000)
	srv := httptest.NewServer(&fakeFile{data: data, etag: `"v1"`})
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "m.gguf")
	var last [2]int64
	var n int
	progress := func(done, total int64) {
		n++
		last = [2]int64{done, total}
	}
	if err := Download(context.Background(), srv.Client(), DownloadSpec{URL: srv.URL + "/m", Dest: dest}, progress); err != nil {
		t.Fatalf("Download: %v", err)
	}
	if n == 0 || last != [2]int64{1_000_000, 1_000_000} {
		t.Fatalf("progress calls=%d last=%v, want final (1000000,1000000)", n, last)
	}
}

// hitCounter is a tiny thread-safe counter for request counts.
type hitCounter struct {
	mu sync.Mutex
	n  int
}

func (c *hitCounter) add() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n++
	return c.n
}

func (c *hitCounter) get() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

func mustWrite(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

// chunkedServer sends data with no Content-Length (the client sees -1), so the
// whole-file path has no length to check against.
func chunkedServer(t *testing.T, data []byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
		w.(http.Flusher).Flush() // headers go out now, so the body is chunked
	}))
	t.Cleanup(srv.Close)
	return srv
}

// With no length and no pinned SHA256 a 200 cannot be checked for truncation,
// so it is refused before any bytes are written.
func TestDownloadUnknownLengthWithoutHashRefused(t *testing.T) {
	data := testData(100_000)
	srv := chunkedServer(t, data)

	dest := filepath.Join(t.TempDir(), "m.gguf")
	err := Download(context.Background(), srv.Client(), DownloadSpec{URL: srv.URL + "/m.gguf", Dest: dest}, nil)
	if err == nil || !strings.Contains(err.Error(), "Content-Length") {
		t.Fatalf("Download error = %v, want a refusal naming Content-Length", err)
	}
	assertNoFile(t, dest)
	assertNoFile(t, dest+".part")
	assertNoFile(t, dest+".part.etag")
}

// The same unknown-length response is accepted once a SHA256 is pinned, because
// the hash check then verifies the file.
func TestDownloadUnknownLengthWithHashAccepted(t *testing.T) {
	data := testData(100_000)
	srv := chunkedServer(t, data)

	dest := filepath.Join(t.TempDir(), "m.gguf")
	spec := DownloadSpec{URL: srv.URL + "/m.gguf", Dest: dest, SHA256: sha256Hex(data)}
	if err := Download(context.Background(), srv.Client(), spec, nil); err != nil {
		t.Fatalf("Download: %v", err)
	}
	assertFile(t, dest, data)
}
