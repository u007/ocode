package tool

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"

	"github.com/u007/ocode/internal/paths"
	"github.com/u007/ocode/internal/pathscope"
)

// maxUnscopedFiles caps how many files an unscoped grep (no path, no
// include) will actually open before it stops — see the comment in
// GrepTool.ExecuteCtx for why unscoped defaults to the whole project root.
const maxUnscopedFiles = 5000

// maxGrepFileBytes caps how much of any single file a grep scans. Source
// files are far below it; the cap exists so one pathologically large file
// (multi-GB log, minified bundle, core dump) cannot balloon the walk's peak
// memory when content IS scanned (the old os.ReadFile loaded every file
// whole). Content past the cap is skipped, not silently counted as matched.
var maxGrepFileBytes = int64(16 << 20) // 16 MiB per file, var so tests can shrink it

// readGrepPrefix reads up to maxGrepFileBytes of a file and reports whether
// content continues past it. size (the walk's FileInfo.Size) sizes the one
// allocation exactly — small files never pay for the cap-sized buffer the
// naive version allocated per file. truncated is exact for regular files:
// size > cap means content exists past the cap. A size probe (one ReadAt
// past the cap) covers files whose size changed between Stat and read.
func readGrepPrefix(path string, size int64) (content []byte, truncated bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	n := min(max(size, 0), maxGrepFileBytes)
	buf := make([]byte, n)
	nr, rerr := io.ReadFull(f, buf)
	if rerr != nil && rerr != io.EOF && rerr != io.ErrUnexpectedEOF {
		return nil, false, rerr
	}
	content = buf[:nr]
	truncated = size > maxGrepFileBytes
	if nr == len(buf) && !truncated {
		// Size could have grown since Stat; probe one byte past the cap.
		var probe [1]byte
		pn, perr := f.ReadAt(probe[:], maxGrepFileBytes)
		truncated = pn > 0
		if perr != nil && perr != io.EOF {
			return content, truncated, perr
		}
	}
	return content, truncated, nil
}

// maybeFreeOSMemory returns freed-but-retained heap pages to the OS after a
// large tree walk. Glob/grep over a big tree can spike the heap by gigabytes
// of short-lived allocations; Go's background scavenger returns those pages
// over minutes, so RSS otherwise sits inflated long after the call finishes.
// The forced GC only runs when the runtime is holding >512MB of idle heap,
// so steady-state calls never pay its cost.
func maybeFreeOSMemory() {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	if ms.HeapIdle-ms.HeapReleased > 512<<20 {
		debug.FreeOSMemory()
	}
}

