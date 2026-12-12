package velowatch

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/u007/ocode/internal/config"
)

// veloAllowProject writes a project with an enabled velo entry pointing at an
// executable stub and returns the root and the resolved binary path.
func veloAllowProject(t *testing.T) (root, binary string) {
	t.Helper()
	setHomeTree(t, t.TempDir())
	root = t.TempDir()
	stub := writeShellStub(t, "exit 0\n")
	if err := config.SetVeloProject(root, config.VeloProject{Enabled: true, Binary: stub}); err != nil {
		t.Fatalf("SetVeloProject: %v", err)
	}
	return root, evalSymlinks(t, stub)
}

func neverWritable(string) bool { return false }

// TestReadOnlyAllowed is the decision table for the velo read-only auto-allow:
// a single read verb on the resolved binary with every path inside the project
// is allowed; a mutating verb, a redirecting flag, a compound line, an escaping
// path or a writable binary is refused.
func TestReadOnlyAllowed(t *testing.T) {
	root, bin := veloAllowProject(t)

	allowed := []string{
		bin + " status",
		bin + " log --oneline --limit 5",
		bin + " show snap1 src/a.go",
		bin + " cat snap1:src/a.go",
		bin + " diff --name-status",
		bin + " verify --file go.mod",
	}
	for _, cmd := range allowed {
		if !ReadOnlyAllowed(root, cmd, neverWritable) {
			t.Errorf("ReadOnlyAllowed(%q) = false, want true", cmd)
		}
	}

	denied := []string{
		bin + " restore",
		bin + " watch",
		bin + " log --root /",
		bin + " log --dest /tmp/x",
		bin + " log --config /tmp/x",
		bin + " log --key /tmp/x",
		bin + " log --rclone remote",
		bin + " status && rm -rf /",
		bin + " status | tee out",
		bin + " status > out",
		bin + " status; rm -rf /",
		bin + " show snap1 ../../../etc/passwd",
		bin + " cat snap1:../../etc/passwd",
		bin + " show snap1 $EVIL",
		bin + " show snap1 ~/secret",
		// The shell would rewrite these into an out-of-root path; the literal
		// token looks inside the root, so they must be refused before expansion.
		bin + " show snap:\\.\\./secret",
		bin + " cat snap:{..,x}/secret",
		bin + " verify --file /etc/passwd",
		bin + " log --unknown",
		// A value-taking flag must not swallow the next flag as its value:
		// --file would otherwise consume --dest=... (which reads as a path that
		// lexically stays inside the root) and the mutating flag is never parsed.
		bin + " verify --file --dest=../../x",
		bin + " log --limit --oneline",
		bin + " log --since --root /",
		"velo status",
		"/bin/sh status",
	}
	for _, cmd := range denied {
		if ReadOnlyAllowed(root, cmd, neverWritable) {
			t.Errorf("ReadOnlyAllowed(%q) = true, want false", cmd)
		}
	}
}

// TestReadOnlyAllowed_SensitivePathsAsk: a read of secret material through a
// snapshot (.env, nested .env, ssh keys, credential files) must not skip the
// permission ask, in any positional or --file position. Ordinary paths in the
// same command shape still auto-allow, so the rule is narrow.
func TestReadOnlyAllowed_SensitivePathsAsk(t *testing.T) {
	root, bin := veloAllowProject(t)

	sensitive := []string{
		bin + " cat snap1:.env",
		bin + " cat snap1:.env.local",
		bin + " cat snap1:.env.production",
		bin + " cat snap1:config/.env",
		bin + " cat snap1:config/.env.staging",
		bin + " cat snap1:CONFIG/.ENV",
		bin + " show snap1 .env",
		bin + " show snap1 config/.env",
		bin + " cat snap1:.ssh/id_ed25519",
		bin + " cat snap1:.ssh/id_rsa",
		bin + " cat snap1:keys/server.pem",
		bin + " cat snap1:secrets.json",
		bin + " cat snap1:.npmrc",
		bin + " diff snap1 .env",
		bin + " verify --file .env",
		bin + " verify --file config/.env",
		bin + " verify --file=.env.local",
		bin + " verify --file .ssh/id_ed25519",
	}
	for _, cmd := range sensitive {
		if ReadOnlyAllowed(root, cmd, neverWritable) {
			t.Errorf("ReadOnlyAllowed(%q) = true, want false: a sensitive path must ask", cmd)
		}
	}

	ordinary := []string{
		bin + " cat snap1:src/main.go",
		bin + " cat snap1:config/app.yaml",
		bin + " show snap1 src/env.go",
		bin + " show snap1 config/environment.yaml",
		bin + " verify --file go.mod",
		bin + " verify --file src/config.go",
	}
	for _, cmd := range ordinary {
		if !ReadOnlyAllowed(root, cmd, neverWritable) {
			t.Errorf("ReadOnlyAllowed(%q) = false, want true: an ordinary path must still auto-allow", cmd)
		}
	}
}

