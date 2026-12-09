package umlinfo

import (
	"fmt"
	"strings"
)

// analyzeTSFile scans one TypeScript/JavaScript source file for navigable
// symbols (classes, interfaces, enums, type aliases, functions) and the
// module specifiers it imports. The scanner is a deliberately small
// tokenizer, not a parser: it skips comments, strings and template literals
// so brace counting stays honest, then matches declarations at brace depth 0
// and members at depth 1 inside a class/interface body. That covers the
// overwhelmingly common declaration shapes; exotic syntax (computed member
// names, overload signatures, namespace blocks) degrades to a missed symbol
// in this file, never a failed index.
//
// shortcut: no real parser (tree-sitter needs cgo, which the CGO_ENABLED=0
// remote binaries cannot link). Upgrade to a tagged tree-sitter analyzer
// when a build without cgo can carry one.
func analyzeTSFile(rel string, data []byte) ([]Symbol, []string, error) {
	toks := tokenizeTS(string(data))
	pm := parenMatches(toks)
	isTest := isTSTestFile(rel)
	var syms []Symbol
	var imports []string

	mkID := func(name string, line int) string {
		return fmt.Sprintf("%s:%d:%s", rel, line, sanitizeID(name))
	}
	add := func(s Symbol) {
		idName := s.Name
		if s.Receiver != "" {
			idName = s.Receiver + "." + s.Name
		}
		s.ID = mkID(idName, s.Line)
		s.File = rel
		s.IsTest = isTest
		syms = append(syms, s)
	}

	depth := 0
	i := 0
	for i < len(toks) {
		t := toks[i]
		if t.kind == tokPunct {
			switch t.text {
			case "{":
				depth++
			case "}":
				if depth > 0 {
					depth--
				}
			}
			i++
			continue
		}
		if t.kind != tokIdent {
			i++
			continue
		}
		// Import/export-from specifiers are visible at any depth (dynamic
		// import() included); plain `require("x")` too.
		switch t.text {
		case "import", "export", "require":
			if spec, ok := importSpecifier(toks, i); ok {
				imports = append(imports, spec)
			}
		}
		// Recovery: an export at a line start cannot live inside a block, so
		// depth > 0 there means an earlier brace was miscounted. Resync to
		// depth 0 instead of blanking every later declaration in the file.
		if depth > 0 && t.text == "export" && (i == 0 || toks[i-1].line < t.line) {
			depth = 0
		}
		if depth != 0 {
			i++
			continue
		}
		switch t.text {
		case "class", "interface", "enum":
			name, j := nextIdent(toks, i+1)
			if name == "" {
				i++
				continue
			}
			s := Symbol{Name: name, Kind: t.text, Line: t.line, Doc: tsDocBefore(toks, i)}
			if t.text == "enum" {
				if body := findBodyBrace(toks, j); body >= 0 {
					if closeIdx := matchBrace(toks, body); closeIdx >= 0 {
						s.EndLine = toks[closeIdx].line
					} else {
						s.EndLine = t.line
					}
				} else {
					s.EndLine = t.line
				}
				add(s)
				i = j + 1
				continue
			}
			if t.text == "class" || t.text == "interface" {
				body := findBodyBrace(toks, j)
				if body >= 0 {
					s.Members, s.EndLine = scanTSMembers(toks, body, pm)
					add(s)
					// Mirror Go: methods ride along as their own symbols
					// with Receiver set, so focus-by-method resolves to
					// the class node.
					if t.text == "class" {
						seen := map[string]bool{}
						for _, m := range s.Members {
							if m.Kind != "method" {
								continue
							}
							// Getter/setter pairs share receiver+name;
							// one method symbol keeps IDs unique.
							if seen[m.Name] {
								continue
							}
							seen[m.Name] = true
							ms := Symbol{
								Name: m.Name, Kind: "method", Receiver: name,
								Line: m.Line, EndLine: m.Line, Sig: m.Sig,
							}
							add(ms)
						}
					}
					i = body + 1
					depth = 1
					continue
				}
			}
			s.EndLine = t.line
			add(s)
			i = j + 1
		case "type":
			if name, kind, members, endLine, ok := scanTypeAlias(toks, i); ok {
				add(Symbol{Name: name, Kind: kind, Line: t.line, EndLine: endLine, Doc: tsDocBefore(toks, i), Members: members})
				i = typeAliasEnd(toks, i)
			} else {
				i++
			}
		case "export", "declare", "default", "abstract", "async":
			// Modifier prefix: the declaration keyword follows. A default
			// export's doc comment still attaches through the chain.
			i++
		case "function":
			if name, sig, ok := scanTSFunction(toks, i); ok {
				add(Symbol{Name: name, Kind: "func", Line: t.line, EndLine: t.line, Sig: sig, Doc: tsDocBefore(toks, i)})
				i = skipFunctionBody(toks, i)
			} else {
				i++
			}
		case "const", "let", "var":
			if name, sig, ok := scanTSArrowConst(toks, i); ok {
				add(Symbol{Name: name, Kind: "func", Line: t.line, EndLine: t.line, Sig: sig, Doc: tsDocBefore(toks, i)})
				i = skipFunctionBody(toks, i)
			} else {
				i++
			}
		case "namespace", "module":
			// Namespace blocks nest declarations; descend rather than
			// treating the block as a class body.
			i++
		default:
			i++
		}
	}
	return syms, imports, nil
}

