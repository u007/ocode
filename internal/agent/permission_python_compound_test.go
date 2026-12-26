package agent

import "testing"

// An import after a compound statement's colon is a real import: it is shown like
// a statement-start import, so the judge sees the file the run would load.
func TestPythonImportsAfterCompoundColonAreShown(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "helper.py", "X = 1\n")
	for _, src := range []string{
		"import helper\n",
		"if True: import helper\n",
		"try: from helper import X\nexcept ImportError: pass\n",
		"def f(): import helper\n",
		"for i in [1]: import helper\n",
		"with open('x') as f: import helper\n",
		"class A: from helper import X\n",
	} {
		w := a.walkLocalImports("python", src, root, "", "(test)")
		if w.hard != "" || !hasWalkedName(w, "helper.py") {
			t.Errorf("%q: shown %v, hard %q; want helper.py shown", src, walkedNames(w), w.hard)
		}
	}
}

// A dynamic import loads a module chosen at run time, so the imports cannot be
// shown and the grant refuses. A method named eval or import_module on an object
// is not a call to the builtin and stays allowed.
func TestPythonDynamicImportsRefuse(t *testing.T) {
	a, root := newConsultAgent(t)
	writeWalkFixture(t, root, "helper.py", "X = 1\n")
	for _, src := range []string{
		"__import__('helper')\n",
		"import importlib\nimportlib.import_module('helper')\n",
		"from importlib import import_module\nimport_module('helper')\n",
		"exec('import helper')\n",
		"eval('__import__(\"helper\")')\n",
		"if True: __import__('helper')\n",
	} {
		w := a.walkLocalImports("python", src, root, "", "(test)")
		if w.hard == "" {
			t.Errorf("%q: allowed (shown %v), want refusal", src, walkedNames(w))
		}
	}
	w := a.walkLocalImports("python", "import helper\nmodel.eval()\n", root, "", "(test)")
	if w.hard != "" {
		t.Errorf("model.eval() refused: %q, want allowed", w.hard)
	}
}
