package remote

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/u007/ocode/internal/version"
)

// devCheckout is the ocode source checkout a local developer build was made
// from. It is set only at link time, by the Makefile's DESKTOP_BUILD and
// DESKTOP_INSTALL targets (-X ...remote.devCheckout=<repo>), and is empty in
// every published build. A `make desktop-app` bundle launched from Finder starts
// at cwd `/`, so it cannot find the repo's cumulative bin/remote-binaries store
// or its source tree by any runtime search. It is never derived from the
// executable's location: any writable folder above an installed app could plant
// a binary or a source tree there, and that result is uploaded to remote hosts
// or executed locally.
var devCheckout string

// BundledArtifactPath resolves the desktop-bundled cross-built artifact <name>
// (e.g. "velo") for goos/goarch, relative to the running executable. It is the
// exported counterpart of the install paths' bundle lookup, for callers that
// only need to know whether (and where) a bundled copy exists. The result is
// executed locally, so only the executable's own bundle is searched (the .app
// Resources folder and the folder beside the executable), never the developer
// checkout store. The .exe suffix for Windows targets matches the Makefile and
// installer artifact names. Returns "" when no bundle exists for this
// version/platform.
func BundledArtifactPath(name, goos, goarch string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locate executable for bundled %s: %w", name, err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return bundledArtifactPathFrom(exe, name, goos, goarch)
}

// bundledArtifactPathFrom is BundledArtifactPath with the executable injected,
// so the lookup can be pointed at a fixture directory.
func bundledArtifactPathFrom(exe, name, goos, goarch string) (string, error) {
	if exe == "" {
		return "", nil
	}
	return findBundledArtifact(executableBundleRoots(exe), name, goos, goarch)
}

// bundledRemoteArtifact resolves the desktop-bundled cross-built file <name>
// (e.g. "ocode", "htrcli" or "velo") for goos/goarch, relative to the
// executable, never cwd: Finder starts apps at /. A Windows target carries a
// .exe suffix, as the Makefile and installers write it. Version directories
// prevent using stale build artifacts. The search order is the .app Resources
// folder, the folder beside the executable, and, only when this binary was
// built by a local developer build (devCheckout set), the cumulative
// <checkout>/bin/remote-binaries store. That last root lets an older instance
// keep finding its own version after an in-place .app rebuild replaced
// Resources. Returns "" when no bundle exists for this version/platform.
func bundledRemoteArtifact(exe, name, goos, goarch string) (string, error) {
	if exe == "" {
		return "", nil
	}
	roots := executableBundleRoots(exe)
	if devCheckout != "" {
		roots = append(roots, devStoreRoot(devCheckout))
	}
	return findBundledArtifact(roots, name, goos, goarch)
}

// executableBundleRoots lists the folders that hold bundled artifacts for the
// executable, in search order: the .app Resources folder (when the executable
// sits in Contents/MacOS), then the folder beside the executable.
func executableBundleRoots(exe string) []string {
	dir := filepath.Dir(exe)
	roots := []string{filepath.Join(dir, "remote-binaries")}
	if filepath.Base(dir) == "MacOS" && filepath.Base(filepath.Dir(dir)) == "Contents" {
		roots = append([]string{filepath.Join(dir, "..", "Resources", "remote-binaries")}, roots...)
	}
	return roots
}

// devStoreRoot is the cumulative bin/remote-binaries store the Makefile writes
// inside a source checkout (its DESKTOP_REMOTE_DIR).
func devStoreRoot(checkout string) string {
	return filepath.Join(checkout, "bin", "remote-binaries")
}

// findBundledArtifact returns the first root that holds <name>-<goos>-<goarch>
// (with .exe for Windows) under the running version's directory. A root that
// holds an empty or non-regular entry is an error, not a skip.
func findBundledArtifact(roots []string, name, goos, goarch string) (string, error) {
	suffix := ""
	if goos == "windows" {
		suffix = ".exe"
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
