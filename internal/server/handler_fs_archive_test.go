package server

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func archiveURL(host, project, format string, paths ...string) string {
	q := url.Values{}
	q.Set("project", project)
	q.Set("format", format)
	for _, p := range paths {
		q.Add("path", p)
	}
	if host != "" {
		q.Set("host", host)
	}
	return "/api/fs/archive?" + q.Encode()
}

func archiveGET(t *testing.T, h *Handler, target string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	h.HandleFSArchive(w, httptest.NewRequest(http.MethodGet, target, nil))
	return w
}

func readZipEntries(t *testing.T, data []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("open zip: %v", err)
	}
	out := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open zip entry %q: %v", f.Name, err)
		}
		b, err := io.ReadAll(rc)
		if err != nil {
			t.Fatalf("read zip entry %q: %v", f.Name, err)
		}
		if err := rc.Close(); err != nil {
			t.Fatalf("close zip entry %q: %v", f.Name, err)
		}
		out[f.Name] = string(b)
	}
	return out
}

func readTgzEntries(t *testing.T, data []byte) map[string]string {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("open gzip: %v", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	out := map[string]string{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read tar: %v", err)
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			t.Fatalf("read tar entry %q: %v", hdr.Name, err)
		}
		out[hdr.Name] = string(b)
	}
	return out
}

func mkdirProject(t *testing.T, dir, rel string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, rel), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestHandleFSArchiveZipSingleFolder(t *testing.T) {
	h := newGitTestHandler(t, false)
	writeProjectFile(t, h.workDir, "src/a.txt", []byte("alpha"))
	writeProjectFile(t, h.workDir, "src/sub/b.txt", []byte("beta"))
	mkdirProject(t, h.workDir, "src/empty")

	w := archiveGET(t, h, archiveURL("", h.workDir, "zip", "src"))
	if w.Code != http.StatusOK {
		t.Fatalf("archive = %d body=%s", w.Code, w.Body.String())
	}
	if cd := w.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, `attachment; filename="src.zip"`) {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	if got := w.Header().Get("Content-Length"); got != strconv.Itoa(w.Body.Len()) {
		t.Fatalf("Content-Length = %q, body len %d", got, w.Body.Len())
	}
	entries := readZipEntries(t, w.Body.Bytes())
	if entries["src/a.txt"] != "alpha" || entries["src/sub/b.txt"] != "beta" {
		t.Fatalf("entries = %#v", entries)
	}
	if _, ok := entries["src/empty/"]; !ok {
		t.Fatalf("empty directory missing from zip: %#v", entries)
	}
	if _, ok := entries["src/"]; !ok {
		t.Fatalf("root folder entry missing from zip: %#v", entries)
	}
}

func TestHandleFSArchiveTgzMultipleSelection(t *testing.T) {
	h := newGitTestHandler(t, false)
	writeProjectFile(t, h.workDir, "one.txt", []byte("one"))
	writeProjectFile(t, h.workDir, "docs/readme.md", []byte("readme"))
	writeProjectFile(t, h.workDir, "docs/sub/x.txt", []byte("x"))

	w := archiveGET(t, h, archiveURL("", h.workDir, "tgz", "one.txt", "docs"))
	if w.Code != http.StatusOK {
		t.Fatalf("archive = %d body=%s", w.Code, w.Body.String())
	}
	if cd := w.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, `attachment; filename="archive.tgz"`) {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	entries := readTgzEntries(t, w.Body.Bytes())
	if entries["one.txt"] != "one" || entries["docs/readme.md"] != "readme" || entries["docs/sub/x.txt"] != "x" {
		t.Fatalf("entries = %#v", entries)
	}
}

