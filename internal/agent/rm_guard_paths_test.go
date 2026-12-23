package agent

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPathUnder(t *testing.T) {
	sep := string(filepath.Separator)
	if !pathUnder(sep+"a"+sep+"b", sep) {
		t.Error("/a/b should be under /")
	}
	if pathUnder(sep, sep) {
		t.Error("/ is not strictly under /")
	}
	if pathUnder(sep+"ab", sep+"a") {
		t.Error("/ab is not under /a")
	}
}

func TestDangerousRmReasonSymlinkGlobAndAncestorGit(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	parent, err := os.MkdirTemp(home, ".ocode-rm-low-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(parent) })
	// Project lives under a dir literally named ".git": that must not poison
	// every delete inside it.
	root := filepath.Join(parent, ".git", "proj")
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, filepath.Join(root, "sub", "toroot")); err != nil {
		t.Fatal(err)
	}
	pm := NewPermissionManager()
	pm.SetWorkDir(root)

	if r := dangerousRmReason(pm, splitShellFields("rm -rf sub")); r != "" {
		t.Errorf("rm -rf sub under a .git ancestor = %q, want none", r)
	}
	for _, cmd := range []string{
		"rm -rf sub/toroot",
		"rm -rf .GIT",
		"rm -rf sub/*",
		"rm -rf $DIR",
	} {
		if dangerousRmReason(pm, splitShellFields(cmd)) == "" {
			t.Errorf("dangerousRmReason(%q) = \"\", want a reason", cmd)
		}
	}
}

// `tmp=$(mktemp -d) … rm -rf "$tmp"` removes a directory the same line created,
// so it is scope-checkable. Anything that leaves the variable's value unknown
// must still be refused.
func TestDangerousRmReasonMktempVariable(t *testing.T) {
	root := t.TempDir()
	pm := NewPermissionManager()
	pm.SetWorkDir(root)
	cases := []struct {
		name    string
		cmd     string
		refused bool
	}{
		{"mktemp var", `tmp=$(mktemp -d) && echo hi > "$tmp/c.json"; rm -rf "$tmp"`, false},
		{"braced", `tmp=$(mktemp -d) && rm -rf "${tmp}"`, false},
		{"backticks", "tmp=`mktemp -d` && rm -rf \"$tmp\"", false},
		{"subpath (empty if mktemp failed)", `tmp=$(mktemp -d) && rm -rf "$tmp/sub/a.json"`, true},
		{"dotdot suffix", `tmp=$(mktemp -d) && rm -rf "$tmp/../x"`, true},
		{"reassigned", `tmp=$(mktemp -d) && tmp=/ && rm -rf "$tmp"`, true},
		{"read rebinds", `tmp=$(mktemp -d) && read tmp </dev/stdin; rm -rf "$tmp"`, true},
		{"printf -v rebinds", `tmp=$(mktemp -d) && printf -v tmp /home/x; rm -rf "$tmp"`, true},
		{"unset", `tmp=$(mktemp -d) && unset tmp; rm -rf "$tmp"`, true},
		{"for rebinds", `tmp=$(mktemp -d) && for tmp in /home; do rm -rf "$tmp"; done`, true},
		{"export reassigned", `tmp=$(mktemp -d) && export tmp=/ && rm -rf "$tmp"`, true},
		{"assigned after rm", `rm -rf "$tmp"; tmp=$(mktemp -d)`, true},
		{"not mktemp", `tmp=$HOME && rm -rf "$tmp"`, true},
		{"mktemp -p elsewhere", `tmp=$(mktemp -d -p /) && rm -rf "$tmp"`, true},
		{"other var", `tmp=$(mktemp -d) && rm -rf "$other"`, true},
		{"var glued to glob", `tmp=$(mktemp -d) && rm -rf "$tmp"/*`, true},
		{"var prefix of longer name", `tmp=$(mktemp -d) && rm -rf "$tmpx"`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parsed, err := parseShellCommandLine(tc.cmd)
			if err != nil {
				t.Fatal(err)
			}
			refused := false
			for i := range parsed {
				if dangerousRmReasonIn(pm, parsed, i) != "" {
					refused = true
				}
			}
			if refused != tc.refused {
				t.Fatalf("refused=%v want %v for %q", refused, tc.refused, tc.cmd)
			}
		})
	}
}

