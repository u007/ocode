package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestExtraDirRootOf pins the extra_dir_add refusals on the normalised path, the
// same way the allowed-roots check reads it. Refused: the filesystem root, the
// home directory and every ancestor of it, credential directories under home,
// ocode's own dirs, system directories, and a tilde path that climbs to the
// root. Allowed: a project under home and an ordinary directory elsewhere.
func TestExtraDirRootOf(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX root paths")
	}
	home := t.TempDir()
	setHomeTree(t, home)
	dir := t.TempDir()
	link := filepath.Join(dir, "rootlink")
	if err := os.Symlink("/", link); err != nil {
		t.Fatal(err)
	}
	refused := []string{
		"/", "/..", "/a/../", link, "~/" + strings.Repeat("../", 50),
		home, "~", filepath.Dir(home),
		filepath.Join(home, ".ssh"), filepath.Join(home, ".config", "x"),
		"~/.aws", "~/.gnupg", "/etc", "/usr/local/bin",
	}
	for _, p := range refused {
		if got, err := extraDirRootOf(p); err == nil {
			t.Errorf("extraDirRootOf(%q) = %q, want refusal", p, got)
		}
	}
	project := filepath.Join(home, "projects", "app")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := extraDirRootOf(project); err != nil || got != filepath.Join(mustEvalSymlinks(t, home), "projects", "app") {
		t.Errorf("extraDirRootOf(project under home) = %q, %v; want the normalised project path", got, err)
	}
	if _, err := extraDirRootOf(dir); err != nil {
		t.Errorf("extraDirRootOf(ordinary dir) = %v, want nil", err)
	}
	if _, err := extraDirRootOf("rel/dir"); err == nil || !strings.Contains(err.Error(), "must be absolute") {
		t.Errorf("extraDirRootOf(relative) = %v, want an absolute-path refusal", err)
	}
}

// TestPeerWriteExtraDirRefusesRootAndKeepsList drives extra_dir_add itself: a
// refused path must leave the stored list untouched, so a later benign add
// returns only the benign directory.
func TestPeerWriteExtraDirRefusesRootAndKeepsList(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, id := peerTarget(t)
	benign := t.TempDir()

	for _, p := range []string{"/", "/tmp/..", "~", "~/.ssh"} {
		_, err := peerCall(t, h, "extra_dir_add", `{"session_id":"`+id+`","path":"`+p+`"}`)
		if err == nil || !strings.Contains(err.Error(), "refusing") {
			t.Fatalf("extra_dir_add %q = %v, want a refusal", p, err)
		}
	}
	out, err := peerCall(t, h, "extra_dir_add", `{"session_id":"`+id+`","path":"`+benign+`"}`)
	if err != nil {
		t.Fatalf("add benign: %v", err)
	}
	var got struct {
		Paths []string `json:"extra_allowed_paths"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("reply is not JSON: %v: %s", err, out)
	}
	if len(got.Paths) != 1 || !sameExtraRoot(got.Paths[0], benign) {
		t.Fatalf("extra paths after refused roots = %v, want only %s", got.Paths, benign)
	}
}

func mustEvalSymlinks(t *testing.T, p string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return real
}
