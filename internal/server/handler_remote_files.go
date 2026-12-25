package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os/exec"
	stdpath "path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/u007/ocode/internal/debuglog"
	"github.com/u007/ocode/internal/remote"
)

// remoteRipgrepPathSuffix extends the remote PATH for the search script. A
// non-interactive ssh session gets a short PATH, and ripgrep usually lives in
// one of these directories (Homebrew, /usr/local, cargo, ~/.local). It is a
// package var, like gitBinary, so a test can drop it to prove the rg-missing path.
var remoteRipgrepPathSuffix = ":/opt/homebrew/bin:/usr/local/bin:$HOME/.cargo/bin:$HOME/.local/bin"

// ripgrepMissingCode is the SSE error-frame code for a host without rg.
const ripgrepMissingCode = "ripgrep-missing"

const (
	// remoteSearchHaltGrace is how long a halted search gets to end on its own
	// (the remote script kills rg as soon as stdin closes) before the local ssh
	// process is killed, so a dead connection cannot block the read forever.
	remoteSearchHaltGrace = 3 * time.Second
	// remoteSearchMaxLine bounds one rg output line. Matched lines come from
	// files capped at maxSearchFileSize, so this sits above that plus the prefix.
	remoteSearchMaxLine = 4 << 20
	// remoteSearchStderrLimit bounds the stderr kept from a remote search.
	remoteSearchStderrLimit = 16 << 10
)

// remoteRipgrepMissingError reports that the remote host has no rg on its PATH.
// It is the one search failure the Files panel shows (with install steps).
type remoteRipgrepMissingError struct {
	host string
}

func (e *remoteRipgrepMissingError) Error() string {
	return fmt.Sprintf("content search requires ripgrep (rg) on %s; install ripgrep there and search again", e.host)
}

// searchFailureFrame is the SSE error frame for a failed search. Only failures
// the user can act on carry a code; the rest reach the Logs tab alone.
func searchFailureFrame(err error) searchStreamError {
	var missing *remoteRipgrepMissingError
	if errors.As(err, &missing) {
		return searchStreamError{Error: err.Error(), Code: ripgrepMissingCode}
	}
	return searchStreamError{Error: err.Error()}
}

