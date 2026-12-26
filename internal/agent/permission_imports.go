package agent

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/u007/ocode/internal/redact"
)

// maxImportTraversalFiles bounds the transitive walk. Local imports past it are
// listed as not shown, never walked.
const maxImportTraversalFiles = 32

// maxImportedSourceBytes caps the total source of the local imports shipped to
// the judge, so the import view cannot push the decision state into projection.
// A file that does not fit whole is listed as not shown.
const maxImportedSourceBytes = 24 * 1024

// importProjectionKey is the top-level state field that lists the local imports
// the judge was NOT shown. It mirrors stateProjectionKey: structured, top-level,
// and visible to the judge, so a partial import view is never mistaken for a
// complete one. Its presence does not refuse a grant on its own.
const importProjectionKey = "_import_projection"

// judgeImport is one local module shipped under interpreter.imports: its text and
// the file that imported it (the interpreter source's label for a direct import).
type judgeImport struct {
	executedScriptContext
	importedBy string
}

// importWalk is what the judge is shown of a command's local imports. It is the
// one result both the state builder and verifyAutoGrant read, so the two cannot
// diverge.
//   - shown: files in breadth-first order, within maxImportedSourceBytes.
//   - notShown: "name: reason" for every existing local import the judge is not
//     shown in full, inert data included. Listed in _import_projection.
//   - hard: the first omission that refuses the grant: any not-shown CODE import,
//     an over-ceiling file, or an ambiguous JS resolution. Empty when every
//     existing code import is shown in full (inert data alone never sets it).
type importWalk struct {
	shown    []judgeImport
	notShown []string
	hard     string
}

// importResolution is what one import statement resolved to: the files the
// runtime would load, the existing local imports that cannot be shown, and a
// hard refusal when the resolution is ambiguous. An import that resolves to
// nothing that exists (an installed package, a missing module) is the zero
// value: it opens no local file, so it is neither shown nor listed.
type importResolution struct {
	paths    []string
	notShown []string
	hard     string
}

// inertDataExts are local imports that are data, not code: a JSON file is parsed,
// never run, so it is listed for the judge without refusing the grant. A stylesheet
// is not inert: node's require() runs .css as JavaScript, so it refuses like code.
var inertDataExts = map[string]bool{".json": true}

// omitted is one existing local import the judge is not shown in full. It is
// always listed. It also refuses the grant unless it is inert data.
func omitted(reason string, inert bool) importResolution {
	r := importResolution{notShown: []string{reason}}
	if !inert {
		r.hard = reason
	}
	return r
}

// mergeResolution appends src to dst.
func mergeResolution(dst, src importResolution) importResolution {
	dst.paths = append(dst.paths, src.paths...)
	dst.notShown = append(dst.notShown, src.notShown...)
	if dst.hard == "" {
		dst.hard = src.hard
	}
	return dst
}

// walkLocalImports returns the local modules an inline, heredoc or script-file
// interpreter source IMPORTS from the project. The judge state ships them under
// interpreter.imports, each with the file that imported it. baseDir is where
// absolute and JS-relative specifiers resolve (see interpreterImportBase).
//
// Why it exists: a module import runs that module's top-level code, so it is the
// imported FILE's calls — not the import statement — that a permission judge
// must weigh. Without the source, `python3 -c "import helper"` was an opaque
// import: the TypeSafe judge has no read_file tool, so it could only name
// truncated_or_unknown and defer, and the chat judge was told to treat an
// "unresolved import" the same way. Shipping the source instead lets both
// judges decide the question that actually matters — where the call GOES. measured
// 2026-10-28: a bare `import playwright` scored allow at 0.34-0.40 against the
// 0.80 floor purely because the name looked network-y.
//
// Scope and limits:
//   - Only the languages whose module syntax we can resolve reliably today:
//     python (import / from-import, and a package's relative imports) and
//     javascript (import, export-from, import(), require(), with only ./ and ../
//     specifiers). Other languages return nothing and keep the pre-existing
//     behaviour.
//   - Transitive and breadth-first. Imports are not executed scripts, so they do
//     not count against max_context_sources; the walk is bounded by
//     maxImportTraversalFiles and maxImportedSourceBytes instead. A JS file
//     resolves its specifiers from its own directory; python's absolute imports
//     resolve from the base; a python relative import resolves from the importing
//     file's package directory.
//   - Only modules that resolve to a regular file inside the allowed scope
//     (resolveCustomScript applies the same containment check as a command's
//     script operand). An installed package resolves to nothing and therefore
//     stays inert, which is the point: importing it opens no connection.
//   - Credential-bearing files are never shipped (isSecretMaterialPath /
//     redact.IsSensitiveFile), same as every other judge-facing source.
//   - Two outcomes. A hard refusal (verifyAutoGrant) is set for every existing
//     local CODE import the judge is not shown in full: over the byte ceiling, past
//     the byte or walk cap, credential-named, a symlink, outside the allowed roots,
//     unreadable or not text, a package directory, an unresolved relative import,
//     an ambiguous JS specifier, or a .node module. Inert data (.json) is
//     listed in _import_projection without refusing. Installed packages and missing
//     modules are silent.
//
// The shipped view allows or denies nothing by itself; the refusal is
// verifyAutoGrant's, read from the same walk.
func (a *Agent) walkLocalImports(language, source, baseDir, skip, importer string) importWalk {
	var w importWalk
	if source == "" || baseDir == "" || (language != "python" && language != "javascript") {
		return w
	}
	// omit records a local import the judge is not shown in full. It is always
	// listed; the first such omission also refuses the grant.
	omit := func(reason string) {
		w.notShown = append(w.notShown, reason)
		if w.hard == "" {
			w.hard = reason
		}
	}
	// pending is one shown file's text. dir is where its absolute/relative JS
	// specifiers resolve (python: baseDir). pkgDir is the directory a python
	// relative import (from . import x) resolves from: the file's own directory,
	// and empty for the entry, which has no package. from labels the file for
	// imported_by.
	type pending struct{ text, dir, pkgDir, from string }
	queue := []pending{{text: source, dir: baseDir, from: importer}}
	visited := make(map[string]bool)
	if skip != "" {
		visited[skip] = true
	}
	walked, bytes := 0, 0
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, res := range a.directImportResolutions(language, cur.text, cur.dir, cur.pkgDir) {
			w.notShown = append(w.notShown, res.notShown...)
			if w.hard == "" {
				w.hard = res.hard
			}
			for _, path := range res.paths {
				if visited[path] {
					continue
				}
				visited[path] = true
				walked++
				if walked > maxImportTraversalFiles {
					omit(fmt.Sprintf("%s: not walked (more than %d local imports)", filepath.Base(path), maxImportTraversalFiles))
					continue
				}
				ctx, reason := a.loadLocalImport(path)
				if reason != "" {
					omit(reason)
					continue
				}
				// An over-ceiling file is only partly visible, so it refuses even when the
				// byte cap below also leaves it unshipped.
				if ctx.Truncated && w.hard == "" {
					w.hard = filepath.Base(path) + " is over the byte ceiling (only its first part can be seen)"
				}
				if bytes+len(ctx.Text) > maxImportedSourceBytes {
					omit(filepath.Base(path) + ": over the total imported-source cap")
					continue
				}
				bytes += len(ctx.Text)
				w.shown = append(w.shown, judgeImport{executedScriptContext: ctx, importedBy: cur.from})
				dir := filepath.Dir(path)
				if language == "python" {
					dir = baseDir
				}
				queue = append(queue, pending{text: ctx.Text, dir: dir, pkgDir: filepath.Dir(path), from: ctx.Path})
			}
		}
	}
	w.notShown = dedupeStrings(w.notShown)
	return w
}

