// Package localhub fetches local model files from Hugging Face and verifies
// them. It is a library only: it starts no processes and serves no routes.
package localhub

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ErrUnauthorized is wrapped by every error for an HTTP 401 or 403 response.
var ErrUnauthorized = errors.New("unauthorized")

// ErrRateLimited is wrapped by every error for an HTTP 429 response.
var ErrRateLimited = errors.New("rate limited")

// DownloadSpec describes one file to fetch.
type DownloadSpec struct {
	URL    string
	Dest   string      // final absolute path
	SHA256 string      // lowercase hex; empty = no hash check
	Header http.Header // extra request headers (e.g. Authorization)
}

const (
	partSuffix    = ".part"
	etagSuffix    = ".part.etag"
	progressEvery = 250 * time.Millisecond
	copyBufSize   = 64 << 10
)

var (
	sha256Re       = regexp.MustCompile(`^[0-9a-f]{64}$`)
	contentRangeRe = regexp.MustCompile(`^bytes (\d+)-(\d+)/(\d+|\*)$`)
	unsatisfiedRe  = regexp.MustCompile(`^bytes \*/(\d+)$`)
)

// statusError is an unexpected HTTP status. It never carries header values.
type statusError struct {
	host string
	code int
}

func (e *statusError) Error() string {
	return fmt.Sprintf("localhub: %s returned HTTP %d", e.host, e.code)
}

func (e *statusError) Unwrap() error {
	switch e.code {
	case http.StatusUnauthorized, http.StatusForbidden:
		return ErrUnauthorized
	case http.StatusTooManyRequests:
		return ErrRateLimited
	}
	return nil
}

// partPaths names the two sidecar files of an in-progress download.
type partPaths struct {
	part string // Dest + ".part"
	etag string // Dest + ".part.etag"
}

// Download fetches spec.URL into spec.Dest, resuming a previous partial
// download when one exists. An existing Dest is never overwritten: with a hash
// it is verified, without one it is accepted as-is.
//
// progress, when non-nil, is called about four times a second and once more
// when the file is complete. total is 0 when the size is unknown.
//
// On cancellation or a network error the .part and .part.etag files are kept
// so that a later call resumes. There are no retries.
func Download(ctx context.Context, client *http.Client, spec DownloadSpec, progress func(done, total int64)) error {
	if err := validateSpec(spec); err != nil {
		return err
	}
	if client == nil {
		client = http.DefaultClient
	}
	handled, err := existingDest(spec)
	if err != nil || handled {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(spec.Dest), 0o755); err != nil {
		return fmt.Errorf("localhub: create directory: %w", err)
	}
	p := partPaths{part: spec.Dest + partSuffix, etag: spec.Dest + etagSuffix}

	offset, ifRange, err := prepareResume(p)
	if err != nil {
		return err
	}
	u, err := url.Parse(spec.URL) // already validated
	if err != nil {
		return errors.New("localhub: download URL must be an absolute http(s) URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, spec.URL, nil)
	if err != nil {
		return fmt.Errorf("localhub: build request: %w", err)
	}
	for k, vs := range spec.Header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if offset > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(offset, 10)+"-")
		req.Header.Set("If-Range", ifRange)
	}

	resp, err := client.Do(req)
	if err != nil {
		return requestError(ctx, u, err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		// The server sent the whole file: start over, whatever the part held.
		if resp.ContentLength < 0 && spec.SHA256 == "" {
			// Neither a length nor a hash can tell a complete file from a truncated
			// one, so refuse before any bytes are written.
			log.Printf("localhub: %s: response has no Content-Length and no SHA256 is pinned; refusing the download", filepath.Base(spec.Dest))
			return errors.New("localhub: download has no Content-Length and no SHA256 to verify it; refusing a possibly truncated file")
		}
		if err := setETag(p.etag, resp.Header.Get("ETag")); err != nil {
			return err
		}
		return receive(ctx, resp.Body, spec, p, 0, true, knownLength(resp.ContentLength), progress)
	case http.StatusPartialContent:
		start, total, err := partialRange(resp, offset)
		if err != nil {
			return err
		}
		if offset == 0 {
			if err := setETag(p.etag, resp.Header.Get("ETag")); err != nil {
				return err
			}
		}
		return receive(ctx, resp.Body, spec, p, start, start == 0, total, progress)
	case http.StatusRequestedRangeNotSatisfiable:
		return finishUnsatisfiable(resp, u, spec, p, offset, progress)
	default:
		return &statusError{host: u.Host, code: resp.StatusCode}
	}
}

func validateSpec(spec DownloadSpec) error {
	u, err := url.Parse(spec.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("localhub: download URL must be an absolute http(s) URL")
	}
	if !filepath.IsAbs(spec.Dest) {
		return errors.New("localhub: download destination must be an absolute path")
	}
	if spec.SHA256 != "" && !sha256Re.MatchString(spec.SHA256) {
		return errors.New("localhub: SHA256 must be 64 lowercase hex characters")
	}
	return nil
}

// existingDest handles a Dest that is already on disk. It reports handled=true
// when the call is finished. A mismatch is an error and the file is left alone.
func existingDest(spec DownloadSpec) (handled bool, err error) {
	fi, err := os.Stat(spec.Dest)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("localhub: stat destination: %w", err)
	}
	if fi.IsDir() {
		return true, fmt.Errorf("localhub: destination %s is a directory", filepath.Base(spec.Dest))
	}
	if spec.SHA256 == "" {
		return true, nil
	}
	got, err := hashFile(spec.Dest)
	if err != nil {
		return true, err
	}
	if got != spec.SHA256 {
		return true, fmt.Errorf("localhub: existing %s has sha256 %s, want %s; left unchanged",
			filepath.Base(spec.Dest), got, spec.SHA256)
	}
	return true, nil
}

