package agent

import (
	"os"
	"path/filepath"
	"testing"
)

// venvProject builds a project with a virtualenv at .venv, a subdirectory and a script.
func venvProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeWalkFixture(t, root, ".venv/bin/activate", "# activate\n")
	writeWalkFixture(t, root, ".venv/pyvenv.cfg", "home = /usr/bin\n")
	writeWalkFixture(t, root, "sub/keep.txt", "k\n")
	writeWalkFixture(t, root, "x.py", "print(1)\n")
	return root
}

// guardReasons runs the env guard and the PATH guard on one command, as verifyAutoGrant does.
func guardReasons(command, root string, roots []string) string {
	if r := envRefusal(command, root, roots); r != "" {
		return r
	}
	return pathEntryReason(command, root, "/home/james", roots)
}

// A virtualenv activate script inside the project is exempt, with or without a
// leading cd to a literal directory; the statements after it are judged as before.
func TestVenvActivateSourceAllowed(t *testing.T) {
	root := venvProject(t)
	for _, cmd := range []string{
		"source .venv/bin/activate && python3 x.py",
		". .venv/bin/activate && python3 x.py",
		"cd sub && source ../.venv/bin/activate && python3 x.py",
		"source .venv/bin/activate && pytest",
	} {
		if reason := guardReasons(cmd, root, nil); reason != "" {
			t.Errorf("%q: refused %q, want allowed", cmd, reason)
		}
	}
}

// A virtualenv under an extra allowed root is exempt too.
func TestVenvActivateExtraRootAllowed(t *testing.T) {
	root := venvProject(t)
	extra := t.TempDir()
	writeWalkFixture(t, extra, "venv/bin/activate", "# activate\n")
	writeWalkFixture(t, extra, "venv/pyvenv.cfg", "home = /usr/bin\n")
	cmd := "source " + filepath.Join(extra, "venv/bin/activate") + " && python3 x.py"
	if reason := guardReasons(cmd, root, []string{extra}); reason != "" {
		t.Errorf("%q under an extra root: refused %q, want allowed", cmd, reason)
	}
	if reason := guardReasons(cmd, root, nil); reason == "" {
		t.Errorf("%q with no extra root: allowed, want refused", cmd)
	}
}

// Everything that is not the exact exempt form keeps refusing.
func TestVenvActivateSourceRefusals(t *testing.T) {
	root := venvProject(t)
	writeWalkFixture(t, root, "fake/bin/activate", "# activate\n") // no pyvenv.cfg
	writeWalkFixture(t, root, "env.sh", "export A=1\n")
	outside := t.TempDir()
	writeWalkFixture(t, outside, "venv/bin/activate", "# activate\n")
	writeWalkFixture(t, outside, "venv/pyvenv.cfg", "home = /usr/bin\n")
	if err := os.Symlink(filepath.Join(outside, "venv"), filepath.Join(root, "linkvenv")); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{
		"source fake/bin/activate && python3 x.py",                             // no pyvenv.cfg
		"source .venv/bin/activate extra && python3 x.py",                      // extra argument
		"source .venv/bin/activate --prompt x && python3 x.py",                 // option argument
		"source $VENV/bin/activate && python3 x.py",                            // expansion
		`source "$HOME/.venv/bin/activate" && python3 x.py`,                    // quoted expansion
		"source " + outside + "/venv/bin/activate && python3 x.py",             // outside roots
		"source linkvenv/bin/activate && python3 x.py",                         // symlink out
		"cd $X && source .venv/bin/activate && python3 x.py",                   // unknown cwd
		"cd sub && cd . && source ../.venv/bin/activate && python3 x.py",       // two cds
		"source .venv/bin/activate >/dev/null && python3 x.py",                 // redirect
		"source ./env.sh && python3 x.py",                                      // another sourced file
		"eval 'x' && source .venv/bin/activate && python3 x.py",                // eval beside it
		"source .venv/bin/activate && PATH=/tmp/x:$PATH python3 x.py",          // explicit PATH beside it
		"PATH=/tmp/x:$PATH; source .venv/bin/activate",                         // explicit PATH before it
		"source .venv/bin/activate && NODE_OPTIONS=--require=./e.js node x.py", // statement after it
	} {
		if reason := guardReasons(cmd, root, nil); reason == "" {
			t.Errorf("%q: allowed, want refused", cmd)
		}
	}
}