// dedupeStrings keeps the first occurrence of each string, in order.
func dedupeStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// directImportResolutions resolves every import in text, in source order. dir
// is where absolute module names and JS specifiers resolve. pkgDir is set only
// for an imported file (never the entry): python's relative imports resolve from
// it, one dot is its directory and each extra dot one parent.
func (a *Agent) directImportResolutions(language, text, dir, pkgDir string) []importResolution {
	var out []importResolution
	switch language {
	case "python":
		if pythonDynamicImportIn(text) {
			out = append(out, omitted("a dynamic import (__import__, import_module, exec or eval) can load any file", false))
		}
		for _, module := range pythonImportedModules(text) {
			out = append(out, a.resolveImportedModule(module, dir))
		}
		if pkgDir != "" {
			for _, imp := range pythonRelativeImports(text) {
				out = append(out, a.resolvePythonRelative(imp, pkgDir))
			}
		}
	case "javascript":
		for _, spec := range jsImportedSpecifiers(text) {
			out = append(out, a.resolveImportedJSModule(spec, dir))
		}
		for _, call := range jsNonLiteralCalls(text) {
			out = append(out, omitted(call+": a dynamic import or require with a non-literal specifier can load any file", false))
		}
	}
	return out
}

// loadLocalImport reads one resolved local file for the judge. On success ctx
// carries the text to show; for an oversized file that is the prefix, with
// Truncated set, and the walk turns that into a hard refusal. A non-empty reason
// means the file cannot be shown at all, and it is listed as not shown.
func (a *Agent) loadLocalImport(path string) (executedScriptContext, string) {
	base := filepath.Base(path)
	// The judge is an LLM: never ship a credential-bearing file into its prompt.
	if redact.IsSensitiveFile(path) || isSecretMaterialPath(path) {
		return executedScriptContext{}, base + ": a credential-bearing file (never shipped)"
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return executedScriptContext{}, base + ": unreadable"
	}
	full := string(data)
	content := full
	truncated := false
	if len(content) > maxInterpreterSourceBytes {
		content = content[:maxInterpreterSourceBytes]
		truncated = true
	}
	if !isValidTextContent(content) {
		return executedScriptContext{}, base + ": not valid text"
	}
	clean, valid := sanitizeSource(content)
	if !valid {
		return executedScriptContext{}, base + ": not valid text"
	}
	ctx := executedScriptContext{
		Path:       path,
		Text:       clean,
		SHA256:     hashBytes([]byte(clean)),
		TotalLines: strings.Count(full, "\n") + 1,
		Truncated:  truncated,
	}
	return ctx, ""
}

// judgeImportView is the import view for an interpreter command: the one the
// state builder ships and verifyAutoGrant refuses on.
func (a *Agent) judgeImportView(ie *InterpreterExec, source, judgeCwd string) importWalk {
	// The walk records files by their resolved path, so the entry is skipped by
	// that same resolved path. Comparing the raw entry would ship it twice under a
	// symlinked directory (macOS /var -> /private/var).
	skip, importer := "", "(inline interpreter source)"
	if entry := a.interpreterEntryPath(ie, judgeCwd); entry != "" {
		skip = a.resolveCustomScript(entry)
		importer = entry
	}
	return a.walkLocalImports(ie.Language, source, a.interpreterImportBase(ie, judgeCwd), skip, importer)
}

// showableLocalFile returns the absolute path of an existing local file the judge
// can be shown in full, or the reason it cannot be. A symlink is refused on its
// own leaf, and the scope check resolves parent symlinks, so a symlinked
// directory cannot reach outside the roots either.
func (a *Agent) showableLocalFile(cand string) (string, string) {
	base := filepath.Base(cand)
	info, err := os.Lstat(cand)
	if err != nil {
		return "", base + ": unreadable"
	}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		return "", base + ": a symlink (not shown)"
	case !info.Mode().IsRegular():
		return "", base + ": not a regular file"
	}
	path := a.resolveCustomScript(cand)
	if path == "" {
		return "", base + ": outside the allowed roots"
	}
	return path, ""
}

