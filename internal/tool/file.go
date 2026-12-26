package tool

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	// Register decoders so image.DecodeConfig can report dimensions in the
	// image stub for the common raster formats.
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/paths"
	"github.com/u007/ocode/internal/pathscope"
	"github.com/u007/ocode/internal/snapshot"
)

const defaultReadLines = 50
const maxReadLines = 250

// maxReadLineChars clamps a single line in line mode; the clamp hint carries
// the byte offset so the rest is reachable via offset_bytes.
const maxReadLineChars = 2000

// maxReadOutputChars bounds one read result (line or byte mode) so a wide
// file cannot build a multi-MB string only for the agent layer to discard it.
const maxReadOutputChars = 12000
const maxImageBytes = 20 * 1024 * 1024 // 20 MB — max embedded image size

var (
	extraAllowedRootsMu    sync.RWMutex
	persistentAllowedRoots map[string]struct{}
	tempAllowedRootRefs    map[string]int
)

func setExtraAllowedPaths(paths []string) {
	normalized := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		if root, ok := normalizeRootPath(p); ok {
			normalized[root] = struct{}{}
		}
	}
	extraAllowedRootsMu.Lock()
	persistentAllowedRoots = normalized
	if tempAllowedRootRefs == nil {
		tempAllowedRootRefs = make(map[string]int)
	}
	extraAllowedRootsMu.Unlock()
}

// AddExtraAllowedPath adds one path root to the runtime allowlist.
// Returns true when the path was normalized and is present in the allowlist.
func AddExtraAllowedPath(path string) bool {
	root, ok := normalizeRootPath(path)
	if !ok {
		return false
	}
	extraAllowedRootsMu.Lock()
	defer extraAllowedRootsMu.Unlock()
	if persistentAllowedRoots == nil {
		persistentAllowedRoots = make(map[string]struct{})
	}
	persistentAllowedRoots[root] = struct{}{}
	return true
}

// HasExtraAllowedPath reports whether path (after normalization) is in the
// runtime extra allowlist.
func HasExtraAllowedPath(path string) bool {
	root, ok := normalizeRootPath(path)
	if !ok {
		return false
	}
	extraAllowedRootsMu.RLock()
	defer extraAllowedRootsMu.RUnlock()
	if _, ok := persistentAllowedRoots[root]; ok {
		return true
	}
	return tempAllowedRootRefs[root] > 0
}

// RemoveExtraAllowedPath removes one normalized root from the runtime
// allowlist. It returns true when a matching entry existed and was removed.
func RemoveExtraAllowedPath(path string) bool {
	root, ok := normalizeRootPath(path)
	if !ok {
		return false
	}
	extraAllowedRootsMu.Lock()
	defer extraAllowedRootsMu.Unlock()
	if _, ok := persistentAllowedRoots[root]; !ok {
		return false
	}
	delete(persistentAllowedRoots, root)
	return true
}

// SetPersistentExtraAllowedPaths replaces the persistent runtime allowlist
// with the given roots (normalizing each). Used by the web/desktop server so
// a paths-config write (PUT /api/config/ocode/paths) takes effect immediately
// for tools executed by the server process — the TUI mutates the same
// allowlist incrementally via AddExtraAllowedPath/RemoveExtraAllowedPath.
func SetPersistentExtraAllowedPaths(paths []string) {
	setExtraAllowedPaths(paths)
}

// AcquireTemporaryAllowedPath increments a temporary in-memory lease for root.
// The path remains allowed until a matching ReleaseTemporaryAllowedPath call.
func AcquireTemporaryAllowedPath(path string) bool {
	root, ok := normalizeRootPath(path)
	if !ok {
		return false
	}
	extraAllowedRootsMu.Lock()
	defer extraAllowedRootsMu.Unlock()
	if tempAllowedRootRefs == nil {
		tempAllowedRootRefs = make(map[string]int)
	}
	tempAllowedRootRefs[root]++
	return true
}

// ReleaseTemporaryAllowedPath decrements one temporary lease for root.
// It returns true when a temporary lease existed.
func ReleaseTemporaryAllowedPath(path string) bool {
	root, ok := normalizeRootPath(path)
	if !ok {
		return false
	}
	extraAllowedRootsMu.Lock()
	defer extraAllowedRootsMu.Unlock()
	count := tempAllowedRootRefs[root]
	if count <= 0 {
		return false
	}
	if count == 1 {
		delete(tempAllowedRootRefs, root)
	} else {
		tempAllowedRootRefs[root] = count - 1
	}
	return true
}

func getExtraAllowedRoots() []string {
	extraAllowedRootsMu.RLock()
	defer extraAllowedRootsMu.RUnlock()
	if len(persistentAllowedRoots) == 0 && len(tempAllowedRootRefs) == 0 {
		return nil
	}
	out := make([]string, 0, len(persistentAllowedRoots)+len(tempAllowedRootRefs))
	for root := range persistentAllowedRoots {
		out = append(out, root)
	}
	for root := range tempAllowedRootRefs {
		if _, ok := persistentAllowedRoots[root]; ok {
			continue
		}
		out = append(out, root)
	}
	return out
}

// getExtraAllowedRootsForContext returns the extra roots for this tool call.
// An explicit per-agent list in ctx replaces the global persistent list (so a
// multi-project server never leaks another project's roots); temporary leases
// are always included.
func getExtraAllowedRootsForContext(ctx context.Context) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0)
	add := func(root string) {
		if root == "" {
			return
		}
		if _, ok := seen[root]; ok {
			return
		}
		seen[root] = struct{}{}
		out = append(out, root)
	}
	if explicit, ok := extraAllowedRootsFromContext(ctx); ok {
		for _, root := range explicit {
			if nr, ok := normalizeRootPath(root); ok {
				add(nr)
			}
		}
	} else {
		extraAllowedRootsMu.RLock()
		for root := range persistentAllowedRoots {
			add(root)
		}
		extraAllowedRootsMu.RUnlock()
	}
	extraAllowedRootsMu.RLock()
	for root := range tempAllowedRootRefs {
		add(root)
	}
	extraAllowedRootsMu.RUnlock()
	return out
}

func normalizeRootPath(p string) (string, bool) {
	abs, err := filepath.Abs(expandTilde(p))
	if err != nil {
		return "", false
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		dir := filepath.Dir(abs)
		resolvedDir, dirErr := filepath.EvalSymlinks(dir)
		if dirErr != nil {
			return "", false
		}
		resolved = filepath.Join(resolvedDir, filepath.Base(abs))
	}
	return filepath.Clean(resolved), true
}

// resolveExistingAncestor resolves symlinks on abs, walking up to the
// nearest ancestor that actually exists when abs itself (or its immediate
// parent) hasn't been created yet — e.g. a first write into a brand-new
// nested directory like ".ocode/plans/". A single-level fallback would
// wrongly report a legitimate in-project path as outside the working
// directory whenever more than one path component is still missing.
func resolveExistingAncestor(abs string) (string, error) {
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved, nil
	}
	var missing []string
	dir := abs
	for {
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("path %q does not resolve under any existing ancestor", abs)
		}
		missing = append([]string{filepath.Base(dir)}, missing...)
		if resolvedParent, err := filepath.EvalSymlinks(parent); err == nil {
			return filepath.Join(append([]string{resolvedParent}, missing...)...), nil
		}
		dir = parent
	}
}