// remoteSearchFiles is the paginated content search over the transport. It runs
// the same stream as the SSE endpoint and collects it, capped at maxSearchResults.
func remoteSearchFiles(ctx context.Context, rw remoteWork, p fileSearchParams) ([]FileSearchResult, bool, error) {
	results := []FileSearchResult{}
	_, capped, err := remoteSearchStream(ctx, rw, p, maxSearchResults, func(res FileSearchResult) error {
		results = append(results, res)
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return results, capped, nil
}

// remoteSearchStream runs one content search on the remote host with ripgrep and
// calls emit for each match as its line arrives, until maxTotal matches have been
// emitted, the request context ends, or emit fails. It returns the matches
// emitted, whether the cap stopped the search, and the error, if any.
//
// There is no time bound: the search ends on completion, the cap, or context
// cancellation. Stopping it closes the ssh stdin, which the remote script turns
// into a kill of rg on the host (killing the local ssh alone would leave rg
// running there). A failed search is also written to the Logs tab; a search
// that already emitted matches and then hit a non-fatal error keeps them.
func remoteSearchStream(ctx context.Context, rw remoteWork, p fileSearchParams, maxTotal int, emit func(FileSearchResult) error) (int, bool, error) {
	emitFailed := false
	total, capped, err := runRemoteSearch(ctx, rw, p, maxTotal, func(res FileSearchResult) error {
		if err := emit(res); err != nil {
			emitFailed = true
			return err
		}
		return nil
	})
	// A client that went away (context done, or the frame write failed) is not
	// a search failure, so it is not logged.
	if err != nil && !emitFailed && ctx.Err() == nil {
		logRemoteSearchFailure(rw, err)
	}
	return total, capped, err
}

// runRemoteSearch is remoteSearchStream without the Logs-tab bookkeeping.
func runRemoteSearch(ctx context.Context, rw remoteWork, p fileSearchParams, maxTotal int, emit func(FileSearchResult) error) (int, bool, error) {
	if len(p.keywords) == 0 {
		return 0, false, nil
	}
	script, base, err := remoteSearchCommand(rw, p)
	if err != nil {
		return 0, false, err
	}
	// rg matches the first keyword only. The rest are checked here against the
	// line text, with the same matcher the local walk uses. In regex mode the
	// whole query went to rg and there are no extra keywords.
	matchExtra, err := newSearchLineMatcher("", extraKw(p.keywords), false, p.caseSensitive, p.wholeWord)
	if err != nil {
		return 0, false, err
	}

	// The wait for an exec slot is bounded; the search that follows is not.
	slotCtx, cancelSlot := context.WithTimeout(ctx, remoteExecTimeout)
	release, err := acquireRemoteExecSlot(slotCtx, rw.Target, remoteExecTimeout, remoteExecLongRunning)
	cancelSlot()
	if err != nil {
		return 0, false, err
	}
	defer release()

	cmd, err := remote.ExecCommand(rw.Target, script)
	if err != nil {
		return 0, false, &remoteTransportError{msg: err.Error()}
	}
	// Holding stdin open for the command's life is the cancel channel: closing
	// it is what tells the remote script to kill rg.
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return 0, false, &remoteTransportError{msg: err.Error()}
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return 0, false, &remoteTransportError{msg: err.Error()}
	}
	stderr := &cappedBuffer{limit: remoteSearchStderrLimit}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return 0, false, &remoteTransportError{msg: err.Error()}
	}

	var (
		haltMu    sync.Mutex
		halted    bool
		killTimer *time.Timer
	)
	// halt stops the search: close stdin so the remote script kills rg, and
	// after a grace period kill the local ssh in case the remote never reacts.
	halt := func() {
		haltMu.Lock()
		defer haltMu.Unlock()
		if halted {
			return
		}
		halted = true
		_ = stdin.Close()
		killTimer = time.AfterFunc(remoteSearchHaltGrace, func() { _ = cmd.Process.Kill() })
	}
	stopOnCancel := context.AfterFunc(ctx, halt)
	finish := func() {
		stopOnCancel()
		haltMu.Lock()
		defer haltMu.Unlock()
		halted = true
		if killTimer != nil {
			killTimer.Stop()
		}
	}

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64<<10), remoteSearchMaxLine)
	total := 0
	capped := false
	var abortErr error
	for scanner.Scan() {
		// Once stopped, keep reading to EOF without emitting: Wait must not run
		// before the pipe is drained.
		if capped || abortErr != nil {
			continue
		}
		if err := ctx.Err(); err != nil {
			abortErr = err
			halt()
			continue
		}
		res, ok := parseRemoteSearchLine(scanner.Text(), base)
		if !ok || !matchExtra(res.Text) {
			continue
		}
		if err := emit(res); err != nil {
			abortErr = err
			halt()
			continue
		}
		total++
		if total >= maxTotal {
			capped = true
			halt()
		}
	}
	if err := scanner.Err(); err != nil {
		// An over-long line ends the scanner early. Keep what was matched and log.
		logRemoteSearchFailure(rw, fmt.Errorf("reading search output: %w", err))
	}
	_, _ = io.Copy(io.Discard, stdout)
	waitErr := cmd.Wait()
	finish()

	if abortErr != nil {
		return total, capped, abortErr
	}
	if capped {
		// The exit status is ours to ignore: we killed the search at the cap.
		return total, true, nil
	}
	if err := ctx.Err(); err != nil {
		return total, false, err
	}
	if waitErr == nil {
		return total, false, nil
	}
	var exitErr *exec.ExitError
	if !errors.As(waitErr, &exitErr) {
		return total, false, &remoteTransportError{msg: waitErr.Error()}
	}
	detail := strings.TrimSpace(stderr.buf.String())
	switch exitErr.ExitCode() {
	case 1:
		// rg exits 1 when nothing matched: an empty result, not a failure.
		return total, false, nil
	case 2:
		// rg exits 2 on a bad pattern, or when some file was unreadable while
		// the rest still searched. Matches already found are kept.
		if detail == "" {
			detail = "ripgrep failed (exit 2)"
		}
		if total > 0 {
			logRemoteSearchFailure(rw, errors.New(detail))
			return total, false, nil
		}
		return total, false, errors.New(detail)
	case 3:
		return total, false, fmt.Errorf("search root %s is missing or not a directory on %s", rw.Path, rw.Target.String())
	case 4:
		return total, false, &remoteRipgrepMissingError{host: rw.Target.String()}
	default:
		if detail == "" {
			detail = waitErr.Error()
		}
		return total, false, &remoteTransportError{msg: "remote search failed: " + detail}
	}
}

// logRemoteSearchFailure writes one search failure to the Logs tab, with the
// host, the searched root and the error. Untagged, so every session's tab shows it.
func logRemoteSearchFailure(rw remoteWork, err error) {
	debuglog.Log.Append(debuglog.Entry{
		Kind:    debuglog.KindError,
		Message: fmt.Sprintf("content search failed: host=%s root=%s: %v", rw.Target.String(), rw.Path, err),
	})
}

