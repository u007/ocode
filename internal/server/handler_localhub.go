package server

// Models view backend: browse Hugging Face GGUF files, download them into the
// installed-models directory, and start/stop/remove local chat models on THIS
// machine. Nothing here is project- or session-scoped and no route takes ?host=.
//
// Locking: h.mu is taken only by syncLocalModelsFromDisk, for one assignment.
// Each piece of hub state has its own mutex (localHubState), and no lock is
// held across a network call, a download, a model start or a config write.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/auth"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/discovery"
	"github.com/u007/ocode/internal/localhub"
	"github.com/u007/ocode/internal/tool"
)

const (
	localHubDefaultBase = "https://huggingface.co"

	localCatalogTimeout  = 20 * time.Second
	localVerifiedTimeout = 4 * time.Second
	// localVerifiedConcurrency caps the organization lookups one search runs.
	localVerifiedConcurrency = 6
	// localVerifiedFailTTL is how long a failed organization lookup counts as
	// "not verified" before it is asked again.
	localVerifiedFailTTL    = 60 * time.Second
	localModelProbeDeadline = 2500 * time.Millisecond
	localRequestBodyLimit   = 64 << 10

	localDefaultLimit = 30
	localMaxLimit     = 100

	localJobQueued      = "queued"
	localJobDownloading = "downloading"
	localJobVerifying   = "verifying"
	localJobCompleted   = "completed"
	localJobFailed      = "failed"
	localJobCancelled   = "cancelled"
)

// localHubState is the Models view's server state. The zero value is usable.
// The unexported function fields are test seams: nil means the real
// implementation, so tests override only what they need.
type localHubState struct {
	// baseURL is the Hugging Face origin. Empty means localHubDefaultBase.
	baseURL string
	// startFn, probeFn, ownsFn and stopFn stand in for
	// agent.StartLocalModelInstanceWithProcs, discovery.ProbeModelInstance,
	// discovery.OwnsModelInstance and discovery.StopModelInstance.
	startFn func(procs *tool.ProcessRegistry, id string, maxParallel, contextSize int) error
	probeFn func(id string, port int) (discovery.InstanceInfo, bool)
	ownsFn  func(id string) bool
	stopFn  func(id string) error
	// supportedFn reports whether this platform has a pinned llama-server, so a
	// downloaded model can start. Nil means the running host.
	supportedFn func() bool
	// memoryFn reports this machine's total memory and whether its GPU shares
	// that memory. Nil means the running host.
	memoryFn func() (total uint64, unified bool, err error)
	// verifyingHook, when set, runs in a download runner right after its job
	// moves to "verifying" and before the model is registered. Tests use it to
	// cancel at the last moment; production leaves it nil.
	verifyingHook func(id string)

	procsOnce sync.Once
	procs     *tool.ProcessRegistry

	dlOnce sync.Once
	dlHTTP *http.Client

	downloads localDownloads

	verifiedMu sync.Mutex
	verified   map[string]bool // lower-case owner -> verified; successful lookups, cached for the process
	// verifiedFailed holds failed lookups as "not verified" until the given
	// time, so a flaky organization endpoint is not asked again on every search.
	verifiedFailed map[string]time.Time

	// modelsMu guards the per-id maps below. starting marks an id whose start
	// goroutine is in flight; startErr keeps the last start error per id;
	// stopping marks a start a user stopped while it was in flight; removing
	// claims an id for a remove, so a start cannot spawn into its files.
	modelsMu sync.Mutex
	starting map[string]bool
	startErr map[string]string
	stopping map[string]bool
	removing map[string]bool

	// admitMu serialises gateway cold-start admission (admitLocalGatewayStart):
	// the loaded-model count and the start claim it gates happen under it. It is
	// taken before modelsMu, never after, and never by a joiner or a proxied
	// request.
	admitMu sync.Mutex
}

// localDownloads is the in-memory download job table. Destination claims live in
// discovery (ClaimInstallPaths), where the installed store can see them.
type localDownloads struct {
	mu   sync.Mutex
	jobs map[string]*localDownloadJob
	seq  uint64
	// wg tracks runner goroutines so tests can wait for them to exit.
	wg sync.WaitGroup
}

// localDownloadJob is one download. view is what the SPA sees, and every
// write to it happens under localDownloads.mu.
type localDownloadJob struct {
	view   localDownloadView
	seq    uint64
	ctx    context.Context
	cancel context.CancelFunc
}

// localDownloadView is the wire shape of a DownloadJob.
type localDownloadView struct {
	ID         string `json:"id"`
	Repo       string `json:"repo"`
	File       string `json:"file"`
	MMProjFile string `json:"mmproj_file"`
	Done       int64  `json:"done"`
	Total      int64  `json:"total"`
	State      string `json:"state"`
	Error      string `json:"error"`
	ModelID    string `json:"model_id"`
}

// localDownloadPlan is a validated download request: the exact listing entries,
// their destinations and their specs. The runner only sees this plan.
type localDownloadPlan struct {
	id     string
	repo   string
	file   string
	model  localDownloadFile
	mmproj *localDownloadFile
}

type localDownloadFile struct {
	spec localhub.DownloadSpec // URL, Header, Dest and SHA256 are set
	size int64                 // listed size, used for the progress total
}

type catalogModelView struct {
	ID           string   `json:"id"`
	Author       string   `json:"author"`
	Downloads    int64    `json:"downloads"`
	Likes        int64    `json:"likes"`
	Gated        bool     `json:"gated"`
	Trust        []string `json:"trust"`
	Tags         []string `json:"tags"`
	PipelineTag  string   `json:"pipeline_tag"`
	LastModified string   `json:"last_modified"`
}

type catalogFileView struct {
	Path         string `json:"path"`
	Size         int64  `json:"size"`
	SHA256       string `json:"sha256"`
	Downloadable bool   `json:"downloadable"`
	Installed    bool   `json:"installed"`
	MMProj       bool   `json:"mmproj"`
	// Fit and the three byte figures are set only for downloadable model files.
	// Fit is "" when the machine's memory is unknown or the file is not
	// classed as too large on a RAM-only host.
	Fit           string `json:"fit,omitempty"`
	RequiredBytes uint64 `json:"required_bytes,omitempty"`
	IdealBytes    uint64 `json:"ideal_bytes,omitempty"`
	RAMBytes      uint64 `json:"ram_bytes,omitempty"`
}

type localModelView struct {
	ID          string `json:"id"`
	Source      string `json:"source"`
	Repo        string `json:"repo"`
	File        string `json:"file"`
	Size        int64  `json:"size"`
	Engine      string `json:"engine"`
	Registered  bool   `json:"registered"`
	Enabled     bool   `json:"enabled"`
	Port        int    `json:"port"`
	MaxParallel int    `json:"max_parallel"`
	ContextSize int    `json:"context_size"`
	State       string `json:"state"`
	Error       string `json:"error"`
}

type localModelStateEvent struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Error string `json:"error"`
}

