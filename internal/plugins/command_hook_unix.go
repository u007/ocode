//go:build unix

package plugins

import (
	"context"
	"os/exec"
	"syscall"
)

// hookShellCommand runs command through bash in its own process group. Cancel
// and timeout signal the group, so a pipeline's children die with the shell.
func hookShellCommand(ctx context.Context, command string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "bash", "-c", command)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	return cmd
}
