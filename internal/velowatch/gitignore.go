package velowatch

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// isGitWorkTree reports whether root is inside a git work tree: a .git entry in
// the root or any ancestor. A stat error that is not "not exist" is treated as
// a repo (let velo decide) rather than as proof of a non-repo.
func isGitWorkTree(root string) bool {
	dir := filepath.Clean(root)
	for {
		if info, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return info.IsDir() || info.Mode().IsRegular()
		} else if !os.IsNotExist(err) {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}

// EnsureGitignore asks velo to add its store to the project's .gitignore:
// `<binary> gitignore --root <root>`. The helper is idempotent and does nothing
// when the store sits outside the root or the project is not a git repo, so a
// failure here must not block a watcher start; callers log it and continue.
func EnsureGitignore(ctx context.Context, binary, root string) error {
	// A non-git project has no .gitignore to maintain. Velo's helper CREATES
	// .gitignore when it is missing, so calling it here would add a file to a
	// directory git does not track. Check for a .git entry in the root or any
	// ancestor (a project can be a subdirectory of a repo).
	if !isGitWorkTree(root) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, helperTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, binary, "gitignore", "--root", root)
	var combined bytes.Buffer
	cmd.Stdout = &combined
	cmd.Stderr = &combined
	if err := cmd.Run(); err != nil {
		if out := strings.TrimSpace(combined.String()); out != "" {
			return fmt.Errorf("velo gitignore --root %s: %w: %s", root, err, out)
		}
		return fmt.Errorf("velo gitignore --root %s: %w", root, err)
	}
	return nil
}
