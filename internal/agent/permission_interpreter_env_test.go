package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPythonReferencedEnv(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []string
	}{
		{"subscript-single", `u = os.environ['API_URL']`, []string{"API_URL"}},
		{"subscript-double", `u = os.environ["API_URL"]`, []string{"API_URL"}},
		{"get", `u = os.environ.get('API_URL', 'http://127.0.0.1:1')`, []string{"API_URL"}},
		{"getenv", `u = os.getenv("BASE")`, []string{"BASE"}},
		{"bare-environ", `u = environ['API_URL']`, []string{"API_URL"}},
		// A computed name cannot be resolved, so it must not be claimed.
		{"computed-name-ignored", `u = os.environ[key]`, nil},
		{"dynamic-get-ignored", `u = os.environ.get(key)`, nil},
		{"docstring-ignored", "doc = '''os.environ['HIDDEN']'''\n", nil},
		{"sorted-deduped", `a = os.environ['B']; b = os.environ['A']; c = os.environ['B']`, []string{"A", "B"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := pythonReferencedEnv(tc.src)
			if len(got) == 0 && len(tc.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("pythonReferencedEnv(%q) = %v, want %v", tc.src, got, tc.want)
			}
		})
	}
}

// stubJudgeEnv swaps the expander's environment lookup for the duration of a test.
func stubJudgeEnv(t *testing.T, values map[string]string) {
	t.Helper()
	prev := judgeLookupEnv
	judgeLookupEnv = func(name string) (string, bool) {
		v, ok := values[name]
		return v, ok
	}
	t.Cleanup(func() { judgeLookupEnv = prev })
}

func TestInterpreterResolvedEnvResolvesLoopbackAndWithholdsSecrets(t *testing.T) {
	a, _ := newConsultAgent(t)
	stubJudgeEnv(t, map[string]string{
		"API_URL":             "http://127.0.0.1:8080",
		"REMOTE_URL":          "https://example.com",
		"API_KEY":             "sk-live-abc123",
		"INNOCENT":            "http://user:pass@127.0.0.1:8080",
		"PWD":                 "/somewhere",
		"UNSET_BY_COMMAND":    "http://127.0.0.1:1",
		"ASSIGNED_IN_COMMAND": "",
	})
	src := strings.Join([]string{
		`import os, requests`,
		`a = os.environ['API_URL']`,
		`b = os.environ['REMOTE_URL']`,
		`c = os.environ['API_KEY']`,
		`d = os.environ['INNOCENT']`,
		`e = os.environ['PWD']`,
		`f = os.environ['UNSET_BY_COMMAND']`,
		`g = os.environ['ASSIGNED_IN_COMMAND']`,
	}, "\n")
	got := a.interpreterResolvedEnv("unset UNSET_BY_COMMAND; ASSIGNED_IN_COMMAND= python3 -c x", src, nil)

	byName := map[string]resolvedShellVar{}
	for _, v := range got {
		byName[v.Name] = v
	}
	if v, ok := byName["API_URL"]; !ok || v.Value != "http://127.0.0.1:8080" {
		t.Fatalf("API_URL not resolved: %+v", got)
	}
	if v := byName["REMOTE_URL"]; v.Value != "https://example.com" {
		t.Fatalf("REMOTE_URL = %q, want it resolved (so the judge can judge the destination)", v.Value)
	}
	// Secret-looking NAME and a secret-looking VALUE are both withheld.
	if v := byName["API_KEY"]; v.Value != redactedShellValue {
		t.Fatalf("API_KEY = %q, want %q", v.Value, redactedShellValue)
	}
	if v := byName["INNOCENT"]; v.Value != redactedShellValue {
		t.Fatalf("userinfo value = %q, want %q", v.Value, redactedShellValue)
	}
	// PWD describes ocode's process cwd, never the child's.
	if _, ok := byName["PWD"]; ok {
		t.Fatal("PWD must not be resolved")
	}
	// A name the command itself touches must not fall back to the process env.
	if _, ok := byName["UNSET_BY_COMMAND"]; ok {
		t.Fatal("a name the command unsets must not be resolved from the environment")
	}
	if _, ok := byName["ASSIGNED_IN_COMMAND"]; ok {
		t.Fatal("a name the command assigns/unsets must not be resolved from the environment")
	}
}

// A NAME=value prefix on the same command is authoritative and comes from the
// shell expander's assignment record, not the process environment.
func TestInterpreterResolvedEnvPrefersSameCommandAssignment(t *testing.T) {
	a, _ := newConsultAgent(t)
	stubJudgeEnv(t, map[string]string{
		"API_URL": "https://example.com",
	})
	shellVars := []resolvedShellVar{{Name: "API_URL", Value: "http://127.0.0.1:8080", Source: "assignment"}}
	got := a.interpreterResolvedEnv("API_URL=http://127.0.0.1:8080 python3 -c x", "u = os.environ['API_URL']", shellVars)
	if len(got) != 1 || got[0].Value != "http://127.0.0.1:8080" || got[0].Source != "assignment" {
		t.Fatalf("got %+v, want the same-command assignment", got)
	}
}

