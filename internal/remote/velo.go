package remote

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/u007/ocode/internal/version"
)

// veloName is the remote file name of the velo CLI. It is installed beside the
// ocode binary in the same version directory, so the two upgrade together and
// GCVersions retires both.
const veloName = "velo"

// RemoteVeloPath returns the full remote path to velo for an ocode version.
// It sits beside RemoteBinaryPath so a host can find it relative to ocode.
func RemoteVeloPath(ver string) string {
	return RemoteBinDir + "/" + ver + "/" + veloName
}

// EnsureVelo installs the velo bundled with the desktop app into the ocode
// version directory on the remote host. A host that already has its own `velo`
// on PATH is left untouched: the system path stays the user's own and is never
// shadowed by a link. A platform with no bundle is logged and returns nil; the
// watcher then reports velo as unavailable.
func EnsureVelo(t Transport, goos, goarch string) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate executable for bundled velo: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return ensureVeloFrom(t, exe, goos, goarch)
}

// ensureVeloFrom is EnsureVelo with the running executable injected, so the
// bundle lookup can be pointed at a fixture directory.
func ensureVeloFrom(t Transport, exe, goos, goarch string) error {
	if hasSystemVelo(t) {
		return nil
	}
	ver := version.Version
	// Reconnecting must not re-upload a velo that is already installed for this
	// version. An installed binary that answers `version` is enough; a stale or
	// broken one falls through to the upload below.
	if veloInstalled(t, ver) {
		return nil
	}
	bundled, err := bundledRemoteArtifact(exe, veloName, goos, goarch)
	if err != nil {
		return err
	}
	if bundled == "" {
		log.Printf("remote velo: no bundled %s/%s build for ocode v%s; velo is not installed on the remote", goos, goarch, ver)
		return nil
	}
	if err := uploadArtifact(t, ver, veloName, bundled); err != nil {
		return err
	}
	return activateArtifactAndVerify(t, ver, veloName, "version")
}

// veloInstalled reports whether this version's velo is already installed and
// runnable on the remote. It uses RemoteVeloPath so the check and the upload
// agree on the layout.
func veloInstalled(t Transport, ver string) bool {
	path := RemoteVeloPath(ver)
	if res, err := t.Exec("test -x " + shellQuotePath(path)); err != nil || res.ExitCode != 0 {
		return false
	}
	res, err := t.Exec(shellQuotePath(path) + " version")
	return err == nil && res.ExitCode == 0
}

// hasSystemVelo reports whether the host has its own velo on PATH. A failed or
// empty answer means "assume absent" and fall through to the bundled copy.
func hasSystemVelo(t Transport) bool {
	res, err := t.Exec("command -v velo")
	return err == nil && res.ExitCode == 0 && strings.TrimSpace(res.Stdout) != ""
}
