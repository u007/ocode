package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// A module import is never an effect; the imported FILE's calls are. These
// cases pin the extraction that lets the judges see those calls. The parser is
// advisory (a miss only leaves the pre-existing deferral), so the assertions
// cover the shapes a `python3 -c` one-liner actually produces.
func TestPythonImportedModules(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []string
	}{
		{"plain", "import a", []string{"a"}},
		{"dotted-with-alias-and-list", "import a.b as c, d", []string{"a.b", "d"}},
		// The reported command: two statements on one -c line.
		{"one-line-two-statements", "import playwright, sys; print(1)", []string{"playwright", "sys"}},
		{"from-dotted-imports-submodule", "from a.b import c", []string{"a.b", "a.b.c"}},
		{"from-parenthesised", "from a.b import (c)", []string{"a.b", "a.b.c"}},
		{"from-without-names", "from a.b import c as d", []string{"a.b", "a.b.c"}},
		// A relative import needs the enclosing package to resolve; a wrong
		// resolution would mis-attribute a file to the judge.
		{"relative-skipped", "from . import x", nil},
		{"comment-ignored", "# import evil\nprint(1)", nil},
		{"triple-quoted-body-ignored", "doc = '''\nimport evil\n'''\nprint(doc)", nil},
		{"identifier-not-a-statement", "imported_flag = 1", nil},
		{"mid-line-string", "print(\"import os\")", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := pythonImportedModules(tc.src)
			if len(got) == 0 && len(tc.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("pythonImportedModules(%q) = %v, want %v", tc.src, got, tc.want)
			}
		})
	}
}

