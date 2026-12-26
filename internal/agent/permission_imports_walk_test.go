package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeWalkFixture writes a fixture file under root, creating its directories.
func writeWalkFixture(t *testing.T, root, rel, body string) string {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// importedFor is the import view of an interpreter source, as walkLocalImports
// returns it for the state builder.
func importedFor(a *Agent, language, source, baseDir string) []judgeImport {
	return a.walkLocalImports(language, source, baseDir, "", "(test)").shown
}

// importsJSON is the interpreter.imports the judge receives, as JSON ("" when
// the interpreter block or the key is absent).
func importsJSON(t *testing.T, state map[string]any) string {
	t.Helper()
	interp, ok := state["interpreter"].(map[string]any)
	if !ok {
		return ""
	}
	raw, err := json.Marshal(interp["imports"])
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// walkedNames returns the base names of the files shown, in order.
func walkedNames(w importWalk) []string {
	var out []string
	for _, s := range w.shown {
		out = append(out, filepath.Base(s.Path))
	}
	return out
}

// hasWalkedName reports whether a file with this base name is shown.
func hasWalkedName(w importWalk, name string) bool {
	for _, s := range w.shown {
		if filepath.Base(s.Path) == name {
			return true
		}
	}
	return false
}

// notShownHas reports whether one not-shown entry names the file.
func notShownHas(w importWalk, name string) bool {
	for _, n := range w.notShown {
		if strings.Contains(n, name) {
			return true
		}
	}
	return false
}

// walkGrant runs verifyAutoGrant on a bash command, as the permission gate does.
func walkGrant(t *testing.T, a *Agent, cmd string) (bool, string) {
	t.Helper()
	args, err := json.Marshal(map[string]string{"command": cmd})
	if err != nil {
		t.Fatal(err)
	}
	return a.verifyAutoGrant("bash", args, &PermissionRequest{ToolName: "bash", Command: cmd})
}

func TestWalkJSTransitiveChain(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "a.ts", "import './b'\nexport const a = 1\n")
	writeWalkFixture(t, root, "b.ts", "import './c'\n")
	writeWalkFixture(t, root, "c.ts", "export const c = 1\n")
	w := a.walkLocalImports("javascript", "import './a'\n", root, "", "entry")
	if got := walkedNames(w); fmt.Sprint(got) != "[a.ts b.ts c.ts]" {
		t.Fatalf("shown = %v, want the a -> b -> c chain", got)
	}
	if w.hard != "" || len(w.notShown) != 0 {
		t.Fatalf("hard=%q notShown=%q, want a complete chain", w.hard, w.notShown)
	}
}

// A JS file's relative specifiers resolve from its OWN directory, not the
// project root: lib/a.ts's './sib' is lib/sib.ts even though root/sib.ts exists.
func TestWalkJSResolvesFromImportingDirectory(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "lib/a.ts", "import './sib'\n")
	writeWalkFixture(t, root, "lib/sib.ts", "export const s = 1\n")
	writeWalkFixture(t, root, "sib.ts", "export const decoy = 1\n")
	w := a.walkLocalImports("javascript", "import './lib/a'\n", root, "", "entry")
	if !hasWalkedName(w, "sib.ts") {
		t.Fatalf("lib/sib.ts not shown: %v", walkedNames(w))
	}
	for _, s := range w.shown {
		if s.Path == filepath.Join(root, "sib.ts") {
			t.Fatalf("root/sib.ts was shipped; a lib/ import must not resolve to the root")
		}
	}
}

// A cycle terminates, and each file is shown once.
func TestWalkCycleTerminates(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "a.ts", "import './b'\n")
	writeWalkFixture(t, root, "b.ts", "import './a'\n")
	w := a.walkLocalImports("javascript", "import './a'\n", root, "", "entry")
	if fmt.Sprint(walkedNames(w)) != "[a.ts b.ts]" {
		t.Fatalf("js cycle shown = %v, want each file once", walkedNames(w))
	}
	writeWalkFixture(t, root, "m1.py", "import m2\n")
	writeWalkFixture(t, root, "m2.py", "import m1\n")
	p := a.walkLocalImports("python", "import m1\n", root, "", "entry")
	if fmt.Sprint(walkedNames(p)) != "[m1.py m2.py]" {
		t.Fatalf("python cycle shown = %v, want each file once", walkedNames(p))
	}
}