// truncatedImportedModuleReason is verifyAutoGrant's guard for local imports. It
// rebuilds the judge's view of the command (same cd fold, same peeled
// classification, same base directory) and refuses when that view is partial for
// any local CODE import: over the byte ceiling, past a cap, credential-named,
// symlinked, out of scope, unreadable, a package directory, an unresolved relative
// import, an ambiguous or .node import. Only inert data (.json) stays
// advisory, listed in _import_projection.
func (a *Agent) truncatedImportedModuleReason(command string) string {
	if command == "" {
		return ""
	}
	judgeCmd, judgeCwd := command, a.effectiveWorkDir()
	if folded, newCwd, ok := a.foldJudgeCwd(command); ok {
		judgeCmd, judgeCwd = folded, newCwd
	}
	// Checked on the peeled line, so only a lone export PATH= peel is exempt.
	if reason := envRefusal(interpreterClassifyCommand(judgeCmd), a.effectiveWorkDir(), a.Permissions().AllowedRoots()); reason != "" {
		return reason
	}
	ie, _, ok := judgeInterpreterSegment(interpreterClassifyCommand(judgeCmd), judgeCwd)
	if !ok {
		return ""
	}
	if ie.SourceMode == "remote" {
		return ""
	}
	source, _, _, ok := a.acquireInterpreterSource(ie, judgeCwd)
	if !ok || source == "" {
		return ""
	}
	view := a.judgeImportView(ie, source, judgeCwd)
	if view.hard != "" {
		return "a local import is not decidable from the judge's view (" + view.hard + ") — partial content cannot be auto-granted"
	}
	return ""
}

// resolveImportedModule maps a dotted module name to the files python would load
// for it from workDir: <name>.py and <name>/__init__.py. A candidate that does
// not exist resolves to nothing. A candidate that exists but cannot be shown in
// full (a symlink, not a regular file, outside the allowed roots) is a refusal:
// the judge would otherwise decide without knowing the module exists.
func (a *Agent) resolveImportedModule(module, workDir string) importResolution {
	parts := strings.Split(module, ".")
	for _, p := range parts {
		if !isPythonIdentifier(p) {
			return importResolution{}
		}
	}
	rel := filepath.Join(parts...)
	var res importResolution
	// Importing a.b.c runs a/__init__.py and a/b/__init__.py first, so each parent
	// package is code the import runs.
	for i := 1; i < len(parts); i++ {
		res = mergeResolution(res, a.resolveLocalFile(filepath.Join(workDir, filepath.Join(parts[:i]...), "__init__.py")))
	}
	for _, cand := range []string{filepath.Join(workDir, rel+".py"), filepath.Join(workDir, rel, "__init__.py")} {
		res = mergeResolution(res, a.resolveLocalFile(cand))
	}
	return res
}

// resolveLocalFile resolves one candidate path. One that does not exist is the
// zero value. One that exists is shown, or listed as not shown.
func (a *Agent) resolveLocalFile(cand string) importResolution {
	if _, err := os.Lstat(cand); err != nil {
		return importResolution{}
	}
	path, refuse := a.showableLocalFile(cand)
	if refuse != "" {
		return omitted(refuse, false)
	}
	return importResolution{paths: []string{path}}
}

// resolvePythonRelative resolves one `from <dots><module> import <names>` from
// the importing file's package directory: one dot is pkgDir, each extra dot one
// parent. A module is looked up as a dotted name below that directory, and each
// imported name may be a submodule of it. `from . import x` also loads the
// package's own __init__.py. A relative import that finds no file at all is
// listed as not shown, because a project-local import that does not resolve is
// something the judge must know about.
func (a *Agent) resolvePythonRelative(imp pyRelativeImport, pkgDir string) importResolution {
	base := pkgDir
	for i := 1; i < imp.level; i++ {
		base = filepath.Dir(base)
	}
	label := strings.Repeat(".", imp.level) + imp.module
	var res importResolution
	found := false
	add := func(r importResolution) {
		if len(r.paths) > 0 || len(r.notShown) > 0 || r.hard != "" {
			found = true
		}
		res = mergeResolution(res, r)
	}
	if imp.module != "" {
		add(a.resolveImportedModule(imp.module, base))
		for _, n := range imp.names {
			add(a.resolveImportedModule(imp.module+"."+n, base))
		}
	} else {
		add(a.resolveLocalFile(filepath.Join(base, "__init__.py")))
		for _, n := range imp.names {
			add(a.resolveImportedModule(n, base))
		}
	}
	if !found {
		res = mergeResolution(res, omitted(label+": relative import not found", false))
	}
	return res
}

// pythonImportedModules extracts the dotted module names a python source imports.
//
// Heuristic by design, and it fails harmless: a false POSITIVE only offers a
// candidate path that must still resolve to a real in-scope file to be shipped,
// and a false NEGATIVE leaves the module unsent (the pre-existing deferral).
// Triple-quoted bodies and line comments are stripped first so prose that
// mentions "import os" is not read as code.
func pythonImportedModules(source string) []string {
	if source == "" {
		return nil
	}
	// ';' separates statements on a -c one-liner ("import playwright, sys; print(…)");
	// splitting first keeps the second statement from being read as an imported name.
	src := strings.ReplaceAll(stripPythonTripleQuotedBodies(source), ";", "\n")
	seen := make(map[string]bool)
	var mods []string
	add := func(name string) {
		name = strings.TrimSpace(name)
		name = strings.TrimSuffix(name, "\\")
		if name == "" || strings.HasPrefix(name, ".") || seen[name] {
			return
		}
		seen[name] = true
		mods = append(mods, name)
	}
	for _, raw := range strings.Split(src, "\n") {
		line := stripPythonCompoundHeaders(strings.TrimSpace(stripPythonLineComment(raw)))
		if line == "" {
			continue
		}
		if rest, ok := cutPythonKeyword(line, "import"); ok {
			for _, item := range strings.Split(rest, ",") {
				fields := strings.Fields(item)
				if len(fields) == 0 {
					continue
				}
				add(fields[0])
			}
			continue
		}
		rest, ok := cutPythonKeyword(line, "from")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		module := fields[0]
		add(module)
		// "from a.b import c" may import the SUBMODULE a.b.c; resolveImportedModule
		// only returns something when that file actually exists.
		if len(fields) >= 3 && fields[1] == "import" && !strings.HasPrefix(module, ".") {
			names := strings.Trim(strings.Join(fields[2:], " "), "()")
			for _, item := range strings.Split(names, ",") {
				name := strings.Fields(strings.TrimSpace(item))
				if len(name) == 0 {
					continue
				}
				add(module + "." + name[0])
			}
		}
	}
	sort.Strings(mods)
	return mods
}