func isTSTestFile(rel string) bool {
	base := rel
	if j := strings.LastIndexByte(rel, '/'); j >= 0 {
		base = rel[j+1:]
	}
	return strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") ||
		strings.HasSuffix(base, "_test.ts") || strings.HasSuffix(base, "_test.tsx")
}

// --- symbol scanners -------------------------------------------------------

// scanTypeAlias handles `type Name = { ... }` (object members become an
// interface-like symbol) and `type Name = <other>` (a plain type alias).
func scanTypeAlias(toks []tsTok, i int) (name, kind string, members []Member, endLine int, ok bool) {
	name, j := nextIdent(toks, i+1)
	if name == "" {
		return "", "", nil, 0, false
	}
	// Skip generic parameters: type Name<T> = ...
	j = skipGenerics(toks, j+1)
	if j >= len(toks) || toks[j].text != "=" {
		return "", "", nil, 0, false
	}
	j++
	if j < len(toks) && toks[j].text == "{" {
		m, end := scanTSMembers(toks, j, parenMatches(toks))
		return name, "interface", m, end, true
	}
	return name, "type", nil, toks[i].line, true
}

func typeAliasEnd(toks []tsTok, i int) int {
	j := i + 1
	depth := 0
	for j < len(toks) {
		t := toks[j]
		switch t.text {
		case "{":
			depth++
		case "}":
			if depth > 0 {
				depth--
			}
		case ";":
			if depth == 0 {
				return j + 1
			}
		}
		j++
	}
	return j
}

// scanTSFunction reads `function name(params): Ret` starting at the
// `function` keyword. The signature is the token text up to the body brace.
func scanTSFunction(toks []tsTok, i int) (name, sig string, ok bool) {
	j := i + 1
	if j < len(toks) && toks[j].text == "*" {
		j++
	}
	name, j = nextIdent(toks, j)
	if name == "" {
		return "", "", false
	}
	j = skipGenerics(toks, j+1)
	if j >= len(toks) || toks[j].text != "(" {
		return "", "", false
	}
	end := findBodyBrace(toks, j)
	if end < 0 {
		return "", "", false
	}
	return name, sigText(toks, i, end), true
}

// scanTSArrowConst reads `const name = (params) => ...` and
// `const name = function (params) {...}`.
func scanTSArrowConst(toks []tsTok, i int) (name, sig string, ok bool) {
	name, j := nextIdent(toks, i+1)
	if name == "" {
		return "", "", false
	}
	j = skipGenerics(toks, j+1)
	if j+1 >= len(toks) || toks[j].text != "=" {
		return "", "", false
	}
	j++
	if toks[j].text == "async" && j+1 < len(toks) {
		j++
	}
	if toks[j].text == "function" {
		_, s, ok := scanTSFunction(toks, j)
		return name, s, ok
	}
	if toks[j].text == "(" {
		close := matchParen(toks, j)
		if close < 0 || close+1 >= len(toks) || toks[close+1].text != "=>" {
			return "", "", false
		}
		return name, sigText(toks, i, skipArrowBody(toks, close+1)), true
	}
	// Single-param arrow without parens: const f = x => ...
	if toks[j].kind == tokIdent && j+1 < len(toks) && toks[j+1].text == "=>" {
		return name, sigText(toks, i, skipArrowBody(toks, j+1)), true
	}
	return "", "", false
}

