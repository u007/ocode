package velowatch

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/config"
)

// writeShellStub writes an executable POSIX-shell stub named "velo" and returns
// its path. Shell stubs need a POSIX shell, so Windows is skipped.
func writeShellStub(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs need a POSIX shell")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "velo")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatalf("write shell stub: %v", err)
	}
	return path
}

func evalSymlinks(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", path, err)
	}
	return resolved
}

func TestResolveBinary_OverrideWins(t *testing.T) {
	stub := writeShellStub(t, `if [ "$1" = "version" ]; then printf '%s\n' "velo 1.2.3"; fi
exit 0
`)

	binary, version, err := ResolveBinary(t.TempDir(), config.VeloProject{Binary: stub})
	if err != nil {
		t.Fatalf("ResolveBinary: %v", err)
	}
	if want := evalSymlinks(t, stub); binary != want {
		t.Fatalf("binary = %q, want %q", binary, want)
	}
	if version != "velo 1.2.3" {
		t.Fatalf("version = %q, want %q", version, "velo 1.2.3")
	}
}

func TestResolveBinary_RejectsRelativeOverride(t *testing.T) {
	if _, _, err := ResolveBinary(t.TempDir(), config.VeloProject{Binary: "velo"}); err == nil {
		t.Fatal("expected a relative override to be rejected")
	}
}

func TestResolveBinary_SymlinkOverrideResolves(t *testing.T) {
	real := writeShellStub(t, `exit 0
`)
	link := filepath.Join(t.TempDir(), "velo-link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	binary, _, err := ResolveBinary(t.TempDir(), config.VeloProject{Binary: link})
	if err != nil {
		t.Fatalf("ResolveBinary: %v", err)
	}
	if want := evalSymlinks(t, real); binary != want {
		t.Fatalf("binary = %q, want the resolved real path %q", binary, want)
	}
	if binary == link {
		t.Fatalf("binary was not resolved past the symlink: %q", binary)
	}
}

func TestResolveBinary_FallsThroughToPath(t *testing.T) {
	stub := writeShellStub(t, `if [ "$1" = "version" ]; then printf '%s\n' "velo from path"; fi
exit 0
`)
	t.Setenv("PATH", filepath.Dir(stub))

	binary, version, err := ResolveBinary(t.TempDir(), config.VeloProject{})
	if err != nil {
		t.Fatalf("ResolveBinary: %v", err)
	}
	if want := evalSymlinks(t, stub); binary != want {
		t.Fatalf("binary = %q, want %q", binary, want)
	}
	if version != "velo from path" {
		t.Fatalf("version = %q, want %q", version, "velo from path")
	}
}

func TestResolveBinary_FallsThroughToBundled(t *testing.T) {
	stub := writeShellStub(t, `if [ "$1" = "version" ]; then printf '%s\n' "velo bundled"; fi
exit 0
`)
	t.Setenv("PATH", t.TempDir()) // no velo on PATH
	old := bundledArtifactPath
	bundledArtifactPath = func(name, goos, goarch string) (string, error) {
		return stub, nil
	}
	t.Cleanup(func() { bundledArtifactPath = old })

	binary, version, err := ResolveBinary(t.TempDir(), config.VeloProject{})
	if err != nil {
		t.Fatalf("ResolveBinary: %v", err)
	}
	if want := evalSymlinks(t, stub); binary != want {
		t.Fatalf("binary = %q, want bundled %q", binary, want)
	}
	if version != "velo bundled" {
		t.Fatalf("version = %q, want %q", version, "velo bundled")
	}
}

func TestResolveBinary_NoCandidateIsError(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	old := bundledArtifactPath
	bundledArtifactPath = func(name, goos, goarch string) (string, error) { return "", nil }
	t.Cleanup(func() { bundledArtifactPath = old })

	_, _, err := ResolveBinary(t.TempDir(), config.VeloProject{})
	if err == nil {
		t.Fatal("expected an error when no candidate exists")
	}
	if !strings.Contains(err.Error(), "velo binary not found") {
		t.Fatalf("error = %q, want it to name the failure", err)
	}
}

func gitWorkTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	return root
}

func TestEnsureGitignore_InvokesHelper(t *testing.T) {
	argsFile := filepath.Join(t.TempDir(), "args")
	stub := writeShellStub(t, `printf '%s\n' "$@" > "`+argsFile+`"
exit 0
`)
	root := gitWorkTree(t)
	if err := EnsureGitignore(context.Background(), stub, root); err != nil {
		t.Fatalf("EnsureGitignore: %v", err)
	}
	data, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("read recorded args: %v", err)
	}
	got := strings.Split(strings.TrimSpace(string(data)), "\n")
	want := []string{"gitignore", "--root", root}
	if len(got) != len(want) {
		t.Fatalf("args = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("args = %v, want %v", got, want)
		}
	}
}

func TestEnsureGitignore_NonzeroExitIncludesStderr(t *testing.T) {
	stub := writeShellStub(t, `printf '%s\n' "boom on stderr" >&2
exit 3
`)
	err := EnsureGitignore(context.Background(), stub, gitWorkTree(t))
	if err == nil {
		t.Fatal("expected a non-zero exit to return an error")
	}
	if !strings.Contains(err.Error(), "boom on stderr") {
		t.Fatalf("error = %q, want it to include the helper stderr", err)
	}
}

func TestEnsureGitignore_SuccessIsNil(t *testing.T) {
	stub := writeShellStub(t, `exit 0
`)
	if err := EnsureGitignore(context.Background(), stub, gitWorkTree(t)); err != nil {
		t.Fatalf("EnsureGitignore: %v", err)
	}
}

// TestEnsureGitignore_SkipsNonGitRoot: velo's gitignore helper CREATES
// .gitignore when it is missing, so ocode must not call it for a directory git
// does not track.
func TestEnsureGitignore_SkipsNonGitRoot(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "called")
	stub := writeShellStub(t, `printf called > "`+marker+`"
exit 0
`)
	root := t.TempDir()
	if err := EnsureGitignore(context.Background(), stub, root); err != nil {
		t.Fatalf("EnsureGitignore: %v", err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("gitignore helper ran for a non-git root (marker err=%v)", err)
	}
}

// TestEnsureGitignore_AncestorGitCounts: a project can be a subdirectory of a
// repository, so a .git in an ancestor means the helper still runs.
func TestEnsureGitignore_AncestorGitCounts(t *testing.T) {
	parent := gitWorkTree(t)
	root := filepath.Join(parent, "sub", "project")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "called")
	stub := writeShellStub(t, `printf called > "`+marker+`"
exit 0
`)
	if err := EnsureGitignore(context.Background(), stub, root); err != nil {
		t.Fatalf("EnsureGitignore: %v", err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("gitignore helper did not run under an ancestor repo: %v", err)
	}
}
