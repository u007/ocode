package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/u007/ocode/internal/remote"
)

// remoteFileRangeIdleTimeout is the silence bound for a streamed range read,
// armed once bytes are out: a stall this long cancels the exec. A var so a test
// can shorten it.
var remoteFileRangeIdleTimeout = 20 * time.Second

// wantsRemoteFileRange reports whether a remote GET asked for the streamed,
// resumable mode. The presence of the offset parameter selects it, so an empty
// `offset=` is a 400 rather than a silent fall back to the JSON response.
func wantsRemoteFileRange(r *http.Request) bool {
	return r.URL.Query().Has("offset")
}

// serveRemoteFileRange answers the resumable GET for one remote regular file:
// the bytes from offset to the end, under the headers of the endpoint contract.
// abs must already be resolved and contained. previewCap > 0 applies the raw
// preview size cap (0 means no cap).
func serveRemoteFileRange(w http.ResponseWriter, r *http.Request, rw remoteWork, abs, contentType string, previewCap int64) {
	q := r.URL.Query()
	offset, err := strconv.ParseInt(q.Get("offset"), 10, 64)
	if err != nil || offset < 0 {
		writeError(w, http.StatusBadRequest, "offset must be a non-negative integer")
		return
	}
	size, version, found, err := remoteFileVersion(r.Context(), rw, abs)
	if err != nil {
		if errors.Is(err, errRemoteIsDir) {
			writeError(w, http.StatusBadRequest, "path is a directory")
			return
		}
		writeRemoteDownloadError(w, err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}
	if previewCap > 0 && size > previewCap {
		writeError(w, http.StatusBadRequest, "file exceeds the "+strconv.Itoa(int(previewCap>>20))+" MiB preview limit")
		return
	}
	if want := q.Get("version"); want != "" && want != version {
		writeError(w, http.StatusConflict, "file changed on the remote host")
		return
	}
	if offset > size {
		writeError(w, http.StatusBadRequest, "offset is past the end of the file")
		return
	}

	sink := &remoteRangeStream{
		w:           w,
		contentType: contentType,
		size:        size,
		version:     version,
		length:      size - offset,
	}
	if sink.length == 0 {
		// Nothing to read: the success headers and an empty body, no exec.
		sink.start()
		return
	}
	cmd, err := remote.ExecCommand(rw.Target, fmt.Sprintf("tail -c +%d %s | head -c %d",
		offset+1, remote.ShellQuotePath(abs), sink.length))
	if err != nil {
		writeRemoteDownloadError(w, &remoteTransportError{msg: err.Error()})
		return
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := runIdleBounded(r.Context(), rw.Target, cmd, sink, remoteFileRangeIdleTimeout); err != nil {
		if !sink.started {
			if !isRemoteTransportError(err) && strings.TrimSpace(stderr.String()) != "" {
				err = errors.New(strings.TrimSpace(stderr.String()))
			}
			writeRemoteDownloadError(w, err)
			return
		}
		// Headers are out, so the status is committed; the short body is what
		// tells the client, which resumes from the bytes it has.
		slog.Warn("remote file range: stream failed mid-transfer", "host", rw.Target.String(), "path", abs,
			"offset", offset, "sent", sink.written, "length", sink.length, "err", err)
		return
	}
	// tail|head exits with head's status, so a tail that could not read the file
	// still succeeds with nothing written. Its message on stderr is the only sign.
	if sink.written == 0 && strings.TrimSpace(stderr.String()) != "" {
		writeRemoteDownloadError(w, errors.New(strings.TrimSpace(stderr.String())))
		return
	}
	sink.start()
	if sink.written != sink.length {
		// tail|head exits 0 even when the file shrank under it.
		slog.Warn("remote file range: short transfer", "host", rw.Target.String(), "path", abs,
			"offset", offset, "sent", sink.written, "length", sink.length)
	}
}

// remoteRangeStream is the stdout sink for a range read. Headers go out on the
// first byte (or on success, for an empty range), so a failure before any data
// is still a JSON error. It is deliberately not fsDownloadStream: the range
// contract keeps the caller's content type and sends no Content-Disposition.
type remoteRangeStream struct {
	w           http.ResponseWriter
	contentType string
	size        int64
	version     string
	length      int64
	started     bool
	written     int64
}

func (s *remoteRangeStream) start() {
	if s.started {
		return
	}
	s.started = true
	h := s.w.Header()
	h.Set("Content-Type", s.contentType)
	h.Set("Content-Length", strconv.FormatInt(s.length, 10))
	h.Set("X-File-Size", strconv.FormatInt(s.size, 10))
	h.Set("X-File-Version", s.version)
	h.Set("Cache-Control", "no-store")
	// The gzip middleware would compress a text/* preview and drop Content-Length,
	// which breaks the exact-length resume contract. It skips any response that
	// already names a content coding, and identity is the coding that means none.
	h.Set("Content-Encoding", "identity")
	s.w.WriteHeader(http.StatusOK)
}

func (s *remoteRangeStream) Write(p []byte) (int, error) {
	s.start()
	n, err := s.w.Write(p)
	s.written += int64(n)
	return n, err
}

// remoteFileVersion stats a remote path in one exec: its byte size, and the
// version string "<size>-<mtime seconds>" that X-File-Version carries. GNU stat
// is tried first; BSD/macOS stat rejects -c and falls back to -f. found=false
// means the path is missing; a directory is errRemoteIsDir.
func remoteFileVersion(ctx context.Context, rw remoteWork, path string) (int64, string, bool, error) {
	q := remote.ShellQuotePath(path)
	out, err := remoteRun(ctx, rw, "if [ -d "+q+" ]; then echo DIR; exit 0; fi; "+
		"if [ ! -f "+q+" ]; then echo MISSING; exit 0; fi; "+
		"stat -L -c '%s-%Y' "+q+" 2>/dev/null || stat -L -f '%z-%m' "+q)
	if err != nil {
		return 0, "", false, err
	}
	trimmed := strings.TrimSpace(out)
	switch trimmed {
	case "DIR":
		return 0, "", false, errRemoteIsDir
	case "MISSING":
		return 0, "", false, nil
	}
	// The size never contains "-", so the part before the first "-" is it.
	sizeField, _, ok := strings.Cut(trimmed, "-")
	size, perr := strconv.ParseInt(sizeField, 10, 64)
	if !ok || perr != nil || size < 0 {
		return 0, "", false, fmt.Errorf("remote read failed: unexpected stat output %q", trimmed)
	}
	return size, trimmed, true, nil
}
