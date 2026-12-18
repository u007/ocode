package velowatch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sergi/go-diff/diffmatchpatch"

	"github.com/u007/ocode/internal/config"
)

const (
	historyDefaultLimit   = 50
	historyMaxLimit       = 200
	historyCommandTimeout = 20 * time.Second
	historyOnceTimeout    = 2 * time.Minute
	historyRestoreTimeout = time.Minute
	historyFileMaxBytes   = 2 << 20
	historyDiffMaxLines   = 4000
	historyDiffContext    = 3
	historyCurrentMissing = "missing"
	historyLogMaxBytes    = 16 << 20
)

var (
	// ErrVeloDisabled means the project's per-user velo entry is off.
	ErrVeloDisabled = errors.New("velo is not enabled for this project")
	// ErrFileChanged means the working file no longer matches the diff the
	// caller based its request on; the client must refresh and try again.
	ErrFileChanged = errors.New("file has changed on disk since the diff was loaded; refresh and try again")
	// ErrFileNotInSnapshot means the snapshot has no exact file entry for the
	// requested path (it may have been deleted before that snapshot).
	ErrFileNotInSnapshot = errors.New("file is not present in this snapshot")
	// ErrSnapshotNotFound means velo has no snapshot matching the id.
	ErrSnapshotNotFound = errors.New("snapshot not found")
)

// FileVersion is one snapshot that touched a file, as shown in the history tab.
type FileVersion struct {
	Snapshot string
	Date     string
	Status   string // A, M, D or R
	Tags     []string
}

// FileHistoryPage is a page of a file's history.
type FileHistoryPage struct {
	Enabled  bool
	Versions []FileVersion
	HasMore  bool
}

// DiffLine is one display line of a hunk. Line numbers are 1-based; OldLine is
// set for context/delete lines and NewLine for context/insert lines.
type DiffLine struct {
	Kind    string // context, delete, insert
	Text    string
	OldLine int
	NewLine int
}

// DiffHunk groups nearby changed lines with context. OldStart/OldEnd and
// NewStart/NewEnd are 0-based half-open line ranges of the CHANGE region
// (excluding context) in the snapshot and working-tree sides.
type DiffHunk struct {
	OldStart int
	OldEnd   int
	NewStart int
	NewEnd   int
	Lines    []DiffLine
}

// FileDiff is the comparison of one snapshot's copy of a file with another
// side: the current working tree (Against "current") or an earlier snapshot id.
type FileDiff struct {
	Against        string // "current" or the snapshot id compared against
	Status         string // identical, diff, binary or too_large
	SnapshotExists bool   // the selected snapshot contains the file
	AgainstExists  bool   // the against side (working tree or snapshot) contains it
	CurrentHash    string // working-tree hash; only set when Against is "current"
	IsBinary       bool
	Message        string
	Hunks          []DiffHunk
}

// ChunkRange identifies one hunk's change region to restore into the working
// file. old_* addresses the snapshot side, new_* the current working file.
type ChunkRange struct {
	OldStart int
	OldEnd   int
	NewStart int
	NewEnd   int
}

// ValidSnapshotID reports whether s is a plausible velo snapshot id or tag.
// Restricting the charset keeps it from being mistaken for a flag when it is
// passed to the CLI after --.
func ValidSnapshotID(s string) bool {
	if s == "" || len(s) > 128 || s[0] == '-' {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '.', c == '_', c == '-':
		default:
			return false
		}
	}
	return true
}

// ValidateRelPath normalizes a root-relative slash path and rejects absolute,
// escaping and NUL-containing paths.
func ValidateRelPath(rel string) (string, error) {
	if rel == "" {
		return "", errors.New("file path is required")
	}
	if strings.ContainsRune(rel, 0) {
		return "", errors.New("file path is invalid")
	}
	if strings.HasPrefix(rel, "/") || filepath.IsAbs(rel) {
		return "", errors.New("file path must be relative to the project root")
	}
	for _, part := range strings.Split(rel, "/") {
		if part == ".." {
			return "", errors.New("file path is outside the project root")
		}
	}
	clean := path.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", errors.New("file path is invalid")
	}
	return clean, nil
}

func enabledBinary(root string) (string, error) {
	entry := config.VeloProjectFor(root)
	if !entry.Enabled {
		return "", ErrVeloDisabled
	}
	return ResolveBinaryPath(root, entry)
}

