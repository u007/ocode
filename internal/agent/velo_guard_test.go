package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/config"
)

// TestDecide_VeloConfigWriteAsks: a write-capable tool must not write the
// per-user velo setting without an ask. velo.json enables a watcher and picks
// the binary it runs, so writing it is self-escalation. The guard sits above the
// YOLO and path-tool auto-allows, so it holds in every mode. apply_patch names
// its file inside patchText, which the guard must still catch.
func TestDecide_VeloConfigWriteAsks(t *testing.T) {
	setHomeTree(t, t.TempDir())
	cfgPath, err := config.VeloConfigPath()
	if err != nil {
		t.Fatalf("VeloConfigPath: %v", err)
	}

	writeArgs, err := json.Marshal(map[string]string{"path": cfgPath})
	if err != nil {
		t.Fatal(err)
	}
	patchArgs, err := json.Marshal(map[string]string{
		"patchText": "*** Begin Patch\n*** Update File: " + cfgPath + "\n@@\n-{}\n+{\"projects\":{}}\n*** End Patch",
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, mode := range []PermissionMode{PermissionModeNormal, PermissionModeYOLO, PermissionModeSandbox} {
		pm := NewPermissionManager()
		pm.SetWorkDir(t.TempDir())
		pm.SetMode(mode)

		if dec := pm.Decide("write", writeArgs); dec.Level != PermissionAsk {
			t.Errorf("mode=%s write velo.json = %s, want Ask", mode, dec.Level)
		}
		if dec := pm.Decide("apply_patch", patchArgs); dec.Level != PermissionAsk {
			t.Errorf("mode=%s apply_patch velo.json = %s, want Ask", mode, dec.Level)
		}
		if dec := pm.Decide("format", writeArgs); dec.Level != PermissionAsk {
			t.Errorf("mode=%s format velo.json = %s, want Ask", mode, dec.Level)
		}
	}
}

// TestDecide_NormalProjectWriteAllows: the guard is scoped to velo.json — an
// ordinary in-project write still auto-allows.
func TestDecide_NormalProjectWriteAllows(t *testing.T) {
	setHomeTree(t, t.TempDir())
	work := t.TempDir()
	args, err := json.Marshal(map[string]string{"path": filepath.Join(work, "notes.txt")})
	if err != nil {
		t.Fatal(err)
	}
	pm := NewPermissionManager()
	pm.SetWorkDir(work)
	if dec := pm.Decide("write", args); dec.Level != PermissionAllow {
		t.Fatalf("normal project write = %s, want Allow", dec.Level)
	}
}

// TestDecide_VeloAutoAllowRespectsBanPrefix: the read-only velo auto-allow must
// not override an explicit user ban on the resolved binary. /bin/sh stands in
// for a trusted, non-writable velo so the auto-allow branch is really reached.
func TestDecide_VeloAutoAllowRespectsBanPrefix(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("/bin/sh is POSIX-only")
	}
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	resolved, err := filepath.EvalSymlinks("/bin/sh")
	if err != nil {
		t.Fatalf("EvalSymlinks(/bin/sh): %v", err)
	}
	if err := config.SetVeloProject(root, config.VeloProject{Enabled: true, Binary: "/bin/sh"}); err != nil {
		t.Fatalf("SetVeloProject: %v", err)
	}
	args, err := json.Marshal(map[string]string{"command": resolved + " status"})
	if err != nil {
		t.Fatal(err)
	}

	// Control: without a ban the read-only invocation auto-allows.
	allowed := NewPermissionManager()
	allowed.SetWorkDir(root)
	if dec := allowed.Decide("bash", args); dec.Level != PermissionAllow {
		t.Fatalf("control auto-allow = %s, want Allow", dec.Level)
	}

	// With an explicit ban on the resolved path + verb, the ban wins.
	banned := NewPermissionManager()
	banned.SetWorkDir(root)
	banned.SetBashPrefixRule(resolved+" status", PermissionDeny)
	if dec := banned.Decide("bash", args); dec.Level != PermissionDeny {
		t.Fatalf("banned velo invocation = %s, want Deny", dec.Level)
	}
}

// veloGuardToolArgs builds the minimal arguments the guard needs for tool to
// name p: the guard reads the same path shapes the tools do (path/file_path,
// multi_file_edit edits[].path), so no tool parser is duplicated.
func veloGuardToolArgs(t *testing.T, tool, p string) json.RawMessage {
	t.Helper()
	var v any
	switch tool {
	case "multiedit":
		v = map[string]any{"file_path": p}
	case "multi_file_edit":
		v = map[string]any{"edits": []map[string]string{{"path": p}}}
	case "apply_patch":
		v = map[string]string{"patchText": "*** Begin Patch\n*** Update File: " + p + "\n@@\n-{}\n+{}\n*** End Patch"}
	default:
		v = map[string]string{"path": p}
	}
	args, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal %s args: %v", tool, err)
	}
	return args
}

