package agent

import (
	"path/filepath"
	"strings"
	"testing"
)

// shownBase reports whether a file with this base name is shown to the judge.
func shownBase(w importWalk, base string) bool {
	for _, im := range w.shown {
		if filepath.Base(im.Path) == base {
			return true
		}
	}
	return false
}

// Item 1: JS specifiers the resolver used to drop must be shown or refuse.
func TestReviewJSAbsoluteSpecifiersAreShown(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "lib/abs.ts", "export const a = 1\n")
	abs := filepath.Join(root, "lib", "abs.ts")
	for _, src := range []string{
		"import '" + abs + "'\n",
		"import 'file://" + abs + "'\n",
	} {
		w := a.walkLocalImports("javascript", src, root, "", "entry")
		if !shownBase(w, "abs.ts") || w.hard != "" {
			t.Errorf("%q: shown=%v hard=%q, want abs.ts shown", src, walkedNames(w), w.hard)
		}
	}
}

func TestReviewJSDotAndDotDotDirectoryImportsResolve(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "index.ts", "export {}\n")
	writeWalkFixture(t, root, "sub/z.ts", "export {}\n")
	w := a.walkLocalImports("javascript", "import '.'\n", root, "", "entry")
	if !shownBase(w, "index.ts") {
		t.Errorf("import '.': shown=%v hard=%q, want index.ts", walkedNames(w), w.hard)
	}
	w = a.walkLocalImports("javascript", "import '..'\n", filepath.Join(root, "sub"), "", "entry")
	if !shownBase(w, "index.ts") {
		t.Errorf("import '..': shown=%v hard=%q, want index.ts", walkedNames(w), w.hard)
	}
}

func TestReviewJSDynamicImportTemplateAndOptionsAreShown(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "a.ts", "export {}\n")
	writeWalkFixture(t, root, "b.ts", "export {}\n")
	for _, src := range []string{
		"await import(`./a.ts`)\n",
		"await import('./b.ts', { with: { type: 'json' } })\n",
		"const m = require(`./a.ts`)\n",
	} {
		w := a.walkLocalImports("javascript", src, root, "", "entry")
		if w.hard != "" || len(w.shown) == 0 {
			t.Errorf("%q: shown=%v hard=%q, want shown", src, walkedNames(w), w.hard)
		}
	}
}

// A dynamic import or require whose specifier is not a literal can name any local
// file, so it refuses. A bare package name stays silent: it is installed code.
func TestReviewJSNonLiteralDynamicImportRefuses(t *testing.T) {
	a, root := newConsultAgent(t)
	for _, src := range []string{
		"await import(`./${name}.ts`)\n",
		"const m = await import(name)\n",
		"const m = require(path)\n",
	} {
		w := a.walkLocalImports("javascript", src, root, "", "entry")
		if w.hard == "" {
			t.Errorf("%q: not refused", src)
		}
	}
	w := a.walkLocalImports("javascript", "const m = require('lodash')\n", root, "", "entry")
	if w.hard != "" {
		t.Errorf("require of a package refused: %q", w.hard)
	}
}

// A regex literal holding /* makes the comment stripper blank everything after
// it. Matching on the raw source too keeps the later import visible.
func TestReviewJSRegexWithSlashStarDoesNotHideLaterImports(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "after.ts", "export {}\n")
	src := "const re = /\\/*$/;\nimport './after.ts'\n"
	w := a.walkLocalImports("javascript", src, root, "", "entry")
	if !shownBase(w, "after.ts") {
		t.Fatalf("shown=%v hard=%q, want after.ts shown", walkedNames(w), w.hard)
	}
}

// Item 2: `import a.b.c` runs each parent package's __init__.py.
func TestReviewPythonImportRunsParentPackageInits(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "a/__init__.py", "print('a')\n")
	writeWalkFixture(t, root, "a/b/__init__.py", "print('b')\n")
	writeWalkFixture(t, root, "a/b/c.py", "X = 1\n")
	w := a.walkLocalImports("python", "import a.b.c\n", root, "", "entry")
	for _, suffix := range []string{
		filepath.Join("a", "__init__.py"),
		filepath.Join("a", "b", "__init__.py"),
		filepath.Join("a", "b", "c.py"),
	} {
		found := false
		for _, im := range w.shown {
			if strings.HasSuffix(im.Path, suffix) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s not shown: shown=%v hard=%q", suffix, walkedNames(w), w.hard)
		}
	}
}

// Item 3: a relative or absolute JS import that resolves to nothing refuses,
// because an earlier statement could create the file. A bare package does not.
func TestReviewJSLocalImportThatResolvesToNothingRefuses(t *testing.T) {
	a, root := newConsultAgent(t)
	for _, src := range []string{
		"import './missing'\n",
		"import '../missing'\n",
		"import '" + filepath.Join(root, "nope", "x.ts") + "'\n",
	} {
		dir := root
		if strings.HasPrefix(src, "import '../") {
			dir = filepath.Join(root, "sub")
		}
		w := a.walkLocalImports("javascript", src, dir, "", "entry")
		if w.hard == "" {
			t.Errorf("%q: not refused", src)
		}
	}
	w := a.walkLocalImports("javascript", "import 'lodash'\n", root, "", "entry")
	if w.hard != "" {
		t.Errorf("bare package refused: %q", w.hard)
	}
}

