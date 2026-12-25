package server

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/u007/ocode/internal/remote"
)

// fsArchiveMaxBytes caps the uncompressed bytes collected into one local
// archive. 2 GiB matches fsDownloadMaxBytes and the desktop save cap. A var so
// a test can lower it.
var fsArchiveMaxBytes int64 = 2 << 30

// fsArchiveRemoteMaxBytes caps the archive streamed back from a remote host;
// 100 MiB mirrors fsDownloadRemoteMaxBytes.
var fsArchiveRemoteMaxBytes int64 = 100 << 20

var errArchiveTooLarge = errors.New("selection is too large to archive")

// HandleFSArchive bundles one or more project files/folders into a single zip
// or tgz and streams it as an attachment. The archive is written to a temp
// file first so the response has an exact Content-Length and no partial
// archive is ever sent for a failed selection.
func (h *Handler) HandleFSArchive(w http.ResponseWriter, r *http.Request) {
	format := r.URL.Query().Get("format")
	if format != "zip" && format != "tgz" {
		writeError(w, http.StatusBadRequest, `format must be "zip" or "tgz"`)
		return
	}
	paths := r.URL.Query()["path"]
	if len(paths) == 0 {
		writeError(w, http.StatusBadRequest, "no paths provided")
		return
	}
	if host := hostParam(r); host != "" {
		h.fsArchiveRemote(w, r, host, format, paths)
		return
	}
	h.fsArchiveLocal(w, r, format, paths)
}

type localArchiveSelection struct {
	realDir  string
	absByRel map[string]string
	rels     []string
	common   string
}

func resolveLocalArchiveSelection(dir string, paths []string) (localArchiveSelection, int, error) {
	realDir := dir
	if rd, err := filepath.EvalSymlinks(dir); err == nil {
		realDir = rd
	}
	absByRel := make(map[string]string, len(paths))
	rels := make([]string, 0, len(paths))
	for _, p := range paths {
		resolved, err := resolveFSPath(dir, p, "read")
		if err != nil {
			return localArchiveSelection{}, http.StatusBadRequest, err
		}
		realResolved := resolved
		if rr, err := filepath.EvalSymlinks(resolved); err == nil {
			realResolved = rr
		}
		rel, err := filepath.Rel(realDir, realResolved)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return localArchiveSelection{}, http.StatusBadRequest, errors.New("path is outside the project root")
		}
		rel = filepath.ToSlash(rel)
		info, err := os.Lstat(resolved)
		if err != nil {
			return localArchiveSelection{}, http.StatusInternalServerError, errors.New("failed to stat path: " + err.Error())
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return localArchiveSelection{}, http.StatusBadRequest, errors.New("cannot archive symlinks")
		}
		if !info.Mode().IsRegular() && !info.IsDir() {
			return localArchiveSelection{}, http.StatusBadRequest, errors.New("only regular files and folders can be archived")
		}
		rels = append(rels, rel)
		absByRel[rel] = resolved
	}
	rels = pruneNestedPaths(rels)
	return localArchiveSelection{
		realDir:  realDir,
		absByRel: absByRel,
		rels:     rels,
		common:   commonDirOfRels(rels),
	}, 0, nil
}

func (h *Handler) fsArchiveLocal(w http.ResponseWriter, r *http.Request, format string, paths []string) {
	dir, ok := h.fileMutationDir(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown project")
		return
	}
	sel, status, err := resolveLocalArchiveSelection(dir, paths)
	if err != nil {
		writeError(w, status, err.Error())
		return
	}
	absByRel, rels, common := sel.absByRel, sel.rels, sel.common
	name := archiveFilename(rels, format)

	tmp, err := os.CreateTemp("", "ocode-archive-*."+format)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create archive: "+err.Error())
		return
	}
	tmpPath := tmp.Name()
	defer cleanupTempArchive(tmp, tmpPath)

	if err := writeLocalArchive(r.Context(), tmp, format, absByRel, rels, common, fsArchiveMaxBytes); err != nil {
		if errors.Is(err, errArchiveTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "selection is too large to archive")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to create archive: "+err.Error())
		return
	}
	serveTempArchive(w, tmp, name)
}

