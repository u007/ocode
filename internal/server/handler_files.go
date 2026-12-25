package server

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"os/exec"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/u007/ocode/internal/projects"
	"github.com/u007/ocode/internal/remote"
	"github.com/u007/ocode/internal/tool"
)

type FileNode struct {
	Name      string     `json:"name"`
	Path      string     `json:"path"`
	IsDir     bool       `json:"is_dir"`
	Children  []FileNode `json:"children,omitempty"`
	GitStatus string     `json:"git_status,omitempty"`
}

func (h *Handler) HandleFileTree(w http.ResponseWriter, r *http.Request) {
	// Remote project (?host=): run the walk on the remote host.
	if hostParam(r) != "" {
		h.remoteFileTree(w, r)
		return
	}
	root := r.URL.Query().Get("path")
	if root == "" {
		// Anchor to the server's project root, not the process CWD: a
		// Finder-launched desktop .app starts with cwd "/" and serve may be
		// started from anywhere, so "."-relative trees list the wrong
		// directory (the whole filesystem on desktop).
		root = h.workDir
	}
	if root == "" {
		writeError(w, http.StatusBadRequest, "server has no working directory configured")
		return
	}
	// Resolve relative roots against the anchored workDir so they are stable
	// regardless of the process CWD, and confine an explicit ?path= to the
	// workDir so the endpoint cannot be used to list arbitrary directories.
	// Traversal is checked on the raw query value: Join+Cleans would collapse
	// "link/../escape" and hide the ".." the OS resolves after the symlink.
	if raw := r.URL.Query().Get("path"); raw != "" && containsDotDot(raw) {
		writeError(w, http.StatusBadRequest, "path outside working directory")
		return
	}
	if !filepath.IsAbs(root) && h.workDir != "" {
		root = filepath.Join(h.workDir, root)
	}
	// matchedRoot is the specific project root or extra-allowed-path that
	// contains the requested root, when one was given explicitly; it becomes
	// the anchor for returned Path values below. An implicit request (no
	// ?path=) always means "the server's own project", so it anchors to
	// workDir directly without needing a match.
	matchedRoot := h.workDir
	if browse := r.URL.Query().Get("root"); browse != "" {
		// The UI names the folder it is browsing: node paths come back relative
		// to it, at any depth, so a nested expand keeps the same anchor.
		anchor, errMsg := fileTreeBrowseRoot(browse, root)
		if errMsg != "" {
			writeError(w, http.StatusBadRequest, errMsg)
			return
		}
		matchedRoot = anchor
	} else if r.URL.Query().Get("path") != "" {
		if h.workDir == "" {
			writeError(w, http.StatusBadRequest, "server has no working directory configured; explicit path not allowed")
			return
		}
		dir, ok := h.fileTreeRootForEditor(root)
		if !ok {
			writeError(w, http.StatusBadRequest, "path outside working directory")
			return
		}
		matchedRoot = dir
	}

	// Depth cap for the returned tree. The default (4) preserves the
	// historical behavior of listing files nested up to four levels; depth=0
	// returns the full tree (the file picker needs every file, not just the
	// shallow ones).
	maxDepth := 4
	if raw := r.URL.Query().Get("depth"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			maxDepth = n
		}
	}

	base, err := filepath.Abs(root)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// A requested subtree that no longer exists is a 404, not a 500: the
	// frontend lazily expands directories and persists that expansion, so a
	// folder deleted/renamed while another project was active arrives here as
	// a stale request. buildFileTree's os.Stat error would otherwise surface
	// as a generic internal error the UI treats as a failure.
	if _, statErr := os.Stat(base); statErr != nil {
		if os.IsNotExist(statErr) {
			writeError(w, http.StatusNotFound, "directory not found")
			return
		}
		writeError(w, http.StatusInternalServerError, statErr.Error())
		return
	}
	// Anchor returned Path values to matchedRoot (the project root or extra
	// dir the request resolved into) rather than to the requested subtree:
	// the frontend re-requests a subdirectory's children by passing a
	// child's Path straight back as ?path=, so those paths must stay valid
	// (relative to the same fixed root) no matter how deep the query root
	// is, or a second-level expand silently resolves to the wrong directory
	// and renders empty.
	anchor := base
	if matchedRoot != "" {
		if absMatchedRoot, err := filepath.Abs(matchedRoot); err == nil {
			anchor = absMatchedRoot
		}
	}
	showHidden := parseBoolParam(r.URL.Query().Get("show_hidden"))
	walk := &fileTreeWalk{limit: maxTreeNodes}
	node, err := buildFileTree(anchor, base, 0, maxDepth, walk, map[string]bool{}, showHidden)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if node.Children == nil {
		node.Children = []FileNode{}
	}
	// Probe once. Use git itself so worktrees and non-standard layouts are
	// recognised, not just a literal ".git" directory entry. rev-parse never
	// takes an optional lock, so the bounded helper's gitexec.Env() is inert
	// here; the deadline is what matters.
	out, err := gitRunInDirTimeout(r.Context(), anchor, "rev-parse", "--is-inside-work-tree")
	isGitRepo := err == nil && out == "true"
	var exitErr *exec.ExitError
	if errors.Is(err, context.DeadlineExceeded) {
		slog.Warn("file tree: git repo probe timed out", "dir", anchor, "bound", worktreeGitTimeout, "err", err)
	} else if err != nil && !errors.As(err, &exitErr) {
		logGitStatusProbeError(anchor, "rev-parse --is-inside-work-tree", err)
	}
	// intentionally not logged: rev-parse exits non-zero outside a work tree,
	// which is the normal non-repo answer, and a client disconnect is benign.
	// Annotate with git status badges (M/?/A/D/R) only when this is a repo.
	if isGitRepo {
		if m := gitStatusMapForDir(r.Context(), anchor); len(m) > 0 {
			annotateFileTreeGitStatus(&node, anchor, m)
		}
	}
	writeJSON(w, http.StatusOK, FileTreeResponse{
		Children:  node.Children,
		Truncated: walk.truncated,
		IsGitRepo: isGitRepo,
	})
}

// FileTreeResponse wraps the top-level entries returned by HandleFileTree.
// Truncated is true when buildFileTree hit maxTreeNodes and stopped walking
// before covering the whole tree, so the frontend can warn instead of
// silently rendering an incomplete tree as if it were complete.
// IsGitRepo reports whether anchor is inside a git working tree, so the
// frontend can enable/disable git actions in the file-tree context menu.
type FileTreeResponse struct {
	Children  []FileNode `json:"children"`
	Truncated bool       `json:"truncated"`
	IsGitRepo bool       `json:"is_git_repo"`
}

// gitStatusMapForDir runs `git status --short` in dir and returns a map
// of relative path -> badge (M/?/A/D/R), mirroring the TUI's
// parseGitStatusShort. dir must already be a work tree: the caller probes
// that once, so this does not run rev-parse. Returns nil when there are no
// changes or on error (logged). Uses git plumbing so worktrees (where .git is
// a file) are handled. The status run uses the worktreeGitTimeout deadline and
// ctx (the request), with gitexec.Env() so the badge probe never takes
// .git/index.lock.
func gitStatusMapForDir(ctx context.Context, dir string) map[string]string {
	// Raw, not trimmed: the first status line can start with the space of an
	// unstaged change (" M a.txt"), which the parser below depends on.
	out, err := gitRunInDirTimeoutRaw(ctx, dir, "-c", "core.quotepath=false", "status", "--short")
	if err != nil {
		logGitStatusProbeError(dir, "status --short", err)
		return nil
	}
	m := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if len(line) < 4 {
			continue
		}
		code := strings.TrimSpace(line[:2])
		p := strings.TrimSpace(line[3:])
		if idx := strings.LastIndex(p, " -> "); idx >= 0 {
			p = p[idx+4:]
		}
		badge := "M"
		if strings.Contains(code, "?") {
			badge = "?"
		} else if strings.Contains(code, "A") {
			badge = "A"
		} else if strings.Contains(code, "D") {
			badge = "D"
		} else if strings.Contains(code, "R") {
			badge = "R"
		}
		m[p] = badge
	}
	if len(m) == 0 {
		return nil
	}
	return m
}

// logGitStatusProbeError records a file-tree git probe that failed for a reason
// other than "not a repository". A client that went away is debug-only; a
// deadline, a missing git binary or a failing status is a real fault.
func logGitStatusProbeError(dir, attempted string, err error) {
	if errors.Is(err, context.Canceled) {
		slog.Debug("file tree: git probe cancelled by client", "dir", dir, "git", attempted, "err", err)
		return
	}
	slog.Warn("file tree: git probe failed", "dir", dir, "git", attempted, "bound", worktreeGitTimeout, "err", err)
}

func annotateFileTreeGitStatus(node *FileNode, anchor string, m map[string]string) {
	if !node.IsDir {
		if badge, ok := m[node.Path]; ok {
			node.GitStatus = badge
		} else {
			norm := filepath.ToSlash(node.Path)
			if badge, ok := m[norm]; ok {
				node.GitStatus = badge
			}
		}
	}
	for i := range node.Children {
		annotateFileTreeGitStatus(&node.Children[i], anchor, m)
	}
	// Propagate child git status to parent directories so a folder containing
	// only untracked/modified files still shows a badge, rather than appearing
	// clean while its children are dirty.
	if node.IsDir && node.GitStatus == "" {
		for _, child := range node.Children {
			if child.GitStatus != "" {
				node.GitStatus = child.GitStatus
				break
			}
		}
	}
}

// FileSearchResult is one matching line for the content search endpoint.
type FileSearchResult struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

type FileSearchResponse struct {
	Results   []FileSearchResult `json:"results"`
	Truncated bool               `json:"truncated"`
	Total     int                `json:"total"`
	HasMore   bool               `json:"has_more"`
	Capped    bool               `json:"capped,omitempty"`
}

