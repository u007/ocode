package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/discovery"
	"github.com/u007/ocode/internal/tool"
)

// ---- fake Hugging Face ------------------------------------------------------

type localHubFakeFile struct {
	content    []byte
	listSHA    string // listed sha256; "" means the real sha256 of content
	noSHA      bool   // list the file without an LFS oid
	stallOnce  bool   // the next full GET sends half the body, then blocks until the client goes away
	refuseWith int    // non-zero: every resolve request answers this status
}

// localHubFake serves the Hugging Face endpoints the Models backend calls.
type localHubFake struct {
	srv *httptest.Server

	mu            sync.Mutex
	repos         map[string]map[string]*localHubFakeFile // "owner/name" -> path -> file
	catalog       []map[string]any
	catalogStatus int            // non-zero: /api/models answers this status
	overview      map[string]int // owner -> status of its organization overview
	verified      map[string]bool
	ranges        []string // Range headers seen on resolve requests
	requests      int      // every request the fake answers, for "no network call" asserts
	stalled       chan struct{}
	// overviewHits counts overview requests per owner; overviewDelay holds each
	// one open, so concurrent lookups overlap and overviewPeak records the most
	// in flight at once.
	overviewHits  map[string]int
	overviewDelay time.Duration
	// overviewBlock holds each overview request until the client gives up.
	overviewBlock bool
	overviewLive  int
	overviewPeak  int
	// architectures maps repo -> GGUF architecture served by /api/models/{repo};
	// "" omits the gguf object.
	architectures map[string]string
}

func (f *localHubFake) overviewHitCount(owner string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.overviewHits[owner]
}

func (f *localHubFake) overviewPeakInFlight() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.overviewPeak
}

func newLocalHubFake(t *testing.T) *localHubFake {
	t.Helper()
	f := &localHubFake{
		repos:         map[string]map[string]*localHubFakeFile{},
		overview:      map[string]int{},
		verified:      map[string]bool{},
		stalled:       make(chan struct{}, 4),
		overviewHits:  map[string]int{},
		architectures: map[string]string{},
	}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *localHubFake) addRepo(repo string, files map[string]*localHubFakeFile) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.repos[repo] = files
}

func (f *localHubFake) requestCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests
}

func (f *localHubFake) rangesSeen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.ranges...)
}

func localHubSHA(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func (f *localHubFake) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests++
	f.mu.Unlock()
	p := r.URL.Path
	switch {
	case p == "/api/models":
		f.mu.Lock()
		status, items := f.catalogStatus, f.catalog
		f.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		writeLocalHubFakeJSON(w, items)
	case strings.HasPrefix(p, "/api/organizations/") && strings.HasSuffix(p, "/overview"):
		owner := strings.TrimSuffix(strings.TrimPrefix(p, "/api/organizations/"), "/overview")
		f.mu.Lock()
		status, ok := f.overview[owner]
		verified := f.verified[owner]
		f.overviewHits[owner]++
		f.overviewLive++
		if f.overviewLive > f.overviewPeak {
			f.overviewPeak = f.overviewLive
		}
		delay := f.overviewDelay
		block := f.overviewBlock
		f.mu.Unlock()
		defer func() {
			f.mu.Lock()
			f.overviewLive--
			f.mu.Unlock()
		}()
		if block {
			<-r.Context().Done()
			return
		}
		if delay > 0 {
			time.Sleep(delay)
		}
		if !ok {
			status = http.StatusNotFound
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		writeLocalHubFakeJSON(w, map[string]any{"isVerified": verified})
	case strings.HasSuffix(p, "/raw/main/README.md"):
		repo := strings.TrimSuffix(strings.TrimPrefix(p, "/"), "/raw/main/README.md")
		f.mu.Lock()
		card, ok := f.repos[repo]["README.md"]
		f.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(card.content)
	case strings.HasPrefix(p, "/api/models/") && strings.HasSuffix(p, "/tree/main"):
		repo := strings.TrimSuffix(strings.TrimPrefix(p, "/api/models/"), "/tree/main")
		f.mu.Lock()
		files, ok := f.repos[repo]
		entries := []map[string]any{}
		for name, ff := range files {
			e := map[string]any{"type": "file", "path": name, "size": len(ff.content)}
			if !ff.noSHA {
				sha := ff.listSHA
				if sha == "" {
					sha = localHubSHA(ff.content)
				}
				e["lfs"] = map[string]any{"oid": sha}
			}
			entries = append(entries, e)
		}
		f.mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeLocalHubFakeJSON(w, entries)
	case strings.HasPrefix(p, "/api/models/"):
		repo := strings.TrimPrefix(p, "/api/models/")
		f.mu.Lock()
		_, ok := f.repos[repo]
		arch := f.architectures[repo]
		f.mu.Unlock()
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		info := map[string]any{"id": repo}
		if arch != "" {
			info["gguf"] = map[string]any{"architecture": arch}
		}
		writeLocalHubFakeJSON(w, info)
	default:
		f.serveResolve(w, r)
	}
}

func (f *localHubFake) serveResolve(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	i := strings.Index(p, "/resolve/main/")
	if i < 0 {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	repo := strings.TrimPrefix(p[:i], "/")
	file := p[i+len("/resolve/main/"):]
	f.mu.Lock()
	ff := f.repos[repo][file]
	f.mu.Unlock()
	if ff == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if ff.refuseWith != 0 {
		w.WriteHeader(ff.refuseWith)
		return
	}
	etag := `"` + localHubSHA(ff.content)[:16] + `"`
	size := len(ff.content)
	rng := r.Header.Get("Range")
	if rng == "" {
		w.Header().Set("ETag", etag)
		w.Header().Set("Content-Length", strconv.Itoa(size))
		f.mu.Lock()
		stall := ff.stallOnce
		ff.stallOnce = false
		f.mu.Unlock()
		if !stall {
			_, _ = w.Write(ff.content)
			return
		}
		_, _ = w.Write(ff.content[:size/2])
		w.(http.Flusher).Flush()
		select {
		case f.stalled <- struct{}{}:
		default:
		}
		<-r.Context().Done()
		return
	}
	f.mu.Lock()
	f.ranges = append(f.ranges, rng)
	f.mu.Unlock()
	start, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rng, "bytes="), "-"))
	if err != nil || start < 0 || start > size {
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	w.Header().Set("ETag", etag)
	w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, size-1, size))
	w.Header().Set("Content-Length", strconv.Itoa(size-start))
	w.WriteHeader(http.StatusPartialContent)
	_, _ = w.Write(ff.content[start:])
}

func writeLocalHubFakeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// ---- handler and request helpers --------------------------------------------

// newLocalHubTestHandler builds a Handler in an isolated home that talks to hub,
// with every process hook stubbed. No llama-server is ever started or probed.
// The cleanup cancels every download and waits for the runners to exit, so the
// temp home is not removed under a writer.
func newLocalHubTestHandler(t *testing.T, hub *localHubFake) *Handler {
	t.Helper()
	setHomeTree(t, t.TempDir())
	h := NewHandler()
	h.localHub.baseURL = hub.srv.URL
	h.localHub.probeFn = func(string, int) (discovery.InstanceInfo, bool) { return discovery.InstanceInfo{}, false }
	h.localHub.ownsFn = func(string) bool { return false }
	h.localHub.stopFn = func(string) error { return nil }
	h.localHub.startFn = func(*tool.ProcessRegistry, string, int, int) error { return nil }
	// Every download test assumes a platform with a pinned llama-server; the
	// refusal test overrides this.
	h.localHub.supportedFn = func() bool { return true }
	// Host memory is pinned so these tests do not read this machine's sysctl or
	// /proc/meminfo. The fit tests override it per case.
	h.localHub.memoryFn = func() (uint64, bool, error) { return 32 * fitGiB, true, nil }
	// No real port is held unless a test says so; a live model server on this
	// machine must not change the outcome of these tests.
	h.localGW.portHeldFn = func(string, int) bool { return false }
	t.Cleanup(func() {
		d := &h.localHub.downloads
		d.mu.Lock()
		for _, j := range d.jobs {
			if j.cancel != nil {
				j.cancel()
			}
		}
		d.mu.Unlock()
		done := make(chan struct{})
		go func() {
			d.wg.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(15 * time.Second):
			t.Errorf("local download runners did not exit after cancel")
		}
	})
	return h
}

// localHubMux routes the Models endpoints exactly as server.registerRoutes does,
// minus the auth wrapper.
func localHubMux(h *Handler) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/local/catalog", h.handleLocalCatalog)
	mux.HandleFunc("GET /api/local/catalog/files", h.handleLocalCatalogFiles)
	mux.HandleFunc("GET /api/local/catalog/card", h.handleLocalCatalogCard)
	mux.HandleFunc("GET /api/local/catalog/arch", h.handleLocalCatalogArch)
	mux.HandleFunc("POST /api/local/downloads", h.handleLocalDownloadStart)
	mux.HandleFunc("GET /api/local/downloads", h.handleLocalDownloadList)
	mux.HandleFunc("DELETE /api/local/downloads/{id}", h.handleLocalDownloadCancel)
	mux.HandleFunc("GET /api/local/models", h.handleLocalModelsList)
	mux.HandleFunc("POST /api/local/models/start", h.handleLocalModelStart)
	mux.HandleFunc("POST /api/local/models/stop", h.handleLocalModelStop)
	mux.HandleFunc("POST /api/local/models/remove", h.handleLocalModelRemove)
	mux.HandleFunc("POST /api/local/models/reveal", h.handleLocalModelReveal)
	return mux
}

func doLocalHub(t *testing.T, mux http.Handler, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, target, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	return w
}

func decodeLocalHub(t *testing.T, w *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
		t.Fatalf("decode %q: %v", w.Body.String(), err)
	}
}