func TestHandleFSArchiveNestedSelectionPrunedAndCommonNaming(t *testing.T) {
	h := newGitTestHandler(t, false)
	writeProjectFile(t, h.workDir, "src/a.txt", []byte("a"))
	writeProjectFile(t, h.workDir, "src/b.txt", []byte("b"))

	w := archiveGET(t, h, archiveURL("", h.workDir, "zip", "src", "src/a.txt"))
	if w.Code != http.StatusOK {
		t.Fatalf("nested selection = %d body=%s", w.Code, w.Body.String())
	}
	if cd := w.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, `attachment; filename="src.zip"`) {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	entries := readZipEntries(t, w.Body.Bytes())
	if entries["src/a.txt"] != "a" || entries["src/b.txt"] != "b" {
		t.Fatalf("nested entries = %#v", entries)
	}
	if len(entries) != 3 { // src/, src/a.txt, src/b.txt
		t.Fatalf("nested selection duplicated entries: %#v", entries)
	}

	w = archiveGET(t, h, archiveURL("", h.workDir, "tgz", "src/a.txt", "src/b.txt"))
	if w.Code != http.StatusOK {
		t.Fatalf("common-dir selection = %d body=%s", w.Code, w.Body.String())
	}
	if cd := w.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, `attachment; filename="src.tgz"`) {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	entries = readTgzEntries(t, w.Body.Bytes())
	if entries["a.txt"] != "a" || entries["b.txt"] != "b" {
		t.Fatalf("common-dir entries = %#v", entries)
	}
}

func TestHandleFSArchiveSkipsNestedSymlink(t *testing.T) {
	h := newGitTestHandler(t, false)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeProjectFile(t, h.workDir, "folder/real.txt", []byte("ok"))
	if err := os.Symlink(outside, filepath.Join(h.workDir, "folder", "link.txt")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := os.Symlink(filepath.Join(h.workDir, "folder", "real.txt"), filepath.Join(h.workDir, "inside-link.txt")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}

	w := archiveGET(t, h, archiveURL("", h.workDir, "zip", "folder"))
	if w.Code != http.StatusOK {
		t.Fatalf("folder archive = %d body=%s", w.Code, w.Body.String())
	}
	entries := readZipEntries(t, w.Body.Bytes())
	if entries["folder/real.txt"] != "ok" {
		t.Fatalf("missing real file: %#v", entries)
	}
	if _, ok := entries["folder/link.txt"]; ok {
		t.Fatalf("nested symlink was archived: %#v", entries)
	}

	w = archiveGET(t, h, archiveURL("", h.workDir, "zip", "inside-link.txt"))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("top-level symlink archive = %d body=%s, want 400", w.Code, w.Body.String())
	}
}

func TestHandleFSArchiveRejectsBadInputs(t *testing.T) {
	h := newGitTestHandler(t, false)
	writeProjectFile(t, h.workDir, "a.txt", []byte("a"))
	writeProjectFile(t, h.workDir, ".git/config", []byte("git"))
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name   string
		target string
	}{
		{"invalid format", archiveURL("", h.workDir, "rar", "a.txt")},
		{"no paths", archiveURL("", h.workDir, "zip")},
		{"missing path", archiveURL("", h.workDir, "zip", "absent.txt")},
		{"traversal", archiveURL("", h.workDir, "zip", "../"+filepath.Base(filepath.Dir(outside))+"/secret.txt")},
		{"git path", archiveURL("", h.workDir, "zip", ".git/config")},
		{"project root", archiveURL("", h.workDir, "zip", ".")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := archiveGET(t, h, tc.target)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d body=%s, want 400", w.Code, w.Body.String())
			}
		})
	}
}

func TestHandleFSArchiveDashFilename(t *testing.T) {
	h := newGitTestHandler(t, false)
	writeProjectFile(t, h.workDir, "-dash.txt", []byte("dash"))
	writeProjectFile(t, h.workDir, "normal.txt", []byte("normal"))
	for _, format := range []string{"zip", "tgz"} {
		w := archiveGET(t, h, archiveURL("", h.workDir, format, "-dash.txt", "normal.txt"))
		if w.Code != http.StatusOK {
			t.Fatalf("%s archive = %d body=%s", format, w.Code, w.Body.String())
		}
		var entries map[string]string
		if format == "zip" {
			entries = readZipEntries(t, w.Body.Bytes())
		} else {
			entries = readTgzEntries(t, w.Body.Bytes())
		}
		if entries["-dash.txt"] != "dash" || entries["normal.txt"] != "normal" {
			t.Fatalf("%s entries = %#v", format, entries)
		}
	}
}

func TestHandleFSArchiveOverCapIs413(t *testing.T) {
	h := newGitTestHandler(t, false)
	writeProjectFile(t, h.workDir, "big.txt", []byte("0123456789"))
	prev := fsArchiveMaxBytes
	fsArchiveMaxBytes = 4
	t.Cleanup(func() { fsArchiveMaxBytes = prev })

	w := archiveGET(t, h, archiveURL("", h.workDir, "zip", "big.txt"))
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("over-cap archive = %d body=%s, want 413", w.Code, w.Body.String())
	}
}