// ctxReader stops an in-progress file copy when the request is cancelled.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func writeLocalArchive(ctx context.Context, out *os.File, format string, absByRel map[string]string, rels []string, common string, maxBytes int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var (
		sink   archiveSink
		finish func() error
	)
	if format == "zip" {
		zw := zip.NewWriter(out)
		sink = &zipSink{w: zw}
		finish = zw.Close
	} else {
		gz := gzip.NewWriter(out)
		tw := tar.NewWriter(gz)
		sink = &tgzSink{gz: gz, tw: tw}
		finish = func() error {
			if err := tw.Close(); err != nil {
				return err
			}
			return gz.Close()
		}
	}
	var total int64
	for _, rel := range rels {
		if err := ctx.Err(); err != nil {
			return err
		}
		abs := absByRel[rel]
		topName := archiveEntryName(common, rel)
		walkErr := filepath.WalkDir(abs, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			sub, err := filepath.Rel(abs, p)
			if err != nil {
				return err
			}
			entryName := topName
			if sub != "." {
				entryName = path.Join(topName, filepath.ToSlash(sub))
			}
			if d.Name() == ".git" && p != abs {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return nil
			}
			if d.IsDir() {
				return sink.addDir(entryName, info)
			}
			if !info.Mode().IsRegular() {
				return nil
			}
			if info.Size() > maxBytes-total {
				return errArchiveTooLarge
			}
			total += info.Size()
			f, err := os.Open(p)
			if err != nil {
				return err
			}
			addErr := sink.addFile(entryName, info, ctxReader{ctx: ctx, r: f})
			if closeErr := f.Close(); closeErr != nil {
				slog.Warn("fs archive: close file failed", "path", p, "err", closeErr)
				if addErr == nil {
					addErr = closeErr
				}
			}
			return addErr
		})
		if walkErr != nil {
			return walkErr
		}
	}
	return finish()
}

// archiveSink writes directory and file entries into a zip or tar.gz stream.
type archiveSink interface {
	addDir(name string, info os.FileInfo) error
	addFile(name string, info os.FileInfo, r io.Reader) error
}

type zipSink struct{ w *zip.Writer }

func (s *zipSink) addDir(name string, info os.FileInfo) error {
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	hdr.Name = name + "/"
	hdr.Method = zip.Store
	_, err = s.w.CreateHeader(hdr)
	return err
}

func (s *zipSink) addFile(name string, info os.FileInfo, r io.Reader) error {
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	hdr.Name = name
	hdr.Method = zip.Deflate
	w, err := s.w.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = io.CopyN(w, r, info.Size())
	return err
}

type tgzSink struct {
	gz *gzip.Writer
	tw *tar.Writer
}

func (s *tgzSink) addDir(name string, info os.FileInfo) error {
	hdr, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return err
	}
	hdr.Name = name + "/"
	return s.tw.WriteHeader(hdr)
}

func (s *tgzSink) addFile(name string, info os.FileInfo, r io.Reader) error {
	hdr, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return err
	}
	hdr.Name = name
	if err := s.tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err = io.CopyN(s.tw, r, info.Size())
	return err
}

type remoteArchiveSelection struct {
	rw      remoteWork
	rels    []string
	common  string
	entries []string
	dirAbs  string
	quoted  []string
}