const (
	// maxSearchFileSize is the largest file whose contents are inspected.
	maxSearchFileSize = 1 << 20 // 1 MiB
	// maxSearchResults caps how many matches a single search returns. Beyond
	// this the scan stops and the response/stream reports capped=true.
	maxSearchResults = 5000
	// maxSearchPageSize clamps the limit param of the paginated endpoint.
	maxSearchPageSize = 100
	// searchStreamBatchSize and searchStreamBatchInterval drive the stream
	// endpoint's hybrid batching: a batch is flushed when it reaches this many
	// results OR this much time has elapsed since the previous flush, so a
	// slow walk still produces regular progress frames.
	searchStreamBatchSize     = 25
	searchStreamBatchInterval = 100 * time.Millisecond
)

// fileSearchParams are the validated inputs shared by HandleFileSearch and
// HandleFileSearchStream.
type fileSearchParams struct {
	query          string
	anchor         string // absolute root to walk
	ignoreRoot     string // root the ignore files load from and paths match against; "" means anchor
	keywords       []string
	exts           []string
	ignorePatterns []string
	regex          bool
	caseSensitive  bool
	wholeWord      bool
	includeIgnored bool
}

func parseBoolParam(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// compileFileSearchPattern mirrors internal/tui/files_search.go:compileContentSearchPattern
// but lives in the server so the API and TUI stay in sync.
func compileFileSearchPattern(query string, caseSensitive, wholeWord, isRegex bool) (*regexp.Regexp, error) {
	pattern := query
	if !isRegex {
		pattern = regexp.QuoteMeta(pattern)
	}
	if wholeWord {
		pattern = `(?:^|[^\pL\pN_])(?:` + pattern + `)(?:$|[^\pL\pN_])`
	}
	if !caseSensitive {
		pattern = `(?i:` + pattern + `)`
	}
	return regexp.Compile(pattern)
}

func parseIgnorePatterns(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for _, p := range strings.Split(raw, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		// Normalize to forward slashes for matching and keep the raw glob.
		out = append(out, p)
	}
	return out
}

// matchesIgnore checks if rel path (forward-slash relative to anchor) matches any ignore glob.
// Globs without "/" match the basename at any depth so "*.log" ignores any .log file.
// Patterns with "/" or "**" are matched against the full relative path.
func matchesIgnore(rel string, patterns []string) bool {
	if len(patterns) == 0 || rel == "" {
		return false
	}
	relSlash := filepath.ToSlash(rel)
	lowerRel := strings.ToLower(relSlash)
	base := filepath.Base(relSlash)
	lowerBase := strings.ToLower(base)
	for _, pat := range patterns {
		pat = strings.TrimSpace(pat)
		if pat == "" {
			continue
		}
		patSlash := filepath.ToSlash(pat)
		lowerPat := strings.ToLower(patSlash)
		// Pattern without slash → match basename only (any depth)
		if !strings.Contains(patSlash, "/") {
			if ok, _ := filepath.Match(lowerPat, lowerBase); ok {
				return true
			}
			// Also try direct case-sensitive match for exactness (already lower)
			continue
		}
		// Patterns with slash: support ** handling via recursive match
		if strings.Contains(lowerPat, "**") {
			if doublestarMatch(lowerPat, lowerRel) {
				return true
			}
			continue
		}
		if ok, _ := filepath.Match(lowerPat, lowerRel); ok {
			return true
		}
		// Also match "**/pat" implicitly for basename globs that slipped through? Already handled.
	}
	return false
}

func doublestarMatch(pattern, path string) bool {
	patParts := strings.Split(pattern, "/")
	pathParts := strings.Split(path, "/")
	return matchDoublestarParts(patParts, pathParts)
}

func matchDoublestarParts(patParts, pathParts []string) bool {
	// Simple recursive doublestar: ** matches zero or more segments.
	pi, pj := 0, 0
	for pi < len(patParts) && pj < len(pathParts) {
		if patParts[pi] == "**" {
			// ** at end matches rest
			if pi == len(patParts)-1 {
				return true
			}
			// Try to match ** as 0..n segments
			for k := pj; k <= len(pathParts); k++ {
				if matchDoublestarParts(patParts[pi+1:], pathParts[k:]) {
					return true
				}
			}
			return false
		}
		matched, _ := filepath.Match(patParts[pi], pathParts[pj])
		if !matched {
			return false
		}
		pi++
		pj++
	}
	// Consume trailing ** in pattern
	for pi < len(patParts) && patParts[pi] == "**" {
		pi++
	}
	return pi == len(patParts) && pj == len(pathParts)
}

// parseSearchParams validates the request and resolves the anchored walk root,
// following the same anchoring rules as HandleFileTree (see fileTreeRootFor).
// An empty query or keyword list is valid (yields no results); the returned
// params have an empty anchor in that case.
func (h *Handler) parseSearchParams(r *http.Request) (fileSearchParams, error) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		query = strings.TrimSpace(r.URL.Query().Get("query"))
	}
	if query == "" {
		return fileSearchParams{}, nil
	}
	root := r.URL.Query().Get("path")
	if root == "" {
		root = h.workDir
	}
	if root == "" {
		return fileSearchParams{}, errors.New("server has no working directory configured")
	}
	if !filepath.IsAbs(root) && h.workDir != "" {
		root = filepath.Join(h.workDir, root)
	}
	matchedRoot := h.workDir
	projectRoot := ""
	if r.URL.Query().Get("path") != "" {
		if h.workDir == "" {
			return fileSearchParams{}, errors.New("server has no working directory configured; explicit path not allowed")
		}
		dir, ok := h.fileTreeRootForEditor(root)
		if !ok {
			return fileSearchParams{}, errors.New("path outside working directory")
		}
		matchedRoot = dir
		// The project root that contains the request, before a granted
		// subfolder narrows the anchor below. Its .gitignore still applies.
		if project, ok := h.fileTreeRootFor(root); ok {
			projectRoot = project
		}
	}
	base, err := filepath.Abs(root)
	if err != nil {
		return fileSearchParams{}, errors.New("invalid path")
	}
	anchor := base
	if matchedRoot != "" {
		if abs, err := filepath.Abs(matchedRoot); err == nil {
			anchor = abs
		}
	}
	ignoreRoot := anchor
	if projectRoot != "" {
		if abs, err := filepath.Abs(projectRoot); err == nil && containedIn(anchor, abs) {
			ignoreRoot = abs
		}
	}
	// New filter flags (all default false to preserve existing case-insensitive literal behavior)
	isRegex := parseBoolParam(r.URL.Query().Get("regex"))
	if raw := r.URL.Query().Get("match"); raw != "" && strings.EqualFold(strings.TrimSpace(raw), "regex") {
		isRegex = true
	}
	caseSensitive := parseBoolParam(r.URL.Query().Get("caseSensitive"))
	if !caseSensitive {
		caseSensitive = parseBoolParam(r.URL.Query().Get("case"))
	}
	wholeWord := parseBoolParam(r.URL.Query().Get("wholeWord"))
	includeIgnored := parseBoolParam(r.URL.Query().Get("includeIgnored"))

	var keywords []string
	if !isRegex {
		// Keywords split preserves today's whitespace-AND semantics; case is deferred to matcher.
		keywords = strings.Fields(query)
		if len(keywords) == 0 {
			return fileSearchParams{}, nil
		}
	} else {
		// Regex mode validates the pattern eagerly so the client gets a 400 instead of empty results.
		if _, err := compileFileSearchPattern(query, caseSensitive, wholeWord, true); err != nil {
			return fileSearchParams{}, errors.New("invalid regex: " + err.Error())
		}
		keywords = []string{query}
	}
	var exts []string
	if raw := r.URL.Query().Get("exts"); raw != "" {
		for _, p := range strings.Split(raw, ",") {
			p = strings.TrimSpace(strings.ToLower(p))
			p = strings.TrimPrefix(p, "*.")
			p = strings.TrimPrefix(p, ".")
			p = strings.TrimPrefix(p, "*")
			if p != "" {
				exts = append(exts, p)
			}
		}
	}
	ignorePatterns := parseIgnorePatterns(r.URL.Query().Get("ignore"))
	if len(ignorePatterns) == 0 {
		ignorePatterns = parseIgnorePatterns(r.URL.Query().Get("exclude"))
	}
	return fileSearchParams{query: query, anchor: anchor, ignoreRoot: ignoreRoot, keywords: keywords, exts: exts, ignorePatterns: ignorePatterns, regex: isRegex, caseSensitive: caseSensitive, wholeWord: wholeWord, includeIgnored: includeIgnored}, nil
}

// searchFiles walks the tree rooted at anchor in filesystem order, invoking
// emit for every matching line until maxTotal matches are emitted, the context
// is cancelled, or emit returns an error (which aborts the walk and is
// returned as-is). It returns the number of matches emitted, whether the scan
// was stopped by the cap, and any aborting error (emit error or ctx.Err()).
// emit is called synchronously inside the walk.
//
// When includeIgnored is false, root .gitignore/.ignore patterns are honoured:
// matching files are skipped and matching directories are pruned whole (like
// git and ripgrep — a negation cannot re-include a file inside an excluded
// directory). The remote ripgrep path honours ignore files by default and
// --no-ignore under includeIgnored, so the two paths stay in step. Root-level
// ignore files only, mirroring internal/tui/files_search.go; nested ignore
// files are not loaded.
//
// newSearchLineMatcher compiles the per-line predicate shared by the local walk
// and the remote ripgrep stream. A regex query matches as one pattern; otherwise
// every keyword must match the line (whitespace-AND). Plain case-insensitive
// keywords are a lowercased substring test; case-sensitive or whole-word
// keywords compile one matcher per keyword via compileFileSearchPattern.
func newSearchLineMatcher(query string, keywords []string, isRegex, caseSensitive, wholeWord bool) (func(string) bool, error) {
	if isRegex && query != "" {
		re, err := compileFileSearchPattern(query, caseSensitive, wholeWord, true)
		if err != nil {
			return nil, err
		}
		return re.MatchString, nil
	}
	if (caseSensitive || wholeWord) && len(keywords) > 0 {
		res := make([]*regexp.Regexp, 0, len(keywords))
		for _, kw := range keywords {
			re, err := compileFileSearchPattern(kw, caseSensitive, wholeWord, false)
			if err != nil {
				return nil, err
			}
			res = append(res, re)
		}
		return func(line string) bool {
			for _, re := range res {
				if !re.MatchString(line) {
					return false
				}
			}
			return true
		}, nil
	}
	lowered := make([]string, len(keywords))
	for i, kw := range keywords {
		lowered[i] = strings.ToLower(kw)
	}
	return func(line string) bool {
		lower := strings.ToLower(line)
		for _, kw := range lowered {
			if !strings.Contains(lower, kw) {
				return false
			}
		}
		return true
	}, nil
}