// prepareResume decides whether the existing part can be continued. It returns
// the byte offset to resume from (0 = start over) and the saved ETag.
func prepareResume(p partPaths) (int64, string, error) {
	raw, err := os.ReadFile(p.etag)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, "", fmt.Errorf("localhub: read etag: %w", err)
	}
	etag := strings.TrimSpace(string(raw))

	fi, err := os.Stat(p.part)
	if errors.Is(err, fs.ErrNotExist) {
		// No part: any etag file is stale.
		return 0, "", removeIfExists(p.etag)
	}
	if err != nil {
		return 0, "", fmt.Errorf("localhub: stat partial file: %w", err)
	}
	if etag == "" || fi.Size() == 0 {
		// Without an ETag the part cannot be validated against the server.
		if err := errors.Join(removeIfExists(p.part), removeIfExists(p.etag)); err != nil {
			return 0, "", err
		}
		return 0, "", nil
	}
	return fi.Size(), etag, nil
}

// partialRange validates a 206 response and returns the start offset and the
// total size (0 when unknown).
func partialRange(resp *http.Response, offset int64) (start, total int64, err error) {
	m := contentRangeRe.FindStringSubmatch(resp.Header.Get("Content-Range"))
	if m == nil {
		return 0, 0, fmt.Errorf("localhub: %s sent 206 without a usable Content-Range", resp.Request.URL.Host)
	}
	start, err = strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return 0, 0, fmt.Errorf("localhub: malformed Content-Range start: %w", err)
	}
	if start != offset {
		return 0, 0, fmt.Errorf("localhub: server resumed at byte %d, expected %d", start, offset)
	}
	switch {
	case m[3] != "*":
		total, err = strconv.ParseInt(m[3], 10, 64)
		if err != nil {
			return 0, 0, fmt.Errorf("localhub: malformed Content-Range total: %w", err)
		}
	case resp.ContentLength >= 0:
		total = start + resp.ContentLength
	}
	return start, total, nil
}

// finishUnsatisfiable handles a 416. Only a part that is exactly the remote size
// is kept, and it still goes through hash verification; anything else is
// discarded.
func finishUnsatisfiable(resp *http.Response, u *url.URL, spec DownloadSpec, p partPaths, offset int64, progress func(int64, int64)) error {
	if offset == 0 {
		return fmt.Errorf("localhub: %s returned HTTP 416 to an unranged request", u.Host)
	}
	if m := unsatisfiedRe.FindStringSubmatch(resp.Header.Get("Content-Range")); m != nil {
		if total, perr := strconv.ParseInt(m[1], 10, 64); perr == nil && total == offset {
			return finalize(spec, p, offset, total, progress)
		}
	}
	if err := errors.Join(removeIfExists(p.part), removeIfExists(p.etag)); err != nil {
		return err
	}
	return fmt.Errorf("localhub: partial file for %s does not match the remote size; discarded",
		filepath.Base(spec.Dest))
}

