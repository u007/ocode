package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/u007/ocode/internal/tool"
)

// rmTempGlobProject returns a project directory outside every temp root. It
// lives under the real home directory, as rm_guard_paths_test.go does: on
// Linux t.TempDir() is under /tmp, which would make the allow cases refuse
// through the "project inside the folder" rule instead of the one under test.
func rmTempGlobProject(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	parent, err := os.MkdirTemp(home, ".ocode-rm-tmpglob-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(parent) })
	root := filepath.Join(parent, "proj")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestDangerousRmTempGlobAllowed(t *testing.T) {
	pm := NewPermissionManager()
	pm.SetWorkDir(rmTempGlobProject(t))
	cmds := []string{
		"rm -f /tmp/lintfix*.py /tmp/netsmoke_main.go",
		// The literal half on its own: literal behaviour must be unchanged.
		"rm -f /tmp/netsmoke_main.go",
		"rm -rf /tmp/build-*",
	}
	if runtime.GOOS == "darwin" {
		// /tmp is a symlink to /private/tmp on macOS; both spellings must work.
		// The other two are darwin-only: on Linux TestMain's XDG folders sit
		// under /tmp as allowed roots, so the protected-root rule refuses them.
		cmds = append(cmds, "rm -f /private/tmp/lintfix*.py", "rm -f /tmp/*", "rm -f /tmp/lintfix[0-9].py")
	}
	for _, cmd := range cmds {
		if r := dangerousRmReason(pm, splitShellFields(cmd)); r != "" {
			t.Errorf("dangerousRmReason(%q) = %q, want none", cmd, r)
		}
	}
}

func TestDangerousRmTempGlobStillRefused(t *testing.T) {
	pm := NewPermissionManager()
	pm.SetWorkDir(rmTempGlobProject(t))
	cmds := []string{
		"rm -rf /tmp/*/../../etc/x",      // glob in the folder part, and ".."
		"rm -rf /tmp/*/x",                // glob in the folder part
		"rm -rf /tmp/x*/",                // trailing slash: the glob is the folder
		"rm -f /tmp/{a,../../etc}",       // brace expansion
		"rm -f /tmp/../etc/*",            // ".." in the folder part
		"rm -rf /tmp/.*",                 // hidden entries
		"rm -f $TMPDIR/*",                // variable
		"rm -f build/*",                  // relative: not provably temp
		"rm -f /etc/*",                   // not a temp folder
		"rm -rf ~/x*",                    // home shorthand
		"rm -f /tmp/.GIT/*",              // repository metadata, any case
		"rm -f /tmp/[.]*",                // a bracket class matches leading dots
		"rm -f /tmp/@(..)/x*",            // extglob ".." in the folder part
		"rm -f /tmp/(../../etc)/*",       // parentheses: zsh/extglob patterns
		"rm -f /tmp/*(e:x:)",             // zsh glob qualifier
		"rm -rf /tmp/x*/*",               // glob in the folder part
		"rm -rf /tmp/a/b/c*/d",           // glob in a folder component
		"rm -rf /tmp/x`id`*",             // backtick substitution
		"rm -rf /tmp/x~*",                // tilde
		"rm -f /var/folders/x/T/../../*", // ".." escapes the folder
		`rm -f /tmp/".."/etc/*`,          // quoted "..": the shell still sees ".."
		`rm -f /tmp/'..'/etc/*`,
		`rm -f /tmp/\.\./etc/*`, // escaped ".."
		`rm -f "/tmp/../etc/"*`,
	}
	// Through Decide, not splitShellFields: production parses the line with
	// parseShellCommandLine, so quoting tricks must be refused on that path.
	pm.SetMode(PermissionModeYOLO)
	for _, cmd := range cmds {
		args, err := json.Marshal(map[string]string{"command": cmd})
		if err != nil {
			t.Fatal(err)
		}
		dec := pm.Decide("bash", args)
		if dec.Level != PermissionAsk || dec.Request == nil || dec.Request.Prefix != "rm" {
			t.Errorf("Decide(%q) = %s (request %+v), want ask with prefix rm", cmd, dec.Level, dec.Request)
		}
	}
}

// A glob in a temp folder that holds the project (or is the project) could
// match the project itself, so it must be refused even though the folder is
// temp. /tmp is spelled both ways: the project is canonicalized, so a folder
// given as /tmp must still be recognised as containing it on macOS.
func TestDangerousRmTempGlobFolderContainsProject(t *testing.T) {
	tmp, err := os.MkdirTemp("/tmp", "ocode-rm-glob-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	root := filepath.Join(tmp, "proj")
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A symlink in the temp folder that points into the project's .git: the
	// literal folder has no ".git", only the resolved one does.
	if err := os.Symlink(filepath.Join(root, ".git"), filepath.Join(tmp, "link")); err != nil {
		t.Fatal(err)
	}
	// A symlink in the temp folder that leaves temp altogether.
	if err := os.Symlink(filepath.Dir(rmTempGlobProject(t)), filepath.Join(tmp, "out")); err != nil {
		t.Fatal(err)
	}
	pm := NewPermissionManager()
	pm.SetWorkDir(root)
	cmds := []string{
		"rm -rf " + tmp + "/out/*",
		"rm -rf " + tmp + "/*",
		"rm -rf " + root + "/*",
		"rm -rf /tmp/*",
		"rm -f " + tmp + "/link/*",
	}
	for _, cmd := range cmds {
		if r := dangerousRmReason(pm, splitShellFields(cmd)); r == "" {
			t.Errorf("dangerousRmReason(%q) = \"\", want a reason", cmd)
		}
	}
}

// The bash tool's Decide: the temp glob used to Ask with prefix "rm". YOLO is
// used for the allow check because the dangerous-rm Ask is then the only
// thing that stands between the command and an automatic allow.
func TestBashDecideTempGlobRmNoLongerAsksRm(t *testing.T) {
	cmd := func(c string) json.RawMessage {
		b, err := json.Marshal(map[string]string{"command": c})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	project := rmTempGlobProject(t)

	normal := NewPermissionManager()
	normal.SetWorkDir(project)
	if dec := normal.Decide("bash", cmd("rm -f /tmp/lintfix*.py")); dec.Request != nil && dec.Request.Prefix == "rm" {
		t.Errorf("normal mode: rm -f /tmp/lintfix*.py asked with prefix rm (level %s)", dec.Level)
	}

	yolo := NewPermissionManager()
	yolo.SetWorkDir(project)
	yolo.SetMode(PermissionModeYOLO)
	if dec := yolo.Decide("bash", cmd("rm -f /tmp/lintfix*.py")); dec.Level != PermissionAllow {
		t.Errorf("yolo: rm -f /tmp/lintfix*.py = %s, want allow", dec.Level)
	}
	// Negative control: a refused glob still asks through the rm guard.
	dec := yolo.Decide("bash", cmd("rm -rf /tmp/*/x"))
	if dec.Level != PermissionAsk || dec.Request == nil || dec.Request.Prefix != "rm" {
		t.Errorf("yolo: rm -rf /tmp/*/x = %s (request %+v), want ask with prefix rm", dec.Level, dec.Request)
	}
}

// decideYOLO runs cmd through Decide in YOLO mode, where the rm guard's Ask is
// the only thing that can stop an automatic allow.
func decideYOLO(t *testing.T, pm *PermissionManager, cmd string) PermissionDecision {
	t.Helper()
	b, err := json.Marshal(map[string]string{"command": cmd})
	if err != nil {
		t.Fatal(err)
	}
	return pm.Decide("bash", b)
}

func askRmPrefix(dec PermissionDecision) bool {
	return dec.Level == PermissionAsk && dec.Request != nil && dec.Request.Prefix == "rm"
}

// A glob below a temp root may match a symlink this same line creates, so only
// lines made of plain non-linking commands may use it. A glob directly in a
// temp root is allowed on any line.
func TestBashDecideTempGlobRmLineRules(t *testing.T) {
	pm := NewPermissionManager()
	pm.SetWorkDir(rmTempGlobProject(t))
	pm.SetMode(PermissionModeYOLO)
	for _, cmd := range []string{
		"ln -s /etc /tmp/l-x && rm -rf /tmp/l-x/*",
		"rm -rf /tmp/sub/*; ln -s /etc /tmp/sub",
		"X=1 echo; rm -f /tmp/sub/*",
		"go test ./... ; rm -f /tmp/sub/*",
		"echo $(ln -s /etc /tmp/sub) ; rm -f /tmp/sub/*",
	} {
		if dec := decideYOLO(t, pm, cmd); !askRmPrefix(dec) {
			t.Errorf("yolo: %q = %s (request %+v), want ask with prefix rm", cmd, dec.Level, dec.Request)
		}
	}
	for _, cmd := range []string{
		"rm -rf /tmp/sub/*",
		"echo cleaning; rm -f /tmp/sub/x*",
		"go test ./... ; rm -f /tmp/lintfix*.py",
	} {
		if dec := decideYOLO(t, pm, cmd); dec.Level != PermissionAllow {
			t.Errorf("yolo: %q = %s (request %+v), want allow", cmd, dec.Level, dec.Request)
		}
	}
}

// An allowed root below a temp root must not be wiped by a glob that matches it.
// The root is added the way the server's paths config does, and restored after.
func TestBashDecideTempGlobRmSharedRoot(t *testing.T) {
	prior := tool.PersistentExtraAllowedRoots()
	t.Cleanup(func() { tool.SetPersistentExtraAllowedPaths(prior) })
	tool.SetPersistentExtraAllowedPaths(append(append([]string(nil), prior...), "/tmp/shared-x"))

	pm := NewPermissionManager()
	pm.SetWorkDir(rmTempGlobProject(t))
	pm.SetMode(PermissionModeYOLO)
	for _, cmd := range []string{"rm -rf /tmp/sha*", "rm -rf /tmp/*"} {
		if dec := decideYOLO(t, pm, cmd); !askRmPrefix(dec) {
			t.Errorf("yolo with /tmp/shared-x allowed: %q = %s (request %+v), want ask with prefix rm", cmd, dec.Level, dec.Request)
		}
	}
	if dec := decideYOLO(t, pm, "rm -f /tmp/lintfix*.py"); dec.Level != PermissionAllow {
		t.Errorf("yolo with /tmp/shared-x allowed: rm -f /tmp/lintfix*.py = %s (request %+v), want allow", dec.Level, dec.Request)
	}
}
