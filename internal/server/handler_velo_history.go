package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/u007/ocode/internal/projects"
	"github.com/u007/ocode/internal/velowatch"
)

// VeloFileVersion is one snapshot entry in a file's history.
type VeloFileVersion struct {
	Snapshot string   `json:"snapshot"`
	Date     string   `json:"date"`
	Status   string   `json:"status"` // A, M, D or R
	Tags     []string `json:"tags,omitempty"`
}

// VeloFileHistory is the response body of GET /api/velo/file-history.
type VeloFileHistory struct {
	Enabled  bool              `json:"enabled"`
	Versions []VeloFileVersion `json:"versions"`
	HasMore  bool              `json:"has_more"`
}

// VeloDiffLine is one display line of a hunk. OldLine/NewLine are 1-based.
type VeloDiffLine struct {
	Kind    string `json:"kind"` // context, delete, insert
	Text    string `json:"text"`
	OldLine int    `json:"old_line,omitempty"`
	NewLine int    `json:"new_line,omitempty"`
}

// VeloDiffHunk groups nearby changes with context. The range fields are
// 0-based half-open line ranges of the change region: old_* in the snapshot,
// new_* in the current working file.
type VeloDiffHunk struct {
	OldStart int            `json:"old_start"`
	OldEnd   int            `json:"old_end"`
	NewStart int            `json:"new_start"`
	NewEnd   int            `json:"new_end"`
	Lines    []VeloDiffLine `json:"lines"`
}

// VeloChunkRange identifies the hunk change region a restore-chunk request
// applies, and is also the JSON body shape of those fields.
type VeloChunkRange struct {
	OldStart int `json:"old_start"`
	OldEnd   int `json:"old_end"`
	NewStart int `json:"new_start"`
	NewEnd   int `json:"new_end"`
}

// VeloFileDiff is the response body of GET /api/velo/file-diff. Against is
// "current" (working tree) or a snapshot id. In current mode the hunk old side
// is the selected snapshot and the new side is the working file; in snapshot
// mode the old side is the against snapshot and the new side is the selected
// snapshot.
type VeloFileDiff struct {
	Snapshot       string         `json:"snapshot"`
	Against        string         `json:"against"`
	Status         string         `json:"status"` // identical, diff, binary or too_large
	SnapshotExists bool           `json:"snapshot_exists"`
	AgainstExists  bool           `json:"against_exists"`
	CurrentHash    string         `json:"current_hash"`
	IsBinary       bool           `json:"is_binary"`
	Message        string         `json:"message,omitempty"`
	Hunks          []VeloDiffHunk `json:"hunks"`
}

type veloRestoreRequest struct {
	Project     string `json:"project"`
	Path        string `json:"path"`
	Snapshot    string `json:"snapshot"`
	CurrentHash string `json:"current_hash"`
}

type veloRestoreChunkRequest struct {
	Project     string `json:"project"`
	Path        string `json:"path"`
	Snapshot    string `json:"snapshot"`
	CurrentHash string `json:"current_hash"`
	VeloChunkRange
}

func (noVeloService) FileHistory(context.Context, string, string, int, int) (VeloFileHistory, error) {
	return VeloFileHistory{Enabled: false, Versions: []VeloFileVersion{}}, nil
}

func (noVeloService) FileDiff(context.Context, string, string, string, string) (VeloFileDiff, error) {
	return VeloFileDiff{}, errors.New("velo supervisor unavailable")
}

func (noVeloService) RestoreFile(context.Context, string, string, string, string) error {
	return errors.New("velo supervisor unavailable")
}

func (noVeloService) RestoreChunk(context.Context, string, string, string, string, VeloChunkRange) error {
	return errors.New("velo supervisor unavailable")
}

func (a veloManagerAdapter) FileHistory(ctx context.Context, root, rel string, skip, limit int) (VeloFileHistory, error) {
	page, err := velowatch.ProjectFileHistory(ctx, root, rel, skip, limit)
	if err != nil {
		return VeloFileHistory{}, err
	}
	out := VeloFileHistory{
		Enabled:  page.Enabled,
		Versions: make([]VeloFileVersion, 0, len(page.Versions)),
		HasMore:  page.HasMore,
	}
	for _, v := range page.Versions {
		out.Versions = append(out.Versions, VeloFileVersion{
			Snapshot: v.Snapshot,
			Date:     v.Date,
			Status:   v.Status,
			Tags:     v.Tags,
		})
	}
	return out, nil
}