// resolveSearchRoot anchors a search tool's path parameter on the session's
// project root (WithWorkDir context) instead of the process cwd. The server
// hosts sessions for many projects in one process — and the desktop shell
// launched from Finder has cwd "/" — so "." would walk the wrong tree (or the
// entire disk). The project root is the containment boundary; the base for an
// empty or relative path is the chat's active cwd (WithActiveCwd) when one is
// set, else the project root. So a chat started in a subfolder searches from
// that folder, may reach a sibling with "../x", and an absolute path is accepted
// anywhere inside the project. Anything that escapes the project (an absolute
// path, or "../../" from the base) is refused, checked after Clean and
// EvalSymlinks as confinedPath does. With no workDir in ctx (tests, TUI direct
// calls) the previous cwd-relative behavior is preserved exactly.
func resolveSearchRoot(ctx context.Context, path string) (string, error) {
	root := workDirFromContext(ctx)
	cleaned := filepath.Clean(path)
	if cleaned == "." {
		cleaned = ""
	}
	if root == "" {
		// No project root in ctx: the legacy cwd-relative behavior.
		if cleaned == "" {
			return ".", nil
		}
		return cleaned, nil
	}
	base := execDirFromContext(ctx)
	if cleaned == "" {
		return base, nil
	}
	expanded := expandTilde(cleaned)
	var abs string
	if filepath.IsAbs(expanded) {
		abs = filepath.Clean(expanded)
	} else {
		abs = filepath.Join(base, expanded)
	}
	// Fast path: if Clean already shows it is inside root, no symlink probe needed.
	// Still verify via EvalSymlinks to block symlink escapes.
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		dir := filepath.Dir(abs)
		resolvedDir, dirErr := filepath.EvalSymlinks(dir)
		if dirErr != nil {
			return "", fmt.Errorf("path %q is outside the working directory", path)
		}
		resolved = filepath.Join(resolvedDir, filepath.Base(abs))
	}
	resolved = filepath.Clean(resolved)
	wdResolved, ok := normalizeRootPath(root)
	if !ok {
		return "", fmt.Errorf("could not resolve working directory")
	}
	if pathWithinRoot(resolved, wdResolved) {
		return resolved, nil
	}
	for _, extra := range getExtraAllowedRootsForContext(ctx) {
		if nr, ok := normalizeRootPath(extra); ok && pathWithinRoot(resolved, nr) {
			return resolved, nil
		}
	}
	// Allow temp dir walks (tests use TempDir, and /tmp is safe).
	if pathscope.IsTempDir(resolved) {
		return resolved, nil
	}
	// Allow walks inside ocode's global config dir (skills/, plugins/, config
	// files). It is a pre-authorized root in the permission layer, so grep/glob/
	// list must be able to scope there too. pathWithinRoot is prefix-boundary
	// safe: the parent ~/.config and sibling dirs stay out of scope.
	if configDir, err := paths.GlobalConfigDir(); err == nil {
		if cfgResolved, ok := normalizeRootPath(configDir); ok && pathWithinRoot(resolved, cfgResolved) {
			return resolved, nil
		}
	}
	// Allow walks rooted at the fixed global git-ignore files. The permission
	// layer pre-authorizes these exact files; search scoping must agree.
	// Exact-file match only (normalize + equality), so ~/.config and $HOME
	// stay out of scope. The match is on the file itself — a directory walk
	// rooted at its parent dir still resolves outside and stays confined.
	for _, ignoreFile := range paths.GitIgnoreFiles() {
		if ignoreResolved, ok := normalizeRootPath(ignoreFile); ok && resolved == ignoreResolved {
			return resolved, nil
		}
	}
	return "", fmt.Errorf("path %q is outside the working directory", path)
}

// searchDisplayPath converts an absolute walk path under root back to the
// path the model should see: relative to the search root, re-prefixed with
// the original (relative) path parameter so results stay resolvable against
// the project root by the file tools.
func searchDisplayPath(root, origPath, p string) string {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return p
	}
	if origPath != "" && !filepath.IsAbs(origPath) {
		return filepath.Join(origPath, rel)
	}
	if origPath != "" {
		// Absolute path param: keep results absolute.
		return p
	}
	return rel
}

const globMaxResults = 100

type GlobTool struct{}

func (t GlobTool) Name() string        { return "glob" }
func (t GlobTool) Description() string { return "Find files by pattern matching" }
func (t GlobTool) Parallel() bool      { return true }
func (t GlobTool) Definition() map[string]interface{} {
	return map[string]interface{}{
		"name":        "glob",
		"description": fmt.Sprintf("Find files by pattern matching. Supports ** for recursive matching (e.g. **/*.js, src/**/*.ts). Results sorted by modification time, capped at %d.", globMaxResults),
		"parameters": map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"pattern": map[string]interface{}{
					"type":        "string",
					"description": "Glob pattern like **/*.js or src/**/*.ts",
				},
				"path": map[string]interface{}{
					"type":        "string",
					"description": "Optional base directory to search in (default: project root)",
				},
				"intent": map[string]interface{}{
					"type":        "string",
					"description": "Required. One sentence stating what you are looking for and why. A relevance judge scores each matched file against this intent and omits files that are clearly out of scope; an empty intent skips that filtering.",
				},
			},
			"required": []string{"pattern", "intent"},
		},
	}
}

type globMatch struct {
	path  string
	mtime int64
}

func (t GlobTool) Execute(args json.RawMessage) (string, error) {
	return t.ExecuteCtx(context.Background(), args)
}

