package peerctl

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ErrNoRepo is returned by CommonDir when dir is not inside a git repository.
var ErrNoRepo = errors.New("not inside a git repository")

// CommonDir returns the absolute git common dir for dir: the directory a main
// checkout and all its linked worktrees share. Two sessions are on the same
// project when their common dirs are equal. It reads the .git, gitdir and
// commondir files directly and never spawns git.
func CommonDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", dir, err)
	}
	for cur := abs; ; {
		dotGit := filepath.Join(cur, ".git")
		fi, err := os.Stat(dotGit)
		if err == nil {
			if fi.IsDir() {
				return canonical(dotGit)
			}
			gitDir, err := readGitFile(dotGit)
			if err != nil {
				return "", err
			}
			return commonFromGitDir(gitDir)
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("stat %s: %w", dotGit, err)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", ErrNoRepo
		}
		cur = parent
	}
}

// readGitFile resolves a `.git` file ("gitdir: <path>"), written for linked
// worktrees and submodules, to the absolute git dir it names.
func readGitFile(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", path, err)
	}
	line := strings.TrimSpace(string(b))
	rest, ok := strings.CutPrefix(line, "gitdir:")
	if !ok {
		return "", fmt.Errorf("%s: no gitdir line", path)
	}
	target := strings.TrimSpace(rest)
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(path), target)
	}
	return target, nil
}

// commonFromGitDir follows a git dir's `commondir` file when it has one (a
// linked worktree's dir under .git/worktrees/<name>). A submodule's git dir has
// none, so it is its own common dir.
func commonFromGitDir(gitDir string) (string, error) {
	b, err := os.ReadFile(filepath.Join(gitDir, "commondir"))
	if errors.Is(err, os.ErrNotExist) {
		return canonical(gitDir)
	}
	if err != nil {
		return "", fmt.Errorf("read commondir in %s: %w", gitDir, err)
	}
	common := strings.TrimSpace(string(b))
	if !filepath.IsAbs(common) {
		common = filepath.Join(gitDir, common)
	}
	return canonical(common)
}

// canonical cleans and resolves symlinks so /var and /private/var (macOS)
// compare equal.
func canonical(p string) (string, error) {
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", p, err)
	}
	return filepath.Clean(r), nil
}

// ProjectKey is what makes two sessions "the same project": the git common dir
// when dir is in a repository (so every linked worktree matches its main
// checkout), else dir itself, resolved.
func ProjectKey(dir string) (string, error) {
	cd, err := CommonDir(dir)
	if errors.Is(err, ErrNoRepo) {
		abs, aerr := filepath.Abs(dir)
		if aerr != nil {
			return "", fmt.Errorf("resolve %s: %w", dir, aerr)
		}
		return canonical(abs)
	}
	return cd, err
}