// localRepoRe is owner/name built from the same segment allowlist localhub
// enforces. It is checked here too so a bad repo is a 400, not a 502.
var localRepoRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,95}/[A-Za-z0-9][A-Za-z0-9._-]{0,95}$`)

// splitGGUFRe matches one part of a split GGUF, such as name-00001-of-00003.gguf.
var splitGGUFRe = regexp.MustCompile(`-\d{5}-of-\d{5}\.gguf$`)

// ---- helpers ----------------------------------------------------------------

func (h *Handler) localHubBase() string {
	if h.localHub.baseURL != "" {
		return h.localHub.baseURL
	}
	return localHubDefaultBase
}

// localHubToken is the Hugging Face credential, or "" when none is stored. The
// token is sent only to the Hugging Face origin (localhub enforces that).
func localHubToken() string {
	if cred, ok := auth.Get("huggingface"); ok {
		return cred.Key
	}
	return ""
}

func (h *Handler) newLocalHub(httpClient *http.Client) *localhub.HFClient {
	return &localhub.HFClient{BaseURL: h.localHubBase(), HTTP: httpClient, Token: localHubToken()}
}

// localDownloadClient is shared by every download. It has NO overall timeout,
// because a multi-gigabyte file can take many minutes, but it does bound the
// dial, the TLS handshake and the wait for response headers.
func (h *Handler) localDownloadClient() *http.Client {
	h.localHub.dlOnce.Do(func() {
		h.localHub.dlHTTP = &http.Client{Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout:   15 * time.Second,
			ResponseHeaderTimeout: 60 * time.Second,
			IdleConnTimeout:       90 * time.Second,
			ForceAttemptHTTP2:     true,
		}}
	})
	return h.localHub.dlHTTP
}

// localProcs is the process registry this server supervises local model
// servers with. It is created on first use.
func (h *Handler) localProcs() *tool.ProcessRegistry {
	h.localHub.procsOnce.Do(func() {
		h.localHub.procs = tool.NewProcessRegistry()
	})
	return h.localHub.procs
}

func (h *Handler) localStart(procs *tool.ProcessRegistry, id string, maxParallel, contextSize int) error {
	if h.localHub.startFn != nil {
		return h.localHub.startFn(procs, id, maxParallel, contextSize)
	}
	return agent.StartLocalModelInstanceWithProcs(procs, id, maxParallel, contextSize)
}

func (h *Handler) localOwns(id string) bool {
	if h.localHub.ownsFn != nil {
		return h.localHub.ownsFn(id)
	}
	return discovery.OwnsModelInstance(id)
}

// localStop stops the server this process spawned for id, through the registry
// that spawned it (discovery remembers it).
func (h *Handler) localStop(id string) error {
	if h.localHub.stopFn != nil {
		return h.localHub.stopFn(id)
	}
	return discovery.StopModelInstance(id)
}

// syncLocalModelsFromDisk re-reads the registered local models from disk into
// h.cfg, so the config endpoints agree with what the Models view just wrote.
// The disk read happens before h.mu is taken; the lock covers only the
// assignment. Callers run it after every write to the local-model config.
func (h *Handler) syncLocalModelsFromDisk() {
	models, err := config.LocalModelConfigs()
	if err != nil {
		log.Printf("localhub: re-read local model config: %v", err)
		return
	}
	if models == nil {
		models = map[string]config.LocalModelConfig{}
	}
	h.mu.Lock()
	if h.cfg != nil {
		h.cfg.Ocode.LocalModels = models
	}
	h.mu.Unlock()
}

// probeLocalModel reports whether a live server answers for id on port.
func (h *Handler) probeLocalModel(id string, port int) bool {
	if port <= 0 {
		return false
	}
	if h.localHub.probeFn != nil {
		_, ok := h.localHub.probeFn(id, port)
		return ok
	}
	_, ok := discovery.ProbeModelInstance(id, port)
	return ok
}

// probeLocalModels probes every target concurrently and returns the ids that
// answered. Each probe is bounded by localModelProbeDeadline: a probe still
// running at the deadline counts as not live, and it finishes into a buffered
// channel, so nothing blocks on it.
func (h *Handler) probeLocalModels(targets map[string]int) map[string]bool {
	live := map[string]bool{}
	if len(targets) == 0 {
		return live
	}
	type result struct {
		id string
		ok bool
	}
	ch := make(chan result, len(targets))
	for id, port := range targets {
		crashguard.Go(func() {
			ch <- result{id: id, ok: h.probeLocalModel(id, port)}
		})
	}
	timer := time.NewTimer(localModelProbeDeadline)
	defer timer.Stop()
	for range targets {
		select {
		case res := <-ch:
			if res.ok {
				live[res.id] = true
			}
		case <-timer.C:
			return live
		}
	}
	return live
}

func (h *Handler) publishLocalModelState(id, state, errMsg string) {
	h.bus.Publish("local_model_state", "", "", localModelStateEvent{ID: id, State: state, Error: errMsg})
}

// writeLocalHubError maps a Hugging Face failure to a response. An upstream
// 401 or 403 is a 403 that names huggingface, NEVER a 401: the SPA reads any
// 401 as its own login failure.
func writeLocalHubError(w http.ResponseWriter, what string, err error) {
	switch {
	case errors.Is(err, localhub.ErrUnauthorized):
		writeError(w, http.StatusForbidden, "huggingface refused access: this repository is gated or needs a token")
	case errors.Is(err, localhub.ErrRateLimited):
		writeError(w, http.StatusTooManyRequests, "huggingface rate limit reached; try again later")
	default:
		log.Printf("localhub: %s: %v", what, err)
		writeError(w, http.StatusBadGateway, "could not reach huggingface: "+err.Error())
	}
}

// classifyLocalFile applies the listing rules. downloadable needs a GGUF name, a
// sha256, no mmproj in the name and no split-part suffix. mmproj is a GGUF whose
// base name contains "mmproj".
func classifyLocalFile(repoPath, sha string) (downloadable, mmproj bool) {
	name := strings.ToLower(path.Base(repoPath))
	isGGUF := strings.HasSuffix(name, ".gguf")
	mmproj = isGGUF && strings.Contains(name, "mmproj")
	// shortcut: split multi-part GGUF files are not downloadable; upgrade by
	// fetching every part of a split set into one directory and registering the
	// first part.
	split := splitGGUFRe.MatchString(name)
	downloadable = isGGUF && sha != "" && !mmproj && !split
	return downloadable, mmproj
}

// localModelDest is <root>/<owner>/<name>/<file>, cleaned. It is refused unless
// it lies strictly inside that repo's directory. The stricter bound (not just
// the models root) means "../../x.gguf" cannot land one level up in another
// repo's slot or directly in the models root.
func localModelDest(root, repo, file string) (string, error) {
	owner, name, _ := strings.Cut(repo, "/")
	base := filepath.Clean(filepath.Join(root, owner, name))
	dest := filepath.Clean(filepath.Join(base, filepath.FromSlash(file)))
	rel, err := filepath.Rel(base, dest)
	if err != nil || filepath.IsAbs(rel) || rel == "." || rel == ".." ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("file %q resolves outside its repository directory", file)
	}
	return dest, nil
}

// findLocalFile returns the listing entry whose path matches exactly.
func findLocalFile(files []localhub.HFFile, p string) (localhub.HFFile, bool) {
	for _, f := range files {
		if f.Path == p {
			return f, true
		}
	}
	return localhub.HFFile{}, false
}

func installedHas(models []discovery.InstalledModel, id string) (discovery.InstalledModel, bool) {
	for _, m := range models {
		if m.ID == id {
			return m, true
		}
	}
	return discovery.InstalledModel{}, false
}

func readLocalModelID(w http.ResponseWriter, r *http.Request) (string, bool) {
	var req struct {
		ID string `json:"id"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, localRequestBodyLimit)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return "", false
	}
	if req.ID == "" {
		writeError(w, http.StatusBadRequest, "id is required")
		return "", false
	}
	return req.ID, true
}