// pyRelativeImport is one `from <dots><module> import <names>` statement.
type pyRelativeImport struct {
	level  int
	module string
	names  []string
}

// pythonRelativeImports extracts the relative from-imports of a python source. The
// walk asks for them only of imported files: the entry has no package, so its
// relative imports cannot resolve in the first place. Continuation lines inside
// parentheses, or after a backslash, are joined first, so a multi-line
// `from . import (a,\n b)` keeps all of its names.
func pythonRelativeImports(source string) []pyRelativeImport {
	if source == "" {
		return nil
	}
	src := strings.ReplaceAll(stripPythonTripleQuotedBodies(joinPythonContinuations(source)), ";", "\n")
	var out []pyRelativeImport
	for _, raw := range strings.Split(src, "\n") {
		line := stripPythonCompoundHeaders(strings.TrimSpace(stripPythonLineComment(raw)))
		rest, ok := cutPythonKeyword(line, "from")
		if !ok || !strings.HasPrefix(rest, ".") {
			continue
		}
		level := 0
		for level < len(rest) && rest[level] == '.' {
			level++
		}
		rest = strings.TrimSpace(rest[level:])
		// `from . import x` has no module name: the word after the dots is the
		// keyword itself, so the module is empty and the names follow it.
		module := ""
		after, ok := cutPythonKeyword(rest, "import")
		if !ok {
			end := 0
			for end < len(rest) && (isPythonIdentChar(rest[end]) || rest[end] == '.') {
				end++
			}
			module = rest[:end]
			if after, ok = cutPythonKeyword(strings.TrimSpace(rest[end:]), "import"); !ok {
				continue
			}
		}
		var names []string
		for _, item := range strings.Split(strings.Trim(after, "()"), ",") {
			fields := strings.Fields(item)
			if len(fields) == 0 || fields[0] == "*" {
				continue
			}
			names = append(names, fields[0])
		}
		out = append(out, pyRelativeImport{level: level, module: module, names: names})
	}
	return out
}

// joinPythonContinuations replaces the newlines that continue a statement with a
// space: a newline inside an open parenthesis, and a backslash-newline. Quoted
// strings and comments are respected. A comment inside parentheses ends at its
// line but still joins the statement.
func joinPythonContinuations(src string) string {
	var b strings.Builder
	b.Grow(len(src))
	depth := 0
	var quote byte
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '#':
			for i < len(src) && src[i] != '\n' {
				i++
			}
			if depth > 0 {
				b.WriteByte(' ')
			} else if i < len(src) {
				b.WriteByte('\n')
			}
			continue
		case c == '(':
			depth++
		case c == ')':
			if depth > 0 {
				depth--
			}
		case c == '\\' && i+1 < len(src) && src[i+1] == '\n':
			i++
			b.WriteByte(' ')
			continue
		case c == '\n' && depth > 0:
			b.WriteByte(' ')
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// isPythonIdentChar reports whether c can appear in a dotted python module name.
func isPythonIdentChar(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// cutPythonKeyword returns the text after a leading keyword that is a standalone
// word (so "imported_flag = 1" is not an import statement).
func cutPythonKeyword(line, keyword string) (string, bool) {
	if !strings.HasPrefix(line, keyword) {
		return "", false
	}
	rest := line[len(keyword):]
	if rest == "" || (rest[0] != ' ' && rest[0] != '\t' && rest[0] != '(') {
		return "", false
	}
	return strings.TrimSpace(rest), true
}

// pythonCompoundKeywords open a block whose body may follow the header's colon on
// the same line ("if x: import helper").
var pythonCompoundKeywords = map[string]bool{
	"if": true, "elif": true, "else": true, "try": true, "except": true, "finally": true,
	"while": true, "for": true, "with": true, "def": true, "class": true, "async": true,
}

// stripPythonCompoundHeaders removes every compound-statement header from the start
// of a line, so the statement after its colon is at statement start. A header with
// no colon on this line (its body is on the next line) is left as it is.
func stripPythonCompoundHeaders(line string) string {
	for {
		head := line
		if i := strings.IndexFunc(line, func(r rune) bool { return !unicode.IsLetter(r) && r != '_' }); i >= 0 {
			head = line[:i]
		}
		if !pythonCompoundKeywords[head] {
			return line
		}
		colon := pythonHeaderColon(line)
		if colon < 0 {
			return line
		}
		line = strings.TrimSpace(line[colon+1:])
	}
}

// pythonHeaderColon returns the index of the first colon outside brackets and
// quotes, or -1. A colon inside a slice, a dict or an annotation is not the header's.
func pythonHeaderColon(line string) int {
	depth := 0
	var quote rune
	for i, r := range line {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"':
			quote = r
		case r == '(' || r == '[' || r == '{':
			depth++
		case r == ')' || r == ']' || r == '}':
			depth--
		case r == ':' && depth == 0:
			return i
		}
	}
	return -1
}

// pythonDynamicImportIn reports whether a dynamic import call appears outside comments.
func pythonDynamicImportIn(text string) bool {
	for _, raw := range strings.Split(text, "\n") {
		if pythonDynamicImport.MatchString(stripPythonLineComment(raw)) {
			return true
		}
	}
	return false
}

// pythonDynamicImport matches a call that loads or runs code chosen at run time:
// __import__, import_module (also as importlib.import_module), exec and eval. A
// method such as model.eval() is not the builtin and does not match.
var pythonDynamicImport = regexp.MustCompile(`(^|[^\w])__import__\s*\(|(^|[^\w])import_module\s*\(|(^|[^.\w])(exec|eval)\s*\(`)

// stripPythonLineComment removes a trailing "# ..." comment that is not inside a
// single- or double-quoted string. Escape sequences are not tracked: a false
// positive here only shortens a line, and the parser is advisory.
func stripPythonLineComment(line string) string {
	var quote rune
	for i, r := range line {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"':
			quote = r
		case r == '#':
			return line[:i]
		}
	}
	return line
}