func (a veloManagerAdapter) FileDiff(ctx context.Context, root, rel, snapshot, against string) (VeloFileDiff, error) {
	diff, err := velowatch.ProjectFileDiff(ctx, root, rel, snapshot, against)
	if err != nil {
		return VeloFileDiff{}, err
	}
	out := VeloFileDiff{
		Snapshot:       snapshot,
		Against:        diff.Against,
		Status:         diff.Status,
		SnapshotExists: diff.SnapshotExists,
		AgainstExists:  diff.AgainstExists,
		CurrentHash:    diff.CurrentHash,
		IsBinary:       diff.IsBinary,
		Message:        diff.Message,
		Hunks:          make([]VeloDiffHunk, 0, len(diff.Hunks)),
	}
	for _, h := range diff.Hunks {
		vh := VeloDiffHunk{
			OldStart: h.OldStart,
			OldEnd:   h.OldEnd,
			NewStart: h.NewStart,
			NewEnd:   h.NewEnd,
			Lines:    make([]VeloDiffLine, 0, len(h.Lines)),
		}
		for _, l := range h.Lines {
			vh.Lines = append(vh.Lines, VeloDiffLine{
				Kind:    l.Kind,
				Text:    l.Text,
				OldLine: l.OldLine,
				NewLine: l.NewLine,
			})
		}
		out.Hunks = append(out.Hunks, vh)
	}
	return out, nil
}

func (a veloManagerAdapter) RestoreFile(ctx context.Context, root, rel, snapshot, currentHash string) error {
	return velowatch.ProjectRestoreFile(ctx, root, rel, snapshot, currentHash)
}

func (a veloManagerAdapter) RestoreChunk(ctx context.Context, root, rel, snapshot, currentHash string, hunk VeloChunkRange) error {
	return velowatch.ProjectRestoreChunk(ctx, root, rel, snapshot, velowatch.ChunkRange{
		OldStart: hunk.OldStart,
		OldEnd:   hunk.OldEnd,
		NewStart: hunk.NewStart,
		NewEnd:   hunk.NewEnd,
	}, currentHash)
}

// veloRelPathForRequest resolves a request `path` (absolute, project-relative
// or ~-relative) against the validated project root and returns the root-
// relative slash path the velo CLI addresses. Writes additionally resolve the
// parent directory symlink-free and confirm the target stays inside the root
// (and is not itself a symlink); the returned lockTarget is the real path for
// the per-file save lock.
func (h *Handler) veloRelPathForRequest(root, rawPath string, write bool) (rel, lockTarget string, err error) {
	rawPath = strings.TrimSpace(rawPath)
	if rawPath == "" {
		return "", "", errors.New("path is required")
	}
	// Reject ".." before any Join/Clean can collapse it through a symlink.
	if containsDotDot(rawPath) {
		return "", "", errors.New("path is outside the project root")
	}
	expanded, err := projects.ExpandHome(rawPath)
	if err != nil {
		return "", "", err
	}
	if !filepath.IsAbs(expanded) {
		expanded = filepath.Join(root, expanded)
	}
	if containsDotDot(expanded) {
		return "", "", errors.New("path is outside the project root")
	}
	abs := filepath.Clean(expanded)
	if !filepath.IsAbs(abs) {
		return "", "", errors.New("path must be absolute or relative to the project root")
	}
	if !containedIn(abs, root) && !containedLexical(abs, root) {
		return "", "", errors.New("path is outside the project root")
	}
	rel, err = filepath.Rel(root, abs)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", "", errors.New("path is outside the project root")
	}
	// Defense in depth: velowatch validates the relative form again.
	if _, verr := velowatch.ValidateRelPath(filepath.ToSlash(rel)); verr != nil {
		return "", "", verr
	}
	if !write {
		return filepath.ToSlash(rel), "", nil
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", "", err
	}
	realRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", "", fmt.Errorf("resolve project root: %w", err)
	}
	if info, lerr := os.Lstat(abs); lerr == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return "", "", errors.New("refusing to write through a symlink")
		}
	} else if !os.IsNotExist(lerr) {
		return "", "", lerr
	}
	realParent, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return "", "", errors.New("invalid path: parent directory does not exist")
	}
	realTarget := filepath.Join(realParent, filepath.Base(abs))
	relToRoot, rerr := filepath.Rel(realRoot, realTarget)
	if rerr != nil || relToRoot == ".." || strings.HasPrefix(relToRoot, ".."+string(filepath.Separator)) {
		return "", "", errors.New("path is outside the project root")
	}
	return filepath.ToSlash(rel), realTarget, nil
}

// writeVeloHistoryError maps the velowatch history sentinel errors to HTTP
// statuses; anything else is a server-side velo failure.
func writeVeloHistoryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, velowatch.ErrVeloDisabled):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, velowatch.ErrFileChanged):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, velowatch.ErrFileNotInSnapshot):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, velowatch.ErrSnapshotNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func parseVeloPageInt(raw string, def int) (int, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("invalid pagination value %q", raw)
	}
	return n, nil
}

