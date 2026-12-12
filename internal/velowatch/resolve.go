// Package velowatch owns the lifecycle of one `velo watch` snapshot daemon per
// enabled project root: binary resolution, the `.gitignore` helper, the process
// table and the status state. It never writes project files itself.
package velowatch

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/remote"
)

// helperTimeout bounds the short-lived helper invocations (`version`,
// `gitignore`). The watcher itself is long-lived and never context-bounded.
const helperTimeout = 10 * time.Second

// bundledArtifactPath is the bundled-artifact lookup, stubbed in tests. It is a
// variable so resolution can be exercised without a desktop bundle.
var bundledArtifactPath = remote.BundledArtifactPath

// ResolveBinary picks the velo executable for a project and records its
// `velo version` output. The version is best-effort (empty when the helper
// fails); it never fails resolution. Resolution is ResolveBinaryPath, so a
// caller that must not execute the binary (the read-only permission decision)
// uses that instead.
func ResolveBinary(root string, entry config.VeloProject) (binary, version string, err error) {
	binary, err = ResolveBinaryPath(root, entry)
	if err != nil {
		return "", "", err
	}
	return binary, binaryVersion(binary), nil
}

// ResolveBinaryPath picks the velo executable for a project, first match wins:
//
//  1. the per-user `Binary` override (must be absolute),
//  2. `velo` on PATH,
//  3. a sibling of the running ocode executable (`velo`/`velo.exe`), which is
//     how a remote host finds its uploaded `~/.ocode/bin/<ver>/velo`,
//  4. the desktop-bundled cross-built artifact for this GOOS/GOARCH.
//
// It never executes the chosen binary. A configured override that is not
// executable is an error rather than a silent fallthrough: the user asked for
// that exact binary. The chosen path is returned with symlinks resolved.
func ResolveBinaryPath(root string, entry config.VeloProject) (string, error) {
	_ = root // kept for the shared signature used by the Part 03 permission rule

	override := strings.TrimSpace(entry.Binary)
	if override != "" {
		if !filepath.IsAbs(override) {
			return "", fmt.Errorf("velo binary override %q is not an absolute path", override)
		}
		if !executableFile(override) {
			return "", fmt.Errorf("velo binary override %q is not executable", override)
		}
		resolved, rerr := filepath.EvalSymlinks(override)
		if rerr != nil {
			return "", fmt.Errorf("resolve velo binary %q: %w", override, rerr)
		}
		return resolved, nil
	}

	type candidate struct {
		label string
		path  string
	}
	var candidates []candidate
	if p, lookErr := exec.LookPath("velo"); lookErr == nil && p != "" {
		candidates = append(candidates, candidate{"PATH", p})
	}
	if p := siblingBinary(); p != "" {
		candidates = append(candidates, candidate{"sibling of the ocode executable", p})
	}
	if p, bundleErr := bundledArtifactPath("velo", runtime.GOOS, runtime.GOARCH); bundleErr == nil && p != "" {
		candidates = append(candidates, candidate{"bundled artifact", p})
	}

	var considered []string
	for _, c := range candidates {
		considered = append(considered, fmt.Sprintf("%s (%s)", c.path, c.label))
		if !executableFile(c.path) {
			continue
		}
		resolved, rerr := filepath.EvalSymlinks(c.path)
		if rerr != nil {
			return "", fmt.Errorf("resolve velo binary %q: %w", c.path, rerr)
		}
		return resolved, nil
	}
	return "", fmt.Errorf("velo binary not found; tried %s", strings.Join(considered, ", "))
}

// SanitizeForPrompt makes a user-controlled path safe to embed on a single line
// of a prompt block: every C0 control (including CR and LF) and DEL becomes a
// space, so a crafted binary or store path cannot inject a new prompt line.
func SanitizeForPrompt(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) || r == 0x2028 || r == 0x2029 {
			return ' '
		}
		return r
	}, s)
}

// siblingBinary returns the `velo` executable beside the running ocode binary.
// The Windows build names it velo.exe, matching the Makefile and installers.
func siblingBinary() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	name := "velo"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(filepath.Dir(exe), name)
}

// binaryVersion runs `<binary> version` on a short deadline. It is best-effort:
// any failure yields "".
func binaryVersion(binary string) string {
	ctx, cancel := context.WithTimeout(context.Background(), helperTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, binary, "version").CombinedOutput()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// executableFile reports whether path is an existing, non-directory file that
// can be executed. Windows has no executable permission bits, so existence is
// the whole test there.
func executableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode().Perm()&0o111 != 0
}