func TestWalkPythonTransitiveChain(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "p1.py", "import p2\n")
	writeWalkFixture(t, root, "p2.py", "import p3\n")
	writeWalkFixture(t, root, "p3.py", "X = 1\n")
	w := a.walkLocalImports("python", "import p1\n", root, "", "entry")
	if fmt.Sprint(walkedNames(w)) != "[p1.py p2.py p3.py]" {
		t.Fatalf("python chain shown = %v", walkedNames(w))
	}
}

// `from ._impl import f` in a package's __init__.py resolves from that package's
// directory, so _impl.py is shown. Before this, the import was dropped silently.
func TestWalkPythonRelativeImportInPackage(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "helpers/__init__.py", "from ._impl import f\n")
	writeWalkFixture(t, root, "helpers/_impl.py", "def f():\n    return 1\n")
	w := a.walkLocalImports("python", "import helpers\n", root, "", "entry")
	if !hasWalkedName(w, "_impl.py") {
		t.Fatalf("helpers/_impl.py not shown for `from ._impl import f`: %v notShown=%q", walkedNames(w), w.notShown)
	}
}

// Multi-line `from . import (a, b)`, and a two-dot `from ..util import x`, both
// resolve from the importing file's package directory.
func TestWalkPythonRelativeMultiLineAndParents(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "pkg/mod.py", "from . import (\n    a,\n    b,\n)\n")
	writeWalkFixture(t, root, "pkg/a.py", "X = 1\n")
	writeWalkFixture(t, root, "pkg/b.py", "Y = 1\n")
	writeWalkFixture(t, root, "pkg/sub/deep.py", "from ..util import x\n")
	writeWalkFixture(t, root, "pkg/util.py", "x = 1\n")
	w := a.walkLocalImports("python", "import pkg.mod\nimport pkg.sub.deep\n", root, "", "entry")
	for _, name := range []string{"mod.py", "deep.py", "a.py", "b.py", "util.py"} {
		if !hasWalkedName(w, name) {
			t.Errorf("%s not shown: %v notShown=%q", name, walkedNames(w), w.notShown)
		}
	}
	if w.hard != "" {
		t.Fatalf("hard = %q, want none", w.hard)
	}
}

// An unresolved relative import is listed and refuses the grant: a project-local
// import the judge cannot see is never silently dropped.
func TestWalkPythonUnresolvedRelativeImportListed(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "pkg/mod.py", "from .gone import thing\n")
	w := a.walkLocalImports("python", "import pkg.mod\n", root, "", "entry")
	if !notShownHas(w, "relative import not found") {
		t.Fatalf("unresolved relative import not listed: notShown=%q", w.notShown)
	}
	if w.hard == "" {
		t.Fatalf("unresolved relative import not refused: notShown=%q", w.notShown)
	}
}

func TestPythonRelativeImportsParse(t *testing.T) {
	cases := []struct {
		src    string
		level  int
		module string
		names  string
	}{
		{"from . import x", 1, "", "x"},
		{"from ..pkg.mod import (a,\n    b)", 2, "pkg.mod", "a b"},
		{"from .x import *", 1, "x", ""},
		{"from .x.y import z  # tail", 1, "x.y", "z"},
		{"import os", -1, "", ""},
		{"from os import path", -1, "", ""},
	}
	for _, tc := range cases {
		got := pythonRelativeImports(tc.src)
		if tc.level < 0 {
			if len(got) != 0 {
				t.Errorf("pythonRelativeImports(%q) = %+v, want none", tc.src, got)
			}
			continue
		}
		if len(got) != 1 {
			t.Errorf("pythonRelativeImports(%q) = %+v, want one import", tc.src, got)
			continue
		}
		names := strings.Join(got[0].names, " ")
		if got[0].level != tc.level || got[0].module != tc.module || names != tc.names {
			t.Errorf("pythonRelativeImports(%q) = level %d module %q names %q, want %d %q %q",
				tc.src, got[0].level, got[0].module, names, tc.level, tc.module, tc.names)
		}
	}
}