// cappedBuffer keeps at most max bytes and cancels the command once it would
// exceed them, so a large file cannot fill server memory.
type cappedBuffer struct {
	buf      bytes.Buffer
	max      int
	overflow bool
	cancel   context.CancelFunc
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if c.buf.Len() < c.max {
		remain := c.max - c.buf.Len()
		if len(p) <= remain {
			_, _ = c.buf.Write(p)
			return len(p), nil
		}
		_, _ = c.buf.Write(p[:remain])
	}
	if len(p) > 0 {
		c.overflow = true
		if c.cancel != nil {
			c.cancel()
		}
	}
	return len(p), nil
}

func veloArg0(args []string) string {
	if len(args) > 0 {
		return args[0]
	}
	return ""
}

func veloErrText(stderr string, err error) string {
	if s := strings.TrimSpace(stderr); s != "" {
		return s
	}
	if err != nil {
		return err.Error()
	}
	return ""
}

func runVeloCapped(parent context.Context, binary string, maxBytes int, args ...string) (out []byte, overflow bool, stderr string, err error) {
	return runVeloCappedTimeout(parent, binary, historyCommandTimeout, maxBytes, args...)
}

func runVeloCappedTimeout(parent context.Context, binary string, timeout time.Duration, maxBytes int, args ...string) (out []byte, overflow bool, stderr string, err error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cmdCtx, stop := context.WithCancel(ctx)
	defer stop()
	var errBuf bytes.Buffer
	capOut := &cappedBuffer{max: maxBytes, cancel: stop}
	cmd := exec.CommandContext(cmdCtx, binary, args...)
	cmd.Stdout = capOut
	cmd.Stderr = &errBuf
	runErr := cmd.Run()
	stderr = strings.TrimSpace(errBuf.String())
	if capOut.overflow {
		return capOut.buf.Bytes(), true, stderr, nil
	}
	if runErr != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, false, stderr, fmt.Errorf("velo %s timed out after %s", veloArg0(args), timeout)
		}
		if ctx.Err() != nil {
			return nil, false, stderr, fmt.Errorf("velo %s: %w", veloArg0(args), ctx.Err())
		}
		return nil, false, stderr, fmt.Errorf("velo %s: %s", veloArg0(args), veloErrText(stderr, runErr))
	}
	return capOut.buf.Bytes(), false, stderr, nil
}

// runVeloHashed streams a velo command's stdout into SHA-256 without buffering
// the whole file; used to verify the pre-restore snapshot's copy.
func runVeloHashed(parent context.Context, binary string, timeout time.Duration, args ...string) (hashHex string, size int64, stderr string, err error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	var errBuf bytes.Buffer
	h := sha256.New()
	var n int64
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Stdout = &hashStreamWriter{h: h, n: &n}
	cmd.Stderr = &errBuf
	runErr := cmd.Run()
	stderr = strings.TrimSpace(errBuf.String())
	if runErr != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", 0, stderr, fmt.Errorf("velo %s timed out after %s", veloArg0(args), timeout)
		}
		if ctx.Err() != nil {
			return "", 0, stderr, fmt.Errorf("velo %s: %w", veloArg0(args), ctx.Err())
		}
		return "", 0, stderr, fmt.Errorf("velo %s: %s", veloArg0(args), veloErrText(stderr, runErr))
	}
	return hex.EncodeToString(h.Sum(nil)), n, stderr, nil
}

type hashStreamWriter struct {
	h hash.Hash
	n *int64
}

func (w *hashStreamWriter) Write(p []byte) (int, error) {
	_, _ = w.h.Write(p)
	*w.n += int64(len(p))
	return len(p), nil
}

// ParseLogOutput parses `velo log` block output and keeps one entry per
// snapshot whose change list contains exactly rel (or either side of a rename
// "old -> new"). Blocks whose path filter matched only by prefix without an
// exact file entry produce no version.
func ParseLogOutput(output, rel string) []FileVersion {
	versions := []FileVersion{}
	var cur FileVersion
	flush := func() {
		if cur.Snapshot != "" && cur.Status != "" {
			versions = append(versions, cur)
		}
		cur = FileVersion{}
	}
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		switch {
		case strings.HasPrefix(line, "snapshot "):
			flush()
			cur.Snapshot = strings.TrimSpace(strings.TrimPrefix(line, "snapshot "))
		case strings.HasPrefix(line, "Date:"):
			cur.Date = strings.TrimSpace(strings.TrimPrefix(line, "Date:"))
		case strings.HasPrefix(line, "Tags:"):
			raw := strings.TrimSpace(strings.TrimPrefix(line, "Tags:"))
			if raw != "" {
				for _, t := range strings.Split(raw, ",") {
					if t = strings.TrimSpace(t); t != "" {
						cur.Tags = append(cur.Tags, t)
					}
				}
			}
		case strings.HasPrefix(line, "    "):
			trimmed := strings.TrimSpace(line)
			if len(trimmed) < 4 || trimmed[1] != ' ' || trimmed[2] != ' ' {
				continue
			}
			status := trimmed[:1]
			if status != "A" && status != "M" && status != "D" && status != "R" {
				continue
			}
			if entryPathMatches(trimmed[3:], rel) && cur.Status == "" {
				cur.Status = status
			}
		}
	}
	flush()
	return versions
}

