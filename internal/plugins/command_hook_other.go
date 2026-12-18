//go:build !unix

package plugins

import (
	"context"
	"os/exec"
)

// hookShellCommand runs command through cmd.exe. Windows has no process groups
// here, so a cancel kills the shell process only.
func hookShellCommand(ctx context.Context, command string) *exec.Cmd {
	return exec.CommandContext(ctx, "cmd", "/C", command)
}
