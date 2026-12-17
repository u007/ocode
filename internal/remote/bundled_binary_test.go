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

// The Windows .exe suffix is applied by findBundledArtifact, so this pins
// bundledRemoteArtifact directly.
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

// A dev .app rebuilt in place (Resources now holds only the new version)
// while an older instance still runs: the older instance must find its own
// version in the cumulative <checkout>/bin/remote-binaries store, but only when
// this binary records that checkout. Published builds record none, so the
// store above the executable is never searched.
func TestBundledRemoteArtifact_DevStoreOnlyWithDevCheckout(t *testing.T) {
	root := resolvedFixture(t, t.TempDir())
	exe := filepath.Join(root, "bin", "ocode.app", "Contents", "MacOS", "ocode")
	writeBinaryFixture(t, exe)
	store := filepath.Join(root, "bin", "remote-binaries", version.Version, "ocode-linux-amd64")
	writeBinaryFixture(t, store)

	// A planted store above the app is ignored when no dev checkout is recorded.
	setDevCheckout(t, "")
	if path, err := bundledRemoteArtifact(exe, "ocode", "linux", "amd64"); err != nil || path != "" {
		t.Fatalf("store above exe used without devCheckout: %q, %v", path, err)
	}

	setDevCheckout(t, root)
	path, err := bundledRemoteArtifact(exe, "ocode", "linux", "amd64")
	if err != nil || path != store {
		t.Fatalf("dev store = %q, %v; want %q", path, err, store)
	}
	resources := filepath.Join(root, "bin", "ocode.app", "Contents", "Resources", "remote-binaries", version.Version, "ocode-linux-amd64")
	writeBinaryFixture(t, resources)
	path, err = bundledRemoteArtifact(exe, "ocode", "linux", "amd64")
	if err != nil || path != resources {
		t.Fatalf("resources must win = %q, %v; want %q", path, err, resources)
	}
	// A platform the store does not hold yields "".
	if path, err := bundledRemoteArtifact(exe, "ocode", "linux", "s390x"); err != nil || path != "" {
		t.Fatalf("missing platform = %q, %v; want empty", path, err)
	}
}

// The executable-local lookup that feeds local execution (velowatch) must never
// see the developer checkout store, even when devCheckout is set: that store
// lives in a repo the agent can write to. Bundled copies are still found.
func TestBundledArtifactPath_IgnoresDevStore(t *testing.T) {
	root := resolvedFixture(t, t.TempDir())
	exe := filepath.Join(root, "bin", "ocode.app", "Contents", "MacOS", "ocode-desktop")
	writeBinaryFixture(t, exe)
	store := filepath.Join(root, "bin", "remote-binaries", version.Version, "velo-linux-amd64")
	writeBinaryFixture(t, store)
	setDevCheckout(t, root)

	path, err := bundledArtifactPathFrom(exe, "velo", "linux", "amd64")
	if err != nil || path != "" {
		t.Fatalf("local lookup used the dev store: %q, %v", path, err)
	}
	// The upload path does use it, which is the contrast this test relies on.
	if path, err := bundledRemoteArtifact(exe, "velo", "linux", "amd64"); err != nil || path != store {
		t.Fatalf("upload lookup = %q, %v; want %q", path, err, store)
	}
	// Bundled copies beside the executable still resolve for local execution.
	beside := filepath.Join(filepath.Dir(exe), "remote-binaries", version.Version, "velo-linux-amd64")
	writeBinaryFixture(t, beside)
	path, err = bundledArtifactPathFrom(exe, "velo", "linux", "amd64")
	if err != nil || path != beside {
		t.Fatalf("beside-exe bundle = %q, %v; want %q", path, err, beside)
	}
}