func pathWithinRoot(path, root string) bool {
	if path == root {
		return true
	}
	rootWithSep := root + string(filepath.Separator)
	if root == string(filepath.Separator) {
		// A bare "/" root would otherwise become "//" and match nothing.
		rootWithSep = root
	}
	return strings.HasPrefix(path, rootWithSep)
}

// toolResultCacheDir returns the directory where truncated tool outputs are saved.
func toolResultCacheDir() string {
	if env := os.Getenv("XDG_STATE_HOME"); env != "" {
		return filepath.Join(env, "opencode", "tool-results")
	}
	home, _ := os.UserHomeDir()
	if runtime.GOOS == "windows" {
		if base := os.Getenv("LOCALAPPDATA"); base != "" {
			return filepath.Join(base, "opencode", "tool-results")
		}
	}
	return filepath.Join(home, ".local", "state", "opencode", "tool-results")
}

// expandTilde replaces a leading ~ or ~user with the user's home directory.
// If the input doesn't start with ~, it is returned unchanged.
func expandTilde(p string) string {
	if !strings.HasPrefix(p, "~") {
		return p
	}
	// Exactly "~" or "~/" prefix.
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return p // can't resolve; return as-is
		}
		if p == "~" {
			return home
		}
		return filepath.Join(home, p[2:])
	}
	// ~otheruser form – not supported, return as-is.
	return p
}

// StripLineRef is the exported form of stripLineRef, for callers outside this
// package that must see the same target the file tools will act on (e.g. a
// permission guard) instead of re-parsing the line-reference suffix.
func StripLineRef(p string) string {
	return stripLineRef(p)
}

// stripLineRef removes a trailing ":L" or ":L-M" line/range reference from a
// path (the vim/editor convention "path:start-end"). The file-editing and
// read tools take start_line/end_line as separate arguments, so a stray
// ":197-224" suffix would otherwise be treated as part of the filename: the
// open/read fails, the edit silently never happens, and it never reaches the
// changes tab. Only the strict digit form is stripped — "path:abc" or
// "path:1.2" is left untouched so genuinely colon-bearing filenames (and
// Windows drive letters like "C:") are unaffected.
func stripLineRef(p string) string {
	colon := strings.LastIndexByte(p, ':')
	if colon < 0 {
		return p
	}
	suffix := p[colon+1:]
	// ":199" or ":199-224"
	if allDigits(suffix) {
		return p[:colon]
	}
	if dash := strings.IndexByte(suffix, '-'); dash > 0 {
		if allDigits(suffix[:dash]) && allDigits(suffix[dash+1:]) {
			return p[:colon]
		}
	}
	return p
}

// allDigits reports whether s is non-empty and consists only of ASCII digits.
func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// ConfinedPath is the exported form of confinedPath for callers outside this
// package (the browser tool's upload action): it resolves p against the
// session's project root and refuses any path outside the workspace, the
// configured extra roots, temp directories and the caches. See confinedPath for
// the full rules.
func ConfinedPath(ctx context.Context, p string) (string, error) {
	return confinedPath(ctx, p)
}

// confinedPath resolves p against the agent's working directory (the session
// project root, supplied via WithWorkDir in the tool-execution context) and
// verifies that the result is within the workspace, a configured extra root,
// a well-known temp directory, the tool-results cache, or the managed
// repository cache. It returns the cleaned absolute path on success, or an
// error if the path would escape all allowed roots.
//
// Relative paths are joined onto the chat folder when ctx carries one
// (WithActiveCwd), else onto the project root, never onto the process working
// directory: the process cwd is whatever directory ocode was launched from and
// is frequently not the project root. The containment check is always against
// the project root, so a chat folder can reach anywhere inside the project but
// nothing outside it. When ctx carries no workDir (non-agent callers such as
// ocodeconfig, and most unit tests) it falls back to os.Getwd(), preserving the
// previous behavior.
func confinedPath(ctx context.Context, p string) (string, error) {
	wd := workDirFromContext(ctx)
	if wd == "" {
		var err error
		wd, err = os.Getwd()
		if err != nil {
			return "", fmt.Errorf("could not determine working directory: %w", err)
		}
	}
	expanded := expandTilde(p)
	// Tolerate a trailing ":L" / ":L-M" editor line reference (e.g. the agent
	// emitting "path:197-224"); the dedicated start_line/end_line arguments
	// already carry the range, so the suffix must not become part of the
	// filename (which would make the edit fail and never reach the changes tab).
	expanded = stripLineRef(expanded)
	var abs string
	if filepath.IsAbs(expanded) {
		abs = expanded
	} else {
		base := wd
		if acd := activeCwdFromContext(ctx); acd != "" {
			base = acd
		}
		abs = filepath.Join(base, expanded)
	}
	if !filepath.IsAbs(abs) {
		return "", fmt.Errorf("invalid path %q: could not resolve to an absolute path", p)
	}
	if pathscope.IsTempDir(abs) {
		return abs, nil
	}
	resolved, err := resolveExistingAncestor(abs)
	if err != nil {
		return "", fmt.Errorf("path %q is outside the working directory", p)
	}
	resolved = filepath.Clean(resolved)
	wdResolved, ok := normalizeRootPath(wd)
	if !ok {
		return "", fmt.Errorf("could not resolve working directory")
	}
	if pathWithinRoot(resolved, wdResolved) {
		return resolved, nil
	}
	for _, root := range getExtraAllowedRootsForContext(ctx) {
		if pathWithinRoot(resolved, root) {
			return resolved, nil
		}
	}
	if pathscope.IsTempDir(resolved) {
		return resolved, nil
	}
	// Managed caches: the tool-results state dir and the cloned-repo cache.
	// These are created lazily on first use, so they must be normalized with
	// normalizeLazyDir (via CacheRoots) rather than the eager
	// normalizeRootPath. normalizeRootPath gives up when neither the path nor
	// its parent exists yet, which on a fresh machine left the cache dir OUT
	// of the allowed set even though the permission layer's AllowedRoots had
	// already auto-authorized it — an auto-grant then hard-errored here with
	// "outside the working directory". CacheRoots() is the single root set
	// shared with the permission scope model, so confinement and
	// authorization agree by construction.
	for _, root := range CacheRoots() {
		// CacheRoots only returns resolved absolute paths, but an empty root
		// would make pathWithinRoot("", …) match every absolute path, so the
		// fail-open is excluded here rather than trusted upstream.
		if root == "" {
			continue
		}
		if pathWithinRoot(resolved, root) {
			return resolved, nil
		}
	}
	// Allow access to ocode's global data dir (memory, sessions, auth, usage).
	if dataDir, err := paths.GlobalDataDir(); err == nil {
		if dataDirResolved, ok := normalizeRootPath(dataDir); ok && pathWithinRoot(resolved, dataDirResolved) {
			return resolved, nil
		}
	}
	// Allow access to ocode's global config dir (opencode.json, ocodeconfig.json,
	// skills, plugins). The auto-LLM permission layer pre-authorizes this root
	// (PermissionManager.AllowedRoots); confinement must agree or an auto-grant
	// would hard-error at execution. pathWithinRoot is prefix-boundary safe, so
	// the parent ~/.config and sibling dirs stay confined.
	if configDir, err := paths.GlobalConfigDir(); err == nil {
		if configResolved, ok := normalizeRootPath(configDir); ok && pathWithinRoot(resolved, configResolved) {
			return resolved, nil
		}
	}
	// Allow access to the fixed global git-ignore files (core.excludesFile
	// default + legacy globals). The permission layer pre-authorizes these
	// exact files (not their parent dirs); confinement must agree or an
	// auto-grant would hard-error at execution. Exact-file match only —
	// normalize + equality, never a subtree prefix, so ~/.config and $HOME
	// stay confined.
	for _, ignoreFile := range paths.GitIgnoreFiles() {
		if ignoreResolved, ok := normalizeRootPath(ignoreFile); ok && resolved == ignoreResolved {
			return resolved, nil
		}
	}
	return "", fmt.Errorf("path %q is outside the working directory", p)
}

