package agent

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestPlainSegmentsSplitsAPlainSequence(t *testing.T) {
	segs, ok := plainSegments(`ls /tmp && python x.py; ls -la "my dir"`)
	if !ok {
		t.Fatal("plain sequence was not split")
	}
	want := []string{"ls /tmp", "python x.py", `ls -la 'my dir'`}
	if strings.Join(segs, "|") != strings.Join(want, "|") {
		t.Fatalf("segments = %q, want %q", segs, want)
	}
}

// Each of these must be omitted, never split: the split would not show the judge
// what the shell runs.
func TestPlainSegmentsOmitsWhatItCannotReproduce(t *testing.T) {
	for _, cmd := range []string{
		"ls | wc -l",
		"ls > out.txt",
		"cat < in.txt && ls",
		"ls $(pwd)",
		"ls `pwd`",
		"(ls && pwd)",
		"ls || pwd",
		"ls &",
		"cd sub && ls",
		"export A=1 && ls",
		"FOO=1 ls && pwd",
		"if true; then ls; fi",
		"for f in a; do ls; done",
		"case x in a) ls;; esac",
		"ls *.go && pwd",
		"ls ~/x && pwd",
		"ls $X && pwd",
		"ls && ",
		"ls 'unterminated",
		"ls 2>x.log",
		"ls &>out.txt",
		"ls 2>&1 > out.txt",
		"ls x2>/dev/null",
		"ls {a,b}",
		"ls \"$HOME\"",
		"python3 -c \"print($X)\"",
		"ls 2>/dev/null &",
		"ls \\*.go",
		"ls a\\ b",
	} {
		if segs, ok := plainSegments(cmd); ok {
			t.Errorf("plainSegments(%q) = %q, want omitted", cmd, segs)
		}
	}
}

// Device-path redirects and fd duplications keep the redirect in the rebuilt
// text, so Decide and the judge see it. Quoted python source passes: braces,
// brackets and globs inside quotes are literal to the shell.
func TestPlainSegmentsKeepsDeviceRedirectsAndQuotedSource(t *testing.T) {
	cases := []struct{ cmd, want string }{
		{"ls 2>/dev/null", "ls 2>/dev/null"},
		{"ls >/dev/null 2>&1", "ls >/dev/null 2>&1"},
		{"ls 2>&1 foo", "ls foo 2>&1"},
		{`python3 -c "d = {'a': [1]}; print(d['a'] * 2)"`, `python3 -c 'd = {'\''a'\'': [1]}; print(d['\''a'\''] * 2)'`},
	}
	for _, c := range cases {
		segs, ok := plainSegments(c.cmd)
		if !ok || len(segs) != 1 {
			t.Errorf("plainSegments(%q) = %q, %v; want one segment", c.cmd, segs, ok)
			continue
		}
		if segs[0] != c.want {
			t.Errorf("plainSegments(%q) = %q, want %q", c.cmd, segs[0], c.want)
		}
	}
}

// The judge state for the real shape must carry both keys: the statements the
// rules allow, and the later-statement python as the interpreter.
func TestJudgeStateForPlainSequenceWithDeviceRedirect(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "notes.txt", "hello\n")
	writeWalkFixture(t, root, "sub/keep.txt", "k\n")
	cmd := `cat notes.txt; echo ---; python3 -I -c "print(1)"; echo ---; "/Applications/Chromium.app/Contents/MacOS/Chromium" --version 2>/dev/null; ls sub/`
	state := a.buildTypesafePermissionState("bash", cmdArgs(t, cmd), nil)
	rule, ok := state["rule_allowed_segments"].(map[string]any)
	if !ok {
		t.Fatalf("rule_allowed_segments missing: %v", state["rule_allowed_segments"])
	}
	segs, _ := rule["segments"].([]string)
	if !segsHave(segs, "cat notes.txt") {
		t.Fatalf("segments = %v, want cat notes.txt listed", segs)
	}
	if _, ok := state["interpreter"].(map[string]any); !ok {
		t.Fatalf("interpreter block missing for the later python3 statement: %v", state["interpreter"])
	}
}

// Building the judge's state must write no permission rule. The control proves
// the same command does persist one through a real decision, so the check has
// teeth.
func TestJudgeStateBuildWritesNoPermissionRules(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "notes.txt", "hello\n")
	cmd := "cat notes.txt && ls"
	args := cmdArgs(t, cmd)

	before := bashRulesCopy(a)
	a.buildTypesafePermissionState("bash", args, nil)
	if after := bashRulesCopy(a); !reflect.DeepEqual(before, after) {
		t.Fatalf("building judge state changed bash rules: %v -> %v", before, after)
	}

	control, controlRoot := newConsultAgent(t)
	writeWalkFixture(t, controlRoot, "notes.txt", "hello\n")
	if dec := control.permissions.Decide("bash", args); dec.Level != PermissionAllow {
		t.Fatalf("control decision = %v, want allow", dec.Level)
	}
	if len(bashRulesCopy(control)) == 0 {
		t.Fatal("control: a real decision persisted no rule, so the no-write check proves nothing")
	}
}