func (h *Handler) resolveRemoteArchiveSelection(w http.ResponseWriter, r *http.Request, host string, paths []string, mutation bool) (remoteArchiveSelection, bool) {
	var (
		rw  remoteWork
		err error
	)
	if mutation {
		rw, err = h.remoteFileMutationWorkFor(r.Context(), host, r.URL.Query().Get("project"))
	} else {
		rw, err = h.remoteFileWorkFor(host, r.URL.Query().Get("project"))
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return remoteArchiveSelection{}, false
	}
	rels := make([]string, 0, len(paths))
	for _, p := range paths {
		_, rel, ok := h.remoteTargetOf(w, rw, p, "read")
		if !ok {
			return remoteArchiveSelection{}, false
		}
		rels = append(rels, rel)
	}
	rels = pruneNestedPaths(rels)
	common := commonDirOfRels(rels)
	entries := make([]string, 0, len(rels))
	quoted := make([]string, 0, len(rels))
	for _, rel := range rels {
		entry := archiveEntryName(common, rel)
		entries = append(entries, entry)
		quoted = append(quoted, remote.ShellQuote(entry))
	}
	dirAbs := rw.Path
	if common != "" {
		dirAbs = remoteAbsJoin(rw.Path, common)
	}
	return remoteArchiveSelection{rw: rw, rels: rels, common: common, entries: entries, dirAbs: dirAbs, quoted: quoted}, true
}

func (h *Handler) fsArchiveRemote(w http.ResponseWriter, r *http.Request, host, format string, paths []string) {
	sel, ok := h.resolveRemoteArchiveSelection(w, r, host, paths, false)
	if !ok {
		return
	}
	rw, rels, dirAbs, quotedEntries := sel.rw, sel.rels, sel.dirAbs, sel.quoted
	name := archiveFilename(rels, format)
	var command string
	if format == "tgz" {
		command = "tar -czf - --exclude=.git -C " + remote.ShellQuotePath(dirAbs) + " -- " + strings.Join(quotedEntries, " ")
	} else {
		command = "command -v zip >/dev/null 2>&1 || { echo OC_ZIP_MISSING >&2; exit 127; }; cd " + remote.ShellQuotePath(dirAbs) + " && exec zip -q -r -y -x '*/.git/*' @ - " + zipEntryArgs(sel.entries)
	}
	cmd, err := remote.ExecCommand(rw.Target, command)
	if err != nil {
		writeRemoteDownloadError(w, &remoteTransportError{msg: err.Error()})
		return
	}
	tmp, err := os.CreateTemp("", "ocode-archive-*."+format)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create archive: "+err.Error())
		return
	}
	tmpPath := tmp.Name()
	defer cleanupTempArchive(tmp, tmpPath)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	idle := time.AfterFunc(fsDownloadIdleTimeout, cancel)
	defer idle.Stop()
	stream := &archiveStreamWriter{
		w:       tmp,
		max:     fsArchiveRemoteMaxBytes,
		onBytes: func() { idle.Reset(fsDownloadIdleTimeout) },
		onOver:  cancel,
	}
	var stderr bytes.Buffer
	cmd.Stdout = stream
	cmd.Stderr = &stderr
	runErr := runBounded(ctx, rw.Target, cmd, fsDownloadOverallTimeout, remoteExecLongRunning)
	if runErr != nil || stream.err != nil {
		if stream.err != nil && errors.Is(stream.err, errArchiveTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "selection is too large to archive from a remote project")
			return
		}
		if stream.err != nil {
			writeError(w, http.StatusInternalServerError, "failed to create archive: "+stream.err.Error())
			return
		}
		stderrText := strings.TrimSpace(stderr.String())
		if format == "zip" && strings.Contains(stderrText, "OC_ZIP_MISSING") {
			writeError(w, http.StatusInternalServerError, "zip is not installed on the remote host; use tgz instead")
			return
		}
		if !isRemoteTransportError(runErr) && stderrText != "" {
			runErr = errors.New(stderrText)
		}
		writeRemoteDownloadError(w, runErr)
		return
	}
	serveTempArchive(w, tmp, name)
}

// archiveStreamWriter writes a remote archive into the temp file, enforcing
// the byte cap and the idle timer as bytes arrive.
type archiveStreamWriter struct {
	w       io.Writer
	max     int64
	written int64
	err     error
	onBytes func()
	onOver  func()
}

