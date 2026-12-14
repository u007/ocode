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
	"sync"
	"time"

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

// profileCache caches the parsed projects list and config profiles, keyed on
// the resolved data directory plus each source file's path, mtime and size.
// Two writes in the same second can share an mtime, so size is part of the key
// too. OCODE_PROFILE is deliberately not cached — it is read on every call.
type profileCache struct {
	mu        sync.RWMutex
	dataDir   string
	projects  []storedProject
	profiles  map[string]config.ProfileIdentity
	projectsPath  string
	projectsMtime time.Time
	projectsSize  int64
	configPath    string
	configMtime   time.Time
	configSize    int64
}

var cache profileCache

func init() {
	shell.DirEnv = For
	// Pre-resolve the data directory once; tests that move HOME via setHomeTree
	// invalidate the cache by calling ResetCache.
	if dir, err := paths.GlobalDataDir(); err == nil {
		cache.dataDir = dir
	}
}

// ResetCache drops the cached parsed data. Tests use it after moving HOME, and
// callers use it after writing projects.json or ocodeconfig.json.
func ResetCache() {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	cache.projects = nil
	cache.profiles = nil
	cache.projectsPath = ""
	cache.projectsMtime = time.Time{}
	cache.projectsSize = 0
	cache.configPath = ""
	cache.configMtime = time.Time{}
	cache.configSize = 0
}

// loadCache reloads projects.json and ocodeconfig.json when either file's
// path/mtime/size has changed, and returns the cached parsed data. On any read
// or stat error it drops the entry so stale identity is never served.
func loadCache() ([]storedProject, map[string]config.ProfileIdentity, error) {
	dataDir, err := paths.GlobalDataDir()
	if err != nil {
		log.Printf("profileenv: resolve data dir: %v", err)
		ResetCache()
		return nil, nil, err
	}
	projectsPath := filepath.Join(dataDir, "projects.json")
	configPath, err := getGlobalOcodeConfigPath()
	if err != nil {
		log.Printf("profileenv: resolve config path: %v", err)
		ResetCache()
		return nil, nil, err
	}

	projectsInfo, projectsErr := os.Stat(projectsPath)
	configInfo, configErr := os.Stat(configPath)

	cache.mu.RLock()
	projectsUnchanged := cache.projectsPath == projectsPath &&
		projectsInfo != nil &&
		cache.projectsMtime == projectsInfo.ModTime() &&
		cache.projectsSize == projectsInfo.Size()
	configUnchanged := cache.configPath == configPath &&
		configInfo != nil &&
		cache.configMtime == configInfo.ModTime() &&
		cache.configSize == configInfo.Size()
	cache.mu.RUnlock()

	if projectsUnchanged && configUnchanged && cache.projects != nil && cache.profiles != nil {
		cache.mu.RLock()
		defer cache.mu.RUnlock()
		return cache.projects, cache.profiles, nil
	}

	// Reload whichever file changed (or both on first load).
	var projects []storedProject
	var profiles map[string]config.ProfileIdentity
	reloadProjects := !projectsUnchanged || cache.projects == nil
	reloadConfig := !configUnchanged || cache.profiles == nil

	if reloadProjects {
		if projectsErr != nil {
			if !errors.Is(projectsErr, fs.ErrNotExist) {
				log.Printf("profileenv: stat projects: %v", projectsErr)
			}
			projects = nil
		} else {
			raw, readErr := os.ReadFile(projectsPath)
			if readErr != nil {
				log.Printf("profileenv: read projects: %v", readErr)
				ResetCache()
				return nil, nil, readErr
			}
			if len(raw) == 0 {
				projects = nil
			} else if parseErr := json.Unmarshal(raw, &projects); parseErr != nil {
				log.Printf("profileenv: parse projects: %v", parseErr)
				ResetCache()
				return nil, nil, parseErr
			}
		}
	}

	if reloadConfig {
		if configErr != nil {
			if !errors.Is(configErr, fs.ErrNotExist) {
				log.Printf("profileenv: stat config: %v", configErr)
			}
			profiles = nil
		} else {
			cfg, loadErr := config.LoadOcodeConfigCopy()
			if loadErr != nil {
				log.Printf("profileenv: load config: %v", loadErr)
				ResetCache()
				return nil, nil, loadErr
			}
			profiles = make(map[string]config.ProfileIdentity, len(cfg.Profiles))
			for name, delta := range cfg.Profiles {
				profiles[name] = delta.Identity()
			}
		}
	}

	// Preserve the other side's cached value when only one file changed.
	if !reloadProjects {
		cache.mu.RLock()
		projects = cache.projects
		cache.mu.RUnlock()
	}
	if !reloadConfig {
		cache.mu.RLock()
		profiles = cache.profiles
		cache.mu.RUnlock()
	}

	cache.mu.Lock()
	cache.dataDir = dataDir
	cache.projects = projects
	cache.profiles = profiles
	cache.projectsPath = projectsPath
	if projectsInfo != nil {
		cache.projectsMtime = projectsInfo.ModTime()
		cache.projectsSize = projectsInfo.Size()
	}
	cache.configPath = configPath
	if configInfo != nil {
		cache.configMtime = configInfo.ModTime()
		cache.configSize = configInfo.Size()
	}
	cache.mu.Unlock()

	return projects, profiles, nil
}

// getGlobalOcodeConfigPath wraps config.ActiveOcodeConfigPath, which is
// exported so profileenv can reach it without an import cycle.
func getGlobalOcodeConfigPath() (string, error) {
	return config.ActiveOcodeConfigPath()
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

// ClaudeConfigDir returns the expanded CLAUDE_CONFIG_DIR the bound profile
// imposes on dir, or "" when it imposes none. It is read fresh on every call
// (not cached) so a claude_config_dir change takes effect immediately.
func ClaudeConfigDir(dir string) string {
	id, ok := identityFor(dir)
	if !ok || id.ClaudeConfigDir == "" {
		return ""
	}
	return expandHome(id.ClaudeConfigDir)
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
	// OCODE_PROFILE overrides the bound profile name but is never cached — it
	// is read on every call.
	if env := os.Getenv("OCODE_PROFILE"); env != "" {
		name = env
	}
	_, profiles, err := loadCache()
	if err != nil {
		return config.ProfileIdentity{}, false
	}
	id, ok := profiles[name]
	return id, ok
}

// boundProfile returns the profile bound to the local project whose root is the
// longest path prefix of dir, or "" when no project matches. A missing projects
// file simply means no binding.
func boundProfile(dir string) string {
	projects, _, err := loadCache()
	if err != nil {
		return ""
	}
	dir = resolvePath(dir)
	profile, best := "", -1
	for _, p := range projects {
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
