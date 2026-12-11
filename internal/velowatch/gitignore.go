package velowatch

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// EnsureGitignore asks velo to add its store to the project's .gitignore:
// `<binary> gitignore --root <root>`. The helper is idempotent and does nothing
// when the store sits outside the root or the project is not a git repo, so a
// failure here must not block a watcher start; callers log it and continue.
func EnsureGitignore(ctx context.Context, binary, root string) error {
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