func (a *archiveStreamWriter) Write(p []byte) (int, error) {
	if a.max > 0 && a.written+int64(len(p)) > a.max {
		a.err = errArchiveTooLarge
		if a.onOver != nil {
			a.onOver()
		}
		return 0, errArchiveTooLarge
	}
	n, err := a.w.Write(p)
	a.written += int64(n)
	if a.onBytes != nil {
		a.onBytes()
	}
	if err != nil && a.err == nil {
		a.err = err
	}
	return n, err
}

func serveTempArchive(w http.ResponseWriter, tmp *os.File, name string) {
	info, err := tmp.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to stat archive: "+err.Error())
		return
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read archive: "+err.Error())
		return
	}
	writeDownloadHeaders(w, name, info.Size())
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, tmp); err != nil {
		slog.Warn("fs archive: stream failed", "name", name, "err", err)
	}
}

func cleanupTempArchive(tmp *os.File, path string) {
	if err := tmp.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		slog.Warn("fs archive: close temp file failed", "path", path, "err", err)
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		slog.Warn("fs archive: remove temp file failed", "path", path, "err", err)
	}
}

type fsCompressRequest struct {
	Paths  []string `json:"paths"`
	Format string   `json:"format"`
}

// HandleFSCompress writes an archive of the selected files/folders into the
// project next to the selection, mirroring the download archive format.
func (h *Handler) HandleFSCompress(w http.ResponseWriter, r *http.Request) {
	var req fsCompressRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Format != "zip" && req.Format != "tgz" {
		writeError(w, http.StatusBadRequest, `format must be "zip" or "tgz"`)
		return
	}
	if len(req.Paths) == 0 {
		writeError(w, http.StatusBadRequest, "no paths provided")
		return
	}
	if host := hostParam(r); host != "" {
		h.fsCompressRemote(w, r, host, req)
		return
	}
	h.fsCompressLocal(w, r, req)
}

func (h *Handler) fsCompressLocal(w http.ResponseWriter, r *http.Request, req fsCompressRequest) {
	dir, ok := h.fileMutationDir(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown project")
		return
	}
	sel, status, err := resolveLocalArchiveSelection(dir, req.Paths)
	if err != nil {
		writeError(w, status, err.Error())
		return
	}
	destDir := sel.realDir
	if sel.common != "" {
		destDir = filepath.Join(sel.realDir, filepath.FromSlash(sel.common))
	}
	info, err := os.Stat(destDir)
	if err != nil || !info.IsDir() {
		writeError(w, http.StatusBadRequest, "destination folder does not exist")
		return
	}
	name := compressFilename(sel.rels, req.Format)
	tmp, err := os.CreateTemp(destDir, ".ocode-archive-*.tmp")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create archive: "+err.Error())
		return
	}
	tmpPath := tmp.Name()
	removeTmp := func() {
		if rmErr := os.Remove(tmpPath); rmErr != nil && !os.IsNotExist(rmErr) {
			slog.Warn("fs compress: remove temp archive failed", "path", tmpPath, "err", rmErr)
		}
	}
	writeErr := writeLocalArchive(r.Context(), tmp, req.Format, sel.absByRel, sel.rels, sel.common, fsArchiveMaxBytes)
	if chmodErr := tmp.Chmod(0o644); chmodErr != nil && writeErr == nil {
		writeErr = chmodErr
	}
	closeErr := tmp.Close()
	if writeErr == nil {
		writeErr = closeErr
	}
	if writeErr != nil {
		removeTmp()
		if errors.Is(writeErr, errArchiveTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "selection is too large to archive")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to create archive: "+writeErr.Error())
		return
	}
	var targetPath string
	for attempt := 0; attempt < 16; attempt++ {
		cand := uniqueDest(destDir, name)
		f, openErr := os.OpenFile(cand, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if errors.Is(openErr, os.ErrExist) {
			continue
		}
		if openErr != nil {
			removeTmp()
			writeError(w, http.StatusInternalServerError, "failed to save archive: "+openErr.Error())
			return
		}
		if closeErr := f.Close(); closeErr != nil {
			removeTmp()
			_ = os.Remove(cand)
			writeError(w, http.StatusInternalServerError, "failed to save archive: "+closeErr.Error())
			return
		}
		if renameErr := os.Rename(tmpPath, cand); renameErr != nil {
			_ = os.Remove(cand)
			removeTmp()
			writeError(w, http.StatusInternalServerError, "failed to save archive: "+renameErr.Error())
			return
		}
		targetPath = cand
		break
	}
	if targetPath == "" {
		removeTmp()
		writeError(w, http.StatusConflict, "could not find a free file name")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "path": targetPath})
}

