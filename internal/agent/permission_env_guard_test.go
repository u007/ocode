package agent

import (
	"strings"
	"testing"
)

// The environment of an interpreter run can load local code without any import
// statement, so these lines must refuse the grant even though the judge cannot see
// that code. Each is a bypass of the earlier export-only check.
func TestEnvLoadingCommandsRefuseGrant(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "x.js", "console.log(1)\n")
	writeWalkFixture(t, root, "x.py", "print(1)\n")
	writeWalkFixture(t, root, "x.ts", "console.log(1)\n")
	for _, cmd := range []string{
		"export PATH=/x NODE_OPTIONS=--require=./e.js; node x.js",
		"export A=1; /usr/bin/python3 x.py",
		"export -x A=1; python3 x.py",
		`export "NODE_OPTIONS=--require=./e.js"; node x.js`,
		`export 'A=1'; bun x.ts`,
		"declare -x NODE_OPTIONS=--require=./e.js; node x.js",
		"(export A=1); node x.js",
		"env NODE_OPTIONS=--require=./e.js node x.js",
		"export PATH=/x; export NODE_OPTIONS=--require=./e.js; node x.js",
		"NODE_OPTIONS=--require=./e.js node x.js",
		"PYTHONPATH=./lib python3 x.py",
		"DYLD_INSERT_LIBRARIES=./e.dylib python3 x.py",
	} {
		ok, reason := walkGrant(t, a, cmd)
		// An existing preload gate may refuse first (a DYLD path in a temp dir); either
		// refusal is correct, a grant is not.
		if ok || !(strings.Contains(reason, "environment variable") || strings.Contains(reason, "env var")) {
			t.Errorf("%q: ok=%v reason=%q, want refused for the environment", cmd, ok, reason)
		}
	}
}

// Lines that set no code-loading environment, or only set a variable in an
// argument, must not refuse on environment grounds.
func TestBenignEnvironmentDoesNotRefuseOnEnvGrounds(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "x.js", "console.log(1)\n")
	writeWalkFixture(t, root, "x.py", "print(1)\n")
	for _, cmd := range []string{
		"export PATH=/x; node x.js",
		"CI=1 node x.js",
		"touch a; python3 -c \"x=1\"",
		"export PATH=/x; python3 -c \"print(1)\"",
		"PNPM=/x/pnpm; cd web && $PNPM outdated; python3 x.py",
	} {
		_, reason := walkGrant(t, a, cmd)
		if strings.Contains(reason, "environment variable") {
			t.Errorf("%q refused on environment grounds: %q", cmd, reason)
		}
	}
}

// A heredoc body is source for the interpreter, not shell words: python lines such
// as `x=1` must not read as environment assignments.
func TestHeredocBodyIsNotEnvironment(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "sub/keep.txt", "k\n")
	// touch is not read-only, so the interpreter is not classified; the body must
	// still not be read as shell words.
	for _, cmd := range []string{
		"cd sub && python3 - <<'EOF'\nx=1\ny=2\nprint(x)\nEOF",
		"touch a; python3 - <<'EOF'\nx=1\ny=2\nprint(x)\nEOF",
		// The body's own words must not read as a command: env at line start and a
		// quoted runner name are Python source, not shell.
		"touch a; python3 - <<'EOF'\nenv = {}\nprint('node')\nEOF",
	} {
		_, reason := walkGrant(t, a, cmd)
		if strings.Contains(reason, "environment variable") {
			t.Errorf("%q: heredoc body refused on environment grounds: %q", cmd, reason)
		}
	}
}

// Only a lone export PATH=value is peeled. More words, or another name, stays in the
// command the classifier sees, so the interpreter is not classified behind it.
func TestExportPeelIsPATHOnlyAndOneWord(t *testing.T) {
	for _, cmd := range []string{
		"export PATH=/x NODE_OPTIONS=--require=./e.js; node x.js",
		"export PATH=/x -x; node x.js",
		"export NODE_OPTIONS=--require=./e.js; node x.js",
	} {
		if got := interpreterClassifyCommand(cmd); got != cmd {
			t.Errorf("interpreterClassifyCommand(%q) = %q, want unchanged", cmd, got)
		}
	}
	if got := interpreterClassifyCommand("export PATH=/x; node x.js"); got != "node x.js" {
		t.Errorf("PATH peel = %q, want %q", got, "node x.js")
	}
}

