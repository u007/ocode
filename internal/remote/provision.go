package remote

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"

	"github.com/u007/ocode/internal/version"
)

// RemoteBinDir is the versioned-install root on the remote, relative to the
// remote user's home ("~" expands via the remote login shell — every
// command built here is a single string passed to Transport.Exec /
// ExecInteractive, never argv-split, so that holds).
const RemoteBinDir = "~/.ocode/bin"

// RemoteBinaryPath returns the full remote path to a specific version's
// binary.
func RemoteBinaryPath(ver string) string {
	return RemoteBinDir + "/" + ver + "/ocode"
}

// unameToGoEnv maps `uname -s`/`uname -m` output to GOOS/GOARCH.
func unameToGoEnv(sysOut, machOut string) (goos, goarch string, err error) {
	switch strings.ToLower(strings.TrimSpace(sysOut)) {
	case "linux":
		goos = "linux"
	case "darwin":
		goos = "darwin"
	default:
		return "", "", fmt.Errorf("unsupported remote platform %q", sysOut)
	}
	switch strings.TrimSpace(machOut) {
	case "x86_64", "amd64":
		goarch = "amd64"
	case "aarch64", "arm64":
		goarch = "arm64"
	default:
		return "", "", fmt.Errorf("unsupported remote architecture %q", machOut)
	}
	return goos, goarch, nil
}

// DetectPlatform runs `uname -sm` over t and maps the result to GOOS/GOARCH.
func DetectPlatform(t Transport) (goos, goarch string, err error) {
	res, execErr := t.Exec("uname -sm")
	if execErr != nil {
		return "", "", fmt.Errorf("platform detect: %w", execErr)
	}
	fields := strings.Fields(res.Stdout)
	if len(fields) != 2 {
		return "", "", fmt.Errorf("platform detect: unexpected `uname -sm` output %q", res.Stdout)
	}
	return unameToGoEnv(fields[0], fields[1])
}

// BinaryExists checks whether the versioned binary is already installed and
// executable on the remote.
func BinaryExists(t Transport, ver string) bool {
	res, err := t.Exec("test -x " + shellQuotePath(RemoteBinaryPath(ver)))
	return err == nil && res.ExitCode == 0
}

// LocalBuild is a locally-produced (or reused) binary ready to upload.
type LocalBuild struct {
	Path   string // local filesystem path
	Reused bool   // true for a borrowed executable/bundled artifact; callers must not delete it
}

// PrepareLocalBuild prefers a version-matched bundled CLI, then the running
// CLI (never the desktop GUI) on a matching platform, then a source build.
// moduleDir is the ocode repo root (containing go.mod); pass "" to use the
// build-time dev checkout (local developer builds only), then the working
// directory's ancestors, for an ocode checkout whose version matches this
// binary. The executable's location is never searched for a checkout.
func PrepareLocalBuild(goos, goarch, moduleDir string) (LocalBuild, error) {
	exe, _ := os.Executable()
	info, ok := debug.ReadBuildInfo()
	isCLI := ok && info.Path == "github.com/u007/ocode"
	return prepareLocalBuild(goos, goarch, moduleDir, exe, isCLI)
}