// remoteSearchCommand builds the single remote shell script for a content search
// and returns the path prefix its output lines carry (the searched directory's
// basename).
//
// The script is `cd <parent> || exit 3; [ -d <base> ] || exit 3; ...`. The root
// itself is checked, so a stale project path is an error rather than an empty
// result. rg then searches the directory by NAME (output lines are "<base>/rel"),
// so the root is never pruned by a hidden-dir pattern. A host without rg exits 4
// before anything starts.
//
// Matching: rg gets only the first keyword, literal unless the regex toggle is
// on (-F), case-insensitive unless caseSensitive (-i or -s), and -w for whole
// words. Extra keywords are filtered in Go (runRemoteSearch).
//
// Filtering mirrors the local walk. Extensions select through a type
// (--type-add ocsearch:*.ext, -t ocsearch), not -g includes: a -g include glob
// overrides .gitignore, so a gitignored file would come back. Exclusion globs
// (default dir skips, the hidden-file skip !.*, ignore patterns) are -g and
// come after, since later globs win. Ignore globs containing "/" are anchored to
// the base directory, since rg anchors -g globs to the working directory, which
// is the parent. Without includeIgnored, rg respects .gitignore and skips hidden
// paths; with it, rg runs --no-ignore --hidden, matching the local walk.
// --no-config keeps a host RIPGREP_CONFIG_PATH from changing the output format.
//
// Lifetime: rg output is line-buffered. The script ends when rg does. Stdin is
// watched: when it reaches EOF (the Go side closed it to cancel or cap), a
// background cat exits, the monitor sees that within a second and kills rg.
func remoteSearchCommand(rw remoteWork, p fileSearchParams) (command, base string, err error) {
	root := strings.TrimRight(rw.Path, "/")
	if root == "" {
		root = "/"
	}
	dir, base := stdpath.Dir(root), stdpath.Base(root)
	if base == "." || base == "/" {
		// A relative "." (or filesystem root) cannot be named without
		// re-introducing the root-prune bug. Registered remote projects are
		// absolute or "~/"-rooted, so refuse instead of returning nothing.
		return "", "", fmt.Errorf("remote search root must name a directory, got %q", rw.Path)
	}
	var b strings.Builder
	b.WriteString("cd " + remote.ShellQuotePath(dir) + " || exit 3; [ -d " + remote.ShellQuote(base) + " ] || exit 3; ")
	b.WriteString(`PATH="$PATH` + remoteRipgrepPathSuffix + `"; export PATH; `)
	b.WriteString("command -v rg >/dev/null 2>&1 || exit 4; ")
	b.WriteString("exec 3<&0; rg --no-config -n --no-heading --with-filename --color never --line-buffered --max-filesize 1M")
	if p.caseSensitive {
		b.WriteString(" -s")
	} else {
		b.WriteString(" -i")
	}
	if p.wholeWord {
		b.WriteString(" -w")
	}
	if !p.regex {
		b.WriteString(" -F")
	}
	// Extensions are a type filter, not -g includes (see the doc comment above).
	if len(p.exts) > 0 {
		for _, e := range p.exts {
			b.WriteString(" --type-add " + remote.ShellQuote("ocsearch:*."+e))
		}
		b.WriteString(" -t ocsearch")
	}
	if p.includeIgnored {
		b.WriteString(" --no-ignore --hidden")
	} else {
		for _, d := range []string{"node_modules", "vendor", "target", ".history"} {
			b.WriteString(" -g " + remote.ShellQuote("!"+d))
		}
		b.WriteString(" -g " + remote.ShellQuote("!.*"))
	}
	for _, ig := range p.ignorePatterns {
		pat := strings.TrimLeft(ig, "/")
		if strings.Contains(pat, "/") {
			pat = base + "/" + pat
		}
		b.WriteString(" -g " + remote.ShellQuote("!"+pat))
	}
	b.WriteString(" -e " + remote.ShellQuote(p.keywords[0]) + " -- " + remote.ShellQuote(base) + " </dev/null & r=$!; ")
	// Monitor: cat holds the ssh stdin. When stdin hits EOF, cat exits and rg is
	// killed. Nothing here writes to stdout, so the session can close.
	b.WriteString("cat <&3 >/dev/null 2>&1 & c=$!; ")
	b.WriteString("( while kill -0 $c 2>/dev/null; do sleep 1; done; kill $r 2>/dev/null ) >/dev/null 2>&1 & ")
	b.WriteString("wait $r; s=$?; kill $c 2>/dev/null; exit $s")
	return b.String(), base, nil
}

// parseRemoteSearchLine decodes one `rg -n --with-filename` record,
// "<base>/<rel>:<line>:<text>", stripping the base prefix to a project-relative path.
func parseRemoteSearchLine(line, base string) (FileSearchResult, bool) {
	if line == "" {
		return FileSearchResult{}, false
	}
	rel, rest, ok := strings.Cut(line, ":")
	if !ok {
		return FileSearchResult{}, false
	}
	lnStr, text, ok2 := strings.Cut(rest, ":")
	if !ok2 {
		return FileSearchResult{}, false
	}
	ln, lerr := strconv.Atoi(lnStr)
	if lerr != nil || ln < 1 {
		return FileSearchResult{}, false
	}
	const maxRunes = 2000
	if len([]rune(text)) > maxRunes {
		text = string([]rune(text)[:maxRunes])
	}
	return FileSearchResult{Path: strings.TrimPrefix(rel, base+"/"), Line: ln, Text: text}, true
}

// cappedBuffer keeps the first limit bytes written to it and discards the rest.
type cappedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if room := c.limit - c.buf.Len(); room > 0 {
		if len(p) > room {
			p = p[:room]
		}
		c.buf.Write(p)
	}
	return len(p), nil
}

// extraKw returns keywords[1:], the AND keywords that rg does not match and
// runRemoteSearch filters in Go.
func extraKw(kws []string) []string {
	if len(kws) <= 1 {
		return nil
	}
	return kws[1:]
}