func searchFiles(ctx context.Context, params fileSearchParams, maxTotal int, emit func(FileSearchResult) error) (int, bool, error) {
	anchor := params.anchor
	exts := params.exts
	ignorePatterns := params.ignorePatterns
	includeIgnored := params.includeIgnored
	// Precompile the matcher once so the per-line hot path is cheap.
	matchLine, err := newSearchLineMatcher(params.query, params.keywords, params.regex, params.caseSensitive, params.wholeWord)
	if err != nil {
		return 0, false, err
	}
	total := 0
	capped := false
	var abortErr error
	// Honour root .gitignore/.ignore unless the caller asked for ignored files
	// (the remote path's --no-ignore equivalent). Built once, before the walk.
	// The ignore files are the project root's, and paths are matched relative to
	// that root, so a search scoped to a subfolder still honours dist/ in the
	// root .gitignore (ripgrep and git behave the same way).
	ignoreRoot := params.ignoreRoot
	if ignoreRoot == "" {
		ignoreRoot = anchor
	}
	var ign *tool.IgnoreMatcher
	if !includeIgnored {
		ign = tool.NewIgnoreMatcher(ignoreRoot, nil)
	}
	_ = filepath.WalkDir(anchor, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if err := ctx.Err(); err != nil {
			abortErr = err
			return err
		}
		if d.IsDir() {
			name := d.Name()
			// velo's store is never source-navigable: exclude it even when
			// includeIgnored asks for ignored and hidden files.
			if name == veloStoreDirName {
				return filepath.SkipDir
			}
			// When includeIgnored is false (default) we skip common ignored dirs and hidden dirs.
			// When true we walk everything except we keep skipping .git to avoid huge noisy walks? Mirror TUI:
			// TUI only skips when !includeIgnored, otherwise walks hidden. Keep behavior identical here.
			if !includeIgnored {
				if name == ".git" || name == "node_modules" || name == "vendor" || name == "target" || name == ".history" {
					return filepath.SkipDir
				}
				if strings.HasPrefix(name, ".") {
					return filepath.SkipDir
				}
			} else {
				// Even when including ignored, still skip .git to avoid scanning massive .git objects?
				// TUI walks .git when includeIgnored is true (only skips when !includeIgnored). Keep parity with TUI: don't skip.
			}
			// Honor ignore globs on directories: if the directory itself matches ignore, skip descending.
			if len(ignorePatterns) > 0 {
				relDir, _ := filepath.Rel(anchor, path)
				if relDir != "." && matchesIgnore(relDir, ignorePatterns) {
					return filepath.SkipDir
				}
				// Also test directory name alone for convenience (e.g. ignore "dist")
				if matchesIgnore(name, ignorePatterns) {
					return filepath.SkipDir
				}
			}
			// Prune directories matched by root .gitignore/.ignore, the way git and
			// ripgrep skip ignored directories whole.
			if ign != nil {
				relDir, _ := filepath.Rel(ignoreRoot, path)
				if path != anchor && ign.IsIgnored(relDir, true) {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !includeIgnored {
			if strings.HasPrefix(d.Name(), ".") {
				return nil
			}
		}
		if len(exts) > 0 {
			ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
			matched := false
			for _, e := range exts {
				if ext == e {
					matched = true
					break
				}
			}
			if !matched {
				return nil
			}
		}
		rel, _ := filepath.Rel(anchor, path)
		if len(ignorePatterns) > 0 && matchesIgnore(rel, ignorePatterns) {
			return nil
		}
		if len(ignorePatterns) > 0 && matchesIgnore(d.Name(), ignorePatterns) {
			return nil
		}
		if ign != nil {
			relRoot, _ := filepath.Rel(ignoreRoot, path)
			if ign.IsIgnored(relRoot, false) {
				return nil
			}
		}
		info, err := d.Info()
		if err != nil || info.Size() > maxSearchFileSize {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		buf := make([]byte, 8000)
		n, _ := f.Read(buf)
		for i := 0; i < n; i++ {
			if buf[i] == 0 {
				f.Close()
				return nil
			}
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			f.Close()
			return nil
		}
		scanner := bufio.NewScanner(f)
		// 1 MiB token limit to preserve exact long lines
		scanner.Buffer(make([]byte, 0, 4096), 1<<20)
		lineNum := 0
		for scanner.Scan() {
			lineNum++
			line := scanner.Text()
			if !matchLine(line) {
				continue
			}
			// Preserve exact line; cap by runes to avoid splitting UTF-8 and bound payload
			const maxRunes = 2000
			if len([]rune(line)) > maxRunes {
				runes := []rune(line)
				line = string(runes[:maxRunes])
			}
			if err := emit(FileSearchResult{
				Path: rel,
				Line: lineNum,
				Text: line,
			}); err != nil {
				f.Close()
				abortErr = err
				return err
			}
			total++
			if total >= maxTotal {
				capped = true
				f.Close()
				return filepath.SkipAll
			}
		}
		if err := scanner.Err(); err != nil {
			f.Close()
			// bufio.Scanner cannot resume, so an over-long line (a minified
			// bundle at the 1 MiB cap) or a read error ends this file's scan and
			// the rest of it goes unsearched. Skip the file and keep walking,
			// like the open/seek paths above: aborting would cut off the whole
			// project search, and neither caller reports a scan error.
			if errors.Is(err, bufio.ErrTooLong) {
				slog.Debug("file search: skipping rest of file after over-long line", "file", rel)
			} else {
				slog.Warn("file search: skipping file after read error", "file", rel, "err", err)
			}
			return nil
		}
		f.Close()
		return nil
	})
	return total, capped, abortErr
}

// HandleFileSearch searches file contents within the anchored project root.
//
// Query params:
//
//	q / query : keywords (whitespace-AND when regex=0, single pattern when regex=1)
//	path      : project root (same anchoring as HandleFileTree)
//	exts      : comma-separated include extensions, e.g. "*.go,*.ts" (normalized)
//	ignore / exclude : comma-separated ignore globs, e.g. "*.log,dist/**,*.min.js"
//	                   patterns without "/" match basename at any depth so "*.log" ignores all logs;
//	                   "dist/**" ignores subtree. Wildcards * ? and ** are supported.
//	regex / match : when regex=1 or match=regex, query is a single RE2 regex instead of keywords-AND
//	caseSensitive / case : when 1, matching is case-sensitive (default case-insensitive)
//	wholeWord     : when 1, matches must be whole words (Unicode \pL\pN_ boundaries)
//	includeIgnored: when 1, hidden files/dirs are walked and root .gitignore/.ignore is not applied; default walks only visible files (skips .git, node_modules, dotfiles) and honours root .gitignore/.ignore (ignored directories are pruned)
//
// Pagination: `limit` is page size (default 50, max 100, see maxSearchPageSize) with `offset`.
// Stream variant `limit` is a total-result cap instead (see HandleFileSearchStream).
// Invalid regex returns 400. The walk collects ALL matches then slices the page — see stream for incremental SSE.
func (h *Handler) HandleFileSearch(w http.ResponseWriter, r *http.Request) {
	// Remote project (?host=): ripgrep on the remote host. Parse errors are
	// the client's fault (400); transport failures and a host without rg are
	// the server's (502) — same split the git endpoints use.
	if hostParam(r) != "" {
		if err := h.remoteFileSearch(w, r); err != nil {
			var missing *remoteRipgrepMissingError
			switch {
			case errors.As(err, &missing):
				writeError(w, http.StatusBadGateway, err.Error())
			case isRemoteTransportError(err):
				writeError(w, http.StatusBadGateway, "remote search failed: "+err.Error())
			default:
				writeError(w, http.StatusBadRequest, err.Error())
			}
		}
		return
	}
	p, err := h.parseSearchParams(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(p.keywords) == 0 {
		writeJSON(w, http.StatusOK, FileSearchResponse{Results: []FileSearchResult{}})
		return
	}
	// Pagination: infinite scroll support via offset/limit (page size, not total cap)
	offset := 0
	limit := 50
	if raw := r.URL.Query().Get("offset"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
			offset = v
		}
	}
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 && v <= maxSearchPageSize {
			limit = v
		}
	}
	allResults := make([]FileSearchResult, 0, 512)
	_, hasMoreDueToCap, _ := searchFiles(r.Context(), p, maxSearchResults, func(res FileSearchResult) error {
		allResults = append(allResults, res)
		return nil
	})
	totalCollected := len(allResults)
	hasMore := hasMoreDueToCap || totalCollected > offset+limit
	if offset >= totalCollected {
		writeJSON(w, http.StatusOK, FileSearchResponse{
			Results:   []FileSearchResult{},
			Truncated: hasMoreDueToCap,
			Total:     totalCollected,
			HasMore:   false,
			Capped:    hasMoreDueToCap,
		})
		return
	}
	end := offset + limit
	if end > totalCollected {
		end = totalCollected
		hasMore = hasMoreDueToCap
	}
	page := allResults[offset:end]
	writeJSON(w, http.StatusOK, FileSearchResponse{
		Results:   page,
		Truncated: hasMoreDueToCap || hasMore,
		Total:     totalCollected,
		HasMore:   hasMore,
		Capped:    hasMoreDueToCap,
	})
}

// fileTreeRootForEditor is fileTreeRootFor PLUS the editor grants: the
// directories the user explicitly opened the editor at. It backs the FILE
// TREE and FILE SEARCH surfaces only.
//
// It is deliberately NOT the function resolveSecretPath uses: encrypting or
// decrypting a directory is a far stronger action than browsing it, so the
// secret-job surface keeps the project/extra-path boundary and never reaches
// a grant.
func (h *Handler) fileTreeRootForEditor(root string) (string, bool) {
	dir, ok := h.fileTreeRootFor(root)
	// A grant is an exact directory: the requested root must BE the granted
	// directory (or live inside it).
	best := ""
	for _, grant := range h.fileGrants().list() {
		if grant == "" {
			continue
		}
		if !containedIn(root, grant) && !containedLexical(root, grant) {
			continue
		}
		if best == "" || len(grant) > len(best) {
			best = grant
		}
	}
	// A grant nested in a broader project/extra root is the root the Files tab
	// is browsing, so it must be the anchor: node paths anchored to the broader
	// root (e.g. a saved "/tmp" over a grant under /private/tmp) come back as
	// "../private/tmp/…", which every read then refuses.
	if best != "" && (!ok || (containedLexical(root, best) && containedIn(best, dir))) {
		return best, true
	}
	if ok {
		return dir, true
	}
	// The UI browses the whole machine (user decision, 2026-12-25): any other
	// absolute path anchors to itself, as a registered project root would.
	if filepath.IsAbs(root) {
		return filepath.Clean(root), true
	}
	return "", false
}

// fileTreeBrowseRoot validates the root= query parameter of GET /api/files/tree:
// the folder the UI is browsing, which the returned node paths are relative to.
// It must be an absolute existing directory with no ".." component, and the
// requested path must be that folder or sit inside it. It returns the anchor and
// a client-facing error message (empty on success).
func fileTreeBrowseRoot(browse, path string) (string, string) {
	if containsDotDot(browse) || !filepath.IsAbs(browse) {
		return "", "root must be an absolute path without '..'"
	}
	info, err := os.Stat(browse)
	if err != nil || !info.IsDir() {
		return "", "root is not an existing directory"
	}
	anchor := filepath.Clean(browse)
	if !containedLexical(path, anchor) && !containedIn(path, anchor) {
		return "", "path is outside root"
	}
	return anchor, ""
}

// fileTreeRootFor reports whether root may be browsed by HandleFileTree —
// inside the server's workDir, inside a saved project root
// (allowedProjectRoots), or inside a configured extra-allowed-path — and, if
// so, returns the specific containing root. A path reached through a symlink
// inside the project (e.g. /proj/link/child where link points outside) is
// accepted on its lexical position so linked folders expand; a direct request
// at the outside target stays rejected. Desktop users switch the file
// tree between the active project and their extra dirs, so the boundary
// can't be workDir alone, and the matched root (not workDir) is what the
// returned tree's Path values must be anchored to: HandleFileTree anchors
// every node's Path to it so a later depth=1 expand of a nested directory
// re-resolves against the same project/extra-dir root instead of drifting to
// wherever the server's workDir happens to be.
func (h *Handler) fileTreeRootFor(root string) (string, bool) {
	// A linked worktree of a saved repository is its own browsable root, even
	// inside the saved checkout (nested .worktrees/). It is checked first so a
	// directory inside the worktree anchors to the worktree, not the main
	// checkout. The resolver never holds h.mu across its git probe.
	if worktree, savedRoot, ok := h.resolveWorkspaceRoot(root); ok && !samePath(worktree, savedRoot) {
		return worktree, true
	}
	candidates := h.allowedProjectRoots()
	h.mu.Lock()
	if h.cfg != nil {
		candidates = append(candidates, h.cfg.Ocode.ExtraAllowedPaths...)
	}
	h.mu.Unlock()

	// Pick the most specific (longest) containing root rather than the
	// first match in list order: h.workDir is always listed first in
	// allowedProjectRoots, so a broader workDir (e.g. a Finder-launched
	// desktop .app anchored at the home dir) would otherwise win over the
	// exact project root the request actually resolved into, anchoring
	// returned Path values to the wrong directory.
	best := ""
	for _, dir := range candidates {
		if dir == "" || (!containedIn(root, dir) && !containedLexical(root, dir)) {
			continue
		}
		absDir, err := filepath.Abs(dir)
		if err != nil {
			continue
		}
		if best == "" {
			best = absDir
			continue
		}
		if len(absDir) > len(best) {
			best = absDir
		}
	}
	if best == "" {
		return "", false
	}
	return best, true
}

// containedIn reports whether path p (an absolute path) is inside dir, after
// resolving symlinks so a symlink inside dir cannot reach outside it. Mirrors
// the containment check in HandleSaveFileContent.
func containedIn(p, dir string) bool {
	absP, err := filepath.Abs(p)
	if err != nil {
		return false
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	realP, err := filepath.EvalSymlinks(absP)
	if err != nil {
		return false
	}
	realDir, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(realDir, realP)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// containedLexical reports whether path p is lexically inside dir, without
// resolving symlinks. It exists for read-only browsing of paths that pass
// through a symlink inside the project: e.g. /proj/link/child where link ->
// /elsewhere. containedIn resolves to /elsewhere/child and rejects it, but
// the request path itself was chosen by navigating inside the project tree,
// so listing/reading it is the expected Files-tab behavior. Mutations must
// keep using containedIn — this helper is for read endpoints only, and only
// after the caller has already matched the project root itself.
//
// The RAW request path must contain no ".." component at all (checked before
// any Clean): filepath.Clean("link/../secret") collapses lexically to
// "secret" (inside), but the OS resolves ".." after following "link", so it
// can escape the project. Callers pass the un-cleaned joined path, so this
// check sees the original components.
func containedLexical(p, dir string) bool {
	// Reject any ".." component in the raw request path before Clean can
	// collapse it through a symlink component (see above). Absolute ".."
	// above the filesystem root is impossible after Abs, but that form is
	// rejected here anyway for uniformity.
	for _, part := range strings.Split(filepath.ToSlash(p), "/") {
		if part == ".." {
			return false
		}
	}
	absP, err := filepath.Abs(p)
	if err != nil {
		return false
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(absDir, filepath.Clean(absP))
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// containsDotDot reports whether the raw request path carries a ".."
// component. Callers check this on the UNJOINED query value (before
// filepath.Join with the project root), so the check sees the client's
// original components — Join+Cleans would otherwise collapse "link/../x"
// and hide the traversal through the symlink.
func containsDotDot(p string) bool {
	for _, part := range strings.Split(filepath.ToSlash(p), "/") {
		if part == ".." {
			return true
		}
	}
	return false
}

// resolveEditorFilePath applies the file-content rules to a path the UI file
// browser requests and returns the absolute path to read. The second return is
// a client-facing error message, empty on success.
//
// The UI file browser has full access to the machine it browses (user decision,
// 2026-12-25). An absolute path is served with NO grant, whether it sits under
// the active project or not. The AI agent's boundary (allowedProjectRoots and
// ExtraAllowedPaths, enforced by the agent's permission layer) is unaffected.
//
// The rules, in order:
//
//  1. A raw path carrying a ".." component is ALWAYS rejected. The check runs on
//     the UNJOINED request value, before Join/Clean: "link/../escape" otherwise
//     collapses and hides the ".." that the OS resolves AFTER following "link".
//  2. A chat link spells a home file as "~/…", which only this server can expand
//     (it owns $HOME).
//  3. project_root, when given, must name a directory the server can see (see
//     fileRootFor).
//  4. An ABSOLUTE path is returned as is. A RELATIVE path resolves against
//     project_root, or the anchored workDir when none is given, and must stay
//     inside that root. Containment is resolved OR lexical: the Files tab browses
//     symlinked folders, so a linked path must stay readable.
func (h *Handler) resolveEditorFilePath(projectRoot, path string) (string, string) {
	if containsDotDot(path) {
		return "", "path is outside the project root"
	}
	expanded, err := projects.ExpandHome(path)
	if err != nil {
		return "", "cannot expand home directory: " + err.Error()
	}
	path = expanded
	if projectRoot != "" {
		root, errMsg := h.fileRootFor(projectRoot)
		if errMsg != "" {
			return "", errMsg
		}
		if filepath.IsAbs(path) {
			return path, ""
		}
		path = filepath.Join(root, path)
		if !containedIn(path, root) && !containedLexical(path, root) {
			return "", "path is outside the project root"
		}
		return path, ""
	}
	// No project_root: a relative path resolves against the anchored workDir
	// (never os.Getwd(): a Finder-launched desktop .app starts with cwd "/").
	if !filepath.IsAbs(path) && h.workDir != "" {
		path = filepath.Join(h.workDir, path)
	}
	return path, ""
}

// fileRootFor resolves a project_root the UI names to the directory a file
// request is anchored to. It returns the client-facing error message, empty on
// success.
//
// Any of these is accepted: an allowed project root or extra allowed path (its
// symlink-resolved form), an editor grant, or any other existing absolute
// directory (the UI browses the whole machine; see resolveEditorFilePath). A
// relative value or one with a ".." component is refused.
func (h *Handler) fileRootFor(projectRoot string) (string, string) {
	if root, ok := h.fileContentRootFor(projectRoot); ok {
		return root, ""
	}
	if root, ok := h.grantedRootFor(projectRoot); ok {
		return root, ""
	}
	if !filepath.IsAbs(projectRoot) || containsDotDot(projectRoot) {
		return "", "project_root is not an allowed project root"
	}
	info, err := os.Stat(projectRoot)
	if err != nil || !info.IsDir() {
		return "", "project_root is not an existing directory"
	}
	return filepath.Clean(projectRoot), ""
}

// grantedRootFor reports whether root is one of the editor's explicit grants
// and returns its canonical form. A grant is a folder the UI added to its root
// list; the UI can now also reach any absolute path without one.
func (h *Handler) grantedRootFor(root string) (string, bool) {
	canonical, ok := canonicalGrantRoot(root)
	if !ok {
		return "", false
	}
	if !h.fileGrants().contains(canonical) {
		return "", false
	}
	return canonical, true
}

// fileAccessRoots returns every directory root the file surfaces may read and
// write: the server's project roots, the configured extra allowed paths, and
// the editor's explicit grants.
//
// The grants are included HERE ONLY — this list feeds the file editor/preview
// endpoints. It is never handed to the agent's permission layer, so granting a
// directory to the editor does NOT let the agent read or write it without
// asking.
func (h *Handler) fileAccessRoots() []string {
	roots := h.allowedProjectRoots()
	h.mu.Lock()
	if h.cfg != nil {
		roots = append(roots, h.cfg.Ocode.ExtraAllowedPaths...)
	}
	h.mu.Unlock()
	roots = append(roots, h.fileGrants().list()...)
	return roots
}

// writeScopeRoot resolves the single directory a WRITE is confined to. It
// returns a client-facing error message (empty on success).
//
//   - project_root given: that directory (see fileRootFor). An absolute path
//     OUTSIDE it is scoped to its own parent directory instead, so the UI can
//     save any file it opens.
//   - absolute path, no project_root: the most specific known root that
//     contains it (project root, extra allowed path, or grant). With none, the
//     path's parent directory.
//   - relative path, no project_root: the server workDir (legacy).
//
// A ".." component is refused on the raw value. Writes stay strict after this:
// the caller checks containment against the symlink-RESOLVED target.
func (h *Handler) writeScopeRoot(projectRoot, path string) (string, string) {
	if containsDotDot(path) {
		return "", "path is outside the project root"
	}
	if projectRoot != "" {
		root, errMsg := h.fileRootFor(projectRoot)
		if errMsg != "" {
			return "", errMsg
		}
		if filepath.IsAbs(path) && !containedIn(path, root) && !containedLexical(path, root) {
			return filepath.Dir(path), ""
		}
		return root, ""
	}
	if filepath.IsAbs(path) {
		// The most specific root wins when roots nest: a file under
		// /Users/x/www/ocode is scoped by that project, not by a broader
		// /Users/x/www that may also be granted.
		best := ""
		for _, root := range h.fileAccessRoots() {
			if root == "" {
				continue
			}
			if !containedIn(path, root) && !containedLexical(path, root) {
				continue
			}
			abs, err := filepath.Abs(root)
			if err != nil {
				continue
			}
			if best == "" || len(abs) > len(best) {
				best = abs
			}
		}
		if best == "" {
			return filepath.Dir(path), ""
		}
		return best, ""
	}
	root := h.workDir
	if root == "" {
		root = "."
	}
	return root, ""
}

// pathWithinAnyFileRoot reports whether an absolute path lies inside one of the
// project, extra-path or grant roots (fileAccessRoots). No UI endpoint gates on it
// any more (user decision, 2026-12-25: the UI reads any absolute path). It stays
// as the editor-root reference that TestFileGrant_DoesNotWidenAgentScope pins.
func (h *Handler) pathWithinAnyFileRoot(path string) bool {
	for _, root := range h.fileAccessRoots() {
		if root == "" {
			continue
		}
		if containedIn(path, root) || containedLexical(path, root) {
			return true
		}
	}
	return false
}

func (h *Handler) HandleFileContent(w http.ResponseWriter, r *http.Request) {
	// Remote project (?host=): read the file on the remote host.
	if hostParam(r) != "" {
		h.remoteFileContent(w, r)
		return
	}
	path := r.URL.Query().Get("path")
	if path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	path, errMsg := h.resolveEditorFilePath(r.URL.Query().Get("project_root"), path)
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}

	data, err := os.ReadFile(path)
	if err != nil {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}

	data, isBinary := editorTextContent(data)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"path":      path,
		"content":   string(data),
		"is_binary": isBinary,
	})
}

// previewRawMaxBytes caps GET /api/files/raw responses so a malicious or
// accidental request for a huge binary (disk image, archive) can't OOM the
// server or the preview tab. 32 MiB covers real docx/pptx/pdf decks and
// images.
const previewRawMaxBytes = 32 << 20

// previewRawMediaMaxBytes is the (larger) cap for BUFFERED audio/video reads
// — i.e. the remote path, which must read the whole file over the SSH
// transport (base64) before writing it. Media legitimately runs large, so
// 128 MiB covers most clips while bounding server and browser memory. The
// LOCAL media path streams via http.ServeContent and applies no cap at all
// (nothing is ever held in memory), so this constant is dead for local files.
const previewRawMediaMaxBytes = 128 << 20

// isMediaContentType reports whether a raw content type is audio/video — the
// kinds served by the streaming (range-capable) path and the only kinds a
// media capability token may authorize.
func isMediaContentType(contentType string) bool {
	return strings.HasPrefix(contentType, "audio/") || strings.HasPrefix(contentType, "video/")
}

// previewExtIsMedia reports whether an extension maps to an audio/video type.
func previewExtIsMedia(ext string) bool {
	ct, ok := previewRawTypes[strings.ToLower(ext)]
	return ok && isMediaContentType(ct)
}

// previewRawCap returns the byte cap for a previewable content type: the
// larger media budget for audio/video, the document budget otherwise. It
// governs the BUFFERED paths only — the local media path streams via
// http.ServeContent and applies no cap (nothing is held in memory).
func previewRawCap(contentType string) int64 {
	if isMediaContentType(contentType) {
		return previewRawMediaMaxBytes
	}
	return previewRawMaxBytes
}

// previewRawTypes allowlists previewable binary extensions. The browser
// renderers (pdf.js, docx-preview, jszip slide parser, media elements) only
// need these; anything else falls back to the text content endpoint or
// OS-open.
var previewRawTypes = map[string]string{
	".pdf":      "application/pdf",
	".docx":     "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".pptx":     "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".xlsx":     "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".xlsm":     "application/vnd.ms-excel.sheet.macroEnabled.12",
	".xls":      "application/vnd.ms-excel",
	".csv":      "text/csv; charset=utf-8",
	".png":      "image/png",
	".jpg":      "image/jpeg",
	".jpeg":     "image/jpeg",
	".gif":      "image/gif",
	".webp":     "image/webp",
	".svg":      "image/svg+xml",
	".mmd":      "text/plain; charset=utf-8",
	".md":       "text/markdown; charset=utf-8",
	".markdown": "text/markdown; charset=utf-8",
	".mdx":      "text/markdown; charset=utf-8",
	// Audio — browser-playable containers only.
	".mp3":  "audio/mpeg",
	".m4a":  "audio/mp4",
	".aac":  "audio/aac",
	".wav":  "audio/wav",
	".ogg":  "audio/ogg",
	".oga":  "audio/ogg",
	".opus": "audio/ogg",
	".flac": "audio/flac",
	// Video — browser-playable containers only. .mkv/.avi stay out: no
	// reliable browser renderer (a broken player is worse than the OS-open
	// fallback).
	".mp4":  "video/mp4",
	".m4v":  "video/mp4",
	".webm": "video/webm",
	".ogv":  "video/ogg",
	".mov":  "video/quicktime",
	// 3D models rendered by Model3DViewer (three.js loaders). `.gltf` stays out:
	// it references external .bin/texture files a single blob URL cannot load.
	".glb": "model/gltf-binary",
	".stl": "model/stl",
	".obj": "text/plain; charset=utf-8",
	".fbx": "application/octet-stream",
}

// HandleFileRaw serves previewable file bytes for PreviewHost (pdf.js,
// docx-preview, pptx slide parser, mermaid). Same anchoring and containment
// rules as HandleFileContent; directories, unknown extensions, and files
// over the size cap are rejected so the endpoint can't be used as an
// arbitrary file exfiltration channel.
func (h *Handler) HandleFileRaw(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}

	// Remote project (?host=): read the bytes on the remote host.
	if hostParam(r) != "" {
		h.remoteFileRaw(w, r)
		return
	}

	// Same containment rules as HandleFileContent — resolveEditorFilePath is
	// the single implementation (it used to be duplicated inline here, which
	// is how the two drifted).
	resolved, errMsg := h.resolveEditorFilePath(r.URL.Query().Get("project_root"), path)
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}
	path = resolved

	ct, ok := previewRawTypes[strings.ToLower(filepath.Ext(path))]
	if !ok {
		writeError(w, http.StatusBadRequest, "file type is not previewable as raw bytes")
		return
	}

	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}

	// Audio/video stream from disk with range support so a <video>/<audio>
	// element can seek without downloading (or the server buffering) the whole
	// file. ServeContent handles Range/If-Range/HEAD, so the buffered size cap
	// below is neither needed nor applied for media. Documents/images stay on
	// the buffered path: pdf.js/docx-preview/etc. need the whole byte range up
	// front and are bounded by the 32 MiB cap.
	if isMediaContentType(ct) {
		h.serveMediaFile(w, r, path, ct, info)
		return
	}

	if capBytes := previewRawCap(ct); info.Size() > capBytes {
		writeError(w, http.StatusBadRequest, "file exceeds the "+strconv.Itoa(int(capBytes>>20))+" MiB preview limit")
		return
	}

	data, err := os.ReadFile(path)
	if err != nil {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// HandleFileAccess answers whether the editor may open path, without reading
// it. Preview-only kinds (image, pdf, office, media) skip the content fetch,
// so the tab asks here before it appears. It runs the same containment as
// HandleFileRaw and never stats, reads or type-checks the file.
func (h *Handler) HandleFileAccess(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}

	// Remote project (?host=): containment on the remote host, no bytes read.
	if host := hostParam(r); host != "" {
		root := r.URL.Query().Get("project_root")
		rw, err := h.remoteFileReadWork(host, root, path)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if _, errMsg := remoteRawContainment(rw, path, root); errMsg != "" {
			writeError(w, http.StatusBadRequest, errMsg)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}

	if _, errMsg := h.resolveEditorFilePath(r.URL.Query().Get("project_root"), path); errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// remoteStatTimeout bounds one remote stat. The picker stats on every typing
// pause, so a hung host must not hold an exec slot and an HTTP connection for
// the full remoteExecTimeout. A stat that exceeds it is a transport failure
// (502) like any other unreachable-host read.
const remoteStatTimeout = 5 * time.Second

// fileStatResponse is the HandleFileStat body. Path is set whenever Exists is
// true: the spelling of the entry under the requested root, byte-identical to
// the FileNode.Path that /api/files/tree returns for it, so the picker can dedupe
// a direct hit against tree rows and open the same path the tree would. An entry
// outside that root has no relative spelling, so its absolute path is reported.
type fileStatResponse struct {
	Exists bool   `json:"exists"`
	IsDir  bool   `json:"is_dir"`
	Path   string `json:"path,omitempty"`
}

// HandleFileStat reports whether path exists and whether it is a directory,
// under the same editor containment as HandleFileAccess. The ctrl/cmd+p picker
// calls it with the typed text so a direct path hit is listed first without
// waiting for the (slow, capped) full tree walk. A missing or out-of-scope
// path is a normal "exists: false" answer, not an error.
func (h *Handler) HandleFileStat(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	if path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	root := r.URL.Query().Get("project_root")
	if host := hostParam(r); host != "" {
		rw, err := h.remoteFileReadWork(host, root, path)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if containsDotDot(path) {
			writeJSON(w, http.StatusOK, fileStatResponse{})
			return
		}
		abs, cerr := remoteRawContainment(rw, path, root)
		if cerr != "" {
			writeJSON(w, http.StatusOK, fileStatResponse{})
			return
		}
		// Spelled under the root when the entry sits in it. Otherwise (and with no
		// root) the absolute path is reported, which the content endpoints accept
		// (user decision, 2026-12-25).
		rel := abs
		if root != "" {
			if inRoot, rerr := remoteReadRelCheck(rw.Path, abs); rerr == nil {
				rel = inRoot
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), remoteStatTimeout)
		defer cancel()
		q := remote.ShellQuotePath(abs)
		out, rerr := remoteRun(ctx, rw, "if [ -d "+q+" ]; then echo DIR; elif [ -e "+q+" ]; then echo FILE; else echo NONE; fi")
		if rerr != nil {
			if r.Context().Err() != nil {
				// The picker aborts each superseded keystroke, which cancels this
				// request. Not a host fault, so it is only logged at debug.
				slog.Debug("file stat: remote stat cancelled by client", "host", host, "path", abs, "err", rerr)
			} else {
				slog.Warn("file stat: remote stat failed", "host", host, "path", abs, "bound", remoteStatTimeout, "err", rerr)
			}
			status := http.StatusInternalServerError
			if isRemoteTransportError(rerr) {
				status = http.StatusBadGateway
			}
			writeError(w, status, "remote stat failed: "+rerr.Error())
			return
		}
		kind := strings.TrimSpace(out)
		if kind != "DIR" && kind != "FILE" {
			writeJSON(w, http.StatusOK, fileStatResponse{})
			return
		}
		writeJSON(w, http.StatusOK, fileStatResponse{Exists: true, IsDir: kind == "DIR", Path: pathpkg.Clean(rel)})
		return
	}
	resolved, errMsg := h.resolveEditorFilePath(root, path)
	if errMsg != "" {
		writeJSON(w, http.StatusOK, fileStatResponse{})
		return
	}
	info, err := os.Stat(resolved)
	if err != nil {
		writeJSON(w, http.StatusOK, fileStatResponse{})
		return
	}
	// Spell the path exactly as /api/files/tree does: filepath.Rel from the
	// same base the tree walks. The base is the project root, or the server's
	// workDir when the request names none (the resolver anchors there too).
	base := root
	if base == "" {
		base = h.workDir
	}
	rel, err := filepath.Rel(base, resolved)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "stat path relative to project root: "+err.Error())
		return
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		// Outside the browsed root there is no relative spelling. The UI reads any
		// absolute path (user decision, 2026-12-25), so the absolute spelling is
		// reported: the picker can open it, and the content endpoints accept it.
		writeJSON(w, http.StatusOK, fileStatResponse{Exists: true, IsDir: info.IsDir(), Path: filepath.Clean(resolved)})
		return
	}
	writeJSON(w, http.StatusOK, fileStatResponse{Exists: true, IsDir: info.IsDir(), Path: rel})
}

// serveMediaFile streams one local audio/video file with HTTP range support
// (http.ServeContent) instead of buffering it. The Content-Type from the
// allowlist is set first — ServeContent respects an already-set header — and
// no-store keeps a tokenized URL's response out of shared caches.
func (h *Handler) serveMediaFile(w http.ResponseWriter, r *http.Request, path, contentType string, info os.FileInfo) {
	f, err := os.Open(path)
	if err != nil {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, filepath.Base(path), info.ModTime(), f)
}

type mediaTokenRequest struct {
	Path        string `json:"path"`
	ProjectRoot string `json:"project_root,omitempty"`
	Host        string `json:"host,omitempty"`
}

// HandleMediaToken issues a short-lived, single-file capability for the local
// audio/video streaming path. The SPA calls it with normal bearer auth, then
// hands the token to a <video>/<audio> element, which cannot set an
// Authorization header (and for which the master ?token= form is forbidden in
// --remote mode). See mediaTokenStore for the blast-radius argument.
//
// Remote (host=) media keeps the buffered blob path — there is no range
// transport over SSH — so a capability for it would never be used.
func (h *Handler) HandleMediaToken(w http.ResponseWriter, r *http.Request) {
	var req mediaTokenRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	path := strings.TrimSpace(req.Path)
	if path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	if strings.TrimSpace(req.Host) != "" {
		writeError(w, http.StatusBadRequest, "media streaming is local-only")
		return
	}
	if !previewExtIsMedia(filepath.Ext(path)) {
		writeError(w, http.StatusBadRequest, "file type is not streamable media")
		return
	}
	// Same anchoring/traversal preconditions as HandleFileRaw, enforced by the
	// ONE shared resolver. The raw handler re-validates at use time (the token
	// is only a capability, never a substitute for those checks).
	if _, errMsg := h.resolveEditorFilePath(req.ProjectRoot, path); errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}
	tok := h.mediaTokens.issue(path, req.ProjectRoot, "")
	if tok == "" {
		writeError(w, http.StatusInternalServerError, "failed to issue media token")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": tok})
}

type saveFileContentRequest struct {
	Path         string `json:"path"`
	Content      string `json:"content"`
	ProjectRoot  string `json:"project_root,omitempty"`
	ExpectedHash string `json:"expected_hash,omitempty"`
	Force        bool   `json:"force,omitempty"`
}

// hashContent mirrors the frontend's hashContent() (djb2, base-36) so the
// save guard can compare the client's base hash with the current disk
// content without transferring the full original text. It iterates over
// UTF-16 code units (surrogate pairs for non-BMP) to match JS's
// String.charCodeAt semantics.
func hashContent(s string) string {
	h := int32(5381)
	for _, r := range s {
		if r <= 0xFFFF {
			h = (h<<5 + h + int32(r))
		} else {
			r2 := r - 0x10000
			high := int32(0xD800 + (r2 >> 10))
			low := int32(0xDC00 + (r2 & 0x3FF))
			h = (h<<5 + h + high)
			h = (h<<5 + h + low)
		}
	}
	u := uint32(h)
	if u == 0 {
		return "0"
	}
	const digits = "0123456789abcdefghijklmnopqrstuvwxyz"
	var buf [13]byte
	i := len(buf)
	for u > 0 {
		i--
		buf[i] = digits[u%36]
		u /= 36
	}
	return string(buf[i:])
}

func (h *Handler) HandleSaveFileContent(w http.ResponseWriter, r *http.Request) {
	// Remote project (?host=): write the file on the remote host.
	if hostParam(r) != "" {
		h.remoteSaveFileContent(w, r)
		return
	}
	var req saveFileContentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}

	// The write is confined to ONE scope root, and the target must resolve
	// inside it. The scope root is:
	//
	//   - the named project_root (an allowed project root, or an editor
	//     GRANT — the web passes a granted directory back as project_root so
	//     a file opened outside the project stays anchored to it);
	//   - for an absolute path with no project_root: the most specific root
	//     that contains it (a project root, an extra allowed path, or a
	//     grant);
	//   - otherwise: the server workDir (unchanged legacy behaviour).
	//
	// Writes are STRICTER than reads: containment is checked against the
	// symlink-RESOLVED target, so a symlink inside the scope cannot be used
	// to write outside it.
	root, errMsg := h.writeScopeRoot(req.ProjectRoot, req.Path)
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}
	if !filepath.IsAbs(req.Path) {
		req.Path = filepath.Join(root, req.Path)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to resolve work dir")
		return
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to resolve work dir")
		return
	}
	absTarget, err := filepath.Abs(req.Path)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid path")
		return
	}
	// Resolve symlinks in the target's parent directory (the target itself
	// may not exist yet), then re-check containment against the real root so
	// a symlink inside the workspace can't be used to write outside it.
	realParent, err := filepath.EvalSymlinks(filepath.Dir(absTarget))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid path")
		return
	}
	realTarget := filepath.Join(realParent, filepath.Base(absTarget))
	rel, err := filepath.Rel(realRoot, realTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		writeError(w, http.StatusBadRequest, "path is outside the workspace")
		return
	}

	// Serialize concurrent ocode saves for the same path so the
	// compare-and-write below is not TOCTOU-racy against other ocode
	// requests. External editors remain uncooperative (no mandatory lock).
	saveMu := h.saveLockFor(realTarget)
	saveMu.Lock()
	defer saveMu.Unlock()

	if req.ExpectedHash != "" && !req.Force {
		// Distinguish "missing" from "present but empty" — both would hash
		// to hashContent("") if we treated missing as "", allowing a normal
		// save to silently recreate a deleted empty file. Use a sentinel that
		// never collides with hashContent's base-36 output.
		const missingSentinel = "__missing__"
		diskHash := missingSentinel
		if data, err := os.ReadFile(realTarget); err == nil {
			diskHash = hashContent(string(data))
		} else if errors.Is(err, os.ErrNotExist) || errors.Is(err, fs.ErrNotExist) {
			diskHash = missingSentinel
		} else {
			// Unreadable (e.g. is a directory) — fall through to the normal
			// write path which will surface the OS error; don't block with 409.
			diskHash = req.ExpectedHash // force pass-through
		}
		// TOCTOU note: the hash is read, then the file is opened/truncated
		// separately. With saveLockFor, concurrent ocode saves for the same
		// path are serialized, closing the ocode-vs-ocode race. An external
		// writer can still race without kernel-level mandatory locking; the
		// 409 remains best-effort, not linearizable, for uncooperative editors.
		if diskHash != req.ExpectedHash {
			writeError(w, http.StatusConflict, "file has changed on disk since it was opened; reload or force-save to overwrite")
			return
		}
	}

	// O_NOFOLLOW rejects the write if the final path component is itself a
	// symlink, closing the window between the containment check above and
	// the write below.
	f, err := os.OpenFile(realTarget, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|oNoFollow, 0600)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer f.Close()
	if _, err := f.Write([]byte(req.Content)); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"path":  req.Path,
		"saved": true,
	})
}