// confinedReadPath resolves a read target through confinedPath and, when the
// literal path does not exist, retries with Unicode space variants normalized
// (macOS screenshot filenames use U+202F before AM/PM and models routinely
// re-emit it as an ASCII space — see ResolveReadTarget).
//
// The recovered sibling is re-confined, so a symlinked sibling cannot escape
// the allowed roots. This is deliberately read-only: write/edit keep the
// literal path so a create-a-new-file flow can never silently overwrite a
// differently-spaced existing file.
func confinedReadPath(ctx context.Context, p string) (string, error) {
	safe, err := confinedPath(ctx, p)
	if err != nil {
		return "", err
	}
	if _, statErr := os.Lstat(safe); statErr == nil {
		return safe, nil
	}
	res := ResolveReadTarget(safe, 0)
	if !res.Exists || res.Path == safe {
		return safe, nil
	}
	altSafe, altErr := confinedPath(ctx, res.Path)
	if altErr != nil {
		// The variant resolves outside the allowed roots; fall back to the
		// literal path so the caller reports the original miss.
		return safe, nil
	}
	return altSafe, nil
}

type ReadTool struct{}

var (
	_ ContextualTool            = ReadTool{}
	_ ContextualImageResultTool = ReadTool{}
)

func (t ReadTool) Name() string        { return "read" }
func (t ReadTool) Description() string { return "Read file contents from the codebase" }
func (t ReadTool) Parallel() bool      { return true }
func (t ReadTool) Definition() map[string]interface{} {
	return map[string]interface{}{
		"name":        "read",
		"description": fmt.Sprintf("Read file contents. Returns up to %d lines by default (max %d). Use start_line/end_line to paginate large files. Lines longer than %d chars are clamped with an offset_bytes hint; use offset_bytes/max_bytes to page inside them. Image files (png/jpg/gif/webp/etc.) are handled automatically: a vision-capable model receives the image itself, others get a text description — no need to route images to a separate tool.", defaultReadLines, maxReadLines, maxReadLineChars),
		"parameters": map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"path": map[string]interface{}{
					"type":        "string",
					"description": "Path to the file to read",
				},
				"start_line": map[string]interface{}{
					"type":        "integer",
					"description": "1-based line to start reading from (default: 1)",
				},
				"end_line": map[string]interface{}{
					"type":        "integer",
					"description": fmt.Sprintf("1-based last line to read inclusive (default: start_line + %d - 1, max range: %d lines)", defaultReadLines, maxReadLines),
				},
				"offset": map[string]interface{}{
					"type":        "integer",
					"description": "Alias for start_line (1-based line to start from)",
				},
				"limit": map[string]interface{}{
					"type":        "integer",
					"description": fmt.Sprintf("Alias for a line count from start: reads `limit` lines (max %d)", maxReadLines),
				},
				"offset_bytes": map[string]interface{}{
					"type":        "integer",
					"description": "Byte mode: 0-based byte offset to start from. Returns a raw byte window instead of numbered lines. Use to page inside a very long line (minified JS, JSON blobs) that line mode clamps.",
				},
				"max_bytes": map[string]interface{}{
					"type":        "integer",
					"description": fmt.Sprintf("Byte mode: window size in bytes (default %d, max %d). Only meaningful with offset_bytes.", maxReadOutputChars, maxReadOutputChars),
				},
			},
			"required": []string{"path"},
		},
	}
}

// Execute implements Tool. Callers without a context (tests, TUI direct calls,
// orphan recovery, permission checks) resolve relative paths against the
// process cwd; the agent calls ExecuteCtx with the session workdir instead.
func (t ReadTool) Execute(args json.RawMessage) (string, error) {
	return t.ExecuteCtx(context.Background(), args)
}