func entryPathMatches(entryPath, rel string) bool {
	if strings.Contains(entryPath, " -> ") {
		parts := strings.SplitN(entryPath, " -> ", 2)
		return parts[0] == rel || parts[1] == rel
	}
	return entryPath == rel
}

// ProjectFileHistory returns the snapshots touching file for an enabled
// project. A disabled project returns Enabled=false with no error so the UI
// can show its notice.
func ProjectFileHistory(ctx context.Context, root, file string, skip, limit int) (FileHistoryPage, error) {
	rel, err := ValidateRelPath(file)
	if err != nil {
		return FileHistoryPage{}, err
	}
	if skip < 0 {
		skip = 0
	}
	if limit <= 0 {
		limit = historyDefaultLimit
	}
	if limit > historyMaxLimit {
		limit = historyMaxLimit
	}
	entry := config.VeloProjectFor(root)
	if !entry.Enabled {
		return FileHistoryPage{Enabled: false, Versions: []FileVersion{}}, nil
	}
	bin, err := ResolveBinaryPath(root, entry)
	if err != nil {
		return FileHistoryPage{Enabled: true, Versions: []FileVersion{}}, err
	}
	out, overflow, stderr, err := runVeloCapped(ctx, bin, historyLogMaxBytes,
		"log", "--root", root, "--skip", strconv.Itoa(skip), "--limit", strconv.Itoa(limit+1), "--", rel)
	if err != nil {
		if strings.Contains(veloErrText(stderr, err), "no store at") {
			return FileHistoryPage{Enabled: true, Versions: []FileVersion{}}, nil
		}
		return FileHistoryPage{Enabled: true, Versions: []FileVersion{}}, err
	}
	if overflow {
		return FileHistoryPage{Enabled: true, Versions: []FileVersion{}}, errors.New("velo log output is too large; request a smaller page")
	}
	versions := ParseLogOutput(string(out), rel)
	hasMore := len(versions) > limit
	if hasMore {
		versions = versions[:limit]
	}
	return FileHistoryPage{Enabled: true, Versions: versions, HasMore: hasMore}, nil
}

func snapshotFileForErr(stderr string, err error) bool {
	s := veloErrText(stderr, err)
	return strings.Contains(s, "has no entry")
}

func snapshotMissingErr(stderr string, err error, snapshot string) error {
	s := veloErrText(stderr, err)
	if strings.Contains(s, "no snapshot matches") || strings.Contains(s, "unknown snapshot") {
		return fmt.Errorf("%w: %s", ErrSnapshotNotFound, snapshot)
	}
	return nil
}

// readSnapshotFile reads one file's bytes from a snapshot. A missing file is
// (nil, false, false, nil); an oversized one is (nil, true, true, nil) — the
// caller only needs to know it exists and is too big to diff.
func readSnapshotFile(ctx context.Context, binary, root, rel, snapshot string) (data []byte, exists bool, tooLarge bool, err error) {
	out, overflow, stderr, runErr := runVeloCapped(ctx, binary, historyFileMaxBytes,
		"show", "--root", root, "--", snapshot, rel)
	if runErr != nil {
		if snapshotFileForErr(stderr, runErr) {
			return nil, false, false, nil
		}
		if mErr := snapshotMissingErr(stderr, runErr, snapshot); mErr != nil {
			return nil, false, false, mErr
		}
		return nil, false, false, runErr
	}
	if overflow {
		return nil, true, true, nil
	}
	return out, true, false, nil
}

