// Package paths provides cross-platform resolution of ocode's global data
// directories. All packages that store persistent state under the opencode
// namespace should use these functions instead of duplicating the logic.
package paths

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// AppName is the directory name used under the platform data root.
const AppName = "opencode"

// OcodeAppName is the ocode-specific directory name for ocode-only state
// (profile sidecars, window-state) that must not pollute the shared
// opencode namespace.
const OcodeAppName = "ocode"

// OcodeGlobalDataDir returns the ocode-specific global data dir:
//
//	macOS: ~/.local/share/ocode
//	Linux: $XDG_DATA_HOME/ocode or ~/.local/share/ocode
//	Windows: %LOCALAPPDATA%/ocode
func OcodeGlobalDataDir() (string, error) {
	if runtime.GOOS == "darwin" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return ensureDir(filepath.Join(home, ".local", "share", OcodeAppName))
	}
	if runtime.GOOS == "windows" {
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			return ensureDir(filepath.Join(local, OcodeAppName))
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return ensureDir(filepath.Join(home, "AppData", "Local", OcodeAppName))
	}
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		return ensureDir(filepath.Join(xdg, OcodeAppName))
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return ensureDir(filepath.Join(home, ".local", "share", OcodeAppName))
}

// gitToplevelCache memoizes `git rev-parse --show-toplevel` per working dir so
// repeated slug computations don't re-spawn git.
var gitToplevelMu sync.Mutex
var gitToplevelCache = map[string]string{}

// ProjectRoot resolves wd to the canonical project root: symlinks are resolved
// first, then `git rev-parse --show-toplevel` is used when wd is inside a git
// work tree. It falls back to wd itself when git is unavailable.
func ProjectRoot(wd string) string {
	if wd == "" {
		wd, _ = os.Getwd()
	}
	if resolved, err := filepath.EvalSymlinks(wd); err == nil {
		wd = resolved
	}
	return gitToplevel(wd)
}

// ProjectSlug returns an opaque, stable 12-hex-char identifier for the project
// containing wd. It is derived from the canonical project root (see
// ProjectRoot). On Windows the path is lower-cased before hashing so the slug
// is case-insensitive across drive-letter/volume casing differences. This is
// the same slug the session package uses to scope per-project state under
// GlobalDataDir()/project/{slug}/, but it lives here (rather than in
// internal/session) so callers that cannot import session due to an import
// cycle can still compute it.
func ProjectSlug(wd string) string {
	wd = ProjectRoot(wd)
	wd = filepath.Clean(wd)
	if runtime.GOOS == "windows" {
		wd = strings.ToLower(wd)
	}
	hash := sha256.Sum256([]byte(wd))
	return hex.EncodeToString(hash[:])[:12]
}

// ClaudeConfigDir returns Claude Code's config dir: $CLAUDE_CONFIG_DIR when
// set, else ~/.claude.
func ClaudeConfigDir() (string, error) {
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return d, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home dir: %w", err)
	}
	return filepath.Join(home, ".claude"), nil
}

// gitToplevel resolves the git repository root for wd, memoized. Returns wd
// unchanged when wd is not inside a git work tree.
func gitToplevel(wd string) string {
	gitToplevelMu.Lock()
	defer gitToplevelMu.Unlock()
	if v, ok := gitToplevelCache[wd]; ok {
		return v
	}
	result := wd
	cmd := exec.Command("git", "rev-parse", "--show-toplevel")
	cmd.Dir = wd
	if output, err := cmd.Output(); err == nil {
		result = strings.TrimSpace(string(output))
	}
	gitToplevelCache[wd] = result
	return result
}

// GlobalDataDir returns the cross-platform data directory for ocode state.
//
// Resolution order:
//  1. Windows:  %LOCALAPPDATA%\opencode
//  2. macOS:    ~/.local/share/opencode
//  3. Linux/other (XDG): $XDG_DATA_HOME/opencode  (falls back to ~/.local/share/opencode)
//
// The directory is created if it does not exist.
func GlobalDataDir() (string, error) {
	switch runtime.GOOS {
	case "windows":
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			return "", fmt.Errorf("LOCALAPPDATA not set")
		}
		return ensureDir(filepath.Join(base, AppName))

	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return ensureDir(filepath.Join(home, ".local", "share", AppName))

	default: // linux, freebsd, …
		if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
			return ensureDir(filepath.Join(xdg, AppName))
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return ensureDir(filepath.Join(home, ".local", "share", AppName))
	}
}