// skipFunctionBody returns the index just past a function/arrow body so the
// depth-0 scan does not mistake a nested class in a body for a top-level
// declaration. Bodies are skipped by brace depth alone.
func skipFunctionBody(toks []tsTok, i int) int {
	body := findBodyBrace(toks, i)
	if body < 0 {
		// Arrow with an expression body: ends at the statement terminator.
		return depthZeroEnd(toks, i)
	}
	return afterBrace(toks, body)
}

func skipArrowBody(toks []tsTok, arrowIdx int) int {
	j := arrowIdx + 1
	if j < len(toks) && toks[j].text == "{" {
		return afterBrace(toks, j) - 1
	}
	// Expression body: scan to the end of the statement. sigText renders
	// [from,to), so return k: the terminator is excluded, the last
	// expression token is included.
	k := arrowIdx
	for k < len(toks) && toks[k].text != ";" && toks[k].text != "\n" {
		k++
	}
	return k
}

func depthZeroEnd(toks []tsTok, i int) int {
	for j := i; j < len(toks); j++ {
		if toks[j].text == ";" {
			return j + 1
		}
	}
	return len(toks)
}

// scanTSMembers reads the members of a class/interface body starting at its
// opening brace. Returns the members and the closing brace's line.
func scanTSMembers(toks []tsTok, open int, pm []int) ([]Member, int) {
	var members []Member
	close := matchBrace(toks, open)
	if close < 0 {
		close = len(toks)
	}
	i := open + 1
	// Visibility accumulator over the modifier chain (private readonly x):
	// carried in loop state instead of rescanning backwards per identifier,
	// which is quadratic on a long modifier run. Reset on any non-modifier
	// token (punct, string, number, comment) so a member's modifiers never
	// leak into the next member.
	pendingVis := ""
	for i < close && len(members) < MaxMembersPerSymbol {
		t := toks[i]
		if t.kind == tokPunct {
			// The generator star (`private async *gen()`) is punct but part
			// of the modifier chain, so it must not reset the accumulator.
			if t.text != "*" {
				pendingVis = ""
			}
			if t.text == "{" {
				i = afterBrace(toks, i)
				continue
			}
			i++
			continue
		}
		if t.kind != tokIdent {
			pendingVis = ""
			i++
			continue
		}
		// A modifier word counts as a modifier only when a member name
		// follows it; before `(`, `:`, `?`, `=`, `;` or `<` it IS the name
		// (Map-style `get(key)`, a field named `readonly`, ...). A
		// generator star also continues the chain (`private async *gen()`).
		nextIsName := i+1 < close && startsMemberName(toks[i+1])
		nextIsStar := i+1 < close && toks[i+1].kind == tokPunct && toks[i+1].text == "*"
		switch t.text {
		case "public", "protected", "static", "readonly", "abstract", "declare", "override", "async", "get", "set", "accessor":
			if nextIsName || nextIsStar {
				i++
				continue
			}
		case "private":
			if nextIsName || nextIsStar {
				pendingVis = "private"
				i++
				continue
			}
		}
		if t.text == "constructor" {
			// Swallow the whole declaration (parameter properties included)
			// so its parameters never register as members.
			j := i + 1
			for j < close && (toks[j].text == "?" || toks[j].text == "!") {
				j++
			}
			j = skipGenerics(toks, j)
			if j < close && toks[j].text == "(" {
				if cp := pm[j]; cp > 0 {
					j = cp + 1
				}
			}
			for j < close && toks[j].text != "{" && toks[j].text != ";" {
				j++
			}
			if j < close && toks[j].text == "{" {
				i = afterBrace(toks, j)
			} else {
				i = j + 1
			}
			pendingVis = ""
			continue
		}
		vis := pendingVis
		name := t.text
		line := t.line
		if vis == "" {
			vis = "public"
		}
		if strings.HasPrefix(name, "#") {
			vis = "private"
		}
		j := i + 1
		// Optional (?) / definite-assignment (!) markers sit between the
		// name and its type or parameters.
		for j < close && (toks[j].text == "?" || toks[j].text == "!") {
			j++
		}
		gj := skipGenerics(toks, j)
		if gj == j && j < close && toks[j].text == "<" {
			// Unbalanced generics: advance past the `<` so the loop makes
			// progress instead of rescanning the tail per identifier.
			i = j + 1
			pendingVis = ""
			continue
		}
		j = gj
		if j >= close {
			i = j
			pendingVis = ""
			continue
		}
		switch {
		case toks[j].text == "(":
			// Method or getter/setter signature.
			endParen := pm[j]
			if endParen < 0 {
				i = j + 1
				pendingVis = ""
				continue
			}
			sigEnd := endParen + 1
			// Skip a return-type annotation up to the body or semicolon.
			for sigEnd < close && toks[sigEnd].text != "{" && toks[sigEnd].text != ";" {
				sigEnd++
			}
			members = append(members, Member{Kind: "method", Name: name, Sig: sigText(toks, i, sigEnd), Line: line, Vis: vis})
			if sigEnd < close && toks[sigEnd].text == "{" {
				i = afterBrace(toks, sigEnd)
			} else {
				i = sigEnd + 1
			}
		case toks[j].text == ":" || toks[j].text == "=" || toks[j].text == ";":
			// Field. An arrow-function field (`onClick = () => {}`) is
			// reported as a method so the diagram groups it with callables.
			kind := "field"
			sigEnd := j
			for sigEnd < close && toks[sigEnd].text != ";" && toks[sigEnd].text != "=" {
				sigEnd++
			}
			if sigEnd < close && toks[sigEnd].text == "=" {
				for k := sigEnd + 1; k < close && toks[k].text != ";" && toks[k].text != "{"; k++ {
					if toks[k].text == "=>" {
						kind = "method"
					}
					if toks[k].text == "(" {
						if cp := pm[k]; cp > 0 && cp+1 < close && toks[cp+1].text == "=>" {
							kind = "method"
						}
					}
				}
			}
			members = append(members, Member{Kind: kind, Name: name, Sig: sigText(toks, i, sigEnd), Line: line, Vis: vis})
			i = sigEnd
			// Skip an initializer body so a nested { } never confuses depth.
			if i < close && toks[i].text == "=" {
				i++
				for i < close && toks[i].text != ";" {
					if toks[i].text == "{" {
						i = afterBrace(toks, i)
						continue
					}
					if toks[i].text == "(" {
						if cp := pm[i]; cp > 0 {
							i = cp + 1
							continue
						}
					}
					i++
				}
			}
		default:
			// Unknown member shape (index signature, parameter-property
			// fragment, ...): skip past any balanced construct at j so
			// the interior is never re-scanned as members.
			if j < close && toks[j].text == "(" {
				if cp := pm[j]; cp > 0 {
					i = cp + 1
					pendingVis = ""
					continue
				}
			}
			if j < close && toks[j].text == "{" {
				i = afterBrace(toks, j)
				pendingVis = ""
				continue
			}
			i = j + 1
			pendingVis = ""
		}
		pendingVis = ""
	}
	endLine := toks[open].line
	if close < len(toks) {
		endLine = toks[close].line
	}
	return members, endLine
}