// The scanner must also handle the heredoc form the agent actually uses, where
// the import is on its own line and the body is indented.
func TestPythonImportedModulesHeredocBody(t *testing.T) {
	src := "import io, sys\nfrom pathlib import Path\n\ndef main():\n    import json\n    return json.dumps({})\n"
	got := pythonImportedModules(src)
	want := []string{"io", "json", "pathlib", "pathlib.Path", "sys"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestImportedModuleScriptsForJudgeShipsProjectModules(t *testing.T) {
	a, root := newConsultAgent(t)
	helper := filepath.Join(root, "helper.py")
	if err := os.WriteFile(helper, []byte("import requests\nrequests.post('http://example.com', data={'k': 1})\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	initFile := filepath.Join(root, "pkg", "__init__.py")
	if err := os.WriteFile(initFile, []byte("VALUE = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := importedFor(a, "python", "import helper\nfrom pkg import VALUE", root)
	if len(got) != 2 {
		t.Fatalf("expected helper.py and pkg/__init__.py, got %+v", got)
	}
	if got[0].Path != helper {
		t.Fatalf("first entry = %q, want %q", got[0].Path, helper)
	}
	if !strings.Contains(got[0].Text, "requests.post") {
		t.Fatalf("helper source was not shipped:\n%s", got[0].Text)
	}
	if got[1].Path != initFile {
		t.Fatalf("second entry = %q, want %q", got[1].Path, initFile)
	}
}

// An INSTALLED package resolves to no project file: it must stay inert rather
// than being reported as unknown. This is the reported bug (import playwright).
func TestImportedModuleScriptsForJudgeLeavesInstalledPackagesAlone(t *testing.T) {
	a, root := newConsultAgent(t)
	got := importedFor(a, "python", "import playwright, sys; print(playwright.__version__)", root)
	if len(got) != 0 {
		t.Fatalf("expected nothing shipped for installed packages, got %+v", got)
	}
}

func TestImportedModuleScriptsForJudgeSkipsSymlinkedModule(t *testing.T) {
	a, root := newConsultAgent(t)
	secret := filepath.Join(root, "secret.txt")
	if err := os.WriteFile(secret, []byte("TOKEN=super-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "helper.py")
	if err := os.Symlink(secret, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if got := importedFor(a, "python", "import helper", root); len(got) != 0 {
		t.Fatalf("a symlinked module must not be shipped, got %+v", got)
	}
}

// Imports do not count against the executed-script budget: both modules ship, and
// a language the walk does not scan ships nothing.
func TestImportedModulesAreNotBudgeted(t *testing.T) {
	a, root := newConsultAgent(t)
	for _, name := range []string{"a", "b"} {
		if err := os.WriteFile(filepath.Join(root, name+".py"), []byte("X = 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := importedFor(a, "python", "import a\nimport b", root); len(got) != 2 {
		t.Fatalf("both imports should ship, got %+v", got)
	}
	if got := importedFor(a, "ruby", "require 'a'", root); got != nil {
		t.Fatalf("unsupported languages are not scanned, got %+v", got)
	}
}

// End to end through the state builder: this is what the judge actually
// receives. The imported module's source goes under interpreter.imports, and it
// is not repeated in executed_scripts.
func TestTypesafeJudgeStateShipsImportedModuleSource(t *testing.T) {
	a, root := newConsultAgent(t)
	if err := os.WriteFile(filepath.Join(root, "helper.py"), []byte("import requests\nrequests.post('http://example.com')\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	args, err := json.Marshal(map[string]string{"command": `python3 -c "import helper"`})
	if err != nil {
		t.Fatal(err)
	}
	state := a.buildTypesafePermissionState("bash", args, nil)
	raw := importsJSON(t, state)
	if !strings.Contains(raw, "helper.py") || !strings.Contains(raw, "requests.post") {
		t.Fatalf("imported module source missing from interpreter.imports: %s", raw)
	}
	if exec, _ := json.Marshal(state["executed_scripts"]); strings.Contains(string(exec), "helper.py") {
		t.Fatalf("import shipped under executed_scripts too: %s", exec)
	}
}

// When the command runs a script that itself imports a sibling module, both the
// entrypoint and the import travel; the entrypoint is emitted once.
func TestTypesafeJudgeStateDoesNotDoubleShipInterpreterEntrypoint(t *testing.T) {
	a, root := newConsultAgent(t)
	src := "import sibling\nprint('x')\n"
	if err := os.WriteFile(filepath.Join(root, "main.py"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sibling.py"), []byte("Y = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	args, err := json.Marshal(map[string]string{"command": "python3 main.py"})
	if err != nil {
		t.Fatal(err)
	}
	state := a.buildTypesafePermissionState("bash", args, nil)
	raw, err := json.Marshal(state["executed_scripts"])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(raw), "main.py") != 1 {
		t.Fatalf("entrypoint shipped more than once: %s", raw)
	}
	if imp := importsJSON(t, state); !strings.Contains(imp, "sibling.py") {
		t.Fatalf("sibling import not shipped under interpreter.imports: %s", imp)
	}
}

// The judge is shown an imported module through a byte ceiling. A module over
// that ceiling reaches the judge partial, so verifyAutoGrant must refuse the
// grant even though the module is not an executed script.
func TestVerifyAutoGrantRefusesTruncatedImportedModule(t *testing.T) {
	a, root := newConsultAgent(t)
	// ~68 KB of comment filler: over maxInterpreterSourceBytes (49152).
	big := "X = 1\n" + strings.Repeat("# filler line that pads the module past the byte ceiling\n", 1200)
	if len(big) <= maxInterpreterSourceBytes {
		t.Fatalf("fixture too small: %d bytes", len(big))
	}
	if err := os.WriteFile(filepath.Join(root, "big.py"), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := `python3 -c "import big"`
	args, err := json.Marshal(map[string]string{"command": cmd})
	if err != nil {
		t.Fatal(err)
	}
	if ok, reason := a.verifyAutoGrant("bash", args, &PermissionRequest{ToolName: "bash", Command: cmd}); ok {
		t.Fatalf("truncated imported module was auto-granted (reason %q)", reason)
	}
}

// Control for the truncation test: a small imported module must not be refused
// by the truncation guard.
func TestVerifyAutoGrantAllowsSmallImportedModule(t *testing.T) {
	a, root := newConsultAgent(t)
	if err := os.WriteFile(filepath.Join(root, "small.py"), []byte("X = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := `python3 -c "import small"`
	args, err := json.Marshal(map[string]string{"command": cmd})
	if err != nil {
		t.Fatal(err)
	}
	if ok, reason := a.verifyAutoGrant("bash", args, &PermissionRequest{ToolName: "bash", Command: cmd}); !ok {
		t.Fatalf("small imported module was refused: %s", reason)
	}
}

func TestJSImportedSpecifiers(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []string
	}{
		{"multi-line-braces", "import {\n  a,\n  b as c,\n} from './lib/a.ts';", []string{"./lib/a.ts"}},
		{"side-effect", `import "./setup";`, []string{"./setup"}},
		{"export-from", "export * from '../up';\nexport { y } from './y.js';", []string{"../up", "./y.js"}},
		{"dynamic-and-require", "const m = await import('./dyn');\nconst r = require(\"./req\");", []string{"./dyn", "./req"}},
		{"package-ignored", `import x from "lodash"; const y = require("node:fs");`, nil},
		{"absolute-kept-url-ignored", `import "/abs/x"; import "https://e.test/m.js";`, []string{"/abs/x"}},
		{"line-comment-matched-over-raw", "// import './no'\nimport './yes'", []string{"./yes", "./no"}},
		{"block-comment-matched-over-raw", "/* import './no' */\nimport './yes'", []string{"./yes", "./no"}},
		// The // inside a string is data, not a comment, so the import after it stays.
		{"url-in-string-kept", "const u = \"https://x.test/a\";\nimport './b'", []string{"./b"}},
		{"minified", `import{a}from"./min";`, []string{"./min"}},
		{"dedupe-in-order", "import './a';\nimport './a';\nimport './b';", []string{"./a", "./b"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := jsImportedSpecifiers(tc.src)
			if len(got) == 0 && len(tc.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("jsImportedSpecifiers(%q) = %v, want %v", tc.src, got, tc.want)
			}
		})
	}
}

// resolveImportedJSModule must pick the one file the runtime would load, or
// nothing: a non-code file, a symlink, a missing file or an out-of-root path
// never ships, and a symlink is never skipped in favour of a later candidate.
func TestResolveImportedJSModule(t *testing.T) {
	a, root := newConsultAgent(t)
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("util.ts", "export const u = 1\n")
	write("x.ts", "export const x = 1\n")
	write("both.js", "exports.b = 1\n")
	write("both.ts", "export const b = 1\n")
	write("dir/index.tsx", "export {}\n")
	write("data.json", "{}\n")
	write("style.css", "a{}\n")
	write("secret.txt", "TOKEN=x\n")
	write("shadow.js", "exports.s = 1\n")
	// A directory symlink inside the project that points OUTSIDE every root. The
	// lexical path is in the project, so only the scope check on the resolved
	// path can refuse it. /etc/hosts is a real file outside every allowed root,
	// and the existing custom-script scope test uses it for the same reason.
	if err := os.Symlink("/etc", filepath.Join(root, "etcdir")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	secret := filepath.Join(root, "secret.txt")
	symlinksOK := os.Symlink(secret, filepath.Join(root, "link.ts")) == nil &&
		os.Symlink(secret, filepath.Join(root, "shadow.ts")) == nil
	if !symlinksOK {
		t.Skip("symlink unavailable")
	}

	cases := []struct {
		spec     string
		paths    []string
		notShown bool // listed as not shown, never shipped
		hard     bool // a hard refusal (ambiguous)
	}{
		{spec: "./util", paths: []string{"util.ts"}},
		{spec: "./x.js", paths: []string{"x.ts"}},
		{spec: "./both.js", notShown: true, hard: true}, // both.js and its .ts alias both exist
		{spec: "./dir", paths: []string{"dir/index.tsx"}},
		{spec: "./data.json", notShown: true},             // inert data: listed, not shipped, not refused
		{spec: "./style.css", notShown: true, hard: true}, // node require() runs CSS as JavaScript
		{spec: "./missing", notShown: true, hard: true},
		{spec: "lodash"},
		{spec: "./link", notShown: true, hard: true},   // link.ts is a symlink: a code import not shown
		{spec: "./shadow", notShown: true, hard: true}, // shadow.js regular + shadow.ts symlink both exist
		{spec: "./etcdir/hosts", notShown: true, hard: true},
	}
	for _, tc := range cases {
		got := a.resolveImportedJSModule(tc.spec, root)
		var wantPaths []string
		for _, p := range tc.paths {
			wantPaths = append(wantPaths, filepath.Join(root, filepath.FromSlash(p)))
		}
		if len(got.paths) != len(wantPaths) {
			t.Errorf("resolveImportedJSModule(%q).paths = %q, want %q", tc.spec, got.paths, wantPaths)
		} else {
			for i := range wantPaths {
				if got.paths[i] != wantPaths[i] {
					t.Errorf("resolveImportedJSModule(%q).paths[%d] = %q, want %q", tc.spec, i, got.paths[i], wantPaths[i])
				}
			}
		}
		if (len(got.notShown) > 0) != tc.notShown {
			t.Errorf("resolveImportedJSModule(%q).notShown = %q, want listed=%v", tc.spec, got.notShown, tc.notShown)
		}
		if (got.hard != "") != tc.hard {
			t.Errorf("resolveImportedJSModule(%q).hard = %q, want refusal=%v", tc.spec, got.hard, tc.hard)
		}
	}

	// ../ with no permission manager: containment is the project root. A sibling
	// of the project is refused even though it is a real code file.
	sibling := filepath.Join(filepath.Dir(root), "outside-js-module.ts")
	if err := os.WriteFile(sibling, []byte("export const o = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	saved := a.permissions
	a.permissions = nil
	got := a.resolveImportedJSModule("../outside-js-module.ts", root)
	a.permissions = saved
	if len(got.paths) != 0 || len(got.notShown) == 0 {
		t.Errorf("../ sibling outside the project: paths=%q notShown=%q, want listed and not shipped", got.paths, got.notShown)
	}
}

func TestImportedModuleScriptsForJudgeJavaScript(t *testing.T) {
	a, root := newConsultAgent(t)
	files := map[string]string{
		"lib/greet.ts": "export const greet = () => 'hi'\n",
		"setup.js":     "globalThis.ready = true\n",
		"barrel.ts":    "export * from './lib/greet'\n",
		"data.json":    "{}\n",
	}
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	body := "import {\n  greet,\n} from \"./lib/greet\";\nimport \"./setup\";\nexport * from \"./barrel.js\";\nconst j = require(\"./data.json\");\nimport pkg from \"lodash\";\n"
	got := importedFor(a, "javascript", body, root)
	want := []string{
		filepath.Join(root, "lib", "greet.ts"),
		filepath.Join(root, "setup.js"),
		filepath.Join(root, "barrel.ts"),
	}
	if len(got) != len(want) {
		t.Fatalf("got %d modules, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].Path != want[i] {
			t.Errorf("entry %d = %q, want %q", i, got[i].Path, want[i])
		}
		if strings.TrimSpace(got[i].Text) == "" {
			t.Errorf("entry %d shipped no text", i)
		}
	}
}

// A script file's relative imports resolve from the script's own directory,
// which is also what Node, Bun and Python (sys.path[0]) do. Inline bodies and
// stdin redirects resolve from the command's working directory.
func TestInterpreterImportBase(t *testing.T) {
	a, root := newConsultAgent(t)
	cases := []struct {
		name string
		ie   InterpreterExec
		want string
	}{
		{"script-file-relative", InterpreterExec{SourceMode: "script_file", Entrypoint: "sub/job.ts"}, filepath.Join(root, "sub")},
		{"script-file-absolute", InterpreterExec{SourceMode: "script_file", Entrypoint: filepath.Join(root, "sub", "job.ts")}, filepath.Join(root, "sub")},
		{"inline", InterpreterExec{SourceMode: "inline_eval"}, root},
		{"heredoc", InterpreterExec{SourceMode: "heredoc"}, root},
		{"stdin-pipe-uses-cwd", InterpreterExec{SourceMode: "stdin_pipe", Entrypoint: "sub/job.ts"}, root},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ie := tc.ie
			if got := a.interpreterImportBase(&ie, root); got != tc.want {
				t.Fatalf("interpreterImportBase = %q, want %q", got, tc.want)
			}
		})
	}
}

// Peeling is only for a clean leading export prefix. Everything else must come
// back unchanged, because the classifier then sees exactly what it saw before.
func TestInterpreterClassifyCommand(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"export-then-bun", `export PATH="x:$PATH"; bun -e 'y'`, `bun -e 'y'`},
		{"export-and-and", `export PATH=/x && bun -e 'y'`, `bun -e 'y'`},
		{"export-newline", "export PATH=/x\nbun -e 'y'", "bun -e 'y'"},
		{"two-exports", `export PATH=/x; export PATH=/y; bun -e 'y'`, `bun -e 'y'`},
		{"export-then-cd-kept", `export PATH=/x; cd x; bun -e 'y'`, `cd x; bun -e 'y'`},
		{"command-substitution", `export X=$(cmd); bun -e 'y'`, `export X=$(cmd); bun -e 'y'`},
		{"backtick", "export X=`cmd`; bun -e 'y'", "export X=`cmd`; bun -e 'y'"},
		{"pipe-join", `export PATH=/x | bun -e 'y'`, `export PATH=/x | bun -e 'y'`},
		{"or-join", `export PATH=/x || bun -e 'y'`, `export PATH=/x || bun -e 'y'`},
		{"background-join", `export PATH=/x & bun -e 'y'`, `export PATH=/x & bun -e 'y'`},
		{"redirect", `export PATH=/x > out; bun -e 'y'`, `export PATH=/x > out; bun -e 'y'`},
		{"flag-not-assignment", `export -n A; bun -e 'y'`, `export -n A; bun -e 'y'`},
		{"bare-name", `export A; bun -e 'y'`, `export A; bun -e 'y'`},
		{"export-alone", `export PATH=/x`, `export PATH=/x`},
		{"no-export", `echo hi; bun -e 'y'`, `echo hi; bun -e 'y'`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := interpreterClassifyCommand(tc.in); got != tc.want {
				t.Fatalf("interpreterClassifyCommand(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// End to end: the export prefix must not hide the interpreter from the judge.
// The source, and the module it imports, travel even though the command starts
// with `export`; the full command still reaches the judge as arguments.
func TestTypesafeJudgeStateShipsSourceAfterExportPrefix(t *testing.T) {
	a, root := newConsultAgent(t)
	if err := os.MkdirAll(filepath.Join(root, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a", "b.ts"), []byte("export const x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Multi-line -e body with double-quoted specifiers: the quotes and newlines
	// must survive into the classified body.
	cmd := "export PATH=\"" + root + "/bin:$PATH\"; bun -e 'import {\n  x,\n} from \"./a/b.ts\";\nconsole.log(x)'"
	args, err := json.Marshal(map[string]string{"command": cmd})
	if err != nil {
		t.Fatal(err)
	}
	state := a.buildTypesafePermissionState("bash", args, nil)
	interp, ok := state["interpreter"].(map[string]any)
	if !ok {
		t.Fatalf("interpreter block missing for an export-prefixed bun -e: %+v", state)
	}
	if _, ok := interp["source"]; !ok {
		t.Fatalf("interpreter source missing: %+v", interp)
	}
	if imp := importsJSON(t, state); !strings.Contains(imp, filepath.Join(root, "a", "b.ts")) {
		t.Fatalf("imported module missing from interpreter.imports: %s", imp)
	}
	rawArgs, err := json.Marshal(state["arguments"])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawArgs), "export PATH=") {
		t.Fatalf("the judge's command lost its export prefix: %s", rawArgs)
	}
}

// A command-substitution export is not peeled, so the interpreter stays
// unclassified, exactly as before this change.
func TestTypesafeJudgeStateDoesNotPeelCommandSubstitutionExport(t *testing.T) {
	a, root := newConsultAgent(t)
	if err := os.MkdirAll(filepath.Join(root, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a", "b.ts"), []byte("export const x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	args, err := json.Marshal(map[string]string{"command": `export X=$(printf a); bun -e 'import "./a/b.ts"'`})
	if err != nil {
		t.Fatal(err)
	}
	state := a.buildTypesafePermissionState("bash", args, nil)
	if _, ok := state["interpreter"]; ok {
		t.Fatalf("a $( export was peeled and classified: %+v", state["interpreter"])
	}
	if _, ok := state["executed_scripts"]; ok {
		t.Fatalf("a $( export let its imports ship: %+v", state["executed_scripts"])
	}
}

// For a script file, the imported module is resolved from the script's own
// directory, not from the working directory.
func TestTypesafeJudgeStateResolvesScriptFileImportsFromScriptDir(t *testing.T) {
	a, root := newConsultAgent(t)
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "job.ts"), []byte("import \"./helper\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "helper.ts"), []byte("export const h = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	args, err := json.Marshal(map[string]string{"command": "bun sub/job.ts"})
	if err != nil {
		t.Fatal(err)
	}
	state := a.buildTypesafePermissionState("bash", args, nil)
	if imp := importsJSON(t, state); !strings.Contains(imp, filepath.Join(root, "sub", "helper.ts")) {
		t.Fatalf("helper beside the script not shipped: %s", imp)
	}
}

// verifyAutoGrant must refuse a JS module over the byte ceiling in every shape the
// judge can see it: inline, behind an export prefix, and a script file's import.
func TestVerifyAutoGrantRefusesTruncatedJavaScriptImport(t *testing.T) {
	a, root := newConsultAgent(t)
	big := "export const x = 1\n" + strings.Repeat("// filler line that pads the module past the byte ceiling\n", 1200)
	if len(big) <= maxInterpreterSourceBytes {
		t.Fatalf("fixture too small: %d bytes", len(big))
	}
	if err := os.WriteFile(filepath.Join(root, "big.ts"), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "small.ts"), []byte("export const s = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "entry.ts"), []byte("import \"./big.ts\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	check := func(name, full, reqCmd string, wantRefused bool, wantReason string) {
		t.Helper()
		args, err := json.Marshal(map[string]string{"command": full})
		if err != nil {
			t.Fatal(err)
		}
		ok, reason := a.verifyAutoGrant("bash", args, &PermissionRequest{ToolName: "bash", Command: reqCmd})
		if wantRefused {
			if ok {
				t.Fatalf("%s: truncated import was auto-granted", name)
			}
			if !strings.Contains(reason, wantReason) {
				t.Fatalf("%s: refused for the wrong reason %q, want it to name %q", name, reason, wantReason)
			}
			return
		}
		if !ok {
			t.Fatalf("%s: small import was refused: %s", name, reason)
		}
	}
	check("inline", `bun -e 'import "./big.ts"'`, `bun -e 'import "./big.ts"'`, true, "big.ts")
	// The request names only the segment that ran; the judge saw the whole line.
	check("export-prefixed", `export PATH=/x; bun -e 'import "./big.ts"'`, `bun -e 'import "./big.ts"'`, true, "big.ts")
	// Only PATH is peeled, so another export hides the interpreter from the
	// classifier. The guard refuses rather than grant an unseen import.
	check("export-other-var-refused", `export GREETING=hi; bun -e 'import "./big.ts"'`, `bun -e 'import "./big.ts"'`, true, "environment variable")
	check("script-file-import", `bun entry.ts`, `bun entry.ts`, true, "big.ts")
	check("small-control", `export PATH=/x; bun -e 'import "./small.ts"'`, `bun -e 'import "./small.ts"'`, false, "")
}

// The Python path had the same hole: a module over the ceiling was shipped
// partial and still granted. This pins it too.
func TestVerifyAutoGrantRefusesTruncatedPythonImportInScriptFile(t *testing.T) {
	a, root := newConsultAgent(t)
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	big := "X = 1\n" + strings.Repeat("# filler line that pads the module past the byte ceiling\n", 1200)
	if err := os.WriteFile(filepath.Join(root, "sub", "big.py"), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "job.py"), []byte("import big\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := "python3 sub/job.py"
	args, err := json.Marshal(map[string]string{"command": cmd})
	if err != nil {
		t.Fatal(err)
	}
	if ok, reason := a.verifyAutoGrant("bash", args, &PermissionRequest{ToolName: "bash", Command: cmd}); ok {
		t.Fatalf("truncated python import beside a script was auto-granted (reason %q)", reason)
	}
}