// ExecuteCtx implements ContextualTool. Anchoring relative paths on the
// session's project root (WithWorkDir) matters because the desktop app is
// launched from Finder with cwd "/", so a bare relative read would otherwise
// miss every project file (the search tools already anchor this way — see
// TestSearchToolsUseContextWorkDir).
func (t ReadTool) ExecuteCtx(ctx context.Context, args json.RawMessage) (string, error) {
	var params struct {
		Path      string `json:"path"`
		StartLine int    `json:"start_line"`
		EndLine   int    `json:"end_line"`
		// Claude-Code-style aliases. Models are strongly biased toward emitting
		// {offset, limit} regardless of the advertised schema; honoring them as
		// aliases prevents a silent reread loop where every paginated read
		// returns lines 1..50 again. offset → start line, limit → line count.
		Offset int `json:"offset"`
		Limit  int `json:"limit"`
		// Byte mode: page by byte window, bypassing line splitting. The only
		// way to reach the interior of a line longer than maxReadLineChars.
		OffsetBytes *int `json:"offset_bytes"`
		MaxBytes    int  `json:"max_bytes"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return "", err
	}

	safe, err := confinedReadPath(ctx, params.Path)
	if err != nil {
		return "", err
	}

	if params.OffsetBytes != nil {
		return readByteWindow(params.Path, safe, *params.OffsetBytes, params.MaxBytes)
	}

	f, err := os.Open(safe)
	if err != nil {
		return "", fmt.Errorf("failed to read file %s: %w", params.Path, err)
	}
	defer f.Close()

	// Sniff the first readSniffHead bytes for image content. Images are not
	// text: splitting binary into "lines" ships garbage. Return a concise
	// description instead. When the active model has vision, the agent layer
	// additionally attaches the pixels as a vision block (see
	// handleToolCallWithImages) — this stub is what non-vision models and
	// text-only tool paths (orphan recovery, permission checks) see.
	head := make([]byte, readSniffHead)
	n, rerr := io.ReadFull(f, head)
	if rerr != nil && rerr != io.EOF && rerr != io.ErrUnexpectedEOF {
		return "", fmt.Errorf("failed to read file %s: %w", params.Path, rerr)
	}
	head = head[:n]
	if mime := sniffImageMIME(head); mime != "" {
		info, serr := f.Stat()
		if serr != nil {
			return "", fmt.Errorf("failed to stat file %s: %w", params.Path, serr)
		}
		return imageStubSized(params.Path, head, mime, info.Size()), nil
	}

	start := params.StartLine
	if start <= 0 {
		start = params.Offset
	}
	if start <= 0 {
		start = 1
	}
	res, err := scanLineWindow(f, head, start, endLineFor(start, params.EndLine, params.Limit))
	if err != nil {
		return "", fmt.Errorf("failed to read file %s: %w", params.Path, err)
	}
	// Out of range is only decidable on an uncapped scan: when the cap
	// stopped the scan, res.total is a lower bound and the requested start
	// may exist beyond it.
	if !res.truncated && start > res.total {
		return fmt.Sprintf("(file has %d lines, start_line=%d is out of range)", res.total, start), nil
	}
	if res.truncated && res.end < start {
		return fmt.Sprintf("(line scan stopped at the %d-byte cap before start_line=%d; use offset_bytes to page instead)", maxReadScanBytes, start), nil
	}
	if res.budgetStopped {
		return res.out, nil
	}
	// Continuation hint whenever unserved lines follow the window: a short
	// file that ended inside the requested range (end > total) is the only
	// case with none. A capped scan always has more content past res.end.
	if res.end < res.total || (res.truncated && res.end >= res.total) {
		sb := strings.Builder{}
		sb.WriteString(res.out)
		sb.WriteString(fmt.Sprintf("…(use start_line=%d, end_line=%d to continue)\n", res.end+1, res.end+defaultReadLines))
		return sb.String(), nil
	}
	return res.out, nil
}

// endLineFor resolves the requested [start, end] window exactly as the old
// inline resolution did: end_line > 0 wins, then limit alias, then
// defaultReadLines, clamped to maxReadLines.
func endLineFor(start, endParam, limitParam int) int {
	end := endParam
	if end <= 0 && limitParam > 0 {
		end = start + limitParam - 1
	}
	if end <= 0 {
		end = start + defaultReadLines - 1
	}
	if end-start+1 > maxReadLines {
		end = start + maxReadLines - 1
	}
	return end
}

// imageStubSized is imageStub with an explicit byte size (the streaming path
// only holds the sniff head, not the whole file).
func imageStubSized(path string, head []byte, mime string, size int64) string {
	dims := ""
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(head)); err == nil {
		dims = fmt.Sprintf("%dx%d ", cfg.Width, cfg.Height)
	}
	return fmt.Sprintf(
		"[image file: %s — %s%s, %s — not shown as text. A vision-capable model receives the image automatically when reading it; otherwise use the ocr tool to extract any text it contains.]",
		path, dims, mime, humanBytes64(size),
	)
}

func humanBytes64(n int64) string {
	return humanBytes(int(n))
}

// runeByteIndex returns the byte index of the n-th rune in s (len(s) if s has
// fewer than n runes).
func runeByteIndex(s string, n int) int {
	count := 0
	for i := range s {
		if count == n {
			return i
		}
		count++
	}
	return len(s)
}

// maxReadScanBytes caps how far into a file line mode will scan. start_line
// can name a deep offset, so the cap is generous — but a request beyond it
// still returns the same out-of-range/clamp-hint output a full read would,
// never a failure. Text files the tools are meant for are far below it; the
// cap exists so one call on a multi-GB path cannot allocate the whole file
// (the old os.ReadFile + strings.Split doubled it in memory before
// truncation — see TODO.md's desktop-memory investigation). Var, not const,
// so tests can shrink it.
var maxReadScanBytes = int64(64 << 20) // 64 MiB

// readSniffHead bounds the content-sniffing prefix. http.DetectContentType
// examines only the first 512 bytes, and image.DecodeConfig needs just the
// header block — well under 64KB for the supported raster formats — so the
// stub path never loads a whole image just to reject it as text.
const readSniffHead = 64 << 10

// maxReadLineRetain caps the bytes retained per line: the first
// maxReadLineChars runes always fit (a rune is ≤4 bytes), which is all the
// clamp rendering needs. Lines longer than this keep only their prefix; the
// clamp hint's byte offset stays exact because the full line length is
// tracked separately.
const maxReadLineRetain = maxReadLineChars*4 + 64

// lineScanResult is what the bounded streaming read produces for Execute's
// line mode.
type lineScanResult struct {
	out           string // rendered lines (same format as the old loop)
	end           int    // last line rendered (start-1 when none)
	total         int    // lines observed in the scanned prefix (Split-equivalent)
	truncated     bool   // scan stopped at maxReadScanBytes before EOF
	budgetStopped bool   // stopped at maxReadOutputChars (old loop returned here)
}

// countNonContinuation counts bytes that are not UTF-8 continuation bytes.
// Equal to utf8.RuneCount for valid UTF-8; for invalid sequences it counts
// multi-byte-rune starts as one instead of one-per-invalid-byte. Only used
// for lines too large to retain, whose real count is far above the clamp
// threshold either way.
func countNonContinuation(b []byte) int {
	n := 0
	for _, c := range b {
		if c&0xC0 != 0x80 {
			n++
		}
	}
	return n
}

// scanLineWindow streams the file once and renders lines [start, end] with
// the exact output the previous os.ReadFile + strings.Split path produced:
// same numbered lines, same long-line clamp hints with byte offsets, same
// output budget message, same trailing continuation hint. Memory is O(1) in
// file size — at most the 64KB sniff head, one 64KB read buffer, and one
// retained line prefix — instead of the whole file doubled by the old
// ReadFile+Split.
func scanLineWindow(f *os.File, head []byte, start, end int) (lineScanResult, error) {
	// head is the sniff prefix ALREADY consumed from f by the caller: it is
	// replayed into the reader and the seek skips past it, so the stream never
	// sees those bytes twice and file offsets stay absolute.
	if _, err := f.Seek(int64(len(head)), io.SeekStart); err != nil {
		return lineScanResult{}, err
	}
	rest := maxReadScanBytes - int64(len(head))
	if rest < 0 {
		rest = 0
	}
	r := bufio.NewReaderSize(io.MultiReader(bytes.NewReader(head), io.LimitReader(f, rest)), 64<<10)

	res := lineScanResult{end: start - 1}
	var sb strings.Builder
	var line []byte // retained prefix of the current line
	lineFull := 0   // full byte length of the current line, excluding the \n
	lineCapped := false
	nonCont := 0   // non-continuation bytes once the line overflows the retain cap
	lineStart := 0 // byte offset of the current line's first byte
	lineNum := 0
	scannedToEOF := false

	for {
		// Assemble one newline-separated segment. strings.Split semantics:
		// the trailing empty segment after a final newline counts as a line,
		// \r stays in the line, and the last segment without a newline is one
		// too.
		line = line[:0]
		lineFull = 0
		lineCapped = false
		nonCont = 0
		hadNL := false
		eof := false
		for {
			chunk, rerr := r.ReadSlice('\n')
			switch {
			case rerr == nil:
				// chunk includes the trailing newline.
			case rerr == bufio.ErrBufferFull:
				// Segment longer than the buffer; keep accumulating.
			case rerr == io.EOF:
				eof = true
			default:
				return res, rerr
			}
			piece := chunk
			if rerr == nil {
				piece = chunk[:len(chunk)-1]
				hadNL = true
			}
			lineFull += len(piece)
			// Retain at most maxReadLineRetain bytes (enough for the first
			// maxReadLineChars runes) but count every rune exactly. On the
			// transition slice the retained prefix (line + piece[:room]) and
			// the dropped tail (piece[room:]) together are the whole piece,
			// so counting line + piece once covers everything exactly.
			if !lineCapped {
				room := maxReadLineRetain - len(line)
				if room >= len(piece) {
					line = append(line, piece...)
				} else {
					nonCont += countNonContinuation(line) + countNonContinuation(piece)
					if room > 0 {
						line = append(line, piece[:room]...)
					}
					lineCapped = true
				}
			} else {
				nonCont += countNonContinuation(piece)
			}
			if rerr == bufio.ErrBufferFull {
				continue
			}
			break
		}
		lineNum++

		if lineNum >= start && lineNum <= end {
			// Budget check before rendering, exactly as the old loop did: the
			// budget message names the last rendered line and the next one.
			if sb.Len() >= maxReadOutputChars {
				sb.WriteString(fmt.Sprintf("…(stopped at line %d: output budget of %d chars reached; continue with start_line=%d)\n", res.end, maxReadOutputChars, lineNum))
				res.budgetStopped = true
				res.total = lineNum
				res.out = sb.String()
				return res, nil
			}
			runes := 0
			if lineCapped {
				runes = nonCont
			} else {
				runes = utf8.RuneCount(line)
			}
			if runes > maxReadLineChars {
				cut := runeByteIndex(string(line), maxReadLineChars)
				sb.WriteString(fmt.Sprintf("%d\t%s…[line %d is %d chars, showing %d; read offset_bytes=%d for the rest]\n",
					lineNum, line[:cut], lineNum, runes, maxReadLineChars, lineStart+cut))
			} else {
				sb.WriteString(fmt.Sprintf("%d\t%s\n", lineNum, line))
			}
			res.end = lineNum
		}
		lineStart += lineFull + 1
		if !hadNL {
			scannedToEOF = eof
			break
		}
		if eof {
			// strings.Split("a\n", "\n") == ["a", ""]: the empty segment
			// after a final newline is a real line.
			lineNum++
			scannedToEOF = eof
			break
		}
	}
	res.total = lineNum

	// Truncation probe: the LimitReader EOF'd at the cap, so one more byte
	// past it tells a capped scan from a file that just happens to end there.
	if !scannedToEOF {
		var probe [1]byte
		n, perr := f.ReadAt(probe[:], maxReadScanBytes)
		res.truncated = n > 0
		if perr != nil && perr != io.EOF {
			return res, perr
		}
	}
	res.out = sb.String()
	return res, nil
}

// readByteWindow returns a raw [offset, offset+size) slice of the file with a
// header naming the window and a hint for the next one. Only the window is
// read from disk, so a multi-MB file costs one seek plus size bytes.
func readByteWindow(displayPath, safe string, offset, size int) (string, error) {
	if offset < 0 {
		return "", fmt.Errorf("offset_bytes must be >= 0, got %d", offset)
	}
	if size <= 0 || size > maxReadOutputChars {
		size = maxReadOutputChars
	}
	f, err := os.Open(safe)
	if err != nil {
		return "", fmt.Errorf("failed to open file %s: %w", displayPath, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("failed to stat file %s: %w", displayPath, err)
	}
	total := int(info.Size())
	if offset >= total {
		return fmt.Sprintf("(file is %d bytes, offset_bytes=%d is out of range)", total, offset), nil
	}
	buf := make([]byte, size)
	n, err := f.ReadAt(buf, int64(offset))
	if err != nil && err != io.EOF {
		return "", fmt.Errorf("failed to read file %s at offset %d: %w", displayPath, offset, err)
	}
	end := offset + n
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("[bytes %d-%d of %d]\n", offset, end, total))
	sb.Write(buf[:n])
	sb.WriteString("\n")
	if end < total {
		sb.WriteString(fmt.Sprintf("…(use offset_bytes=%d to continue)\n", end))
	}
	return sb.String(), nil
}

// ExecuteImage implements tool.ImageResultTool. It reads an image file through
// the same path-confinement as Execute and returns the raw bytes plus the
// sniffed content type. The agent layer calls this only after deciding the
// target is a decodable image and the active model can see images; it then
// resizes and embeds the bytes as a vision block.
func (t ReadTool) ExecuteImage(args json.RawMessage) ([]byte, string, error) {
	return t.ExecuteImageCtx(context.Background(), args)
}

// ExecuteImageCtx implements ContextualImageResultTool so the vision byte
// read anchors relative paths on the session's project root, matching
// ExecuteCtx.
func (t ReadTool) ExecuteImageCtx(ctx context.Context, args json.RawMessage) ([]byte, string, error) {
	var params struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return nil, "", err
	}
	safe, err := confinedReadPath(ctx, params.Path)
	if err != nil {
		return nil, "", err
	}
	raw, err := os.ReadFile(safe)
	if err != nil {
		return nil, "", fmt.Errorf("failed to read image %s: %w", params.Path, err)
	}
	if len(raw) > maxImageBytes {
		return nil, "", fmt.Errorf("image %s is %d bytes, exceeds the %d byte embed limit", params.Path, len(raw), maxImageBytes)
	}
	mime := sniffImageMIME(raw)
	if mime == "" {
		return nil, "", fmt.Errorf("file %s is not a recognized image", params.Path)
	}
	return raw, mime, nil
}

// sniffImageMIME returns the image content type of raw via content sniffing, or
// "" when the bytes are not an image. Content sniffing (not extension) keeps
// this robust to mislabeled files and needs no format list to maintain.
func sniffImageMIME(raw []byte) string {
	ct := http.DetectContentType(raw)
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = ct[:i]
	}
	if strings.HasPrefix(ct, "image/") {
		return ct
	}
	return ""
}

func humanBytes(n int) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%dB", n)
	}
	div, exp := int64(unit), 0
	for x := int64(n) / unit; x >= unit; x /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f%cB", float64(n)/float64(div), "KMGTPE"[exp])
}

type WriteTool struct {
	Config *config.Config
}

func (t WriteTool) Name() string        { return "write" }
func (t WriteTool) Description() string { return "Create or overwrite a file, or append to it" }
func (t WriteTool) Parallel() bool      { return false }
func (t WriteTool) Definition() map[string]interface{} {
	return map[string]interface{}{
		"name":        "write",
		"description": "Create or overwrite a file, or append to it. Use mode=append to add to the end without touching existing content.",
		"parameters": map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"path": map[string]interface{}{
					"type":        "string",
					"description": "Path to the file to write",
				},
				"content": map[string]interface{}{
					"type":        "string",
					"description": "Content to write or append",
				},
				"mode": map[string]interface{}{
					"type":        "string",
					"enum":        []string{"overwrite", "append"},
					"description": "overwrite (default) replaces the entire file; append adds content to the end",
				},
			},
			"required": []string{"path", "content"},
		},
	}
}

// undoHint appends a reminder of how to revert this edit, if a tool_call_id was captured.
func undoHint(result, tcID string) string {
	if tcID == "" {
		return result
	}
	return fmt.Sprintf("%s\n\n(you may undo: undo_file_change tool_call_id=%q)", result, tcID)
}

func (t WriteTool) Execute(args json.RawMessage) (string, error) {
	return t.ExecuteCtx(context.Background(), args)
}

func (t WriteTool) ExecuteCtx(ctx context.Context, args json.RawMessage) (string, error) {
	var params struct {
		Path    string `json:"path"`
		Content string `json:"content"`
		Mode    string `json:"mode"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return "", err
	}

	safe, err := confinedPath(ctx, params.Path)
	if err != nil {
		return "", err
	}

	prev, _ := os.ReadFile(safe)

	tcID := snapshot.ToolCallIDFromContext(ctx)
	store := snapshot.FromContext(ctx)
	if tcID != "" {
		_ = store.Backup(safe, tcID) //nolint:errcheck
	} else {
		_ = store.Backup(safe, "") //nolint:errcheck
	}

	if err := os.MkdirAll(filepath.Dir(safe), 0755); err != nil {
		return "", fmt.Errorf("failed to create directories for %s: %w", params.Path, err)
	}

	var newContent string
	if params.Mode == "append" {
		f, err := os.OpenFile(safe, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
		if err != nil {
			return "", fmt.Errorf("failed to open file %s for append: %w", params.Path, err)
		}
		if _, err = f.WriteString(params.Content); err != nil {
			f.Close()
			return "", fmt.Errorf("failed to append to file %s: %w", params.Path, err)
		}
		f.Close()
		newContent = string(prev) + params.Content
	} else {
		if err := os.WriteFile(safe, []byte(params.Content), 0644); err != nil {
			return "", fmt.Errorf("failed to write file %s: %w", params.Path, err)
		}
		newContent = params.Content
	}

	if tcID != "" {
		store.RegisterWrite(safe, tcID)
	}

	var formatters map[string]config.FormatterConfig
	if t.Config != nil {
		formatters = t.Config.Formatters
	}
	FormatAfterWrite(ctx, safe, formatters)

	return undoHint(FormatDiff(params.Path, string(prev), newContent), tcID), nil
}

// ReplaceLinesTool replaces a line range with new content — positional, no string search.
type ReplaceLinesToolImpl struct {
	Config *config.Config
}

func (t ReplaceLinesToolImpl) Name() string { return "replace_lines" }
func (t ReplaceLinesToolImpl) Description() string {
	return "Replace a range of lines in a file with new content"
}
func (t ReplaceLinesToolImpl) Parallel() bool { return false }
func (t ReplaceLinesToolImpl) Definition() map[string]interface{} {
	return map[string]interface{}{
		"name":        "replace_lines",
		"description": "Replace lines start_line through end_line (inclusive, 1-based) with content. Use read with start_line/end_line to locate the target range first.",
		"parameters": map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"path": map[string]interface{}{
					"type":        "string",
					"description": "Path to the file to patch",
				},
				"start_line": map[string]interface{}{
					"type":        "integer",
					"description": "1-based first line to replace",
				},
				"end_line": map[string]interface{}{
					"type":        "integer",
					"description": "1-based last line to replace (inclusive)",
				},
				"content": map[string]interface{}{
					"type":        "string",
					"description": "Replacement content (replaces the entire line range)",
				},
			},
			"required": []string{"path", "start_line", "end_line", "content"},
		},
	}
}

