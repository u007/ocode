package remote

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/version"
)

// veloFixture places a bundled velo for goos/goarch beside a fake desktop
// executable and returns that executable's path.
func veloFixture(t *testing.T, goos, goarch string) string {
	t.Helper()
	root := t.TempDir()
	exe := filepath.Join(root, "ocode-desktop")
	writeBinaryFixture(t, exe)
	writeBinaryFixture(t, filepath.Join(root, "remote-binaries", version.Version, veloName+"-"+goos+"-"+goarch))
	return exe
}

// markVeloNotInstalled makes the installed-check miss so a test reaches the
// upload path. Without it the fake transport's zero ExecResult (exit 0) would
// look like an already-installed velo.
func markVeloNotInstalled(ft *fakeTransport) {
	ft.execResults["test -x "+shellQuotePath(RemoteVeloPath(version.Version))] = ExecResult{ExitCode: 1}
}

func TestEnsureVeloUsesSystemBinary(t *testing.T) {
	exe := veloFixture(t, "linux", "amd64")
	ft := newFakeTransport()
	ft.execResults["command -v velo"] = ExecResult{Stdout: "/usr/local/bin/velo\n"}

	if err := ensureVeloFrom(ft, exe, "linux", "amd64"); err != nil {
		t.Fatalf("system velo: %v", err)
	}
	if ft.copyDestPath != "" {
		t.Fatalf("a system velo must not be shadowed by an upload, uploaded to %q", ft.copyDestPath)
	}
	if len(ft.execCalls) != 1 || ft.execCalls[0] != "command -v velo" {
		t.Fatalf("calls = %v; want only the PATH probe", ft.execCalls)
	}
}

// TestEnsureVeloDoesNotReuploadWhenInstalled: a reconnect must not re-upload a
// velo that is already installed and runnable for this version.
func TestEnsureVeloDoesNotReuploadWhenInstalled(t *testing.T) {
	exe := veloFixture(t, "linux", "amd64")
	ft := newFakeTransport()
	ft.execResults["command -v velo"] = ExecResult{ExitCode: 1}
	final := RemoteVeloPath(version.Version)
	ft.execResults["test -x "+shellQuotePath(final)] = ExecResult{ExitCode: 0}
	ft.execResults[shellQuotePath(final)+" version"] = ExecResult{ExitCode: 0, Stdout: "velo 0.1.0\n"}

	if err := ensureVeloFrom(ft, exe, "linux", "amd64"); err != nil {
		t.Fatalf("installed velo: %v", err)
	}
	if ft.copyDestPath != "" {
		t.Fatalf("an installed velo must not be re-uploaded, uploaded to %q", ft.copyDestPath)
	}
}

func TestEnsureVeloSkipsPlatformWithoutBundle(t *testing.T) {
	exe := veloFixture(t, "linux", "amd64")
	ft := newFakeTransport()
	ft.execResults["command -v velo"] = ExecResult{ExitCode: 1}
	markVeloNotInstalled(ft)

	if err := ensureVeloFrom(ft, exe, "linux", "arm64"); err != nil {
		t.Fatalf("no bundle must be a logged no-op, got %v", err)
	}
	if ft.copyDestPath != "" {
		t.Fatalf("nothing should be uploaded when no bundle exists, got %q", ft.copyDestPath)
	}
}

func TestEnsureVeloInstallsBundleThenVerifies(t *testing.T) {
	exe := veloFixture(t, "linux", "amd64")
	ft := newFakeTransport()
	ft.execResults["command -v velo"] = ExecResult{ExitCode: 1}
	markVeloNotInstalled(ft)

	partial := remotePartialPath(version.Version, veloName)
	final := RemoteVeloPath(version.Version)
	installCmd := "chmod +x " + shellQuotePath(partial) + " && mv " + shellQuotePath(partial) + " " + shellQuotePath(final)
	verifyCmd := shellQuotePath(final) + " version"
	ft.execResults[installCmd] = ExecResult{ExitCode: 0}
	ft.execResults[verifyCmd] = ExecResult{Stdout: "velo 0.1.0\n"}

	if err := ensureVeloFrom(ft, exe, "linux", "amd64"); err != nil {
		t.Fatalf("install: %v", err)
	}
	if ft.copyDestPath != partial {
		t.Fatalf("uploaded to %q; want %q", ft.copyDestPath, partial)
	}
	if len(ft.copyContent) == 0 {
		t.Fatal("bundled velo was not uploaded")
	}
	if !slices.Contains(ft.execCalls, installCmd) {
		t.Fatalf("activation command %q not run; calls: %v", installCmd, ft.execCalls)
	}
	if !slices.Contains(ft.execCalls, verifyCmd) {
		t.Fatalf("verify command %q not run; calls: %v", verifyCmd, ft.execCalls)
	}
}

func TestEnsureVeloVerifyFailureNamesRemotePath(t *testing.T) {
	exe := veloFixture(t, "linux", "amd64")
	ft := newFakeTransport()
	ft.execResults["command -v velo"] = ExecResult{ExitCode: 1}
	markVeloNotInstalled(ft)

	final := RemoteVeloPath(version.Version)
	// The binary activates but reports nothing, so the install must fail loudly.
	ft.execResults[shellQuotePath(final)+" version"] = ExecResult{Stdout: ""}

	err := ensureVeloFrom(ft, exe, "linux", "amd64")
	if err == nil || !strings.Contains(err.Error(), final) {
		t.Fatalf("verify failure must name %s, got %v", final, err)
	}
	if !strings.Contains(err.Error(), "no version reported") {
		t.Fatalf("verify failure = %v; want a no-version diagnostic", err)
	}
}

// TestVeloResolutionOrder_SystemThenSiblingBesideOcode pins the two halves of
// the order this package owns: a system velo wins and the bundled copy is never
// uploaded; without one the bundle is uploaded into the ocode version dir, so
// the host finds it beside ocode. The sibling-first runtime lookup itself lives
// in velowatch.ResolveBinary (a different package).
func TestVeloResolutionOrder_SystemThenSiblingBesideOcode(t *testing.T) {
	exe := veloFixture(t, "linux", "amd64")

	system := newFakeTransport()
	system.execResults["command -v velo"] = ExecResult{Stdout: "/usr/bin/velo\n"}
	if err := ensureVeloFrom(system, exe, "linux", "amd64"); err != nil {
		t.Fatalf("system velo: %v", err)
	}
	if system.copyDestPath != "" {
		t.Fatalf("system velo must win over the bundle, uploaded to %q", system.copyDestPath)
	}

	remote := newFakeTransport()
	remote.execResults["command -v velo"] = ExecResult{ExitCode: 1}
	markVeloNotInstalled(remote)
	remote.execResults[shellQuotePath(RemoteVeloPath(version.Version))+" version"] = ExecResult{Stdout: "velo 0.1.0\n"}
	if err := ensureVeloFrom(remote, exe, "linux", "amd64"); err != nil {
		t.Fatalf("bundled velo: %v", err)
	}
	if got, want := filepath.Dir(RemoteVeloPath(version.Version)), filepath.Dir(RemoteBinaryPath(version.Version)); got != want {
		t.Fatalf("velo lands in %q; want the ocode version dir %q", got, want)
	}
}