// localHubJob returns the job with id from GET /api/local/downloads.
func localHubJob(t *testing.T, mux http.Handler, id string) (localDownloadView, bool) {
	t.Helper()
	var list struct {
		Jobs []localDownloadView `json:"jobs"`
	}
	decodeLocalHub(t, doLocalHub(t, mux, http.MethodGet, "/api/local/downloads", nil), &list)
	for _, j := range list.Jobs {
		if j.ID == id {
			return j, true
		}
	}
	return localDownloadView{}, false
}

// waitLocalHubJob polls until the job reaches a terminal state and returns it.
func waitLocalHubJob(t *testing.T, mux http.Handler, id string) localDownloadView {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		j, ok := localHubJob(t, mux, id)
		if !ok {
			t.Fatalf("job %s disappeared", id)
		}
		switch j.State {
		case localJobCompleted, localJobFailed, localJobCancelled:
			return j
		}
		if time.Now().After(deadline) {
			t.Fatalf("job %s still %q after 15s", id, j.State)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func startLocalHubDownload(t *testing.T, mux http.Handler, repo, file, mmproj string) string {
	t.Helper()
	body := map[string]string{"repo": repo, "file": file}
	if mmproj != "" {
		body["mmproj_file"] = mmproj
	}
	w := doLocalHub(t, mux, http.MethodPost, "/api/local/downloads", body)
	if w.Code != http.StatusAccepted {
		t.Fatalf("POST downloads = %d, want 202: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Job localDownloadView `json:"job"`
	}
	decodeLocalHub(t, w, &resp)
	return resp.Job.ID
}

// tinyRepo is a repo with one downloadable GGUF, a README and a projector.
func tinyRepo(t *testing.T, hub *localHubFake) (model, mmproj []byte) {
	t.Helper()
	model = []byte("GGUF tiny model payload, long enough to split for stalls")
	mmproj = []byte("GGUF mmproj projector bytes")
	hub.addRepo("acme/tiny", map[string]*localHubFakeFile{
		"tiny-Q4.gguf":            {content: model},
		"tiny-mmproj-f16.gguf":    {content: mmproj},
		"README.md":               {content: []byte("# tiny")},
		"big-00001-of-00002.gguf": {content: []byte("split part one")},
		"nosha.gguf":              {content: []byte("no checksum"), noSHA: true},
		"second-Q4.gguf":          {content: []byte("second model")},
	})
	return model, mmproj
}

// ---- catalog ----------------------------------------------------------------

func TestLocalHubCatalogMapsFieldsAndTrust(t *testing.T) {
	hub := newLocalHubFake(t)
	hub.catalog = []map[string]any{
		{"id": "ggml-org/tiny", "author": "ggml-org", "downloads": 10, "likes": 2, "gated": false,
			"tags": []string{"gguf"}, "pipeline_tag": "text-generation", "lastModified": "2025-01-02T03:04:05.000Z"},
		{"id": "verified-org/x", "author": "verified-org", "downloads": 5, "likes": 1, "gated": "auto"},
		{"id": "someone/y", "downloads": 1, "likes": 0},
	}
	hub.overview["verified-org"] = http.StatusOK
	hub.verified["verified-org"] = true
	hub.overview["someone"] = http.StatusNotFound
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)

	w := doLocalHub(t, mux, http.MethodGet, "/api/local/catalog?q=tiny&limit=5", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("catalog = %d: %s", w.Code, w.Body.String())
	}
	var page struct {
		Models []struct {
			ID           string   `json:"id"`
			Author       string   `json:"author"`
			Downloads    int64    `json:"downloads"`
			Gated        bool     `json:"gated"`
			Trust        []string `json:"trust"`
			Tags         []string `json:"tags"`
			PipelineTag  string   `json:"pipeline_tag"`
			LastModified string   `json:"last_modified"`
		} `json:"models"`
		Next string `json:"next"`
	}
	decodeLocalHub(t, w, &page)
	if len(page.Models) != 3 {
		t.Fatalf("models = %d, want 3: %s", len(page.Models), w.Body.String())
	}
	byID := map[string]int{}
	for i, m := range page.Models {
		byID[m.ID] = i
	}
	tiny := page.Models[byID["ggml-org/tiny"]]
	if tiny.Author != "ggml-org" || tiny.Downloads != 10 || tiny.PipelineTag != "text-generation" ||
		tiny.LastModified != "2025-01-02T03:04:05Z" || len(tiny.Tags) != 1 {
		t.Fatalf("ggml-org/tiny fields = %+v", tiny)
	}
	if fmt.Sprint(tiny.Trust) != "[official]" {
		t.Fatalf("ggml-org trust = %v, want [official]", tiny.Trust)
	}
	x := page.Models[byID["verified-org/x"]]
	if !x.Gated || fmt.Sprint(x.Trust) != "[verified]" {
		t.Fatalf("verified-org/x gated=%v trust=%v, want gated and [verified]", x.Gated, x.Trust)
	}
	y := page.Models[byID["someone/y"]]
	if y.Author != "someone" || y.Trust == nil || len(y.Trust) != 0 {
		t.Fatalf("someone/y author=%q trust=%v, want author from id and empty trust", y.Author, y.Trust)
	}
}

func TestLocalHubCatalogFailedVerifiedLookupStillReturnsPage(t *testing.T) {
	hub := newLocalHubFake(t)
	hub.catalog = []map[string]any{
		{"id": "broken/z", "author": "broken", "downloads": 3},
		{"id": "ggml-org/ok", "author": "ggml-org", "downloads": 4},
	}
	hub.overview["broken"] = http.StatusInternalServerError
	h := newLocalHubTestHandler(t, hub)

	w := doLocalHub(t, localHubMux(h), http.MethodGet, "/api/local/catalog", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("catalog = %d, want 200 even though a verified lookup failed: %s", w.Code, w.Body.String())
	}
	var page struct {
		Models []struct {
			ID    string   `json:"id"`
			Trust []string `json:"trust"`
		} `json:"models"`
	}
	decodeLocalHub(t, w, &page)
	if len(page.Models) != 2 {
		t.Fatalf("models = %d, want 2", len(page.Models))
	}
	for _, m := range page.Models {
		if m.ID == "broken/z" && len(m.Trust) != 0 {
			t.Fatalf("broken/z trust = %v, want none (unverified, not failed)", m.Trust)
		}
	}
	// A failed lookup is cached as "not verified" for localVerifiedFailTTL, so
	// it is not asked again on every search...
	if v, ok := h.cachedOwnerVerified("broken"); !ok || v {
		t.Fatalf("failed lookup cached as (%v, %v), want (false, true)", v, ok)
	}
	// ...and the entry expires, after which the next search asks again.
	h.localHub.verifiedMu.Lock()
	h.localHub.verifiedFailed["broken"] = time.Now().Add(-time.Second)
	h.localHub.verifiedMu.Unlock()
	if _, ok := h.cachedOwnerVerified("broken"); ok {
		t.Fatal("an expired failed lookup still counts as cached")
	}
}

// A failing organization endpoint is asked once per TTL, not once per search.
func TestLocalHubCatalogFailedVerifiedLookupIsNotRepeatedWithinTTL(t *testing.T) {
	hub := newLocalHubFake(t)
	hub.catalog = []map[string]any{{"id": "broken/z", "author": "broken", "downloads": 3}}
	hub.overview["broken"] = http.StatusInternalServerError
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)
	for i := 0; i < 2; i++ {
		if w := doLocalHub(t, mux, http.MethodGet, "/api/local/catalog", nil); w.Code != http.StatusOK {
			t.Fatalf("catalog #%d = %d: %s", i, w.Code, w.Body.String())
		}
	}
	if n := hub.overviewHitCount("broken"); n != 1 {
		t.Fatalf("organization overview asked %d times for a failing owner within the TTL, want 1", n)
	}
}

// A lookup cancelled because its request went away is not a failed lookup: the
// owner must not be cached as unverified, or the next search skips the check.
func TestLocalHubCancelledVerifiedLookupIsNotCachedAsFailed(t *testing.T) {
	hub := newLocalHubFake(t)
	hub.overview["broken"] = http.StatusInternalServerError
	h := newLocalHubTestHandler(t, hub)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := httptest.NewRequest(http.MethodGet, "/api/local/catalog", nil).WithContext(ctx)
	h.resolveVerifiedAuthors(r, h.newLocalHub(&http.Client{Timeout: localCatalogTimeout}), []string{"broken"})
	if v, ok := h.cachedOwnerVerified("broken"); ok {
		t.Fatalf("a lookup cancelled with its request was cached as failed (verified=%v)", v)
	}
}

// With every slot held by a lookup that runs until the deadline, one more
// author waits for a slot. The deadline must cover that wait too, so the whole
// resolve takes about one localVerifiedTimeout, not a slot wait plus a fresh
// lookup window.
func TestLocalHubVerifiedSlotWaitRespectsDeadline(t *testing.T) {
	hub := newLocalHubFake(t)
	hub.overviewBlock = true
	h := newLocalHubTestHandler(t, hub)
	authors := make([]string, 0, localVerifiedConcurrency+1)
	for i := 0; i <= localVerifiedConcurrency; i++ {
		authors = append(authors, fmt.Sprintf("blocked%02d", i))
	}
	req := httptest.NewRequest(http.MethodGet, "/api/local/catalog", nil)
	start := time.Now()
	verified := h.resolveVerifiedAuthors(req, h.newLocalHub(&http.Client{Timeout: localCatalogTimeout}), authors)
	elapsed := time.Since(start)
	if elapsed > localVerifiedTimeout+2*time.Second {
		t.Fatalf("resolve took %v, want about %v: the slot wait must not extend the deadline", elapsed, localVerifiedTimeout)
	}
	if len(verified) != len(authors) {
		t.Fatalf("verified has %d authors, want %d", len(verified), len(authors))
	}
	for author, v := range verified {
		if v {
			t.Fatalf("author %q verified = true, want unverified after a deadline", author)
		}
	}
}

// One search asks for at most localVerifiedConcurrency organizations at once.
func TestLocalHubCatalogVerifiedLookupsAreCappedAtSix(t *testing.T) {
	hub := newLocalHubFake(t)
	const authors = 12
	for i := 0; i < authors; i++ {
		name := fmt.Sprintf("org%02d", i)
		hub.catalog = append(hub.catalog, map[string]any{"id": name + "/m", "author": name, "downloads": i})
		hub.overview[name] = http.StatusOK
	}
	hub.overviewDelay = 150 * time.Millisecond
	h := newLocalHubTestHandler(t, hub)
	if w := doLocalHub(t, localHubMux(h), http.MethodGet, "/api/local/catalog", nil); w.Code != http.StatusOK {
		t.Fatalf("catalog = %d: %s", w.Code, w.Body.String())
	}
	peak := hub.overviewPeakInFlight()
	if peak == 0 || peak > localVerifiedConcurrency {
		t.Fatalf("peak concurrent organization lookups = %d, want 1..%d", peak, localVerifiedConcurrency)
	}
}

func TestLocalHubCatalogUpstreamRefusalIs403NeverUnauthorized(t *testing.T) {
	hub := newLocalHubFake(t)
	hub.catalogStatus = http.StatusUnauthorized
	h := newLocalHubTestHandler(t, hub)

	w := doLocalHub(t, localHubMux(h), http.MethodGet, "/api/local/catalog", nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("upstream 401 mapped to %d, want 403", w.Code)
	}
	if !strings.Contains(strings.ToLower(w.Body.String()), "huggingface") {
		t.Fatalf("403 body %q does not name huggingface", w.Body.String())
	}
}

func TestLocalHubCatalogRateLimitIs429(t *testing.T) {
	hub := newLocalHubFake(t)
	hub.catalogStatus = http.StatusTooManyRequests
	h := newLocalHubTestHandler(t, hub)

	w := doLocalHub(t, localHubMux(h), http.MethodGet, "/api/local/catalog", nil)
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("upstream 429 mapped to %d, want 429", w.Code)
	}
}