// rmLineRefused reports whether any fragment of cmd is a dangerous rm.
func rmLineRefused(t *testing.T, pm *PermissionManager, cmd string) bool {
	t.Helper()
	parsed, err := parseShellCommandLine(cmd)
	if err != nil {
		t.Fatal(err)
	}
	for i := range parsed {
		if dangerousRmReasonIn(pm, parsed, i) != "" {
			return true
		}
	}
	return false
}

// Binding rules for the rm guard: a name the line binds to a fresh `mktemp -d`
// is scope-checkable, and a name the line may rebind, or the shell may have
// inherited, is never trusted. A `$NAME` the line binds to a literal is not
// trusted either. The project root is t.TempDir().
func TestDangerousRmReasonBindingRules(t *testing.T) {
	pm := NewPermissionManager()
	pm.SetWorkDir(t.TempDir())
	cases := []struct {
		name    string
		cmd     string
		refused bool
	}{
		// Skipped assignments leave the inherited value in place.
		{"skipped mktemp over inherited HOME", `false && HOME=$(mktemp -d); rm -rf $HOME`, true},
		{"skipped literal over inherited HOME", `false && HOME=foo; rm -rf $HOME`, true},
		{"special name path", `path=foo; rm -rf $path`, true},
		// Literal values are not trusted: the name is unbound, so its $ is refused.
		{"literal outside scope", `f=/etc/x; rm -f $f`, true},
		{"literal repo metadata", `f=.git; rm -rf $f`, true},
		{"literal project dir", `f=.; rm -rf $f`, true},
		{"bound literal not trusted", `f=name; rm -f $f`, true},
		{"literal reassigned", `t=$(mktemp -d); t=b; rm -f $t`, true},
		{"literal += after", `t=$(mktemp -d); t+=/..; rm -rf $t`, true},
		{"mktemp += after", `t=$(mktemp -d); t+=/../..; rm -rf $t`, true},
		{"source rebinds", `t=$(mktemp -d); source x.sh; rm -f $t`, true},
		{"dot rebinds", `t=$(mktemp -d); . x.sh; rm -f $t`, true},
		{"eval rebinds", `t=$(mktemp -d); eval "t=/"; rm -f $t`, true},
		{"IFS on line", `IFS=/; t=$(mktemp -d); rm -rf $t`, true},
		{"literal with subpath", `t=$(mktemp -d); rm -f $t/sub`, true},
		{"glob literal", `f='*'; rm -f $f`, true},
		{"space literal", `f="a b"; rm -f $f`, true},
		{"dash literal", `f=-x; rm -f $f`, true},
		{"uppercase literal", `F=name; rm -f $F`, true},
		{"literal used before bound", `rm -f $f; f=name`, true},
		// Subscript writes and rebinding through a prefix or a nameref.
		{"literal subscript write", `t=$(mktemp -d); t[0]=/etc; rm -rf $t`, true},
		{"mktemp subscript write", `t=$(mktemp -d); t[0]=/; rm -rf $t`, true},
		{"builtin read rebinds", `t=$(mktemp -d); builtin read t; rm -rf $t`, true},
		{"command read rebinds", `t=$(mktemp -d); command read t; rm -rf $t`, true},
		{"braced read rebinds", `t=$(mktemp -d); { read t; }; rm -rf $t`, true},
		{"braced dot rebinds", `t=$(mktemp -d); { . x.sh; }; rm -rf $t`, true},
		{"read quoted subscript rebinds", `t=$(mktemp -d); read 't[0]'; rm -rf $t`, true},
		{"printf attached -v rebinds", `t=$(mktemp -d); printf -vt /etc; rm -rf $t`, true},
		{"print -v rebinds", `t=$(mktemp -d); print -v t /etc; rm -rf $t`, true},
		{"trap rebinds", `t=$(mktemp -d); trap ':; t=/etc' DEBUG; rm -rf $t`, true},
		{"alias rebinds", `t=$(mktemp -d); alias x=y; rm -rf $t`, true},
		{"assignment ended by paren", `t=$(mktemp -d)(x); rm -rf $t`, true},
		// Builtin arguments outside the plain shape are untrusted.
		{"read flag group rebinds", `t=$(mktemp -d); read -at < x; rm -rf $t`, true},
		{"read -r flag group rebinds", `t=$(mktemp -d); read -rat < x; rm -rf $t`, true},
		{"read through a variable name", `t=$(mktemp -d); y=t; read $y < x; rm -rf $t`, true},
		{"printf -v through a variable", `t=$(mktemp -d); y=t; printf -v "$y" /etc; rm -rf $t`, true},
		{"read prompt word rebinds", `t=$(mktemp -d); read "t?prompt" < x; rm -rf $t`, true},
		{"print -rvt rebinds", `t=$(mktemp -d); print -rvt /etc; rm -rf $t`, true},
		{"printf command substitution rebinds", "t=$(mktemp -d); printf `echo -v` t /etc; rm -rf $t", true},
		{"printf brace expansion yields -v", `t=$(mktemp -d); printf {-v,} t /etc; rm -rf $t`, true},
		{"printf brace expansion yields -v and t", `t=$(mktemp -d); printf {-v,t} /etc; rm -rf $t`, true},
		// An expansion that assigns (${NAME:=…}) can rebind even in a skipped fragment.
		{"expansion assign skipped", `t=$(mktemp -d); : ${t:=/etc}; rm -rf $t`, true},
		{"expansion assign skipped mktemp", `false && t=$(mktemp -d); : ${t:=/etc}; rm -rf $t`, true},
		{"expansion assign double colon", `t=$(mktemp -d); : ${t::=/etc}; rm -rf $t`, true},
		{"expansion assign in word", `false && t=$(mktemp -d); x=${t:=/etc}; rm -rf $t`, true},
		{"expansion assign in redirect", `false && t=$(mktemp -d); echo hi > ${t:=/etc}; rm -rf $t`, true},
		{"expansion assign in for list", `false && t=$(mktemp -d); for x in ${t:=/etc}; do :; done; rm -rf $t`, true},
		{"declare nameref line", `t=$(mktemp -d); declare -n r=t; rm -rf $t`, true},
		// Shapes the builtins accept without rebinding anything.
		{"set option flags", `set -euo pipefail; t=$(mktemp -d); rm -rf $t`, false},
		{"read -r in a loop", `t=$(mktemp -d); while read -r line; do echo "$line"; done < x; rm -rf $t`, false},
		{"printf format ignores its arguments", `t=$(mktemp -d); printf '%s\n' "$t"; rm -rf "$t"`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if refused := rmLineRefused(t, pm, tc.cmd); refused != tc.refused {
				t.Fatalf("refused=%v want %v for %q", refused, tc.refused, tc.cmd)
			}
		})
	}
}