func (t ReplaceLinesToolImpl) Execute(args json.RawMessage) (string, error) {
	return t.ExecuteCtx(context.Background(), args)
}

func (t ReplaceLinesToolImpl) ExecuteCtx(ctx context.Context, args json.RawMessage) (string, error) {
	var params struct {
		Path      string `json:"path"`
		StartLine int    `json:"start_line"`
		EndLine   int    `json:"end_line"`
		Content   string `json:"content"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return "", err
	}
	if params.StartLine < 1 {
		return "", fmt.Errorf("start_line must be >= 1")
	}
	if params.EndLine < params.StartLine {
		return "", fmt.Errorf("end_line must be >= start_line")
	}

	safe, err := confinedPath(ctx, params.Path)
	if err != nil {
		return "", err
	}

	prev, err := os.ReadFile(safe)
	if err != nil {
		return "", fmt.Errorf("failed to read file %s: %w", params.Path, err)
	}

	lines := strings.Split(string(prev), "\n")
	total := len(lines)

	if params.StartLine > total {
		return "", fmt.Errorf("start_line=%d exceeds file length (%d lines)", params.StartLine, total)
	}
	end := params.EndLine
	if end > total {
		end = total
	}

	// Replace lines [start_line-1 .. end-1] with the new content lines.
	replacement := strings.Split(params.Content, "\n")
	updated := make([]string, 0, len(lines)-(end-params.StartLine+1)+len(replacement))
	updated = append(updated, lines[:params.StartLine-1]...)
	updated = append(updated, replacement...)
	updated = append(updated, lines[end:]...)

	newContent := strings.Join(updated, "\n")

	tcID := snapshot.ToolCallIDFromContext(ctx)
	store := snapshot.FromContext(ctx)
	if tcID != "" {
		_ = store.Backup(safe, tcID) //nolint:errcheck
	} else {
		_ = store.Backup(safe, "") //nolint:errcheck
	}

	if err := os.WriteFile(safe, []byte(newContent), 0644); err != nil {
		return "", fmt.Errorf("failed to write file %s: %w", params.Path, err)
	}

	if tcID != "" {
		store.RegisterWrite(safe, tcID)
	}

	var formatters map[string]config.FormatterConfig
	if t.Config != nil {
		formatters = t.Config.Formatters
	}
	FormatAfterWrite(ctx, safe, formatters)

	return undoHint(FormatDiff(params.Path, string(prev), newContent), tcID), nil
}

type DeleteTool struct{}

func (t DeleteTool) Name() string        { return "delete" }
func (t DeleteTool) Description() string { return "Delete a file or directory" }
func (t DeleteTool) Parallel() bool      { return false }
func (t DeleteTool) Definition() map[string]interface{} {
	return map[string]interface{}{
		"name":        "delete",
		"description": "Delete a file or directory",
		"parameters": map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"path": map[string]interface{}{
					"type":        "string",
					"description": "Path to the file or directory to delete",
				},
			},
			"required": []string{"path"},
		},
	}
}

func (t DeleteTool) Execute(args json.RawMessage) (string, error) {
	return t.ExecuteCtx(context.Background(), args)
}

func (t DeleteTool) ExecuteCtx(ctx context.Context, args json.RawMessage) (string, error) {
	var params struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return "", err
	}

	safe, err := confinedPath(ctx, params.Path)
	if err != nil {
		return "", err
	}

	tcID := snapshot.ToolCallIDFromContext(ctx)
	store := snapshot.FromContext(ctx)
	if tcID != "" {
		_ = store.Backup(safe, tcID) //nolint:errcheck
	} else {
		_ = store.Backup(safe, "") //nolint:errcheck
	}

	if err := os.RemoveAll(safe); err != nil {
		return "", fmt.Errorf("failed to delete %s: %w", params.Path, err)
	}

	if tcID != "" {
		store.RegisterWrite(safe, tcID)
	}

	return undoHint(fmt.Sprintf("deleted %s", params.Path), tcID), nil
}

type EditTool struct {
	Config *config.Config
}

func (t EditTool) Name() string        { return "edit" }
func (t EditTool) Description() string { return "Edit a file by replacing a block of text" }
func (t EditTool) Parallel() bool      { return false }
func (t EditTool) Definition() map[string]interface{} {
	return map[string]interface{}{
		"name":        "edit",
		"description": "Edit a file by replacing a search block with a replace block. The search block must appear exactly once, or replace_all must be true.",
		"parameters": map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"path":    map[string]interface{}{"type": "string"},
				"search":  map[string]interface{}{"type": "string"},
				"replace": map[string]interface{}{"type": "string"},
				"replace_all": map[string]interface{}{
					"type":        "boolean",
					"description": "Replace all occurrences of the search block (default: false).",
				},
			},
			"required": []string{"path", "search", "replace"},
		},
	}
}

func (t EditTool) Execute(args json.RawMessage) (string, error) {
	return t.ExecuteCtx(context.Background(), args)
}

func (t EditTool) ExecuteCtx(ctx context.Context, args json.RawMessage) (string, error) {
	var params struct {
		Path       string `json:"path"`
		Search     string `json:"search"`
		Replace    string `json:"replace"`
		ReplaceAll bool   `json:"replace_all"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return "", err
	}

	safe, err := confinedPath(ctx, params.Path)
	if err != nil {
		return "", err
	}

	content, err := os.ReadFile(safe)
	if err != nil {
		return "", err
	}

	fileContent := string(content)
	count := strings.Count(fileContent, params.Search)
	if count == 0 {
		return "", fmt.Errorf("search block not found in file")
	}
	if count > 1 && !params.ReplaceAll {
		return "", fmt.Errorf("search block appears %d times; must be unique or set replace_all=true", count)
	}

	tcID := snapshot.ToolCallIDFromContext(ctx)
	store := snapshot.FromContext(ctx)
	if tcID != "" {
		_ = store.Backup(safe, tcID) //nolint:errcheck
	} else {
		_ = store.Backup(safe, "") //nolint:errcheck
	}

	var newContent string
	if params.ReplaceAll {
		newContent = strings.ReplaceAll(fileContent, params.Search, params.Replace)
	} else {
		newContent = strings.Replace(fileContent, params.Search, params.Replace, 1)
	}
	if err = os.WriteFile(safe, []byte(newContent), 0644); err != nil {
		return "", err
	}

	if tcID != "" {
		store.RegisterWrite(safe, tcID)
	}

	var formatters map[string]config.FormatterConfig
	if t.Config != nil {
		formatters = t.Config.Formatters
	}
	FormatAfterWrite(ctx, safe, formatters)

	return undoHint(FormatDiff(params.Path, fileContent, newContent), tcID), nil
}