// GlobalConfigDir returns the cross-platform global configuration directory
// that holds opencode.json, ocodeconfig.json, auto-permission prompts, skills,
// and plugins.
//
// Resolution order:
//  1. Windows:  %APPDATA%\opencode
//  2. macOS:    ~/.config/opencode
//  3. Linux/other (XDG): $XDG_CONFIG_HOME/opencode  (falls back to ~/.config/opencode)
//
// Deliberately side-effect-free (no ensureDir): the permission and tool
// confinement layers call this on every decision to test whether a path is
// inside ocode's own config tree, and a scope probe must not create
// directories. Consumers that need to write there MkdirAll themselves (the
// config save paths already do).
func GlobalConfigDir() (string, error) {
	if runtime.GOOS == "windows" {
		base := os.Getenv("APPDATA")
		if base == "" {
			return "", fmt.Errorf("APPDATA not set")
		}
		return filepath.Join(base, AppName), nil
	}
	if runtime.GOOS != "darwin" {
		if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
			return filepath.Join(xdg, AppName), nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", AppName), nil
}

// DesktopPortPath is the file the desktop shell remembers its listen port in.
// It lives next to the global ocode config: $OPENCODE_CONFIG_DIR when set, else
// %APPDATA%\opencode on Windows, else ~/.config/opencode. The desktop shell
// writes it and the permission layer treats it as permission-defining, so both
// resolve it here.
func DesktopPortPath() (string, error) {
	if customDir := os.Getenv("OPENCODE_CONFIG_DIR"); customDir != "" {
		return filepath.Join(customDir, "desktop-port"), nil
	}
	if runtime.GOOS == "windows" {
		appData := os.Getenv("APPDATA")
		if appData == "" {
			return "", fmt.Errorf("desktop: APPDATA is not set")
		}
		return filepath.Join(appData, "opencode", "desktop-port"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "opencode", "desktop-port"), nil
}

// GitIgnoreFiles returns the standard global git-ignore file candidates:
//   - $XDG_CONFIG_HOME/git/ignore when XDG_CONFIG_HOME is set (absolute),
//     else ~/.config/git/ignore (git's core.excludesFile default)
//   - ~/.gitignore_global and ~/.gitignore (common legacy global files)
//
// It follows git/XDG semantics deliberately separate from GlobalConfigDir
// (which ignores XDG_CONFIG_HOME on macOS). Only these exact files are
// returned — never a parent directory — so callers grant exact-file scope,
// not broad ~/.config or $HOME access. An arbitrary core.excludesFile value
// is intentionally NOT honored: a user-configurable path must not become a
// permission/sandbox bypass.
//
// Side-effect-free (no disk writes, no existence probe): missing candidates
// are still returned. The permission scope treats them as in-scope via its
// Clean fallback, while the sandbox backends skip missing paths (fail-closed;
// create the file outside sandbox once, then it is writable inside).
func GitIgnoreFiles() []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(p string) {
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		if clean == "" || clean == "/" || clean == "." {
			return
		}
		if _, ok := seen[clean]; ok {
			return
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		if filepath.IsAbs(xdg) && filepath.Clean(xdg) != "/" {
			add(filepath.Join(xdg, "git", "ignore"))
		} else if home, err := os.UserHomeDir(); err == nil && home != "" {
			add(filepath.Join(home, ".config", "git", "ignore"))
		}
	} else if home, err := os.UserHomeDir(); err == nil && home != "" {
		add(filepath.Join(home, ".config", "git", "ignore"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		add(filepath.Join(home, ".gitignore_global"))
		add(filepath.Join(home, ".gitignore"))
	}
	return out
}

// ProjectSessionsDir returns the per-project sessions directory under the
// global data dir. The slug is an opaque identifier derived from the project
// root (e.g. a SHA-256 prefix).
func ProjectSessionsDir(slug string) (string, error) {
	base, err := GlobalDataDir()
	if err != nil {
		return "", err
	}
	return ensureDir(filepath.Join(base, "project", slug, "sessions"))
}

// LogsDir returns the log directory shared by every ocode process —
// <GlobalDataDir>/logs, i.e. ~/.local/share/opencode/logs on macOS,
// $XDG_DATA_HOME/opencode/logs on Linux, %LOCALAPPDATA%\opencode\logs on
// Windows. Each process uses its own filename prefix (tui-*, desktop.log). The
// directory is created if it does not exist.
func LogsDir() (string, error) {
	base, err := GlobalDataDir()
	if err != nil {
		return "", err
	}
	return ensureDir(filepath.Join(base, "logs"))
}

// ServersDir returns the directory holding one registry entry per live
// `ocode serve` process. A starting server reads it to report sibling servers
// running a different version: such a server keeps a remote host's workspace
// alive, and its explicit restart retires the shared remote server, which kills
// in-flight turns. Absent entries are self-cleaning (the owner removes its
// file on exit and a scanner drops records whose pid is gone).
func ServersDir() (string, error) {
	base, err := GlobalDataDir()
	if err != nil {
		return "", err
	}
	return ensureDir(filepath.Join(base, "servers"))
}

// PeersDir returns the directory holding one control socket per live ocode
// process (internal/peerctl). It is 0700: the socket's only access control is
// the same-uid check the directory mode gives.
func PeersDir() (string, error) {
	base, err := GlobalDataDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "peers")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create directory %s: %w", dir, err)
	}
	// MkdirAll leaves an existing directory's mode alone.
	if err := os.Chmod(dir, 0o700); err != nil {
		return "", fmt.Errorf("chmod %s: %w", dir, err)
	}
	return dir, nil
}

// MCPLogDBPath is the SQLite file holding the MCP traffic log (internal/mcplog),
// directly under the global data dir. Its directory is created on resolve.
func MCPLogDBPath() (string, error) {
	base, err := GlobalDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "mcp-logs.db"), nil
}

// UsageDir returns the usage data directory under the global data dir.
func UsageDir() (string, error) {
	base, err := GlobalDataDir()
	if err != nil {
		return "", err
	}
	return ensureDir(filepath.Join(base, "usage"))
}

func ensureDir(path string) (string, error) {
	if err := os.MkdirAll(path, 0755); err != nil {
		return "", fmt.Errorf("create directory %s: %w", path, err)
	}
	return path, nil
}
