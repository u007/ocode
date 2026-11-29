package agent

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

// antigravityConn is one spawned ACP agent process, or a test double for it.
// kill must make stdout reach EOF so the reader exits.
type antigravityConn struct {
	stdin  io.WriteCloser
	stdout io.Reader
	stderr *antigravityStderr
	kill   func()
	wait   func() error
}

// antigravityStderr keeps the tail of the agent's stderr for diagnostics. It is
// captured, never inherited, so nothing reaches the TUI.
type antigravityStderr struct {
	mu  sync.Mutex
	buf []byte
}

const antigravityStderrTail = 4096

func (s *antigravityStderr) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.buf = append(s.buf, b...)
	if len(s.buf) > antigravityStderrTail {
		s.buf = append([]byte(nil), s.buf[len(s.buf)-antigravityStderrTail:]...)
	}
	return len(b), nil
}

func (s *antigravityStderr) String() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.TrimSpace(string(s.buf))
}

// antigravityLaunch starts the agent process. A variable so tests replace the
// real `gemini` with an in-process fake peer.
var antigravityLaunch = launchGeminiACP

// geminiCLIPath resolves geminiBinary through the login-shell PATH.
func geminiCLIPath() (string, error) {
	for _, dir := range strings.Split(claudeLoginShellPath(), string(os.PathListSeparator)) {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, geminiBinary)
		info, err := os.Stat(candidate)
		if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
			continue
		}
		return candidate, nil
	}
	return "", fmt.Errorf("antigravity: `%s` was not found on PATH; install the Gemini CLI and run `%s` once to sign in", geminiBinary, geminiBinary)
}

// launchGeminiACP starts `gemini --experimental-acp`. Its own process group
// lets a kill reach the whole tree. Stdin is a pipe (not /dev/null): when ocode
// exits, the closed pipe is what tells the agent to stop.
func launchGeminiACP(model, workDir string) (*antigravityConn, error) {
	return launchGeminiACPEnv(model, workDir, withLoginShellPath(cleanEnvForTerminal()))
}

// launchGeminiACPEnv is launchGeminiACP with an explicit child environment. The
// live test uses it to give gemini the real HOME, which the package TestMain
// replaces with an empty one.
func launchGeminiACPEnv(model, workDir string, env []string) (*antigravityConn, error) {
	path, err := geminiCLIPath()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(path, "--experimental-acp", "--approval-mode", "default", "--model", model)
	cmd.Dir = workDir
	cmd.Env = env
	configureClaudeCodeCommand(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("antigravity: stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("antigravity: stdout pipe: %w", err)
	}
	stderr := &antigravityStderr{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("antigravity: start %s: %w", path, err)
	}
	return &antigravityConn{
		stdin:  stdin,
		stdout: stdout,
		stderr: stderr,
		kill:   func() { killClaudeCodeProcess(cmd) },
		wait:   cmd.Wait,
	}, nil
}