// remoteFileTree is buildFileTree's response over the transport. The walk
// runs remotely in one exec: a POSIX shell script emits one line per entry
// in "T<tab>relpath" form (T: d=file, f=file; sorted dirs-first), bounded by
// maxTreeNodes and depth — then the client annotates git badges in a second
// exec. Output order matches the local pipeline's (dirs first, name-sorted).
func (h *Handler) remoteFileTree(w http.ResponseWriter, r *http.Request) {
	host := hostParam(r)
	root := r.URL.Query().Get("path")
	// Expanding a folder requests a subdirectory of the project, not the
	// registered project path itself, so admit it through its containing
	// project root and walk the subdirectory.
	if containsDotDot(root) {
		writeError(w, http.StatusBadRequest, "path outside project root")
		return
	}
	// The UI browses the whole saved host (user decision, 2026-12-25). A folder
	// inside a registered project anchors to that project; any other folder
	// anchors to itself. root= names the folder the UI is browsing: node paths
	// come back relative to it, at any depth, so a nested expand keeps its anchor.
	anchor, registered := h.remoteTreeRoot(host, root)
	browse := r.URL.Query().Get("root")
	if browse != "" {
		if containsDotDot(browse) || !remoteIsAbsPath(browse) {
			writeError(w, http.StatusBadRequest, "root must be an absolute path without '..'")
			return
		}
		if root != browse && !strings.HasPrefix(root, remoteRootPrefix(browse)+"/") {
			writeError(w, http.StatusBadRequest, "path is outside root")
			return
		}
		anchor = browse
	} else if !registered {
		anchor = root
	}
	rw, err := h.remoteFileWorkFor(host, anchor)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	if !registered && browse == "" {
		// The walk reports nothing for a missing folder, so a folder outside every
		// project is checked first: a missing one is 404, as on the local tree. A
		// symlinked folder is browsable, as it is locally.
		kind, kerr := remoteLstatKind(ctx, rw, root)
		if kerr != nil {
			writeError(w, http.StatusBadGateway, "remote stat failed: "+kerr.Error())
			return
		}
		if kind != "dir" && kind != "symlink" {
			writeError(w, http.StatusNotFound, "directory not found")
			return
		}
	}
	maxDepth := 4
	if raw := r.URL.Query().Get("depth"); raw != "" {
		if n, derr := atoiNonNegative(raw); derr == nil && n >= 0 {
			maxDepth = n
		}
	}
	showHidden := parseBoolParam(r.URL.Query().Get("show_hidden"))
	walk := remoteWork{Target: rw.Target, Path: root}
	children, truncated, isRepo := remoteWalkTree(ctx, walk, maxDepth, showHidden)
	// remoteWalkTree reports paths relative to the walked directory. Anchor
	// them to the project root, as the local handler does, so the frontend can
	// pass a child's Path straight back as projectRoot/Path on the next expand.
	// Badges were applied in the walk's own frame, so this runs after them.
	if rel := strings.Trim(strings.TrimPrefix(root, strings.TrimRight(anchor, "/")), "/"); rel != "" {
		for i := range children {
			children[i].Path = rel + "/" + children[i].Path
		}
	}
	writeJSON(w, http.StatusOK, FileTreeResponse{
		Children:  children,
		Truncated: truncated,
		IsGitRepo: isRepo,
	})
}

// remoteTreeRoot returns the registered remote project path (verbatim, as
// remoteWorkFor needs it) that contains p on host, the longest match when
// roots nest. p must equal the root or sit under root + "/", so a sibling
// sharing the root's prefix never matches.
func (h *Handler) remoteTreeRoot(host, p string) (string, bool) {
	if h.projects == nil || p == "" {
		return "", false
	}
	target, err := remote.ParseTarget(host)
	if err != nil {
		return "", false
	}
	best, bestLen := "", 0
	for _, proj := range h.projects.List() {
		if proj.Host != target.String() {
			continue
		}
		trimmed := strings.TrimRight(proj.Path, "/")
		if (p == trimmed || strings.HasPrefix(p, trimmed+"/")) && len(trimmed) > bestLen {
			best, bestLen = proj.Path, len(trimmed)
		}
	}
	return best, best != ""
}

// atoiNonNegative is a strict non-negative int parser.
func atoiNonNegative(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("not a non-negative integer")
	}
	return n, nil
}

