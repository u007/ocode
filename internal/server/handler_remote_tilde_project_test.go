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

// A saved remote project whose path starts with "~/" (the user's cashku-connect
// project is saved as ~/www/cashku-connect). The fake SSH runs commands on this
// machine, so HOME points at a temp tree and "~" expands to that tree.

const tildeProjectRoot = "~/www/cashku-connect"

// tildeProjectFixture saves ~/www/cashku-connect on ci.local and builds a
// folder outside it, under the same HOME, that holds todo.txt and sub/inner.txt.
// It returns the handler, the expanded project root and the expanded outside folder.
func tildeProjectFixture(t *testing.T) (*Handler, string, string) {
	t.Helper()
	installFakeSSH(t)
	home := t.TempDir()
	setHomeTree(t, home)
	proj := filepath.Join(home, "www", "cashku-connect")
	if err := os.MkdirAll(filepath.Join(proj, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(proj, "README.md"), "readme\n")
	writeFile(t, filepath.Join(proj, "src", "app.txt"), "app\n")
	outside := filepath.Join(home, "notes")
	if err := os.MkdirAll(filepath.Join(outside, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(outside, "todo.txt"), "todo\n")
	writeFile(t, filepath.Join(outside, "sub", "inner.txt"), "inner\n")
	return newTestHandlerWithRemote(t, "ci.local", tildeProjectRoot), proj, outside
}

func TestRemoteTildeProject_TreeAtRootWithTildeRoot(t *testing.T) {
	h, _, _ := tildeProjectFixture(t)
	var tree FileTreeResponse
	w := getJSON(t, h, "/api/files/tree?host=ci.local&depth=1&root="+url.QueryEscape(tildeProjectRoot)+
		"&path="+url.QueryEscape(tildeProjectRoot), &tree)
	if w.Code != http.StatusOK {
		t.Fatalf("tree at ~ root: status=%d body=%s, want 200", w.Code, w.Body.String())
	}
	got := map[string]bool{}
	for _, c := range tree.Children {
		got[c.Path] = c.IsDir
	}
	// The map value is IsDir, so a file is checked by presence.
	if _, ok := got["README.md"]; !ok || !got["src"] {
		t.Fatalf("tree at ~ root children = %v, want README.md and src", got)
	}
}

func TestRemoteTildeProject_NestedExpandWithTildeRoot(t *testing.T) {
	h, _, _ := tildeProjectFixture(t)
	var tree FileTreeResponse
	w := getJSON(t, h, "/api/files/tree?host=ci.local&depth=1&root="+url.QueryEscape(tildeProjectRoot)+
		"&path="+url.QueryEscape(tildeProjectRoot+"/src"), &tree)
	if w.Code != http.StatusOK {
		t.Fatalf("nested expand at ~ root: status=%d body=%s, want 200", w.Code, w.Body.String())
	}
	if len(tree.Children) != 1 || tree.Children[0].Path != "src/app.txt" {
		t.Fatalf("nested expand children = %+v, want src/app.txt relative to the ~ root", tree.Children)
	}
}

func TestRemoteTildeProject_OpenRelativeFile(t *testing.T) {
	h, _, _ := tildeProjectFixture(t)
	w := getJSON(t, h, "/api/files/content?host=ci.local&path="+url.QueryEscape("src/app.txt")+
		"&project_root="+url.QueryEscape(tildeProjectRoot), nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"content":"app\n"`) {
		t.Fatalf("open relative file: status=%d body=%s, want 200 with app", w.Code, w.Body.String())
	}
}

func TestRemoteTildeProject_SaveRelativeFile(t *testing.T) {
	h, proj, _ := tildeProjectFixture(t)
	rec := httptest.NewRecorder()
	h.HandleSaveFileContent(rec, httptest.NewRequest(http.MethodPut, "/api/files/content?host=ci.local",
		strings.NewReader(`{"path":"src/app.txt","content":"edited","project_root":"`+tildeProjectRoot+`"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("save relative file: status=%d body=%s, want 200", rec.Code, rec.Body.String())
	}
	if got, _ := os.ReadFile(filepath.Join(proj, "src", "app.txt")); string(got) != "edited" {
		t.Fatalf("save relative file: on disk=%q, want edited", got)
	}
}

// An absolute file outside the ~ project is readable with project_root set to
// the ~ project: the browser has the whole host, and the agent is not involved.
func TestRemoteTildeProject_OpenAbsoluteFileOutsideProject(t *testing.T) {
	h, _, outside := tildeProjectFixture(t)
	target := filepath.Join(outside, "todo.txt")
	for _, p := range []string{target, "~/notes/todo.txt"} {
		w := getJSON(t, h, "/api/files/content?host=ci.local&path="+url.QueryEscape(p)+
			"&project_root="+url.QueryEscape(tildeProjectRoot), nil)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"content":"todo\n"`) {
			t.Fatalf("open %s outside ~ project: status=%d body=%s, want 200 with todo", p, w.Code, w.Body.String())
		}
	}
}

// The same outside file is saved with project_root set to the ~ project.
func TestRemoteTildeProject_SaveAbsoluteFileOutsideProject(t *testing.T) {
	h, _, outside := tildeProjectFixture(t)
	target := filepath.Join(outside, "todo.txt")
	rec := httptest.NewRecorder()
	h.HandleSaveFileContent(rec, httptest.NewRequest(http.MethodPut, "/api/files/content?host=ci.local",
		strings.NewReader(`{"path":"`+target+`","content":"edited","project_root":"`+tildeProjectRoot+`"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("save outside ~ project: status=%d body=%s, want 200", rec.Code, rec.Body.String())
	}
	if got, _ := os.ReadFile(target); string(got) != "edited" {
		t.Fatalf("save outside ~ project: on disk=%q, want edited", got)
	}
}

// ".." is still refused on a ~ project, and an unsaved host is still refused.
func TestRemoteTildeProject_DotDotAndUnsavedHostRefused(t *testing.T) {
	h, _, outside := tildeProjectFixture(t)
	cases := []string{
		"/api/files/tree?host=ci.local&depth=1&root=" + url.QueryEscape(tildeProjectRoot) +
			"&path=" + url.QueryEscape(tildeProjectRoot+"/../x"),
		"/api/files/content?host=ci.local&path=" + url.QueryEscape("~/notes/../www/cashku-connect/README.md") +
			"&project_root=" + url.QueryEscape(tildeProjectRoot),
		"/api/files/tree?host=other.example&depth=1&path=" + url.QueryEscape(outside),
	}
	for _, q := range cases {
		w := getJSON(t, h, q, nil)
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: status=%d body=%s, want 400", q, w.Code, w.Body.String())
		}
	}
}