type MultiEditTool struct {
	Config *config.Config
}

func (t MultiEditTool) Name() string { return "multiedit" }
func (t MultiEditTool) Description() string {
	return "Perform multiple edits to a single file atomically"
}
func (t MultiEditTool) Parallel() bool { return false }
func (t MultiEditTool) Definition() map[string]interface{} {
	return map[string]interface{}{
		"name":        "multiedit",
		"description": "Perform multiple search/replace edits to a single file. Shape: top-level `file_path`, and each edit is {oldString, newString, replaceAll?}. All edits are applied in sequence on the result of the previous edit, and all are validated before writing — if any edit fails, none are applied. For edits spanning several files use multi_file_edit (different shape).",
		"parameters": map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"file_path": map[string]interface{}{"type": "string"},
				"edits": map[string]interface{}{
					"type": "array",
					"items": map[string]interface{}{
						"type": "object",
						"properties": map[string]interface{}{
							"oldString":  map[string]interface{}{"type": "string"},
							"newString":  map[string]interface{}{"type": "string"},
							"replaceAll": map[string]interface{}{"type": "boolean"},
						},
						"required": []string{"oldString", "newString"},
					},
				},
			},
			"required": []string{"file_path", "edits"},
		},
	}
}

func (t MultiEditTool) Execute(args json.RawMessage) (string, error) {
	return t.ExecuteCtx(context.Background(), args)
}