// ---- catalog ----------------------------------------------------------------

// handleLocalCatalog serves one page of Hugging Face models.
// GET /api/local/catalog?q=&format=gguf|mlx&sort=downloads|likes|trending&limit=&cursor=
func (h *Handler) handleLocalCatalog(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	format := q.Get("format")
	if format == "" {
		format = "gguf"
	}
	if format != "gguf" && format != "mlx" && format != localhub.FormatGGUFOrMLX {
		writeError(w, http.StatusBadRequest, "format must be gguf, mlx or gguf/mlx")
		return
	}
	// shortcut: MLX repos are browse-only (no download or start path); upgrade
	// when the mlx server can load a downloaded repo directory.
	sortKey := q.Get("sort")
	if sortKey == "" {
		sortKey = "downloads"
	}
	if sortKey != "downloads" && sortKey != "likes" && sortKey != "trending" {
		writeError(w, http.StatusBadRequest, "sort must be downloads, likes or trending")
		return
	}
	limit := localDefaultLimit
	if s := q.Get("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > localMaxLimit {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("limit must be 1..%d", localMaxLimit))
			return
		}
		limit = n
	}
	cursor := q.Get("cursor")
	if cursor != "" {
		cu, err := url.Parse(cursor)
		bu, berr := url.Parse(h.localHubBase())
		if err != nil || berr != nil || !cu.IsAbs() || cu.Scheme != bu.Scheme || cu.Host != bu.Host {
			writeError(w, http.StatusBadRequest, "cursor is not a catalog cursor")
			return
		}
	}

	hub := h.newLocalHub(&http.Client{Timeout: localCatalogTimeout})
	page, err := hub.SearchModels(r.Context(), localhub.HFQuery{
		Search: q.Get("q"),
		Format: format,
		Sort:   sortKey,
		Limit:  limit,
		Cursor: cursor,
	})
	if err != nil {
		writeLocalHubError(w, "catalog search", err)
		return
	}

	rows := make([]localhub.HFModel, 0, len(page.Models))
	for _, m := range page.Models {
		if keepCatalogFormat(format, m.Tags) {
			rows = append(rows, m)
		}
	}
	authors := make([]string, 0, len(rows))
	for _, m := range rows {
		authors = append(authors, m.Author)
	}
	verified := h.resolveVerifiedAuthors(r, hub, authors)

	models := make([]catalogModelView, 0, len(rows))
	for _, m := range rows {
		tags := m.Tags
		if tags == nil {
			tags = []string{}
		}
		last := ""
		if !m.LastModified.IsZero() {
			last = m.LastModified.UTC().Format(time.RFC3339)
		}
		models = append(models, catalogModelView{
			ID:           m.ID,
			Author:       m.Author,
			Downloads:    m.Downloads,
			Likes:        m.Likes,
			Gated:        m.Gated,
			Trust:        localhub.OwnerTags(m.Author, verified[strings.ToLower(m.Author)]),
			Tags:         tags,
			PipelineTag:  m.PipelineTag,
			LastModified: last,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": models, "next": page.Next})
}

// keepCatalogFormat reports whether a catalog row belongs in the listing. The
// combined listing has no Hugging Face filter, so it keeps only rows tagged gguf
// or mlx. The page can come back short; the cursor still pages on.
func keepCatalogFormat(format string, tags []string) bool {
	if format != localhub.FormatGGUFOrMLX {
		return true
	}
	return slices.Contains(tags, "gguf") || slices.Contains(tags, "mlx")
}

// resolveVerifiedAuthors looks up "verified" for each distinct author of a page,
// concurrently (at most localVerifiedConcurrency at a time), each under its own
// short deadline. Successful answers are cached on the handler for the life of
// the process; failures are cached as "not verified" for localVerifiedFailTTL.
func (h *Handler) resolveVerifiedAuthors(r *http.Request, hub *localhub.HFClient, authors []string) map[string]bool {
	out := map[string]bool{}
	var outMu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, localVerifiedConcurrency)
	seen := map[string]bool{}
	for _, author := range authors {
		key := strings.ToLower(author)
		if author == "" || seen[key] {
			continue
		}
		seen[key] = true
		if v, ok := h.cachedOwnerVerified(key); ok {
			out[key] = v
			continue
		}
		wg.Add(1)
		crashguard.Go(func() {
			defer wg.Done()
			// The deadline covers the wait for a slot as well as the lookup, so a
			// saturated pool cannot hold this author past localVerifiedTimeout.
			ctx, cancel := context.WithTimeout(r.Context(), localVerifiedTimeout)
			defer cancel()
			var v bool
			var err error
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
				// The select may pick the slot even when the deadline has already
				// passed, so check again before starting the lookup.
				if err = ctx.Err(); err == nil {
					v, err = hub.OwnerVerified(ctx, author)
				}
			case <-ctx.Done():
				err = fmt.Errorf("waiting for a lookup slot: %w", ctx.Err())
			}
			if err != nil {
				// Deliberate: trust tags are an enrichment. A failed lookup must not
				// fail the search, so this author is tagged unverified and not asked
				// again until localVerifiedFailTTL has passed.
				log.Printf("localhub: verified lookup for owner %q failed (organizations overview); tagging it unverified: %v", author, err)
				// A lookup cut short by the request going away says nothing about the
				// owner, so it is not remembered; only a failure of a live request is.
				if r.Context().Err() == nil {
					h.rememberOwnerUnverifiedFor(key)
				}
				outMu.Lock()
				out[key] = false
				outMu.Unlock()
				return
			}
			h.rememberOwnerVerified(key, v)
			outMu.Lock()
			out[key] = v
			outMu.Unlock()
		})
	}
	wg.Wait()
	return out
}

// cachedOwnerVerified returns the remembered answer for key: a successful
// lookup for the life of the process, or "not verified" for a failed lookup
// until localVerifiedFailTTL has passed.
func (h *Handler) cachedOwnerVerified(key string) (bool, bool) {
	h.localHub.verifiedMu.Lock()
	defer h.localHub.verifiedMu.Unlock()
	if v, ok := h.localHub.verified[key]; ok {
		return v, true
	}
	if until, ok := h.localHub.verifiedFailed[key]; ok {
		if time.Now().Before(until) {
			return false, true
		}
		delete(h.localHub.verifiedFailed, key)
	}
	return false, false
}