// rawMissingHash is the expected_hash the raw save guard compares against when
// the target does not exist.
const rawMissingHash = "__missing__"

// writeRawBackup writes the one-time .bak. It is a package var only so a test
// can force a write failure; production code never reassigns it.
var writeRawBackup = os.WriteFile

// rawContentHash is the expected_hash for PUT /api/files/raw: lowercase hex
// SHA-256 of the exact stored bytes. It must not be hashContent, which hashes
// runes: distinct binary files whose invalid UTF-8 bytes decode to the same
// replacement character collide, so a stale save would pass the guard.
func rawContentHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// readRawSaveBody reads a raw save body under the previewRawMaxBytes cap. Only
// an over-cap body is a 413; any other read failure is a logged 400, so a
// broken upload is never reported as a size problem. Shared by the local and
// remote raw save handlers.
func readRawSaveBody(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, previewRawMaxBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "file exceeds the 32 MiB limit")
			return nil, false
		}
		slog.Warn("raw save: read request body failed", "path", r.URL.Query().Get("path"), "err", err)
		writeError(w, http.StatusBadRequest, "failed to read request body")
		return nil, false
	}
	return data, true
}

// HandleSaveFileRaw saves raw binary bytes (PUT /api/files/raw) for .xlsx
// files edited by an in-browser spreadsheet editor. Mirrors the containment,
// save-lock and expected-hash guard of HandleSaveFileContent; the body is raw
// bytes (application/octet-stream), never JSON.
func (h *Handler) HandleSaveFileRaw(w http.ResponseWriter, r *http.Request) {
	// Remote project (?host=): write the file on the remote host.
	if hostParam(r) != "" {
		h.remoteSaveFileRaw(w, r)
		return
	}
	q := r.URL.Query()
	path := q.Get("path")
	if path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	// Content-Type must be application/octet-stream (or empty: some clients
	// send none). ParseMediaType strips parameters such as charset/boundary.
	ct := r.Header.Get("Content-Type")
	if ct != "" {
		mediaType, _, err := mime.ParseMediaType(ct)
		if err != nil || !strings.EqualFold(mediaType, "application/octet-stream") {
			writeError(w, http.StatusBadRequest, "Content-Type must be application/octet-stream")
			return
		}
	}
	expectedHash := q.Get("expected_hash")
	force := q.Get("force") == "1" || strings.EqualFold(q.Get("force"), "true")

	root, errMsg := h.writeScopeRoot(q.Get("project_root"), path)
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, path)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to resolve work dir")
		return
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to resolve work dir")
		return
	}
	absTarget, err := filepath.Abs(path)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid path")
		return
	}
	// Resolve symlinks in the target's parent, then re-check containment
	// against the real root (same structure as HandleSaveFileContent).
	realParent, err := filepath.EvalSymlinks(filepath.Dir(absTarget))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid path")
		return
	}
	realTarget := filepath.Join(realParent, filepath.Base(absTarget))
	rel, err := filepath.Rel(realRoot, realTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		writeError(w, http.StatusBadRequest, "path is outside the workspace")
		return
	}
	// Raw-save allowlist on the RESOLVED target path. .xls/.xlsm/.csv exist in
	// the preview allowlist but are deliberately not writable here; .docx and
	// .pdf are writable by the in-app Word/PDF editors.
	if !rawSaveAllowedExt(filepath.Ext(realTarget)) {
		writeError(w, http.StatusBadRequest, "file type cannot be saved as raw")
		return
	}

	data, ok := readRawSaveBody(w, r)
	if !ok {
		return
	}

	// Serialize concurrent ocode saves for the same path (same contract as
	// HandleSaveFileContent).
	saveMu := h.saveLockFor(realTarget)
	saveMu.Lock()
	defer saveMu.Unlock()

	// Refuse a symlinked final component before reading or backing up
	// anything: reading would follow the link, and the temp-file + rename
	// below would replace the link itself.
	linfo, lerr := os.Lstat(realTarget)
	if lerr != nil && !errors.Is(lerr, fs.ErrNotExist) {
		slog.Error("raw save: stat target failed", "path", realTarget, "err", lerr)
		writeError(w, http.StatusInternalServerError, "failed to inspect file before save")
		return
	}
	if lerr == nil && linfo.Mode()&fs.ModeSymlink != 0 {
		writeError(w, http.StatusBadRequest, "refusing to save through a symlink")
		return
	}

	// Read the current bytes once: the hash guard and the one-time .bak both
	// derive from this read. Only "does not exist" counts as a missing file;
	// any other read failure aborts so nothing is overwritten unbacked.
	existing, readErr := os.ReadFile(realTarget)
	exists := readErr == nil
	if readErr != nil && !errors.Is(readErr, fs.ErrNotExist) {
		slog.Error("raw save: read current file failed", "path", realTarget, "err", readErr)
		writeError(w, http.StatusInternalServerError, "failed to read current file before save")
		return
	}
	// Overwriting an existing file needs expected_hash unless force=1. A missing
	// target may still be created without one.
	if !force && expectedHash == "" && exists {
		writeError(w, http.StatusBadRequest, "expected_hash required unless force=1")
		return
	}
	if expectedHash != "" && !force {
		diskHash := rawMissingHash
		if exists {
			diskHash = rawContentHash(existing)
		}
		if diskHash != expectedHash {
			writeError(w, http.StatusConflict, "file has changed on disk since it was opened; reload or force-save to overwrite")
			return
		}
	}

	// Atomic write: temp file in the same directory, then rename over the
	// target. Re-verify the temp dir containment before the rename.
	tmp, err := os.CreateTemp(realParent, ".raw-save-*.tmp")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	tmpName := tmp.Name()
	defer func() {
		_ = os.Remove(tmpName)
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Flush the temp file's bytes to disk before the rename makes them the
	// target. Without this a crash after the rename can leave the target name
	// pointing at an empty or partial file.
	if err := tmp.Sync(); err != nil {
		slog.Error("raw save: fsync temp file failed", "path", tmpName, "err", err)
		_ = tmp.Close()
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := tmp.Close(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	realTmpDir, err := filepath.EvalSymlinks(filepath.Dir(tmpName))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	relTmp, err := filepath.Rel(realRoot, realTmpDir)
	if err != nil || relTmp == ".." || strings.HasPrefix(relTmp, ".."+string(filepath.Separator)) {
		writeError(w, http.StatusBadRequest, "path is outside the workspace")
		return
	}
	// The rename replaces the target's inode, so the temp file takes over the
	// target's permission bits. A new file gets 0600, the mode
	// HandleSaveFileContent opens new files with.
	mode := os.FileMode(0600)
	if exists {
		tinfo, serr := os.Stat(realTarget)
		if serr != nil {
			slog.Error("raw save: stat target for mode failed", "path", realTarget, "err", serr)
			writeError(w, http.StatusInternalServerError, "failed to inspect file before save")
			return
		}
		mode = tinfo.Mode().Perm()
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		slog.Error("raw save: chmod temp file failed", "path", tmpName, "err", err)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// One-time .bak of the pre-existing bytes. It is written last, after every
	// containment and symlink check has passed. A backup that cannot be made
	// aborts the save: the target is never overwritten without one.
	if exists {
		bak := realTarget + ".bak"
		binfo, berr := os.Lstat(bak)
		if berr != nil && !errors.Is(berr, fs.ErrNotExist) {
			slog.Error("raw save: stat backup failed", "path", bak, "err", berr)
			writeError(w, http.StatusInternalServerError, "failed to back up file before save")
			return
		}
		if berr == nil && binfo.Mode()&fs.ModeSymlink != 0 {
			writeError(w, http.StatusBadRequest, "refusing to back up through a symlink")
			return
		}
		if errors.Is(berr, fs.ErrNotExist) {
			if werr := writeRawBackup(bak, existing, 0600); werr != nil {
				slog.Error("raw save: write backup failed", "path", bak, "err", werr)
				writeError(w, http.StatusInternalServerError, "failed to back up file before save")
				return
			}
		}
	}

	if err := os.Rename(tmpName, realTarget); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"path":  path,
		"saved": true,
	})
}

// fileContentRootFor validates a project root supplied by the frontend. Roots
// are compared after resolving symlinks so an alias cannot bypass the project
// allowlist. Extra allowed paths are included because the Files tree can be
// switched to those roots as well.
func (h *Handler) fileContentRootFor(root string) (string, bool) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", false
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", false
	}

	allowed := h.allowedProjectRoots()
	h.mu.Lock()
	if h.cfg != nil {
		allowed = append(allowed, h.cfg.Ocode.ExtraAllowedPaths...)
	}
	h.mu.Unlock()
	for _, candidate := range allowed {
		if candidate == "" {
			continue
		}
		absCandidate, err := filepath.Abs(candidate)
		if err != nil {
			continue
		}
		realCandidate, err := filepath.EvalSymlinks(absCandidate)
		if err == nil && filepath.Clean(realCandidate) == filepath.Clean(realRoot) {
			return absRoot, true
		}
	}
	// A validated linked worktree of a saved repository is a root in its own
	// right. Only an EXACT checkout root qualifies: a sub-path keeps the saved
	// root as its anchor, as before.
	if worktree, savedRoot, ok := h.resolveWorkspaceRoot(absRoot); ok && samePath(worktree, absRoot) && !samePath(worktree, savedRoot) {
		return absRoot, true
	}
	return "", false
}