func (h *Handler) fsCompressRemote(w http.ResponseWriter, r *http.Request, host string, req fsCompressRequest) {
	sel, ok := h.resolveRemoteArchiveSelection(w, r, host, req.Paths, true)
	if !ok {
		return
	}
	rw := sel.rw
	command := remoteCompressScript(sel, req.Format, compressBaseName(sel.rels), fsArchiveRemoteMaxBytes)
	cmd, err := remote.ExecCommand(rw.Target, command)
	if err != nil {
		writeRemoteDownloadError(w, &remoteTransportError{msg: err.Error()})
		return
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := runBounded(r.Context(), rw.Target, cmd, fsDownloadOverallTimeout, remoteExecLongRunning)
	stderrText := strings.TrimSpace(stderr.String())
	if runErr != nil {
		if strings.Contains(stderrText, "OC_ZIP_MISSING") {
			writeError(w, http.StatusInternalServerError, "zip is not installed on the remote host; use tgz instead")
			return
		}
		if strings.Contains(stderrText, "OC_ARCHIVE_TOO_LARGE") {
			writeError(w, http.StatusRequestEntityTooLarge, "selection is too large to archive from a remote project")
			return
		}
		if strings.Contains(stderrText, "OC_ARCHIVE_NO_NAME") {
			writeError(w, http.StatusConflict, "could not find a free file name")
			return
		}
		if stderrText == "" {
			stderrText = strings.TrimSpace(stdout.String())
		}
		if !isRemoteTransportError(runErr) && stderrText != "" {
			runErr = errors.New(stderrText)
		}
		writeRemoteDownloadError(w, runErr)
		return
	}
	destAbs := ""
	for _, line := range strings.Split(stdout.String(), "\n") {
		if rest, matched := strings.CutPrefix(strings.TrimSpace(line), "OC_ARCHIVE="); matched {
			destAbs = rest
		}
	}
	if destAbs == "" {
		writeError(w, http.StatusInternalServerError, "remote archive was not created")
		return
	}
	clearRemoteGitStatusCache(rw.Target, rw.Path)
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "path": destAbs})
}