// readWorkingFile reads the current working-tree file under the same size cap.
func readWorkingFile(abs string) (data []byte, exists bool, tooLarge bool, err error) {
	f, err := os.Open(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, fs.ErrNotExist) {
			return nil, false, false, nil
		}
		return nil, false, false, err
	}
	defer f.Close()
	data, err = io.ReadAll(io.LimitReader(f, historyFileMaxBytes+1))
	if err != nil {
		return nil, false, false, err
	}
	if len(data) > historyFileMaxBytes {
		return nil, true, true, nil
	}
	return data, true, false, nil
}

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// hashWorkingFile hashes the current file by streaming, so a large file does
// not need to be buffered. A missing file yields historyCurrentMissing.
func hashWorkingFile(abs string) (string, error) {
	f, err := os.Open(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, fs.ErrNotExist) {
			return historyCurrentMissing, nil
		}
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func hasNUL(data []byte) bool {
	return bytes.IndexByte(data, 0) >= 0
}

func splitLineTokens(s string) []string {
	var out []string
	for len(s) > 0 {
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			out = append(out, s[:i+1])
			s = s[i+1:]
		} else {
			out = append(out, s)
			break
		}
	}
	return out
}

func displayLine(tok string) string {
	tok = strings.TrimSuffix(tok, "\n")
	return strings.TrimSuffix(tok, "\r")
}

const (
	opEqual = iota
	opDelete
	opInsert
)

type diffOp struct {
	tag    int
	i1, i2 int
	j1, j2 int
}

// diffOps computes a line-level op list from old to new using go-diff's line
// token mode. It returns the old and new line arrays alongside the ops.
func diffOps(oldText, newText string) (oldTokens, newTokens []string, ops []diffOp) {
	oldTokens = splitLineTokens(oldText)
	newTokens = splitLineTokens(newText)
	if oldText == newText {
		return oldTokens, newTokens, nil
	}
	dmp := diffmatchpatch.New()
	// No diff timeout: hunks must be deterministic between the diff view and a
	// later chunk restore, or the range check could spuriously reject.
	dmp.DiffTimeout = 0
	chars1, chars2, _ := dmp.DiffLinesToChars(oldText, newText)
	raw := dmp.DiffMain(chars1, chars2, false)
	oldPos, newPos := 0, 0
	appendOp := func(tag int, n int) {
		if n == 0 {
			return
		}
		op := diffOp{tag: tag}
		switch tag {
		case opEqual:
			op.i1, op.i2 = oldPos, oldPos+n
			op.j1, op.j2 = newPos, newPos+n
		case opDelete:
			op.i1, op.i2 = oldPos, oldPos+n
			op.j1, op.j2 = newPos, newPos
		case opInsert:
			op.i1, op.i2 = oldPos, oldPos
			op.j1, op.j2 = newPos, newPos+n
		}
		ops = append(ops, op)
	}
	for _, d := range raw {
		n := len([]rune(d.Text))
		if n == 0 {
			continue
		}
		switch d.Type {
		case diffmatchpatch.DiffEqual:
			appendOp(opEqual, n)
			oldPos += n
			newPos += n
		case diffmatchpatch.DiffDelete:
			appendOp(opDelete, n)
			oldPos += n
		case diffmatchpatch.DiffInsert:
			appendOp(opInsert, n)
			newPos += n
		}
	}
	// Merge adjacent equal/delete/insert ops the library may split.
	merged := make([]diffOp, 0, len(ops))
	for _, op := range ops {
		if len(merged) > 0 && merged[len(merged)-1].tag == op.tag {
			last := &merged[len(merged)-1]
			if op.tag == opEqual || op.tag == opDelete {
				last.i2 = op.i2
			}
			if op.tag == opEqual || op.tag == opInsert {
				last.j2 = op.j2
			}
			continue
		}
		merged = append(merged, op)
	}
	return oldTokens, newTokens, merged
}

type hunkGroup struct {
	start int // first change op index
	end   int // last change op index (inclusive)
}

func groupChangeOps(ops []diffOp, contextLines int) []hunkGroup {
	var changeIdx []int
	for i, op := range ops {
		if op.tag != opEqual {
			changeIdx = append(changeIdx, i)
		}
	}
	if len(changeIdx) == 0 {
		return nil
	}
	var groups []hunkGroup
	curStart, last := changeIdx[0], changeIdx[0]
	for _, idx := range changeIdx[1:] {
		gap := 0
		for k := last + 1; k < idx; k++ {
			if ops[k].tag == opEqual {
				gap += ops[k].i2 - ops[k].i1
			}
		}
		if gap <= 2*contextLines {
			last = idx
			continue
		}
		groups = append(groups, hunkGroup{curStart, last})
		curStart, last = idx, idx
	}
	groups = append(groups, hunkGroup{curStart, last})
	return groups
}

