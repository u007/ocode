package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/tool"
)

// TestExtraAllowedPathsFollowProjectScope proves one project's grant never
// reaches another project's PermissionManager or file-tool confinement.
func TestExtraAllowedPathsFollowProjectScope(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	extraRoot := wd
	target := filepath.Join(extraRoot, "permissions_project_scope_test.go")
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("fixture missing: %v", err)
	}
	projectA, projectB := t.TempDir(), t.TempDir()
	same := func(a, b string) bool { return filepath.Clean(a) == filepath.Clean(b) }
	if _, err := config.AddProjectExtraAllowedPath(projectA, extraRoot, same); err != nil {
		t.Fatalf("seed project A: %v", err)
	}

	pmA, pmB := NewPermissionManager(), NewPermissionManager()
	pmA.SetWorkDir(projectA)
	pmA.ReloadProjectExtraAllowedPaths(projectA)
	pmB.SetWorkDir(projectB)
	pmB.ReloadProjectExtraAllowedPaths(projectB)

	wantRoot, ok := tool.NormalizeRootPath(extraRoot)
	if !ok {
		t.Fatalf("normalize %q failed", extraRoot)
	}
	hasRoot := func(pm *PermissionManager) bool {
		for _, r := range pm.AllowedRoots() {
			if r == wantRoot {
				return true
			}
		}
		return false
	}
	if !hasRoot(pmA) {
		t.Fatalf("project A allowed roots missing %s: %v", wantRoot, pmA.AllowedRoots())
	}
	if hasRoot(pmB) {
		t.Fatalf("project B inherited project A's extra root %s: %v", wantRoot, pmB.AllowedRoots())
	}

	args := json.RawMessage(`{"file_path":` + strconv.Quote(target) + `}`)
	if dec := pmA.Decide("read", args); dec.Level != PermissionAllow {
		t.Fatalf("project A read = %s, want allow", dec.Level)
	}
	if dec := pmB.Decide("read", args); dec.Level == PermissionAllow {
		t.Fatalf("project B read allowed by project A's grant")
	}

	ctxA := tool.WithExtraAllowedRoots(tool.WithWorkDir(context.Background(), projectA), pmA.ExtraAllowedPaths())
	ctxB := tool.WithExtraAllowedRoots(tool.WithWorkDir(context.Background(), projectB), pmB.ExtraAllowedPaths())
	if _, err := tool.ConfinedPath(ctxA, target); err != nil {
		t.Fatalf("project A confinement: %v", err)
	}
	if _, err := tool.ConfinedPath(ctxB, target); err == nil {
		t.Fatalf("project B confinement allowed project A's extra dir")
	}
}

// TestExtraAllowedPathsExpandTilde proves a stored ~/ extra path is expanded
// and normalized for both permission scope and the classified root model.
func TestExtraAllowedPathsExpandTilde(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	extra := filepath.Join(home, "extra")
	if err := os.MkdirAll(extra, 0o755); err != nil {
		t.Fatal(err)
	}
	pm := NewPermissionManager()
	pm.SetExtraAllowedPaths([]string{"~/extra"})
	want, ok := tool.NormalizeRootPath(extra)
	if !ok {
		t.Fatalf("normalize %q failed", extra)
	}
	got := pm.ExtraAllowedPaths()
	if len(got) != 1 || got[0] != want {
		t.Fatalf("ExtraAllowedPaths = %v, want [%s]", got, want)
	}
	found := false
	for _, r := range pm.AllowedRoots() {
		if r == want {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("AllowedRoots missing tilde-expanded root %s: %v", want, pm.AllowedRoots())
	}
	foundClassified := false
	for _, spec := range pm.AllowedRootsClassified() {
		if spec.Path == want && spec.Writable {
			foundClassified = true
			break
		}
	}
	if !foundClassified {
		t.Fatalf("AllowedRootsClassified missing writable tilde-expanded root %s", want)
	}
}