// setETag records the server's ETag for resumption. An empty ETag removes the
// saved one, because a later resume could not be validated.
func setETag(path, etag string) error {
	if etag == "" {
		return removeIfExists(path)
	}
	if err := os.WriteFile(path, []byte(etag), 0o600); err != nil {
		return fmt.Errorf("localhub: write etag: %w", err)
	}
	return nil
}

// receive streams the response body into the part file. A truncating receive
// starts at byte 0; otherwise it writes from start.
func receive(ctx context.Context, body io.Reader, spec DownloadSpec, p partPaths, start int64, truncate bool, total int64, progress func(int64, int64)) error {
	flags := os.O_CREATE | os.O_WRONLY
	if truncate {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(p.part, flags, 0o644)
	if err != nil {
		return fmt.Errorf("localhub: open partial file: %w", err)
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		_ = f.Close()
		return fmt.Errorf("localhub: seek partial file: %w", err)
	}
	done, copyErr := copyBody(ctx, f, body, start, total, progress)
	if copyErr != nil {
		_ = f.Close()
		return interrupted(ctx, done, copyErr)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("localhub: sync partial file: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("localhub: close partial file: %w", err)
	}
	if total > 0 && done != total {
		return fmt.Errorf("localhub: received %d of %d bytes for %s; partial file kept for resume",
			done, total, filepath.Base(spec.Dest))
	}
	return finalize(spec, p, done, total, progress)
}

// copyBody copies src to dst and reports progress. It returns the absolute
// offset reached, starting from done.
func copyBody(ctx context.Context, dst io.Writer, src io.Reader, done, total int64, progress func(int64, int64)) (int64, error) {
	buf := make([]byte, copyBufSize)
	var last time.Time // zero, so the first chunk reports immediately
	for {
		if err := ctx.Err(); err != nil {
			return done, err
		}
		n, rerr := src.Read(buf)
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return done, werr
			}
			done += int64(n)
			if progress != nil && time.Since(last) >= progressEvery {
				progress(done, total)
				last = time.Now()
			}
		}
		if rerr == io.EOF {
			return done, nil
		}
		if rerr != nil {
			return done, rerr
		}
	}
}

// finalize verifies the complete part, moves it to Dest and reports the end.
// A hash mismatch discards the part.
func finalize(spec DownloadSpec, p partPaths, size, total int64, progress func(int64, int64)) error {
	if spec.SHA256 != "" {
		got, err := hashFile(p.part)
		if err != nil {
			return err
		}
		if got != spec.SHA256 {
			rmErr := errors.Join(removeIfExists(p.part), removeIfExists(p.etag))
			return errors.Join(fmt.Errorf("localhub: sha256 mismatch for %s: want %s, got %s; partial file discarded",
				filepath.Base(spec.Dest), spec.SHA256, got), rmErr)
		}
	}
	if err := os.Rename(p.part, spec.Dest); err != nil {
		return fmt.Errorf("localhub: move download into place: %w", err)
	}
	if err := removeIfExists(p.etag); err != nil {
		log.Printf("localhub: could not remove stale etag file for %s: %v", filepath.Base(spec.Dest), err)
	}
	if progress != nil {
		progress(size, total)
	}
	return nil
}

func interrupted(ctx context.Context, done int64, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		err = ctxErr
	}
	return fmt.Errorf("localhub: download interrupted after %d bytes (partial file kept for resume): %w", done, err)
}

// requestError reports a transport failure without the URL, which may carry
// query-string credentials.
func requestError(ctx context.Context, u *url.URL, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return fmt.Errorf("localhub: request to %s cancelled: %w", u.Host, ctxErr)
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return fmt.Errorf("localhub: request to %s failed: %w", u.Host, err)
}

func knownLength(n int64) int64 {
	if n < 0 {
		return 0
	}
	return n
}

func removeIfExists(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("localhub: open %s for hashing: %w", filepath.Base(path), err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("localhub: hash %s: %w", filepath.Base(path), err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