func (h *Handler) rememberOwnerVerified(key string, v bool) {
	h.localHub.verifiedMu.Lock()
	defer h.localHub.verifiedMu.Unlock()
	if h.localHub.verified == nil {
		h.localHub.verified = map[string]bool{}
	}
	h.localHub.verified[key] = v
}

// rememberOwnerUnverifiedFor records a failed lookup as "not verified" until
// localVerifiedFailTTL from now.
func (h *Handler) rememberOwnerUnverifiedFor(key string) {
	h.localHub.verifiedMu.Lock()
	defer h.localHub.verifiedMu.Unlock()
	if h.localHub.verifiedFailed == nil {
		h.localHub.verifiedFailed = map[string]time.Time{}
	}
	h.localHub.verifiedFailed[key] = time.Now().Add(localVerifiedFailTTL)
}

// handleLocalCatalogFiles lists one repo's files with their download flags.
// GET /api/local/catalog/files?repo=owner/name
func (h *Handler) handleLocalCatalogFiles(w http.ResponseWriter, r *http.Request) {
	repo := r.URL.Query().Get("repo")
	if !localRepoRe.MatchString(repo) {
		writeError(w, http.StatusBadRequest, "repo must be owner/name")
		return
	}
	hub := h.newLocalHub(&http.Client{Timeout: localCatalogTimeout})
	files, err := hub.ListFiles(r.Context(), repo)
	if err != nil {
		writeLocalHubError(w, "list files", err)
		return
	}
	installed, err := discovery.ListInstalledModels()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read installed models: "+err.Error())
		return
	}
	installedIDs := map[string]bool{}
	for _, m := range installed {
		installedIDs[m.ID] = true
	}
	total, unified, err := h.hostMemory()
	if err != nil {
		// A zero total is unknown to ClassifyFit, so every file gets no fit claim.
		log.Printf("catalog files repo=%s: host memory read failed, fit fields omitted: %v", repo, err)
		total = 0
	}
	out := make([]catalogFileView, 0, len(files))
	for _, f := range files {
		downloadable, mmproj := classifyLocalFile(f.Path, f.SHA256)
		downloadable = downloadable && discovery.ValidModelFilePath(f.Path)
		view := catalogFileView{
			Path:         f.Path,
			Size:         f.Size,
			SHA256:       f.SHA256,
			Downloadable: downloadable,
			Installed:    installedIDs[discovery.InstalledModelID(repo, f.Path)],
			MMProj:       mmproj,
		}
		if downloadable {
			// The download fetches a projector only when the client sends
			// mmproj_file, so the model file's size is its whole weight.
			weights := uint64(f.Size)
			needs := localhub.NeedsFor(weights, unified)
			fit := localhub.ClassifyFit(weights, total, unified)
			view.Fit = string(fit)
			view.RequiredBytes = needs.Required
			view.IdealBytes = needs.Ideal
			view.RAMBytes = needs.RAM
		}
		out = append(out, view)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"files":               out,
		"downloads_supported": h.localDownloadsSupported(),
		"memory_bytes":        total,
	})
}

// handleLocalCatalogCard returns one repo's model card as markdown. A repo with
// no card answers with "" rather than an error.
// GET /api/local/catalog/card?repo=owner/name
func (h *Handler) handleLocalCatalogCard(w http.ResponseWriter, r *http.Request) {
	repo := r.URL.Query().Get("repo")
	if !localRepoRe.MatchString(repo) {
		writeError(w, http.StatusBadRequest, "repo must be owner/name")
		return
	}
	hub := h.newLocalHub(&http.Client{Timeout: localCatalogTimeout})
	markdown, err := hub.ModelCard(r.Context(), repo)
	if err != nil {
		writeLocalHubError(w, "model card", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"markdown": markdown})
}

// handleLocalCatalogArch returns one repo's GGUF architecture and whether
// llama.cpp builds it as a mixture-of-experts model. A repo with no GGUF
// architecture answers with "" and moe false.
// GET /api/local/catalog/arch?repo=owner/name
func (h *Handler) handleLocalCatalogArch(w http.ResponseWriter, r *http.Request) {
	repo := r.URL.Query().Get("repo")
	if !localRepoRe.MatchString(repo) {
		writeError(w, http.StatusBadRequest, "repo must be owner/name")
		return
	}
	hub := h.newLocalHub(&http.Client{Timeout: localCatalogTimeout})
	arch, err := hub.ModelArchitecture(r.Context(), repo)
	if err != nil {
		writeLocalHubError(w, "model architecture", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"architecture": arch, "moe": localhub.IsMoEArchitecture(arch)})
}

// hostMemory is this machine's total memory and whether its GPU shares it. The
// seam lets a test pick a machine; nil means the running host.
func (h *Handler) hostMemory() (uint64, bool, error) {
	if fn := h.localHub.memoryFn; fn != nil {
		return fn()
	}
	total, err := localhub.HostMemoryBytes()
	return total, localhub.HostHasUnifiedGPU(), err
}

// localDownloadsSupported reports whether this platform can start a downloaded
// model, which needs the pinned llama-server. The seam lets a test pick the
// platform; nil means the running host.
func (h *Handler) localDownloadsSupported() bool {
	if fn := h.localHub.supportedFn; fn != nil {
		return fn()
	}
	return discovery.InstallSupportedOn(runtime.GOOS, runtime.GOARCH)
}

// ---- downloads --------------------------------------------------------------

func isActiveLocalJob(state string) bool {
	return state == localJobQueued || state == localJobDownloading || state == "verifying"
}