// remoteWalkTree lists entries under rw.Path up to maxDepth (0 = unlimited)
// using a single remote exec, mirroring buildFileTree's filtering (hidden
// files, ignored dirs) and ordering (directories first, then name-sorted).
// The count cap mirrors maxTreeNodes. The remote script is pure POSIX;
// paths are quoted with remote.ShellQuotePath.
func remoteWalkTree(ctx context.Context, rw remoteWork, maxDepth int, showHidden bool) ([]FileNode, bool, bool) {
	q := remote.ShellQuotePath(rw.Path)
	skip := ""
	if !showHidden {
		skip = `-name ".*" -o -name node_modules -o -name vendor -o -name dist -o -name build -o -name target -o -name .next -o -name .venv -o -name venv -o -name __pycache__ -o -name coverage -o -name bower_components -o -name .cache`
	}
	// find with -maxdepth relative to the root; depth semantics: 1 lists the
	// root's immediate children (same as depth=1 local), 0/negative =
	// unlimited (local depth=0 contract).
	maxd := ""
	if maxDepth > 0 {
		maxd = fmt.Sprintf("-maxdepth %d", maxDepth)
	}
	prune := ""
	if skip != "" {
		prune = `-name ".*" -o -name node_modules -o -name vendor -o -name dist -o -name build -o -name target -o -name .next -o -name .venv -o -name venv -o -name __pycache__ -o -name coverage -o -name bower_components -o -name .cache`
	}
	script := `cd ` + q + ` 2>/dev/null || exit 3; ` +
		`if [ ! -d .git ] && ! git rev-parse --is-inside-work-tree >/dev/null 2>&1; then repo=0; else repo=1; fi; ` +
		`printf 'R%s\n' "$repo"; ` +
		// Prune-then-print idiom: matching subtrees are pruned, everything
		// else printed. With no prune list -false matches nothing, so
		// -prune prunes nothing and the -o -print arm prints everything.
		// -mindepth 1 is REQUIRED when the prune list contains -name ".*":
		// the root itself is named ".", matches the hidden-name pattern, and
		// -prune then prunes the ENTIRE tree — find printed nothing at all
		// (empty Files tab on remote projects). -mindepth 1 skips the root so
		// the prune clause only ever matches real child entries. Paths are
		// also stripped of the leading "./" so FileNode.Path is repo-relative
		// (matches git status --short keys for the badge map and the frontend's
		// projectRoot-joined open paths).
		`find . -mindepth 1 ` + maxd + ` \( ` + pruneOrTrue(prune) + ` \) -prune -o -print | LC_ALL=C sort | sed 's|^\./||' | head -n ` + strconv.Itoa(maxTreeNodes+2) + ` | while IFS= read -r p; do ` +
		`[ -z "$p" ] && continue; ` +
		`if [ -d "$p" ]; then printf 'd\t%s\n' "$p"; elif [ -f "$p" ]; then printf 'f\t%s\n' "$p"; fi; done; ` +
		`printf 'END\n'`
	out, err := remoteRun(ctx, rw, script)
	if err != nil {
		// Unreachable host / not a directory: an empty tree (the frontend
		// renders "no files" rather than an error, mirroring local walk
		// tolerance of unreadable dirs).
		return []FileNode{}, false, false
	}
	truncated := false
	isRepo := false
	// git status map for badges (only when the repo marker said 1).
	statusMap := map[string]string{}
	lines := strings.Split(out, "\n")
	if len(lines) > 0 && strings.HasPrefix(lines[0], "R") {
		if lines[0] == "R1" {
			isRepo = true
		}
		lines = lines[1:]
	}
	// Collect entries; count children against the cap the same way
	// buildFileTree counts nodes.
	count := 0
	var entries []FileNode
	for _, line := range lines {
		if line == "END" {
			break
		}
		if line == "" {
			continue
		}
		kind, rel, ok2 := strings.Cut(line, "\t")
		if !ok2 {
			continue
		}
		if kind != "d" && kind != "f" {
			continue
		}
		count++
		if count >= maxTreeNodes {
			truncated = true
			break
		}
		name := rel[strings.LastIndex(rel, "/")+1:]
		node := FileNode{Name: name, Path: rel, IsDir: kind == "d"}
		entries = append(entries, node)
	}
	// Git badges: one `status --short` per tree (cheap, mirrors the local
	// gitStatusMapForDir). Applied only when this is a repo.
	if isRepo {
		if sm, serr := remoteGitStatusMap(ctx, rw); serr == nil {
			statusMap = sm
		}
	}
	// Directories first, then byte-sorted by name — the same ordering contract
	// as the local buildFileTree walk (the frontend renders server order as-is
	// for the tree view).
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return entries[i].Name < entries[j].Name
	})
	applyRemoteTreeBadges(entries, statusMap)
	if len(entries) == 0 {
		entries = []FileNode{}
	}
	return entries, truncated, isRepo
}

// pruneOrTrue returns the prune expression, or -false when nothing should
// be pruned (showHidden): a -false clause matches no subtree, so -prune
// prunes nothing and the -o -print arm prints everything.
func pruneOrTrue(prune string) string {
	if prune == "" {
		return `-false`
	}
	return prune
}

// applyRemoteTreeBadges mirrors annotateFileTreeGitStatus: sets the badge on
// matching nodes and propagates child badges to parent directories. entries
// are in sorted (parents-before-children) order from find, so a simple map
// lookup per node plus a child→parent pass reproduces the local behavior.
func applyRemoteTreeBadges(entries []FileNode, m map[string]string) {
	if len(m) == 0 {
		return
	}
	// Index nodes by path for parent propagation.
	byPath := make(map[string]*FileNode, len(entries))
	for i := range entries {
		byPath[entries[i].Path] = &entries[i]
	}
	for i := range entries {
		if entries[i].IsDir {
			continue
		}
		if badge, ok := m[entries[i].Path]; ok {
			entries[i].GitStatus = badge
		}
	}
	// Propagate up: walk in reverse (children come after parents in find
	// output order... actually find lists parents before children), so walk
	// forward and mark parents from children using longest-prefix match.
	for i := range entries {
		if entries[i].GitStatus == "" {
			continue
		}
		// Mark every ancestor directory of this node.
		p := entries[i].Path
		for {
			idx := strings.LastIndex(p, "/")
			if idx <= 0 {
				break
			}
			p = p[:idx]
			if parent, ok := byPath[p]; ok && parent.IsDir && parent.GitStatus == "" {
				parent.GitStatus = entries[i].GitStatus
			}
		}
	}
}