func (t MultiEditTool) ExecuteCtx(ctx context.Context, args json.RawMessage) (string, error) {
	var params struct {
		FilePath string `json:"file_path"`
		Edits    []struct {
			OldString  string `json:"oldString"`
			NewString  string `json:"newString"`
			ReplaceAll bool   `json:"replaceAll"`
		} `json:"edits"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return "", err
	}

	if params.FilePath == "" {
		return "", fmt.Errorf("file_path is required")
	}
	if len(params.Edits) == 0 {
		return "", fmt.Errorf("no edits provided")
	}

	safe, err := confinedPath(ctx, params.FilePath)
	if err != nil {
		return "", err
	}

	content, err := os.ReadFile(safe)
	origContent := ""
	fileExists := err == nil
	if err != nil {
		if !os.IsNotExist(err) {
			return "", fmt.Errorf("cannot read %s: %w", params.FilePath, err)
		}
	} else {
		origContent = string(content)
	}

	newContent := origContent
	for i, e := range params.Edits {
		if e.OldString == e.NewString {
			return "", fmt.Errorf("edit %d is a no-op: oldString and newString are identical", i+1)
		}
		if !fileExists && i == 0 && e.OldString == "" {
			newContent = e.NewString
			fileExists = true
			continue
		}

		count := strings.Count(newContent, e.OldString)
		if count == 0 {
			return "", fmt.Errorf("oldString not found in content")
		}
		if count > 1 && !e.ReplaceAll {
			return "", fmt.Errorf("Found multiple matches for oldString. Provide more surrounding lines in oldString to identify the correct match, or use replaceAll.")
		}
		if e.ReplaceAll {
			newContent = strings.ReplaceAll(newContent, e.OldString, e.NewString)
		} else {
			newContent = strings.Replace(newContent, e.OldString, e.NewString, 1)
		}
	}

	tcID := snapshot.ToolCallIDFromContext(ctx)
	store := snapshot.FromContext(ctx)
	if tcID != "" {
		_ = store.Backup(safe, tcID) //nolint:errcheck
	} else {
		_ = store.Backup(safe, "") //nolint:errcheck
	}

	if err := os.MkdirAll(filepath.Dir(safe), 0755); err != nil {
		return "", fmt.Errorf("failed to create directories for %s: %w", params.FilePath, err)
	}
	if err := os.WriteFile(safe, []byte(newContent), 0644); err != nil {
		_ = store.Restore(safe)
		return "", fmt.Errorf("failed to write %s: %w", params.FilePath, err)
	}

	if tcID != "" {
		store.RegisterWrite(safe, tcID)
	}

	var formatters map[string]config.FormatterConfig
	if t.Config != nil {
		formatters = t.Config.Formatters
	}
	FormatAfterWrite(ctx, safe, formatters)

	return undoHint(FormatDiff(params.FilePath, origContent, newContent), tcID), nil
}

type MultiFileEditTool struct {
	Config *config.Config
}

func (t MultiFileEditTool) Name() string { return "multi_file_edit" }
func (t MultiFileEditTool) Description() string {
	return "Perform multiple edits across files atomically"
}
func (t MultiFileEditTool) Parallel() bool { return false }
func (t MultiFileEditTool) Definition() map[string]interface{} {
	return map[string]interface{}{
		"name":        "multi_file_edit",
		"description": "Perform multiple search/replace edits across files. Shape: NO top-level path — every edit carries its own {path, search, replace, replace_all?} (not oldString/newString). All edits are validated first, then applied atomically — if any edit fails, none are applied. For several edits to one file, multiedit (top-level file_path + oldString/newString) also works.",
		"parameters": map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"edits": map[string]interface{}{
					"type": "array",
					"items": map[string]interface{}{
						"type": "object",
						"properties": map[string]interface{}{
							"path":        map[string]interface{}{"type": "string"},
							"search":      map[string]interface{}{"type": "string"},
							"replace":     map[string]interface{}{"type": "string"},
							"replace_all": map[string]interface{}{"type": "boolean"},
						},
						"required": []string{"path", "search", "replace"},
					},
				},
			},
			"required": []string{"edits"},
		},
	}
}

func (t MultiFileEditTool) Execute(args json.RawMessage) (string, error) {
	return t.ExecuteCtx(context.Background(), args)
}

func (t MultiFileEditTool) ExecuteCtx(ctx context.Context, args json.RawMessage) (string, error) {
	var params struct {
		Edits []struct {
			Path       string `json:"path"`
			Search     string `json:"search"`
			Replace    string `json:"replace"`
			ReplaceAll bool   `json:"replace_all"`
			// Decoded only to name the multiedit shape in the schema error;
			// never accepted as an alias for search/replace.
			OldString *string `json:"oldString"`
			NewString *string `json:"newString"`
		} `json:"edits"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return "", err
	}

	if len(params.Edits) == 0 {
		return "", fmt.Errorf("no edits provided")
	}

	type fileEdit struct {
		safe        string
		origContent string
		newContent  string
	}

	byFile := make(map[string]*fileEdit)
	var fileOrder []string

	for i, e := range params.Edits {
		// Fail fast on a wrong-schema call (e.g. the multiedit shape with a
		// top-level path and oldString/newString edits): an empty per-edit
		// path otherwise resolves to the workdir and surfaces as a confusing
		// "cannot read : ... is a directory".
		if e.Path == "" || e.Search == "" {
			if e.OldString != nil || e.NewString != nil {
				return "", fmt.Errorf("edit %d: missing required field(s); each edit needs path, search, replace — got oldString/newString, which is the multiedit shape (top-level file_path). Retry multi_file_edit with path/search/replace on every edit, or call multiedit instead", i+1)
			}
			return "", fmt.Errorf("edit %d: missing required field(s); each edit needs path, search, replace", i+1)
		}
		safe, err := confinedPath(ctx, e.Path)
		if err != nil {
			return "", err
		}

		fe, exists := byFile[safe]
		if !exists {
			content, err := os.ReadFile(safe)
			if err != nil {
				return "", fmt.Errorf("cannot read %s: %w", e.Path, err)
			}
			fe = &fileEdit{safe: safe, origContent: string(content), newContent: string(content)}
			byFile[safe] = fe
			fileOrder = append(fileOrder, safe)
		}

		if e.Search == e.Replace {
			return "", fmt.Errorf("edit %d is a no-op: search and replace are identical", i+1)
		}

		count := strings.Count(fe.newContent, e.Search)
		if count == 0 {
			return "", fmt.Errorf("search block not found in %s", e.Path)
		}
		if count > 1 && !e.ReplaceAll {
			return "", fmt.Errorf("search block appears %d times in %s; must be unique or set replace_all=true", count, e.Path)
		}
		if e.ReplaceAll {
			fe.newContent = strings.ReplaceAll(fe.newContent, e.Search, e.Replace)
		} else {
			fe.newContent = strings.Replace(fe.newContent, e.Search, e.Replace, 1)
		}
	}

	tcID := snapshot.ToolCallIDFromContext(ctx)
	store := snapshot.FromContext(ctx)

	var backedUp []string
	for _, safe := range fileOrder {
		if tcID != "" {
			_ = store.Backup(safe, tcID) //nolint:errcheck
		} else {
			_ = store.Backup(safe, "") //nolint:errcheck
		}
		backedUp = append(backedUp, safe)
	}

	var formatters map[string]config.FormatterConfig
	if t.Config != nil {
		formatters = t.Config.Formatters
	}

	for _, safe := range fileOrder {
		fe := byFile[safe]
		if fe.newContent == fe.origContent {
			continue
		}
		if err := os.WriteFile(safe, []byte(fe.newContent), 0644); err != nil {
			for _, bu := range backedUp {
				_ = store.Restore(bu)
			}
			return "", fmt.Errorf("failed to write %s: %w", fe.safe, err)
		}
		if tcID != "" {
			store.RegisterWrite(safe, tcID)
		}
		FormatAfterWrite(ctx, safe, formatters)
	}

	return undoHint(fmt.Sprintf("%d edits across %d file(s)", len(params.Edits), len(fileOrder)), tcID), nil
}

