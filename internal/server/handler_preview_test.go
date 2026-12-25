package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHandleFileRawServesPreviewable(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler()
	h.SetWorkDir(dir)

	cases := []struct {
		name    string
		file    string
		payload []byte
		wantCT  string
	}{
		{"pdf", "report.pdf", []byte("%PDF-1.4 fake"), "application/pdf"},
		{"xlsx", "book.xlsx", []byte("PK\x03\x04 fake"), "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"},
		{"xlsm", "macros.xlsm", []byte("PK\x03\x04 fake"), "application/vnd.ms-excel.sheet.macroEnabled.12"},
		{"xls", "legacy.xls", []byte("\xd0\xcf\x11\xe0 fake"), "application/vnd.ms-excel"},
		{"csv", "data.csv", []byte("a,b\n1,2\n"), "text/csv; charset=utf-8"},
		{"mdx", "page.mdx", []byte("# Hi\n\n<Chart />\n"), "text/markdown; charset=utf-8"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(dir, tc.file), tc.payload, 0o644); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest("GET", "/api/files/raw?path="+url.QueryEscape(tc.file), nil)
			rec := httptest.NewRecorder()
			h.HandleFileRaw(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
			}
			if ct := rec.Header().Get("Content-Type"); ct != tc.wantCT {
				t.Errorf("content-type = %q, want %q", ct, tc.wantCT)
			}
			if rec.Body.String() != string(tc.payload) {
				t.Error("body bytes mismatch")
			}
		})
	}
}

// TestHandleFileRawServesImageUnderProjectRoot pins the contract the markdown
// viewer's image resolution relies on: a RELATIVE path anchored to
// project_root, and an absolute path inside it, both serve the image bytes.
func TestHandleFileRawServesImageUnderProjectRoot(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler()
	h.SetWorkDir(dir)
	shot := filepath.Join(dir, "preview-screenshots", "home_1440.png")
	if err := os.MkdirAll(filepath.Dir(shot), 0o755); err != nil {
		t.Fatal(err)
	}
	payload := []byte("\x89PNG\r\n\x1a\n")
	if err := os.WriteFile(shot, payload, 0o644); err != nil {
		t.Fatal(err)
	}

	for name, file := range map[string]string{
		"relative": "preview-screenshots/home_1440.png",
		"absolute": shot,
	} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			query := "/api/files/raw?path=" + url.QueryEscape(file) + "&project_root=" + url.QueryEscape(dir)
			h.HandleFileRaw(rec, httptest.NewRequest("GET", query, nil))

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
			}
			if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
				t.Errorf("content-type = %q, want image/png", ct)
			}
			if rec.Body.String() != string(payload) {
				t.Error("body bytes mismatch")
			}
		})
	}
}

