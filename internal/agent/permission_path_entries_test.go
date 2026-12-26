package agent

import (
	"strings"
	"testing"
)

const (
	pathTestWorkDir = "/srv/project"
	pathTestHome    = "/home/james"
)

// pathEntryRoots are the extra writable roots the PATH rule must treat as project scope.
var pathEntryRoots = []string{"/opt/extra"}

func pathEntryRefusal(command string) string {
	return pathEntryReason(command, pathTestWorkDir, pathTestHome, pathEntryRoots)
}

// Entries that point into temp, the project, an extra writable root, or cannot be
// pinned to one fixed directory must refuse, whichever form sets PATH.
func TestPathEntryRefusesUnsafeEntries(t *testing.T) {
	for _, entry := range []string{
		"/tmp/x:$PATH",
		"$PWD/bin:$PATH",
		"./bin:$PATH",
		":$PATH",
		"$PATH:",
		"/srv/project/bin:$PATH",
		"/opt/extra/bin:$PATH",
		"$(pwd)/bin:$PATH",
		"`pwd`/bin:$PATH",
		"$FOO/bin:$PATH",
		"~other/bin:$PATH",
		"/usr/local/bin:$PATH:",
	} {
		cmd := "PATH=" + entry + " node x.js"
		if reason := pathEntryRefusal(cmd); !strings.Contains(reason, "PATH") {
			t.Errorf("%q: reason=%q, want refused", cmd, reason)
		}
	}
}

// The same unsafe entries refuse when the PATH is set by export, declare, env, a
// standalone assignment, or after a cd (which moves $PWD).
func TestPathEntryRefusesEveryFormAndAfterCd(t *testing.T) {
	for _, cmd := range []string{
		"export PATH=/tmp/x:$PATH; node x.js",
		"declare PATH=/tmp/x:$PATH; node x.js",
		"typeset -x PATH=/tmp/x:$PATH; node x.js",
		"env PATH=/tmp/x:$PATH node x.js",
		"PATH=/tmp/x:$PATH; node x.js",
		"cd /srv/project && PATH=$PWD/bin:$PATH node x.js",
		"cd sub && PATH=$PWD/bin:$PATH node x.js",
		"cd sub && PATH=bin:$PATH node x.js",
	} {
		if reason := pathEntryRefusal(cmd); reason == "" {
			t.Errorf("%q: allowed, want refused", cmd)
		}
	}
}

// Fixed absolute directories, $HOME, ~ and a bare $PATH stay allowed.
func TestPathEntryAllowsFixedEntries(t *testing.T) {
	for _, cmd := range []string{
		"PATH=/home/james/.local/node/bin:$PATH node x.js",
		"PATH=$HOME/go/bin:$PATH node x.js",
		"PATH=~/go/bin:$PATH node x.js",
		"PATH=/usr/local/bin:$PATH node x.js",
		"PATH=$PATH node x.js",
		"export PATH=/usr/local/bin:$PATH; node x.js",
		"cd sub && PATH=/usr/local/bin:$PATH node x.js",
		"PATH=$HOME/.local/node/bin:$PATH; node x.js",
	} {
		if reason := pathEntryRefusal(cmd); reason != "" {
			t.Errorf("%q: refused %q, want allowed", cmd, reason)
		}
	}
}

// A PATH the shell cannot read (an unclosed quote) refuses rather than passing.
func TestPathEntryUnparsedRefuses(t *testing.T) {
	if reason := pathEntryRefusal("PATH=\"/usr/local/bin:$PATH node x.js"); reason == "" {
		t.Errorf("unclosed quote with PATH: allowed, want refused")
	}
}

// The guard is wired into verifyAutoGrant through the agent: an unsafe PATH entry
// in a real bash grant must not auto-grant.
func TestPathEntryVetoWiredIntoAutoGrant(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "x.js", "console.log(1)\n")
	ok, reason := walkGrant(t, a, "PATH="+root+"/bin:$PATH node x.js")
	if ok || !strings.Contains(reason, "PATH") {
		t.Errorf("project-root PATH entry: ok=%v reason=%q, want refused", ok, reason)
	}
}

// A commit whose heredoc sits inside $(…) does not tokenize, but it sets no PATH and
// must not refuse on PATH grounds.
func TestPathEntryUnparsedWithoutPATHIsAllowed(t *testing.T) {
	cmd := "git commit -m \"$(cat <<'EOF'\nfix the parser\nEOF\n)\""
	if reason := pathEntryRefusal(cmd); reason != "" {
		t.Errorf("commit heredoc refused on PATH grounds: %q", reason)
	}
}

// Only exact $NAME and ${NAME} expand. A parameter operation such as ${HOME%/x}
// cannot be resolved, so the entry refuses.
func TestPathEntryParameterOperationRefuses(t *testing.T) {
	for _, entry := range []string{"${HOME%/x}/bin:$PATH", "${HOME/a/b}/bin:$PATH", "${HOME:-/tmp}/bin:$PATH"} {
		cmd := "PATH=" + entry + " node x.js"
		if reason := pathEntryRefusal(cmd); reason == "" {
			t.Errorf("%q: allowed, want refused", cmd)
		}
	}
	if reason := pathEntryRefusal("PATH=${HOME}/bin:$PATH node x.js"); reason != "" {
		t.Errorf("exact ${HOME} refused: %q", reason)
	}
}

// A command that sets HOME anywhere makes $HOME and ~ unresolvable, whichever form
// sets it.
func TestPathEntryHomeSetInCommandRefuses(t *testing.T) {
	for _, cmd := range []string{
		"HOME=/tmp/h; PATH=$HOME/bin:$PATH node x.js",
		"HOME=/tmp/h PATH=$HOME/bin:$PATH node x.js",
		"PATH=~/bin:$PATH HOME=/x node x.js",
		"export HOME=/x; PATH=$HOME/bin:$PATH node x.js",
		"read HOME; PATH=$HOME/bin:$PATH node x.js",
	} {
		if reason := pathEntryRefusal(cmd); reason == "" {
			t.Errorf("%q: allowed, want refused", cmd)
		}
	}
}

// NAME+=value is an assignment, and PATH written in any form other than a plain
// PATH= or PATH+= refuses. Read-only mentions of PATH stay allowed.
func TestPathEntryAppendAndOpaqueWritesRefuse(t *testing.T) {
	for _, cmd := range []string{
		"PATH+=/tmp/x node x.js",
		"export PATH+=/tmp/x; node x.js",
		"PATH+=/tmp/x; node x.js",
		"for PATH in /tmp/a; do :; done",
		"read PATH; node x.js",
		"read -r PATH < /tmp/x; node x.js",
		"printf -v PATH '%s' /tmp/x; node x.js",
		"PATH[0]=/tmp/x node x.js",
		"PATH=(/tmp/x /usr/bin) node x.js",
		"unset PATH; node x.js",
		"local PATH=/tmp/x; node x.js",
		"mapfile PATH < /tmp/x; node x.js",
		"source ./activate; node x.js",
		"eval 'PATH=/tmp/x:$PATH'; node x.js",
	} {
		if reason := pathEntryRefusal(cmd); reason == "" {
			t.Errorf("%q: allowed, want refused", cmd)
		}
	}
	for _, cmd := range []string{
		"PATH+=/usr/local/bin node x.js",
		"grep -r PATH src | head -5",
		"echo PATH",
	} {
		if reason := pathEntryRefusal(cmd); reason != "" {
			t.Errorf("%q: refused %q, want allowed", cmd, reason)
		}
	}
}