func prepareLocalBuild(goos, goarch, moduleDir, exe string, isCLI bool) (LocalBuild, error) {
	if _, _, err := unameToGoEnv(goos, goarch); err != nil {
		return LocalBuild{}, err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	if path, err := bundledRemoteArtifact(exe, "ocode", goos, goarch); err != nil {
		return LocalBuild{}, err
	} else if path != "" {
		return LocalBuild{Path: path, Reused: true}, nil
	}
	if isCLI && exe != "" && goos == runtime.GOOS && goarch == runtime.GOARCH {
		return LocalBuild{Path: exe, Reused: true}, nil
	}

	dir := moduleDir
	if dir == "" {
		found, err := localSourceCheckout()
		if err != nil {
			return LocalBuild{}, fmt.Errorf("no bundled CLI for %s/%s version %s and no ocode source checkout to cross-compile from: %v; rebuild the desktop app with make desktop-app and restart it, or install Go and run from the ocode repo", goos, goarch, version.Version, err)
		}
		dir = found
	}

	out, err := os.CreateTemp("", fmt.Sprintf("ocode-build-%s-%s-*", goos, goarch))
	if err != nil {
		return LocalBuild{}, fmt.Errorf("create build output temp file: %w", err)
	}
	outPath := out.Name()
	out.Close()
	os.Remove(outPath) // go build wants to create it itself

	cmd := exec.Command("go", "build", "-ldflags=-s -w", "-o", outPath, ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=0")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return LocalBuild{}, fmt.Errorf("cross-compile %s/%s: %w\n%s", goos, goarch, err, stderr.String())
	}
	return LocalBuild{Path: outPath, Reused: false}, nil
}

// localSourceCheckout picks the ocode checkout a source build cross-compiles
// from when the caller gave no module directory. The build-time dev checkout
// wins when it is version-matched; otherwise the working directory's ancestors
// are searched. The executable's location is never searched: a writable folder
// above an installed app could hold a planted source tree, and the build result
// is uploaded to remote hosts.
func localSourceCheckout() (string, error) {
	if devCheckout != "" && isOcodeCheckoutAtVersion(devCheckout, version.Version) {
		return devCheckout, nil
	}
	dir, errCwd := findModuleRoot()
	if dir != "" {
		return dir, nil
	}
	devNote := "no build-time dev checkout is recorded in this binary"
	if devCheckout != "" {
		devNote = fmt.Sprintf("the build-time dev checkout %s is not a version-matched ocode checkout", devCheckout)
	}
	return "", fmt.Errorf("%s; %v", devNote, errCwd)
}

// findModuleRoot walks up from the working directory looking for an ocode
// checkout: its go.mod must declare module github.com/u007/ocode and its
// internal/version/version.go must match version.Version. A checkout at any
// other version is skipped, never cross-compiled: the built binary would
// report the wrong --version and fail verification on the remote.
func findModuleRoot() (string, error) {
	start := "."
	if wd, err := os.Getwd(); err == nil {
		start = wd
	}
	dir := start
	for {
		if isOcodeCheckoutAtVersion(dir, version.Version) {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no version-matched ocode checkout (module github.com/u007/ocode, version %s) found above %s", version.Version, start)
		}
		dir = parent
	}
}

func isOcodeCheckoutAtVersion(dir, wantVersion string) bool {
	gomod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return false
	}
	// Match the whole module line exactly so "github.com/u007/ocode-fork"
	// (or any other name) is not mistaken for ocode.
	matched := false
	for _, line := range strings.Split(string(gomod), "\n") {
		if strings.TrimSpace(line) == "module github.com/u007/ocode" {
			matched = true
			break
		}
	}
	if !matched {
		return false
	}
	vf, err := os.ReadFile(filepath.Join(dir, "internal", "version", "version.go"))
	if err != nil {
		return false
	}
	// Accept `const Version = "x"` and const-block `Version = "x"` forms so a
	// reformat of version.go does not silently break source-build fallback.
	for _, line := range strings.Split(string(vf), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "const Version = ") || strings.HasPrefix(line, "Version = ") {
			return strings.Contains(line, `"`+wantVersion+`"`)
		}
	}
	return false
}

func remotePartialPath(ver, name string) string {
	return RemoteBinDir + "/" + ver + "/." + name + ".partial"
}

// UploadBinary uploads local (a LocalBuild.Path) to the version dir's
// ".partial" name, creating the remote dir if needed. It does not activate
// the binary — see ActivateAndVerify.
func UploadBinary(t Transport, ver, localPath string) error {
	return uploadArtifact(t, ver, "ocode", localPath)
}