// bashRulesCopy reads every bash prefix rule, including the in-root keys that
// BashPrefixRules hides, as a copy.
func bashRulesCopy(a *Agent) map[string]PermissionLevel {
	out := make(map[string]PermissionLevel)
	for k, v := range a.permissions.bashPrefixSnapshot() {
		out[k] = v
	}
	return out
}

func TestRuleAllowedSegmentsDecideMatchesPersistingDecision(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "notes.txt", "hello\n")
	args := json.RawMessage(`{"command":"cat notes.txt"}`)
	pure := a.permissions.decide("bash", args, false).Level
	persisting := a.permissions.Decide("bash", args).Level
	if pure != persisting {
		t.Fatalf("non-persisting decision = %v, persisting = %v", pure, persisting)
	}
}

func segsHave(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func TestRuleAllowedSegmentsListsOnlyAllowedSegments(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "x.txt", "hi\n")
	state := a.buildTypesafePermissionState("bash", json.RawMessage(`{"command":"ls && rm -f x.txt"}`), nil)
	rule, ok := state["rule_allowed_segments"].(map[string]any)
	if !ok {
		t.Fatalf("rule_allowed_segments missing: %v", state["rule_allowed_segments"])
	}
	segs, _ := rule["segments"].([]string)
	if len(segs) != 1 || segs[0] != "ls" {
		t.Fatalf("segments = %v, want only [ls]; rm must not be listed", segs)
	}
	if !strings.Contains(rule["note"].(string), "already allow these segments") {
		t.Fatalf("note = %q", rule["note"])
	}
}

// The key is omitted when there is nothing to claim: one segment, no allowed
// segment, a line that cannot be split, or a folded leading cd (Decide would
// resolve the segments from the wrong directory).
func TestRuleAllowedSegmentsOmittedWhenNoClaimCanBeMade(t *testing.T) {
	a, _ := newConsultAgent(t)
	for _, cmd := range []string{
		"ls",
		"rm -f nothing.txt && rm -f other.txt",
		"ls | wc -l",
		"ls $(pwd) && pwd",
		"cd sub && ls && pwd",
	} {
		args, _ := json.Marshal(map[string]string{"command": cmd})
		state := a.buildTypesafePermissionState("bash", json.RawMessage(args), nil)
		if _, has := state["rule_allowed_segments"]; has {
			t.Errorf("%q: rule_allowed_segments present, want omitted: %v", cmd, state["rule_allowed_segments"])
		}
	}
}

func TestInterpreterFromLaterSegmentIsShipped(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "x.py", "print('hello')\n")
	state := a.buildTypesafePermissionState("bash", json.RawMessage(`{"command":"ls && python x.py"}`), nil)
	interp, ok := state["interpreter"].(map[string]any)
	if !ok {
		t.Fatalf("interpreter block missing for a later-segment python: %v", state["interpreter"])
	}
	src, _ := interp["source"].(map[string]any)
	if text, _ := src["text"].(string); !strings.Contains(text, "hello") {
		t.Fatalf("interpreter source text = %q, want the later segment's script", text)
	}
}

// Zero later interpreters, or two or more, leave the interpreter block absent,
// as before.
func TestInterpreterFromLaterSegmentNeedsExactlyOne(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "x.py", "print(1)\n")
	writeWalkFixture(t, root, "y.py", "print(2)\n")
	for _, cmd := range []string{
		"ls && cat x.py",
		"ls && python x.py && python y.py",
	} {
		args, _ := json.Marshal(map[string]string{"command": cmd})
		state := a.buildTypesafePermissionState("bash", json.RawMessage(args), nil)
		if _, has := state["interpreter"]; has {
			t.Errorf("%q: interpreter block present, want absent: %v", cmd, state["interpreter"])
		}
	}
}

// The first-statement interpreter still wins, even when a later one exists.
func TestFirstStatementInterpreterStillDecides(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "x.py", "print('first')\n")
	writeWalkFixture(t, root, "y.py", "print('second')\n")
	state := a.buildTypesafePermissionState("bash", json.RawMessage(`{"command":"python x.py && python y.py"}`), nil)
	interp, _ := state["interpreter"].(map[string]any)
	src, _ := interp["source"].(map[string]any)
	if text, _ := src["text"].(string); !strings.Contains(text, "first") {
		t.Fatalf("interpreter source = %q, want the first statement's script", text)
	}
}

// The verifyAutoGrant import guard applies to a later-segment interpreter: a
// stylesheet that node require()s is code the judge never sees, so the grant is
// refused.
func TestLaterSegmentInterpreterImportGuardRefuses(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "entry.js", "require('./style.css')\n")
	writeWalkFixture(t, root, "style.css", "a{}\n")
	ok, reason := walkGrant(t, a, "ls && node entry.js")
	if ok || !strings.Contains(reason, "style.css") {
		t.Fatalf("later-segment node import was granted: ok=%v reason=%q", ok, reason)
	}
}

// cmdArgs is the bash tool's argument object for one command line.
func cmdArgs(t *testing.T, cmd string) json.RawMessage {
	t.Helper()
	args, err := json.Marshal(map[string]string{"command": cmd})
	if err != nil {
		t.Fatal(err)
	}
	return args
}