func TestLocalHubCatalogRejectsBadParams(t *testing.T) {
	hub := newLocalHubFake(t)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)
	for _, target := range []string{
		"/api/local/catalog?sort=bogus",
		"/api/local/catalog?format=onnx",
		"/api/local/catalog?limit=0",
		"/api/local/catalog?limit=101",
		"/api/local/catalog?limit=abc",
	} {
		if w := doLocalHub(t, mux, http.MethodGet, target, nil); w.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", target, w.Code)
		}
	}
}

// ---- files ------------------------------------------------------------------

func TestLocalHubCatalogFilesFlags(t *testing.T) {
	hub := newLocalHubFake(t)
	tinyRepo(t, hub)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)

	// Pre-install tiny-Q4.gguf so the installed flag can be checked.
	root := discovery.InstalledModelsDir()
	installedPath := filepath.Join(root, "acme", "tiny", "tiny-Q4.gguf")
	if err := os.MkdirAll(filepath.Dir(installedPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(installedPath, []byte("GGUF tiny model payload, long enough to split for stalls"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := discovery.AddInstalledModel(discovery.InstalledModel{
		ID: discovery.InstalledModelID("acme/tiny", "tiny-Q4.gguf"), Repo: "acme/tiny", File: "tiny-Q4.gguf", Path: installedPath,
	}); err != nil {
		t.Fatal(err)
	}

	w := doLocalHub(t, mux, http.MethodGet, "/api/local/catalog/files?repo=acme/tiny", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("files = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Files []catalogFileView `json:"files"`
	}
	decodeLocalHub(t, w, &resp)
	got := map[string]catalogFileView{}
	var paths []string
	for _, f := range resp.Files {
		got[f.Path] = f
		paths = append(paths, f.Path)
	}
	if !sort.StringsAreSorted(paths) {
		t.Fatalf("files not sorted by path: %v", paths)
	}
	check := func(name string, downloadable, mmproj, installed bool) {
		t.Helper()
		f, ok := got[name]
		if !ok {
			t.Fatalf("%s missing from %v", name, paths)
		}
		if f.Downloadable != downloadable || f.MMProj != mmproj || f.Installed != installed {
			t.Errorf("%s: downloadable=%v mmproj=%v installed=%v, want %v %v %v",
				name, f.Downloadable, f.MMProj, f.Installed, downloadable, mmproj, installed)
		}
	}
	check("tiny-Q4.gguf", true, false, true)
	check("tiny-mmproj-f16.gguf", false, true, false)
	check("big-00001-of-00002.gguf", false, false, false)
	check("nosha.gguf", false, false, false)
	check("README.md", false, false, false)
}

// ---- downloads --------------------------------------------------------------

func TestLocalHubDownloadHappyPathRegistersModelAndPublishes(t *testing.T) {
	hub := newLocalHubFake(t)
	model, _ := tinyRepo(t, hub)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)
	sub := h.bus.Subscribe(nil)
	defer h.bus.Unsubscribe(sub)

	id := startLocalHubDownload(t, mux, "acme/tiny", "tiny-Q4.gguf", "")
	job := waitLocalHubJob(t, mux, id)
	if job.State != localJobCompleted {
		t.Fatalf("state = %q (%s), want completed", job.State, job.Error)
	}
	modelID := discovery.InstalledModelID("acme/tiny", "tiny-Q4.gguf")
	if job.ModelID != modelID {
		t.Fatalf("model_id = %q, want %q", job.ModelID, modelID)
	}
	dest := filepath.Join(discovery.InstalledModelsDir(), "acme", "tiny", "tiny-Q4.gguf")
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, model) {
		t.Fatalf("file on disk: err=%v content=%q", err, got)
	}
	installed, err := discovery.ListInstalledModels()
	if err != nil || len(installed) != 1 || installed[0].ID != modelID || installed[0].SHA256 != localHubSHA(model) {
		t.Fatalf("installed index = %+v (err %v)", installed, err)
	}
	lm, ok, err := config.LocalModelConfigFor(modelID)
	if err != nil || !ok || lm.Enabled || lm.MaxParallel != 1 || lm.ContextSize != config.DefaultLocalChatContextSize {
		t.Fatalf("config entry = %+v ok=%v err=%v, want registered and disabled", lm, ok, err)
	}

	sawCompleted := false
	deadline := time.After(5 * time.Second)
	for !sawCompleted {
		select {
		case env := <-sub:
			if env.Event != "local_download" {
				continue
			}
			if v, ok := env.Data.(localDownloadView); ok && v.ID == id && v.State == localJobCompleted {
				sawCompleted = true
			}
		case <-deadline:
			t.Fatal("no local_download completed event was published")
		}
	}
}

func TestLocalHubDownloadShaMismatchFails(t *testing.T) {
	hub := newLocalHubFake(t)
	hub.addRepo("acme/bad", map[string]*localHubFakeFile{
		"bad-Q4.gguf": {content: []byte("real bytes"), listSHA: localHubSHA([]byte("other bytes"))},
	})
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)

	id := startLocalHubDownload(t, mux, "acme/bad", "bad-Q4.gguf", "")
	job := waitLocalHubJob(t, mux, id)
	if job.State != localJobFailed || !strings.Contains(job.Error, "sha256") {
		t.Fatalf("state=%q error=%q, want failed with a sha256 message", job.State, job.Error)
	}
	if installed, _ := discovery.ListInstalledModels(); len(installed) != 0 {
		t.Fatalf("a failed download was registered: %+v", installed)
	}
}

func TestLocalHubDownloadUnauthorizedFailureMentionsToken(t *testing.T) {
	hub := newLocalHubFake(t)
	hub.addRepo("acme/gated", map[string]*localHubFakeFile{
		"gated-Q4.gguf": {content: []byte("gated bytes"), refuseWith: http.StatusUnauthorized},
	})
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)

	// The listing succeeds; the file itself is refused, as a gated file is.
	id := startLocalHubDownload(t, mux, "acme/gated", "gated-Q4.gguf", "")
	job := waitLocalHubJob(t, mux, id)
	if job.State != localJobFailed || !strings.Contains(job.Error, "huggingface token") {
		t.Fatalf("state=%q error=%q, want failed with a huggingface token message", job.State, job.Error)
	}
}

// A platform with no pinned llama-server downloads nothing: the model could
// never start. The refusal comes before any Hugging Face call.
func TestLocalHubDownloadRefusedWhereNoLlamaServerIsPinned(t *testing.T) {
	hub := newLocalHubFake(t)
	tinyRepo(t, hub)
	h := newLocalHubTestHandler(t, hub)
	h.localHub.supportedFn = func() bool { return false }
	mux := localHubMux(h)

	hub.mu.Lock()
	before := hub.requests
	hub.mu.Unlock()
	w := doLocalHub(t, mux, http.MethodPost, "/api/local/downloads", map[string]string{"repo": "acme/tiny", "file": "tiny-Q4.gguf"})
	if w.Code < 400 || w.Code > 499 {
		t.Fatalf("POST downloads = %d, want a 4xx refusal: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "llama-server") {
		t.Errorf("refusal %q should say why (no llama-server for this platform)", w.Body.String())
	}
	hub.mu.Lock()
	after := hub.requests
	hub.mu.Unlock()
	if after != before {
		t.Fatalf("refused download still called Hugging Face (%d requests)", after-before)
	}
	if jobs := doLocalHub(t, mux, http.MethodGet, "/api/local/downloads", nil); !strings.Contains(jobs.Body.String(), `"jobs":[]`) && !strings.Contains(jobs.Body.String(), `"jobs":null`) {
		t.Fatalf("refused download left a job: %s", jobs.Body.String())
	}
}

// The file list tells the Discover tab whether its Download buttons can work.
func TestLocalHubCatalogFilesReportsDownloadSupport(t *testing.T) {
	hub := newLocalHubFake(t)
	tinyRepo(t, hub)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)
	for _, supported := range []bool{false, true} {
		h.localHub.supportedFn = func() bool { return supported }
		w := doLocalHub(t, mux, http.MethodGet, "/api/local/catalog/files?repo=acme/tiny", nil)
		if w.Code != http.StatusOK {
			t.Fatalf("catalog/files = %d: %s", w.Code, w.Body.String())
		}
		var resp struct {
			DownloadsSupported bool `json:"downloads_supported"`
		}
		decodeLocalHub(t, w, &resp)
		if resp.DownloadsSupported != supported {
			t.Fatalf("downloads_supported = %v, want %v: %s", resp.DownloadsSupported, supported, w.Body.String())
		}
	}
}