// handleLocalDownloadStart validates a request against the upstream listing and
// starts a background download. POST /api/local/downloads
func (h *Handler) handleLocalDownloadStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Repo       string `json:"repo"`
		File       string `json:"file"`
		MMProjFile string `json:"mmproj_file"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, localRequestBodyLimit)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	if !localRepoRe.MatchString(req.Repo) {
		writeError(w, http.StatusBadRequest, "repo must be owner/name")
		return
	}
	if req.File == "" {
		writeError(w, http.StatusBadRequest, "file is required")
		return
	}
	// Refused before any network call: the name later lands on a launch line.
	if !discovery.ValidModelFilePath(req.File) {
		writeError(w, http.StatusBadRequest, "file must be a plain repo-relative GGUF path")
		return
	}
	if req.MMProjFile != "" && !discovery.ValidModelFilePath(req.MMProjFile) {
		writeError(w, http.StatusBadRequest, "mmproj_file must be a plain repo-relative path")
		return
	}
	// Refused before any network call: a model that lands here could never start.
	if !h.localDownloadsSupported() {
		writeError(w, http.StatusUnprocessableEntity, "downloads are not available on this platform: there is no pinned llama-server to run the model")
		return
	}
	root := discovery.InstalledModelsDir()
	if root == "" {
		writeError(w, http.StatusInternalServerError, "cannot resolve the ocode data directory")
		return
	}
	// shortcut: no free-disk-space check before a download; upgrade by comparing
	// the listed sizes with the free space on the models volume here.

	hub := h.newLocalHub(&http.Client{Timeout: localCatalogTimeout})
	files, err := hub.ListFiles(r.Context(), req.Repo)
	if err != nil {
		writeLocalHubError(w, "list files for download", err)
		return
	}
	// Size and SHA256 come from the listing, never from the client.
	modelEntry, ok := findLocalFile(files, req.File)
	if downloadable, _ := classifyLocalFile(modelEntry.Path, modelEntry.SHA256); !ok || !downloadable {
		writeError(w, http.StatusBadRequest, "file is not a downloadable GGUF in this repository")
		return
	}
	var projector *localhub.HFFile
	if req.MMProjFile != "" {
		mm, ok := findLocalFile(files, req.MMProjFile)
		if _, isMM := classifyLocalFile(mm.Path, mm.SHA256); !ok || !isMM || mm.SHA256 == "" {
			writeError(w, http.StatusBadRequest, "mmproj_file is not a vision projector with a checksum in this repository")
			return
		}
		projector = &mm
	}

	id := discovery.InstalledModelID(req.Repo, req.File)
	installed, err := discovery.ListInstalledModels()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read installed models: "+err.Error())
		return
	}
	if _, ok := installedHas(installed, id); ok {
		writeError(w, http.StatusConflict, fmt.Sprintf("model %s is already installed", id))
		return
	}

	plan := localDownloadPlan{id: id, repo: req.Repo, file: req.File}
	dest, err := localModelDest(root, req.Repo, req.File)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	plan.model = localDownloadFile{spec: hub.FileSpec(req.Repo, req.File), size: modelEntry.Size}
	plan.model.spec.Dest = dest
	plan.model.spec.SHA256 = modelEntry.SHA256
	if projector != nil {
		mmDest, err := localModelDest(root, req.Repo, projector.Path)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		mm := localDownloadFile{spec: hub.FileSpec(req.Repo, projector.Path), size: projector.Size}
		mm.spec.Dest = mmDest
		mm.spec.SHA256 = projector.SHA256
		plan.mmproj = &mm
	}

	view, job, created, err := h.startLocalDownloadJob(plan, req.MMProjFile)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start download: "+err.Error())
		return
	}
	if created {
		h.runLocalDownloadAsync(job, plan)
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": view})
}

// startLocalDownloadJob returns the active job for the same repo and file if one
// exists (created=false), or inserts a new queued job. The returned view is a
// copy taken under the job lock.
func (h *Handler) startLocalDownloadJob(plan localDownloadPlan, mmprojFile string) (localDownloadView, *localDownloadJob, bool, error) {
	d := &h.localHub.downloads
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.jobs == nil {
		d.jobs = map[string]*localDownloadJob{}
	}
	for _, j := range d.jobs {
		if isActiveLocalJob(j.view.State) && j.view.Repo == plan.repo && j.view.File == plan.file {
			return j.view, j, false, nil
		}
	}
	id, err := newLocalJobID()
	if err != nil {
		return localDownloadView{}, nil, false, err
	}
	// shortcut: download jobs are in memory and lost on restart (partial files
	// resume on retry); upgrade to a persisted job table when a download must
	// survive a server restart.
	ctx, cancel := context.WithCancel(context.Background())
	d.seq++
	total := plan.model.size
	if plan.mmproj != nil {
		total += plan.mmproj.size
	}
	job := &localDownloadJob{
		view: localDownloadView{
			ID:         id,
			Repo:       plan.repo,
			File:       plan.file,
			MMProjFile: mmprojFile,
			Total:      total,
			State:      localJobQueued,
		},
		seq:    d.seq,
		ctx:    ctx,
		cancel: cancel,
	}
	d.jobs[id] = job
	h.bus.Publish("local_download", "", "", job.view)
	return job.view, job, true, nil
}

// runLocalDownloadAsync starts the runner for a job created by
// startLocalDownloadJob. The handler has already answered 202 by the time it runs.
func (h *Handler) runLocalDownloadAsync(job *localDownloadJob, plan localDownloadPlan) {
	d := &h.localHub.downloads
	d.wg.Add(1)
	crashguard.Go(func() {
		defer d.wg.Done()
		h.runLocalDownload(job, plan)
	})
}

func newLocalJobID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// updateLocalDownload applies fn to a job under the job lock and publishes the
// result. A cancelled job is final: the write is refused and nothing is
// published, so a runner still unwinding can never overwrite "cancelled".
// Publishing under the same lock keeps the event order equal to the write order.
func (h *Handler) updateLocalDownload(job *localDownloadJob, fn func(v *localDownloadView)) bool {
	d := &h.localHub.downloads
	d.mu.Lock()
	defer d.mu.Unlock()
	if job.view.State == localJobCancelled {
		return false
	}
	fn(&job.view)
	h.bus.Publish("local_download", "", "", job.view)
	return true
}

// runLocalDownload fetches the projector (if any) and then the model, registers
// the model, and records it. It runs on its own goroutine.
//
// The destinations are claimed in discovery (ClaimInstallPaths) before any byte
// is written. That stops two runners from writing one .part file, and it stops
// RemoveInstalledModel from deleting a projector this download is about to
// register. A waiting runner holds nothing, so there is no lock-order cycle.
func (h *Handler) runLocalDownload(job *localDownloadJob, plan localDownloadPlan) {
	ctx := job.ctx
	dests := []string{plan.model.spec.Dest}
	if plan.mmproj != nil {
		dests = append(dests, plan.mmproj.spec.Dest)
	}
	release, ok := discovery.ClaimInstallPaths(ctx, dests)
	if !ok {
		return
	}
	defer release()
	if !h.updateLocalDownload(job, func(v *localDownloadView) { v.State = localJobDownloading }) {
		return
	}

	files := []localDownloadFile{}
	if plan.mmproj != nil {
		files = append(files, *plan.mmproj)
	}
	files = append(files, plan.model)
	client := h.localDownloadClient()
	var completed int64
	for _, f := range files {
		base := completed
		err := localhub.Download(ctx, client, f.spec, func(done, _ int64) {
			h.updateLocalDownload(job, func(v *localDownloadView) { v.Done = base + done })
		})
		if err != nil {
			h.failLocalDownload(job, plan, err)
			return
		}
		completed += f.size
		h.updateLocalDownload(job, func(v *localDownloadView) { v.Done = completed })
	}
	if ctx.Err() != nil {
		// Cancelled after the bytes landed. The files stay, and nothing is
		// registered; a retry verifies them and finishes the registration.
		return
	}
	// The job moves to "verifying" under the job lock. A cancel that landed
	// first has already set "cancelled", and the write is refused, so nothing is
	// registered. After this point cancel is refused, so the job either stays
	// cancelled with nothing registered or completes.
	if !h.updateLocalDownload(job, func(v *localDownloadView) { v.State = localJobVerifying }) {
		return
	}
	if h.localHub.verifyingHook != nil {
		h.localHub.verifyingHook(plan.id)
	}

	entry := discovery.InstalledModel{
		ID:          plan.id,
		Repo:        plan.repo,
		File:        plan.file,
		Path:        plan.model.spec.Dest,
		Size:        plan.model.size,
		SHA256:      plan.model.spec.SHA256,
		InstalledAt: time.Now(),
	}
	if plan.mmproj != nil {
		entry.MMProjPath = plan.mmproj.spec.Dest
	}
	if err := discovery.AddInstalledModel(entry); err != nil {
		h.failLocalDownload(job, plan, fmt.Errorf("register installed model: %w", err))
		return
	}
	if err := config.SaveLocalModelConfig(plan.id, false, 1, config.DefaultLocalChatContextSize); err != nil {
		h.failLocalDownload(job, plan, fmt.Errorf("register local model config: %w", err))
		return
	}
	h.syncLocalModelsFromDisk()
	h.updateLocalDownload(job, func(v *localDownloadView) {
		v.State = localJobCompleted
		v.ModelID = plan.id
		v.Done = v.Total
	})
}

// failLocalDownload records a failure. A cancelled job keeps its state: the
// error is only the runner unwinding.
func (h *Handler) failLocalDownload(job *localDownloadJob, plan localDownloadPlan, err error) {
	if job.ctx.Err() != nil {
		return
	}
	log.Printf("localhub: download of %s/%s failed: %v", plan.repo, plan.file, err)
	msg := err.Error()
	switch {
	case errors.Is(err, localhub.ErrUnauthorized):
		msg = "huggingface refused the download: this repository is gated or needs a huggingface token"
	case errors.Is(err, localhub.ErrRateLimited):
		msg = "huggingface rate limit reached; retry the download later"
	}
	h.updateLocalDownload(job, func(v *localDownloadView) {
		v.State = localJobFailed
		v.Error = msg
	})
}

// handleLocalDownloadList returns every job, newest first.
// GET /api/local/downloads
func (h *Handler) handleLocalDownloadList(w http.ResponseWriter, r *http.Request) {
	d := &h.localHub.downloads
	type seqView struct {
		seq  uint64
		view localDownloadView
	}
	d.mu.Lock()
	rows := make([]seqView, 0, len(d.jobs))
	for _, j := range d.jobs {
		rows = append(rows, seqView{seq: j.seq, view: j.view})
	}
	d.mu.Unlock()
	sort.Slice(rows, func(i, k int) bool { return rows[i].seq > rows[k].seq })
	views := make([]localDownloadView, 0, len(rows))
	for _, row := range rows {
		views = append(views, row.view)
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": views})
}

// handleLocalDownloadCancel cancels an active job, keeping its partial files, or
// removes a finished one from the list. DELETE /api/local/downloads/{id}
func (h *Handler) handleLocalDownloadCancel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	d := &h.localHub.downloads
	d.mu.Lock()
	job, ok := d.jobs[id]
	if !ok {
		d.mu.Unlock()
		writeError(w, http.StatusNotFound, "download not found")
		return
	}
	if job.view.State == localJobVerifying {
		d.mu.Unlock()
		writeError(w, http.StatusConflict, "the download has finished and is being registered")
		return
	}
	if isActiveLocalJob(job.view.State) {
		job.view.State = localJobCancelled
		h.bus.Publish("local_download", "", "", job.view)
		cancel := job.cancel
		d.mu.Unlock()
		cancel()
		w.WriteHeader(http.StatusNoContent)
		return
	}
	delete(d.jobs, id)
	d.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

// ---- models -----------------------------------------------------------------

// localModelRecord reports what this machine knows about id: its registered
// config, and whether it is a built-in or an installed model.
func (h *Handler) localModelRecord(id string) (lm config.LocalModelConfig, registered, known bool, err error) {
	lm, registered, err = config.LocalModelConfigFor(id)
	if err != nil {
		return lm, false, false, fmt.Errorf("read local model config: %w", err)
	}
	if _, ok := discovery.ChatManifestForHost(id); ok {
		return lm, registered, true, nil
	}
	installed, err := discovery.ListInstalledModels()
	if err != nil {
		return lm, registered, false, fmt.Errorf("read installed models: %w", err)
	}
	_, inInstalled := installedHas(installed, id)
	return lm, registered, registered || inInstalled, nil
}

// localStartingNow reports whether a start for id is in flight.
func (h *Handler) localStartingNow(id string) bool {
	h.localHub.modelsMu.Lock()
	defer h.localHub.modelsMu.Unlock()
	return h.localHub.starting[id]
}

// stopLocalModelProcess stops this process's server for id, if it has one, and
// then refuses to proceed while a live server still answers on port: it belongs
// to another ocode process or another session's process registry.
func (h *Handler) stopLocalModelProcess(id string, port int) (int, error) {
	if h.localOwns(id) {
		if err := h.localStop(id); err != nil {
			return http.StatusInternalServerError, fmt.Errorf("could not stop %s: %w", id, err)
		}
	}
	if h.probeLocalModel(id, port) {
		return http.StatusConflict, fmt.Errorf("%s is still answering on port %d; it was started by another ocode process or session, so stop it there", id, port)
	}
	return 0, nil
}

// localModelViews merges the built-in chat manifests, the installed models and
// the registered config. State comes from a concurrent, bounded probe.
func (h *Handler) localModelViews() ([]localModelView, error) {
	installed, err := discovery.ListInstalledModels()
	if err != nil {
		return nil, fmt.Errorf("read installed models: %w", err)
	}
	regs, err := config.LocalModelConfigs()
	if err != nil {
		return nil, fmt.Errorf("read local model config: %w", err)
	}
	installedByID := make(map[string]discovery.InstalledModel, len(installed))
	for _, m := range installed {
		installedByID[m.ID] = m
	}
	engines := map[string]string{}
	for _, man := range discovery.ChatManifestsForHost() {
		engines[man.ModelID] = string(man.Backend)
	}
	idSet := map[string]bool{}
	for id := range engines {
		idSet[id] = true
	}
	for id := range installedByID {
		idSet[id] = true
	}
	for id := range regs {
		idSet[id] = true
	}
	ids := make([]string, 0, len(idSet))
	for id := range idSet {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	h.localHub.modelsMu.Lock()
	starting := make(map[string]bool, len(h.localHub.starting))
	for id, on := range h.localHub.starting {
		starting[id] = on
	}
	startErrs := make(map[string]string, len(h.localHub.startErr))
	for id, msg := range h.localHub.startErr {
		startErrs[id] = msg
	}
	h.localHub.modelsMu.Unlock()

	views := make([]localModelView, 0, len(ids))
	targets := map[string]int{}
	for _, id := range ids {
		engine := engines[id]
		if engine == "" {
			// Installed or registered without a built-in manifest: a GGUF served by
			// llama.cpp, the only engine an installed model can use.
			engine = discovery.BackendLlamaCpp
		}
		v := localModelView{ID: id, Source: "builtin", Engine: engine, State: "stopped", Error: startErrs[id]}
		if m, ok := installedByID[id]; ok {
			v.Source = "installed"
			v.Repo = m.Repo
			v.File = m.File
			v.Size = m.Size
		}
		if lm, ok := regs[id]; ok {
			v.Registered = true
			v.Enabled = lm.Enabled
			v.Port = lm.Port
			v.MaxParallel = lm.MaxParallel
			v.ContextSize = lm.ContextSize
			if lm.Port > 0 {
				targets[id] = lm.Port
			}
		}
		views = append(views, v)
	}
	live := h.probeLocalModels(targets)
	for i := range views {
		switch {
		case live[views[i].ID]:
			views[i].State = "ready"
		case starting[views[i].ID]:
			views[i].State = "starting"
		}
	}
	return views, nil
}

// handleLocalModelsList returns the merged model list. GET /api/local/models
func (h *Handler) handleLocalModelsList(w http.ResponseWriter, r *http.Request) {
	views, err := h.localModelViews()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": views})
}

// handleLocalModelStart registers (or re-enables) id and starts its server in
// the background. POST /api/local/models/start
func (h *Handler) handleLocalModelStart(w http.ResponseWriter, r *http.Request) {
	id, ok := readLocalModelID(w, r)
	if !ok {
		return
	}
	if _, ok := discovery.ChatManifestForHost(id); !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("unknown local model %q", id))
		return
	}

	joined, status, err := h.claimLocalModelStart(id)
	if err != nil {
		writeError(w, status, err.Error())
		return
	}
	if !joined {
		serving, status, err := h.localStartAlreadyServing(id)
		if err != nil {
			h.clearLocalStarting(id)
			writeError(w, status, err.Error())
			return
		}
		if serving {
			// Something already holds the port. Starting would reap it when it
			// misses the probe, or replace this process's record of a live server
			// with one that has no process id. The model is served, so this is
			// success with nothing to start.
			h.clearLocalStarting(id)
			w.WriteHeader(http.StatusAccepted)
			return
		}
		if status, err := h.launchClaimedLocalModelStart(id); err != nil {
			writeError(w, status, err.Error())
			return
		}
	}
	w.WriteHeader(http.StatusAccepted)
}

// localStartAlreadyServing reports whether the registered port of id already
// accepts connections. A live server this process owns holds its port, so that
// covers it. A dead owned record does not hold the port, so it still restarts.
// An unregistered id has no port yet and is never reported as serving.
func (h *Handler) localStartAlreadyServing(id string) (bool, int, error) {
	_, registered, err := config.LocalModelConfigFor(id)
	if err != nil {
		return false, http.StatusInternalServerError, fmt.Errorf("read local model config: %w", err)
	}
	if !registered {
		return false, 0, nil
	}
	port, err := config.LocalModelPort(id)
	if err != nil {
		return false, http.StatusInternalServerError, fmt.Errorf("read local model port: %w", err)
	}
	return h.localGatewayPortHeld(id, port), 0, nil
}

// claimLocalModelStart takes the start claim for id. joined reports that a
// start for id is already in flight, which the caller waits on rather than
// starting a second one. A remove of id refuses with 409. The Models start
// route and the local API gateway both take the claim here, so a model has at
// most one start.
func (h *Handler) claimLocalModelStart(id string) (joined bool, status int, err error) {
	h.localHub.modelsMu.Lock()
	defer h.localHub.modelsMu.Unlock()
	if h.localHub.removing[id] {
		// A remove is deleting this model's files; a start must not spawn into them.
		return false, http.StatusConflict, fmt.Errorf("%s is being removed", id)
	}
	if h.localHub.starting[id] {
		// A start is already running for this id. Starting another would race it.
		return true, 0, nil
	}
	if h.localHub.starting == nil {
		h.localHub.starting = map[string]bool{}
	}
	if h.localHub.startErr == nil {
		h.localHub.startErr = map[string]string{}
	}
	if h.localHub.stopping == nil {
		h.localHub.stopping = map[string]bool{}
	}
	h.localHub.starting[id] = true
	h.localHub.startErr[id] = ""
	delete(h.localHub.stopping, id)
	return false, 0, nil
}

// launchClaimedLocalModelStart finishes a start whose claim the caller holds:
// it registers the model's config and runs the blocking start in the
// background. On failure it releases the claim and returns the HTTP status to
// report.
func (h *Handler) launchClaimedLocalModelStart(id string) (int, error) {
	lm, registered, err := config.LocalModelConfigFor(id)
	if err != nil {
		h.clearLocalStarting(id)
		return http.StatusInternalServerError, fmt.Errorf("read local model config: %w", err)
	}
	maxParallel, contextSize := 1, config.DefaultLocalChatContextSize
	if registered {
		if lm.MaxParallel > 0 {
			maxParallel = lm.MaxParallel
		}
		// A registered model keeps its ContextSize as it is, 0 included: 0 is
		// llama.cpp's "loaded from model" (the full native context), a choice
		// the user made. Only a new model takes the default cap.
		contextSize = lm.ContextSize
	}
	// Registering keeps the enabled setting as it is (false for a new model), so a
	// failed start cannot leave the model enabled. runLocalModelStart writes
	// enabled=true once the start succeeds.
	// Idle unload lives in the local API gateway (local_gateway.go), but only
	// for models the gateway itself started — models started here stay loaded
	// until stopped. The loaded-model cap also lives in the gateway, not here.
	if err := config.SaveLocalModelConfig(id, lm.Enabled, maxParallel, contextSize); err != nil {
		h.clearLocalStarting(id)
		return http.StatusInternalServerError, fmt.Errorf("save local model config: %w", err)
	}
	h.syncLocalModelsFromDisk()
	h.publishLocalModelState(id, "starting", "")
	crashguard.Go(func() {
		h.runLocalModelStart(id, maxParallel, contextSize)
	})
	return 0, nil
}

func (h *Handler) clearLocalStarting(id string) {
	h.localHub.modelsMu.Lock()
	defer h.localHub.modelsMu.Unlock()
	delete(h.localHub.starting, id)
}

// markLocalStopping flags an in-flight start for id as stopped by the user. It
// reports false when no start is in flight, so a stop that raced the start's
// end does not leave a stale flag behind.
func (h *Handler) markLocalStopping(id string) bool {
	h.localHub.modelsMu.Lock()
	defer h.localHub.modelsMu.Unlock()
	if !h.localHub.starting[id] {
		return false
	}
	if h.localHub.stopping == nil {
		h.localHub.stopping = map[string]bool{}
	}
	h.localHub.stopping[id] = true
	return true
}

func (h *Handler) unmarkLocalStopping(id string) {
	h.localHub.modelsMu.Lock()
	defer h.localHub.modelsMu.Unlock()
	delete(h.localHub.stopping, id)
}

// runLocalModelStart runs the blocking start and records its outcome. The model
// is enabled only when the start succeeds. A start the user stopped ends as
// "stopped" with no error, whatever the blocked start returned.
func (h *Handler) runLocalModelStart(id string, maxParallel, contextSize int) {
	err := h.localStart(h.localProcs(), id, maxParallel, contextSize)
	h.localHub.modelsMu.Lock()
	stopped := h.localHub.stopping[id]
	h.localHub.modelsMu.Unlock()
	if err == nil && !stopped {
		if serr := config.SaveLocalModelConfig(id, true, maxParallel, contextSize); serr != nil {
			// The server is up but the enabled setting did not persist. Stop it so
			// the state shown matches the state on disk.
			_ = h.localStop(id)
			err = fmt.Errorf("save local model config: %w", serr)
		}
	}
	h.syncLocalModelsFromDisk()
	msg := ""
	if err != nil && !stopped {
		msg = err.Error()
		log.Printf("localhub: start of %s failed: %v", id, err)
	}
	h.localHub.modelsMu.Lock()
	delete(h.localHub.starting, id)
	delete(h.localHub.stopping, id)
	h.localHub.startErr[id] = msg
	h.localHub.modelsMu.Unlock()
	if msg != "" {
		h.publishLocalModelState(id, "stopped", msg)
		return
	}
	if stopped {
		h.publishLocalModelState(id, "stopped", "")
		return
	}
	h.publishLocalModelState(id, "ready", "")
}

// handleLocalModelStop stops id and disables it. POST /api/local/models/stop
//
// A stop during a start stops the process the start spawned, which makes the
// start return an error that runLocalModelStart records as a user stop. Before
// any process exists (the engine binary is still being fetched) there is nothing
// to stop, so the stop is refused and the caller retries.
func (h *Handler) handleLocalModelStop(w http.ResponseWriter, r *http.Request) {
	id, ok := readLocalModelID(w, r)
	if !ok {
		return
	}
	if h.localStartingNow(id) && !h.localOwns(id) {
		writeError(w, http.StatusConflict, fmt.Sprintf("the engine for %s is still being prepared; retry shortly", id))
		return
	}
	marked := h.markLocalStopping(id)
	lm, registered, known, err := h.localModelRecord(id)
	if err != nil {
		if marked {
			h.unmarkLocalStopping(id)
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !known {
		if marked {
			h.unmarkLocalStopping(id)
		}
		writeError(w, http.StatusNotFound, fmt.Sprintf("unknown local model %q", id))
		return
	}
	port := 0
	if registered {
		port, err = config.LocalModelPort(id)
		if err != nil {
			if marked {
				h.unmarkLocalStopping(id)
			}
			writeError(w, http.StatusInternalServerError, "read local model port: "+err.Error())
			return
		}
	}
	if status, err := h.stopLocalModelProcess(id, port); err != nil {
		if marked {
			h.unmarkLocalStopping(id)
		}
		writeError(w, status, err.Error())
		return
	}
	// An unregistered model has nothing to disable. Writing config here would
	// register it, which a stop must not do.
	if registered {
		maxParallel := lm.MaxParallel
		if maxParallel <= 0 {
			maxParallel = 1
		}
		if err := config.SaveLocalModelConfig(id, false, maxParallel, lm.ContextSize); err != nil {
			writeError(w, http.StatusInternalServerError, "save local model config: "+err.Error())
			return
		}
		h.syncLocalModelsFromDisk()
	}
	h.publishLocalModelState(id, "stopped", "")
	w.WriteHeader(http.StatusAccepted)
}

// handleLocalModelRemove stops id, forgets its config and, for an installed
// model, deletes its files. A built-in model is only unregistered. Remove is
// refused while a start is in flight, and it claims the id so a start cannot
// begin until it finishes. POST /api/local/models/remove
func (h *Handler) handleLocalModelRemove(w http.ResponseWriter, r *http.Request) {
	id, ok := readLocalModelID(w, r)
	if !ok {
		return
	}
	h.localHub.modelsMu.Lock()
	if h.localHub.starting[id] {
		h.localHub.modelsMu.Unlock()
		writeError(w, http.StatusConflict, fmt.Sprintf("%s is starting; wait until it is ready, then remove it", id))
		return
	}
	if h.localHub.removing[id] {
		h.localHub.modelsMu.Unlock()
		writeError(w, http.StatusConflict, fmt.Sprintf("%s is already being removed", id))
		return
	}
	if h.localHub.removing == nil {
		h.localHub.removing = map[string]bool{}
	}
	h.localHub.removing[id] = true
	h.localHub.modelsMu.Unlock()
	defer func() {
		h.localHub.modelsMu.Lock()
		delete(h.localHub.removing, id)
		h.localHub.modelsMu.Unlock()
	}()

	_, registered, known, err := h.localModelRecord(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	installed, err := discovery.ListInstalledModels()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read installed models: "+err.Error())
		return
	}
	_, isInstalled := installedHas(installed, id)
	if !known && !isInstalled {
		writeError(w, http.StatusNotFound, fmt.Sprintf("unknown local model %q", id))
		return
	}
	port := 0
	if registered {
		port, err = config.LocalModelPort(id)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "read local model port: "+err.Error())
			return
		}
	}
	if status, err := h.stopLocalModelProcess(id, port); err != nil {
		writeError(w, status, err.Error())
		return
	}
	// The probe above only sees a server that answers as this model. A busy
	// server can miss it, and removing the entry frees its port for the next
	// new model, which the gateway would then proxy to the old server. Refuse
	// while anything still accepts connections there.
	if registered && h.localGatewayPortHeld(id, port) {
		writeError(w, http.StatusConflict, fmt.Sprintf("something still accepts connections on port %d for %s; stop it where it runs, then remove", port, id))
		return
	}
	if registered {
		if err := config.DeleteLocalModelConfig(id); err != nil {
			writeError(w, http.StatusInternalServerError, "delete local model config: "+err.Error())
			return
		}
		h.syncLocalModelsFromDisk()
	}
	if isInstalled {
		if err := discovery.RemoveInstalledModel(id); err != nil {
			writeError(w, http.StatusInternalServerError, "remove installed model files: "+err.Error())
			return
		}
	}
	h.localHub.modelsMu.Lock()
	delete(h.localHub.startErr, id)
	h.localHub.modelsMu.Unlock()
	h.publishLocalModelState(id, "removed", "")
	w.WriteHeader(http.StatusNoContent)
}

// handleLocalModelReveal selects an installed model's file in the OS file
// manager. It deliberately bypasses /api/files/open: the models directory lies
// outside the project roots that endpoint confines paths to. The path comes
// only from the installed index, looked up by id, never from the request.
// POST /api/local/models/reveal
func (h *Handler) handleLocalModelReveal(w http.ResponseWriter, r *http.Request) {
	id, ok := readLocalModelID(w, r)
	if !ok {
		return
	}
	installed, err := discovery.ListInstalledModels()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "read installed models: "+err.Error())
		return
	}
	m, ok := installedHas(installed, id)
	if !ok {
		// Built-in models have no files on disk to reveal.
		writeError(w, http.StatusNotFound, fmt.Sprintf("unknown installed local model %q", id))
		return
	}
	if err := revealPathFn(m.Path, false); err != nil {
		writeError(w, http.StatusInternalServerError, "reveal model file: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