// jsCodeExts are the extensions a JS/TS module can be written in. Anything else
// (.json, .css, .node, ...) is never shipped to the judge as module source.
var jsCodeExts = []string{".ts", ".tsx", ".js", ".mjs", ".cjs", ".jsx", ".mts", ".cts"}

// jsLoadExts are the extensions a relative import can resolve to. The data and
// binary ones (.json, .node) are listed so that they are found, and then refused
// as not code, instead of being silently missed.
var jsLoadExts = append(append([]string{}, jsCodeExts...), ".json", ".node")

// jsTypeScriptAlias maps a JS extension to the TypeScript file it is written
// against: an ESM `./x.js` import that really lives at x.ts.
var jsTypeScriptAlias = map[string][]string{
	".js":  {".ts", ".tsx"},
	".jsx": {".tsx"},
	".mjs": {".mts"},
	".cjs": {".cts"},
}

// jsImportPatterns match the module specifier (group 1) of each static JS import
// form. The clause patterns span newlines, so a multi-line brace list is one
// import. Over-matching is harmless: a candidate must still resolve to an
// in-scope code file before anything is shipped.
var jsImportPatterns = []*regexp.Regexp{
	regexp.MustCompile(`\bimport\s*['"]([^'"\n]+)['"]`),
	regexp.MustCompile(`\b(?:import|export)\b[^;'"]*?\bfrom\s*['"]([^'"\n]+)['"]`),
}

// jsCallPattern matches import(…) and require(…) whose first argument is a string
// literal or a template literal with no ${}. Groups 1 to 3 hold the specifier, one
// per quote form. Any other first argument is not literal (see jsNonLiteralCalls).
var jsCallPattern = regexp.MustCompile(`\b(?:import|require)\s*\(\s*(?:'([^'\n]+)'|"([^"\n]+)"|` + "`" + `([^` + "`" + `$\n]+)` + "`" + `)\s*[,)]`)

// jsCallStart matches the start of every import(…) and require(…) call.
var jsCallStart = regexp.MustCompile(`\b(?:import|require)\s*\(`)

// jsLocalSpecifier reports whether a JS module specifier names a file on this
// machine: a relative path, an absolute path, a file: URL, or the directory itself.
// A bare package name is installed code, not a local file.
func jsLocalSpecifier(spec string) bool {
	return spec == "." || spec == ".." || strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../") ||
		strings.HasPrefix(spec, "/") || strings.HasPrefix(spec, "file:")
}

// jsImportedSpecifiers returns the local module specifiers a JS or TS source
// imports, in source order and without duplicates. It matches the raw source as
// well as the comment-stripped one: the stripper can read a regex literal such as
// /\/*$/ as a comment and hide the code after it, and over-matching a comment
// costs one harmless candidate. Package names are dropped; they never resolve to
// a project file.
func jsImportedSpecifiers(source string) []string {
	type hit struct {
		pos  int
		spec string
	}
	var hits []hit
	for _, text := range []string{source, stripJSComments(source)} {
		for _, re := range jsImportPatterns {
			for _, m := range re.FindAllStringSubmatchIndex(text, -1) {
				hits = append(hits, hit{pos: m[2], spec: text[m[2]:m[3]]})
			}
		}
		for _, m := range jsCallPattern.FindAllStringSubmatchIndex(text, -1) {
			for g := 1; g <= 3; g++ {
				if m[2*g] >= 0 {
					hits = append(hits, hit{pos: m[2*g], spec: text[m[2*g]:m[2*g+1]]})
				}
			}
		}
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].pos < hits[j].pos })
	seen := make(map[string]bool)
	var out []string
	for _, h := range hits {
		if seen[h.spec] || !jsLocalSpecifier(h.spec) {
			continue
		}
		seen[h.spec] = true
		out = append(out, h.spec)
	}
	return out
}

// jsNonLiteralCalls returns the import(…) and require(…) calls whose first argument
// is not a literal (a variable, a template with ${}, a concatenation). Such a call
// can load any file, so the walk refuses on it. Each is named by its first 40
// bytes, for the reason text.
func jsNonLiteralCalls(source string) []string {
	var out []string
	seen := make(map[string]bool)
	for _, text := range []string{source, stripJSComments(source)} {
		literal := make(map[int]bool)
		for _, m := range jsCallPattern.FindAllStringIndex(text, -1) {
			literal[m[0]] = true
		}
		for _, m := range jsCallStart.FindAllStringIndex(text, -1) {
			if literal[m[0]] {
				continue
			}
			call := text[m[0]:min(m[0]+40, len(text))]
			if i := strings.IndexByte(call, '\n'); i >= 0 {
				call = call[:i]
			}
			if !seen[call] {
				seen[call] = true
				out = append(out, call)
			}
		}
	}
	return out
}