func TestLocalHubDownloadRejectsUnlistedFile(t *testing.T) {
	hub := newLocalHubFake(t)
	tinyRepo(t, hub)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)

	for _, body := range []map[string]string{
		{"repo": "acme/tiny", "file": "not-listed.gguf"},
		{"repo": "acme/tiny", "file": "README.md"},
		{"repo": "acme/tiny", "file": "tiny-Q4.gguf", "mmproj_file": "tiny-Q4.gguf"},
		{"repo": "acme/tiny", "file": "tiny-Q4.gguf", "mmproj_file": "README.md"},
		{"repo": "acme/tiny", "file": "nosha.gguf"},
		{"repo": "acme/tiny", "file": ""},
		{"repo": "not a repo", "file": "tiny-Q4.gguf"},
	} {
		if w := doLocalHub(t, mux, http.MethodPost, "/api/local/downloads", body); w.Code != http.StatusBadRequest {
			t.Errorf("POST %v = %d, want 400: %s", body, w.Code, w.Body.String())
		}
	}
}

func TestLocalHubDownloadRejectsTraversalPath(t *testing.T) {
	hub := newLocalHubFake(t)
	hub.addRepo("acme/evil", map[string]*localHubFakeFile{
		"../../evil.gguf": {content: []byte("escape attempt")},
	})
	h := newLocalHubTestHandler(t, hub)

	w := doLocalHub(t, localHubMux(h), http.MethodPost, "/api/local/downloads",
		map[string]string{"repo": "acme/evil", "file": "../../evil.gguf"})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("traversal = %d, want 400: %s", w.Code, w.Body.String())
	}
	// The attempt would have landed one level above the repo directory, in the
	// models root, so check there and under the repo directory itself.
	for _, p := range []string{
		filepath.Join(discovery.InstalledModelsDir(), "evil.gguf"),
		filepath.Join(discovery.InstalledModelsDir(), "acme", "evil.gguf"),
	} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("a file was written to %s", p)
		}
	}
}

func TestLocalHubDownloadAlreadyInstalledIs409(t *testing.T) {
	hub := newLocalHubFake(t)
	tinyRepo(t, hub)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)
	if err := discovery.AddInstalledModel(discovery.InstalledModel{
		ID: discovery.InstalledModelID("acme/tiny", "tiny-Q4.gguf"), Repo: "acme/tiny", File: "tiny-Q4.gguf",
		Path: filepath.Join(discovery.InstalledModelsDir(), "acme", "tiny", "tiny-Q4.gguf"),
	}); err != nil {
		t.Fatal(err)
	}
	if w := doLocalHub(t, mux, http.MethodPost, "/api/local/downloads", map[string]string{"repo": "acme/tiny", "file": "tiny-Q4.gguf"}); w.Code != http.StatusConflict {
		t.Fatalf("installed model = %d, want 409", w.Code)
	}
}

// stallingDownload starts a download whose first body stops halfway until the
// client goes away, and waits until the stall is in place.
func stallingDownload(t *testing.T, hub *localHubFake, mux http.Handler, repo, file string) (string, []byte) {
	t.Helper()
	content := []byte(strings.Repeat("0123456789abcdef", 64))
	hub.addRepo(repo, map[string]*localHubFakeFile{file: {content: content, stallOnce: true}})
	id := startLocalHubDownload(t, mux, repo, file, "")
	select {
	case <-hub.stalled:
	case <-time.After(15 * time.Second):
		t.Fatal("download never reached the stall")
	}
	return id, content
}

func TestLocalHubDuplicateActiveDownloadReturnsSameJob(t *testing.T) {
	hub := newLocalHubFake(t)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)
	id, _ := stallingDownload(t, hub, mux, "acme/dup", "dup-Q4.gguf")

	second := startLocalHubDownload(t, mux, "acme/dup", "dup-Q4.gguf", "")
	if second != id {
		t.Fatalf("duplicate POST started job %s, want the active job %s", second, id)
	}
	if w := doLocalHub(t, mux, http.MethodDelete, "/api/local/downloads/"+id, nil); w.Code != http.StatusNoContent {
		t.Fatalf("cancel = %d", w.Code)
	}
}

func TestLocalHubCancelKeepsPartAndSecondPostResumes(t *testing.T) {
	hub := newLocalHubFake(t)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)
	id, content := stallingDownload(t, hub, mux, "acme/resume", "resume-Q4.gguf")

	dest := filepath.Join(discovery.InstalledModelsDir(), "acme", "resume", "resume-Q4.gguf")
	deadline := time.Now().Add(10 * time.Second)
	for {
		if fi, err := os.Stat(dest + ".part"); err == nil && fi.Size() > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no partial bytes reached disk before the cancel")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if w := doLocalHub(t, mux, http.MethodDelete, "/api/local/downloads/"+id, nil); w.Code != http.StatusNoContent {
		t.Fatalf("cancel = %d", w.Code)
	}
	if j, _ := localHubJob(t, mux, id); j.State != localJobCancelled {
		t.Fatalf("state after cancel = %q, want cancelled", j.State)
	}
	// Wait for the cancelled runner to unwind before the retry.
	h.localHub.downloads.wg.Wait()
	if _, err := os.Stat(dest + ".part"); err != nil {
		t.Fatalf("partial file was not kept: %v", err)
	}

	second := startLocalHubDownload(t, mux, "acme/resume", "resume-Q4.gguf", "")
	if second == id {
		t.Fatal("retry reused the cancelled job id")
	}
	job := waitLocalHubJob(t, mux, second)
	if job.State != localJobCompleted {
		t.Fatalf("retry state = %q (%s), want completed", job.State, job.Error)
	}
	if got, _ := os.ReadFile(dest); !bytes.Equal(got, content) {
		t.Fatal("resumed file content differs from the source")
	}
	ranges := hub.rangesSeen()
	if len(ranges) == 0 || !strings.HasPrefix(ranges[0], "bytes=") {
		t.Fatalf("retry did not send a Range request: %v", ranges)
	}
}

func TestLocalHubDownloadMMProjIsDownloadedAndRecorded(t *testing.T) {
	hub := newLocalHubFake(t)
	model, mmproj := tinyRepo(t, hub)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)

	id := startLocalHubDownload(t, mux, "acme/tiny", "tiny-Q4.gguf", "tiny-mmproj-f16.gguf")
	job := waitLocalHubJob(t, mux, id)
	if job.State != localJobCompleted {
		t.Fatalf("state = %q (%s)", job.State, job.Error)
	}
	if job.MMProjFile != "tiny-mmproj-f16.gguf" {
		t.Fatalf("mmproj_file = %q", job.MMProjFile)
	}
	if want := int64(len(model) + len(mmproj)); job.Total != want || job.Done != want {
		t.Fatalf("done/total = %d/%d, want %d/%d", job.Done, job.Total, want, want)
	}
	installed, err := discovery.ListInstalledModels()
	if err != nil || len(installed) != 1 {
		t.Fatalf("installed = %+v (err %v)", installed, err)
	}
	mmPath := filepath.Join(discovery.InstalledModelsDir(), "acme", "tiny", "tiny-mmproj-f16.gguf")
	if installed[0].MMProjPath != mmPath {
		t.Fatalf("MMProjPath = %q, want %q", installed[0].MMProjPath, mmPath)
	}
	if got, _ := os.ReadFile(mmPath); !bytes.Equal(got, mmproj) {
		t.Fatal("projector content mismatch")
	}
}

func TestLocalHubDownloadListIsNewestFirstAndDeleteRemovesFinished(t *testing.T) {
	hub := newLocalHubFake(t)
	tinyRepo(t, hub)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)

	first := startLocalHubDownload(t, mux, "acme/tiny", "tiny-Q4.gguf", "")
	waitLocalHubJob(t, mux, first)
	second := startLocalHubDownload(t, mux, "acme/tiny", "second-Q4.gguf", "")
	var list struct {
		Jobs []localDownloadView `json:"jobs"`
	}
	decodeLocalHub(t, doLocalHub(t, mux, http.MethodGet, "/api/local/downloads", nil), &list)
	if len(list.Jobs) != 2 || list.Jobs[0].ID != second {
		t.Fatalf("list not newest first: %+v", list.Jobs)
	}
	waitLocalHubJob(t, mux, second)
	if w := doLocalHub(t, mux, http.MethodDelete, "/api/local/downloads/"+first, nil); w.Code != http.StatusNoContent {
		t.Fatalf("delete finished = %d", w.Code)
	}
	if _, ok := localHubJob(t, mux, first); ok {
		t.Fatal("finished job still listed after DELETE")
	}
	if w := doLocalHub(t, mux, http.MethodDelete, "/api/local/downloads/no-such-id", nil); w.Code != http.StatusNotFound {
		t.Fatalf("delete unknown = %d, want 404", w.Code)
	}
}

// ---- models -----------------------------------------------------------------