// An inherited name is trusted only as the line's opening `mktemp -d` binding,
// which always runs and so overwrites the inherited value. Any other shape
// (skipped, grouped, piped, unseparated or nested in a substitution) leaves the
// inherited value in place, so the guard must refuse it.
func TestDangerousRmReasonInheritedBindingName(t *testing.T) {
	t.Setenv("inheritedtmp", "/")
	pm := NewPermissionManager()
	pm.SetWorkDir(t.TempDir())
	cases := []struct {
		cmd     string
		refused bool
	}{
		{`inheritedtmp=$(mktemp -d); rm -rf $inheritedtmp`, false},
		{`inheritedtmp=$(mktemp -d) && rm -rf $inheritedtmp`, false},
		{`false && inheritedtmp=$(mktemp -d); rm -rf $inheritedtmp`, true},
		{`(inheritedtmp=$(mktemp -d)); rm -rf $inheritedtmp`, true},
		{`inheritedtmp=$(mktemp -d) | cat; rm -rf $inheritedtmp`, true},
		{`inheritedtmp=$(mktemp -d) rm -rf $inheritedtmp`, true},
		{`: $(inheritedtmp=$(mktemp -d); true); rm -rf $inheritedtmp`, true},
	}
	for _, tc := range cases {
		if refused := rmLineRefused(t, pm, tc.cmd); refused != tc.refused {
			t.Errorf("refused=%v want %v for %q", refused, tc.refused, tc.cmd)
		}
	}
}
