package plugins

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

// CommandHook is a user-configured shell command run once for one event: the
// ui answer hook. The command comes from the user's own config and is trusted
// the way a plugin hook is. It is never read from a model's arguments or from a
// project file.
type CommandHook struct {
	Command string
	// Dir is the working directory. Empty inherits the process's.
	Dir string
	// Timeout bounds the whole run and must be positive.
	Timeout time.Duration
}

// CommandHookRun is what a finished command hook produced.
type CommandHookRun struct {
	// Stdout is the captured standard output, at most the caller's limit.
	Stdout string
	// Truncated reports that stdout was longer than the limit.
	Truncated bool
	// ExitCode is -1 when the process was killed or never started.
	ExitCode int
}

// RunCommandHook runs h with stdin under parent, bounded by h.Timeout. stdout
// is captured up to maxStdout bytes; the excess is drained and discarded so the
// child never blocks on a full pipe. A non-zero exit, a timeout or a cancel is
// an error. A cancel kills the command's whole process group, so a shell
// pipeline does not leave children running after Stop.
func RunCommandHook(parent context.Context, h CommandHook, stdin []byte, maxStdout int) (CommandHookRun, error) {
	if strings.TrimSpace(h.Command) == "" {
		return CommandHookRun{ExitCode: -1}, errEmptyHookCommand
	}
	if h.Timeout <= 0 {
		return CommandHookRun{ExitCode: -1}, errors.New("command hook needs a positive timeout")
	}
	out, code, err := execHookCommand(parent, h.Timeout, stdin, maxStdout, func(ctx context.Context) *exec.Cmd {
		cmd := hookShellCommand(ctx, h.Command)
		cmd.Dir = h.Dir
		cmd.Env = append(os.Environ(), "OCODE=1")
		cmd.WaitDelay = hookWaitDelay
		return cmd
	})
	return CommandHookRun{Stdout: out.String(), Truncated: out.truncated, ExitCode: code}, err
}

// hookStdout is an io.Writer that keeps at most max bytes (0 keeps all). It
// reports every write as complete so the child's pipe keeps draining.
type hookStdout struct {
	buf       bytes.Buffer
	max       int
	truncated bool
}

func (o *hookStdout) Write(p []byte) (int, error) {
	if o.max <= 0 {
		return o.buf.Write(p)
	}
	room := o.max - o.buf.Len()
	if room <= 0 {
		if len(p) > 0 {
			o.truncated = true
		}
		return len(p), nil
	}
	if len(p) > room {
		o.buf.Write(p[:room])
		o.truncated = true
		return len(p), nil
	}
	return o.buf.Write(p)
}

func (o *hookStdout) String() string { return o.buf.String() }