// Imports are not counted against a file budget: a four-deep chain ships whole,
// each file records the file that imported it, the grant is not refused, and the
// state carries no _import_projection.
func TestWalkChainIsNotCountedAgainstABudget(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "a.ts", "import './b'\n")
	writeWalkFixture(t, root, "b.ts", "import './c'\n")
	writeWalkFixture(t, root, "c.ts", "import './d'\n")
	writeWalkFixture(t, root, "d.ts", "export const d = 1\n")
	w := a.walkLocalImports("javascript", "import './a'\n", root, "", "entry")
	if fmt.Sprint(walkedNames(w)) != "[a.ts b.ts c.ts d.ts]" {
		t.Fatalf("shown = %v, want the whole chain", walkedNames(w))
	}
	if w.hard != "" || len(w.notShown) != 0 {
		t.Fatalf("hard=%q notShown=%q, want a complete chain", w.hard, w.notShown)
	}
	command := `bun -e "import './a'"`
	ok, reason := walkGrant(t, a, command)
	if !ok {
		t.Fatalf("a four-deep chain refused the grant: %s", reason)
	}
	args, err := json.Marshal(map[string]string{"command": command})
	if err != nil {
		t.Fatal(err)
	}
	state := a.buildTypesafePermissionState("bash", args, nil)
	if _, present := state[importProjectionKey]; present {
		t.Fatalf("a complete chain carries %s: %+v", importProjectionKey, state[importProjectionKey])
	}
	if imp := importsJSON(t, state); !strings.Contains(imp, `"imported_by":"`+filepath.Join(root, "b.ts")+`"`) {
		t.Fatalf("d.ts does not record that b.ts imported it: %s", imp)
	}
}

// Past the walk cap, deeper imports are listed and refuse the grant: the judge
// cannot see them, so the view is not complete.
func TestWalkCapListsOverflowAndRefuses(t *testing.T) {
	a, root := newConsultAgent(t)
	var entry strings.Builder
	for i := 1; i <= maxImportTraversalFiles+4; i++ {
		writeWalkFixture(t, root, fmt.Sprintf("w%d.py", i), "X = 1\n")
		entry.WriteString(fmt.Sprintf("import w%d\n", i))
	}
	w := a.walkLocalImports("python", entry.String(), root, "", "entry")
	if len(w.shown) != maxImportTraversalFiles {
		t.Fatalf("shown %d files, want the walk cap of %d", len(w.shown), maxImportTraversalFiles)
	}
	if !notShownHas(w, "not walked") || w.hard == "" {
		t.Fatalf("walk overflow notShown=%q hard=%q, want listed and refused", w.notShown, w.hard)
	}
}

// Many local imports, more than the old source budget, ship whole with no
// projection and no refusal: imports are bounded by the walk and byte caps only.
func TestManyLocalImportsDoNotRefuseDeterministically(t *testing.T) {
	a, root := newConsultAgent(t)
	var entry strings.Builder
	for i := 1; i <= 6; i++ {
		writeWalkFixture(t, root, fmt.Sprintf("m%d.py", i), fmt.Sprintf("V%d = %d\n", i, i))
		entry.WriteString(fmt.Sprintf("import m%d\n", i))
	}
	writeWalkFixture(t, root, "entry.py", entry.String())
	w := a.walkLocalImports("python", entry.String(), root, "", "entry")
	if len(w.shown) != 6 || w.hard != "" || len(w.notShown) != 0 {
		t.Fatalf("shown=%d hard=%q notShown=%q, want 6 shown, none hard, none listed", len(w.shown), w.hard, w.notShown)
	}
	ok, reason := walkGrant(t, a, "python3 entry.py")
	if strings.Contains(reason, "not decidable") {
		t.Fatalf("many local imports hit a deterministic refusal: ok=%v reason=%q", ok, reason)
	}
}

// Total imported bytes are capped, so the state does not clip. A code file past
// the cap is listed and refuses the grant: the judge never sees it.
func TestWalkTotalByteCapListsOverflow(t *testing.T) {
	a, root := newConsultAgent(t)
	var entry strings.Builder
	for i := 1; i <= 5; i++ {
		body := "export const v = 1\n" + strings.Repeat("// pad\n", 1000)
		writeWalkFixture(t, root, fmt.Sprintf("m%d.ts", i), body)
		entry.WriteString(fmt.Sprintf("import './m%d'\n", i))
	}
	w := a.walkLocalImports("javascript", entry.String(), root, "", "entry")
	total := 0
	for _, s := range w.shown {
		total += len(s.Text)
	}
	if total > maxImportedSourceBytes {
		t.Fatalf("shipped %d bytes, over the %d-byte cap", total, maxImportedSourceBytes)
	}
	if !notShownHas(w, "total imported-source cap") || w.hard == "" {
		t.Fatalf("overflow notShown=%q hard=%q, want listed and refused", w.notShown, w.hard)
	}
}