// TestDecide_VeloConfigWriteNormalizedPathForms pins the guard against the path
// spellings the file tools normalize but a literal comparison would miss: a
// leading ~ and a trailing :L/:L-M line reference. Every write-capable tool must
// Ask for the clean absolute path and both normalized forms, above YOLO.
func TestDecide_VeloConfigWriteNormalizedPathForms(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	cfgPath, err := config.VeloConfigPath()
	if err != nil {
		t.Fatalf("VeloConfigPath: %v", err)
	}
	rel, err := filepath.Rel(home, cfgPath)
	if err != nil || strings.HasPrefix(rel, "..") {
		t.Fatalf("cfg path %q is not under home %q: rel=%q err=%v", cfgPath, home, rel, err)
	}
	tilde := "~/" + rel

	paths := map[string]string{
		"absolute": cfgPath,
		"tilde":    tilde,
		"line":     cfgPath + ":5",
		"range":    cfgPath + ":5-9",
	}
	tools := []string{"write", "edit", "multiedit", "multi_file_edit", "replace_lines", "delete", "apply_patch", "format"}

	for _, tool := range tools {
		for form, p := range paths {
			args := veloGuardToolArgs(t, tool, p)
			for _, mode := range []PermissionMode{PermissionModeNormal, PermissionModeYOLO, PermissionModeSandbox} {
				pm := NewPermissionManager()
				pm.SetWorkDir(t.TempDir())
				pm.SetMode(mode)
				if dec := pm.Decide(tool, args); dec.Level != PermissionAsk {
					t.Errorf("%s %s path in mode %s = %s, want Ask", tool, form, mode, dec.Level)
				}
			}
		}
	}
}

// TestDecide_VeloAutoAllowRespectsToolDeny: the read-only velo auto-allow must
// not override permissions.tools.bash = "deny". /bin/sh stands in for a
// trusted, non-writable velo so the auto-allow branch is really reached.
func TestDecide_VeloAutoAllowRespectsToolDeny(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("/bin/sh is POSIX-only")
	}
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	resolved, err := filepath.EvalSymlinks("/bin/sh")
	if err != nil {
		t.Fatalf("EvalSymlinks(/bin/sh): %v", err)
	}
	if err := config.SetVeloProject(root, config.VeloProject{Enabled: true, Binary: "/bin/sh"}); err != nil {
		t.Fatalf("SetVeloProject: %v", err)
	}
	args, err := json.Marshal(map[string]string{"command": resolved + " status"})
	if err != nil {
		t.Fatal(err)
	}

	denied := NewPermissionManager()
	denied.SetWorkDir(root)
	denied.SetRule("bash", PermissionDeny)
	if dec := denied.Decide("bash", args); dec.Level != PermissionDeny {
		t.Fatalf("velo read-only with bash tool deny = %s, want Deny", dec.Level)
	}
}

// TestDecide_VeloConfigSymlinkWriteAsks pins the resolveForScopeCheck half of
// the velo.json write guard: a write named by a symlink must be resolved to its
// target before comparison, or an in-project symlink would auto-allow a write
// to the real per-user setting.
func TestDecide_VeloConfigSymlinkWriteAsks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation needs privileges on Windows")
	}
	setHomeTree(t, t.TempDir())
	cfgPath, err := config.VeloConfigPath()
	if err != nil {
		t.Fatalf("VeloConfigPath: %v", err)
	}
	// EvalSymlinks only resolves an existing target, so the setting must exist.
	if err := os.WriteFile(cfgPath, []byte("{}"), 0o600); err != nil {
		t.Fatalf("write %s: %v", cfgPath, err)
	}

	work := t.TempDir()
	link := filepath.Join(work, "linked.json")
	if err := os.Symlink(cfgPath, link); err != nil {
		t.Fatalf("symlink %s -> %s: %v", link, cfgPath, err)
	}

	args := veloGuardToolArgs(t, "write", link)
	pm := NewPermissionManager()
	pm.SetWorkDir(work)
	if dec := pm.Decide("write", args); dec.Level != PermissionAsk {
		t.Fatalf("write velo.json via symlink = %s, want Ask", dec.Level)
	}
}
