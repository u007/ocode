package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The UI file browser has full access to the machine it browses (user
// decision, 2026-12-25). Any absolute path is served with NO grant, whether or
// not it sits under the active project. Only the AI agent keeps the
// project-root boundary, and nothing here touches that boundary.
//
// These tests pin the LOCAL UI endpoints. Relative paths still resolve against
// project_root and must stay inside it; ".." is refused everywhere.

// uiFullAccessFixture returns the handler, its active project directory, and a
// directory outside every root holding notes.md, sub/inner.md, doc.pdf, clip.mp4
// and app.db.
func uiFullAccessFixture(t *testing.T) (*Handler, string, string) {
	t.Helper()
	h, project := newFilesHandler(t)
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "notes.md"), "outside content\n")
	if err := os.MkdirAll(filepath.Join(outside, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(outside, "sub", "inner.md"), "inner\n")
	writeFile(t, filepath.Join(outside, "doc.pdf"), "%PDF-1.4 outside")
	writeFile(t, filepath.Join(outside, "clip.mp4"), "VIDEO")
	seedDB(t, filepath.Join(outside, "app.db"), `CREATE TABLE t(a INTEGER)`)
	return h, project, outside
}

// uiHasPath reports whether a node path is listed, whatever its kind.
func uiHasPath(got map[string]bool, path string) bool {
	_, ok := got[path]
	return ok
}

// uiTreePaths decodes a tree body and maps each node path to whether it is a
// directory.
func uiTreePaths(t *testing.T, rec *httptest.ResponseRecorder) map[string]bool {
	t.Helper()
	var tree FileTreeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &tree); err != nil {
		t.Fatalf("decode tree %q: %v", rec.Body.String(), err)
	}
	got := map[string]bool{}
	for _, c := range tree.Children {
		got[c.Path] = c.IsDir
	}
	return got
}