// buildHunks renders line-level unified-style hunks from oldText (snapshot)
// to newText (working tree). The hunk fields OldStart/OldEnd/NewStart/NewEnd
// are the change region only, so applying those ranges restores the snapshot
// side.
func buildHunks(oldText, newText string) ([]DiffHunk, error) {
	oldTokens, newTokens, ops := diffOps(oldText, newText)
	if len(ops) == 0 {
		return nil, nil
	}
	groups := groupChangeOps(ops, historyDiffContext)
	if len(groups) == 0 {
		return nil, nil
	}
	hunks := make([]DiffHunk, 0, len(groups))
	for _, g := range groups {
		first := ops[g.start]
		last := ops[g.end]
		hunk := DiffHunk{
			OldStart: first.i1,
			OldEnd:   last.i2,
			NewStart: first.j1,
			NewEnd:   last.j2,
		}
		// Leading context.
		if g.start > 0 && ops[g.start-1].tag == opEqual {
			eq := ops[g.start-1]
			n := eq.i2 - eq.i1
			if n > historyDiffContext {
				n = historyDiffContext
			}
			for k := eq.i2 - n; k < eq.i2; k++ {
				hunk.Lines = append(hunk.Lines, DiffLine{
					Kind:    "context",
					Text:    displayLine(oldTokens[k]),
					OldLine: k + 1,
					NewLine: eq.j1 + (k - eq.i1) + 1,
				})
			}
		}
		// Change ops (including any unchanged lines between changes merged into
		// this hunk).
		for k := g.start; k <= g.end; k++ {
			op := ops[k]
			switch op.tag {
			case opEqual:
				for i := op.i1; i < op.i2; i++ {
					hunk.Lines = append(hunk.Lines, DiffLine{
						Kind:    "context",
						Text:    displayLine(oldTokens[i]),
						OldLine: i + 1,
						NewLine: op.j1 + (i - op.i1) + 1,
					})
				}
			case opDelete:
				for i := op.i1; i < op.i2; i++ {
					hunk.Lines = append(hunk.Lines, DiffLine{
						Kind:    "delete",
						Text:    displayLine(oldTokens[i]),
						OldLine: i + 1,
					})
				}
			case opInsert:
				for j := op.j1; j < op.j2; j++ {
					hunk.Lines = append(hunk.Lines, DiffLine{
						Kind:    "insert",
						Text:    displayLine(newTokens[j]),
						NewLine: j + 1,
					})
				}
			}
		}
		// Trailing context.
		if g.end+1 < len(ops) && ops[g.end+1].tag == opEqual {
			eq := ops[g.end+1]
			n := eq.i2 - eq.i1
			if n > historyDiffContext {
				n = historyDiffContext
			}
			for k := 0; k < n; k++ {
				i := eq.i1 + k
				hunk.Lines = append(hunk.Lines, DiffLine{
					Kind:    "context",
					Text:    displayLine(oldTokens[i]),
					OldLine: i + 1,
					NewLine: eq.j1 + k + 1,
				})
			}
		}
		hunks = append(hunks, hunk)
	}
	return hunks, nil
}

// applyChunk replaces the working-tree lines in [NewStart, NewEnd) with the
// snapshot lines in [OldStart, OldEnd). Tokens retain their original line
// endings, so CRLF and a missing final newline survive.
func applyChunk(newTokens, oldTokens []string, hunk ChunkRange) ([]string, error) {
	if hunk.OldStart < 0 || hunk.OldEnd < hunk.OldStart || hunk.OldEnd > len(oldTokens) {
		return nil, errors.New("invalid snapshot line range")
	}
	if hunk.NewStart < 0 || hunk.NewEnd < hunk.NewStart || hunk.NewEnd > len(newTokens) {
		return nil, errors.New("invalid current line range")
	}
	out := make([]string, 0, len(newTokens)-(hunk.NewEnd-hunk.NewStart)+(hunk.OldEnd-hunk.OldStart))
	out = append(out, newTokens[:hunk.NewStart]...)
	out = append(out, oldTokens[hunk.OldStart:hunk.OldEnd]...)
	out = append(out, newTokens[hunk.NewEnd:]...)
	return out, nil
}