func uploadArtifact(t Transport, ver, name, localPath string) error {
	remoteDir := RemoteBinDir + "/" + ver
	if _, err := t.Exec("mkdir -p " + shellQuotePath(remoteDir)); err != nil {
		return fmt.Errorf("prepare remote dir %s: %w", remoteDir, err)
	}

	f, err := os.Open(localPath)
	if err != nil {
		return fmt.Errorf("open local %s %s: %w", name, localPath, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("stat local %s %s: %w", name, localPath, err)
	}

	if err := t.Copy(f, info.Size(), remotePartialPath(ver, name)); err != nil {
		return fmt.Errorf("upload %s: %w", name, err)
	}
	return nil
}

// activateArtifact chmods the uploaded ".partial" file executable and
// atomically renames it to its final name in the version dir.
func activateArtifact(t Transport, ver, name string) error {
	partial := remotePartialPath(ver, name)
	final := RemoteBinDir + "/" + ver + "/" + name

	installCmd := fmt.Sprintf("chmod +x %s && mv %s %s", shellQuotePath(partial), shellQuotePath(partial), shellQuotePath(final))
	if res, err := t.Exec(installCmd); err != nil || res.ExitCode != 0 {
		if err == nil {
			err = fmt.Errorf("exit %d", res.ExitCode)
		}
		return fmt.Errorf("install %s: %w: %s", final, err, res.Stderr)
	}
	return nil
}

// ActivateAndVerify chmods the uploaded ".partial" binary executable,
// atomically renames it into place, and verifies it by running
// `ocode --version` remotely — a mismatch is treated as install failure,
// per the spec ("never silently launched").
func ActivateAndVerify(t Transport, ver string) error {
	return activateArtifactAndVerify(t, ver, "ocode", "--version")
}

// activateArtifactAndVerify chmods the uploaded ".partial" file executable,
// atomically renames it into place, and verifies it by running
// `<installed> <verifyArgs…>` remotely. An error, a nonzero exit or empty
// stdout is an install failure. ocode must also report the exact version it
// was installed as; a companion binary only has to run.
func activateArtifactAndVerify(t Transport, ver, name string, verifyArgs ...string) error {
	if err := activateArtifact(t, ver, name); err != nil {
		return err
	}
	final := RemoteBinDir + "/" + ver + "/" + name
	args := strings.Join(verifyArgs, " ")
	cmd := strings.TrimSpace(shellQuotePath(final) + " " + args)

	verify, err := t.Exec(cmd)
	if err != nil {
		return fmt.Errorf("verify %s %s: %w", final, args, err)
	}
	if verify.ExitCode != 0 {
		return fmt.Errorf("verify %s %s: exit %d: %s", final, args, verify.ExitCode, strings.TrimSpace(verify.Stderr))
	}
	got := strings.TrimSpace(verify.Stdout)
	if got == "" {
		return fmt.Errorf("verify %s %s: no version reported", final, args)
	}
	if name == "ocode" && got != ver {
		return fmt.Errorf("verify %s %s: remote reports %q, expected %q — install treated as failed", final, args, got, ver)
	}
	return nil
}

// InstallBinary uploads and activates local in one call — the combination
// EnsureBinary uses when progress isn't rendered stage-by-stage (e.g. from
// tests or programmatic callers).
func InstallBinary(t Transport, ver, localPath string) error {
	if err := UploadBinary(t, ver, localPath); err != nil {
		return err
	}
	return ActivateAndVerify(t, ver)
}

// prepareLocalBuildFn is the build-resolution seam used by EnsureBinary.
// Production always points it at PrepareLocalBuild; tests override it so the
// provisioning flow can be exercised without a bundled CLI or a cross-compile.
var prepareLocalBuildFn = PrepareLocalBuild

// EnsureBinary is the full stage-3 flow: check for an existing install,
// otherwise reuse-or-cross-compile and install one. Returns whether a fresh
// install happened (false when the remote already had it).
func EnsureBinary(t Transport, moduleDir string) (installed bool, err error) {
	ver := version.Version
	if BinaryExists(t, ver) {
		return false, nil
	}
	goos, goarch, err := DetectPlatform(t)
	if err != nil {
		return false, err
	}
	build, err := prepareLocalBuildFn(goos, goarch, moduleDir)
	if err != nil {
		return false, err
	}
	if !build.Reused {
		defer os.Remove(build.Path)
	}
	if err := InstallBinary(t, ver, build.Path); err != nil {
		return false, err
	}
	return true, nil
}

// GCVersions keeps only the two newest version directories under
// RemoteBinDir on the remote, deleting the rest. "Newest" is lexicographic
// (ocode versions are dotted-numeric and sort correctly as strings for any
// same-width numbering; ties/odd version strings are broken by keeping
// whichever `ls` returns last, which is acceptable since GC is best-effort
// cleanup, never correctness-critical).
func GCVersions(t Transport) error {
	res, err := t.Exec("ls -1 " + shellQuotePath(RemoteBinDir) + " 2>/dev/null || true")
	if err != nil {
		return nil // best-effort; a listing failure is not a connect failure
	}
	var dirs []string
	for _, line := range strings.Split(res.Stdout, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			dirs = append(dirs, line)
		}
	}
	if len(dirs) <= 2 {
		return nil
	}
	sort.Strings(dirs)
	stale := dirs[:len(dirs)-2]
	for _, d := range stale {
		// Defensive: never rm a name that isn't a plain path segment (a
		// version string legitimately contains dots, e.g. "0.9.3" — only
		// reject "/" (path traversal into another dir) and "." / ".."
		// (the dir itself or its parent)).
		if d == "" || d == "." || d == ".." || strings.Contains(d, "/") {
			continue
		}
		_, _ = t.Exec("rm -rf " + shellQuotePath(RemoteBinDir+"/"+d))
	}
	return nil
}
