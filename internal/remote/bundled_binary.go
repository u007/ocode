package remote

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/u007/ocode/internal/version"
)

// BundledArtifactPath resolves the desktop-bundled cross-built artifact <name>
// (e.g. "velo") for goos/goarch, relative to the running executable. It is the
// exported counterpart of the install paths' bundle lookup, for callers that
// only need to know whether (and where) a bundled copy exists. The .exe suffix
// for Windows targets matches the Makefile and installer artifact names.
// Returns "" when no bundle exists for this version/platform.
func BundledArtifactPath(name, goos, goarch string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locate executable for bundled %s: %w", name, err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return bundledRemoteArtifact(exe, name, goos, goarch)
}

// bundledRemoteArtifact resolves the desktop-bundled cross-built file <name>
// (e.g. "ocode", "htrcli" or "velo") for goos/goarch, relative to the
// executable, never cwd: Finder starts apps at /. A Windows target carries a
// .exe suffix, as the Makefile and installers write it. Version directories
// prevent using stale build artifacts. The .app resource location wins over the
// sibling layout used by bare builds. Ancestors of the executable are searched
// last for a cumulative bin/remote-binaries store (the Makefile's
// DESKTOP_REMOTE_DIR layout): a dev desktop build rebuilt in place replaces
// the .app Resources bundle while an older instance keeps running, and the
// older instance must still find its own version's artifact beside the repo.
// Returns "" when no bundle exists for this version/platform.
func bundledRemoteArtifact(exe, name, goos, goarch string) (string, error) {
	if exe == "" {
		return "", nil
	}
	suffix := ""
	if goos == "windows" {
		suffix = ".exe"
	}
	dir := filepath.Dir(exe)
	roots := []string{filepath.Join(dir, "remote-binaries")}
	if filepath.Base(dir) == "MacOS" && filepath.Base(filepath.Dir(dir)) == "Contents" {
		roots = append([]string{filepath.Join(dir, "..", "Resources", "remote-binaries")}, roots...)
	}
	// Ancestor walk (bounded): a dev build under <repo>/bin/ocode.app keeps
	// the cumulative Makefile store at <repo>/bin/remote-binaries even after
	// an in-place .app rebuild replaced Resources with a newer version.
	// Dev-build convenience, not a trust boundary: any writable ancestor
	// folder can plant a bin/remote-binaries/<ver>/ocode-<os>-<arch> binary;
	// version gating pins the folder name, and upload targets verify --version
	// on the remote target.
	ancestor := filepath.Dir(dir)
	for depth := 0; depth < 6; depth++ {
		roots = append(roots, filepath.Join(ancestor, "bin", "remote-binaries"))
		parent := filepath.Dir(ancestor)
		if parent == ancestor {
			break
		}
		ancestor = parent
	}
	for _, root := range roots {
		path := filepath.Join(root, version.Version, name+"-"+goos+"-"+goarch+suffix)
		info, err := os.Stat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("stat bundled remote %s: %w", name, err)
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return "", fmt.Errorf("invalid bundled remote %s %s: expected a non-empty regular file", name, path)
		}
		// Local execute permission is unnecessary: UploadBinary reads the file,
		// and ActivateAndVerify chmods and checks --version on the target.
		return path, nil
	}
	return "", nil
}