func TestLocalHubModelsListMergesBuiltInAndInstalledWithPorts(t *testing.T) {
	hub := newLocalHubFake(t)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)

	installedID := discovery.InstalledModelID("acme/tiny", "tiny-Q4.gguf")
	path := filepath.Join(discovery.InstalledModelsDir(), "acme", "tiny", "tiny-Q4.gguf")
	if err := discovery.AddInstalledModel(discovery.InstalledModel{
		ID: installedID, Repo: "acme/tiny", File: "tiny-Q4.gguf", Path: path, Size: 42,
	}); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveLocalModelConfig(installedID, false, 2, 4096); err != nil {
		t.Fatal(err)
	}
	// Use whatever built-in chat model this platform ships; the set differs by OS.
	var builtinID string
	if manifests := discovery.ChatManifestsForHost(); len(manifests) > 0 {
		builtinID = manifests[0].ModelID
		if err := config.SaveLocalModelConfig(builtinID, true, 1, config.DefaultLocalChatContextSize); err != nil {
			t.Fatal(err)
		}
	}

	w := doLocalHub(t, mux, http.MethodGet, "/api/local/models", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("models = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Models []localModelView `json:"models"`
	}
	decodeLocalHub(t, w, &resp)
	byID := map[string]localModelView{}
	for _, m := range resp.Models {
		byID[m.ID] = m
	}
	inst, ok := byID[installedID]
	if !ok || inst.Source != "installed" || inst.Repo != "acme/tiny" || inst.File != "tiny-Q4.gguf" ||
		inst.Size != 42 || inst.Engine != discovery.BackendLlamaCpp || !inst.Registered || inst.Enabled ||
		inst.MaxParallel != 2 || inst.ContextSize != 4096 || inst.Port <= 0 || inst.State != "stopped" {
		t.Fatalf("installed entry = %+v ok=%v", inst, ok)
	}
	if builtinID != "" {
		b, ok := byID[builtinID]
		if !ok || b.Source != "builtin" || !b.Enabled || b.Port <= 0 || b.Repo != "" || b.Size != 0 {
			t.Fatalf("builtin entry = %+v ok=%v", b, ok)
		}
	}
	for i := 1; i < len(resp.Models); i++ {
		if resp.Models[i-1].ID > resp.Models[i].ID {
			t.Fatalf("models not sorted by id at %d", i)
		}
	}
}

func TestLocalHubStartUnknownIs404(t *testing.T) {
	hub := newLocalHubFake(t)
	h := newLocalHubTestHandler(t, hub)
	if w := doLocalHub(t, localHubMux(h), http.MethodPost, "/api/local/models/start", map[string]string{"id": "local/does-not-exist"}); w.Code != http.StatusNotFound {
		t.Fatalf("unknown start = %d, want 404", w.Code)
	}
}

func TestLocalHubStartRegistersAndReportsReady(t *testing.T) {
	hub := newLocalHubFake(t)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)
	manifests := discovery.ChatManifestsForHost()
	if len(manifests) == 0 {
		t.Skip("no built-in chat model on this platform")
	}
	id := manifests[0].ModelID

	var started atomic.Bool
	h.localHub.startFn = func(_ *tool.ProcessRegistry, got string, maxParallel, contextSize int) error {
		if got != id || maxParallel != 1 || contextSize != config.DefaultLocalChatContextSize {
			return fmt.Errorf("start got id=%q max=%d ctx=%d", got, maxParallel, contextSize)
		}
		started.Store(true)
		return nil
	}
	h.localHub.probeFn = func(string, int) (discovery.InstanceInfo, bool) {
		return discovery.InstanceInfo{}, started.Load()
	}
	sub := h.bus.Subscribe(nil)
	defer h.bus.Unsubscribe(sub)

	if w := doLocalHub(t, mux, http.MethodPost, "/api/local/models/start", map[string]string{"id": id}); w.Code != http.StatusAccepted {
		t.Fatalf("start = %d: %s", w.Code, w.Body.String())
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		var resp struct {
			Models []localModelView `json:"models"`
		}
		decodeLocalHub(t, doLocalHub(t, mux, http.MethodGet, "/api/local/models", nil), &resp)
		ready := false
		for _, m := range resp.Models {
			if m.ID == id && m.State == "ready" {
				ready = m.Enabled
			}
		}
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("model never reported ready and enabled")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if lm, ok, _ := config.LocalModelConfigFor(id); !ok || !lm.Enabled {
		t.Fatalf("config after start = %+v ok=%v, want enabled", lm, ok)
	}
}

func TestLocalHubStartFailureIsReported(t *testing.T) {
	hub := newLocalHubFake(t)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)
	manifests := discovery.ChatManifestsForHost()
	if len(manifests) == 0 {
		t.Skip("no built-in chat model on this platform")
	}
	id := manifests[0].ModelID
	h.localHub.startFn = func(*tool.ProcessRegistry, string, int, int) error { return fmt.Errorf("boom: no weights") }

	if w := doLocalHub(t, mux, http.MethodPost, "/api/local/models/start", map[string]string{"id": id}); w.Code != http.StatusAccepted {
		t.Fatalf("start = %d", w.Code)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		var resp struct {
			Models []localModelView `json:"models"`
		}
		decodeLocalHub(t, doLocalHub(t, mux, http.MethodGet, "/api/local/models", nil), &resp)
		var msg string
		for _, m := range resp.Models {
			if m.ID == id && m.State == "stopped" {
				msg = m.Error
			}
		}
		if strings.Contains(msg, "boom") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("start error never reported")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A registered model with ContextSize 0 ("loaded from model", the full native
// context) starts with 0 and keeps 0 on disk. It must not be replaced by the
// default cap a new model gets.
func TestLocalHubStartKeepsZeroContextSizeForRegisteredModel(t *testing.T) {
	hub := newLocalHubFake(t)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)
	id := firstChatModelID(t)
	if err := config.SaveLocalModelConfig(id, false, 1, 0); err != nil {
		t.Fatalf("register: %v", err)
	}

	var started atomic.Bool
	var gotCtx atomic.Int64
	gotCtx.Store(-1)
	h.localHub.startFn = func(_ *tool.ProcessRegistry, _ string, _, contextSize int) error {
		gotCtx.Store(int64(contextSize))
		started.Store(true)
		return nil
	}
	h.localHub.probeFn = func(string, int) (discovery.InstanceInfo, bool) {
		return discovery.InstanceInfo{}, started.Load()
	}
	if w := doLocalHub(t, mux, http.MethodPost, "/api/local/models/start", map[string]string{"id": id}); w.Code != http.StatusAccepted {
		t.Fatalf("start = %d: %s", w.Code, w.Body.String())
	}
	waitLocalModelSettled(t, h, id)
	if got := gotCtx.Load(); got != 0 {
		t.Fatalf("start got contextSize %d, want 0 (loaded from model)", got)
	}
	lm, ok, err := config.LocalModelConfigFor(id)
	if err != nil || !ok || !lm.Enabled || lm.ContextSize != 0 {
		t.Fatalf("config after start = %+v ok=%v err=%v, want enabled with ContextSize 0", lm, ok, err)
	}
}

// A registered model whose port already accepts connections is never started
// over. A start would reap a busy server that missed the probe, or replace this
// process's record of a live server with one that has no process id.
func TestLocalHubStartWhileServerHoldsPortDoesNotStart(t *testing.T) {
	hub := newLocalHubFake(t)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)
	id := firstChatModelID(t)
	if err := config.SaveLocalModelConfig(id, true, 1, 0); err != nil {
		t.Fatalf("register: %v", err)
	}
	port, err := config.LocalModelPort(id)
	if err != nil {
		t.Fatalf("port: %v", err)
	}
	// The server answers on its port, misses the probe, and this process owns it.
	h.localGW.portHeldFn = func(_ string, p int) bool { return p == port }
	h.localHub.ownsFn = func(string) bool { return true }
	var starts atomic.Int32
	h.localHub.startFn = func(*tool.ProcessRegistry, string, int, int) error {
		starts.Add(1)
		return nil
	}

	if w := doLocalHub(t, mux, http.MethodPost, "/api/local/models/start", map[string]string{"id": id}); w.Code != http.StatusAccepted {
		t.Fatalf("start = %d: %s", w.Code, w.Body.String())
	}
	waitLocalModelSettled(t, h, id)
	if n := starts.Load(); n != 0 {
		t.Fatalf("start ran %d time(s) while its port was held, want 0", n)
	}
}

func TestLocalHubStopOfNotOwnedLiveServerIs409(t *testing.T) {
	hub := newLocalHubFake(t)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)
	const id = "local/elsewhere"
	if err := config.SaveLocalModelConfig(id, true, 1, config.DefaultLocalChatContextSize); err != nil {
		t.Fatal(err)
	}
	h.localHub.ownsFn = func(string) bool { return false }
	h.localHub.probeFn = func(string, int) (discovery.InstanceInfo, bool) { return discovery.InstanceInfo{}, true }
	stopped := false
	h.localHub.stopFn = func(string) error { stopped = true; return nil }

	w := doLocalHub(t, mux, http.MethodPost, "/api/local/models/stop", map[string]string{"id": id})
	if w.Code != http.StatusConflict {
		t.Fatalf("stop of another process's server = %d, want 409: %s", w.Code, w.Body.String())
	}
	if stopped {
		t.Fatal("stop was attempted on a server this process does not own")
	}
	if lm, _, _ := config.LocalModelConfigFor(id); !lm.Enabled {
		t.Fatal("a refused stop still disabled the model")
	}
}

// A busy server can miss the identity probe while it still holds its port.
// Remove must refuse rather than free that port for the next new model.
func TestLocalHubRemoveRefusesWhileUnprobedListenerHoldsPort(t *testing.T) {
	hub := newLocalHubFake(t)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)
	const id = "local/busy"
	if err := config.SaveLocalModelConfig(id, false, 1, 0); err != nil {
		t.Fatal(err)
	}
	port, err := config.LocalModelPort(id)
	if err != nil {
		t.Fatal(err)
	}
	h.localHub.probeFn = func(string, int) (discovery.InstanceInfo, bool) { return discovery.InstanceInfo{}, false }
	h.localGW.portHeldFn = func(_ string, p int) bool { return p == port }

	w := doLocalHub(t, mux, http.MethodPost, "/api/local/models/remove", map[string]string{"id": id})
	if w.Code != http.StatusConflict {
		t.Fatalf("remove while a listener holds port %d = %d, want 409: %s", port, w.Code, w.Body.String())
	}
	if _, ok, _ := config.LocalModelConfigFor(id); !ok {
		t.Fatal("a refused remove deleted the model config and freed its port")
	}
}

