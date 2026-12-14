package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/paths"
)

// logsDirForTest returns the isolated logs directory (created on demand).
func logsDirForTest(t *testing.T) string {
	t.Helper()
	dir, err := paths.LogsDir()
	if err != nil {
		t.Fatalf("paths.LogsDir: %v", err)
	}
	return dir
}

func resetClientLogsForTest(t *testing.T) {
	t.Helper()
	clientLogs.mu.Lock()
	clientLogs.entries = nil
	clientLogs.mu.Unlock()
}

// readLogsCall runs read_logs with the raw JSON args and returns the decoded result.
func readLogsCall(t *testing.T, args string) (readLogsResult, error) {
	t.Helper()
	out, err := peerReadLogs(json.RawMessage(args))
	if err != nil {
		return readLogsResult{}, err
	}
	var res readLogsResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("read_logs result is not JSON: %v\n%s", err, out)
	}
	return res, nil
}

// TestPeerReadLogsRefusesTraversalAndSymlinks: a name must be an exact listed
// regular file. A traversal, an unlisted name, a directory and a symlink are
// all refused, and a symlink's target is never read.
func TestPeerReadLogsRefusesTraversalAndSymlinks(t *testing.T) {
	setHomeTree(t, t.TempDir())
	dir := logsDirForTest(t)
	if err := os.WriteFile(filepath.Join(dir, "desktop.log"), []byte("ok line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "subdir"), 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret-outside.log")
	if err := os.WriteFile(outside, []byte("outside line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(outside, filepath.Join(dir, "link.log")); err != nil {
			t.Fatal(err)
		}
	}

	refused := []string{"../../../../etc/passwd", "../" + filepath.Base(outside), "subdir", "missing.log", "link.log", "/etc/passwd"}
	for _, name := range refused {
		if runtime.GOOS == "windows" && name == "link.log" {
			continue
		}
		raw, _ := json.Marshal(map[string]any{"source": "file", "file": name})
		if res, err := readLogsCall(t, string(raw)); err == nil {
			t.Fatalf("file %q must be refused, got %+v", name, res)
		}
	}

	// The regular file is still readable, so the refusals are not a blanket failure.
	res, err := readLogsCall(t, `{"source":"file","file":"desktop.log"}`)
	if err != nil {
		t.Fatalf("regular file refused: %v", err)
	}
	if len(res.Lines) != 1 || res.Lines[0].Text != "ok line" {
		t.Fatalf("regular file lines = %+v", res.Lines)
	}

	// A listing shows only the regular file, never the symlink or the directory.
	listing, err := readLogsCall(t, `{"source":"file"}`)
	if err != nil {
		t.Fatalf("list files: %v", err)
	}
	for _, f := range listing.Files {
		if f.Name != "desktop.log" {
			t.Fatalf("listing exposed %q; only desktop.log is a regular file here", f.Name)
		}
	}
}

// TestPeerReadLogsRedactsSecrets: a secret in any source is masked before it is
// returned, and the filter sees the redacted text.
func TestPeerReadLogsRedactsSecrets(t *testing.T) {
	setHomeTree(t, t.TempDir())
	resetClientLogsForTest(t)
	dir := logsDirForTest(t)
	body := "boot ok\nAKIAIOSFODNN7EXAMPLE leaked here\ntoken=abcdef0123456789abcdef0123\n"
	if err := os.WriteFile(filepath.Join(dir, "desktop.log"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	clientLogs.add(clientLogEntry{Level: "error", Window: "w1", Message: "login failed token=abcdef0123456789abcdef0123"})

	for _, args := range []string{
		`{"source":"file","file":"desktop.log"}`,
		`{"source":"frontend"}`,
	} {
		res, err := readLogsCall(t, args)
		if err != nil {
			t.Fatalf("%s: %v", args, err)
		}
		raw, _ := json.Marshal(res)
		for _, secret := range []string{"AKIAIOSFODNN7EXAMPLE", "abcdef0123456789abcdef0123"} {
			if strings.Contains(string(raw), secret) {
				t.Fatalf("%s leaked %q: %s", args, secret, raw)
			}
		}
		if !strings.Contains(string(raw), "[REDACTED:") {
			t.Fatalf("%s: no redaction marker in %s", args, raw)
		}
	}

	// The search runs over the redacted text, so the secret cannot be confirmed by search.
	res, err := readLogsCall(t, `{"source":"file","file":"desktop.log","search":"AKIAIOSFODNN7EXAMPLE"}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Lines) != 0 {
		t.Fatalf("search matched a redacted secret: %+v", res.Lines)
	}
}

// TestPeerReadLogsTailIsBoundedAndNewestFirst: only the newest bytes of a large
// file are read, and the lines come back newest first.
func TestPeerReadLogsTailIsBoundedAndNewestFirst(t *testing.T) {
	setHomeTree(t, t.TempDir())
	dir := logsDirForTest(t)
	var b strings.Builder
	b.WriteString("first-line-of-file\n")
	filler := strings.Repeat("x", 200)
	for i := 0; b.Len() < 2*readLogsTailBytes; i++ {
		b.WriteString(filler)
		b.WriteString("\n")
	}
	b.WriteString("last-line-of-file\n")
	if err := os.WriteFile(filepath.Join(dir, "big.log"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := readLogsCall(t, `{"source":"file","file":"big.log","limit":3}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Lines) != 3 || res.Lines[0].Text != "last-line-of-file" {
		t.Fatalf("newest-first lines = %+v", res.Lines)
	}
	all, err := readLogsCall(t, `{"source":"file","file":"big.log","limit":500}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range all.Lines {
		if l.Text == "first-line-of-file" {
			t.Fatal("the read went past the tail bound and returned the start of the file")
		}
	}
}

// TestPeerReadLogsCapsResultSize: a result stays within the 32 KB cap and says
// it was truncated.
func TestPeerReadLogsCapsResultSize(t *testing.T) {
	setHomeTree(t, t.TempDir())
	resetClientLogsForTest(t)
	for i := 0; i < 50; i++ {
		clientLogs.add(clientLogEntry{Level: "log", Message: strings.Repeat("y", 1900)})
	}
	out, err := peerReadLogs(json.RawMessage(`{"source":"frontend","limit":500}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(out) > readLogsResultMaxBytes+512 {
		t.Fatalf("result is %d bytes, cap is %d", len(out), readLogsResultMaxBytes)
	}
	var res readLogsResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatal(err)
	}
	if !res.Truncated || len(res.Lines) == 0 {
		t.Fatalf("expected a truncated, non-empty result; truncated=%v lines=%d", res.Truncated, len(res.Lines))
	}
}

// TestPeerReadLogsListingIsPaginatedNewestFirst: the file listing is paged with
// limit and offset, is ordered newest first, and reports the full total.
func TestPeerReadLogsListingIsPaginatedNewestFirst(t *testing.T) {
	setHomeTree(t, t.TempDir())
	dir := logsDirForTest(t)
	now := time.Now()
	for i, name := range []string{"a.log", "b.log", "c.log"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		// a is oldest, c is newest.
		mt := now.Add(time.Duration(-3+i) * time.Hour)
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}

	page, err := readLogsCall(t, `{"source":"file","limit":2}`)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 3 || len(page.Files) != 2 || page.Files[0].Name != "c.log" || page.Files[1].Name != "b.log" {
		t.Fatalf("page 1 = total %d files %+v, want total 3 [c.log b.log]", page.Total, page.Files)
	}
	next, err := readLogsCall(t, `{"source":"file","limit":2,"offset":2}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Files) != 1 || next.Files[0].Name != "a.log" {
		t.Fatalf("page 2 = %+v, want [a.log]", next.Files)
	}
}

// TestPeerReadLogsArgumentChecks: source is required and checked, file is only
// valid with source=file, and the page bounds are enforced.
func TestPeerReadLogsArgumentChecks(t *testing.T) {
	setHomeTree(t, t.TempDir())
	bad := []string{
		`{}`,
		`{"source":"stdout"}`,
		`{"source":"frontend","file":"desktop.log"}`,
		`{"source":"backend","limit":0}`,
		`{"source":"backend","limit":501}`,
		`{"source":"backend","bogus":1}`,
	}
	for _, args := range bad {
		if _, err := readLogsCall(t, args); err == nil {
			t.Fatalf("args %s must be refused", args)
		}
	}
}

// TestPeerClientLogRingCapsAndSanitizes: the capture ring keeps only the
// newest clientLogRingCap entries, clips each message and window id, maps an
// unknown level to "log", and refuses an oversized batch.
func TestPeerClientLogRingCapsAndSanitizes(t *testing.T) {
	setHomeTree(t, t.TempDir())
	resetClientLogsForTest(t)

	post := func(body string) int {
		rec := httptest.NewRecorder()
		handleClientLogs(rec, httptest.NewRequest(http.MethodPost, "/api/client-logs", strings.NewReader(body)))
		return rec.Code
	}

	long := strings.Repeat("é", clientLogMessageMax+50)
	if code := post(`{"window":"` + strings.Repeat("w", clientLogWindowMax+20) + `","entries":[{"level":"NOPE","message":"` + long + `"}]}`); code != http.StatusNoContent {
		t.Fatalf("valid batch = %d, want 204", code)
	}
	got := clientLogs.newestFirst()
	if len(got) != 1 {
		t.Fatalf("ring has %d entries, want 1", len(got))
	}
	if got[0].Level != "log" {
		t.Fatalf("unknown level stored as %q, want log", got[0].Level)
	}
	if n := len([]rune(got[0].Message)); n != clientLogMessageMax {
		t.Fatalf("message kept %d runes, want %d", n, clientLogMessageMax)
	}
	if len(got[0].Window) != clientLogWindowMax {
		t.Fatalf("window id kept %d bytes, want %d", len(got[0].Window), clientLogWindowMax)
	}

	var items []string
	for i := 0; i < clientLogBatchMax; i++ {
		items = append(items, `{"level":"info","message":"m`+strings.Repeat("0", 3)+`"}`)
	}
	tooMany := `{"window":"w","entries":[` + strings.Join(append(items, items[0]), ",") + `]}`
	if code := post(tooMany); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized batch = %d, want 413", code)
	}

	// Fill past the cap: the ring keeps the newest clientLogRingCap entries.
	resetClientLogsForTest(t)
	for i := 0; i < clientLogRingCap+10; i++ {
		clientLogs.add(clientLogEntry{Level: "log", Message: "n" + strings.Repeat("0", 1)})
	}
	clientLogs.add(clientLogEntry{Level: "error", Message: "newest-marker"})
	all := clientLogs.newestFirst()
	if len(all) != clientLogRingCap {
		t.Fatalf("ring holds %d entries, want cap %d", len(all), clientLogRingCap)
	}
	if all[0].Message != "newest-marker" {
		t.Fatalf("newest entry = %q, want newest-marker", all[0].Message)
	}
}

// TestPeerClientLogStoresRedactedText: a secret posted by the browser is masked
// before it enters the ring, so the ring never holds the raw value.
func TestPeerClientLogStoresRedactedText(t *testing.T) {
	setHomeTree(t, t.TempDir())
	resetClientLogsForTest(t)
	body := `{"window":"w","entries":[{"level":"error","message":"sign-in AKIAIOSFODNN7EXAMPLE failed"}]}`
	rec := httptest.NewRecorder()
	handleClientLogs(rec, httptest.NewRequest(http.MethodPost, "/api/client-logs", strings.NewReader(body)))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("POST = %d, want 204", rec.Code)
	}
	got := clientLogs.newestFirst()
	if len(got) != 1 {
		t.Fatalf("ring has %d entries, want 1", len(got))
	}
	if strings.Contains(got[0].Message, "AKIAIOSFODNN7EXAMPLE") {
		t.Fatalf("ring holds a raw secret: %q", got[0].Message)
	}
	if !strings.Contains(got[0].Message, "[REDACTED:") {
		t.Fatalf("expected a redaction marker, got %q", got[0].Message)
	}
}

// TestPeerClientLogRoutesRefuseEmptyEntries: an empty message is skipped, and a
// body that is not JSON is refused with 400.
func TestPeerClientLogRoutesRefuseEmptyEntries(t *testing.T) {
	setHomeTree(t, t.TempDir())
	resetClientLogsForTest(t)
	rec := httptest.NewRecorder()
	handleClientLogs(rec, httptest.NewRequest(http.MethodPost, "/api/client-logs", strings.NewReader(`{"window":"w","entries":[{"level":"log","message":"   "}]}`)))
	if rec.Code != http.StatusNoContent || len(clientLogs.newestFirst()) != 0 {
		t.Fatalf("empty entry stored: code=%d entries=%d", rec.Code, len(clientLogs.newestFirst()))
	}
	rec = httptest.NewRecorder()
	handleClientLogs(rec, httptest.NewRequest(http.MethodPost, "/api/client-logs", strings.NewReader(`not json`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("non-JSON body = %d, want 400", rec.Code)
	}
}