func (t GlobTool) ExecuteCtx(ctx context.Context, args json.RawMessage) (string, error) {
	defer maybeFreeOSMemory()
	var params struct {
		Pattern string   `json:"pattern"`
		Path    string   `json:"path"`
		Ignore  []string `json:"ignore"`
		// Intent anchors the relevance judge; empty skips judging.
		Intent string `json:"intent"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return "", err
	}

	if len(params.Pattern) > 500 {
		return "", fmt.Errorf("pattern too long (max 500 characters)")
	}
	searchDir, err := resolveSearchRoot(ctx, params.Path)
	if err != nil {
		return "", err
	}

	ign := NewIgnoreMatcher(searchDir, params.Ignore)
	gm := newGlobMatcher(params.Pattern)
	pol := searchPolicyFromContext(ctx)

	var matches []globMatch
	walkErr := filepath.Walk(searchDir, func(path string, info os.FileInfo, err error) error {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if err != nil {
			return nil
		}
		if path == "." || path == searchDir {
			return nil
		}

		if ign.IsIgnored(path, info.IsDir()) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if pol.blocks(path) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if info.IsDir() {
			if info.Name() == ".git" || info.Name() == "node_modules" || info.Name() == veloStoreDirName {
				return filepath.SkipDir
			}
			return nil
		}

		rel, err := filepath.Rel(searchDir, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)

		if gm.matches(rel) {
			matches = append(matches, globMatch{
				path:  searchDisplayPath(searchDir, params.Path, path),
				mtime: info.ModTime().UnixNano(),
			})
		}
		return nil
	})
	if cerr := ctx.Err(); cerr != nil {
		return "", cerr
	}
	if walkErr != nil {
		return "", fmt.Errorf("glob failed: %w", walkErr)
	}

	sort.Slice(matches, func(i, j int) bool {
		return matches[i].mtime > matches[j].mtime
	})

	totalMatches := len(matches)
	truncated := false
	if totalMatches > globMaxResults {
		matches = matches[:globMaxResults]
		truncated = true
	}

	if len(matches) == 0 {
		return "No files matched", nil
	}

	// The mtime-descending order glob already computed is the pre-judge order
	// the candidate cap samples from. A nil judge leaves the output
	// byte-identical; a failure is disclosed in a footer.
	judgeResults := make([]SearchResult, len(matches))
	for i, m := range matches {
		judgeResults[i] = SearchResult{Path: m.path}
	}
	outcome := runSearchJudge(ctx, "glob", params.Intent, map[string]string{
		"pattern": params.Pattern,
		"path":    params.Path,
	}, judgeResults)
	if outcome.AllVetoed() {
		return searchJudgeAllVetoedMessage(outcome.Judged, `"pattern"/"path"`), nil
	}

	kept := outcome.KeptPaths()
	paths := make([]string, 0, len(matches))
	for _, m := range matches {
		if kept[m.path] {
			paths = append(paths, m.path)
		}
	}

	result := strings.Join(paths, "\n")
	if truncated {
		result += fmt.Sprintf("\n\n... (%d files matched, showing first %d)", totalMatches, globMaxResults)
	}

	return result + outcome.Footer(), nil
}

// globMatcher holds a glob pattern compiled once so per-file matching inside
// a filepath.Walk never recompiles. A ** pattern previously went through
// regexp.MatchString on every visited file, which recompiled the regex per
// file and dominated allocation on large trees.
type globMatcher struct {
	pattern string
	re      *regexp.Regexp // non-nil only for ** patterns that compiled
}

func newGlobMatcher(pattern string) *globMatcher {
	pattern = filepath.ToSlash(pattern)
	m := &globMatcher{pattern: pattern}
	if strings.Contains(pattern, "**") {
		re, err := regexp.Compile("^" + globToRegex(pattern) + "$")
		if err != nil {
			// intentionally not logged: matches prior regexp.MatchString
			// behavior where an uncompilable pattern simply matched nothing
			return m
		}
		m.re = re
	}
	return m
}

func (m *globMatcher) matches(path string) bool {
	if strings.Contains(m.pattern, "**") {
		return m.re != nil && m.re.MatchString(path)
	}

	matched, _ := filepath.Match(m.pattern, path)
	if matched {
		return true
	}

	matched, _ = filepath.Match(m.pattern, "./"+path)
	return matched
}

func globToRegex(pattern string) string {
	var re strings.Builder
	parts := strings.Split(pattern, "/")
	needSlash := false
	for _, part := range parts {
		if part == "**" {
			// ** matches zero or more path segments (including none), so
			// **/foo.txt also matches foo.txt at the root.
			re.WriteString("(?:.*/)?")
			needSlash = false
			continue
		}
		if needSlash {
			re.WriteString("/")
		}
		needSlash = true
		for _, ch := range part {
			switch ch {
			case '*':
				re.WriteString("[^/]*")
			case '?':
				re.WriteString("[^/]")
			case '.', '+', '(', ')', '[', ']', '{', '}', '^', '$', '|', '\\':
				re.WriteString("\\")
				re.WriteRune(ch)
			default:
				re.WriteRune(ch)
			}
		}
	}
	return re.String()
}

// grepParams is the shared parameter shape for the grep tools. The plain-Go
// walker (GrepTool) and the ripgrep route (RgrepTool) accept the same params
// and share format/semantics; the json tags match each tool's own schema.
type grepParams struct {
	Pattern    string   `json:"pattern"`
	Path       string   `json:"path"`
	Include    string   `json:"include"`
	OutputMode string   `json:"output_mode"`
	Multiline  bool     `json:"multiline"`
	Ignore     []string `json:"ignore"`
	// Intent is the caller's stated purpose for the search. It is the anchor
	// the relevance judge scores candidates against; an empty intent skips the
	// judge (the agent logs intent-missing) rather than erroring — required in
	// the schema is a teaching device, not enforcement.
	Intent string `json:"intent"`
}

type GrepTool struct{}

func (t GrepTool) Name() string { return "grep" }
func (t GrepTool) Description() string {
	return "Fast plain text/regex search across file contents"
}
func (t GrepTool) Parallel() bool { return true }
func (t GrepTool) Definition() map[string]interface{} {
	return map[string]interface{}{
		"name":        "grep",
		"description": "Fast plain text/regex search across file contents. Use this for exact strings, logs, config keys, comments, and non-structural matches. When ripgrep is installed the search runs through it: files ignored by .gitignore/.ignore (build output, vendored or generated code) and node_modules are skipped, and patterns use ripgrep (Rust) regex syntax; without ripgrep a built-in walker runs. For symbol-name semantic queries (references/definition/callers), use the 'ast' tool when enabled. To search for multiple distinct patterns, call this tool once per pattern as separate parallel calls in the same message — do not chain multiple searches in one bash command.",
		"parameters": map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"pattern": map[string]interface{}{
					"type":        "string",
					"description": "Regular expression pattern",
				},
				"path": map[string]interface{}{
					"type":        "string",
					"description": "Optional path to search in (default: project root)",
				},
				"include": map[string]interface{}{
					"type":        "string",
					"description": "Optional glob pattern to filter files (e.g. *.go, **/*.tsx)",
				},
				"intent": map[string]interface{}{
					"type":        "string",
					"description": "Required. One sentence stating what you are looking for and why. A relevance judge scores each matching file against this intent and omits files that are clearly out of scope; an empty intent skips that filtering.",
				},
				"output_mode": map[string]interface{}{
					"type":        "string",
					"enum":        []string{"files_with_matches", "content", "count"},
					"description": "Output format: files_with_matches (paths only), content (lines with matches), count (match count per file). Default: content.",
				},
				"multiline": map[string]interface{}{
					"type":        "boolean",
					"description": "Enable multiline matching where . matches newlines (default: false)",
				},
			},
			"required": []string{"pattern", "intent"},
		},
	}
}

func (t GrepTool) Execute(args json.RawMessage) (string, error) {
	return t.ExecuteCtx(context.Background(), args)
}

func (t GrepTool) ExecuteCtx(ctx context.Context, args json.RawMessage) (string, error) {
	// With ripgrep installed, grep runs through it: same params and output
	// shape, but the search uses rg's engine instead of the in-process walk
	// below (the Definition description discloses the behavioural differences).
	// The walk is the fallback for machines without rg, and for an rg that
	// cannot be started.
	if rgBinResolver() != "" {
		out, err := (&RgrepTool{}).run(ctx, args, "grep")
		if !errors.Is(err, errRgUnavailable) {
			return out, err
		}
	}
	defer maybeFreeOSMemory()
	var params grepParams
	if err := json.Unmarshal(args, &params); err != nil {
		return "", err
	}

	searchRoot, err := resolveSearchRoot(ctx, params.Path)
	if err != nil {
		return "", err
	}
	if len(params.Pattern) > 500 {
		return "", fmt.Errorf("pattern too long (max 500 characters)")
	}
	if params.OutputMode == "" {
		params.OutputMode = "content"
	}

	var re *regexp.Regexp
	if params.Multiline {
		re, err = regexp.Compile(`(?s)` + params.Pattern)
	} else {
		re, err = regexp.Compile(params.Pattern)
	}
	if err != nil {
		return "", fmt.Errorf("invalid regex: %w", err)
	}

	ign := NewIgnoreMatcher(searchRoot, params.Ignore)
	type fileResult struct {
		path  string
		count int
		// lines is the rendered content block (content mode only).
		lines []string
		// sample is the first few matching lines in "L<n>:<text>" form, kept in
		// every output_mode so the relevance judge sees where the file matched.
		sample []string
	}
	var fileResults []fileResult

	// Reused across every file in this walk instead of allocating a fresh
	// 1MB scanner buffer per file — on an unscoped, repo-wide grep that was
	// the dominant allocation source (thousands of 1MB buffers for one call).
	scanBuf := make([]byte, 0, min(int(maxGrepFileBytes), 1024*1024))

	// Guard against an unscoped grep (no path, no include) turning into a
	// full-repo read: without either filter, resolveSearchRoot anchors on
	// the whole project root, so this is the same blast radius as `find .
	// -exec cat {} \;` piped to a matcher. Cap the number of files actually
	// opened and bail out with a note telling the caller to narrow scope,
	// rather than silently reading tens of thousands of files.
	unscoped := params.Path == "" && params.Include == ""
	filesRead := 0
	truncated := false
	var includeMatcher *globMatcher
	if params.Include != "" {
		includeMatcher = newGlobMatcher(params.Include)
	}

	pol := searchPolicyFromContext(ctx)
	walkErr := filepath.Walk(searchRoot, func(p string, info os.FileInfo, werr error) error {
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if werr != nil {
			return nil
		}
		// A blocked entry is never opened: the check precedes readGrepPrefix.
		if pol.blocks(p) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if ign.IsIgnored(p, info.IsDir()) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if info.IsDir() {
			if info.Name() == ".git" || info.Name() == "node_modules" || info.Name() == veloStoreDirName {
				return filepath.SkipDir
			}
			if unscoped {
				switch info.Name() {
				case "vendor", "dist", "build", ".next", "target":
					return filepath.SkipDir
				}
			}
			return nil
		}

		display := searchDisplayPath(searchRoot, params.Path, p)
		if includeMatcher != nil && !includeMatcher.matches(filepath.ToSlash(display)) {
			return nil
		}

		if unscoped && filesRead >= maxUnscopedFiles {
			truncated = true
			return filepath.SkipAll
		}
		filesRead++

		content, capped, readErr := readGrepPrefix(p, info.Size())
		if readErr != nil {
			return nil
		}

		if params.Multiline {
			if re.Match(content) {
				count := len(re.FindAllIndex(content, -1))
				fr := fileResult{path: display, count: count}
				if params.OutputMode == "content" {
					for _, match := range re.FindAll(content, -1) {
						fr.lines = append(fr.lines, string(match))
					}
				}
				for _, match := range re.FindAll(content, -1) {
					if len(fr.sample) >= searchJudgeSampleLines {
						break
					}
					block := string(match)
					if nl := strings.IndexByte(block, '\n'); nl >= 0 {
						block = block[:nl]
					}
					fr.sample = append(fr.sample, block)
				}
				if capped {
					fr.lines = append(fr.lines, fmt.Sprintf("[file larger than the %d-byte scan cap — past-cap content not searched]", maxGrepFileBytes))
				}
				fileResults = append(fileResults, fr)
			}
		} else {
			var fr fileResult
			fr.path = display
			scanner := bufio.NewScanner(bytes.NewReader(content))
			scanner.Buffer(scanBuf, int(maxGrepFileBytes))
			lineNum := 1
			for scanner.Scan() {
				// Match on the scanner's bytes and only build a string for lines
				// that match: most lines do not, and Text() allocated for each.
				raw := scanner.Bytes()
				if re.Match(raw) {
					line := string(raw)
					fr.count++
					if params.OutputMode == "content" {
						fr.lines = append(fr.lines, fmt.Sprintf("%d:%s", lineNum, line))
					}
					if len(fr.sample) < searchJudgeSampleLines {
						fr.sample = append(fr.sample, fmt.Sprintf("L%d:%s", lineNum, line))
					}
				}
				lineNum++
			}
			if fr.count > 0 && capped {
				fr.lines = append(fr.lines, fmt.Sprintf("%d:[file larger than the %d-byte scan cap — past-cap content not searched]", lineNum, maxGrepFileBytes))
			}
			if fr.count > 0 {
				fileResults = append(fileResults, fr)
			}
		}
		return nil
	})

	if cerr := ctx.Err(); cerr != nil {
		return "", cerr
	}
	if walkErr != nil {
		return "", fmt.Errorf("grep failed: %w", walkErr)
	}

	if len(fileResults) == 0 {
		if truncated {
			return fmt.Sprintf("No matches found in the first %d files (search stopped there — no path/include filter was given for a repo-wide search). Narrow with \"path\" or \"include\" to search the rest.", maxUnscopedFiles), nil
		}
		return "No matches found", nil
	}

	// Build the structured result set and run the relevance judge between
	// collection and formatting. A nil judge (TypeSafe not connected) leaves the
	// output byte-identical to before; a judge failure renders everything and is
	// disclosed in a footer. The candidate cap never drops a result.
	judgeResults := make([]SearchResult, len(fileResults))
	for i, fr := range fileResults {
		judgeResults[i] = SearchResult{
			Path:    fr.path,
			Count:   fr.count,
			Summary: strings.Join(fr.sample, "\n"),
		}
	}
	outcome := runSearchJudge(ctx, "grep", params.Intent, map[string]string{
		"pattern": params.Pattern,
		"path":    params.Path,
		"include": params.Include,
	}, judgeResults)

	if outcome.AllVetoed() {
		return searchJudgeAllVetoedMessage(outcome.Judged, `"pattern"/"include"`), nil
	}

	kept := outcome.KeptPaths()

	var b strings.Builder
	first := true
	for _, fr := range fileResults {
		if !kept[fr.path] {
			continue
		}
		if !first {
			b.WriteString("\n")
		}
		first = false
		writeSearchResultBlock(&b, params.OutputMode, fr.path, fr.count, fr.lines)
	}

	if truncated {
		b.WriteString(fmt.Sprintf("\n\n[stopped after %d files — no \"path\"/\"include\" filter was given for a repo-wide search; narrow scope to see the rest]", maxUnscopedFiles))
	}

	// Same output cap the bash tool uses (truncateOutput, exec.go) — bounds
	// the response even for a properly scoped grep whose pattern matches
	// pervasively (e.g. a common token across a large "include" set). The judge
	// runs before this cap; the disclosure footer is appended after it so a
	// truncation cannot hide the fact that results were filtered.
	return truncateOutput(strings.TrimRight(b.String(), "\n")) + outcome.Footer(), nil
}

type ListTool struct{}

func (t ListTool) Name() string        { return "list" }
func (t ListTool) Description() string { return "List files and directories in a given path" }
func (t ListTool) Parallel() bool      { return true }
func (t ListTool) Definition() map[string]interface{} {
	return map[string]interface{}{
		"name":        "list",
		"description": "List files and directories in a given path",
		"parameters": map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"path": map[string]interface{}{
					"type":        "string",
					"description": "Optional path to list (default: current directory)",
				},
				"pattern": map[string]interface{}{
					"type":        "string",
					"description": "Optional glob pattern to filter results",
				},
			},
		},
	}
}