func TestHandleFileRawRejects(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler()
	h.SetWorkDir(dir)

	exe := filepath.Join(dir, "app.exe")
	if err := os.WriteFile(exe, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name  string
		query string
		want  int
	}{
		{"missing path", "/api/files/raw", http.StatusBadRequest},
		{"unknown ext", "/api/files/raw?path=" + url.QueryEscape("app.exe"), http.StatusBadRequest},
		{"traversal", "/api/files/raw?path=" + url.QueryEscape("../../etc/passwd"), http.StatusBadRequest},
		{"not found", "/api/files/raw?path=" + url.QueryEscape("missing.pdf"), http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.HandleFileRaw(rec, httptest.NewRequest("GET", tc.query, nil))
			if rec.Code != tc.want {
				t.Errorf("status = %d, want %d (body=%s)", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

func TestHandleFileRawRemote(t *testing.T) {
	// Remote branch (?host=): same allowlist/cap/found contract as local,
	// served from the remote host through the fake-ssh shim.
	installFakeSSH(t)
	remoteDir := t.TempDir()
	payload := []byte("%PDF-1.4 fake remote")
	if err := os.WriteFile(filepath.Join(remoteDir, "report.pdf"), payload, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(remoteDir, "app.exe"), []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := newTestHandlerWithRemote(t, "ci.local", remoteDir)

	get := func(query string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.HandleFileRaw(rec, httptest.NewRequest("GET", query, nil))
		return rec
	}

	t.Run("serves remote bytes with content type", func(t *testing.T) {
		rec := get("/api/files/raw?host=ci.local&project_root=" + url.QueryEscape(remoteDir) + "&path=" + url.QueryEscape("report.pdf"))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/pdf" {
			t.Errorf("content-type = %q, want application/pdf", ct)
		}
		if rec.Body.String() != string(payload) {
			t.Error("body bytes mismatch")
		}
	})

	t.Run("rejects non-previewable ext remotely", func(t *testing.T) {
		rec := get("/api/files/raw?host=ci.local&project_root=" + url.QueryEscape(remoteDir) + "&path=" + url.QueryEscape("app.exe"))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("rejects traversal remotely", func(t *testing.T) {
		rec := get("/api/files/raw?host=ci.local&project_root=" + url.QueryEscape(remoteDir) + "&path=" + url.QueryEscape("../../etc/passwd"))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("maps missing remote file to 404", func(t *testing.T) {
		rec := get("/api/files/raw?host=ci.local&project_root=" + url.QueryEscape(remoteDir) + "&path=" + url.QueryEscape("missing.pdf"))
		if rec.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("unregistered host is 400, not a local read", func(t *testing.T) {
		rec := get("/api/files/raw?host=nobody.local&project_root=" + url.QueryEscape(remoteDir) + "&path=" + url.QueryEscape("report.pdf"))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}

func TestHandleOpenFileRejectsBadMode(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler()
	h.SetWorkDir(dir)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.HandleOpenFile(rec, httptest.NewRequest("POST", "/api/files/open", strings.NewReader(`{"path":"a.txt","mode":"bogus"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
	}
}

func TestResolveOpenPathProjectRoot(t *testing.T) {
	dir := t.TempDir()
	h := NewHandler()
	h.SetWorkDir(dir)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Any existing directory is an accepted project_root (user decision,
	// 2026-12-25): the relative path resolves under it.
	otherRoot := t.TempDir()
	if got, err := h.resolveOpenPath("a.txt", otherRoot, ""); err != nil || got != filepath.Join(otherRoot, "a.txt") {
		t.Errorf("existing unknown project root: got %q err=%v, want it resolved under that root", got, err)
	}
	// A project_root that is not an existing directory is still rejected.
	if _, err := h.resolveOpenPath("a.txt", filepath.Join(otherRoot, "missing"), ""); err == nil {
		t.Error("expected rejection for a project root that does not exist")
	}
	// Escape from the project root is rejected.
	if _, err := h.resolveOpenPath("../outside.txt", dir, ""); err == nil {
		t.Error("expected rejection for path outside project root")
	}
	// Inside the root resolves.
	got, err := h.resolveOpenPath("a.txt", dir, "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != filepath.Join(dir, "a.txt") {
		t.Errorf("got %q", got)
	}
}

// TestPreviewRawCoversOfficeSet pins the office formats servable as raw
// preview bytes. It must stay synchronized with previewOpenKinds in
// internal/tool/preview.go (AI tool allowlist) and kindByExt in
// web/src/lib/previewKind.ts (renderer routing). Legacy .doc/.ppt are
// intentionally absent: they go through the OS-open fallback, and the raw
// endpoint must never become an arbitrary-binary channel.
func TestPreviewRawCoversOfficeSet(t *testing.T) {
	office := map[string]string{
		".pdf":  "application/pdf",
		".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
		".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		".xlsm": "application/vnd.ms-excel.sheet.macroEnabled.12",
		".xls":  "application/vnd.ms-excel",
		".csv":  "text/csv; charset=utf-8",
	}
	for ext, wantCT := range office {
		got, ok := previewRawTypes[ext]
		if !ok {
			t.Errorf("previewRawTypes missing %q", ext)
			continue
		}
		if got != wantCT {
			t.Errorf("previewRawTypes[%q] = %q, want %q", ext, got, wantCT)
		}
	}
	// Audio/video are browser-playable containers only.
	media := map[string]string{
		".mp3":  "audio/mpeg",
		".m4a":  "audio/mp4",
		".wav":  "audio/wav",
		".ogg":  "audio/ogg",
		".flac": "audio/flac",
		".mp4":  "video/mp4",
		".webm": "video/webm",
		".mov":  "video/quicktime",
	}
	for ext, wantCT := range media {
		if got := previewRawTypes[ext]; got != wantCT {
			t.Errorf("previewRawTypes[%q] = %q, want %q", ext, got, wantCT)
		}
	}
	// 3D models rendered by Model3DViewer. `.gltf` stays out (external
	// buffers/textures); `.blend`/`.3ds` have no browser loader.
	models3d := map[string]string{
		".glb": "model/gltf-binary",
		".stl": "model/stl",
		".obj": "text/plain; charset=utf-8",
		".fbx": "application/octet-stream",
	}
	for ext, wantCT := range models3d {
		if got := previewRawTypes[ext]; got != wantCT {
			t.Errorf("previewRawTypes[%q] = %q, want %q", ext, got, wantCT)
		}
	}
	// Markdown family (incl. MDX): the raw endpoint serves source bytes as
	// text/markdown; .mdx is previewed through MarkdownViewer, not a binary
	// renderer.
	markdown := map[string]string{
		".md":       "text/markdown; charset=utf-8",
		".markdown": "text/markdown; charset=utf-8",
		".mdx":      "text/markdown; charset=utf-8",
	}
	for ext, wantCT := range markdown {
		if got := previewRawTypes[ext]; got != wantCT {
			t.Errorf("previewRawTypes[%q] = %q, want %q", ext, got, wantCT)
		}
	}
	for _, legacy := range []string{".doc", ".ppt", ".exe", ".mkv", ".avi"} {
		if _, ok := previewRawTypes[legacy]; ok {
			t.Errorf("previewRawTypes must not serve %q", legacy)
		}
	}
}

// TestPreviewRawCapSplitsMedia guards the two budget tiers: audio/video get
// the larger media cap, everything else the document cap.
func TestPreviewRawCapSplitsMedia(t *testing.T) {
	for _, ct := range []string{"audio/mpeg", "audio/mp4", "video/mp4", "video/webm"} {
		if got := previewRawCap(ct); got != previewRawMediaMaxBytes {
			t.Errorf("previewRawCap(%q) = %d, want media cap %d", ct, got, previewRawMediaMaxBytes)
		}
	}
	for _, ct := range []string{"application/pdf", "image/png", "text/csv; charset=utf-8"} {
		if got := previewRawCap(ct); got != previewRawMaxBytes {
			t.Errorf("previewRawCap(%q) = %d, want doc cap %d", ct, got, previewRawMaxBytes)
		}
	}
	if previewRawMediaMaxBytes <= previewRawMaxBytes {
		t.Errorf("media cap (%d) must exceed the document cap (%d)", previewRawMediaMaxBytes, previewRawMaxBytes)
	}
}