// ignoredDirNames are directories skipped during the tree walk because they
// hold generated/vendored content that is large and not source-navigable.
var ignoredDirNames = map[string]bool{
	"node_modules":     true,
	"vendor":           true,
	"dist":             true,
	"build":            true,
	"target":           true,
	".next":            true,
	".venv":            true,
	"venv":             true,
	"__pycache__":      true,
	"coverage":         true,
	"bower_components": true,
	".cache":           true,
}

// veloStoreDirName is velo's per-project snapshot store. It is hard-excluded
// from the tree and file search regardless of show_hidden/includeIgnored: a
// snapshot writes thousands of object files there, none source-navigable.
const veloStoreDirName = ".velo"

// maxTreeNodes bounds the total number of nodes a single tree walk will
// visit, so an unbounded depth=0 request (e.g. from the file picker) on a
// huge monorepo can't hang the request goroutine indefinitely.
const maxTreeNodes = 20000

// maxSymlinkTreeNodes bounds how many nodes symlinked directories may
// contribute to a tree walk IN TOTAL.
//
// A symlinked directory is followed (the Files tab and the picker both let
// the user open one), but it must not be able to consume the tree's budget:
// a project that symlinks a shared asset directory (a photo library, a
// monorepo package, a vendored tree) would otherwise spend all
// maxTreeNodes inside that link and silently drop every not-yet-visited
// sibling subtree — including the project root's own files, which are then
// unsearchable. Measured on a real project: one symlink holding 40731 files
// left the index with 19738 of 177489 files and ZERO root-level files.
//
// The budget is collective, so a project with many symlinks still leaves the
// bulk of the node budget for its own files. The subtree is still walked (so
// a linked folder shows its contents), it just cannot starve the rest of the
// tree. A linked folder is also openable on demand: expanding it issues its
// own request, whose root is that folder, and that request is not bounded by
// this budget.
const maxSymlinkTreeNodes = 2000