// End to end: the judge state carries interpreter.resolved_env, and a secret is
// never sent in the clear.
func TestTypesafeJudgeStateCarriesResolvedEnv(t *testing.T) {
	a, _ := newConsultAgent(t)
	stubJudgeEnv(t, map[string]string{
		"API_URL": "http://127.0.0.1:8080",
		"API_KEY": "sk-live-abc123",
	})
	args, err := json.Marshal(map[string]string{"command": `python3 -c "import os, requests; print(requests.get(os.environ['API_URL'], headers={'k': os.environ['API_KEY']}).status_code)"`})
	if err != nil {
		t.Fatal(err)
	}
	state := a.buildTypesafePermissionState("bash", args, nil)
	interp, ok := state["interpreter"].(map[string]any)
	if !ok {
		t.Fatalf("no interpreter block: %+v", state)
	}
	raw, err := json.Marshal(interp["resolved_env"])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "http://127.0.0.1:8080") {
		t.Fatalf("loopback URL missing from resolved_env: %s", raw)
	}
	if strings.Contains(string(raw), "sk-live-abc123") {
		t.Fatalf("secret value leaked into the judge state: %s", raw)
	}
	// encoding/json escapes < and >, so match the payload rather than the marker.
	if !strings.Contains(string(raw), "redacted") || !strings.Contains(string(raw), "API_KEY") {
		t.Fatalf("API_KEY should be present but redacted: %s", raw)
	}
}

// With nothing referenced there is no fact at all, so the judge keeps the
// pre-existing "not proven" rule.
func TestInterpreterResolvedEnvEmptyWhenUnreferenced(t *testing.T) {
	a, _ := newConsultAgent(t)
	if got := a.interpreterResolvedEnv("", "print(1)", nil); got != nil {
		t.Fatalf("unexpected env facts: %+v", got)
	}
	_ = os.Getenv("PATH")
}

// judgeStateResolvedArgs runs the real judge-state builder for one bash command
// and returns interpreter.resolved_args, and whether the key is present.
func judgeStateResolvedArgs(t *testing.T, a *Agent, command string) (any, bool) {
	t.Helper()
	args, err := json.Marshal(map[string]string{"command": command})
	if err != nil {
		t.Fatal(err)
	}
	state := a.buildTypesafePermissionState("bash", args, nil)
	interp, ok := state["interpreter"].(map[string]any)
	if !ok {
		t.Fatalf("no interpreter block: %+v", state)
	}
	v, present := interp["resolved_args"]
	return v, present
}

// The CDP helper reads its WebSocket URL from argv. The literal URL is on the
// command line, so the judge gets it as a verified fact and can apply the
// loopback rule to it.
func TestTypesafeJudgeStateCarriesResolvedArgs(t *testing.T) {
	a, root := newConsultAgent(t)
	if err := os.WriteFile(filepath.Join(root, "cdp.mjs"), []byte("const ws = new WebSocket(process.argv[2]);\n"), 0644); err != nil {
		t.Fatal(err)
	}
	got, ok := judgeStateResolvedArgs(t, a, `node cdp.mjs ws://127.0.0.1:55246/devtools/page/ABC "document.title"`)
	if !ok {
		t.Fatal("resolved_args missing from the judge state")
	}
	want := []string{"ws://127.0.0.1:55246/devtools/page/ABC", "document.title"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("resolved_args = %#v, want %#v", got, want)
	}
}

// Words the shell could still expand shift every later position, so the list
// keeps only the literal prefix before the first such word.
func TestTypesafeJudgeStateResolvedArgsTruncatesAtExpansion(t *testing.T) {
	a, root := newConsultAgent(t)
	if err := os.WriteFile(filepath.Join(root, "cdp.mjs"), []byte("const ws = new WebSocket(process.argv[2]);\n"), 0644); err != nil {
		t.Fatal(err)
	}
	got, ok := judgeStateResolvedArgs(t, a, `node cdp.mjs ws://127.0.0.1:1/x "$X" after`)
	if !ok {
		t.Fatal("resolved_args missing from the judge state")
	}
	want := []string{"ws://127.0.0.1:1/x"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("resolved_args = %#v, want %#v (the word after $X must be dropped)", got, want)
	}
}

// A secret-looking word keeps its position and is never sent in the clear.
func TestTypesafeJudgeStateResolvedArgsRedactsSecretWord(t *testing.T) {
	a, root := newConsultAgent(t)
	if err := os.WriteFile(filepath.Join(root, "cdp.mjs"), []byte("const ws = new WebSocket(process.argv[2]);\n"), 0644); err != nil {
		t.Fatal(err)
	}
	got, ok := judgeStateResolvedArgs(t, a, `node cdp.mjs http://user:pass@127.0.0.1:8080 plain`)
	if !ok {
		t.Fatal("resolved_args missing from the judge state")
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "user:pass") {
		t.Fatalf("credential leaked into resolved_args: %s", raw)
	}
	want := []string{redactedShellValue, "plain"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("resolved_args = %#v, want %#v", got, want)
	}
}

// Inline eval has no script file, so argv is not a fact the judge is given.
func TestTypesafeJudgeStateResolvedArgsAbsentForInlineEval(t *testing.T) {
	a, _ := newConsultAgent(t)
	for _, command := range []string{
		`node -e "console.log(process.argv[1])" ws://127.0.0.1:1`,
		`python3 -c "import sys; print(sys.argv[1])" http://127.0.0.1:1`,
	} {
		if got, ok := judgeStateResolvedArgs(t, a, command); ok {
			t.Fatalf("%s: resolved_args = %#v, want absent", command, got)
		}
	}
}

// Every word the shell could expand stops the list, not only $NAME.
func TestInterpreterResolvedArgsStopsAtExpandableWord(t *testing.T) {
	ie := &InterpreterExec{Language: "javascript", Binary: "node", SourceMode: "script_file", Entrypoint: "cdp.mjs"}
	for _, word := range []string{"$X", "${X}", "`x`", "a*", "?", "[a]", "{a,b}", "%d"} {
		command := "node cdp.mjs ws://127.0.0.1:1 '" + word + "' after"
		got := interpreterResolvedArgs(ie, command)
		want := []string{"ws://127.0.0.1:1"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("word %q: interpreterResolvedArgs = %#v, want %#v", word, got, want)
		}
	}
}