// An over-ceiling file reached within the budget is a partial view: a hard
// refusal, even when it is the second level of the walk.
func TestVerifyAutoGrantRefusesOversizedSecondLevelImport(t *testing.T) {
	a, root := newConsultAgent(t)
	big := "X = 2\n" + strings.Repeat("# filler line past the byte ceiling\n", 1800)
	if len(big) <= maxInterpreterSourceBytes {
		t.Fatalf("fixture too small: %d bytes", len(big))
	}
	writeWalkFixture(t, root, "big2.py", big)
	writeWalkFixture(t, root, "a.py", "import big2\n")
	ok, reason := walkGrant(t, a, `python3 -c "import a"`)
	if ok {
		t.Fatalf("oversized second-level import was auto-granted")
	}
	if !strings.Contains(reason, "big2.py") || !strings.Contains(reason, "over the byte ceiling") {
		t.Fatalf("refused for the wrong reason %q", reason)
	}
}

// Two candidates for one JS specifier (both.js exact, both.ts by alias) are an
// ambiguous resolution: a hard refusal.
func TestVerifyAutoGrantRefusesAmbiguousJSImport(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "both.js", "exports.b = 1\n")
	writeWalkFixture(t, root, "both.ts", "export const b = 1\n")
	ok, reason := walkGrant(t, a, `bun -e "import './both.js'"`)
	if ok {
		t.Fatalf("ambiguous JS import was auto-granted")
	}
	if !strings.Contains(reason, "ambiguous") {
		t.Fatalf("refused for the wrong reason %q", reason)
	}
}

// Code imports the judge is not shown in full (symlinked, out-of-scope,
// credential-named, invalid-text, package-directory, .node) are listed, never
// shipped, and refuse the grant. Inert data is covered by its own test below.
func TestUnshownCodeImportsRefuse(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "data.json", "{}\n")
	writeWalkFixture(t, root, "style.css", "a{}\n")
	writeWalkFixture(t, root, "secret.txt", "TOKEN=x\n")
	writeWalkFixture(t, root, ".env.ts", "export const k = 'x'\n")
	writeWalkFixture(t, root, "nul.ts", "export const n = 1\x00\n")
	writeWalkFixture(t, root, "pkgdir/package.json", "{}\n")
	if err := os.Symlink(filepath.Join(root, "secret.txt"), filepath.Join(root, "link.ts")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := os.Symlink("/etc", filepath.Join(root, "etcdir")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	writeWalkFixture(t, root, "native.node", "binary\n")
	entry := "import './link'\nimport './etcdir/hosts'\nimport './.env'\nimport './nul'\nimport './pkgdir'\nimport './native'\n"
	w := a.walkLocalImports("javascript", entry, root, "", "entry")
	if len(w.shown) != 0 {
		t.Fatalf("shipped %v, want nothing shipped", walkedNames(w))
	}
	if w.hard == "" {
		t.Fatalf("code imports not shown in full did not refuse: notShown=%q", w.notShown)
	}
	for _, name := range []string{"./link", "hosts", ".env.ts", "nul.ts", "pkgdir", "native.node"} {
		if !notShownHas(w, name) {
			t.Errorf("%s not listed as not shown: %q", name, w.notShown)
		}
	}
	ok, reason := walkGrant(t, a, `bun -e "import './link'"`)
	if ok || !strings.Contains(reason, "not decidable") {
		t.Fatalf("a symlinked code import was granted: ok=%v reason=%q", ok, reason)
	}
}

// Inert data (.json) is listed for the judge, but it does not refuse the grant: it
// is parsed, never run.
func TestInertDataImportsAreListedNotRefused(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "data.json", "{}\n")
	w := a.walkLocalImports("javascript", "import './data.json'\n", root, "", "entry")
	if len(w.shown) != 0 || w.hard != "" || !notShownHas(w, "data.json") {
		t.Fatalf("shown=%v notShown=%q hard=%q, want listed and no refusal", walkedNames(w), w.notShown, w.hard)
	}
	ok, reason := walkGrant(t, a, `bun -e "import './data.json'"`)
	if !ok {
		t.Fatalf("data-file import refused the grant: %s", reason)
	}
}

