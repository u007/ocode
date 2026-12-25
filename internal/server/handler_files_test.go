package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/projects"
)

func newFilesHandler(t *testing.T) (*Handler, string) {
	t.Helper()
	tmpDir := t.TempDir()
	h := NewHandler()
	h.SetWorkDir(tmpDir)
	return h, tmpDir
}

// flattenTree returns every node path in the returned tree.
func flattenTree(t *testing.T, nodes []FileNode) []string {
	t.Helper()
	var out []string
	var walk func(ns []FileNode)
	walk = func(ns []FileNode) {
		for _, n := range ns {
			out = append(out, n.Path)
			if n.IsDir {
				walk(n.Children)
			}
		}
	}
	walk(nodes)
	return out
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func TestHandleFileTreeAnchorsToWorkDir(t *testing.T) {
	h, tmpDir := newFilesHandler(t)
	if err := os.WriteFile(filepath.Join(tmpDir, "project.txt"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/files/tree", nil)
	h.HandleFileTree(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp FileTreeResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	paths := flattenTree(t, resp.Children)
	if !contains(paths, "project.txt") {
		t.Fatalf("expected tree anchored to workDir to contain project.txt, got %v", paths)
	}
	// The tree must not contain the test process CWD files (the package dir)
	// — the pre-fix behavior of anchoring to ".".
	if contains(paths, "handler_files.go") {
		t.Fatalf("tree leaked process CWD files; expected workDir anchor, got %v", paths)
	}
}

// A persisted expanded directory can be deleted/renamed while another project
// is active, so a stale expand request must read as "gone" (404) rather than a
// generic 500 — the frontend collapses and forgets such a node instead of
// surfacing an error.
func TestHandleFileTreeMissingDirReturns404(t *testing.T) {
	h, tmpDir := newFilesHandler(t)
	if err := os.MkdirAll(filepath.Join(tmpDir, "present"), 0755); err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/files/tree?path="+url.QueryEscape(filepath.Join(tmpDir, "gone"))+"&depth=1", nil)
	h.HandleFileTree(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("missing subtree: expected 404, got %d: %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	r = httptest.NewRequest("GET", "/api/files/tree?path="+url.QueryEscape(filepath.Join(tmpDir, "present"))+"&depth=1", nil)
	h.HandleFileTree(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("present subtree: expected 200, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleFileTreeDepthCap(t *testing.T) {
	h, tmpDir := newFilesHandler(t)
	// sub/deep/leaf.txt is 4 path components deep (within the default cap).
	if err := os.MkdirAll(filepath.Join(tmpDir, "sub", "deep"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "sub", "deep", "leaf.txt"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	// a/b/c/d/very.txt is 5 components deep (beyond the default cap).
	if err := os.MkdirAll(filepath.Join(tmpDir, "a", "b", "c", "d"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "a", "b", "c", "d", "very.txt"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}

	// Default depth: shallow file present, deep file absent.
	w := httptest.NewRecorder()
	h.HandleFileTree(w, httptest.NewRequest("GET", "/api/files/tree", nil))
	var resp FileTreeResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	paths := flattenTree(t, resp.Children)
	if !contains(paths, filepath.Join("sub", "deep", "leaf.txt")) {
		t.Fatalf("expected leaf.txt (depth 4) in default tree, got %v", paths)
	}
	if contains(paths, filepath.Join("a", "b", "c", "d", "very.txt")) {
		t.Fatalf("expected very.txt (depth 5) to be capped out, got %v", paths)
	}

	// depth=0: full tree includes the deep file.
	w2 := httptest.NewRecorder()
	h.HandleFileTree(w2, httptest.NewRequest("GET", "/api/files/tree?depth=0", nil))
	if w2.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w2.Code, w2.Body.String())
	}
	var resp2 FileTreeResponse
	if err := json.Unmarshal(w2.Body.Bytes(), &resp2); err != nil {
		t.Fatalf("decode: %v", err)
	}
	paths2 := flattenTree(t, resp2.Children)
	if !contains(paths2, filepath.Join("a", "b", "c", "d", "very.txt")) {
		t.Fatalf("expected very.txt (depth 5) in depth=0 tree, got %v", paths2)
	}
}

// velo's snapshot store is never source-navigable, so show_hidden=1 must not
// expose it. The exclusion is specific: an unrelated hidden directory still
// appears, proving this is not a blanket hidden ban.
func TestHandleFileTree_HidesVeloEvenWhenHiddenShown(t *testing.T) {
	h, tmpDir := newFilesHandler(t)
	if err := os.MkdirAll(filepath.Join(tmpDir, veloStoreDirName, "objects"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, veloStoreDirName, "objects", "abc"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "visible.go"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(tmpDir, ".hidden-dir"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, ".hidden-dir", "keep.txt"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}

	w := httptest.NewRecorder()
	h.HandleFileTree(w, httptest.NewRequest("GET", "/api/files/tree?show_hidden=1&depth=0", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp FileTreeResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	paths := flattenTree(t, resp.Children)
	for _, p := range paths {
		for _, part := range strings.Split(filepath.ToSlash(p), "/") {
			if part == veloStoreDirName {
				t.Fatalf("velo store leaked into tree with show_hidden=1: %v", paths)
			}
		}
	}
	if !contains(paths, "visible.go") {
		t.Fatalf("expected visible.go in tree, got %v", paths)
	}
	if !contains(paths, ".hidden-dir") {
		t.Fatalf("unrelated hidden dir must still appear with show_hidden=1, got %v", paths)
	}
}

// The file-search walk has the same hard exclusion, independent of
// includeIgnored (the parameter that otherwise re-admits hidden dirs).
func TestFileSearch_HidesVeloEvenWhenIncludeIgnored(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(veloStoreDirName, "objects", "abcd"), "needle\n")
	write("visible.go", "needle\n")

	params := fileSearchParams{
		anchor:         root,
		ignoreRoot:     root,
		keywords:       []string{"needle"},
		includeIgnored: true,
	}
	var got []string
	if _, _, err := searchFiles(context.Background(), params, 100, func(res FileSearchResult) error {
		got = append(got, res.Path)
		return nil
	}); err != nil {
		t.Fatalf("searchFiles: %v", err)
	}
	if !contains(got, "visible.go") {
		t.Fatalf("expected visible.go in search results, got %v", got)
	}
	for _, p := range got {
		for _, part := range strings.Split(filepath.ToSlash(p), "/") {
			if part == veloStoreDirName {
				t.Fatalf("velo store leaked into file search with includeIgnored: %v", got)
			}
		}
	}
}

func TestHandleFileTreePathParam(t *testing.T) {
	h, tmpDir := newFilesHandler(t)
	sub := filepath.Join(tmpDir, "sub")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "in.txt"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}

	// Relative ?path= resolves against workDir.
	w := httptest.NewRecorder()
	h.HandleFileTree(w, httptest.NewRequest("GET", "/api/files/tree?path="+url.QueryEscape("sub"), nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for relative path, got %d: %s", w.Code, w.Body.String())
	}
	var resp FileTreeResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !contains(flattenTree(t, resp.Children), filepath.Join("sub", "in.txt")) {
		t.Fatalf("expected sub/in.txt via relative ?path=, got %v", resp.Children)
	}

	// Absolute ?path= inside workDir works.
	w2 := httptest.NewRecorder()
	h.HandleFileTree(w2, httptest.NewRequest("GET", "/api/files/tree?path="+url.QueryEscape(sub), nil))
	if w2.Code != http.StatusOK {
		t.Fatalf("expected 200 for absolute path, got %d: %s", w2.Code, w2.Body.String())
	}

	// Absolute ?path= outside workDir is browsed: the UI reads the whole machine
	// (user decision, 2026-12-25), anchored to the folder itself.
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	w3 := httptest.NewRecorder()
	h.HandleFileTree(w3, httptest.NewRequest("GET", "/api/files/tree?path="+url.QueryEscape(outside), nil))
	if w3.Code != http.StatusOK {
		t.Fatalf("expected 200 for path outside workDir, got %d: %s", w3.Code, w3.Body.String())
	}
}

func TestHandleFileTreeNestedPathInSelectedProject(t *testing.T) {
	h, _ := newFilesHandler(t)
	projectDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(projectDir, "sub", "deep"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "sub", "deep", "leaf.txt"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}

	projectStore, err := projects.NewStoreAt(filepath.Join(t.TempDir(), "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := projectStore.Add(projectDir); err != nil {
		t.Fatal(err)
	}
	h.projects = projectStore

	// The frontend loads the selected project with an absolute path, then uses
	// that same root when expanding a relative node path.
	rootQuery := "/api/files/tree?path=" + url.QueryEscape(projectDir) + "&depth=1"
	w := httptest.NewRecorder()
	h.HandleFileTree(w, httptest.NewRequest("GET", rootQuery, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for selected project root, got %d: %s", w.Code, w.Body.String())
	}

	nested := filepath.Join(projectDir, "sub")
	nestedQuery := "/api/files/tree?path=" + url.QueryEscape(nested) + "&depth=1"
	w2 := httptest.NewRecorder()
	h.HandleFileTree(w2, httptest.NewRequest("GET", nestedQuery, nil))
	if w2.Code != http.StatusOK {
		t.Fatalf("expected 200 for nested selected-project path, got %d: %s", w2.Code, w2.Body.String())
	}
	var resp FileTreeResponse
	if err := json.Unmarshal(w2.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !contains(flattenTree(t, resp.Children), filepath.Join("sub", "deep")) {
		t.Fatalf("expected nested directory in selected project, got %v", resp.Children)
	}

	// A folder outside every saved project is browsed with no grant (user
	// decision, 2026-12-25).
	outside := t.TempDir()
	badQuery := "/api/files/tree?path=" + url.QueryEscape(outside) + "&depth=1"
	w3 := httptest.NewRecorder()
	h.HandleFileTree(w3, httptest.NewRequest("GET", badQuery, nil))
	if w3.Code != http.StatusOK {
		t.Fatalf("expected 200 for path outside allowed projects, got %d: %s", w3.Code, w3.Body.String())
	}
}

func TestHandleFileTreeSymlinkedDir(t *testing.T) {
	h, tmpDir := newFilesHandler(t)
	// Real directory with a file, linked into the project root.
	target := filepath.Join(t.TempDir(), "realdir")
	if err := os.MkdirAll(target, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "inside.txt"), []byte("linked"), 0644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(tmpDir, "linkdir")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "aaa.txt"), []byte("top"), 0644); err != nil {
		t.Fatal(err)
	}

	// Root listing: the symlinked dir must be a directory with children.
	w := httptest.NewRecorder()
	h.HandleFileTree(w, httptest.NewRequest("GET", "/api/files/tree?depth=2", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp FileTreeResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	var linkNode *FileNode
	var fileIdx, linkIdx = -1, -1
	for i, n := range resp.Children {
		if n.Name == "linkdir" {
			linkNode = &resp.Children[i]
			linkIdx = i
		}
		if n.Name == "aaa.txt" {
			fileIdx = i
		}
	}
	if linkNode == nil {
		t.Fatalf("expected linkdir in tree, got %+v", resp.Children)
	}
	if !linkNode.IsDir {
		t.Fatalf("expected linkdir IsDir=true, got %+v", linkNode)
	}
	if !contains(flattenTree(t, resp.Children), filepath.Join("linkdir", "inside.txt")) {
		t.Fatalf("expected linkdir/inside.txt in tree, got %+v", resp.Children)
	}
	// Linked folders sort with directories, before plain files.
	if fileIdx < 0 {
		t.Fatalf("expected aaa.txt in tree, got %+v", resp.Children)
	}
	if linkIdx > fileIdx {
		t.Fatalf("expected linkdir (dir) before aaa.txt (file), got %+v", resp.Children)
	}

	// Expansion through the symlink must resolve (depth=1 on the link path).
	w2 := httptest.NewRecorder()
	h.HandleFileTree(w2, httptest.NewRequest("GET", "/api/files/tree?path="+url.QueryEscape(link)+"&depth=1", nil))
	if w2.Code != http.StatusOK {
		t.Fatalf("expected 200 expanding symlink dir, got %d: %s", w2.Code, w2.Body.String())
	}

	// Reading a file through the symlink must work with project_root.
	query := "/api/files/content?path=" + url.QueryEscape(filepath.Join("linkdir", "inside.txt")) + "&project_root=" + url.QueryEscape(tmpDir)
	w3 := httptest.NewRecorder()
	h.HandleFileContent(w3, httptest.NewRequest("GET", query, nil))
	if w3.Code != http.StatusOK {
		t.Fatalf("expected 200 reading through symlink, got %d: %s", w3.Code, w3.Body.String())
	}

	// A direct request at the outside target (not via the project link) is
	// browsed too: the UI reads any absolute path (user decision, 2026-12-25).
	w4 := httptest.NewRecorder()
	h.HandleFileTree(w4, httptest.NewRequest("GET", "/api/files/tree?path="+url.QueryEscape(target)+"&depth=1", nil))
	if w4.Code != http.StatusOK {
		t.Fatalf("expected 200 for direct outside path, got %d: %s", w4.Code, w4.Body.String())
	}

	// Traversal through the link ("link/../x") must be rejected even though
	// it collapses lexically: the OS resolves ".." after following the link.
	// NOTE: build the path by concatenation, not filepath.Join — Join cleans
	// ".." away client-side and would not exercise the server guard.
	travQuery := "/api/files/tree?path=" + url.QueryEscape(link+"/../aaa.txt") + "&depth=1"
	w5 := httptest.NewRecorder()
	h.HandleFileTree(w5, httptest.NewRequest("GET", travQuery, nil))
	if w5.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for link/../ traversal, got %d: %s", w5.Code, w5.Body.String())
	}

	// Same traversal guard on file reads.
	travContent := "/api/files/content?path=" + url.QueryEscape("linkdir/../aaa.txt") + "&project_root=" + url.QueryEscape(tmpDir)
	w6 := httptest.NewRecorder()
	h.HandleFileContent(w6, httptest.NewRequest("GET", travContent, nil))
	if w6.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for content link/../ traversal, got %d: %s", w6.Code, w6.Body.String())
	}
}

func TestHandleFileContentResolvesAgainstWorkDir(t *testing.T) {
	h, tmpDir := newFilesHandler(t)
	if err := os.WriteFile(filepath.Join(tmpDir, "a.txt"), []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}

	// Relative path resolves against workDir even though the process CWD
	// (the test package dir) does not contain a.txt.
	w := httptest.NewRecorder()
	h.HandleFileContent(w, httptest.NewRequest("GET", "/api/files/content?path=a.txt", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Content != "hello" {
		t.Fatalf("expected content hello, got %q", resp.Content)
	}
}

func TestHandleFileContentResolvesAgainstAllowedProjectRoot(t *testing.T) {
	h, tmpDir := newFilesHandler(t)
	projectDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(projectDir, "a.txt"), []byte("other project"), 0644); err != nil {
		t.Fatal(err)
	}
	projectStore, err := projects.NewStoreAt(filepath.Join(t.TempDir(), "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := projectStore.Add(projectDir); err != nil {
		t.Fatal(err)
	}
	h.projects = projectStore

	query := "/api/files/content?path=a.txt&project_root=" + url.QueryEscape(projectDir)
	w := httptest.NewRecorder()
	h.HandleFileContent(w, httptest.NewRequest("GET", query, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Content != "other project" {
		t.Fatalf("expected selected project content, got %q", resp.Content)
	}

	outside := filepath.Join(tmpDir, "a.txt")
	if err := os.WriteFile(outside, []byte("work dir"), 0644); err != nil {
		t.Fatal(err)
	}
	// Any existing directory is an accepted project_root now (user decision,
	// 2026-12-25). A relative path resolves under the named root, so the
	// workDir's a.txt is NOT read through it: the other root has no a.txt.
	badQuery := "/api/files/content?path=a.txt&project_root=" + url.QueryEscape(t.TempDir())
	w2 := httptest.NewRecorder()
	h.HandleFileContent(w2, httptest.NewRequest("GET", badQuery, nil))
	if w2.Code != http.StatusNotFound || strings.Contains(w2.Body.String(), "work dir") {
		t.Fatalf("expected 404 and no workDir content, got %d: %s", w2.Code, w2.Body.String())
	}
}

func TestHandleSaveFileContentWritesFile(t *testing.T) {
	h, tmpDir := newFilesHandler(t)
	target := filepath.Join(tmpDir, "a.txt")
	if err := os.WriteFile(target, []byte("original\n"), 0644); err != nil {
		t.Fatal(err)
	}

	body, _ := json.Marshal(map[string]string{"path": target, "content": "changed\n"})
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/files/content", bytes.NewReader(body))
	h.HandleSaveFileContent(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Path  string `json:"path"`
		Saved bool   `json:"saved"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !resp.Saved {
		t.Fatalf("expected saved=true, got %+v", resp)
	}

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "changed\n" {
		t.Fatalf("expected file content %q, got %q", "changed\n", string(got))
	}
}

func TestHandleSaveFileContentResolvesAgainstAllowedProjectRoot(t *testing.T) {
	h, _ := newFilesHandler(t)
	projectDir := t.TempDir()
	target := filepath.Join(projectDir, "a.txt")
	if err := os.WriteFile(target, []byte("original\n"), 0644); err != nil {
		t.Fatal(err)
	}
	projectStore, err := projects.NewStoreAt(filepath.Join(t.TempDir(), "projects.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := projectStore.Add(projectDir); err != nil {
		t.Fatal(err)
	}
	h.projects = projectStore

	body, _ := json.Marshal(map[string]string{
		"path":         "a.txt",
		"content":      "changed\n",
		"project_root": projectDir,
	})
	w := httptest.NewRecorder()
	h.HandleSaveFileContent(w, httptest.NewRequest("PUT", "/api/files/content", bytes.NewReader(body)))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "changed\n" {
		t.Fatalf("expected file content %q, got %q", "changed\n", string(got))
	}
}

func TestHandleSaveFileContentMissingPath(t *testing.T) {
	h, _ := newFilesHandler(t)
	body, _ := json.Marshal(map[string]string{"content": "x"})
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/files/content", bytes.NewReader(body))
	h.HandleSaveFileContent(w, r)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

// An absolute path outside the workDir is saved, scoped to its own parent
// directory (user decision, 2026-12-25). The UI can save any file it opens.
func TestHandleSaveFileContentAcceptsAbsolutePathOutsideWorkDir(t *testing.T) {
	h, _ := newFilesHandler(t)
	outside := filepath.Join(t.TempDir(), "outside.txt")

	body, _ := json.Marshal(map[string]string{"path": outside, "content": "x"})
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/files/content", bytes.NewReader(body))
	h.HandleSaveFileContent(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for an absolute outside path, got %d: %s", w.Code, w.Body.String())
	}
	if got, _ := os.ReadFile(outside); string(got) != "x" {
		t.Fatalf("outside.txt = %q, want x", got)
	}
}

// A literal ".." in the raw path is refused, even when it would resolve to an
// absolute location inside the scope. Client-side cleaning (filepath.Join) hides
// the ".." from the server, so the request spells it out.
func TestHandleSaveFileContentRejectsDotDotEscape(t *testing.T) {
	h, tmpDir := newFilesHandler(t)
	escaping := tmpDir + "/../escaped.txt"

	body, _ := json.Marshal(map[string]string{"path": escaping, "content": "x"})
	w := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/files/content", bytes.NewReader(body))
	h.HandleSaveFileContent(w, r)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for .. escape, got %d: %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(tmpDir), "escaped.txt")); !os.IsNotExist(err) {
		t.Fatalf("a .. escape wrote outside the scope: %v", err)
	}
}

// An over-long line stops bufio.Scanner for that file only. The search must
// skip that file and keep walking: aborting would silently cut off the whole
// project search, which neither caller reports.
func TestSearchFilesSkipsOverLongLineAndContinues(t *testing.T) {
	root := t.TempDir()
	// Exactly 1 MiB of one unterminated line: it passes the size filter
	// (maxSearchFileSize is 1 MiB and the check is `>`) and trips ErrTooLong.
	longLine := bytes.Repeat([]byte("y"), maxSearchFileSize)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), longLine, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.txt"), []byte("needle later\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var got []FileSearchResult
	total, capped, err := searchFiles(context.Background(), fileSearchParams{
		query:    "needle",
		anchor:   root,
		keywords: []string{"needle"},
	}, 100, func(res FileSearchResult) error {
		got = append(got, res)
		return nil
	})
	if err != nil {
		t.Fatalf("searchFiles aborted on an over-long line: %v", err)
	}
	if capped {
		t.Fatal("unexpected cap")
	}
	if total != 1 || len(got) != 1 || got[0].Path != "b.txt" {
		t.Fatalf("walk did not continue past the over-long line: total=%d results=%+v", total, got)
	}
}

// gitignoreSearchFixture builds a tree with root .gitignore/.ignore patterns
// and one matching file per rule; every file contains "needle". The ignore
// files themselves and the .ignore file do not.
func gitignoreSearchFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".gitignore", "# comment\nsecret.txt\nbuild/\n*.log\n!keep.log\n")
	write(".ignore", "generated/\n")
	write("secret.txt", "needle here\n")
	write("sub/secret.txt", "needle here\n") // basename pattern applies at any depth
	write("build/out.txt", "needle here\n")  // dirOnly pattern prunes the directory
	write("build/keep.txt", "needle here\n") // negation cannot re-include inside excluded dir
	write("other.log", "needle here\n")      // glob basename match
	write("keep.log", "needle here\n")       // re-included by !keep.log
	write("generated/gen.txt", "needle here\n")
	write("main.go", "needle here\n")
	return root
}

func searchFilePaths(t *testing.T, root string, includeIgnored bool) []string {
	t.Helper()
	var got []string
	total, capped, err := searchFiles(context.Background(), fileSearchParams{
		query:          "needle",
		anchor:         root,
		keywords:       []string{"needle"},
		includeIgnored: includeIgnored,
	}, 100, func(res FileSearchResult) error {
		got = append(got, res.Path)
		return nil
	})
	if err != nil {
		t.Fatalf("searchFiles: %v", err)
	}
	if capped {
		t.Fatal("unexpected cap")
	}
	if total != len(got) {
		t.Fatalf("total %d != results %d", total, len(got))
	}
	sort.Strings(got)
	return got
}

// The local walk must honour root .gitignore/.ignore the way the remote
// ripgrep path does: ignored files excluded, ignored directories pruned
// whole (git/ripgrep semantics: a negation cannot re-include a file inside
// an excluded directory), negations re-including at file level.
func TestSearchFilesHonoursGitignore(t *testing.T) {
	root := gitignoreSearchFixture(t)
	got := searchFilePaths(t, root, false)
	want := []string{"keep.log", "main.go"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

// includeIgnored is the remote path's --no-ignore equivalent: it forces
// ignored files back in.
func TestSearchFilesIncludeIgnoredBypassesGitignore(t *testing.T) {
	root := gitignoreSearchFixture(t)
	got := searchFilePaths(t, root, true)
	want := []string{
		"build/keep.txt",
		"build/out.txt",
		"generated/gen.txt",
		"keep.log",
		"main.go",
		"other.log",
		"secret.txt",
		"sub/secret.txt",
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

// A search whose anchor is a granted subfolder must still honour the PROJECT
// root .gitignore. The granted folder has no ignore file of its own, so before
// the fix dist/ from the root .gitignore did not exclude web/dist/** here, while
// the same search at the root already did.
func TestHandleFileSearchGrantedSubfolderHonoursRootGitignore(t *testing.T) {
	h, rawRoot := newFilesHandler(t)
	root, err := filepath.EvalSymlinks(rawRoot)
	if err != nil {
		t.Fatal(err)
	}
	h.SetWorkDir(root)
	write := func(rel, content string) {
		t.Helper()
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".gitignore", "dist/\n")
	write("web/dist/bundle.js", "needle\n")
	write("web/src/app.js", "needle\n")
	h.fileGrants().add(filepath.Join(root, "web"), filepath.Join(root, "web"))

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/files/search?q=needle&path=web", nil)
	h.HandleFileSearch(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	var resp FileSearchResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, res := range resp.Results {
		got = append(got, res.Path)
	}
	sort.Strings(got)
	if len(got) != 1 || got[0] != "src/app.js" {
		t.Fatalf("results = %v, want [src/app.js]: web/dist/** must be excluded by the root .gitignore", got)
	}
}
