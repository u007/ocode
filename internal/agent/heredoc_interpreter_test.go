package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

// pythonHeredocCommand is the shape that tripped verifyAutoGrant: a pipeline
// and an && before a quoted python heredoc whose body holds shell-looking
// Python (an env-style `old=` assignment, an apostrophe and a backtick).
func pythonHeredocCommand() string {
	return joinHeredocLines(
		[]string{`grep -rn "export const x" d | head -2 && python3 - <<'EOF'`},
		[]string{
			"old='''/** The address. */'''",
			"new = 'it''s'",
			"print(`ok`)",
		},
		[]string{"EOF", `grep -n "y" f | head`},
	)
}

// TestVerifyAutoGrant_PythonHeredocBodyIsNotShell pins the false veto: the
// Python body is code for python3, so its `old=` line must not be read as an
// env-var path assignment. The full verifyAutoGrant must approve the command.
func TestVerifyAutoGrant_PythonHeredocBodyIsNotShell(t *testing.T) {
	a := newTestAgent(nil, nil, nil, nil)
	a.Permissions().SetWorkDir(t.TempDir())

	command := pythonHeredocCommand()
	if reason := a.Permissions().envPathVetoReason(command); reason != "" {
		t.Fatalf("envPathVetoReason vetoed a python heredoc body: %s", reason)
	}
	args, _ := json.Marshal(map[string]string{"command": command})
	req := &PermissionRequest{ToolName: "bash", Command: `grep -rn "export const x" d`, JudgeEligible: true}
	if ok, reason := a.verifyAutoGrant("bash", args, req); !ok {
		t.Fatalf("verifyAutoGrant refused the python heredoc command: %s", reason)
	}
}

// TestVerifyAutoGrant_InterpreterHeredocStillVetoesEnvPaths keeps every
// out-of-scope env-var path that must still veto, each in a place the shell
// really reads it: the operator line, a line after the terminator, a bash
// heredoc body, and an unquoted python heredoc body (which the shell expands
// and does not strip).
func TestVerifyAutoGrant_InterpreterHeredocStillVetoesEnvPaths(t *testing.T) {
	cases := []struct {
		name    string
		command string
	}{
		{
			name: "operator line before python3",
			command: joinHeredocLines(
				[]string{`grep -rn "x" d | head -2 && PYTHONPATH=/opt/x python3 - <<'EOF'`},
				[]string{"print(1)"},
				[]string{"EOF", `grep -n "y" f | head`},
			),
		},
		{
			name: "line after the python terminator",
			command: joinHeredocLines(
				[]string{`grep -rn "x" d | head -2 && python3 - <<'EOF'`},
				[]string{"print(1)"},
				[]string{"EOF", "PYTHONPATH=/opt/x python3 y"},
			),
		},
		{
			name: "inside a bash heredoc",
			command: joinHeredocLines(
				[]string{"bash <<'EOF'"},
				[]string{"PYTHONPATH=/opt/x python3 y"},
				[]string{"EOF"},
			),
		},
		{
			name: "unquoted python heredoc body",
			command: joinHeredocLines(
				[]string{"python3 - <<EOF"},
				[]string{"PYTHONPATH=/opt/x python3 y"},
				[]string{"EOF"},
			),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := newTestAgent(nil, nil, nil, nil)
			a.Permissions().SetWorkDir(t.TempDir())
			if reason := a.Permissions().envPathVetoReason(tc.command); reason == "" {
				t.Fatalf("envPathVetoReason did not veto PYTHONPATH=/opt/x in %q", tc.command)
			}
			args, _ := json.Marshal(map[string]string{"command": tc.command})
			req := &PermissionRequest{ToolName: "bash", Command: "grep -rn x d", JudgeEligible: true}
			if ok, _ := a.verifyAutoGrant("bash", args, req); ok {
				t.Fatalf("verifyAutoGrant approved an out-of-scope env path in %q", tc.command)
			}
		})
	}
}

// TestStripInterpreterHeredocBodies_Scope pins which bodies the env-path
// stripper removes. A quoted python body goes when nothing after the operator
// pipes or chains; every other body stays: a shell body, an unquoted delimiter,
// a body with a pipe or a new command after the operator, a body behind a
// continuation, and an unterminated one.
func TestStripInterpreterHeredocBodies_Scope(t *testing.T) {
	const marker = "PYTHONPATH=/opt/x"
	kept := []struct {
		name    string
		command string
	}{
		{"bash body", joinHeredocLines([]string{"bash <<'EOF'"}, []string{marker + " bash"}, []string{"EOF"})},
		{"sh body", joinHeredocLines([]string{"sh <<'EOF'"}, []string{marker + " sh"}, []string{"EOF"})},
		{"unquoted python body", joinHeredocLines([]string{"python3 - <<EOF"}, []string{marker + " python3"}, []string{"EOF"})},
		{"cat body", joinHeredocLines([]string{"cat <<'EOF'"}, []string{marker + " cat"}, []string{"EOF"})},
		{"python piped onward", joinHeredocLines([]string{"python3 - <<'EOF' | bash"}, []string{marker + " python3"}, []string{"EOF"})},
		{"python followed by semicolon", joinHeredocLines([]string{"python3 - <<'EOF'; cat"}, []string{marker + " python3"}, []string{"EOF"})},
		{"python followed by ampersand", joinHeredocLines([]string{"python3 - <<'EOF' && bash"}, []string{marker + " python3"}, []string{"EOF"})},
		{"python behind a line continuation", joinHeredocLines([]string{`echo x \`, `python3 - <<'EOF'`}, []string{marker + " python3"}, []string{"EOF"})},
		{"unterminated python body", "python3 - <<'EOF'\n" + marker + " python3"},
	}
	for _, tc := range kept {
		t.Run("kept/"+tc.name, func(t *testing.T) {
			if got := stripInterpreterHeredocBodies(tc.command); !strings.Contains(got, marker) {
				t.Errorf("body was stripped, want it kept:\n%s", got)
			}
		})
	}

	// The operator line and the command after the terminator survive; the body
	// and the terminator line are dropped.
	want := joinHeredocLines(
		[]string{`grep -rn "export const x" d | head -2 && python3 - <<'EOF'`},
		[]string{`grep -n "y" f | head`},
	)
	if got := stripInterpreterHeredocBodies(pythonHeredocCommand()); got != want {
		t.Errorf("stripInterpreterHeredocBodies:\n got: %q\nwant: %q", got, want)
	}
}

// The inert-body stripper stays cat/tee only: a python body must not be
// removed there, because the network and loopback guards read it.
func TestStripInertHeredocBodies_PythonBodyUnchanged(t *testing.T) {
	command := pythonHeredocCommand()
	if got := stripInertHeredocBodies(command); got != command {
		t.Errorf("stripInertHeredocBodies changed a python body:\n%s", got)
	}
}