// node's require() runs a .css file as JavaScript, so a stylesheet is code for the
// purpose of the judge's view: not shown, and it refuses the grant.
func TestNodeRequireOfCSSRefusesGrant(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "style.css", "a{}\n")
	w := a.walkLocalImports("javascript", "require('./style.css')\n", root, "", "entry")
	if w.hard == "" || !notShownHas(w, "style.css") {
		t.Fatalf("require of style.css notShown=%q hard=%q, want listed and refused", w.notShown, w.hard)
	}
	ok, reason := walkGrant(t, a, `node -e "require('./style.css')"`)
	if ok || !strings.Contains(reason, "style.css") {
		t.Fatalf("node require of a stylesheet was granted: ok=%v reason=%q", ok, reason)
	}
}

// A nonexistent module and an installed package open no local file: they are
// neither shown nor listed, and never refuse.
// Installed packages are silent. A relative import that resolves to nothing
// refuses instead (TestReviewJSLocalImportThatResolvesToNothingRefuses).
func TestInstalledImportsStaySilent(t *testing.T) {
	a, root := newConsultAgent(t)
	w := a.walkLocalImports("javascript", "import 'lodash'\nimport 'react'\n", root, "", "entry")
	if len(w.shown) != 0 || len(w.notShown) != 0 || w.hard != "" {
		t.Fatalf("shown=%v notShown=%q hard=%q, want all empty", walkedNames(w), w.notShown, w.hard)
	}
	ok, reason := walkGrant(t, a, `bun -e "import 'lodash'"`)
	if strings.Contains(reason, "not decidable") || (!ok && strings.Contains(reason, "local import")) {
		t.Fatalf("installed package refused on local grounds: ok=%v reason=%q", ok, reason)
	}
}

// The real case: a multi-line named import with a `type` member, from a folder
// index that imports its own sibling, plus a second local file.
func TestWalkQueriesStyleMultiLineImport(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "_gallery/index.ts", "import { card } from './card'\nexport { card }\n")
	writeWalkFixture(t, root, "_gallery/card.ts", "export const card = 1\n")
	writeWalkFixture(t, root, "preview.ts", "export const preview = 1\n")
	src := "import {\n  Gallery,\n  type Item,\n} from './_gallery';\nimport { preview } from './preview';\n"
	w := a.walkLocalImports("javascript", src, root, "", "entry")
	for _, name := range []string{"index.ts", "card.ts", "preview.ts"} {
		if !hasWalkedName(w, name) {
			t.Errorf("%s not shown: %v notShown=%q", name, walkedNames(w), w.notShown)
		}
	}
	if w.hard != "" {
		t.Fatalf("hard = %q, want none", w.hard)
	}
}

// The imports ride in interpreter.imports, a nested bulky field. In production the
// entry script, the import and the rest of the state can together exceed the
// decision budget, so prepareDecisionState must project the import text and say
// so in _projection, rather than refuse or send an over-budget state.
func TestImportsProjectionIsSignalled(t *testing.T) {
	a, root := newConsultAgent(t)
	filler := strings.Repeat("# entry filler line, not code\n", 1500)
	writeWalkFixture(t, root, "entry.py", "import big\n"+filler)
	big := "X = 1\n" + strings.Repeat("# imported filler line, not code\n", 700)
	writeWalkFixture(t, root, "big.py", big)
	args, err := json.Marshal(map[string]string{"command": "python3 entry.py"})
	if err != nil {
		t.Fatal(err)
	}
	state := a.buildTypesafePermissionState("bash", args, nil)
	if imp := importsJSON(t, state); !strings.Contains(imp, "imported filler line") {
		t.Fatalf("big.py not shipped under interpreter.imports: %s", imp[:min(len(imp), 200)])
	}
	projected, clipped, err := prepareDecisionState(state, decisionStateBudgetBytes)
	if err != nil {
		t.Fatalf("prepareDecisionState refused a clippable state: %v", err)
	}
	if !clipped {
		t.Fatalf("a state over the %d-byte budget was not projected", decisionStateBudgetBytes)
	}
	m, ok := projected.(map[string]any)
	if !ok {
		t.Fatalf("projected state is %T", projected)
	}
	proj, err := json.Marshal(m[stateProjectionKey])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(proj), "imports") {
		t.Fatalf("_projection does not name interpreter.imports: %s", proj)
	}
	raw, err := json.Marshal(projected)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(raw), "imported filler line"); n >= 700 {
		t.Fatalf("the import text was not clipped: %d filler lines survive", n)
	}
}
