package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// FileSearchStreamDone is the terminal frame of the search stream. Total is
// the number of matches streamed; Capped reports that the scan stopped early
// at the result cap (more matches exist but were not scanned).
type FileSearchStreamDone struct {
	Total     int  `json:"total"`
	Capped    bool `json:"capped"`
	Truncated bool `json:"truncated"`
}

// searchStreamError is the `error` frame of the search stream. Code is set only
// for failures the client can act on (see remoteRipgrepMissingError); every
// other failure is reported through the server Logs tab alone.
type searchStreamError struct {
	Error string `json:"error"`
	Code  string `json:"code,omitempty"`
}

// HandleFileSearchStream is the streaming variant of HandleFileSearch. Query params are identical
// (q/query, path, exts, ignore/exclude, regex/match, caseSensitive/case, wholeWord, includeIgnored — see HandleFileSearch),
// but `limit` semantic differs: here it is a total-result cap (default maxSearchResults) rather than a page size.
// The handler emits one `result` SSE frame per batch of matches as they are found, followed by a single `done` frame
// with the run metadata. Unlike the paginated endpoint it never waits for the whole tree walk: the first batch lands
// as soon as searchStreamBatchSize matches accumulate (or searchStreamBatchInterval elapses), then progress frames keep
// flowing until the scan finishes.
//
// Frames are `event: result\ndata: {"results":[...]}` / `event: done\ndata:
// {"total":N,"capped":bool}`. A client that disconnects mid-walk (request
// context cancelled, or a frame write failing once the connection closed)
// aborts the scan quietly — no trailing done is emitted.
func (h *Handler) HandleFileSearchStream(w http.ResponseWriter, r *http.Request) {
	// Remote project (?host=): serve the same SSE frames from a remote ripgrep
	// run that streams its matches as they arrive.
	if hostParam(r) != "" {
		h.remoteFileSearchStream(w, r)
		return
	}
	p, err := h.parseSearchParams(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeFrame, ok := startSearchStream(w)
	if !ok {
		return
	}
	if len(p.keywords) == 0 {
		_ = writeFrame("done", FileSearchStreamDone{Total: 0})
		return
	}

	ctx := r.Context()
	batcher := newSearchResultBatcher(writeFrame)
	total, capped, abortErr := searchFiles(ctx, p, searchStreamLimit(r), batcher.add)

	// Client disconnected mid-walk (flush failure or cancellation): stop
	// quietly — a premature done frame would look like a complete search.
	if abortErr != nil || ctx.Err() != nil {
		return
	}
	// Final partial batch, then the terminal frame.
	if err := batcher.flush(); err != nil {
		return
	}
	_ = writeFrame("done", FileSearchStreamDone{Total: total, Capped: capped, Truncated: capped})
}

// searchStreamLimit reads the stream's `limit` param: a total-result cap that
// defaults to, and never exceeds, maxSearchResults.
func searchStreamLimit(r *http.Request) int {
	maxTotal := maxSearchResults
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 && v <= maxSearchResults {
			maxTotal = v
		}
	}
	return maxTotal
}

// startSearchStream switches the response to SSE, flushes the handshake
// comment so the client's fetch() resolves and it can render "searching…"
// before the first result lands, and returns the frame writer. Frame writes
// fail once the connection is closed, which is how a dead client is detected
// (Flush has no error return). ok is false when the response cannot stream or
// the client is already gone; the caller then returns without a done frame.
func startSearchStream(w http.ResponseWriter) (writeFrame func(event string, data interface{}) error, ok bool) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	// Tell buffering reverse proxies (nginx etc.) to pass chunks through
	// unmodified instead of buffering until the stream ends.
	w.Header().Set("X-Accel-Buffering", "no")

	flusher, isFlusher := w.(http.Flusher)
	if !isFlusher {
		writeError(w, http.StatusInternalServerError, "streaming not supported")
		return nil, false
	}
	// Comment frames are ignored by SSE parsers.
	if _, err := fmt.Fprintf(w, ": search started\n\n"); err != nil {
		return nil, false
	}
	flusher.Flush()

	writeFrame = func(event string, data interface{}) error {
		jsonData, err := json.Marshal(data)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, jsonData); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}
	return writeFrame, true
}

// searchResultBatcher groups matches into `result` frames. A batch is written
// once it reaches searchStreamBatchSize matches, or once
// searchStreamBatchInterval has elapsed since the previous write, so a slow
// search still produces regular progress frames. Shared by the local and
// remote stream handlers.
type searchResultBatcher struct {
	write     func(event string, data interface{}) error
	batch     []FileSearchResult
	lastFlush time.Time
}

func newSearchResultBatcher(write func(event string, data interface{}) error) *searchResultBatcher {
	return &searchResultBatcher{
		write:     write,
		batch:     make([]FileSearchResult, 0, searchStreamBatchSize),
		lastFlush: time.Now(),
	}
}

// add queues one match and writes the batch when it is due. An error from the
// frame writer is returned so the search can stop.
func (b *searchResultBatcher) add(res FileSearchResult) error {
	b.batch = append(b.batch, res)
	if len(b.batch) >= searchStreamBatchSize || time.Since(b.lastFlush) >= searchStreamBatchInterval {
		return b.flush()
	}
	return nil
}

// flush writes any queued matches as one `result` frame.
func (b *searchResultBatcher) flush() error {
	if len(b.batch) == 0 {
		return nil
	}
	if err := b.write("result", map[string]interface{}{"results": b.batch}); err != nil {
		return err
	}
	b.batch = b.batch[:0]
	b.lastFlush = time.Now()
	return nil
}