// TestReadOnlyAllowed_BinaryUnderWritableRoot: the trust boundary is the real
// binary path. A predicate that reports it writable (project/temp/sandbox) must
// refuse even a syntactically read-only command.
func TestReadOnlyAllowed_BinaryUnderWritableRoot(t *testing.T) {
	root, bin := veloAllowProject(t)
	alwaysWritable := func(string) bool { return true }
	if ReadOnlyAllowed(root, bin+" status", alwaysWritable) {
		t.Fatal("a writable velo binary must never auto-allow")
	}
}

// TestReadOnlyAllowed_SymlinkOverrideResolvesInsideWritableRoot: the entry names
// a symlink whose real target is writable; resolution yields the writable path,
// so the command is refused.
func TestReadOnlyAllowed_SymlinkOverrideResolvesInsideWritableRoot(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	real := writeShellStub(t, "exit 0\n")
	link := filepath.Join(t.TempDir(), "velo-link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if err := config.SetVeloProject(root, config.VeloProject{Enabled: true, Binary: link}); err != nil {
		t.Fatalf("SetVeloProject: %v", err)
	}
	realResolved := evalSymlinks(t, real)
	isWritable := func(p string) bool { return p == realResolved }
	if ReadOnlyAllowed(root, link+" status", isWritable) {
		t.Fatal("a symlink override whose real path is writable must be refused")
	}
}

// TestReadOnlyAllowed_SymlinkPathArgumentEscapesRoot: a positional that is a
// symlink pointing outside the project is refused.
func TestReadOnlyAllowed_SymlinkPathArgumentEscapesRoot(t *testing.T) {
	root, bin := veloAllowProject(t)
	outside := t.TempDir()
	link := filepath.Join(root, "evil")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if ReadOnlyAllowed(root, bin+" show snap1 evil", neverWritable) {
		t.Fatal("a path argument symlinked outside the root must be refused")
	}
}

// TestReadOnlyAllowed_DisabledProject: a disabled entry (the zero value) never
// auto-allows.
func TestReadOnlyAllowed_DisabledProject(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	stub := writeShellStub(t, "exit 0\n")
	if ReadOnlyAllowed(root, stub+" status", neverWritable) {
		t.Fatal("a disabled project must not auto-allow")
	}
}

// TestReadOnlyAllowed_DoesNotExecuteBinary: the read-only decision must resolve
// the path without running the binary. A stub whose `version` writes a marker
// proves no execution happens during the decision.
func TestReadOnlyAllowed_DoesNotExecuteBinary(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	marker := filepath.Join(t.TempDir(), "executed")
	stub := writeShellStub(t, "if [ \"$1\" = \"version\" ]; then touch "+marker+"; fi\nexit 0\n")
	if err := config.SetVeloProject(root, config.VeloProject{Enabled: true, Binary: stub}); err != nil {
		t.Fatalf("SetVeloProject: %v", err)
	}

	if !ReadOnlyAllowed(root, evalSymlinks(t, stub)+" status", neverWritable) {
		t.Fatal("ReadOnlyAllowed refused a valid read-only invocation")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("ReadOnlyAllowed executed the binary during the permission decision")
	}
}