// Under the strict rule, a line that names an interpreter may set only harmless
// environment names. Every other setting refuses, wherever it sits outside a heredoc.
func TestEnvScanRefusesUnlistedSettings(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "x.js", "console.log(1)\n")
	writeWalkFixture(t, root, "x.py", "print(1)\n")
	writeWalkFixture(t, root, "x.ts", "console.log(1)\n")
	writeWalkFixture(t, root, "env.sh", "export A=1\n")
	for _, cmd := range []string{
		"export PATH=/x NODE_OPTIONS=y; node x.js",
		"export A=1; /usr/bin/python3 x.py",
		"{ export X=1; }; node x.js",
		"set -a; python3 x.py",
		"/usr/bin/env BUN_X=1 bun x.ts",
		"DENO_DIR=z deno run x.ts",
		"source ./env.sh; node x.js",
		"PATH=/x node x.js",
	} {
		ok, reason := walkGrant(t, a, cmd)
		// The existing PATH gate or the PATH rule may refuse first; either refusal is correct.
		if ok || !(strings.Contains(reason, "environment") || strings.Contains(reason, "env var") || strings.Contains(reason, "can set PATH")) {
			t.Errorf("%q: ok=%v reason=%q, want refused for the environment", cmd, ok, reason)
		}
	}
}

// Harmless names, standalone shell variables and export PATH= (peeled) do not refuse.
func TestEnvScanAllowsHarmlessSettings(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "x.js", "console.log(1)\n")
	writeWalkFixture(t, root, "x.py", "print(1)\n")
	for _, cmd := range []string{
		"CI=1 NO_COLOR=1 TZ=UTC python3 x.py",
		"export CI=1; node x.js",
		"export PATH=/x; node x.js",
		"PNPM=/x/pnpm; cd web && $PNPM outdated; python3 x.py",
		"set '' ; node x.js",
		"set \"\" ; python3 x.py",
	} {
		_, reason := walkGrant(t, a, cmd)
		if strings.Contains(reason, "environment") {
			t.Errorf("%q refused on environment grounds: %q", cmd, reason)
		}
	}
}

// A bare name given to export, declare, typeset or readonly is an environment
// setting too: judge it by the same allowlist as NAME=value.
func TestEnvScanBareExportNameIsChecked(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "x.js", "console.log(1)\n")
	for _, cmd := range []string{
		"NODE_OPTIONS=x; export NODE_OPTIONS; node x.js",
		"declare -x NODE_OPTIONS; node x.js",
	} {
		ok, reason := walkGrant(t, a, cmd)
		if ok || !(strings.Contains(reason, "environment") || strings.Contains(reason, "env var")) {
			t.Errorf("%q: ok=%v reason=%q, want refused for the environment", cmd, ok, reason)
		}
	}
	_, reason := walkGrant(t, a, "export CI; node x.js")
	if strings.Contains(reason, "environment") {
		t.Errorf("export CI refused on environment grounds: %q", reason)
	}
}

// env options other than the operand-free -, -i, --ignore-environment, -0 and --null
// take an operand or change the run in ways the scan cannot follow: refuse them.
func TestEnvScanRefusesOperandEnvOptions(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "x.js", "console.log(1)\n")
	for _, cmd := range []string{
		"env -u FOO node x.js",
		"env -C /tmp node x.js",
		"env -S 'CI=1 NODE_OPTIONS=x' node x.js",
		"env -P /usr/bin node x.js",
		"env --unset=FOO node x.js",
	} {
		ok, reason := walkGrant(t, a, cmd)
		if ok || !(strings.Contains(reason, "environment") || strings.Contains(reason, "env var")) {
			t.Errorf("%q: ok=%v reason=%q, want refused", cmd, ok, reason)
		}
	}
	for _, cmd := range []string{"env -i CI=1 node x.js", "env -0 node x.js"} {
		_, reason := walkGrant(t, a, cmd)
		if strings.Contains(reason, "environment") {
			t.Errorf("%q refused on environment grounds: %q", cmd, reason)
		}
	}
}

// command and builtin keep the next word in command position, so export after them
// is still an environment setting.
func TestEnvScanCommandPrefixKeepsCommandPosition(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "x.js", "console.log(1)\n")
	writeWalkFixture(t, root, "x.py", "print(1)\n")
	for _, cmd := range []string{
		"command export NODE_OPTIONS=x; node x.js",
		"command -v export NODE_OPTIONS=x; node x.js",
		"builtin export X=1; python3 x.py",
	} {
		ok, reason := walkGrant(t, a, cmd)
		if ok || !(strings.Contains(reason, "environment") || strings.Contains(reason, "env var")) {
			t.Errorf("%q: ok=%v reason=%q, want refused", cmd, ok, reason)
		}
	}
	_, reason := walkGrant(t, a, "command export CI=1; node x.js")
	if strings.Contains(reason, "environment") {
		t.Errorf("command export CI refused on environment grounds: %q", reason)
	}
}