func maxTokens(a, b string) int {
	na := strings.Count(a, "\n")
	if !strings.HasSuffix(a, "\n") && len(a) > 0 {
		na++
	}
	nb := strings.Count(b, "\n")
	if !strings.HasSuffix(b, "\n") && len(b) > 0 {
		nb++
	}
	if nb > na {
		return nb
	}
	return na
}

func diffSides(oldData []byte, oldExists bool, oldTooLarge bool, newData []byte, newExists bool, newTooLarge bool) (status string, isBinary bool, message string, hunks []DiffHunk, err error) {
	if oldTooLarge || newTooLarge {
		return "too_large", false, fmt.Sprintf("Files over %d MiB are not diffed in the history tab.", historyFileMaxBytes>>20), nil, nil
	}
	if hasNUL(oldData) || hasNUL(newData) {
		return "binary", true, "", nil, nil
	}
	if bytes.Equal(oldData, newData) && oldExists == newExists {
		return "identical", false, "", nil, nil
	}
	if bytes.Equal(oldData, newData) {
		// Same bytes, but one side is missing (an empty file added or deleted).
		return "diff", false, "", nil, nil
	}
	oldText, newText := string(oldData), string(newData)
	if maxTokens(oldText, newText) > historyDiffMaxLines {
		return "too_large", false, fmt.Sprintf("Files over %d lines are not diffed in the history tab.", historyDiffMaxLines), nil, nil
	}
	built, err := buildHunks(oldText, newText)
	if err != nil {
		return "", false, "", nil, err
	}
	return "diff", false, "", built, nil
}

// ProjectFileDiff compares the snapshot's copy of a file with the working-tree
// copy (against "" or "current") or with an earlier snapshot's copy (against a
// snapshot id). In working-tree mode the hunk old side is the selected snapshot
// and the new side is the working file; in snapshot mode the old side is the
// against snapshot and the new side is the selected snapshot.
func ProjectFileDiff(ctx context.Context, root, file, snapshot, against string) (FileDiff, error) {
	rel, err := ValidateRelPath(file)
	if err != nil {
		return FileDiff{}, err
	}
	if !ValidSnapshotID(snapshot) {
		return FileDiff{}, errors.New("invalid snapshot id")
	}
	against = strings.TrimSpace(against)
	if against == "" {
		against = "current"
	}
	if against != "current" && !ValidSnapshotID(against) {
		return FileDiff{}, errors.New("invalid against snapshot id")
	}
	bin, err := enabledBinary(root)
	if err != nil {
		return FileDiff{}, err
	}
	if against != "current" {
		againstData, againstExists, againstTooLarge, err := readSnapshotFile(ctx, bin, root, rel, against)
		if err != nil {
			return FileDiff{}, err
		}
		snapData, snapExists, snapTooLarge, err := readSnapshotFile(ctx, bin, root, rel, snapshot)
		if err != nil {
			return FileDiff{}, err
		}
		status, isBinary, message, hunks, err := diffSides(
			againstData, againstExists, againstTooLarge,
			snapData, snapExists, snapTooLarge,
		)
		if err != nil {
			return FileDiff{}, err
		}
		return FileDiff{
			Against:        against,
			Status:         status,
			SnapshotExists: snapExists,
			AgainstExists:  againstExists,
			IsBinary:       isBinary,
			Message:        message,
			Hunks:          hunks,
		}, nil
	}
	abs, err := resolveContainedPath(root, filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return FileDiff{}, err
	}
	snapData, snapExists, snapTooLarge, err := readSnapshotFile(ctx, bin, root, rel, snapshot)
	if err != nil {
		return FileDiff{}, err
	}
	curData, curExists, curTooLarge, err := readWorkingFile(abs)
	if err != nil {
		return FileDiff{}, fmt.Errorf("read working file: %w", err)
	}
	res := FileDiff{Against: "current", SnapshotExists: snapExists, AgainstExists: curExists}
	if !curExists {
		res.CurrentHash = historyCurrentMissing
	} else if curTooLarge {
		res.CurrentHash, err = hashWorkingFile(abs)
		if err != nil {
			return FileDiff{}, fmt.Errorf("hash working file: %w", err)
		}
	} else {
		res.CurrentHash = hashBytes(curData)
	}
	status, isBinary, message, hunks, err := diffSides(
		snapData, snapExists, snapTooLarge,
		curData, curExists, curTooLarge,
	)
	if err != nil {
		return FileDiff{}, err
	}
	res.Status = status
	res.IsBinary = isBinary
	res.Message = message
	res.Hunks = hunks
	return res, nil
}

