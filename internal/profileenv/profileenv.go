// Package profileenv derives the environment a config profile imposes on local
// processes that run inside a project bound to it: the git author and committer
// identity, the SSH key git uses, and Claude Code's config directory.
package profileenv

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/paths"
	"github.com/u007/ocode/internal/shell"
)

func init() {
	shell.DirEnv = For
}

// storedProject is the part of projects.json this package reads, with the same
// JSON keys as projects.Project. It is not imported from internal/projects,
// which would close an import cycle (projects -> remote -> tool -> profileenv).
type storedProject struct {
	Path    string `json:"path"`
	Host    string `json:"host"`
	Profile string `json:"profile"`
}

// For returns the env entries for the profile bound to the local project that
// contains dir, or nil when dir is not inside a bound local project or the
// profile sets no identity field. OCODE_PROFILE overrides the bound profile's
// name, as in the server's resolveSessionProfile. The window profile is never
// consulted. Pass the result to exec after the inherited environment: later
// entries win.
func For(dir string) []string {
	id, ok := identityFor(dir)
	if !ok {
		return nil
	}
	return entries(id)
}

// SSHCommand returns the GIT_SSH_COMMAND the bound profile imposes on dir, or ""
// when it imposes none. A caller that builds its own GIT_SSH_COMMAND must use
// this value, or its entry, appended later, would drop the profile's key.
func SSHCommand(dir string) string {
	id, ok := identityFor(dir)
	if !ok || id.GitSSHKey == "" {
		return ""
	}
	return sshCommand(id.GitSSHKey)
}

// Apply appends For(cmd.Dir) to cmd.Env, keeping the inherited environment when
// Env is nil. A command with no Dir, or one outside a bound project, is left as
// it is. Call it after any sandbox wrap, which may replace cmd.Env.
func Apply(cmd *exec.Cmd) {
	if cmd == nil || cmd.Dir == "" {
		return
	}
	env := For(cmd.Dir)
	if len(env) == 0 {
		return
	}
	base := cmd.Env
	if base == nil {
		base = os.Environ()
	}
	cmd.Env = append(base, env...)
}

func identityFor(dir string) (config.ProfileIdentity, bool) {
	if dir == "" {
		return config.ProfileIdentity{}, false
	}
	name := boundProfile(dir)
	if name == "" {
		return config.ProfileIdentity{}, false
	}
	if env := os.Getenv("OCODE_PROFILE"); env != "" {
		name = env
	}
	cfg, err := config.LoadOcodeConfigCopy()
	if err != nil {
		log.Printf("profileenv: load config: %v", err)
		return config.ProfileIdentity{}, false
	}
	id := cfg.Profiles[name].Identity()
	return id, id != (config.ProfileIdentity{})
}

// boundProfile returns the profile bound to the local project whose root is the
// longest path prefix of dir, or "" when no project matches. A missing projects
// file simply means no binding.
func boundProfile(dir string) string {
	dataDir, err := paths.GlobalDataDir()
	if err != nil {
		log.Printf("profileenv: resolve data dir: %v", err)
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, "projects.json"))
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Printf("profileenv: read projects: %v", err)
		}
		return ""
	}
	if len(raw) == 0 {
		return ""
	}
	var list []storedProject
	if err := json.Unmarshal(raw, &list); err != nil {
		log.Printf("profileenv: parse projects: %v", err)
		return ""
	}
	dir = resolvePath(dir)
	profile, best := "", -1
	for _, p := range list {
		if p.Host != "" || p.Path == "" {
			continue
		}
		root := resolvePath(p.Path)
		if len(root) <= best || !within(dir, root) {
			continue
		}
		best, profile = len(root), p.Profile
	}
	return profile
}

// resolvePath resolves symlinks in the longest existing prefix of p, so a
// project added as /var/... matches a cwd reported as /private/var/..., and a
// subdirectory that no longer exists still matches its project.
func resolvePath(p string) string {
	clean := filepath.Clean(p)
	existing, rest := clean, ""
	for {
		if r, err := filepath.EvalSymlinks(existing); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			return clean
		}
		rest = filepath.Join(filepath.Base(existing), rest)
		existing = parent
	}
}

// within reports whether dir equals root or lies beneath it. Matching is on path
// components, so /proj does not match /project.
func within(dir, root string) bool {
	rel, err := filepath.Rel(root, dir)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func entries(id config.ProfileIdentity) []string {
	var out []string
	if id.GitName != "" {
		out = append(out, "GIT_AUTHOR_NAME="+id.GitName, "GIT_COMMITTER_NAME="+id.GitName)
	}
	if id.GitEmail != "" {
		out = append(out, "GIT_AUTHOR_EMAIL="+id.GitEmail, "GIT_COMMITTER_EMAIL="+id.GitEmail)
	}
	if id.GitSSHKey != "" {
		out = append(out, "GIT_SSH_COMMAND="+sshCommand(id.GitSSHKey))
	}
	if id.ClaudeConfigDir != "" {
		out = append(out, "CLAUDE_CONFIG_DIR="+expandHome(id.ClaudeConfigDir))
	}
	return out
}

// sshCommand names the key explicitly and sets IdentitiesOnly, so ssh-agent
// identities are never offered in its place.
func sshCommand(key string) string {
	return "ssh -i " + shellQuote(expandHome(key)) + " -o IdentitiesOnly=yes"
}

// shellQuote single-quotes s for a POSIX shell. GIT_SSH_COMMAND is run by sh.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// expandHome rewrites a leading "~" or "~/" to the user's home directory.
func expandHome(p string) string {
	if p != "~" && !strings.HasPrefix(p, "~/") {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		log.Printf("profileenv: expand %q: %v", p, err)
		return p
	}
	return filepath.Join(home, p[1:])
}