// stripJSComments blanks // and /* */ comments while leaving string and template
// literals intact, so "https://…" inside a string is not cut. A ' or " string
// ends at a newline even when unterminated, so a regex literal holding a quote
// cannot swallow the rest of the file. Block comments become one space, so the
// tokens either side stay separate.
func stripJSComments(src string) string {
	var b strings.Builder
	b.Grow(len(src))
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			end := strings.IndexByte(src[i:], '\n')
			if end < 0 {
				i = len(src)
			} else {
				i += end
			}
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				i = len(src)
			} else {
				b.WriteByte(' ')
				i += end + 4
			}
		case c == '\'' || c == '"' || c == '`':
			j := i + 1
			for j < len(src) {
				if src[j] == '\\' {
					j += 2
					continue
				}
				if src[j] == c {
					j++
					break
				}
				if c != '`' && src[j] == '\n' {
					break
				}
				j++
			}
			if j > len(src) {
				j = len(src)
			}
			b.WriteString(src[i:j])
			i = j
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String()
}

// resolveImportedJSModule resolves one relative JS/TS specifier from dir the way
// the runtime's search order does, but collects EVERY existing candidate instead
// of stopping at the first: the exact path, the code and data extensions,
// index.<ext>, the `.js` to `.ts`/`.tsx` alias, and a directory that has a
// package.json. Exactly one existing candidate that is a code file and can be
// shown in full resolves. None resolves to nothing (a missing module is not a
// refusal). Several candidates are a HARD refusal: the runtime could load any of
// them, so no single file can be shown. A package directory, a symlink, a .node
// module or anything not showable is listed AND refuses the grant. Inert data
// (.json) is listed without refusing. Bare package names are installed
// code, not local, and resolve to nothing.
func (a *Agent) resolveImportedJSModule(spec, dir string) importResolution {
	if !jsLocalSpecifier(spec) {
		return importResolution{}
	}
	var target string
	switch {
	case strings.HasPrefix(spec, "file:"):
		p, err := url.PathUnescape(strings.TrimPrefix(strings.TrimPrefix(spec, "file:"), "//"))
		if err != nil || !filepath.IsAbs(p) {
			return omitted(spec+": not a local file URL", false)
		}
		target = filepath.Clean(p)
	case filepath.IsAbs(spec):
		target = filepath.Clean(spec)
	default:
		target = filepath.Join(dir, filepath.FromSlash(spec))
	}
	var found []string
	if info, err := os.Lstat(target); err == nil {
		if !info.IsDir() || jsLocalEntry(filepath.Join(target, "package.json")) {
			found = append(found, target)
		}
	}
	for _, ext := range jsLoadExts {
		if jsLocalEntry(target + ext) {
			found = append(found, target+ext)
		}
	}
	for _, ext := range jsLoadExts {
		if jsLocalEntry(filepath.Join(target, "index"+ext)) {
			found = append(found, filepath.Join(target, "index"+ext))
		}
	}
	if ext := filepath.Ext(target); ext != "" {
		for _, alt := range jsTypeScriptAlias[ext] {
			if c := strings.TrimSuffix(target, ext) + alt; jsLocalEntry(c) {
				found = append(found, c)
			}
		}
	}
	switch len(found) {
	case 0:
		// A local specifier that resolves to nothing: an earlier statement could create it.
		return omitted(spec+": names a local module that does not exist", false)
	case 1:
	default:
		return omitted(fmt.Sprintf("%s: %d files could be the module (ambiguous)", spec, len(found)), false)
	}
	cand := found[0]
	info, err := os.Lstat(cand)
	if err != nil {
		return omitted(spec+": unreadable", false)
	}
	if info.IsDir() {
		return omitted(spec+": a package directory (its entry point is not resolved)", false)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return omitted(spec+": a symlink (not shown)", false)
	}
	if inertDataExts[filepath.Ext(cand)] {
		return omitted(spec+": data, not code ("+filepath.Base(cand)+")", true)
	}
	if !isJSCodeFile(cand) {
		return omitted(spec+": not a code module ("+filepath.Base(cand)+")", false)
	}
	path, refuse := a.showableLocalFile(cand)
	if refuse != "" {
		return omitted(spec+": "+refuse, false)
	}
	return importResolution{paths: []string{path}}
}

// jsLocalEntry reports whether p exists as a directory entry that is not a plain
// directory: a file, a symlink (refused later), or a special file.
func jsLocalEntry(p string) bool {
	info, err := os.Lstat(p)
	return err == nil && !info.IsDir()
}

// isJSCodeFile reports whether path is a file a JS runtime would run as code: a
// known JS/TS extension, or no extension (Node and Bun load those as JavaScript).
func isJSCodeFile(path string) bool {
	ext := filepath.Ext(path)
	if ext == "" {
		return true
	}
	for _, known := range jsCodeExts {
		if ext == known {
			return true
		}
	}
	return false
}

// isPythonIdentifier reports whether s is a plausible python identifier segment,
// which also keeps a junk token out of a filesystem path.
func isPythonIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		switch {
		case r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z'):
		case i > 0 && r >= '0' && r <= '9':
		default:
			return false
		}
	}
	return true
}

// envLoadReason refuses a grant when an interpreter's environment can load code the
// judge cannot see (NODE_OPTIONS, PYTHONPATH, DYLD_*, ...).
const envLoadReason = "an environment variable that can load code is set for an interpreter, and that code cannot be shown to the judge"

// envSourceReason refuses a line that sources a file, which can set any variable.
const envSourceReason = "the command sources a file, which can set environment variables for the interpreter it runs"

// envUnparsedReason refuses a line the tokenizer rejects that names an interpreter.
const envUnparsedReason = "the command cannot be parsed, so the environment of the interpreter it runs cannot be checked"

// harmlessEnv are the only names a line naming an interpreter may set. PATH is not
// here: a lone export PATH= is peeled before the check and classified.
var harmlessEnv = map[string]bool{
	"CI": true, "NO_COLOR": true, "FORCE_COLOR": true, "TZ": true, "LANG": true, "LC_ALL": true,
	"NODE_ENV": true, "PYTHONUNBUFFERED": true, "PYTHONDONTWRITEBYTECODE": true,
}