func TestHandleFSArchiveRouteIsRegistered(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	srv := New("127.0.0.1:0", "", "", nil)
	dir := t.TempDir()
	srv.handler.workDir = dir
	writeProjectFile(t, dir, "routed.txt", []byte("via mux"))
	mux := srv.serveHandler()

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, archiveURL("", dir, "zip", "routed.txt"), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/fs/archive = %d body=%s", rec.Code, rec.Body.String())
	}
	entries := readZipEntries(t, rec.Body.Bytes())
	if entries["routed.txt"] != "via mux" {
		t.Fatalf("entries = %#v", entries)
	}
}

func TestHandleFSArchiveRemoteTgzStreamsOverSSH(t *testing.T) {
	installFakeSSH(t)
	remoteDir := t.TempDir()
	const host = "user@example-host"
	h := newTestHandlerWithRemote(t, host, remoteDir)
	writeProjectFile(t, remoteDir, "docs/readme.md", []byte("remote bytes"))
	writeProjectFile(t, remoteDir, "docs/-dash.txt", []byte("dash"))

	w := archiveGET(t, h, archiveURL(host, remoteDir, "tgz", "docs"))
	if w.Code != http.StatusOK {
		t.Fatalf("remote tgz = %d body=%s", w.Code, w.Body.String())
	}
	if cd := w.Header().Get("Content-Disposition"); !strings.Contains(cd, `filename="docs.tgz"`) {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	entries := readTgzEntries(t, w.Body.Bytes())
	if entries["docs/readme.md"] != "remote bytes" || entries["docs/-dash.txt"] != "dash" {
		t.Fatalf("entries = %#v", entries)
	}
}

func TestHandleFSArchiveRemoteZipStreamsOverSSH(t *testing.T) {
	if _, err := exec.LookPath("zip"); err != nil {
		t.Skip("zip is not installed on this host")
	}
	installFakeSSH(t)
	remoteDir := t.TempDir()
	const host = "user@example-host"
	h := newTestHandlerWithRemote(t, host, remoteDir)
	writeProjectFile(t, remoteDir, "docs/readme.md", []byte("remote zip"))
	writeProjectFile(t, remoteDir, "docs/-dash.txt", []byte("dash"))

	w := archiveGET(t, h, archiveURL(host, remoteDir, "zip", "docs"))
	if w.Code != http.StatusOK {
		t.Fatalf("remote zip = %d body=%s", w.Code, w.Body.String())
	}
	entries := readZipEntries(t, w.Body.Bytes())
	if entries["docs/readme.md"] != "remote zip" || entries["docs/-dash.txt"] != "dash" {
		t.Fatalf("entries = %#v", entries)
	}
}

func TestHandleFSArchiveRemoteRejectsBadInputsAndCap(t *testing.T) {
	installFakeSSH(t)
	remoteDir := t.TempDir()
	const host = "user@example-host"
	h := newTestHandlerWithRemote(t, host, remoteDir)
	writeProjectFile(t, remoteDir, "big.txt", []byte("0123456789"))

	w := archiveGET(t, h, archiveURL(host, remoteDir, "tgz", "../../etc/passwd"))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("remote traversal = %d body=%s, want 400", w.Code, w.Body.String())
	}

	w = archiveGET(t, h, archiveURL(host, remoteDir, "tgz", "absent.txt"))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("remote missing = %d body=%s, want 400", w.Code, w.Body.String())
	}

	prev := fsArchiveRemoteMaxBytes
	fsArchiveRemoteMaxBytes = 4
	t.Cleanup(func() { fsArchiveRemoteMaxBytes = prev })
	w = archiveGET(t, h, archiveURL(host, remoteDir, "tgz", "big.txt"))
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("remote over-cap = %d body=%s, want 413", w.Code, w.Body.String())
	}
}

func compressURL(host, project string) string {
	q := url.Values{}
	q.Set("project", project)
	if host != "" {
		q.Set("host", host)
	}
	return "/api/fs/compress?" + q.Encode()
}

func compressPOST(t *testing.T, h *Handler, target string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, target, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.HandleFSCompress(w, req)
	return w
}