// latestSnapshotID returns the newest snapshot id, or an error when the store
// has none.
func latestSnapshotID(ctx context.Context, binary, root string) (string, error) {
	out, overflow, _, err := runVeloCappedTimeout(ctx, binary, historyCommandTimeout, 4096,
		"list", "--root", root, "--limit", "1", "--short")
	if err != nil {
		return "", err
	}
	if overflow {
		return "", errors.New("velo list output is too large")
	}
	for _, line := range strings.Split(string(out), "\n") {
		if id := strings.TrimSpace(line); id != "" {
			return id, nil
		}
	}
	return "", errors.New("velo has no snapshot")
}

// snapshotWorkingTree records the current working state before a restore
// overwrites it, so the pre-restore content remains recoverable in history. It
// then verifies the newest snapshot holds this file's exact current bytes: a
// file velo skips (ignored, binary or over the size limit) would otherwise be
// overwritten with no history copy, so the restore refuses instead.
func snapshotWorkingTree(ctx context.Context, binary, root, rel, currentHash string) error {
	_, _, stderr, err := runVeloCappedTimeout(ctx, binary, historyOnceTimeout, 1<<20, "once", "--root", root)
	if err != nil {
		return fmt.Errorf("snapshot current state before restore: %s", veloErrText(stderr, err))
	}
	if currentHash == historyCurrentMissing {
		return nil
	}
	snap, err := latestSnapshotID(ctx, binary, root)
	if err != nil {
		return fmt.Errorf("verify pre-restore snapshot: %w", err)
	}
	hash, _, stderr, err := runVeloHashed(ctx, binary, historyCommandTimeout, "show", "--root", root, "--", snap, rel)
	if err != nil {
		if snapshotFileForErr(stderr, err) {
			return errors.New("velo did not capture the current file in a snapshot before restore (the file may be ignored, binary or over the size limit); refusing to overwrite it")
		}
		return fmt.Errorf("verify pre-restore snapshot: %w", err)
	}
	if hash != currentHash {
		return errors.New("velo's pre-restore snapshot does not match the current file (the file may be ignored, binary or over the size limit); refusing to overwrite it")
	}
	return nil
}

// resolveContainedPath resolves an absolute target path through its deepest
// existing ancestor (and any existing symlinks along the way) and confirms the
// result stays inside root. A missing target is allowed when its existing
// ancestor resolves inside root.
func resolveContainedPath(root, abs string) (string, error) {
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("resolve project root: %w", err)
	}
	abs, err = filepath.Abs(abs)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	cur := abs
	var tail []string
	for {
		if _, lerr := os.Lstat(cur); lerr == nil {
			break
		} else if !errors.Is(lerr, os.ErrNotExist) {
			return "", lerr
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", errors.New("path is outside the project root")
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
	}
	realAncestor, err := filepath.EvalSymlinks(cur)
	if err != nil {
		return "", err
	}
	resolved := filepath.Join(append([]string{realAncestor}, tail...)...)
	rel, err := filepath.Rel(realRoot, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("path is outside the project root")
	}
	return resolved, nil
}

// resolveWriteTarget additionally refuses a symlinked final component, even
// one pointing inside the root, so a restore never replaces a link itself.
func resolveWriteTarget(root, abs string) (string, error) {
	if info, err := os.Lstat(abs); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("refusing to write through symlink %s", abs)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return resolveContainedPath(root, abs)
}

func writeFilePreservingMode(abs string, data []byte) error {
	info, lerr := os.Lstat(abs)
	if lerr == nil && info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to write through symlink %s", abs)
	}
	perm := os.FileMode(0o644)
	if lerr == nil {
		perm = info.Mode().Perm()
	} else if !errors.Is(lerr, os.ErrNotExist) {
		return lerr
	}
	dir := filepath.Dir(abs)
	tmp, err := os.CreateTemp(dir, ".ocode-velo-restore-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if err := tmp.Chmod(perm); err != nil {
		cleanup()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, abs); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// ProjectRestoreFile restores the whole file from snapshot. current_hash guards