func TestUIFullAccess_ContentOutsideProjectNoGrant(t *testing.T) {
	h, project, outside := uiFullAccessFixture(t)
	target := filepath.Join(outside, "notes.md")
	for _, q := range []string{
		"/api/files/content?path=" + url.QueryEscape(target),
		"/api/files/content?path=" + url.QueryEscape(target) + "&project_root=" + url.QueryEscape(project),
		"/api/files/content?path=" + url.QueryEscape(target) + "&project_root=" + url.QueryEscape(outside),
		"/api/files/content?path=notes.md&project_root=" + url.QueryEscape(outside),
	} {
		rec := httptest.NewRecorder()
		h.HandleFileContent(rec, httptest.NewRequest(http.MethodGet, q, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "outside content") {
			t.Errorf("%s: status=%d body=%s, want 200 with the file", q, rec.Code, rec.Body.String())
		}
	}
}

func TestUIFullAccess_RawOutsideProjectNoGrant(t *testing.T) {
	h, project, outside := uiFullAccessFixture(t)
	for _, q := range []string{
		"/api/files/raw?path=" + url.QueryEscape(filepath.Join(outside, "doc.pdf")),
		"/api/files/raw?path=doc.pdf&project_root=" + url.QueryEscape(outside),
		"/api/files/raw?path=" + url.QueryEscape(filepath.Join(outside, "doc.pdf")) + "&project_root=" + url.QueryEscape(project),
	} {
		rec := httptest.NewRecorder()
		h.HandleFileRaw(rec, httptest.NewRequest(http.MethodGet, q, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "%PDF-1.4") {
			t.Errorf("%s: status=%d body=%q, want 200 with the bytes", q, rec.Code, rec.Body.String())
		}
	}
}

func TestUIFullAccess_AccessAndStatOutsideProjectNoGrant(t *testing.T) {
	h, project, outside := uiFullAccessFixture(t)
	target := filepath.Join(outside, "notes.md")

	rec := httptest.NewRecorder()
	h.HandleFileAccess(rec, httptest.NewRequest(http.MethodGet, "/api/files/access?path="+url.QueryEscape(target), nil))
	if rec.Code != http.StatusOK {
		t.Errorf("access absolute: status=%d body=%s, want 200", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.HandleFileAccess(rec, httptest.NewRequest(http.MethodGet, "/api/files/access?path=notes.md&project_root="+url.QueryEscape(outside), nil))
	if rec.Code != http.StatusOK {
		t.Errorf("access relative to outside root: status=%d body=%s, want 200", rec.Code, rec.Body.String())
	}

	// A file outside the active project is reported as existing, with its
	// absolute path, because it has no spelling relative to the project.
	got := fileStat(t, h, target, project)
	if !got.Exists || got.IsDir || got.Path != target {
		t.Errorf("stat outside project: got %+v, want exists, not dir, path=%q", got, target)
	}
	if got := fileStat(t, h, outside, ""); !got.Exists || !got.IsDir {
		t.Errorf("stat outside directory: got %+v, want exists and is_dir", got)
	}
}

func TestUIFullAccess_MediaTokenOutsideProjectNoGrant(t *testing.T) {
	h, _, outside := uiFullAccessFixture(t)
	rec := httptest.NewRecorder()
	h.HandleMediaToken(rec, httptest.NewRequest(http.MethodPost, "/api/files/media-token",
		strings.NewReader(`{"path":"`+filepath.Join(outside, "clip.mp4")+`"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("media token: status=%d body=%s, want 200", rec.Code, rec.Body.String())
	}
}

// Browsing an outside folder with no root anchors node paths to the folder
// itself, the same way a registered project root anchors its own tree.
func TestUIFullAccess_TreeOutsideProjectNoGrant(t *testing.T) {
	h, _, outside := uiFullAccessFixture(t)
	rec := httptest.NewRecorder()
	h.HandleFileTree(rec, httptest.NewRequest(http.MethodGet, "/api/files/tree?depth=1&path="+url.QueryEscape(outside), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("tree outside: status=%d body=%s, want 200", rec.Code, rec.Body.String())
	}
	got := uiTreePaths(t, rec)
	if !uiHasPath(got, "notes.md") {
		t.Errorf("tree outside: children=%v, want notes.md anchored to the folder", got)
	}
	if isDir, ok := got["sub"]; !ok || !isDir {
		t.Errorf("tree outside: children=%v, want sub/ as a directory", got)
	}
}

// Nested expand with root=: the UI names the folder it is browsing, and every
// node path comes back relative to that folder, at any depth.
func TestUIFullAccess_TreeNestedExpandWithRoot(t *testing.T) {
	h, _, outside := uiFullAccessFixture(t)

	rec := httptest.NewRecorder()
	h.HandleFileTree(rec, httptest.NewRequest(http.MethodGet,
		"/api/files/tree?depth=1&root="+url.QueryEscape(outside)+"&path="+url.QueryEscape(outside), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("root expand: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if got := uiTreePaths(t, rec); !uiHasPath(got, "notes.md") || !uiHasPath(got, "sub") {
		t.Fatalf("root expand children = %v, want notes.md and sub", got)
	}

	rec = httptest.NewRecorder()
	h.HandleFileTree(rec, httptest.NewRequest(http.MethodGet,
		"/api/files/tree?depth=1&root="+url.QueryEscape(outside)+"&path="+url.QueryEscape(filepath.Join(outside, "sub")), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("nested expand: status=%d body=%s", rec.Code, rec.Body.String())
	}
	if got := uiTreePaths(t, rec); !uiHasPath(got, "sub/inner.md") {
		t.Fatalf("nested expand children = %v, want sub/inner.md relative to the browsed root", got)
	}
}

func TestUIFullAccess_TreeRootParamRefusals(t *testing.T) {
	h, _, outside := uiFullAccessFixture(t)
	sub := filepath.Join(outside, "sub")
	cases := map[string]string{
		"relative root":    "/api/files/tree?depth=1&root=sub&path=" + url.QueryEscape(sub),
		"missing root":     "/api/files/tree?depth=1&root=" + url.QueryEscape(filepath.Join(outside, "missing")) + "&path=" + url.QueryEscape(sub),
		"path not in root": "/api/files/tree?depth=1&root=" + url.QueryEscape(sub) + "&path=" + url.QueryEscape(outside),
		"dot-dot in root":  "/api/files/tree?depth=1&root=" + url.QueryEscape(outside+"/../"+filepath.Base(outside)) + "&path=" + url.QueryEscape(outside),
		"dot-dot in path":  "/api/files/tree?depth=1&root=" + url.QueryEscape(outside) + "&path=" + url.QueryEscape(outside+"/../x"),
	}
	for name, target := range cases {
		rec := httptest.NewRecorder()
		h.HandleFileTree(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status=%d body=%s, want 400", name, rec.Code, rec.Body.String())
		}
	}
}

func TestUIFullAccess_OpenOutsideProjectNoGrant(t *testing.T) {
	h, project, outside := uiFullAccessFixture(t)
	target := filepath.Join(outside, "notes.md")
	if got, err := h.resolveOpenPath(target, "", "os"); err != nil || got != target {
		t.Errorf("open absolute, no root: got %q err=%v, want %q", got, err, target)
	}
	if got, err := h.resolveOpenPath(target, project, "os"); err != nil || got != target {
		t.Errorf("open absolute, active project root: got %q err=%v, want %q", got, err, target)
	}
	if _, err := h.resolveOpenPath("../notes.md", project, "os"); err == nil {
		t.Errorf("open relative escaping project_root was accepted, want refusal")
	}
}

func TestUIFullAccess_SaveOutsideProjectNoGrant(t *testing.T) {
	h, project, outside := uiFullAccessFixture(t)
	target := filepath.Join(outside, "notes.md")
	save := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.HandleSaveFileContent(rec, httptest.NewRequest(http.MethodPut, "/api/files/content", strings.NewReader(body)))
		return rec
	}

	if rec := save(`{"path":"` + target + `","content":"edited-1"}`); rec.Code != http.StatusOK {
		t.Fatalf("save absolute, no root: status=%d body=%s, want 200", rec.Code, rec.Body.String())
	}
	if got, _ := os.ReadFile(target); string(got) != "edited-1" {
		t.Fatalf("after save absolute: file=%q, want edited-1", got)
	}

	// The active project is named as project_root: an outside absolute path is
	// still written, scoped to its own parent directory.
	if rec := save(`{"path":"` + target + `","content":"edited-2","project_root":"` + project + `"}`); rec.Code != http.StatusOK {
		t.Fatalf("save absolute with active project_root: status=%d body=%s, want 200", rec.Code, rec.Body.String())
	}
	if got, _ := os.ReadFile(target); string(got) != "edited-2" {
		t.Fatalf("after save with project_root: file=%q, want edited-2", got)
	}

	// expected_hash is still the compare-and-write guard.
	stale := `{"path":"` + target + `","content":"x","expected_hash":"not-the-hash"}`
	if rec := save(stale); rec.Code != http.StatusConflict {
		t.Fatalf("stale expected_hash: status=%d body=%s, want 409", rec.Code, rec.Body.String())
	}
	fresh := `{"path":"` + target + `","content":"edited-3","expected_hash":"` + hashContent("edited-2") + `"}`
	if rec := save(fresh); rec.Code != http.StatusOK {
		t.Fatalf("matching expected_hash: status=%d body=%s, want 200", rec.Code, rec.Body.String())
	}

	// A relative escape from the named root is still refused.
	escape := filepath.Join(outside, "..", "escaped.txt")
	if rec := save(`{"path":"../escaped.txt","content":"x","project_root":"` + outside + `"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("relative escape: status=%d body=%s, want 400", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(escape); err == nil {
		t.Fatalf("relative escape wrote %s", escape)
	}
}

func TestUIFullAccess_SearchOutsideProjectNoGrant(t *testing.T) {
	h, _, outside := uiFullAccessFixture(t)
	rec := httptest.NewRecorder()
	h.HandleFileSearch(rec, httptest.NewRequest(http.MethodGet,
		"/api/files/search?q=inner&path="+url.QueryEscape(outside), nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "inner.md") {
		t.Fatalf("search outside: status=%d body=%s, want 200 listing inner.md", rec.Code, rec.Body.String())
	}
}

func TestUIFullAccess_SQLiteOpenOutsideProjectNoGrant(t *testing.T) {
	h, _, outside := uiFullAccessFixture(t)
	rec := httptest.NewRecorder()
	h.HandleDBInfo(rec, httptest.NewRequest(http.MethodGet, "/api/db/info?path="+url.QueryEscape(filepath.Join(outside, "app.db")), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("db info outside: status=%d body=%s, want 200", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"t"`) {
		t.Fatalf("db info outside: body=%s, want table t", rec.Body.String())
	}
}

// Widening the DB reader must not widen its writes: a non-SQLite file is still
// refused by the write guard wherever it sits.
func TestUIFullAccess_SQLiteWriteGuardStillRefusesNonDB(t *testing.T) {
	h, _, outside := uiFullAccessFixture(t)
	plain := filepath.Join(outside, "notes.md")
	if status, msg := h.dbWriteGuard(plain); status != http.StatusBadRequest || msg != "not a SQLite database" {
		t.Fatalf("write guard on text file: status=%d msg=%q, want 400 not a SQLite database", status, msg)
	}
}

func TestUIFullAccess_DotDotStillRefused(t *testing.T) {
	h, project, outside := uiFullAccessFixture(t)
	rec := httptest.NewRecorder()
	h.HandleFileContent(rec, httptest.NewRequest(http.MethodGet,
		"/api/files/content?path="+url.QueryEscape(outside+"/../notes.md"), nil))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("content dot-dot absolute: status=%d, want 400", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.HandleFileTree(rec, httptest.NewRequest(http.MethodGet,
		"/api/files/tree?depth=1&path="+url.QueryEscape(outside+"/../x"), nil))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("tree dot-dot: status=%d, want 400", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.HandleFileContent(rec, httptest.NewRequest(http.MethodGet,
		"/api/files/content?path="+url.QueryEscape("../secret.txt")+"&project_root="+url.QueryEscape(project), nil))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("content dot-dot relative: status=%d, want 400", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.HandleSaveFileContent(rec, httptest.NewRequest(http.MethodPut, "/api/files/content",
		bytes.NewBufferString(`{"path":"`+outside+`/../escaped.txt","content":"x"}`)))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("save dot-dot absolute: status=%d, want 400", rec.Code)
	}
}
