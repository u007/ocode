package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The UI file browser reads and writes OUTSIDE the active project, and a grant
// stays out of the AGENT's permission scope.
//
// The rules these tests pin (user decision, 2026-12-25):
//
//   - An absolute path is served with NO grant, with or without project_root.
//     Grants are the UI's root list; they no longer gate any read or write.
//   - A relative path resolves under project_root and must stay inside it.
//   - Traversal (a literal "..") is still refused.
//   - The agent's permission scope is unaffected by a grant
//     (TestFileGrant_DoesNotWidenAgentScope).

func grantPath(t *testing.T, h *Handler, path string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	body := `{"path":"` + path + `"}`
	h.HandleGrantFilePath(rec, httptest.NewRequest("POST", "/api/files/grant", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("grant: status = %d body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Root string `json:"root"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("grant decode: %v", err)
	}
	if resp.Root == "" {
		t.Fatalf("grant returned no root: %s", rec.Body.String())
	}
	return resp.Root
}

// The grant response carries the requested file in the SAME canonical spelling
// as the granted root, so the web can place it under the root. A file typed
// through a symlink must come back under the resolved root, and a granted
// directory is its own path.
func TestFileGrant_ResponsePathIsCanonicalUnderRoot(t *testing.T) {
	h, _ := newFilesHandler(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "notes.md"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(outside, alias); err != nil {
		t.Fatal(err)
	}
	realOutside, err := filepath.EvalSymlinks(outside)
	if err != nil {
		t.Fatal(err)
	}

	grant := func(path string) (root, file string) {
		t.Helper()
		rec := httptest.NewRecorder()
		body := `{"path":"` + path + `"}`
		h.HandleGrantFilePath(rec, httptest.NewRequest("POST", "/api/files/grant", strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("grant %q: status = %d body=%s", path, rec.Code, rec.Body.String())
		}
		var resp struct {
			Root string `json:"root"`
			Path string `json:"path"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("grant decode: %v", err)
		}
		return resp.Root, resp.Path
	}

	root, file := grant(filepath.Join(alias, "notes.md"))
	if root != realOutside {
		t.Fatalf("root = %q, want the resolved %q", root, realOutside)
	}
	if want := filepath.Join(realOutside, "notes.md"); file != want {
		t.Fatalf("path = %q, want %q (typed through a link, spelled under the resolved root)", file, want)
	}

	root, file = grant(outside)
	if root != realOutside || file != realOutside {
		t.Fatalf("directory grant: root=%q path=%q, want both %q", root, file, realOutside)
	}
}

// The UI browses the whole machine (user decision, 2026-12-25), so a file
// outside the project is readable with no grant. The grant still anchors a
// relative path to its folder and still lists in the UI's root list.
func TestFileGrant_AllowsReadOutsideProject(t *testing.T) {
	h, tmpDir := newFilesHandler(t)
	outside := t.TempDir()
	target := filepath.Join(outside, "notes.md")
	if err := os.WriteFile(target, []byte("outside content"), 0644); err != nil {
		t.Fatal(err)
	}

	// Before any grant: readable.
	rec := httptest.NewRecorder()
	h.HandleFileContent(rec, httptest.NewRequest("GET", "/api/files/content?path="+url.QueryEscape(target), nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "outside content") {
		t.Fatalf("before grant: status = %d body=%s, want 200 with the file", rec.Code, rec.Body.String())
	}

	// After the grant: readable, both as an absolute path and anchored to the
	// granted root.
	root := grantPath(t, h, target)
	// The canonical root is symlink-resolved, so on macOS the temp dir comes
	// back under /private/var. Compare the resolved forms.
	wantRoot := outside
	if real, err := filepath.EvalSymlinks(outside); err == nil {
		wantRoot = real
	}
	if root != wantRoot {
		t.Fatalf("grant root = %q, want %q", root, wantRoot)
	}

	for _, q := range []string{
		"/api/files/content?path=" + url.QueryEscape(target),
		"/api/files/content?path=" + url.QueryEscape("notes.md") + "&project_root=" + url.QueryEscape(root),
		"/api/files/content?path=" + url.QueryEscape(target) + "&project_root=" + url.QueryEscape(root),
	} {
		rec := httptest.NewRecorder()
		h.HandleFileContent(rec, httptest.NewRequest("GET", q, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("after grant %q: status = %d body=%s", q, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "outside content") {
			t.Fatalf("after grant %q: body = %s, want the file content", q, rec.Body.String())
		}
	}
	_ = tmpDir
}

func TestFileGrant_AllowsSaveOutsideProject(t *testing.T) {
	h, _ := newFilesHandler(t)
	outside := t.TempDir()
	target := filepath.Join(outside, "notes.md")
	if err := os.WriteFile(target, []byte("original"), 0644); err != nil {
		t.Fatal(err)
	}

	// Without any grant the UI saves the file too (user decision, 2026-12-25).
	rec := httptest.NewRecorder()
	h.HandleSaveFileContent(rec, httptest.NewRequest("PUT", "/api/files/content",
		strings.NewReader(`{"path":"`+target+`","content":"before-grant"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("before grant: status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	if data, _ := os.ReadFile(target); string(data) != "before-grant" {
		t.Fatalf("before grant: file = %q, want before-grant", string(data))
	}
	if err := os.WriteFile(target, []byte("original"), 0644); err != nil {
		t.Fatal(err)
	}

	// With the grant the write succeeds and the file is changed.
	root := grantPath(t, h, target)
	rec2 := httptest.NewRecorder()
	h.HandleSaveFileContent(rec2, httptest.NewRequest("PUT", "/api/files/content",
		strings.NewReader(`{"path":"notes.md","content":"edited","project_root":"`+root+`"}`)))
	if rec2.Code != http.StatusOK {
		t.Fatalf("after grant: status = %d body=%s", rec2.Code, rec2.Body.String())
	}
	data, _ := os.ReadFile(target)
	if string(data) != "edited" {
		t.Fatalf("after grant: file content = %q, want %q", string(data), "edited")
	}
}

// A grant covers the granted DIRECTORY, not the whole disk.
func TestFileGrant_SiblingFileInGrantedDirIsAllowed(t *testing.T) {
	h, _ := newFilesHandler(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "a.txt"), []byte("a"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "b.txt"), []byte("b"), 0644); err != nil {
		t.Fatal(err)
	}
	grantPath(t, h, filepath.Join(outside, "a.txt"))

	rec := httptest.NewRecorder()
	h.HandleFileContent(rec, httptest.NewRequest("GET", "/api/files/content?path="+url.QueryEscape(filepath.Join(outside, "b.txt")), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("sibling file: status = %d body=%s", rec.Code, rec.Body.String())
	}
}

// A grant is the UI's root-list entry, not a gate: a path outside the granted
// folder is readable too (user decision, 2026-12-25).
func TestFileGrant_GrantDoesNotGateOtherPaths(t *testing.T) {
	h, _ := newFilesHandler(t)
	granted := t.TempDir()
	elsewhere := t.TempDir()
	target := filepath.Join(elsewhere, "secret.txt")
	if err := os.WriteFile(target, []byte("secret"), 0644); err != nil {
		t.Fatal(err)
	}
	grantPath(t, h, granted)

	rec := httptest.NewRecorder()
	h.HandleFileContent(rec, httptest.NewRequest("GET", "/api/files/content?path="+url.QueryEscape(target), nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("status = %d body=%s, want 200 with the file", rec.Code, rec.Body.String())
	}
}

// Revoking a grant removes the folder from the UI's root list only: reads of
// absolute paths do not depend on it (user decision, 2026-12-25).
func TestFileGrant_RevokeDoesNotGateReads(t *testing.T) {
	h, _ := newFilesHandler(t)
	outside := t.TempDir()
	target := filepath.Join(outside, "notes.md")
	if err := os.WriteFile(target, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	root := grantPath(t, h, target)

	rec := httptest.NewRecorder()
	h.HandleRevokeFilePath(rec, httptest.NewRequest("DELETE", "/api/files/grant",
		strings.NewReader(`{"path":"`+root+`"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke: status = %d body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Revoked bool `json:"revoked"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("revoke decode: %v", err)
	}
	if !resp.Revoked {
		t.Fatalf("revoke reported revoked=false: %s", rec.Body.String())
	}

	rec2 := httptest.NewRecorder()
	h.HandleFileContent(rec2, httptest.NewRequest("GET", "/api/files/content?path="+url.QueryEscape(target), nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("after revoke: status = %d, want 200 (body=%s)", rec2.Code, rec2.Body.String())
	}
}

// The grant must not become a traversal hole.
func TestFileGrant_TraversalStillRefused(t *testing.T) {
	h, _ := newFilesHandler(t)
	outside := t.TempDir()
	target := filepath.Join(outside, "notes.md")
	if err := os.WriteFile(target, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	root := grantPath(t, h, target)

	// A ".." component in the raw request value is refused even when the
	// granted root is named.
	rec := httptest.NewRecorder()
	h.HandleFileContent(rec, httptest.NewRequest("GET",
		"/api/files/content?path="+url.QueryEscape("../secret.txt")+"&project_root="+url.QueryEscape(root), nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("traversal: status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
	}
}

// The grant must not let the WRITE surface escape the granted directory.
func TestFileGrant_SaveCannotEscapeGrantedDir(t *testing.T) {
	h, _ := newFilesHandler(t)
	outside := t.TempDir()
	target := filepath.Join(outside, "notes.md")
	if err := os.WriteFile(target, []byte("original"), 0644); err != nil {
		t.Fatal(err)
	}
	root := grantPath(t, h, target)

	rec := httptest.NewRecorder()
	h.HandleSaveFileContent(rec, httptest.NewRequest("PUT", "/api/files/content",
		strings.NewReader(`{"path":"../escaped.txt","content":"x","project_root":"`+root+`"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
	}
}

// A grant is EDITOR-ONLY: it must not enter the agent's permission scope.
func TestFileGrant_DoesNotWidenAgentScope(t *testing.T) {
	h, _ := newFilesHandler(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "notes.md"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	grantPath(t, h, filepath.Join(outside, "notes.md"))

	// The file surfaces' root set includes the grant…
	if !h.pathWithinAnyFileRoot(filepath.Join(outside, "notes.md")) {
		t.Fatal("grant did not reach the file access roots")
	}
	// …but the DB browser's root set (which mirrors the agent's project
	// boundary) must NOT include it.
	for _, root := range h.dbRoots() {
		if root == outside {
			t.Fatalf("grant leaked into the DB/agent root set: %v", h.dbRoots())
		}
	}
	if h.pathWithinAllowedRoots(filepath.Join(outside, "notes.md")) {
		t.Fatal("grant leaked into pathWithinAllowedRoots")
	}
}

// The list endpoint reports the current grants.
func TestFileGrant_ListReportsGrants(t *testing.T) {
	h, _ := newFilesHandler(t)
	outside := t.TempDir()
	root := grantPath(t, h, outside)

	rec := httptest.NewRecorder()
	h.HandleListFileGrants(rec, httptest.NewRequest("GET", "/api/files/grants", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Roots []string `json:"roots"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	found := false
	for _, r := range resp.Roots {
		if r == root {
			found = true
		}
	}
	if !found {
		t.Fatalf("grant list %v does not contain %q", resp.Roots, root)
	}
}

// An absolute path with no project_root is read wherever it is (user decision,
// 2026-12-25). The raw endpoint follows the same rule.
func TestFileContent_AbsolutePathWithoutRootIsReadable(t *testing.T) {
	h, _ := newFilesHandler(t)
	outside := t.TempDir()
	target := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(target, []byte("secret"), 0644); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	h.HandleFileContent(rec, httptest.NewRequest("GET", "/api/files/content?path="+url.QueryEscape(target), nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("content: status = %d body=%s, want 200 with the file", rec.Code, rec.Body.String())
	}

	if err := os.WriteFile(filepath.Join(outside, "pic.png"), []byte("PNG"), 0644); err != nil {
		t.Fatal(err)
	}
	rec2 := httptest.NewRecorder()
	h.HandleFileRaw(rec2, httptest.NewRequest("GET", "/api/files/raw?path="+url.QueryEscape(filepath.Join(outside, "pic.png")), nil))
	if rec2.Code != http.StatusOK || rec2.Body.String() != "PNG" {
		t.Fatalf("raw: status = %d body=%q, want 200 with the bytes", rec2.Code, rec2.Body.String())
	}
}

// A granted directory is browsable as a tree root too, so the Files tab can
// list it.
func TestFileGrant_GrantedDirIsTreeRoot(t *testing.T) {
	h, _ := newFilesHandler(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "a.txt"), []byte("a"), 0644); err != nil {
		t.Fatal(err)
	}
	root := grantPath(t, h, outside)

	rec := httptest.NewRecorder()
	h.HandleFileTree(rec, httptest.NewRequest("GET", "/api/files/tree?path="+url.QueryEscape(root)+"&depth=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("tree: status = %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "a.txt") {
		t.Fatalf("tree body = %s, want a.txt", rec.Body.String())
	}
}

// A grant nested in a broader saved project that is spelled through a symlink
// (a saved "/tmp" over a grant under /private/tmp) must anchor its own tree.
// Anchored to the project, node paths came back as "../private/tmp/…" and the
// editor, preview and reveal all refused them as outside the project root.
func TestFileGrant_TreeAnchorsToGrantNestedInSymlinkedProject(t *testing.T) {
	h, _ := newFilesHandler(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	granted := filepath.Join(base, "real", "sub")
	if err := os.MkdirAll(granted, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(granted, "a.png"), []byte("PNG"), 0644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(filepath.Join(base, "real"), link); err != nil {
		t.Fatal(err)
	}
	h.projects = newTestProjectStore(t, link)
	root := grantPath(t, h, granted)

	rec := httptest.NewRecorder()
	h.HandleFileTree(rec, httptest.NewRequest("GET", "/api/files/tree?path="+url.QueryEscape(root)+"&depth=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("tree: status = %d body=%s", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); !strings.Contains(body, `"path":"a.png"`) || strings.Contains(body, "..") {
		t.Fatalf("tree body = %s, want a.png anchored to the grant", body)
	}

	rec = httptest.NewRecorder()
	h.HandleFileRaw(rec, httptest.NewRequest("GET", "/api/files/raw?path=a.png&project_root="+url.QueryEscape(root), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("raw: status = %d body=%s", rec.Code, rec.Body.String())
	}
}

// The PREVIEW surfaces (pdf/docx/pptx/excel/image/mermaid) read their bytes
// through /api/files/raw, NOT /api/files/content. A grant must cover that path
// too, or "the editor can open it" would be true while the preview stayed
// broken — half the feature.
func TestFileGrant_AllowsRawPreviewOutsideProject(t *testing.T) {
	h, _ := newFilesHandler(t)
	outside := t.TempDir()
	target := filepath.Join(outside, "doc.pdf")
	if err := os.WriteFile(target, []byte("%PDF-1.4 test"), 0644); err != nil {
		t.Fatal(err)
	}

	// Before any grant the raw read works (user decision, 2026-12-25).
	rec := httptest.NewRecorder()
	h.HandleFileRaw(rec, httptest.NewRequest("GET", "/api/files/raw?path="+url.QueryEscape(target), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("before grant: status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	root := grantPath(t, h, target)
	for _, q := range []string{
		"/api/files/raw?path=" + url.QueryEscape(target),
		"/api/files/raw?path=" + url.QueryEscape("doc.pdf") + "&project_root=" + url.QueryEscape(root),
	} {
		rec := httptest.NewRecorder()
		h.HandleFileRaw(rec, httptest.NewRequest("GET", q, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("after grant %q: status = %d body=%s", q, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "%PDF-1.4") {
			t.Fatalf("after grant %q: body = %q, want the file bytes", q, rec.Body.String())
		}
	}
}

// The media TOKEN endpoint is the other preview path (audio/video elements
// cannot send an Authorization header, so they ask for a token first). It must
// accept a granted directory as the anchor for the same reason.
func TestFileGrant_AllowsMediaTokenOutsideProject(t *testing.T) {
	h, _ := newFilesHandler(t)
	outside := t.TempDir()
	target := filepath.Join(outside, "clip.mp4")
	if err := os.WriteFile(target, []byte("VIDEO"), 0644); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	h.HandleMediaToken(rec, httptest.NewRequest("POST", "/api/files/media-token",
		strings.NewReader(`{"path":"`+target+`"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("before grant: status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}

	root := grantPath(t, h, target)
	rec2 := httptest.NewRecorder()
	h.HandleMediaToken(rec2, httptest.NewRequest("POST", "/api/files/media-token",
		strings.NewReader(`{"path":"clip.mp4","project_root":"`+root+`"}`)))
	if rec2.Code != http.StatusOK {
		t.Fatalf("after grant: status = %d body=%s", rec2.Code, rec2.Body.String())
	}
}

// A chat link spells a home-directory file as "~/…". Only the server can expand
// it (it owns $HOME). The expanded absolute path is read with or without a grant
// (user decision, 2026-12-25).
func TestFileGrant_HomeTildePathExpands(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	target := filepath.Join(home, ".agent", "diagrams", "fastbrowse.src.html")
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("home diagram"), 0644); err != nil {
		t.Fatal(err)
	}
	h, _ := newFilesHandler(t)
	tilde := "~/.agent/diagrams/fastbrowse.src.html"

	rec := httptest.NewRecorder()
	h.HandleFileContent(rec, httptest.NewRequest("GET", "/api/files/content?path="+url.QueryEscape(tilde), nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "home diagram") {
		t.Fatalf("before grant: status = %d body = %s, want the file content", rec.Code, rec.Body.String())
	}

	grantPath(t, h, target)

	rec = httptest.NewRecorder()
	h.HandleFileContent(rec, httptest.NewRequest("GET", "/api/files/content?path="+url.QueryEscape(tilde), nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "home diagram") {
		t.Fatalf("after grant: status = %d body = %s, want the file content", rec.Code, rec.Body.String())
	}
}

// The tab-open probe (GET /api/files/access) answers containment only. It must
// admit what the raw read admits and refuse what it refuses, without reading
// the file. Preview-only kinds (images, pdf, office, media) rely on it.
func TestFileAccess_InProjectRelativePathIsOK(t *testing.T) {
	h, tmpDir := newFilesHandler(t)
	if err := os.WriteFile(filepath.Join(tmpDir, "shot.png"), []byte("png"), 0644); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	h.HandleFileAccess(rec, httptest.NewRequest("GET", "/api/files/access?path=shot.png&project_root="+url.QueryEscape(tmpDir), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
}

// The access probe admits an outside file with no grant (user decision,
// 2026-12-25), whether or not the active project is named as project_root.
func TestFileAccess_OutsidePathNeedsNoGrant(t *testing.T) {
	h, tmpDir := newFilesHandler(t)
	outside := t.TempDir()
	target := filepath.Join(outside, "deck.pptx")
	if err := os.WriteFile(target, []byte("pptx"), 0644); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	h.HandleFileAccess(rec, httptest.NewRequest("GET", "/api/files/access?path="+url.QueryEscape(target)+"&project_root="+url.QueryEscape(tmpDir), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("active project_root: status = %d body=%s, want 200", rec.Code, rec.Body.String())
	}

	// The web still passes the granted root back as project_root (see grant.root).
	root := grantPath(t, h, target)
	rec = httptest.NewRecorder()
	h.HandleFileAccess(rec, httptest.NewRequest("GET", "/api/files/access?path="+url.QueryEscape(target)+"&project_root="+url.QueryEscape(root), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("after grant: status = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
}

func TestFileAccess_SymlinkedProjectRootIsOK(t *testing.T) {
	h, tmpDir := newFilesHandler(t)
	if err := os.WriteFile(filepath.Join(tmpDir, "shot.png"), []byte("png"), 0644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "project-link")
	if err := os.Symlink(tmpDir, link); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	h.HandleFileAccess(rec, httptest.NewRequest("GET", "/api/files/access?path=shot.png&project_root="+url.QueryEscape(link), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s, want 200 via symlinked project root", rec.Code, rec.Body.String())
	}
}

func fileStat(t *testing.T, h *Handler, path, root string) fileStatResponse {
	t.Helper()
	rec := httptest.NewRecorder()
	h.HandleFileStat(rec, httptest.NewRequest("GET", "/api/files/stat?path="+url.QueryEscape(path)+"&project_root="+url.QueryEscape(root), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
	var got fileStatResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return got
}

// The ctrl/cmd+p picker stats the typed text so a direct path hit is listed
// first without waiting for the tree walk.
func TestFileStat_ReportsFileDirAndMissing(t *testing.T) {
	h, tmpDir := newFilesHandler(t)
	if err := os.MkdirAll(filepath.Join(tmpDir, "a", "b"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "a", "f.txt"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := fileStat(t, h, "a/b", tmpDir); !got.Exists || !got.IsDir {
		t.Fatalf("dir: got %+v, want exists+is_dir", got)
	}
	if got := fileStat(t, h, "a/f.txt", tmpDir); !got.Exists || got.IsDir {
		t.Fatalf("file: got %+v, want exists, not dir", got)
	}
	if got := fileStat(t, h, "a/missing", tmpDir); got.Exists {
		t.Fatalf("missing: got %+v, want exists=false", got)
	}
}

// The picker dedupes a direct hit against tree rows and opens the path the
// tree would, so an existing entry reports the tree's spelling whatever the
// typed one was (./ segments, doubled or trailing slashes, absolute paths).
func TestFileStat_ReportsTreeSpelledPath(t *testing.T) {
	h, tmpDir := newFilesHandler(t)
	if err := os.MkdirAll(filepath.Join(tmpDir, "a", "b"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "a", "f.txt"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		typed string
		want  string
		isDir bool
	}{
		{"./a/f.txt", "a/f.txt", false},
		{"a//f.txt", "a/f.txt", false},
		{filepath.Join(tmpDir, "a", "f.txt"), "a/f.txt", false},
		{"a/b/", "a/b", true},
	}
	for _, c := range cases {
		got := fileStat(t, h, c.typed, tmpDir)
		if !got.Exists || got.IsDir != c.isDir || got.Path != c.want {
			t.Fatalf("typed %q: got %+v, want exists path=%q is_dir=%v", c.typed, got, c.want, c.isDir)
		}
	}
}

// An absolute spelling through a symlink alias passes containment but has no
// spelling relative to the lexical project root; it is reported as not found
// rather than with an escaping path the picker cannot open.
// An absolute spelling through a symlink alias has no spelling relative to the
// lexical project root. The UI reads absolute paths (user decision, 2026-12-25),
// so the entry is reported as existing under its absolute spelling.
func TestFileStat_SymlinkAliasOutsideRootReportsAbsolutePath(t *testing.T) {
	h, tmpDir := newFilesHandler(t)
	if err := os.MkdirAll(filepath.Join(tmpDir, "a"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "a", "f.txt"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	real, err := filepath.EvalSymlinks(tmpDir)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "project-link")
	if err := os.Symlink(tmpDir, link); err != nil {
		t.Fatal(err)
	}
	typed := filepath.Join(real, "a", "f.txt")
	got := fileStat(t, h, typed, link)
	if !got.Exists || got.IsDir || got.Path != typed {
		t.Fatalf("alias spelling: got %+v, want exists, path=%q", got, typed)
	}
}

func TestFileStat_OutsideRootIsNotFound(t *testing.T) {
	h, tmpDir := newFilesHandler(t)
	if got := fileStat(t, h, "../etc", tmpDir); got.Exists {
		t.Fatalf("outside root: got %+v, want exists=false", got)
	}
}