func (t ListTool) Execute(args json.RawMessage) (string, error) {
	return t.ExecuteCtx(context.Background(), args)
}

func (t ListTool) ExecuteCtx(ctx context.Context, args json.RawMessage) (string, error) {
	var params struct {
		Path    string   `json:"path"`
		Pattern string   `json:"pattern"`
		Ignore  []string `json:"ignore"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return "", err
	}

	listDir, err := resolveSearchRoot(ctx, params.Path)
	if err != nil {
		return "", err
	}
	if cerr := ctx.Err(); cerr != nil {
		return "", cerr
	}

	ign := NewIgnoreMatcher(listDir, params.Ignore)
	entries, err := os.ReadDir(listDir)
	if err != nil {
		return "", fmt.Errorf("failed to list directory %s: %w", listDir, err)
	}

	pol := searchPolicyFromContext(ctx)
	var results []string
	for _, e := range entries {
		if cerr := ctx.Err(); cerr != nil {
			return "", cerr
		}
		name := e.Name()
		fullPath := filepath.Join(listDir, name)
		if ign.IsIgnored(fullPath, e.IsDir()) {
			continue
		}
		if pol.blocks(fullPath) {
			continue
		}

		if params.Pattern != "" {
			matched, _ := filepath.Match(params.Pattern, name)
			if !matched {
				continue
			}
		}

		if e.IsDir() {
			name += "/"
		}
		results = append(results, name)
	}

	if len(results) == 0 {
		return "Empty directory", nil
	}

	return strings.Join(results, "\n"), nil
}