// remoteCompressScript writes the archive to a hidden temp file on the host,
// checks the size cap, then moves it onto a name reserved atomically with the
// shell noclobber flag, so an existing file is never overwritten or deleted.
func remoteCompressScript(sel remoteArchiveSelection, format, base string, maxBytes int64) string {
	entryArgs := strings.Join(sel.quoted, " ")
	var archiveCmd string
	if format == "tgz" {
		archiveCmd = "tar -czf \"$tmp\" --exclude=.git -C " + remote.ShellQuotePath(sel.dirAbs) + " -- " + entryArgs
	} else {
		archiveCmd = "cd " + remote.ShellQuotePath(sel.dirAbs) + " && zip -q -r -y -x '*/.git/*' @ \"$tmp\" " + zipEntryArgs(sel.entries)
	}
	prefix := ""
	if format == "zip" {
		prefix = "command -v zip >/dev/null 2>&1 || { echo OC_ZIP_MISSING >&2; exit 127; }; "
	}
	return prefix +
		"d=" + remote.ShellQuotePath(sel.dirAbs) + "; base=" + remote.ShellQuote(base) + "; ext=" + remote.ShellQuote(format) + "; " +
		"i=0; dest=; while [ \"$i\" -lt 100 ]; do " +
		"if [ \"$i\" -eq 0 ]; then cand=\"$d/$base.$ext\"; elif [ \"$i\" -eq 1 ]; then cand=\"$d/$base copy.$ext\"; else cand=\"$d/$base copy $i.$ext\"; fi; " +
		"if (set -C; : > \"$cand\") 2>/dev/null; then dest=\"$cand\"; break; fi; " +
		"i=$((i+1)); done; " +
		"[ -n \"$dest\" ] || { echo OC_ARCHIVE_NO_NAME >&2; exit 3; }; " +
		"tmp=\"$d/.ocode-archive.$$.tmp\"; " +
		"trap 'rm -f -- \"$tmp\" \"$dest\"' 0; " +
		"umask 022; " +
		archiveCmd + " || exit 1; " +
		"size=$(wc -c < \"$tmp\") || exit 1; " +
		fmt.Sprintf("[ \"$size\" -gt %d ] && { echo OC_ARCHIVE_TOO_LARGE >&2; exit 4; }; ", maxBytes) +
		"mv -f -- \"$tmp\" \"$dest\" || exit 1; " +
		"trap - 0; " +
		"printf 'OC_ARCHIVE=%s\\n' \"$dest\""
}

// zipEntryArgs prefixes every entry with ./ so Info-ZIP (which has no -- after
// the archive name) cannot read a leading-dash filename as an option; Zip
// strips the ./ prefix when storing names.
func zipEntryArgs(entries []string) string {
	quoted := make([]string, 0, len(entries))
	for _, entry := range entries {
		quoted = append(quoted, remote.ShellQuote("./"+entry))
	}
	return strings.Join(quoted, " ")
}

func compressBaseName(rels []string) string {
	base := "archive"
	if len(rels) == 1 {
		base = path.Base(rels[0])
	}
	if base == "" || base == "." || base == "/" {
		base = "archive"
	}
	return base
}

func compressFilename(rels []string, format string) string {
	return compressBaseName(rels) + "." + format
}

// pruneNestedPaths drops a selection entry that is already inside another
// selected directory, so nested picks never appear twice in the archive.
func pruneNestedPaths(rels []string) []string {
	sorted := append([]string(nil), rels...)
	sort.Strings(sorted)
	out := make([]string, 0, len(sorted))
	for _, rel := range sorted {
		if len(out) > 0 && out[len(out)-1] == rel {
			continue
		}
		nested := false
		for _, prev := range out {
			if strings.HasPrefix(rel, prev+"/") {
				nested = true
				break
			}
		}
		if !nested {
			out = append(out, rel)
		}
	}
	return out
}

func commonDirOfRels(rels []string) string {
	common := ""
	for i, rel := range rels {
		dir := path.Dir(rel)
		if dir == "." {
			dir = ""
		}
		if i == 0 {
			common = dir
			continue
		}
		common = commonPathDir(common, dir)
	}
	return common
}

func commonPathDir(a, b string) string {
	if a == "" || b == "" {
		return ""
	}
	ap := strings.Split(a, "/")
	bp := strings.Split(b, "/")
	n := len(ap)
	if len(bp) < n {
		n = len(bp)
	}
	i := 0
	for i < n && ap[i] == bp[i] {
		i++
	}
	return strings.Join(ap[:i], "/")
}

func archiveEntryName(common, rel string) string {
	if common == "" {
		return rel
	}
	return strings.TrimPrefix(rel, common+"/")
}

func archiveFilename(rels []string, format string) string {
	base := "archive"
	if len(rels) == 1 {
		base = path.Base(rels[0])
	} else if len(rels) > 1 {
		if common := commonDirOfRels(rels); common != "" {
			base = path.Base(common)
		}
	}
	if base == "" || base == "." || base == "/" {
		base = "archive"
	}
	return base + "." + format
}