// envOptionReason refuses an env option that takes an operand or changes the run.
const envOptionReason = "an env option other than -i, -0 or - is used, so the environment it sets cannot be checked"

// envOperandFree are the env options that take no operand and only clear or
// terminate the environment.
var envOperandFree = map[string]bool{"-": true, "-i": true, "--ignore-environment": true, "-0": true, "--null": true}

// envSetters take NAME=value arguments that set the environment.
var envSetters = map[string]bool{"export": true, "declare": true, "typeset": true, "readonly": true, "local": true}

// envPassThrough words leave the next word in command position.
var envPassThrough = map[string]bool{
	"{": true, "!": true, "if": true, "then": true, "else": true, "elif": true,
	"do": true, "while": true, "until": true,
}

var assignmentRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*\+?=`)

// opaqueWriteRE matches a word that writes a variable in a form settingOf cannot
// read as a plain assignment: an array subscript (NAME[0]=) or an array (NAME=(…)).
var opaqueWriteRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\[|\+?=\()`)

// writeCmds are the builtins that assign a variable named by one of their words.
var writeCmds = map[string]bool{
	"read": true, "readarray": true, "mapfile": true, "printf": true, "getopts": true,
	"unset": true, "let": true, "for": true, "select": true, "eval": true,
}

// envItem is one shell word of a command header. A substitution glued to a word
// (PATH=$(pwd)/bin) folds into that word, so the value is read whole.
type envItem struct {
	op     bool     // a command separator or subshell paren
	word   string   // quote-removed text; empty when the word is only a substitution
	subst  bool     // the word holds a substitution or arithmetic expansion
	substs []string // substitution bodies, scanned as commands of their own
	redir  bool     // a redirection; it carries no word of its own
	opText string   // the separator text (&&, ;, |, ...) when op is set
}

// envSetting is one NAME=value or bare NAME that can change the environment.
type envSetting struct {
	name, value string
	bare        bool // a bare name (export NAME): sets no new value of its own
	subst       bool // the value holds a substitution, so it cannot be read
	standalone  bool // NAME=value with no command after it: a shell variable only
}

// envScan is what the walker finds in one command header.
type envScan struct {
	settings []envSetting
	substs   []string // substitution bodies, scanned as commands of their own
	interp   bool     // the line names an interpreter or runner
	cd       bool     // the line changes directory, so $PWD is no longer the work dir
	reason   string   // a refusal that is not about one name
	// opaque are words that write a variable in a form that is not a plain
	// assignment: an argument of a write builtin, or NAME[…]= / NAME=(…).
	opaque []string
	// dynamic is set by eval, source or ., which can set any variable unseen.
	dynamic bool
}

// envItems splits a header into words and separators. The caller drops heredoc bodies.
func envItems(header string) ([]envItem, error) {
	tokens, err := tokenizeShell(header)
	if err != nil {
		return nil, err
	}
	var items []envItem
	for _, t := range tokens {
		glued := t.glued && len(items) > 0 && !items[len(items)-1].op && !items[len(items)-1].redir
		switch t.typ {
		case tokRedir:
			items = append(items, envItem{redir: true})
		case tokOp, tokLeftParen, tokRightParen:
			items = append(items, envItem{op: true, opText: t.value})
		case tokWord:
			if glued {
				items[len(items)-1].word += t.value
			} else {
				items = append(items, envItem{word: t.value})
			}
		case tokSubst, tokArith:
			if !glued {
				items = append(items, envItem{})
			}
			last := &items[len(items)-1]
			last.subst = true
			last.substs = append(last.substs, t.value)
		}
	}
	return items, nil
}

// settingOf reads one word as a NAME=value setting or a bare NAME.
func settingOf(word string, subst bool) envSetting {
	if assignmentRE.MatchString(word) {
		name, value, _ := strings.Cut(word, "=")
		return envSetting{name: strings.TrimSuffix(name, "+"), value: value, subst: subst}
	}
	return envSetting{name: word, bare: true, subst: subst}
}