// writeOcodeCheckout lays out the minimal files isOcodeCheckoutAtVersion reads.
func writeOcodeCheckout(t *testing.T, root, ver string) {
	t.Helper()
	for rel, content := range map[string]string{
		"go.mod":                      "module github.com/u007/ocode\n\ngo 1.26\n",
		"internal/version/version.go": "package version\n\nconst Version = \"" + ver + "\"\n",
	} {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// setDevCheckout sets the link-time dev checkout for one test and restores it.
func setDevCheckout(t *testing.T, dir string) {
	t.Helper()
	prev := devCheckout
	devCheckout = dir
	t.Cleanup(func() { devCheckout = prev })
}

// The recorded dev checkout is used when it is version-matched, and a stale one
// is rejected. The working directory is a fresh temp dir with no checkout above
// it, so nothing else can satisfy the lookup.
func TestLocalSourceCheckout_DevCheckoutGuards(t *testing.T) {
	t.Chdir(t.TempDir())
	root := resolvedFixture(t, t.TempDir())
	writeOcodeCheckout(t, root, version.Version)
	setDevCheckout(t, root)
	got, err := localSourceCheckout()
	if err != nil || got != root {
		t.Fatalf("dev checkout = %q, %v; want %q", got, err, root)
	}
	// A stale checkout is refused, and no ancestor search rescues it here.
	writeOcodeCheckout(t, root, "0.0.0-stale")
	if got, err := localSourceCheckout(); err == nil || !strings.Contains(err.Error(), "not a version-matched ocode checkout") {
		t.Fatalf("stale dev checkout = %q, %v; want version-match error", got, err)
	}
}

// With no dev checkout recorded, a planted checkout above the executable is not
// a source for a build. The build must fail with the no-checkout error and must
// never reach `go build`: PATH holds no go binary, so a compile attempt would
// produce a different error.
func TestPrepareLocalBuild_PlantedCheckoutAboveExeNotUsed(t *testing.T) {
	t.Chdir(t.TempDir())
	setDevCheckout(t, "")
	t.Setenv("PATH", t.TempDir())
	root := resolvedFixture(t, t.TempDir())
	writeOcodeCheckout(t, root, version.Version)
	exe := filepath.Join(root, "bin", "ocode.app", "Contents", "MacOS", "ocode-desktop")
	writeBinaryFixture(t, exe)
	_, err := prepareLocalBuild("linux", "amd64", "", exe, false)
	if err == nil || !strings.Contains(err.Error(), "no ocode source checkout") {
		t.Fatalf("planted checkout above exe used or wrong error: %v", err)
	}
	// The compile-failure prefix is "cross-compile <os>/<arch>:"; the
	// no-checkout message only mentions cross-compiling in prose.
	if strings.Contains(err.Error(), "cross-compile linux/amd64:") {
		t.Fatalf("a compile was attempted: %v", err)
	}
}

// The working-directory ancestor search is unchanged: it finds a version-matched
// checkout from any subdirectory.
func TestLocalSourceCheckout_CwdAncestorFallback(t *testing.T) {
	setDevCheckout(t, "")
	root := resolvedFixture(t, t.TempDir())
	writeOcodeCheckout(t, root, version.Version)
	sub := filepath.Join(root, "internal", "remote")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	got, err := localSourceCheckout()
	if err != nil || got != root {
		t.Fatalf("cwd checkout = %q, %v; want %q", got, err, root)
	}
}

// A stale dev checkout does not block the working-directory fallback.
func TestLocalSourceCheckout_StaleDevCheckoutFallsBackToCwd(t *testing.T) {
	stale := resolvedFixture(t, t.TempDir())
	writeOcodeCheckout(t, stale, "0.0.0-stale")
	setDevCheckout(t, stale)
	root := resolvedFixture(t, t.TempDir())
	writeOcodeCheckout(t, root, version.Version)
	t.Chdir(root)
	got, err := localSourceCheckout()
	if err != nil || got != root {
		t.Fatalf("fallback = %q, %v; want %q", got, err, root)
	}
}

// A bundle right next to the app must win over the recorded dev checkout store:
// roots are searched in order, bundled copies first.
func TestBundledRemoteArtifact_NextToAppWinsOverDevStore(t *testing.T) {
	root := resolvedFixture(t, t.TempDir())
	exe := filepath.Join(root, "bin", "ocode.app", "Contents", "MacOS", "ocode")
	writeBinaryFixture(t, exe)
	setDevCheckout(t, root)
	devStore := filepath.Join(root, "bin", "remote-binaries", version.Version, "ocode-linux-amd64")
	writeBinaryFixture(t, devStore)
	nextToApp := filepath.Join(root, "bin", "ocode.app", "Contents", "MacOS", "remote-binaries", version.Version, "ocode-linux-amd64")
	writeBinaryFixture(t, nextToApp)
	path, err := bundledRemoteArtifact(exe, "ocode", "linux", "amd64")
	if err != nil || path != nextToApp {
		t.Fatalf("next-to-app bundle should win = %q, %v; want %q", path, err, nextToApp)
	}
}

// The checker must accept the real version.go so a reformat of that file does
// not silently break source-build fallback, and it must reject a fork module.
func TestIsOcodeCheckoutAtVersion_RealVersionGo(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("..", "version", "version.go"))
	if err != nil {
		t.Fatalf("read real version.go: %v", err)
	}
	root := t.TempDir()
	writeFile := func(rel string, data []byte) {
		t.Helper()
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("go.mod", []byte("module github.com/u007/ocode\n\ngo 1.26\n"))
	writeFile("internal/version/version.go", content)
	if !isOcodeCheckoutAtVersion(root, version.Version) {
		t.Fatalf("isOcodeCheckoutAtVersion rejected the real version.go: %q", string(content))
	}
	// A fork module name must not match.
	writeFile("go.mod", []byte("module github.com/u007/ocode-fork\n\ngo 1.26\n"))
	if isOcodeCheckoutAtVersion(root, version.Version) {
		t.Fatal("fork module name accepted")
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