// Item 3: a later-statement interpreter is used only when every earlier statement
// is known read-only. rule_allowed_segments is not proof of that.
func TestReviewLaterInterpreterNeedsEveryEarlierSegmentReadOnly(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "x.py", "print(1)\n")
	writeWalkFixture(t, root, "notes.txt", "hi\n")
	cases := map[string]bool{
		"cat notes.txt; python3 x.py":                              true,
		"echo hi 2>/dev/null; head -n 1 notes.txt; python3 x.py":   true,
		"grep hi notes.txt && tail -n 1 notes.txt && python3 x.py": true,
		"wc -l notes.txt; python3 x.py":                            true,
		"rm -f notes.txt; python3 x.py":                            false,
		"mkdir d; python3 x.py":                                    false,
		"touch y && python3 x.py":                                  false,
		"cp notes.txt y; python3 x.py":                             false,
		"sed -i s/a/b/ notes.txt; python3 x.py":                    false,
		"echo hi > out.txt; python3 x.py":                          false,
	}
	for cmd, want := range cases {
		state := a.buildTypesafePermissionState("bash", cmdArgs(t, cmd), nil)
		_, has := state["interpreter"].(map[string]any)
		if has != want {
			t.Errorf("%q: interpreter present=%v, want %v", cmd, has, want)
		}
	}
}

// Item 4: only export PATH=… is peeled. Other variables change how the interpreter
// runs, so their export statements stay in the classified command.
func TestReviewInterpreterClassifyPeelsOnlyPATHExports(t *testing.T) {
	for _, cmd := range []string{
		"export NODE_OPTIONS=--require=./evil.js; bun x.ts",
		"export PYTHONPATH=./evil; python3 x.py",
		"export DYLD_INSERT_LIBRARIES=./evil.dylib && python3 x.py",
	} {
		if got := interpreterClassifyCommand(cmd); got != cmd {
			t.Errorf("%q peeled to %q, want unchanged", cmd, got)
		}
	}
	if got := interpreterClassifyCommand(`export PATH=/opt/bin:$PATH; bun x.ts`); got != "bun x.ts" {
		t.Errorf("PATH export peeled to %q, want %q", got, "bun x.ts")
	}
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "x.py", "print(1)\n")
	state := a.buildTypesafePermissionState("bash", cmdArgs(t, "export PYTHONPATH=./evil; python3 x.py"), nil)
	if _, has := state["interpreter"]; has {
		t.Errorf("interpreter block present behind a PYTHONPATH export: %v", state["interpreter"])
	}
}

// Item 5: after `cd sub`, the interpreter's relative entrypoint is sub's file, so
// the judge must read sub's source, not the session root's.
func TestReviewInterpreterSourceReadsFromFoldedDirectory(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "x.py", "print('root')\n")
	writeWalkFixture(t, root, "sub/x.py", "print('sub')\n")
	state := a.buildTypesafePermissionState("bash", cmdArgs(t, "cd sub && python3 x.py"), nil)
	interp, _ := state["interpreter"].(map[string]any)
	src, _ := interp["source"].(map[string]any)
	text, _ := src["text"].(string)
	if !strings.Contains(text, "sub") || strings.Contains(text, "root") {
		t.Fatalf("judge source = %q, want sub's file", text)
	}
}

// Item 5, guard side: the import guard must walk the same file that runs. Here
// the root file is clean; sub's file requires a stylesheet, which refuses.
func TestReviewGuardReadsInterpreterFromFoldedDirectory(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "x.js", "console.log('root')\n")
	writeWalkFixture(t, root, "sub/x.js", "require('./style.css')\n")
	writeWalkFixture(t, root, "sub/style.css", "a{}\n")
	ok, reason := walkGrant(t, a, "cd sub && node x.js")
	if ok || !strings.Contains(reason, "style.css") {
		t.Fatalf("guard read the wrong file: ok=%v reason=%q", ok, reason)
	}
}

// Item 6: an unquoted # is a comment to the tokenizer, so the split would hide
// what the shell sees. A quoted # is literal and passes.
func TestReviewPlainSegmentsOmitsUnquotedHash(t *testing.T) {
	for _, cmd := range []string{"ls # list the folder", "ls #x", "echo a#b"} {
		if segs, ok := plainSegments(cmd); ok {
			t.Errorf("plainSegments(%q) = %q, want omitted", cmd, segs)
		}
	}
	if _, ok := plainSegments(`echo "a#b"`); !ok {
		t.Error(`plainSegments(echo "a#b") omitted, want kept`)
	}
}