func compressResponsePath(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("compress = %d body=%s", w.Code, w.Body.String())
	}
	var out struct {
		Success bool   `json:"success"`
		Path    string `json:"path"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode compress response: %v body=%s", err, w.Body.String())
	}
	if !out.Success || out.Path == "" {
		t.Fatalf("compress response = %+v", out)
	}
	return out.Path
}

func TestHandleFSCompressLocalZipAndTgz(t *testing.T) {
	h := newGitTestHandler(t, false)
	writeProjectFile(t, h.workDir, "src/a.txt", []byte("alpha"))
	writeProjectFile(t, h.workDir, "src/sub/b.txt", []byte("beta"))
	mkdirProject(t, h.workDir, "src/empty")

	w := compressPOST(t, h, compressURL("", h.workDir), map[string]any{
		"paths":  []string{"src"},
		"format": "zip",
	})
	zipPath := compressResponsePath(t, w)
	if filepath.Base(zipPath) != "src.zip" || filepath.Dir(zipPath) != filepath.Clean(h.workDir) {
		// workDir may be a symlinked path on macOS; compare the directory through EvalSymlinks.
		realDir, _ := filepath.EvalSymlinks(h.workDir)
		if realBase, _ := filepath.EvalSymlinks(filepath.Dir(zipPath)); realBase != realDir {
			t.Fatalf("zip path = %q", zipPath)
		}
	}
	data, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatalf("read zip: %v", err)
	}
	entries := readZipEntries(t, data)
	if entries["src/a.txt"] != "alpha" || entries["src/sub/b.txt"] != "beta" {
		t.Fatalf("zip entries = %#v", entries)
	}
	if _, ok := entries["src/empty/"]; !ok {
		t.Fatalf("empty directory missing: %#v", entries)
	}

	w = compressPOST(t, h, compressURL("", h.workDir), map[string]any{
		"paths":  []string{"src/a.txt"},
		"format": "tgz",
	})
	tgzPath := compressResponsePath(t, w)
	if filepath.Base(tgzPath) != "a.txt.tgz" {
		t.Fatalf("tgz path = %q", tgzPath)
	}
	data, err = os.ReadFile(tgzPath)
	if err != nil {
		t.Fatalf("read tgz: %v", err)
	}
	entries = readTgzEntries(t, data)
	if entries["a.txt"] != "alpha" || len(entries) != 1 {
		t.Fatalf("tgz entries = %#v", entries)
	}
}

func TestHandleFSCompressLocalMultiAndNestedPrune(t *testing.T) {
	h := newGitTestHandler(t, false)
	writeProjectFile(t, h.workDir, "src/a.txt", []byte("a"))
	writeProjectFile(t, h.workDir, "src/sub/b.txt", []byte("b"))
	writeProjectFile(t, h.workDir, "src.zip", []byte("existing"))

	w := compressPOST(t, h, compressURL("", h.workDir), map[string]any{
		"paths":  []string{"src", "src/a.txt"},
		"format": "zip",
	})
	zipPath := compressResponsePath(t, w)
	if filepath.Base(zipPath) != "src copy.zip" {
		t.Fatalf("unique name path = %q", zipPath)
	}
	existing, err := os.ReadFile(filepath.Join(h.workDir, "src.zip"))
	if err != nil {
		t.Fatal(err)
	}
	if string(existing) != "existing" {
		t.Fatalf("existing src.zip was overwritten: %q", existing)
	}
	data, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	entries := readZipEntries(t, data)
	if entries["src/a.txt"] != "a" || entries["src/sub/b.txt"] != "b" {
		t.Fatalf("nested zip entries = %#v", entries)
	}
	if len(entries) != 4 { // src/, src/a.txt, src/sub/, src/sub/b.txt
		t.Fatalf("nested selection duplicated entries: %#v", entries)
	}

	w = compressPOST(t, h, compressURL("", h.workDir), map[string]any{
		"paths":  []string{"src/a.txt", "src/sub/b.txt"},
		"format": "tgz",
	})
	tgzPath := compressResponsePath(t, w)
	if filepath.Base(tgzPath) != "archive.tgz" || filepath.Base(filepath.Dir(tgzPath)) != "src" {
		t.Fatalf("multi tgz path = %q", tgzPath)
	}
	data, err = os.ReadFile(tgzPath)
	if err != nil {
		t.Fatal(err)
	}
	entries = readTgzEntries(t, data)
	if entries["a.txt"] != "a" || entries["sub/b.txt"] != "b" {
		t.Fatalf("multi tgz entries = %#v", entries)
	}
}

func TestHandleFSCompressLocalRejectsBadInputsAndCap(t *testing.T) {
	h := newGitTestHandler(t, false)
	writeProjectFile(t, h.workDir, "a.txt", []byte("a"))
	writeProjectFile(t, h.workDir, ".git/config", []byte("git"))
	writeProjectFile(t, h.workDir, "big.txt", []byte("0123456789"))

	cases := []struct {
		name string
		body map[string]any
	}{
		{"invalid format", map[string]any{"paths": []string{"a.txt"}, "format": "rar"}},
		{"no paths", map[string]any{"paths": []string{}, "format": "zip"}},
		{"missing path", map[string]any{"paths": []string{"absent.txt"}, "format": "zip"}},
		{"traversal", map[string]any{"paths": []string{"../outside.txt"}, "format": "zip"}},
		{"git path", map[string]any{"paths": []string{".git/config"}, "format": "zip"}},
		{"project root", map[string]any{"paths": []string{"."}, "format": "zip"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := compressPOST(t, h, compressURL("", h.workDir), tc.body)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d body=%s, want 400", w.Code, w.Body.String())
			}
		})
	}

	prev := fsArchiveMaxBytes
	fsArchiveMaxBytes = 4
	t.Cleanup(func() { fsArchiveMaxBytes = prev })
	w := compressPOST(t, h, compressURL("", h.workDir), map[string]any{
		"paths":  []string{"big.txt"},
		"format": "zip",
	})
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("over-cap compress = %d body=%s, want 413", w.Code, w.Body.String())
	}
	entries, err := os.ReadDir(h.workDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".zip") || strings.HasPrefix(e.Name(), ".ocode-archive-") {
			t.Fatalf("partial archive left behind: %s", e.Name())
		}
	}
}

func TestHandleFSCompressRouteIsRegistered(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	srv := New("127.0.0.1:0", "", "", nil)
	dir := t.TempDir()
	srv.handler.workDir = dir
	writeProjectFile(t, dir, "routed.txt", []byte("via mux"))
	mux := srv.serveHandler()

	raw, err := json.Marshal(map[string]any{"paths": []string{"routed.txt"}, "format": "zip"})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, compressURL("", dir), bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/fs/compress = %d body=%s", rec.Code, rec.Body.String())
	}
	data, err := os.ReadFile(filepath.Join(dir, "routed.txt.zip"))
	if err != nil {
		t.Fatalf("archive not written: %v", err)
	}
	entries := readZipEntries(t, data)
	if entries["routed.txt"] != "via mux" {
		t.Fatalf("entries = %#v", entries)
	}
}

func TestHandleFSCompressRemoteTgzAndZip(t *testing.T) {
	installFakeSSH(t)
	remoteDir := t.TempDir()
	const host = "user@example-host"
	h := newTestHandlerWithRemote(t, host, remoteDir)
	writeProjectFile(t, remoteDir, "docs/readme.md", []byte("remote tgz"))
	writeProjectFile(t, remoteDir, "docs/-dash.txt", []byte("dash"))

	w := compressPOST(t, h, compressURL(host, remoteDir), map[string]any{
		"paths":  []string{"docs"},
		"format": "tgz",
	})
	tgzPath := compressResponsePath(t, w)
	if filepath.Base(tgzPath) != "docs.tgz" {
		t.Fatalf("remote tgz path = %q", tgzPath)
	}
	data, err := os.ReadFile(filepath.Join(remoteDir, "docs.tgz"))
	if err != nil {
		t.Fatalf("read remote tgz: %v", err)
	}
	entries := readTgzEntries(t, data)
	if entries["docs/readme.md"] != "remote tgz" || entries["docs/-dash.txt"] != "dash" {
		t.Fatalf("remote tgz entries = %#v", entries)
	}

	if _, err := exec.LookPath("zip"); err != nil {
		t.Skip("zip is not installed on this host")
	}
	w = compressPOST(t, h, compressURL(host, remoteDir), map[string]any{
		"paths":  []string{"docs/readme.md", "docs/-dash.txt"},
		"format": "zip",
	})
	zipPath := compressResponsePath(t, w)
	if filepath.Base(zipPath) != "archive.zip" || filepath.Base(filepath.Dir(zipPath)) != "docs" {
		t.Fatalf("remote zip path = %q", zipPath)
	}
	data, err = os.ReadFile(filepath.Join(remoteDir, "docs", "archive.zip"))
	if err != nil {
		t.Fatalf("read remote zip: %v", err)
	}
	entries = readZipEntries(t, data)
	if entries["readme.md"] != "remote tgz" || entries["-dash.txt"] != "dash" {
		t.Fatalf("remote zip entries = %#v", entries)
	}
}

func TestHandleFSCompressRemoteRejectsBadInputsAndCap(t *testing.T) {
	installFakeSSH(t)
	remoteDir := t.TempDir()
	const host = "user@example-host"
	h := newTestHandlerWithRemote(t, host, remoteDir)
	writeProjectFile(t, remoteDir, "big.txt", []byte("0123456789"))

	w := compressPOST(t, h, compressURL(host, remoteDir), map[string]any{
		"paths":  []string{"big.txt"},
		"format": "rar",
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid format = %d body=%s, want 400", w.Code, w.Body.String())
	}

	prev := fsArchiveRemoteMaxBytes
	fsArchiveRemoteMaxBytes = 4
	t.Cleanup(func() { fsArchiveRemoteMaxBytes = prev })
	w = compressPOST(t, h, compressURL(host, remoteDir), map[string]any{
		"paths":  []string{"big.txt"},
		"format": "tgz",
	})
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("remote over-cap compress = %d body=%s, want 413", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(remoteDir, "big.txt.tgz")); !os.IsNotExist(err) {
		t.Fatalf("oversized remote archive was left behind: %v", err)
	}
}

func TestHandleFSCompressRemoteKeepsExistingArchive(t *testing.T) {
	installFakeSSH(t)
	remoteDir := t.TempDir()
	const host = "user@example-host"
	h := newTestHandlerWithRemote(t, host, remoteDir)
	writeProjectFile(t, remoteDir, "docs/readme.md", []byte("remote tgz"))
	writeProjectFile(t, remoteDir, "docs.tgz", []byte("keep me"))

	w := compressPOST(t, h, compressURL(host, remoteDir), map[string]any{
		"paths":  []string{"docs"},
		"format": "tgz",
	})
	tgzPath := compressResponsePath(t, w)
	if filepath.Dir(tgzPath) != remoteDir || filepath.Base(tgzPath) != "docs copy.tgz" {
		t.Fatalf("remote compress path = %q", tgzPath)
	}
	kept, err := os.ReadFile(filepath.Join(remoteDir, "docs.tgz"))
	if err != nil {
		t.Fatal(err)
	}
	if string(kept) != "keep me" {
		t.Fatalf("existing remote archive was overwritten: %q", kept)
	}
	data, err := os.ReadFile(tgzPath)
	if err != nil {
		t.Fatal(err)
	}
	entries := readTgzEntries(t, data)
	if entries["docs/readme.md"] != "remote tgz" {
		t.Fatalf("entries = %#v", entries)
	}
	all, err := os.ReadDir(remoteDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range all {
		if strings.HasPrefix(e.Name(), ".ocode-archive-") {
			t.Fatalf("remote temp archive left behind: %s", e.Name())
		}
	}
}

func TestHandleFSArchiveRemoteZipMissingMarker(t *testing.T) {
	fakeDir := installFakeSSH(t)
	remoteDir := t.TempDir()
	const host = "user@example-host"
	h := newTestHandlerWithRemote(t, host, remoteDir)
	writeProjectFile(t, remoteDir, "docs/readme.md", []byte("remote"))
	// Only the fake ssh shim is on PATH, so `command -v zip` fails inside the
	// remote command; the handler must report the marker, not an exit status.
	t.Setenv("PATH", fakeDir)

	w := archiveGET(t, h, archiveURL(host, remoteDir, "zip", "docs"))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("missing-zip archive = %d body=%s, want 500", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "zip is not installed on the remote host; use tgz instead") {
		t.Fatalf("missing-zip archive body = %s", w.Body.String())
	}
}

func TestHandleFSCompressRemoteZipMissingMarker(t *testing.T) {
	fakeDir := installFakeSSH(t)
	remoteDir := t.TempDir()
	const host = "user@example-host"
	h := newTestHandlerWithRemote(t, host, remoteDir)
	writeProjectFile(t, remoteDir, "docs/readme.md", []byte("remote"))
	t.Setenv("PATH", fakeDir)

	w := compressPOST(t, h, compressURL(host, remoteDir), map[string]any{
		"paths":  []string{"docs"},
		"format": "zip",
	})
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("missing-zip compress = %d body=%s, want 500", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "zip is not installed on the remote host; use tgz instead") {
		t.Fatalf("missing-zip compress body = %s", w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(remoteDir, "docs.zip")); !os.IsNotExist(err) {
		t.Fatalf("missing-zip compress left an archive behind: %v", err)
	}
}

func TestHandleFSArchiveRemoteSkipsNestedGit(t *testing.T) {
	installFakeSSH(t)
	remoteDir := t.TempDir()
	const host = "user@example-host"
	h := newTestHandlerWithRemote(t, host, remoteDir)
	writeProjectFile(t, remoteDir, "docs/readme.md", []byte("remote"))
	writeProjectFile(t, remoteDir, "docs/.git/config", []byte("secret git"))

	for _, format := range []string{"tgz", "zip"} {
		if format == "zip" {
			if _, err := exec.LookPath("zip"); err != nil {
				t.Skip("zip is not installed on this host")
			}
		}
		w := archiveGET(t, h, archiveURL(host, remoteDir, format, "docs"))
		if w.Code != http.StatusOK {
			t.Fatalf("remote %s archive = %d body=%s", format, w.Code, w.Body.String())
		}
		var entries map[string]string
		if format == "zip" {
			entries = readZipEntries(t, w.Body.Bytes())
		} else {
			entries = readTgzEntries(t, w.Body.Bytes())
		}
		if entries["docs/readme.md"] != "remote" {
			t.Fatalf("%s entries = %#v", format, entries)
		}
		for name := range entries {
			if strings.Contains(name, ".git") {
				t.Fatalf("remote %s archive included nested .git entry %q", format, name)
			}
		}
	}
}

func TestHandleFSArchiveCrossDepthEntries(t *testing.T) {
	h := newGitTestHandler(t, false)
	writeProjectFile(t, h.workDir, "a/x.txt", []byte("x"))
	writeProjectFile(t, h.workDir, "b/sub/y.txt", []byte("y"))

	w := archiveGET(t, h, archiveURL("", h.workDir, "zip", "a/x.txt", "b/sub/y.txt"))
	if w.Code != http.StatusOK {
		t.Fatalf("cross-depth archive = %d body=%s", w.Code, w.Body.String())
	}
	if cd := w.Header().Get("Content-Disposition"); !strings.HasPrefix(cd, `attachment; filename="archive.zip"`) {
		t.Fatalf("Content-Disposition = %q", cd)
	}
	entries := readZipEntries(t, w.Body.Bytes())
	if entries["a/x.txt"] != "x" || entries["b/sub/y.txt"] != "y" || len(entries) != 2 {
		t.Fatalf("cross-depth entries = %#v", entries)
	}
}

func TestArchiveSinkCopiesOnlyMeasuredSize(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "measured.txt")
	if err := os.WriteFile(p, []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	overSized := func() *bytes.Reader { return bytes.NewReader([]byte("0123456789")) }

	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	zs := &zipSink{w: zw}
	if err := zs.addFile("f.txt", info, overSized()); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if got := readZipEntries(t, zbuf.Bytes())["f.txt"]; got != "01234" {
		t.Fatalf("zip content = %q, want measured prefix", got)
	}

	var tbuf bytes.Buffer
	gz := gzip.NewWriter(&tbuf)
	tw := tar.NewWriter(gz)
	ts := &tgzSink{gz: gz, tw: tw}
	if err := ts.addFile("f.txt", info, overSized()); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if got := readTgzEntries(t, tbuf.Bytes())["f.txt"]; got != "01234" {
		t.Fatalf("tgz content = %q, want measured prefix", got)
	}
}

func TestWriteLocalArchiveStopsOnCancelledContext(t *testing.T) {
	h := newGitTestHandler(t, false)
	writeProjectFile(t, h.workDir, "a.txt", []byte("a"))
	tmp, err := os.CreateTemp(t.TempDir(), "archive-*")
	if err != nil {
		t.Fatal(err)
	}
	defer tmp.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = writeLocalArchive(ctx, tmp, "zip", map[string]string{"a.txt": filepath.Join(h.workDir, "a.txt")}, []string{"a.txt"}, "", fsArchiveMaxBytes)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("writeLocalArchive error = %v, want context.Canceled", err)
	}
}
