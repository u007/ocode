package remote

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/version"
)

func writeBinaryFixture(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("CLI fixture"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func resolvedFixture(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func TestPrepareLocalBuildPrebuilt(t *testing.T) {
	// Neither a source checkout nor Go is available, as in a Finder launch.
	t.Chdir(string(filepath.Separator))
	t.Setenv("PATH", t.TempDir())
	for _, platform := range []struct{ os, arch string }{
		{"linux", "amd64"}, {"linux", "arm64"}, {"darwin", "amd64"}, {"darwin", "arm64"},
	} {
		t.Run(platform.os+"-"+platform.arch, func(t *testing.T) {
			root := t.TempDir()
			exe := filepath.Join(root, "ocode.app", "Contents", "MacOS", "ocode")
			writeBinaryFixture(t, exe)
			want := filepath.Join(root, "ocode.app", "Contents", "Resources", "remote-binaries", version.Version, "ocode-"+platform.os+"-"+platform.arch)
			writeBinaryFixture(t, want)
			want = resolvedFixture(t, want)
			build, err := prepareLocalBuild(platform.os, platform.arch, "", exe, false)
			if err != nil {
				t.Fatal(err)
			}
			if build.Path != want || !build.Reused {
				t.Fatalf("got %+v; want borrowed artifact %s", build, want)
			}
			ft := newFakeTransport()
			ft.execResults[shellQuotePath(RemoteBinaryPath(version.Version))+" --version"] = ExecResult{Stdout: version.Version + "\n"}
			if err := InstallBinary(ft, version.Version, build.Path); err != nil {
				t.Fatal(err)
			}
			if string(ft.copyContent) != "CLI fixture" {
				t.Fatal("bundled CLI not uploaded")
			}
			if _, err := os.Stat(want); err != nil {
				t.Fatalf("bundled artifact removed: %v", err)
			}
		})
	}
}

func TestPrepareLocalBuildCLIOnlyReuse(t *testing.T) {
	t.Chdir(string(filepath.Separator))
	t.Setenv("PATH", t.TempDir())
	exe := filepath.Join(t.TempDir(), "ocode") // Packaged GUI is also named ocode.
	writeBinaryFixture(t, exe)
	exe = resolvedFixture(t, exe)
	build, err := prepareLocalBuild(runtime.GOOS, runtime.GOARCH, "", exe, true)
	if err != nil || build.Path != exe || !build.Reused {
		t.Fatalf("CLI reuse = %+v, %v", build, err)
	}
	if _, err := prepareLocalBuild(runtime.GOOS, runtime.GOARCH, "", exe, false); err == nil || !strings.Contains(err.Error(), "make desktop-app") {
		t.Fatalf("desktop executable must not be uploaded as CLI: %v", err)
	}
	// A bundled CLI takes precedence even on a matching platform.
	want := filepath.Join(filepath.Dir(exe), "remote-binaries", version.Version, "ocode-"+runtime.GOOS+"-"+runtime.GOARCH)
	writeBinaryFixture(t, want)
	build, err = prepareLocalBuild(runtime.GOOS, runtime.GOARCH, "", exe, false)
	if err != nil || build.Path != want || !build.Reused {
		t.Fatalf("desktop bundled selection = %+v, %v", build, err)
	}
}

func TestBundledRemoteBinaryRejectsStaleAndEmpty(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "ocode-desktop")
	base := filepath.Join(filepath.Dir(exe), "remote-binaries")
	writeBinaryFixture(t, filepath.Join(base, "old-version", "ocode-linux-amd64"))
	if path, err := bundledRemoteArtifact(exe, "ocode", "linux", "amd64"); err != nil || path != "" {
		t.Fatalf("stale version selected: %q, %v", path, err)
	}
	path := filepath.Join(base, version.Version, "ocode-linux-amd64")
	writeBinaryFixture(t, path)
	if err := os.Truncate(path, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := bundledRemoteArtifact(exe, "ocode", "linux", "amd64"); err == nil {
		t.Fatal("empty artifact accepted")
	}
}

// The Windows .exe suffix is applied by the underlying lookup, not by the
// executable-relative wrapper, so this pins bundledRemoteArtifact directly.
// (The wrapper's own behaviour is pinned by TestBundledArtifactPath_NoBundle.)
func TestBundledRemoteArtifact_WindowsExeSuffix(t *testing.T) {
	// Resolve the temp root once: /var is a symlink to /private/var on macOS and
	// BundledArtifactPath resolves the executable before joining the bundle path.
	root := resolvedFixture(t, t.TempDir())
	exe := filepath.Join(root, "ocode-desktop")
	base := filepath.Join(root, "remote-binaries", version.Version)
	// A bare windows name is not the artifact the Makefile writes.
	writeBinaryFixture(t, filepath.Join(base, "velo-windows-amd64"))
	if path, err := bundledRemoteArtifact(exe, "velo", "windows", "amd64"); err != nil || path != "" {
		t.Fatalf("bare windows name selected: %q, %v", path, err)
	}
	want := filepath.Join(base, "velo-windows-amd64.exe")
	writeBinaryFixture(t, want)
	path, err := bundledRemoteArtifact(exe, "velo", "windows", "amd64")
	if err != nil || path != want {
		t.Fatalf("windows artifact = %q, %v; want %s", path, err, want)
	}
	// Only Windows takes the suffix.
	linux := filepath.Join(base, "velo-linux-amd64")
	writeBinaryFixture(t, linux)
	if path, err := bundledRemoteArtifact(exe, "velo", "linux", "amd64"); err != nil || path != linux {
		t.Fatalf("linux artifact = %q, %v; want %s", path, err, linux)
	}
}

func TestBundledArtifactPath_NoBundleReturnsEmpty(t *testing.T) {
	// The test binary has no remote-binaries sibling, so the wrapper reports
	// absence without error and without inventing a path.
	path, err := BundledArtifactPath("velo", runtime.GOOS, runtime.GOARCH)
	if err != nil || path != "" {
		t.Fatalf("BundledArtifactPath = %q, %v; want empty, nil", path, err)
	}
}