// remoteFileContent is HandleFileContent's GET over the transport. Returns
// {"path","content","is_binary"}; found=false maps to 404 like os.ReadFile.
func (h *Handler) remoteFileContent(w http.ResponseWriter, r *http.Request) {
	host := hostParam(r)
	path := r.URL.Query().Get("path")
	root := r.URL.Query().Get("project_root")
	if path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	rw, err := h.remoteFileReadWork(host, root, path)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	abs, errMsg := remoteRawContainment(rw, path, root)
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}
	path = abs
	if wantsRemoteFileRange(r) {
		serveRemoteFileRange(w, r, rw, path, "application/octet-stream", 0)
		return
	}
	data, found, rerr := remoteReadFile(r.Context(), rw, path)
	if rerr != nil {
		writeError(w, http.StatusInternalServerError, rerr.Error())
		return
	}
	if !found {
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

// remoteRawContainment anchors a remote preview/read path the way remoteFileRaw,
// the access probe and the content endpoint all need. A RELATIVE path resolves
// under the project_root and must stay inside it (errMsg otherwise). An absolute
// path is read wherever it is (user decision, 2026-12-25), so it needs no
// containment. Read-side containment: the .git boundary is NOT applied (mirrors
// the local read path). It returns the absolute remote path, or errMsg.
func remoteRawContainment(rw remoteWork, path, root string) (string, string) {
	abs := remoteFileAbs(rw.Path, path)
	if root != "" && !remoteIsAbsPath(path) {
		if _, cerr := remoteReadRelCheck(rw.Path, abs); cerr != nil {
			return "", "path is outside the project root"
		}
	}
	return abs, ""
}

// remoteFileRaw is HandleFileRaw's GET over the transport: the same
// extension allowlist and per-type size cap as the local path (previewRawCap:
// 32 MiB documents/images, 128 MiB audio/video), enforced remotely (stat +
// byte count) before the base64 read so a huge binary can't OOM the server.
// found=false maps to 404 like os.ReadFile.
func (h *Handler) remoteFileRaw(w http.ResponseWriter, r *http.Request) {
	host := hostParam(r)
	path := r.URL.Query().Get("path")
	root := r.URL.Query().Get("project_root")
	if path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	rw, err := h.remoteFileReadWork(host, root, path)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	path, errMsg := remoteRawContainment(rw, path, root)
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}

	ct, ok := previewRawTypes[strings.ToLower(filepath.Ext(path))]
	if !ok {
		writeError(w, http.StatusBadRequest, "file type is not previewable as raw bytes")
		return
	}
	if wantsRemoteFileRange(r) {
		serveRemoteFileRange(w, r, rw, path, ct, previewRawCap(ct))
		return
	}

	data, found, rerr := remoteReadFileCapped(r.Context(), rw, path, previewRawCap(ct))
	if rerr != nil {
		if errors.Is(rerr, errTooLarge) {
			writeError(w, http.StatusBadRequest, "file exceeds the "+strconv.Itoa(int(previewRawCap(ct)>>20))+" MiB preview limit")
		} else if isRemoteTransportError(rerr) {
			writeError(w, http.StatusBadGateway, "remote read failed: "+rerr.Error())
		} else {
			writeError(w, http.StatusInternalServerError, rerr.Error())
		}
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// remoteWriteWork is writeScopeRoot for a remote save (user decision,
// 2026-12-25). project_root names the folder a write is confined to, and an
// absolute path outside it is scoped to its own parent directory, so a file the
// UI opened anywhere can be saved. A path with no project_root must be absolute
// and is scoped to its parent; a relative path needs project_root. A ".." is
// refused. Writes stay confined to the scope the caller checks next.
func (h *Handler) remoteWriteWork(host, projectRoot, p string) (remoteWork, error) {
	if containsDotDot(p) {
		return remoteWork{}, fmt.Errorf("path is outside the project root")
	}
	if projectRoot == "" {
		if !remoteIsAbsPath(p) {
			return remoteWork{}, fmt.Errorf("project_root is required for remote saves")
		}
		return h.remoteFileWorkFor(host, stdpath.Dir(p))
	}
	rw, err := h.remoteFileWorkFor(host, projectRoot)
	if err != nil {
		return remoteWork{}, err
	}
	if remoteIsAbsPath(p) {
		if _, cerr := remoteReadRelCheck(rw.Path, p); cerr != nil {
			return h.remoteFileWorkFor(host, stdpath.Dir(p))
		}
	}
	return rw, nil
}

// remoteSaveFileContent is HandleSaveFileContent's PUT over the transport.
// The expected-hash guard mirrors the local compare-and-write: the current
// remote content is hashed with hashContent and a mismatch is a 409 unless
// force is set. Writes travel via stdin (remoteWriteFile).
func (h *Handler) remoteSaveFileContent(w http.ResponseWriter, r *http.Request) {
	var req saveFileContentRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	host := hostParam(r)
	rw, err := h.remoteWriteWork(host, req.ProjectRoot, req.Path)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	abs := remoteFileAbs(rw.Path, req.Path)
	rel, cerr := remoteRelCheck(rw.Path, abs)
	if cerr != nil || rel == "." {
		writeError(w, http.StatusBadRequest, "path is outside the workspace")
		return
	}
	// Serialize concurrent saves for the same remote path (same contract as
	// saveLockFor; keyed on host:path:rel so two remote projects don't clash).
	saveMu := h.saveLockFor("remote:" + rw.Target.String() + ":" + abs)
	saveMu.Lock()
	defer saveMu.Unlock()

	// Refuse a symlinked final component: the atomic rename would replace the
	// link itself instead of writing its target (the local save refuses via
	// O_NOFOLLOW, raw save refuses explicitly).
	kind, kerr := remoteLstatKind(ctx, rw, abs)
	if kerr != nil {
		writeError(w, http.StatusBadGateway, "failed to inspect file on the remote host")
		return
	}
	if kind == "symlink" {
		writeError(w, http.StatusBadRequest, "refusing to save through a symlink")
		return
	}

	if req.ExpectedHash != "" && !req.Force {
		data, found, rerr := remoteReadFile(ctx, rw, abs)
		diskHash := "__missing__"
		if rerr == nil && found {
			diskHash = hashContent(string(data))
		}
		if diskHash != req.ExpectedHash {
			writeError(w, http.StatusConflict, "file has changed on disk since it was opened; reload or force-save to overwrite")
			return
		}
	}
	if werr := remoteWriteFileAtomic(ctx, rw, abs, []byte(req.Content)); werr != nil {
		writeError(w, http.StatusInternalServerError, werr.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"path": abs, "saved": true})
}

// remoteSaveFileRaw is HandleSaveFileRaw's PUT over the transport. It applies
// the local guards in the same order: lexical containment, a realpath check on
// the target's parent, a symlink refusal on the final component, the
// byte-exact SHA-256 expected-hash guard, and a one-time .bak of the existing
// bytes. project_root is required and the write travels via stdin
// (remoteWriteFile). It never falls back to a local write.
func (h *Handler) remoteSaveFileRaw(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	path := q.Get("path")
	if path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	if ct := r.Header.Get("Content-Type"); ct != "" {
		mediaType, _, err := mime.ParseMediaType(ct)
		if err != nil || !strings.EqualFold(mediaType, "application/octet-stream") {
			writeError(w, http.StatusBadRequest, "Content-Type must be application/octet-stream")
			return
		}
	}
	expectedHash := q.Get("expected_hash")
	force := q.Get("force") == "1" || strings.EqualFold(q.Get("force"), "true")

	host := hostParam(r)
	rw, err := h.remoteWriteWork(host, q.Get("project_root"), path)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	abs := remoteFileAbs(rw.Path, path)
	rel, cerr := remoteRelCheck(rw.Path, abs)
	if cerr != nil || rel == "." {
		writeError(w, http.StatusBadRequest, "path is outside the workspace")
		return
	}
	// Raw-save allowlist on the resolved (remote-absolute) target path.
	if !rawSaveAllowedExt(filepath.Ext(abs)) {
		writeError(w, http.StatusBadRequest, "file type cannot be saved as raw")
		return
	}

	// Realpath containment: the parent must resolve inside the project root on
	// the host, so a symlinked directory cannot redirect the write elsewhere.
	inside, cerr := remoteDirInside(ctx, rw, stdpath.Dir(abs))
	if cerr != nil {
		slog.Warn("raw save: resolve remote parent failed", "host", host, "path", abs, "err", cerr)
		if isRemoteTransportError(cerr) {
			writeError(w, http.StatusBadGateway, "failed to resolve path on the remote host")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid path")
		return
	}
	if !inside {
		writeError(w, http.StatusBadRequest, "path is outside the workspace")
		return
	}

	data, ok := readRawSaveBody(w, r)
	if !ok {
		return
	}

	saveMu := h.saveLockFor("remote:" + rw.Target.String() + ":" + abs)
	saveMu.Lock()
	defer saveMu.Unlock()

	// Refuse a symlinked final component before reading it: remote reads and
	// the `cat >` write both follow links.
	kind, kerr := remoteLstatKind(ctx, rw, abs)
	if kerr != nil {
		slog.Error("raw save: remote stat failed", "host", host, "path", abs, "err", kerr)
		writeError(w, http.StatusBadGateway, "failed to inspect file on the remote host")
		return
	}
	if kind == "symlink" {
		writeError(w, http.StatusBadRequest, "refusing to save through a symlink")
		return
	}

	// The existing bytes are read on every save, not only when expected_hash
	// is set, because the one-time .bak needs them. Any read failure, including
	// a transport error, aborts with 502 and is never treated as a missing file.
	existing, found, rerr := remoteReadFile(ctx, rw, abs)
	if rerr != nil {
		slog.Error("raw save: remote read failed", "host", host, "path", abs, "err", rerr)
		writeError(w, http.StatusBadGateway, "failed to read current file on the remote host")
		return
	}
	// Overwriting an existing file needs expected_hash unless force=1, the same
	// rule as the local save. A missing target may still be created without one.
	if !force && expectedHash == "" && found {
		writeError(w, http.StatusBadRequest, "expected_hash required unless force=1")
		return
	}
	if expectedHash != "" && !force {
		diskHash := rawMissingHash
		if found {
			diskHash = rawContentHash(existing)
		}
		if diskHash != expectedHash {
			writeError(w, http.StatusConflict, "file has changed on disk since it was opened; reload or force-save to overwrite")
			return
		}
	}

	// One-time .bak of the pre-existing bytes. A backup that cannot be made
	// aborts the save, and an existing .bak (or a directory at that path) is
	// left alone.
	if found {
		bak := abs + ".bak"
		bakKind, berr := remoteLstatKind(ctx, rw, bak)
		if berr != nil {
			slog.Error("raw save: remote backup stat failed", "host", host, "path", bak, "err", berr)
			writeError(w, http.StatusBadGateway, "failed to inspect backup on the remote host")
			return
		}
		if bakKind == "symlink" {
			writeError(w, http.StatusBadRequest, "refusing to back up through a symlink")
			return
		}
		if bakKind == "missing" {
			if werr := remoteWriteFileAtomic(ctx, rw, bak, existing); werr != nil {
				slog.Error("raw save: remote backup write failed", "host", host, "path", bak, "err", werr)
				writeError(w, http.StatusInternalServerError, "failed to back up file before save")
				return
			}
		}
	}

	if werr := remoteWriteFileAtomic(ctx, rw, abs, data); werr != nil {
		writeError(w, http.StatusInternalServerError, werr.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"path": abs, "saved": true})
}

// remoteWriteFileAtomic replaces the remote file at target with data without
// ever leaving it half-written, mirroring the local raw save. The bytes go to a
// temp file in the target's directory, which is renamed over the target in the
// same remote command. An existing target's mode is kept (cp -p copies it onto
// the temp file before the bytes are written); a new file gets the shell umask
// default (what `cat >` used to create). The rename happens only if the temp
// file's size equals len(data), so a stdin stream cut short cannot install a
// truncated file. Signals remove the temp file and every failure path leaves
// the target as it was.
func remoteWriteFileAtomic(ctx context.Context, rw remoteWork, target string, data []byte) error {
	q := remote.ShellQuotePath(target)
	template := remote.ShellQuotePath(stdpath.Dir(target)) + "/.raw-save-XXXXXX"
	script := `tmp=$(mktemp ` + template + `) || exit 1; ` +
		`trap 'rm -f "$tmp"' HUP INT TERM; ` +
		`if [ -e ` + q + ` ]; then cp -p ` + q + ` "$tmp" || { rm -f "$tmp"; exit 1; }; ` +
		`else chmod "$(printf '%o' $((0666 & ~0$(umask))))" "$tmp" || { rm -f "$tmp"; exit 1; }; fi; ` +
		`cat > "$tmp" && [ "$(wc -c < "$tmp" | tr -d ' ')" = ` + strconv.Itoa(len(data)) + ` ] && mv -f "$tmp" ` + q +
		` || { rm -f "$tmp"; exit 1; }`
	return remoteWriteStdin(ctx, rw, script, data)
}

// remoteLstatKind reports what sits at path without following a final symlink:
// "symlink", "dir", "file" or "missing". Unlike remoteExists and
// remoteStatIsDir it returns the command error instead of folding it into
// "absent", so a failed probe is never mistaken for a missing file.
func remoteLstatKind(ctx context.Context, rw remoteWork, path string) (string, error) {
	q := remote.ShellQuotePath(path)
	out, err := remoteRun(ctx, rw, "if [ -L "+q+" ]; then echo symlink; elif [ -d "+q+" ]; then echo dir; elif [ -e "+q+" ]; then echo file; else echo missing; fi")
	if err != nil {
		return "", err
	}
	kind := strings.TrimSpace(out)
	switch kind {
	case "symlink", "dir", "file", "missing":
		return kind, nil
	}
	return "", fmt.Errorf("remote stat failed: unexpected output %q", kind)
}

// remoteFileSearch is the paginated content search over the transport. It
// collects the same remote ripgrep stream the SSE endpoint uses, so a page
// request and the stream agree on matches and caps.
func (h *Handler) remoteFileSearch(w http.ResponseWriter, r *http.Request) error {
	host := hostParam(r)
	root := r.URL.Query().Get("path")
	rw, err := h.remoteFileWorkFor(host, root)
	if err != nil {
		return err
	}
	p, perr := h.parseSearchParams(r)
	if perr != nil {
		return perr
	}
	if len(p.keywords) == 0 {
		writeJSON(w, http.StatusOK, FileSearchResponse{Results: []FileSearchResult{}})
		return nil
	}
	results, capped, serr := remoteSearchFiles(r.Context(), rw, p)
	if serr != nil {
		return serr
	}
	offset := 0
	limit := 50
	if raw := r.URL.Query().Get("offset"); raw != "" {
		if v, e := strconv.Atoi(raw); e == nil && v >= 0 {
			offset = v
		}
	}
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if v, e := strconv.Atoi(raw); e == nil && v > 0 && v <= maxSearchPageSize {
			limit = v
		}
	}
	total := len(results)
	hasMore := capped || total > offset+limit
	if offset >= total {
		writeJSON(w, http.StatusOK, FileSearchResponse{Results: []FileSearchResult{}, Truncated: capped, Total: total, HasMore: false, Capped: capped})
		return nil
	}
	end := offset + limit
	if end > total {
		end = total
		hasMore = capped
	}
	writeJSON(w, http.StatusOK, FileSearchResponse{
		Results:   results[offset:end],
		Truncated: hasMore || capped,
		Total:     total,
		HasMore:   hasMore,
		Capped:    capped,
	})
	return nil
}

// remoteFileSearchStream is HandleFileSearchStream over the transport. Matches
// stream out in the same `result` batches as the local stream, as rg finds them,
// then a `done` frame. Params are parsed BEFORE any SSE bytes are written, so an
// invalid regex gets the local path's 400.
//
// A failed search ends with an `error` frame and NO done frame: a done frame
// would read as a complete, empty search. Matches already streamed stay on
// screen. Only the ripgrep-missing error carries a code the Files panel
// explains; every failure is also in the Logs tab.
func (h *Handler) remoteFileSearchStream(w http.ResponseWriter, r *http.Request) {
	host := hostParam(r)
	root := r.URL.Query().Get("path")
	rw, rerr := h.remoteFileWorkFor(host, root)
	if rerr != nil {
		writeError(w, http.StatusBadRequest, rerr.Error())
		return
	}
	p, perr := h.parseSearchParams(r)
	if perr != nil {
		writeError(w, http.StatusBadRequest, perr.Error())
		return
	}
	writeFrame, ok := startSearchStream(w)
	if !ok {
		return
	}
	if len(p.keywords) == 0 {
		// Match the local stream: empty query is a 200 with an empty done frame.
		_ = writeFrame("done", FileSearchStreamDone{Total: 0})
		return
	}

	ctx := r.Context()
	batcher := newSearchResultBatcher(writeFrame)
	total, capped, serr := remoteSearchStream(ctx, rw, p, searchStreamLimit(r), batcher.add)
	if ctx.Err() != nil {
		// Client gone: stop quietly, as the local stream does.
		return
	}
	if serr != nil {
		_ = batcher.flush()
		_ = writeFrame("error", searchFailureFrame(serr))
		return
	}
	if err := batcher.flush(); err != nil {
		return
	}
	_ = writeFrame("done", FileSearchStreamDone{Total: total, Capped: capped, Truncated: capped})
}