// startsMemberName reports whether tok can open a member name: an
// identifier (incl. #private) or a computed `[` name.
func startsMemberName(tok tsTok) bool {
	return tok.kind == tokIdent || tok.text == "["
}

// parenMatches precomputes, in one linear sweep, the index of the `)`
// matching each `(` token (-1 when unmatched). Callers in member scanning
// previously ran matchParen per `(` — quadratic when a paren never closes.
// matchParen stays for the one-shot top-level scans.
func parenMatches(toks []tsTok) []int {
	m := make([]int, len(toks))
	for i := range m {
		m[i] = -1
	}
	var stack []int
	for j, t := range toks {
		switch t.text {
		case "(":
			stack = append(stack, j)
		case ")":
			if n := len(stack); n > 0 {
				open := stack[n-1]
				stack = stack[:n-1]
				m[open] = j
			}
		}
	}
	return m
}

// --- token helpers -----------------------------------------------------------

func nextIdent(toks []tsTok, i int) (string, int) {
	for i < len(toks) {
		if toks[i].kind == tokIdent {
			return toks[i].text, i
		}
		if toks[i].text != "@" && toks[i].kind != tokDecor {
			// Decorators (@name(...)) are skipped by the caller loop; any
			// other token here means this is not a simple declaration.
			return "", i
		}
		i++
	}
	return "", i
}