// fileTreeWalk is the shared state of one tree walk.
type fileTreeWalk struct {
	// visited counts the nodes this walk has visited, against limit.
	visited int
	// limit is the maximum number of nodes this walk may visit. It is
	// maxTreeNodes for a whole tree.
	limit int
	// symlinkVisited counts the nodes contributed by symlinked subtrees.
	// It is capped separately (see maxSymlinkTreeNodes) so symlinks can
	// never take more than a fixed share of the tree's budget, no matter
	// how many of them a project has.
	symlinkVisited int
	// ancestors holds the resolved real paths of the directories on the
	// CURRENT path from the walk root. A symlink whose target is already
	// an ancestor is a cycle (a/loop -> a) and is not descended into:
	// without this, the walk would recurse until the budget ran out and
	// index the same subtree dozens of times under ever-deeper paths.
	ancestors map[string]bool
	// truncated records that the walk stopped early because it hit its
	// limit, so the result set is incomplete.
	truncated bool
}

// buildFileTree walks the directory tree rooted at cur and returns a FileNode
// whose Path values are relative to base (the resolved root), so the frontend
// contract stays the same whether the root is "." or an absolute path.
// maxDepth caps how deep the walk descends; maxDepth == 0 means unlimited.
// w carries the walk's node budget; it is shared across the whole tree, and a
// symlinked subtree gets its own budget (see maxSymlinkTreeNodes).
// ancestors is the set of resolved real paths of the directories on the path
// to cur; it is used to detect symlink cycles.
func buildFileTree(base, cur string, depth, maxDepth int, w *fileTreeWalk, ancestors map[string]bool, showHidden bool) (FileNode, error) {
	info, err := os.Stat(cur)
	if err != nil {
		return FileNode{}, err
	}

	rel, err := filepath.Rel(base, cur)
	if err != nil {
		rel = cur
	}
	node := FileNode{
		Name:  info.Name(),
		Path:  rel,
		IsDir: info.IsDir(),
	}

	w.visited++
	if !node.IsDir || (maxDepth > 0 && depth >= maxDepth) {
		return node, nil
	}
	if w.visited >= w.limit {
		w.truncated = true
		return node, nil
	}

	// Track the resolved real path of this directory so a symlink that
	// points at an ancestor (a cycle) can be detected below.
	realCur, realErr := filepath.EvalSymlinks(cur)
	if realErr != nil {
		realCur = cur
	}
	if ancestors == nil {
		ancestors = map[string]bool{}
	}
	if !ancestors[realCur] {
		ancestors[realCur] = true
		defer delete(ancestors, realCur)
	}

	entries, err := os.ReadDir(cur)
	if err != nil {
		return node, nil
	}

	// DirEntry.IsDir reports the link itself, so a symlink to a directory
	// reports false here. Classify symlinks by their target so linked folders
	// sort with directories. A broken/unreadable target stays a file.
	type sortableEntry struct {
		entry fs.DirEntry
		isDir bool
		link  bool
	}
	sortable := make([]sortableEntry, len(entries))
	for i, e := range entries {
		isDir := e.IsDir()
		link := false
		if !isDir && e.Type()&fs.ModeSymlink != 0 {
			link = true
			if st, err := os.Stat(filepath.Join(cur, e.Name())); err == nil && st.IsDir() {
				isDir = true
			}
		}
		sortable[i] = sortableEntry{entry: e, isDir: isDir, link: link}
	}
	// VISIT order: files before directories, each name-sorted.
	//
	// The node budget is consumed as the walk proceeds and it stops DEAD when
	// exhausted, so a directory visited first can swallow the remaining
	// budget and starve the files that come after it — including a
	// directory's own files. Visiting a directory's files first guarantees
	// every file in that directory is indexed before any subtree competes
	// for the budget, so a project root's own files (README.md, package.json,
	// …) are always searchable even in a huge tree.
	visit := make([]fs.DirEntry, 0, len(sortable))
	sort.SliceStable(sortable, func(i, j int) bool {
		if sortable[i].isDir != sortable[j].isDir {
			return !sortable[i].isDir
		}
		return sortable[i].entry.Name() < sortable[j].entry.Name()
	})
	for i := range sortable {
		visit = append(visit, sortable[i].entry)
	}

	for _, e := range visit {
		if w.visited >= w.limit {
			w.truncated = true
			break
		}
		// velo's snapshot store is never source-navigable: hide it even when
		// showHidden asks for dot-directories.
		if e.Name() == veloStoreDirName {
			continue
		}
		if !showHidden && (strings.HasPrefix(e.Name(), ".") || ignoredDirNames[e.Name()]) {
			continue
		}
		childPath := filepath.Join(cur, e.Name())
		childInfo, err := os.Lstat(childPath)
		if err != nil {
			continue
		}
		// A symlinked directory is walked, but with its OWN node budget so it
		// cannot consume the whole tree's budget (see maxSymlinkTreeNodes).
		if childInfo.Mode()&fs.ModeSymlink != 0 {
			target, statErr := os.Stat(childPath)
			if statErr != nil || !target.IsDir() {
				// A symlink to a file (or a broken link) is just an entry.
				relChild, relErr := filepath.Rel(base, childPath)
				if relErr != nil {
					relChild = childPath
				}
				w.visited++
				node.Children = append(node.Children, FileNode{
					Name:  e.Name(),
					Path:  relChild,
					IsDir: false,
				})
				continue
			}
			// The subtree may not exceed the remaining collective symlink
			// budget, so a project with many symlinks still leaves the bulk
			// of the node budget for its own files.
			budget := maxSymlinkTreeNodes - w.symlinkVisited
			if budget <= 0 {
				w.truncated = true
				continue
			}
			// A symlink that points at one of its own ancestors is a cycle.
			// Descending into it would recurse until the budget ran out and
			// index the same subtree under ever-deeper paths
			// (a/loop/loop/.../file.txt). The link is still LISTED, it is
			// just not walked.
			realTarget, evalErr := filepath.EvalSymlinks(childPath)
			if evalErr != nil {
				realTarget = ""
			}
			if evalErr == nil && ancestors[realTarget] {
				relChild, relErr := filepath.Rel(base, childPath)
				if relErr != nil {
					relChild = childPath
				}
				w.visited++
				node.Children = append(node.Children, FileNode{
					Name:  e.Name(),
					Path:  relChild,
					IsDir: true,
				})
				continue
			}
			sw := &fileTreeWalk{limit: budget}
			child, err := buildFileTree(base, childPath, depth+1, maxDepth, sw, ancestors, showHidden)
			// The subtree's nodes still count against the tree's total, so the
			// overall truncation signal stays honest.
			w.visited += sw.visited
			w.symlinkVisited += sw.visited
			if sw.truncated {
				w.truncated = true
			}
			if err != nil {
				continue
			}
			node.Children = append(node.Children, child)
			continue
		}
		child, err := buildFileTree(base, childPath, depth+1, maxDepth, w, ancestors, showHidden)
		if err != nil {
			continue
		}
		node.Children = append(node.Children, child)
	}
	// Display order: directories first, then files, each name-sorted. The
	// frontend renders the tree in the order the server sends it, so the
	// response order must not depend on the visit order above.
	sort.SliceStable(node.Children, func(i, j int) bool {
		if node.Children[i].IsDir != node.Children[j].IsDir {
			return node.Children[i].IsDir
		}
		return node.Children[i].Name < node.Children[j].Name
	})

	return node, nil
}

func (h *Handler) HandleUndo(w http.ResponseWriter, r *http.Request) {
	ag := h.activeAgentForRuns(r.URL.Query().Get("session"))
	if ag == nil {
		writeError(w, http.StatusNotFound, "no active agent for session")
		return
	}
	path, err := ag.UndoLastChange()
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": path, "action": "undo"})
}

func (h *Handler) HandleRedo(w http.ResponseWriter, r *http.Request) {
	ag := h.activeAgentForRuns(r.URL.Query().Get("session"))
	if ag == nil {
		writeError(w, http.StatusNotFound, "no active agent for session")
		return
	}
	path, err := ag.RedoLastChange()
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": path, "action": "redo"})
}