func ExtraAllowedRoots() []string {
	return getExtraAllowedRoots()
}

// PersistentExtraAllowedRoots returns only the persistent extra roots
// (extra_allowed_paths and the runtime allowlist), sorted. Temporary
// path-confinement leases are excluded on purpose. The permission layer
// (PermissionManager.AllowedRoots and AllowedRootsClassified) reads this, so a
// lease held by one in-flight call, in any session, must never make Decide in
// another call treat its folder as in scope. Leases stay visible to tool
// confinement (confinedPath, search) through getExtraAllowedRoots.
func PersistentExtraAllowedRoots() []string {
	extraAllowedRootsMu.RLock()
	defer extraAllowedRootsMu.RUnlock()
	out := make([]string, 0, len(persistentAllowedRoots))
	for root := range persistentAllowedRoots {
		out = append(out, root)
	}
	sort.Strings(out)
	return out
}

// TemporaryExtraAllowedRoots returns only the in-flight temporary leases,
// sorted. Used by AllowedRootsClassified beside a manager's per-project roots.
func TemporaryExtraAllowedRoots() []string {
	extraAllowedRootsMu.RLock()
	defer extraAllowedRootsMu.RUnlock()
	out := make([]string, 0, len(tempAllowedRootRefs))
	for root := range tempAllowedRootRefs {
		out = append(out, root)
	}
	sort.Strings(out)
	return out
}

// NormalizeRootPath exposes the permission/confinement root normalization
// (tilde expansion, absolute path, symlink resolution) so surfaces that compare
// configured roots — such as GET /api/config/ocode/paths marking which Office
// add-in presets are already granted — use the SAME form the runtime allowlist
// stores. A missing leaf resolves through its existing parent, which is why a
// not-yet-created "wef" directory is still a valid grant.
func NormalizeRootPath(p string) (string, bool) {
	return normalizeRootPath(p)
}

// CacheRoots returns the managed cache directories that confinedPath treats as
// allowed beyond the workdir and extra roots: the tool-results cache and the
// cloned-repo cache. Exposed so the permission scope model (AllowedRoots) and
// tool confinement (confinedPath) agree on a single root set — bash reads of
// truncated tool outputs must be auto-allowable just like the read tool's are.
// Paths are symlink-normalized; unresolvable roots are skipped.
func CacheRoots() []string {
	var out []string
	if root, ok := ToolResultCacheRoot(); ok {
		out = append(out, root)
	}
	if root, ok := RepoCacheRoot(); ok {
		out = append(out, root)
	}
	return out
}

// ToolResultCacheRoot returns the symlink-normalized truncated tool-results
// cache dir. Sandboxed bash must be able to WRITE here: a nested ocode (or a
// go test of the truncation path) run from a sandboxed shell caches oversized
// outputs into this dir, and a read-only classification silently disables
// truncation for it.
func ToolResultCacheRoot() (string, bool) {
	return normalizeLazyDir(toolResultCacheDir())
}

// normalizeLazyDir is normalizeRootPath for dirs that are created lazily on
// first use (the managed caches). normalizeRootPath gives up when neither the
// path nor its parent exists yet, which would leave a fresh state dir out of
// the sandbox root set until the first write — and under sandbox that first
// write is exactly what gets denied. Walk up to the nearest existing ancestor,
// resolve its symlinks, and re-append the missing tail.
func normalizeLazyDir(p string) (string, bool) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", false
	}
	abs = filepath.Clean(abs)
	var tail []string
	cur := abs
	for {
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			parts := append([]string{resolved}, tail...)
			return filepath.Clean(filepath.Join(parts...)), true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", false
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
	}
}

// RepoCacheRoot returns the symlink-normalized cloned-repo cache dir, or
// false when it cannot be resolved.
func RepoCacheRoot() (string, bool) {
	repoCache, err := repoCacheDir()
	if err != nil {
		return "", false
	}
	return normalizeLazyDir(repoCache)
}
