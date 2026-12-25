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

// The UI file browser on a SAVED remote host has full access to that host (user
// decision, 2026-12-25): any absolute path, with no registered project and no
// grant. The admission is the saved host alone (remoteHostTarget). git, port
// and other remoteWorkFor callers keep their own admission.

// remoteUIFixture registers repo as the saved project on ci.local and builds a
// folder outside it that holds a.txt and sub/inner.txt.
func remoteUIFixture(t *testing.T) (*Handler, string, string) {
	t.Helper()
	installFakeSSH(t)
	repo := t.TempDir()
	writeFile(t, filepath.Join(repo, "top.txt"), "top\n")
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "a.txt"), "a\n")
	if err := os.MkdirAll(filepath.Join(outside, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(outside, "sub", "inner.txt"), "inner\n")
	return newTestHandlerWithRemote(t, "ci.local", repo), repo, outside
}

func TestRemoteUIFullAccess_TreeOutsideProjectNoGrant(t *testing.T) {
	h, _, outside := remoteUIFixture(t)
	var tree FileTreeResponse
	w := getJSON(t, h, "/api/files/tree?host=ci.local&depth=1&path="+url.QueryEscape(outside), &tree)
	if w.Code != http.StatusOK {
		t.Fatalf("tree outside: status=%d body=%s, want 200", w.Code, w.Body.String())
	}
	got := map[string]bool{}
	for _, c := range tree.Children {
		got[c.Path] = c.IsDir
	}
	if _, ok := got["a.txt"]; !ok || !got["sub"] {
		t.Fatalf("tree outside children = %v, want a.txt and sub anchored to the folder", got)
	}
}

// The tree of an outside folder reports a missing folder as 404, as the local
// tree does, instead of an empty listing.
func TestRemoteUIFullAccess_TreeMissingOutsideFolderIs404(t *testing.T) {
	h, _, outside := remoteUIFixture(t)
	w := getJSON(t, h, "/api/files/tree?host=ci.local&depth=1&path="+url.QueryEscape(outside+"/missing"), nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("missing outside folder: status=%d body=%s, want 404", w.Code, w.Body.String())
	}
}

func TestRemoteUIFullAccess_TreeNestedExpandWithRoot(t *testing.T) {
	h, _, outside := remoteUIFixture(t)
	var tree FileTreeResponse
	w := getJSON(t, h, "/api/files/tree?host=ci.local&depth=1&root="+url.QueryEscape(outside)+
		"&path="+url.QueryEscape(filepath.Join(outside, "sub")), &tree)
	if w.Code != http.StatusOK {
		t.Fatalf("nested expand: status=%d body=%s", w.Code, w.Body.String())
	}
	if len(tree.Children) != 1 || tree.Children[0].Path != "sub/inner.txt" {
		t.Fatalf("nested expand children = %+v, want sub/inner.txt relative to the browsed root", tree.Children)
	}
}

func TestRemoteUIFullAccess_ContentOutsideProjectNoGrant(t *testing.T) {
	h, repo, outside := remoteUIFixture(t)
	target := filepath.Join(outside, "a.txt")
	for _, q := range []string{
		"/api/files/content?host=ci.local&path=" + url.QueryEscape(target),
		"/api/files/content?host=ci.local&path=" + url.QueryEscape(target) + "&project_root=" + url.QueryEscape(repo),
		"/api/files/content?host=ci.local&path=a.txt&project_root=" + url.QueryEscape(outside),
	} {
		w := getJSON(t, h, q, nil)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"content":"a\n"`) {
			t.Errorf("%s: status=%d body=%s, want 200 with the file", q, w.Code, w.Body.String())
		}
	}
}

func TestRemoteUIFullAccess_SaveOutsideProjectNoGrant(t *testing.T) {
	h, repo, outside := remoteUIFixture(t)
	target := filepath.Join(outside, "a.txt")
	rec := httptest.NewRecorder()
	h.HandleSaveFileContent(rec, httptest.NewRequest(http.MethodPut, "/api/files/content?host=ci.local",
		strings.NewReader(`{"path":"`+target+`","content":"edited","project_root":"`+repo+`"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("save outside: status=%d body=%s, want 200", rec.Code, rec.Body.String())
	}
	if got, _ := os.ReadFile(target); string(got) != "edited" {
		t.Fatalf("save outside: file=%q, want edited", got)
	}
}

func TestRemoteUIFullAccess_FSNewFileInOutsideFolder(t *testing.T) {
	h, _, outside := remoteUIFixture(t)
	r, w := call(remoteFSTargetProject(outside, "/api/fs/new-file", nil),
		map[string]any{"path": filepath.Join(outside, "new.txt")})
	h.HandleFSNewFile(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("new-file in outside folder: status=%d body=%s, want 200", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(outside, "new.txt")); err != nil {
		t.Fatalf("new file missing: %v", err)
	}
}

// A host that is not a saved project is refused for every file surface, and
// ".." is refused even on a saved host.
func TestRemoteUIFullAccess_UnsavedHostAndDotDotRefused(t *testing.T) {
	h, repo, outside := remoteUIFixture(t)
	cases := []string{
		"/api/files/tree?host=other.example&depth=1&path=" + url.QueryEscape(outside),
		"/api/files/content?host=other.example&path=" + url.QueryEscape(filepath.Join(outside, "a.txt")),
		"/api/files/tree?host=ci.local&depth=1&path=" + url.QueryEscape(outside+"/../x"),
		"/api/files/tree?host=ci.local&depth=1&path=" + url.QueryEscape(repo+"/../other"),
		"/api/files/content?host=ci.local&path=" + url.QueryEscape(outside+"/../a.txt"),
	}
	for _, q := range cases {
		w := getJSON(t, h, q, nil)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: status=%d body=%s, want 400", q, w.Code, w.Body.String())
		}
	}
}