// against overwriting a working file that changed after the diff was viewed.
// The current working state is snapshotted first, and the snapshot must hold an
// exact file entry (velo restore matches paths by prefix, so a directory path
// would otherwise restore a whole subtree).
func ProjectRestoreFile(ctx context.Context, root, file, snapshot, currentHash string) error {
	rel, err := ValidateRelPath(file)
	if err != nil {
		return err
	}
	if !ValidSnapshotID(snapshot) {
		return errors.New("invalid snapshot id")
	}
	bin, err := enabledBinary(root)
	if err != nil {
		return err
	}
	abs, err := resolveWriteTarget(root, filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return err
	}
	_, exists, _, err := readSnapshotFile(ctx, bin, root, rel, snapshot)
	if err != nil {
		return err
	}
	if !exists {
		return ErrFileNotInSnapshot
	}
	hash, err := hashWorkingFile(abs)
	if err != nil {
		return fmt.Errorf("read current file: %w", err)
	}
	if currentHash == "" || hash != currentHash {
		return ErrFileChanged
	}
	if err := snapshotWorkingTree(ctx, bin, root, rel, currentHash); err != nil {
		return err
	}
	// Re-check immediately before writing: the safety snapshot can take seconds.
	if after, err := hashWorkingFile(abs); err != nil {
		return fmt.Errorf("re-check current file: %w", err)
	} else if after != currentHash {
		return ErrFileChanged
	}
	_, overflow, stderr, err := runVeloCappedTimeout(ctx, bin, historyRestoreTimeout, 4<<20,
		"restore", "--root", root, snapshot, "--overwrite", "--", rel)
	if err != nil {
		s := veloErrText(stderr, err)
		if strings.Contains(s, "has no matching files") || strings.Contains(s, "has no entry") {
			return ErrFileNotInSnapshot
		}
		if strings.Contains(s, "no snapshot matches") {
			return fmt.Errorf("%w: %s", ErrSnapshotNotFound, snapshot)
		}
		return err
	}
	if overflow {
		return errors.New("velo restore produced too much output")
	}
	return nil
}

// ProjectRestoreChunk replaces the working file's lines in the selected hunk's
// change region with the snapshot's lines. It verifies current_hash and that
// the range matches a freshly recomputed hunk, snapshots the pre-restore state,
// and writes atomically while preserving CRLF, missing final newlines and mode.
func ProjectRestoreChunk(ctx context.Context, root, file, snapshot string, hunk ChunkRange, currentHash string) error {
	rel, err := ValidateRelPath(file)
	if err != nil {
		return err
	}
	if !ValidSnapshotID(snapshot) {
		return errors.New("invalid snapshot id")
	}
	bin, err := enabledBinary(root)
	if err != nil {
		return err
	}
	abs, err := resolveWriteTarget(root, filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return err
	}
	snapData, snapExists, snapTooLarge, err := readSnapshotFile(ctx, bin, root, rel, snapshot)
	if err != nil {
		return err
	}
	if !snapExists {
		return ErrFileNotInSnapshot
	}
	if snapTooLarge {
		return errors.New("file is too large to restore by chunk")
	}
	curData, curExists, curTooLarge, err := readWorkingFile(abs)
	if err != nil {
		return fmt.Errorf("read working file: %w", err)
	}
	if curTooLarge {
		return errors.New("file is too large to restore by chunk")
	}
	hash := historyCurrentMissing
	if curExists {
		hash = hashBytes(curData)
	}
	if currentHash == "" || hash != currentHash {
		return ErrFileChanged
	}
	if hasNUL(snapData) || hasNUL(curData) {
		return errors.New("binary files cannot be restored by chunk")
	}
	oldText, newText := string(snapData), string(curData)
	if maxTokens(oldText, newText) > historyDiffMaxLines {
		return errors.New("file has too many lines to restore by chunk")
	}
	hunks, err := buildHunks(oldText, newText)
	if err != nil {
		return err
	}
	matched := false
	for _, h := range hunks {
		if h.OldStart == hunk.OldStart && h.OldEnd == hunk.OldEnd && h.NewStart == hunk.NewStart && h.NewEnd == hunk.NewEnd {
			matched = true
			break
		}
	}
	if !matched {
		return ErrFileChanged
	}
	oldTokens := splitLineTokens(oldText)
	newTokens := splitLineTokens(newText)
	outTokens, err := applyChunk(newTokens, oldTokens, hunk)
	if err != nil {
		return err
	}
	if err := snapshotWorkingTree(ctx, bin, root, rel, currentHash); err != nil {
		return err
	}
	// Re-check immediately before writing: the safety snapshot can take seconds.
	if after, err := hashWorkingFile(abs); err != nil {
		return fmt.Errorf("re-check current file: %w", err)
	} else if after != currentHash {
		return ErrFileChanged
	}
	return writeFilePreservingMode(abs, []byte(strings.Join(outTokens, "")))
}