// HandleVeloFileHistory serves GET /api/velo/file-history?project=&path=&skip=&limit=.
// A disabled project returns 200 with enabled=false and an empty versions list.
func (h *Handler) HandleVeloFileHistory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	root, err := h.veloProjectRoot(q.Get("project"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rel, _, err := h.veloRelPathForRequest(root, q.Get("path"), false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	skip, err := parseVeloPageInt(q.Get("skip"), 0)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	limit, err := parseVeloPageInt(q.Get("limit"), 0)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := h.velo.FileHistory(r.Context(), root, rel, skip, limit)
	if err != nil {
		writeVeloHistoryError(w, err)
		return
	}
	if res.Versions == nil {
		res.Versions = []VeloFileVersion{}
	}
	writeJSON(w, http.StatusOK, res)
}

// HandleVeloFileDiff serves GET /api/velo/file-diff?project=&path=&snapshot=&against=.
// `against` defaults to "current" (compare with the working file); passing a
// snapshot id compares that earlier version with `snapshot`.
func (h *Handler) HandleVeloFileDiff(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	root, err := h.veloProjectRoot(q.Get("project"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rel, _, err := h.veloRelPathForRequest(root, q.Get("path"), false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	snapshot := strings.TrimSpace(q.Get("snapshot"))
	if !velowatch.ValidSnapshotID(snapshot) {
		writeError(w, http.StatusBadRequest, "invalid snapshot id")
		return
	}
	against := strings.TrimSpace(q.Get("against"))
	if against == "" {
		against = "current"
	}
	if against != "current" && !velowatch.ValidSnapshotID(against) {
		writeError(w, http.StatusBadRequest, "invalid against snapshot id")
		return
	}
	diff, err := h.velo.FileDiff(r.Context(), root, rel, snapshot, against)
	if err != nil {
		writeVeloHistoryError(w, err)
		return
	}
	diff.Snapshot = snapshot
	diff.Against = against
	if diff.Hunks == nil {
		diff.Hunks = []VeloDiffHunk{}
	}
	for i := range diff.Hunks {
		if diff.Hunks[i].Lines == nil {
			diff.Hunks[i].Lines = []VeloDiffLine{}
		}
	}
	writeJSON(w, http.StatusOK, diff)
}

// HandleVeloRestore serves POST /api/velo/restore: replace the whole working
// file with a snapshot's copy. current_hash guards against overwriting a file
// that changed after the diff was viewed.
func (h *Handler) HandleVeloRestore(w http.ResponseWriter, r *http.Request) {
	var req veloRestoreRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	root, err := h.veloProjectRoot(req.Project)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rel, lockTarget, err := h.veloRelPathForRequest(root, req.Path, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	snapshot := strings.TrimSpace(req.Snapshot)
	if !velowatch.ValidSnapshotID(snapshot) {
		writeError(w, http.StatusBadRequest, "invalid snapshot id")
		return
	}
	if req.CurrentHash == "" {
		writeError(w, http.StatusBadRequest, "current_hash is required")
		return
	}
	mu := h.saveLockFor(lockTarget)
	mu.Lock()
	defer mu.Unlock()
	if err := h.velo.RestoreFile(r.Context(), root, rel, snapshot, req.CurrentHash); err != nil {
		writeVeloHistoryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"restored": true})
}

// HandleVeloRestoreChunk serves POST /api/velo/restore-chunk: replace the
// working file's lines in one hunk's change region with the snapshot's lines.
func (h *Handler) HandleVeloRestoreChunk(w http.ResponseWriter, r *http.Request) {
	var req veloRestoreChunkRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	root, err := h.veloProjectRoot(req.Project)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rel, lockTarget, err := h.veloRelPathForRequest(root, req.Path, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	snapshot := strings.TrimSpace(req.Snapshot)
	if !velowatch.ValidSnapshotID(snapshot) {
		writeError(w, http.StatusBadRequest, "invalid snapshot id")
		return
	}
	if req.CurrentHash == "" {
		writeError(w, http.StatusBadRequest, "current_hash is required")
		return
	}
	hunk := req.VeloChunkRange
	if hunk.OldStart < 0 || hunk.OldEnd < hunk.OldStart || hunk.NewStart < 0 || hunk.NewEnd < hunk.NewStart {
		writeError(w, http.StatusBadRequest, "invalid chunk line range")
		return
	}
	mu := h.saveLockFor(lockTarget)
	mu.Lock()
	defer mu.Unlock()
	if err := h.velo.RestoreChunk(r.Context(), root, rel, snapshot, req.CurrentHash, hunk); err != nil {
		writeVeloHistoryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"restored": true})
}