// scanEnvSettings walks a command header and records every setting. Heredoc bodies
// are the interpreter's source, not shell words, so they are dropped first.
func scanEnvSettings(command, workDir string, roots []string) (envScan, error) {
	header, _ := extractHeredocs(command)
	items, err := envItems(header)
	if err != nil {
		return envScan{}, err
	}
	venvOK := venvActivateCheck(items, workDir, roots)
	var out envScan
	note := func(r string) {
		if out.reason == "" {
			out.reason = r
		}
	}
	cmdPos := true
	mode := ""       // "export" args, "env" args, "set" flags, "wrap" args, or "shell" args
	wrapper := false // the last command word was command or builtin
	curCmd := ""     // base name of the current simple command
	var wrapFlags map[string]bool
	wrapPos := 0             // positional arguments a wrapper takes before its command
	skipVal := false         // the next word is the value of a flag that takes one
	wantBody := false        // a shell -c flag was seen; the next word is its script
	var pending []envSetting // NAME=value words before the command word
	flush := func() {
		for _, p := range pending {
			p.standalone = true
			out.settings = append(out.settings, p)
		}
		pending = nil
	}
	var stmt []envItem // the current statement, for the virtualenv exemption
	sourceStmt := false
	finish := func() {
		if sourceStmt && !isVenvSource(stmt, venvOK) {
			note(envSourceReason)
			out.dynamic = true
		}
		stmt, sourceStmt = nil, false
	}
	for _, it := range items {
		out.substs = append(out.substs, it.substs...)
		if it.op {
			flush()
			finish()
			cmdPos, mode, wrapper, curCmd = true, "", false, ""
			skipVal, wantBody = false, false
			continue
		}
		stmt = append(stmt, it)
		if it.redir {
			continue
		}
		v := it.word
		if writeCmds[curCmd] || opaqueWriteRE.MatchString(v) {
			out.opaque = append(out.opaque, v)
		}
		if isInterpreterWord(v) {
			out.interp = true
		}
		if v == "cd" || v == "pushd" {
			out.cd = true
		}
		if mode == "export" {
			// A bare name (export NAME) keeps the variable's current value, so it is
			// judged by name like NAME=value.
			if !strings.HasPrefix(v, "-") {
				out.settings = append(out.settings, settingOf(v, it.subst))
			}
			continue
		}
		if mode == "env" {
			if assignmentRE.MatchString(v) {
				out.settings = append(out.settings, settingOf(v, it.subst))
				continue
			}
			if strings.HasPrefix(v, "-") {
				if !envOperandFree[v] {
					note(envOptionReason)
				}
				continue
			}
			mode, cmdPos = "", true // this word is the command env runs
		}
		if mode == "set" {
			if v == "allexport" || ((strings.HasPrefix(v, "-") || strings.HasPrefix(v, "+")) && strings.Contains(v, "a")) {
				note(envLoadReason)
				continue
			}
			if strings.HasPrefix(v, "-") || strings.HasPrefix(v, "+") {
				continue
			}
			mode = ""
		}
		if mode == "wrap" {
			// The wrapper's own flags and positionals come first; the next word is
			// the command it runs, so it is judged at command position.
			if skipVal {
				skipVal = false
				continue
			}
			if v == "--" {
				mode, cmdPos = "", true
				continue
			}
			if strings.HasPrefix(v, "-") && v != "-" {
				skipVal = wrapFlags[v]
				continue
			}
			if wrapPos > 0 {
				wrapPos--
				continue
			}
			mode, cmdPos = "", true
		}
		if mode == "shell" {
			// shell -c SCRIPT: the script is scanned as a command line of its own. Any
			// other word is a script file, whose contents cannot be read here.
			if skipVal {
				skipVal = false
				continue
			}
			if v == "-o" || v == "+o" {
				skipVal = true
				continue
			}
			if strings.HasPrefix(v, "-") || strings.HasPrefix(v, "+") {
				if !strings.HasPrefix(v, "--") && strings.Contains(v[1:], "c") {
					wantBody = true
				}
				continue
			}
			mode = ""
			if !wantBody {
				continue
			}
			sub, err := scanEnvSettings(v, workDir, roots)
			if it.subst || err != nil {
				// The script is unknown, so it may run any interpreter with any environment.
				out.interp = true
				out.dynamic = true
				note(envUnparsedReason)
				continue
			}
			out.absorb(sub)
			continue
		}
		if wrapper && strings.HasPrefix(v, "-") {
			continue // command -v, command -p: flags keep command position
		}
		if !cmdPos {
			continue
		}
		if assignmentRE.MatchString(v) {
			pending = append(pending, settingOf(v, it.subst))
			continue
		}
		out.settings = append(out.settings, pending...)
		pending = nil
		cmdPos = false
		base := filepath.Base(v)
		if strings.ContainsAny(v, "$`") {
			// The command name is known only at run time, so it may be an interpreter.
			out.interp = true
		}
		curCmd = base
		wrapper = false
		switch {
		case envPassThrough[v]:
			cmdPos = true
		case base == "command" || base == "builtin":
			cmdPos, wrapper = true, true
		case envSetters[base]:
			mode = "export"
		case base == "env":
			mode = "env"
		case base == "set":
			mode = "set"
		case base == "source" || v == ".":
			sourceStmt = true
		case base == "eval":
			out.dynamic = true
		case shellReexecBinaries[base]:
			mode, wantBody, skipVal = "shell", false, false
		case transparentWrappers[base] != nil:
			mode, wrapFlags, wrapPos, skipVal = "wrap", transparentWrappers[base], wrapperPositionals[base], false
			cmdPos = true
		}
	}
	flush()
	finish()
	return out, nil
}

// absorb folds the scan of a shell -c script into the scan of the command that runs it.
func (s *envScan) absorb(sub envScan) {
	s.settings = append(s.settings, sub.settings...)
	s.substs = append(s.substs, sub.substs...)
	s.opaque = append(s.opaque, sub.opaque...)
	s.interp = s.interp || sub.interp
	s.cd = s.cd || sub.cd
	s.dynamic = s.dynamic || sub.dynamic
	if s.reason == "" {
		s.reason = sub.reason
	}
}

// envRefusal returns why the environment of an interpreter run cannot be shown, or
// "" when the line names no interpreter or sets only harmless names. Standalone
// shell variables and PATH are not judged here: pathEntryReason judges PATH.
func envRefusal(command, workDir string, roots []string) string {
	scan, err := scanEnvSettings(command, workDir, roots)
	if err != nil {
		header, _ := extractHeredocs(command)
		if interpreterNamePresent(header) {
			return envUnparsedReason
		}
		return ""
	}
	for _, sub := range scan.substs {
		if r := envRefusal(sub, workDir, roots); r != "" {
			return r
		}
	}
	if !scan.interp {
		return ""
	}
	if scan.reason != "" {
		return scan.reason
	}
	for _, s := range scan.settings {
		if s.standalone || s.name == "PATH" {
			continue
		}
		if r := envNameReason(s.name); r != "" {
			return r
		}
	}
	return ""
}

// envNameReason refuses a setting of NAME unless NAME is harmless.
func envNameReason(name string) string {
	if harmlessEnv[name] {
		return ""
	}
	return envLoadReason
}

// interpreterNamePresent reports whether text names an interpreter or runner. It is a
// plain substring test, so it only decides whether an unparsed line refuses.
func interpreterNamePresent(text string) bool {
	for name := range interpreterLanguages {
		if strings.Contains(text, name) {
			return true
		}
	}
	for name := range remoteRunners {
		if strings.Contains(text, name) {
			return true
		}
	}
	return false
}

// isInterpreterWord reports whether a command word runs an interpreter or runner,
// by its base name.
func isInterpreterWord(word string) bool {
	base := filepath.Base(word)
	_, lang := interpreterLanguages[base]
	return lang || remoteRunners[base]
}