func TestLocalHubRemoveInstalledDeletesFilesAndConfig(t *testing.T) {
	hub := newLocalHubFake(t)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)

	id := discovery.InstalledModelID("acme/gone", "gone-Q4.gguf")
	path := filepath.Join(discovery.InstalledModelsDir(), "acme", "gone", "gone-Q4.gguf")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("GGUF gone"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := discovery.AddInstalledModel(discovery.InstalledModel{ID: id, Repo: "acme/gone", File: "gone-Q4.gguf", Path: path}); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveLocalModelConfig(id, false, 1, config.DefaultLocalChatContextSize); err != nil {
		t.Fatal(err)
	}

	if w := doLocalHub(t, mux, http.MethodPost, "/api/local/models/remove", map[string]string{"id": id}); w.Code != http.StatusNoContent {
		t.Fatalf("remove = %d: %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("model file still on disk: %v", err)
	}
	if installed, _ := discovery.ListInstalledModels(); len(installed) != 0 {
		t.Fatalf("index still lists %+v", installed)
	}
	if _, ok, _ := config.LocalModelConfigFor(id); ok {
		t.Fatal("config entry survived remove")
	}
	if w := doLocalHub(t, mux, http.MethodPost, "/api/local/models/remove", map[string]string{"id": id}); w.Code != http.StatusNotFound {
		t.Fatalf("second remove = %d, want 404", w.Code)
	}
}

func TestLocalHubRevealInstalledModelUsesIndexedPath(t *testing.T) {
	hub := newLocalHubFake(t)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)

	id := discovery.InstalledModelID("acme/shown", "shown-Q4.gguf")
	path := filepath.Join(discovery.InstalledModelsDir(), "acme", "shown", "shown-Q4.gguf")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("GGUF shown"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := discovery.AddInstalledModel(discovery.InstalledModel{ID: id, Repo: "acme/shown", File: "shown-Q4.gguf", Path: path}); err != nil {
		t.Fatal(err)
	}

	var gotPath string
	var gotIsDir bool
	orig := revealPathFn
	revealPathFn = func(absPath string, isDir bool) error {
		gotPath, gotIsDir = absPath, isDir
		return nil
	}
	t.Cleanup(func() { revealPathFn = orig })

	if w := doLocalHub(t, mux, http.MethodPost, "/api/local/models/reveal", map[string]string{"id": id}); w.Code != http.StatusNoContent {
		t.Fatalf("reveal = %d: %s", w.Code, w.Body.String())
	}
	if gotPath != path || gotIsDir {
		t.Fatalf("revealPathFn got (%q, dir=%v), want (%q, dir=false)", gotPath, gotIsDir, path)
	}

	// An id the installed index does not hold (a built-in, or a typo) must
	// never reach the file manager.
	gotPath = ""
	if w := doLocalHub(t, mux, http.MethodPost, "/api/local/models/reveal", map[string]string{"id": "local/phi-mini"}); w.Code != http.StatusNotFound {
		t.Fatalf("reveal of unknown id = %d, want 404: %s", w.Code, w.Body.String())
	}
	if gotPath != "" {
		t.Fatalf("unknown id reached revealPathFn with %q", gotPath)
	}
}

// ---- utilities --------------------------------------------------------------

// ---- review-fix regressions: Models lifecycle --------------------------------

// waitLocalModelSettled waits until no start is in flight for id.
func waitLocalModelSettled(t *testing.T, h *Handler, id string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for h.localStartingNow(id) {
		if time.Now().After(deadline) {
			t.Fatalf("start of %s never settled", id)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// writeLegacyLocalModelEntry writes a registered entry that has no port, the
// shape a config from before ports were persisted has.
func writeLegacyLocalModelEntry(t *testing.T, id string) {
	t.Helper()
	path, err := config.ActiveOcodeConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"local_models":{%q:{"enabled":false,"max_parallel":1,"context_size":0}}}`, id)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func firstChatModelID(t *testing.T) string {
	t.Helper()
	manifests := discovery.ChatManifestsForHost()
	if len(manifests) == 0 {
		t.Skip("no built-in chat model on this platform")
	}
	return manifests[0].ModelID
}

// Stop during a start stops the process the start spawned. The blocked start
// then fails by itself, and the model settles as stopped with no start error.
func TestLocalHubStopDuringStartStopsSpawnedProcess(t *testing.T) {
	hub := newLocalHubFake(t)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)
	id := firstChatModelID(t)

	entered := make(chan struct{})
	killed := make(chan struct{})
	var killOnce sync.Once
	h.localHub.startFn = func(*tool.ProcessRegistry, string, int, int) error {
		close(entered)
		<-killed
		return fmt.Errorf("local chat server process for %q exited before becoming healthy", id)
	}
	h.localHub.ownsFn = func(string) bool { return true }
	h.localHub.stopFn = func(string) error {
		killOnce.Do(func() { close(killed) })
		return nil
	}

	if w := doLocalHub(t, mux, http.MethodPost, "/api/local/models/start", map[string]string{"id": id}); w.Code != http.StatusAccepted {
		t.Fatalf("start = %d: %s", w.Code, w.Body.String())
	}
	<-entered
	if w := doLocalHub(t, mux, http.MethodPost, "/api/local/models/stop", map[string]string{"id": id}); w.Code != http.StatusAccepted {
		t.Fatalf("stop during start = %d, want 202: %s", w.Code, w.Body.String())
	}
	waitLocalModelSettled(t, h, id)

	var resp struct {
		Models []localModelView `json:"models"`
	}
	decodeLocalHub(t, doLocalHub(t, mux, http.MethodGet, "/api/local/models", nil), &resp)
	for _, m := range resp.Models {
		if m.ID == id && (m.State != "stopped" || m.Error != "") {
			t.Fatalf("after stop during start: state=%q error=%q, want stopped with no error", m.State, m.Error)
		}
	}
	if lm, _, _ := config.LocalModelConfigFor(id); lm.Enabled {
		t.Fatal("a stop during start left the model enabled")
	}
}

// Before a process exists (the engine binary is still being fetched) a stop
// cannot act, so it is refused and the start keeps running.
func TestLocalHubStopDuringStartBeforeSpawnIs409(t *testing.T) {
	hub := newLocalHubFake(t)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)
	id := firstChatModelID(t)

	entered := make(chan struct{})
	release := make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
	})
	h.localHub.startFn = func(*tool.ProcessRegistry, string, int, int) error {
		close(entered)
		<-release
		return nil
	}
	h.localHub.ownsFn = func(string) bool { return false }

	if w := doLocalHub(t, mux, http.MethodPost, "/api/local/models/start", map[string]string{"id": id}); w.Code != http.StatusAccepted {
		t.Fatalf("start = %d: %s", w.Code, w.Body.String())
	}
	<-entered
	w := doLocalHub(t, mux, http.MethodPost, "/api/local/models/stop", map[string]string{"id": id})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "still being prepared") {
		t.Fatalf("stop before spawn = %d %s, want 409 saying the engine is still being prepared", w.Code, w.Body.String())
	}
	if !h.localStartingNow(id) {
		t.Fatal("a refused stop ended the start")
	}
	close(release)
	waitLocalModelSettled(t, h, id)
}

// A failed start must not leave a new model persisted as enabled.
func TestLocalHubStartFailureLeavesNewModelDisabled(t *testing.T) {
	hub := newLocalHubFake(t)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)
	id := firstChatModelID(t)
	h.localHub.startFn = func(*tool.ProcessRegistry, string, int, int) error { return fmt.Errorf("boom: no weights") }

	if w := doLocalHub(t, mux, http.MethodPost, "/api/local/models/start", map[string]string{"id": id}); w.Code != http.StatusAccepted {
		t.Fatalf("start = %d", w.Code)
	}
	waitLocalModelSettled(t, h, id)
	lm, ok, err := config.LocalModelConfigFor(id)
	if err != nil || !ok {
		t.Fatalf("model not registered after a failed start: ok=%v err=%v", ok, err)
	}
	if lm.Enabled {
		t.Fatal("a failed start left the model persisted as enabled")
	}
}

// A failed start must not turn off a model the user already had enabled.
func TestLocalHubStartFailureKeepsEnabledModelEnabled(t *testing.T) {
	hub := newLocalHubFake(t)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)
	id := firstChatModelID(t)
	if err := config.SaveLocalModelConfig(id, true, 1, config.DefaultLocalChatContextSize); err != nil {
		t.Fatal(err)
	}
	h.localHub.startFn = func(*tool.ProcessRegistry, string, int, int) error { return fmt.Errorf("boom: no weights") }

	if w := doLocalHub(t, mux, http.MethodPost, "/api/local/models/start", map[string]string{"id": id}); w.Code != http.StatusAccepted {
		t.Fatalf("start = %d", w.Code)
	}
	waitLocalModelSettled(t, h, id)
	if lm, _, _ := config.LocalModelConfigFor(id); !lm.Enabled {
		t.Fatal("a failed start turned off a model the user had enabled")
	}
}

// Stop and remove use the assigned port, not the port field of a legacy entry.
func TestLocalHubStopProbesAssignedPortForLegacyEntry(t *testing.T) {
	hub := newLocalHubFake(t)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)
	const id = "local/legacy-port"
	writeLegacyLocalModelEntry(t, id)
	var probed []int
	h.localHub.probeFn = func(_ string, port int) (discovery.InstanceInfo, bool) {
		probed = append(probed, port)
		return discovery.InstanceInfo{}, port > 0
	}

	w := doLocalHub(t, mux, http.MethodPost, "/api/local/models/stop", map[string]string{"id": id})
	if w.Code != http.StatusConflict {
		t.Fatalf("stop with a live server on the assigned port = %d, want 409: %s", w.Code, w.Body.String())
	}
	if len(probed) == 0 || probed[0] != config.LocalModelPortRangeStart {
		t.Fatalf("probed ports = %v, want the assigned port %d", probed, config.LocalModelPortRangeStart)
	}
}

// A remove claim refuses a start, so a start cannot spawn into files being
// deleted, and a second remove is refused while the first runs.
func TestLocalHubRemoveClaimBlocksStartAndSecondRemove(t *testing.T) {
	hub := newLocalHubFake(t)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)
	id := firstChatModelID(t)
	started := false
	h.localHub.startFn = func(*tool.ProcessRegistry, string, int, int) error { started = true; return nil }
	h.localHub.modelsMu.Lock()
	h.localHub.removing = map[string]bool{id: true}
	h.localHub.modelsMu.Unlock()

	if w := doLocalHub(t, mux, http.MethodPost, "/api/local/models/start", map[string]string{"id": id}); w.Code != http.StatusConflict {
		t.Fatalf("start during remove = %d, want 409: %s", w.Code, w.Body.String())
	}
	if w := doLocalHub(t, mux, http.MethodPost, "/api/local/models/remove", map[string]string{"id": id}); w.Code != http.StatusConflict {
		t.Fatalf("second remove = %d, want 409: %s", w.Code, w.Body.String())
	}
	if started {
		t.Fatal("a start ran while the model was being removed")
	}
}

// A remove publishes "removed" so a client that missed the list change can
// reconcile without a page reload.
func TestLocalHubRemovePublishesRemovedState(t *testing.T) {
	hub := newLocalHubFake(t)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)
	const id = "local/removed-event"
	if err := config.SaveLocalModelConfig(id, false, 1, config.DefaultLocalChatContextSize); err != nil {
		t.Fatal(err)
	}
	sub := h.bus.Subscribe(nil)
	defer h.bus.Unsubscribe(sub)

	if w := doLocalHub(t, mux, http.MethodPost, "/api/local/models/remove", map[string]string{"id": id}); w.Code != http.StatusNoContent {
		t.Fatalf("remove = %d: %s", w.Code, w.Body.String())
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case env := <-sub:
			if env.Event != "local_model_state" {
				continue
			}
			if ev, ok := env.Data.(localModelStateEvent); ok && ev.ID == id && ev.State == "removed" {
				return
			}
		case <-deadline:
			t.Fatal("no local_model_state removed event was published")
		}
	}
}

// The config mirror follows a start, so the config endpoints never serve a
// model set older than the one on disk.
func TestLocalHubStartUpdatesConfigMirror(t *testing.T) {
	hub := newLocalHubFake(t)
	h := newLocalHubTestHandler(t, hub)
	h.mu.Lock()
	h.cfg = &config.Config{}
	h.mu.Unlock()
	mux := localHubMux(h)
	id := firstChatModelID(t)

	if w := doLocalHub(t, mux, http.MethodPost, "/api/local/models/start", map[string]string{"id": id}); w.Code != http.StatusAccepted {
		t.Fatalf("start = %d", w.Code)
	}
	waitLocalModelSettled(t, h, id)
	h.mu.Lock()
	lm, ok := h.cfg.Ocode.LocalModels[id]
	h.mu.Unlock()
	if !ok {
		t.Fatalf("config mirror does not contain %s after a start", id)
	}
	if !lm.Enabled {
		t.Fatal("config mirror shows the model disabled after a successful start")
	}
}

// ---- review-fix regressions: download cancel at the last moment --------------

// A cancel of a job that is verifying is refused, and the job keeps verifying.
func TestLocalHubCancelRefusedWhileVerifying(t *testing.T) {
	hub := newLocalHubFake(t)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)
	const jobID = "job-verifying"
	d := &h.localHub.downloads
	d.mu.Lock()
	if d.jobs == nil {
		d.jobs = map[string]*localDownloadJob{}
	}
	d.jobs[jobID] = &localDownloadJob{view: localDownloadView{ID: jobID, Repo: "acme/x", File: "x.gguf", State: localJobVerifying}}
	d.mu.Unlock()

	w := doLocalHub(t, mux, http.MethodDelete, "/api/local/downloads/"+jobID, nil)
	if w.Code != http.StatusConflict {
		t.Fatalf("cancel of a verifying job = %d, want 409: %s", w.Code, w.Body.String())
	}
	d.mu.Lock()
	state := d.jobs[jobID].view.State
	d.mu.Unlock()
	if state != localJobVerifying {
		t.Fatalf("state after refused cancel = %q, want verifying", state)
	}
}

// A cancel that arrives after the bytes are in is refused, so the job completes
// and the model is registered. The hook fires at the verifying point.
func TestLocalHubCancelAtVerifyingIsRefusedAndJobCompletes(t *testing.T) {
	hub := newLocalHubFake(t)
	tinyRepo(t, hub)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)
	cancelCode := 0
	sawVerifying := false
	h.localHub.verifyingHook = func(string) {
		d := &h.localHub.downloads
		d.mu.Lock()
		jobID := ""
		for _, j := range d.jobs {
			if j.view.State == localJobVerifying {
				jobID = j.view.ID
			}
		}
		d.mu.Unlock()
		sawVerifying = jobID != ""
		cancelCode = doLocalHub(t, mux, http.MethodDelete, "/api/local/downloads/"+jobID, nil).Code
	}

	id := startLocalHubDownload(t, mux, "acme/tiny", "tiny-Q4.gguf", "")
	job := waitLocalHubJob(t, mux, id)
	if !sawVerifying {
		t.Fatal("the job never reached the verifying state before registration")
	}
	if cancelCode != http.StatusConflict {
		t.Fatalf("cancel while verifying = %d, want 409", cancelCode)
	}
	if job.State != localJobCompleted {
		t.Fatalf("state = %q (%s), want completed", job.State, job.Error)
	}
	installed, err := discovery.ListInstalledModels()
	if err != nil || len(installed) != 1 {
		t.Fatalf("installed = %+v err=%v, want the model registered", installed, err)
	}
}

func TestLocalHubClassifyFile(t *testing.T) {
	cases := []struct {
		path, sha            string
		downloadable, mmproj bool
	}{
		{"model-Q4.gguf", "abc", true, false},
		{"Model-Q4.GGUF", "abc", true, false},
		{"model-Q4.gguf", "", false, false},
		{"mmproj-model-f16.gguf", "abc", false, true},
		{"sub/MMProj-x.gguf", "abc", false, true},
		{"model-00001-of-00003.gguf", "abc", false, false},
		{"README.md", "abc", false, false},
	}
	for _, c := range cases {
		d, m := classifyLocalFile(c.path, c.sha)
		if d != c.downloadable || m != c.mmproj {
			t.Errorf("classify(%q, %q) = %v,%v want %v,%v", c.path, c.sha, d, m, c.downloadable, c.mmproj)
		}
	}
}

func TestLocalModelDestStaysInsideRoot(t *testing.T) {
	root := t.TempDir()
	if _, err := localModelDest(root, "acme/x", "../../evil.gguf"); err == nil {
		t.Error("traversal accepted")
	}
	if _, err := localModelDest(root, "acme/x", "../../y/evil.gguf"); err == nil {
		t.Error("sibling-repo escape accepted")
	}
	dest, err := localModelDest(root, "acme/x", "sub/model.gguf")
	if err != nil || dest != filepath.Join(root, "acme", "x", "sub", "model.gguf") {
		t.Errorf("dest = %q, %v", dest, err)
	}
}

// A file name that fails discovery.ValidModelFilePath is refused with 400 before
// the Hugging Face listing is fetched: the fake must see no request at all.
func TestLocalHubDownloadRejectsUnsafeFileNameBeforeNetwork(t *testing.T) {
	hub := newLocalHubFake(t)
	hub.addRepo("acme/odd", map[string]*localHubFakeFile{
		"ok.gguf":         {content: []byte("GGUF plain model")},
		"a;rm -rf x.gguf": {content: []byte("GGUF shell bait")},
		"{port}.gguf":     {content: []byte("GGUF placeholder bait")},
	})
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)

	before := hub.requestCount()
	for _, body := range []map[string]string{
		{"repo": "acme/odd", "file": "a;rm -rf x.gguf"},
		{"repo": "acme/odd", "file": "{port}.gguf"},
		{"repo": "acme/odd", "file": "ok.gguf", "mmproj_file": "{port}.gguf"},
	} {
		if w := doLocalHub(t, mux, http.MethodPost, "/api/local/downloads", body); w.Code != http.StatusBadRequest {
			t.Errorf("POST %v = %d, want 400: %s", body, w.Code, w.Body.String())
		}
	}
	if n := hub.requestCount() - before; n != 0 {
		t.Fatalf("fake Hugging Face server saw %d requests for refused names, want 0", n)
	}
}

func TestLocalHubCatalogFilesMarksUnsafeNamesNotDownloadable(t *testing.T) {
	hub := newLocalHubFake(t)
	hub.addRepo("acme/odd", map[string]*localHubFakeFile{
		"plain-Q4.gguf":   {content: []byte("GGUF plain model")},
		"a;rm -rf x.gguf": {content: []byte("GGUF shell bait")},
		"{port}.gguf":     {content: []byte("GGUF placeholder bait")},
	})
	h := newLocalHubTestHandler(t, hub)

	w := doLocalHub(t, localHubMux(h), http.MethodGet, "/api/local/catalog/files?repo=acme/odd", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("files = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Files []catalogFileView `json:"files"`
	}
	decodeLocalHub(t, w, &resp)
	got := map[string]bool{}
	for _, f := range resp.Files {
		got[f.Path] = f.Downloadable
	}
	want := map[string]bool{"plain-Q4.gguf": true, "a;rm -rf x.gguf": false, "{port}.gguf": false}
	for name, downloadable := range want {
		if v, ok := got[name]; !ok || v != downloadable {
			t.Errorf("%s: listed=%v downloadable=%v, want downloadable=%v", name, ok, v, downloadable)
		}
	}
}

// A sibling's removal must not delete a projector that a download is verifying
// for another model. The removal runs from the download's verifying hook, which
// is the window after the projector is claimed and before the second model is
// registered. The projector must survive, and the second model must reference it.
func TestLocalHubSiblingRemoveKeepsProjectorClaimedByDownload(t *testing.T) {
	hub := newLocalHubFake(t)
	_, mmproj := tinyRepo(t, hub)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)

	const sibFile = "tiny-Q4.gguf"
	const newFile = "second-Q4.gguf"
	sibID := discovery.InstalledModelID("acme/tiny", sibFile)
	secondID := discovery.InstalledModelID("acme/tiny", newFile)
	dir := filepath.Join(discovery.InstalledModelsDir(), "acme", "tiny")
	modelPath := filepath.Join(dir, sibFile)
	mmPath := filepath.Join(dir, "tiny-mmproj-f16.gguf")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(modelPath, []byte("GGUF sibling"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mmPath, mmproj, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := discovery.AddInstalledModel(discovery.InstalledModel{ID: sibID, Repo: "acme/tiny", File: sibFile, Path: modelPath, MMProjPath: mmPath}); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveLocalModelConfig(sibID, false, 1, config.DefaultLocalChatContextSize); err != nil {
		t.Fatal(err)
	}

	var removeCode int
	h.localHub.verifyingHook = func(id string) {
		if id != secondID {
			return
		}
		w := doLocalHub(t, mux, http.MethodPost, "/api/local/models/remove", map[string]string{"id": sibID})
		removeCode = w.Code
	}
	id := startLocalHubDownload(t, mux, "acme/tiny", newFile, "tiny-mmproj-f16.gguf")
	job := waitLocalHubJob(t, mux, id)
	if job.State != localJobCompleted {
		t.Fatalf("state = %q (%s)", job.State, job.Error)
	}
	if removeCode != http.StatusNoContent {
		t.Fatalf("sibling remove during the download = %d, want 204", removeCode)
	}
	if got, err := os.ReadFile(mmPath); err != nil || !bytes.Equal(got, mmproj) {
		t.Fatalf("projector claimed by the download was deleted or changed: %v", err)
	}
	installed, err := discovery.ListInstalledModels()
	if err != nil || len(installed) != 1 {
		t.Fatalf("installed = %+v (err %v), want only the new model", installed, err)
	}
	if installed[0].ID != secondID || installed[0].MMProjPath != mmPath {
		t.Fatalf("new entry = %+v, want it to reference %s", installed[0], mmPath)
	}
}

// fitGiB is one gibibyte, the unit the memory figures are checked in.
const fitGiB = 1 << 30

// catalogFilesResponse calls catalog/files for repo and returns its rows by
// path and the reported memory_bytes.
func catalogFilesResponse(t *testing.T, mux http.Handler, repo string) (map[string]catalogFileView, uint64) {
	t.Helper()
	w := doLocalHub(t, mux, http.MethodGet, "/api/local/catalog/files?repo="+repo, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("catalog/files = %d: %s", w.Code, w.Body.String())
	}
	var resp struct {
		Files       []catalogFileView `json:"files"`
		MemoryBytes uint64            `json:"memory_bytes"`
	}
	decodeLocalHub(t, w, &resp)
	rows := map[string]catalogFileView{}
	for _, f := range resp.Files {
		rows[f.Path] = f
	}
	return rows, resp.MemoryBytes
}

// The weights are the model file's own size. The projector is not counted: it is
// fetched only when the client sends mmproj_file.
func TestLocalHubCatalogFilesFitClasses(t *testing.T) {
	hub := newLocalHubFake(t)
	model, _ := tinyRepo(t, hub)
	weights := uint64(len(model))
	cases := []struct {
		name    string
		total   uint64
		unified bool
		wantFit string
		// wantRAM is the ram_bytes figure: Required on unified memory, Ideal on RAM-only.
		wantRAM uint64
	}{
		{"unified full", 32 * fitGiB, true, "full", weights + weights/20},
		{"unified partial at required boundary", weights + weights/20, true, "partial", weights + weights/20},
		{"unified too large", weights / 2, true, "too_large", weights + weights/20},
		{"RAM-only no claim", 16 * fitGiB, false, "", weights + weights/10 + fitGiB},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newLocalHubTestHandler(t, hub)
			h.localHub.memoryFn = func() (uint64, bool, error) { return tc.total, tc.unified, nil }
			rows, memory := catalogFilesResponse(t, localHubMux(h), "acme/tiny")
			if memory != tc.total {
				t.Fatalf("memory_bytes = %d, want %d", memory, tc.total)
			}
			f := rows["tiny-Q4.gguf"]
			if f.Fit != tc.wantFit {
				t.Errorf("fit = %q, want %q", f.Fit, tc.wantFit)
			}
			if want := weights + weights/10 + fitGiB; f.IdealBytes != want {
				t.Errorf("ideal_bytes = %d, want %d", f.IdealBytes, want)
			}
			if want := weights + weights/20; f.RequiredBytes != want {
				t.Errorf("required_bytes = %d, want %d", f.RequiredBytes, want)
			}
			if f.RAMBytes != tc.wantRAM {
				t.Errorf("ram_bytes = %d, want %d", f.RAMBytes, tc.wantRAM)
			}
			if p := rows["tiny-mmproj-f16.gguf"]; p.Fit != "" || p.RequiredBytes != 0 {
				t.Errorf("projector row carries fit figures: %+v", p)
			}
			if p := rows["README.md"]; p.Fit != "" || p.IdealBytes != 0 {
				t.Errorf("non-model row carries fit figures: %+v", p)
			}
		})
	}
}

// A failed memory read is logged and the listing still answers 200. With no
// total, ClassifyFit makes no claim, so no file carries a fit.
func TestLocalHubCatalogFilesMemoryErrorLeavesFitUnknown(t *testing.T) {
	hub := newLocalHubFake(t)
	tinyRepo(t, hub)
	h := newLocalHubTestHandler(t, hub)
	h.localHub.memoryFn = func() (uint64, bool, error) { return 0, false, errors.New("sysctl failed") }
	rows, memory := catalogFilesResponse(t, localHubMux(h), "acme/tiny")
	if memory != 0 {
		t.Fatalf("memory_bytes = %d, want 0 when unknown", memory)
	}
	if f := rows["tiny-Q4.gguf"]; f.Fit != "" {
		t.Fatalf("fit = %q, want no claim", f.Fit)
	}
}

func TestLocalHubCatalogCard(t *testing.T) {
	hub := newLocalHubFake(t)
	tinyRepo(t, hub)
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)

	w := doLocalHub(t, mux, http.MethodGet, "/api/local/catalog/card?repo=acme/tiny", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("card = %d: %s", w.Code, w.Body.String())
	}
	var card struct {
		Markdown string `json:"markdown"`
	}
	decodeLocalHub(t, w, &card)
	if card.Markdown != "# tiny" {
		t.Errorf("markdown = %q, want %q", card.Markdown, "# tiny")
	}

	// A repo with no README is a real state: 200 with empty markdown.
	w = doLocalHub(t, mux, http.MethodGet, "/api/local/catalog/card?repo=acme/nocard", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("card for a repo with no README = %d, want 200: %s", w.Code, w.Body.String())
	}
	decodeLocalHub(t, w, &card)
	if card.Markdown != "" {
		t.Errorf("markdown for a repo with no README = %q, want empty", card.Markdown)
	}

	for _, target := range []string{"/api/local/catalog/card", "/api/local/catalog/card?repo=../etc", "/api/local/catalog/card?repo=noslash"} {
		if w := doLocalHub(t, mux, http.MethodGet, target, nil); w.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", target, w.Code)
		}
	}
}

func TestLocalHubCatalogArch(t *testing.T) {
	hub := newLocalHubFake(t)
	tinyRepo(t, hub)
	hub.addRepo("acme/dense", map[string]*localHubFakeFile{"dense-Q4.gguf": {content: []byte("dense model")}})
	hub.addRepo("acme/plain", map[string]*localHubFakeFile{})
	hub.architectures["acme/tiny"] = "qwen3moe"
	hub.architectures["acme/dense"] = "llama"
	h := newLocalHubTestHandler(t, hub)
	mux := localHubMux(h)

	cases := []struct {
		repo string
		arch string
		moe  bool
	}{
		{"acme/tiny", "qwen3moe", true},
		{"acme/dense", "llama", false},
		{"acme/plain", "", false},
	}
	for _, c := range cases {
		w := doLocalHub(t, mux, http.MethodGet, "/api/local/catalog/arch?repo="+c.repo, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("arch for %s = %d: %s", c.repo, w.Code, w.Body.String())
		}
		var got struct {
			Architecture string `json:"architecture"`
			MoE          bool   `json:"moe"`
		}
		decodeLocalHub(t, w, &got)
		if got.Architecture != c.arch || got.MoE != c.moe {
			t.Errorf("arch for %s = %+v, want architecture %q moe %v", c.repo, got, c.arch, c.moe)
		}
	}

	for _, target := range []string{"/api/local/catalog/arch", "/api/local/catalog/arch?repo=../etc", "/api/local/catalog/arch?repo=noslash"} {
		if w := doLocalHub(t, mux, http.MethodGet, target, nil); w.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400", target, w.Code)
		}
	}
}

func TestLocalHubCatalogCombinedFormatKeepsGGUFAndMLXRows(t *testing.T) {
	hub := newLocalHubFake(t)
	hub.catalog = []map[string]any{
		{"id": "acme/gguf-one", "author": "acme", "downloads": 3, "tags": []string{"gguf"}},
		{"id": "acme/mlx-one", "author": "acme", "downloads": 2, "tags": []string{"mlx", "safetensors"}},
		{"id": "acme/other", "author": "acme", "downloads": 1, "tags": []string{"safetensors"}},
	}
	h := newLocalHubTestHandler(t, hub)

	w := doLocalHub(t, localHubMux(h), http.MethodGet, "/api/local/catalog?format=gguf/mlx", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("catalog = %d: %s", w.Code, w.Body.String())
	}
	var page struct {
		Models []struct {
			ID string `json:"id"`
		} `json:"models"`
	}
	decodeLocalHub(t, w, &page)
	var ids []string
	for _, m := range page.Models {
		ids = append(ids, m.ID)
	}
	if want := []string{"acme/gguf-one", "acme/mlx-one"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("combined listing ids = %v, want %v", ids, want)
	}
}