// skipGenerics skips a balanced <...> type-parameter list starting at i.
// A `<` that does not balance before a statement boundary is left alone
// (returns i unchanged). `>>`/`>>>` close two/three levels respectively —
// the tokenizer merges adjacent closers, so depth must drop by the token
// width. Balanced `{...}` object types inside the brackets (a constraint
// like `T extends {len: number}`) are skipped as a unit.
func skipGenerics(toks []tsTok, i int) int {
	if i >= len(toks) || toks[i].text != "<" {
		return i
	}
	depth := 0
	for j := i; j < len(toks); j++ {
		switch toks[j].text {
		case "<":
			depth++
		case ">", ">>", ">>>":
			depth -= len(toks[j].text)
			if depth <= 0 {
				return j + 1
			}
		case "{":
			if closeIdx := matchBrace(toks, j); closeIdx >= 0 {
				j = closeIdx
			}
		case ";":
			return i
		}
	}
	return i
}

// findBodyBrace returns the index of the `{` opening a declaration body,
// skipping heritage clauses, generics and parameter lists. A return-type
// object literal (`): { a: string } {`) is skipped as a balanced block, as
// is any brace inside a parameter list. Returns -1 when the declaration
// ends (semicolon at depth 0) before any body — an overload signature.
func findBodyBrace(toks []tsTok, i int) int {
	paren := 0
	seenParen := false
	angle := 0
	for j := i; j < len(toks); j++ {
		t := toks[j]
		switch t.text {
		case "<":
			if paren == 0 {
				angle++
			}
		case ">", ">>", ">>>":
			if paren == 0 {
				angle -= len(t.text)
				if angle < 0 {
					angle = 0
				}
			}
		case "(":
			paren++
			seenParen = true
		case ")":
			if paren > 0 {
				paren--
			}
		case "{":
			if angle > 0 && paren == 0 {
				continue // object type inside heritage type arguments
			}
			if paren > 0 {
				continue // destructuring / object type inside params
			}
			if seenParen {
				// First brace after the parameter list closes: a return
				// type literal if a `:` or `=>` precedes it on this path,
				// else the body. Distinguish by scanning back to the
				// matching `)`: `)` directly before `{` (modulo types) is
				// the body only when no `:`/`=>` intervenes after `)`.
				if isReturnTypeBrace(toks, j) {
					j = afterBrace(toks, j) - 1
					continue
				}
			}
			return j
		case ";":
			if paren == 0 {
				return -1
			}
		}
	}
	return -1
}

// isReturnTypeBrace reports whether the `{` at j (just after a parameter
// list) opens a return-type object literal rather than the body: true when
// the brace begins a type, i.e. the token right before it is `:` (return
// annotation), `=>` (arrow), or `|`/`&` continuing a type union. When the
// token before `{` is an identifier or `>` (a named return type), the
// brace is the body.
func isReturnTypeBrace(toks []tsTok, j int) bool {
	if j == 0 {
		return false
	}
	switch toks[j-1].text {
	case ":", "=>", "|", "&":
		return true
	}
	return false
}

func matchBrace(toks []tsTok, open int) int {
	depth := 0
	for j := open; j < len(toks); j++ {
		switch toks[j].text {
		case "{":
			depth++
		case "}":
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

// afterBrace returns the index just past the brace matching toks[open],
// clamped to len(toks) when the brace never closes (truncated prefix, JSX
// fragment). Callers resume scanning there; -1+1 would restart at 0 and
// loop forever.
func afterBrace(toks []tsTok, open int) int {
	n := matchBrace(toks, open)
	if n < 0 {
		return len(toks)
	}
	return n + 1
}

func matchParen(toks []tsTok, open int) int {
	depth := 0
	for j := open; j < len(toks); j++ {
		switch toks[j].text {
		case "(":
			depth++
		case ")":
			depth--
			if depth == 0 {
				return j
			}
		}
	}
	return -1
}

func importSpecifier(toks []tsTok, i int) (string, bool) {
	switch toks[i].text {
	case "require":
		if i+1 < len(toks) && toks[i+1].text == "(" {
			if s, ok := stringTokenAt(toks, i+2); ok {
				return s, true
			}
		}
	case "import":
		// import("x") and import ... from "x" and import "x".
		j := i + 1
		if j < len(toks) && toks[j].text == "(" {
			if s, ok := stringTokenAt(toks, j+1); ok {
				return s, true
			}
			return "", false
		}
		for ; j < len(toks); j++ {
			if toks[j].text == "from" {
				if s, ok := stringTokenAt(toks, j+1); ok {
					return s, true
				}
				return "", false
			}
			if toks[j].kind == tokString {
				return toks[j].text, true
			}
			if toks[j].text == ";" {
				return "", false
			}
		}
	case "export":
		j := i + 1
		for ; j < len(toks); j++ {
			if toks[j].text == "from" {
				if s, ok := stringTokenAt(toks, j+1); ok {
					return s, true
				}
				return "", false
			}
			if toks[j].text == ";" || toks[j].text == "=" {
				return "", false
			}
		}
	}
	return "", false
}

func stringTokenAt(toks []tsTok, i int) (string, bool) {
	if i < len(toks) && toks[i].kind == tokString {
		return toks[i].text, true
	}
	return "", false
}

// sigText renders tokens [from,to) back into a compact one-line signature.
// String literals are redacted to `""`: a signature never needs the literal
// value, and rendering it would leak tokens embedded in defaults/bodies
// (Authorization headers etc.) into the index, the list search haystack,
// and the remote proxy.
func sigText(toks []tsTok, from, to int) string {
	if to > len(toks) {
		to = len(toks)
	}
	var b strings.Builder
	for j := from; j < to; j++ {
		if b.Len() > 0 && needsSpace(toks[j-1], toks[j]) {
			b.WriteByte(' ')
		}
		if toks[j].kind == tokString {
			b.WriteString(`""`)
		} else {
			b.WriteString(toks[j].display())
		}
		if b.Len() > 160 {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

func needsSpace(a, b tsTok) bool {
	if a.kind == tokString || b.kind == tokString {
		return true
	}
	au, bu := isWordRune(lastRune(a.text)), isWordRune(firstRune(b.text))
	return au && bu
}

func lastRune(s string) rune {
	for _, r := range s {
		_ = r
	}
	r := []rune(s)
	if len(r) == 0 {
		return 0
	}
	return r[len(r)-1]
}

func firstRune(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}

func isWordRune(r rune) bool {
	return r == '_' || r == '$' || r == '#' ||
		(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

// tsDocBefore returns the JSDoc/comment block immediately above token i
// (same first-paragraph, capped shape as Go doc comments). Modifier
// keywords between the comment and the declaration (export/default/
// abstract/declare/async) are stepped over; a comment separated from the
// declaration by a blank line does not attach.
func tsDocBefore(toks []tsTok, i int) string {
	j := i - 1
	for j >= 0 && toks[j].kind == tokIdent {
		switch toks[j].text {
		case "export", "default", "abstract", "declare", "async":
			j--
		default:
			goto found
		}
	}
found:
	if j < 0 || toks[j].kind != tokComment {
		return ""
	}
	endLine := toks[j].line + strings.Count(toks[j].text, "\n")
	if toks[i].line-endLine > 1 {
		return ""
	}
	text := strings.TrimSpace(toks[j].text)
	text = strings.TrimPrefix(text, "/**")
	text = strings.TrimPrefix(text, "/*")
	text = strings.TrimSuffix(text, "*/")
	var lines []string
	for _, ln := range strings.Split(text, "\n") {
		ln = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(ln), "*"))
		ln = strings.TrimPrefix(ln, "//")
		lines = append(lines, strings.TrimSpace(ln))
	}
	doc := strings.TrimSpace(strings.Join(lines, " "))
	if len(doc) > MaxDocLen {
		doc = strings.TrimSpace(doc[:MaxDocLen]) + "…"
	}
	return doc
}

// --- tokenizer ---------------------------------------------------------------

type tsTokKind int

const (
	tokIdent tsTokKind = iota
	tokPunct
	tokString
	tokNumber
	tokComment
	tokDecor
)

type tsTok struct {
	kind tsTokKind
	text string // identifier/punct/comment text; for strings the decoded body
	line int    // 1-based
	raw  string // original source slice (strings keep their quotes)
}

func (t tsTok) display() string {
	if t.kind == tokString && t.raw != "" {
		return t.raw
	}
	return t.text
}

// tokenizeTS splits source into identifiers, punctuation, strings, numbers
// and comments. Template literals are tokenized through ${} interpolation
// so nested braces stay balanced; the raw literal bodies are dropped except
// the interpolated code.
// shortcut: tokenizer, not a parser — unterminated strings reset at newline
// so an apostrophe in JSX text never poisons the rest of the file.
func tokenizeTS(src string) []tsTok {
	var toks []tsTok
	line := 1
	i := 0
	push := func(kind tsTokKind, text, raw string, startLine int) {
		toks = append(toks, tsTok{kind: kind, text: text, line: startLine, raw: raw})
	}
	for i < len(src) {
		c := src[i]
		startLine := line
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				j = len(src) - i
			}
			push(tokComment, src[i:i+j], "", startLine)
			i += j
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			end := strings.Index(src[i+2:], "*/")
			var raw string
			if end < 0 {
				raw = src[i:]
				i = len(src)
			} else {
				raw = src[i : i+2+end+2]
				i += 2 + end + 2
			}
			line += strings.Count(raw, "\n")
			push(tokComment, raw, "", startLine)
		case c == '\'' || c == '"' || c == '`':
			raw, body, next, nl := scanTSString(src, i)
			line += nl
			push(tokString, body, raw, startLine)
			i = next
		case c == '/' && prevAllowsRegex(toks):
			if next, ok := scanTSRegex(src, i); ok {
				push(tokString, src[i:next], src[i:next], startLine)
				line += strings.Count(src[i:next], "\n")
				i = next
			} else {
				push(tokPunct, "/", "", startLine)
				i++
			}
		case c == '@' && i+1 < len(src) && isIdentStart(src[i+1]):
			j := i + 1
			for j < len(src) && isIdentPart(src[j]) {
				j++
			}
			push(tokDecor, src[i:j], "", startLine)
			i = j
		case isIdentStart(c) || c == '#' && i+1 < len(src) && isIdentStart(src[i+1]):
			j := i
			if src[j] == '#' {
				j++
			}
			for j < len(src) && isIdentPart(src[j]) {
				j++
			}
			push(tokIdent, src[i:j], "", startLine)
			i = j
		case c >= '0' && c <= '9':
			j := i
			for j < len(src) && (isIdentPart(src[j]) || src[j] == '.') {
				j++
			}
			push(tokNumber, src[i:j], "", startLine)
			i = j
		case c == '=' && i+1 < len(src) && src[i+1] == '>':
			push(tokPunct, "=>", "", startLine)
			i += 2
		case c == '>' && i+2 < len(src) && src[i+1] == '>' && src[i+2] == '>':
			push(tokPunct, ">>>", "", startLine)
			i += 3
		case c == '>' && i+1 < len(src) && src[i+1] == '>':
			push(tokPunct, ">>", "", startLine)
			i += 2
		case c == '.' && i+2 < len(src) && src[i+1] == '.' && src[i+2] == '.':
			push(tokPunct, "...", "", startLine)
			i += 3
		default:
			push(tokPunct, string(c), "", startLine)
			i++
		}
	}
	return toks
}

// scanTSString consumes a quoted string starting at src[i]. Plain '...'
// and "..." reset at an unescaped newline (an apostrophe in JSX text must
// not poison the rest of the file). Template literals track ${} nesting so
// a backtick inside an interpolation does not end the literal early; the
// interpolated code is consumed as part of the string token, so braces
// inside it never reach the depth counter.
func scanTSString(src string, i int) (raw, body string, next, newlines int) {
	// Iterative scan with an explicit context stack (no recursion: deep
	// template nesting previously copied the child's body upward per
	// level — quadratic — and grew the stack unboundedly). Each frame is
	// a string context; `${` in a template pushes a code context whose
	// braces nest until the matching `}` pops back to the template.
	type frame struct {
		quote byte // '\'', '"' or '`'; 0 = ${} code context
		depth int  // brace depth inside a code context
	}
	j := i + 1
	var b strings.Builder
	stack := []frame{{quote: src[i]}}
	for j < len(src) && len(stack) > 0 {
		top := &stack[len(stack)-1]
		c := src[j]
		if c == '\\' && j+1 < len(src) {
			if src[j+1] == '\n' {
				newlines++
			}
			b.WriteByte(src[j+1])
			j += 2
			continue
		}
		if top.quote == 0 {
			// Inside ${ ... }: consume code, tracking nested strings,
			// templates and braces until the matching close.
			switch {
			case c == '\'' || c == '"' || c == '`':
				stack = append(stack, frame{quote: c})
				b.WriteByte(c)
			case c == '{':
				top.depth++
				b.WriteByte(c)
			case c == '}':
				if top.depth == 0 {
					stack = stack[:len(stack)-1]
					b.WriteByte(c)
				} else {
					top.depth--
					b.WriteByte(c)
				}
			default:
				if c == '\n' {
					newlines++
				}
				b.WriteByte(c)
			}
			j++
			continue
		}
		// Inside a quoted string body.
		if top.quote == '`' && c == '$' && j+1 < len(src) && src[j+1] == '{' {
			stack = append(stack, frame{})
			b.WriteString("${")
			j += 2
			continue
		}
		if c == top.quote {
			stack = stack[:len(stack)-1]
			j++
			continue
		}
		if c == '\n' {
			if top.quote == '`' {
				newlines++
				b.WriteByte(c)
				j++
				continue
			}
			// Unterminated ' or " (JSX text apostrophe): stop here.
			break
		}
		b.WriteByte(c)
		j++
	}
	return src[i:j], b.String(), j, newlines
}

// prevAllowsRegex reports whether a '/' at the current position starts a
// regex literal rather than division: after an operator, opener, comma,
// semicolon, `return`-like keyword, or at the start of the file. After an
// identifier, number, string, `)` or `]` a slash is division.
func prevAllowsRegex(toks []tsTok) bool {
	if len(toks) == 0 {
		return true
	}
	p := toks[len(toks)-1]
	switch p.kind {
	case tokIdent:
		switch p.text {
		case "return", "typeof", "instanceof", "in", "of", "new", "delete", "void", "throw", "case", "do", "else":
			return true
		}
		return false
	case tokString, tokNumber:
		return false
	case tokPunct:
		switch p.text {
		case ")", "]", "}":
			return false
		}
		return true
	default:
		return true
	}
}

// scanTSRegex consumes a /.../flags regex literal starting at src[i],
// skipping escapes and [...] character classes. A newline (or EOF) before
// the closing slash means this was division after all; the caller then
// treats the slash as a plain punct token. The probe is bounded to one
// line segment (maxRegexProbeBytes): on failure the caller advances 1
// byte, so an unbounded scan is quadratic on a long slash run.
const maxRegexProbeBytes = 4096

func scanTSRegex(src string, i int) (next int, ok bool) {
	limit := i + maxRegexProbeBytes
	if limit > len(src) {
		limit = len(src)
	}
	j := i + 1
	inClass := false
	for j < limit {
		c := src[j]
		switch {
		case c == '\\' && j+1 < len(src):
			j += 2
			continue
		case c == '\n':
			return i, false
		case c == '[':
			inClass = true
		case c == ']':
			inClass = false
		case c == '/' && !inClass:
			j++
			for j < len(src) && isIdentPart(src[j]) {
				j++
			}
			return j, true
		}
		j++
	}
	return i, false
}

func isIdentStart(c byte) bool {
	return c == '_' || c == '$' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}
