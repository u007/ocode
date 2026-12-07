package localhub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	hfUserAgent    = "ocode-localhub/1.0"
	maxSearchLimit = 100
	maxJSONBytes   = 16 << 20
)

// segmentRe is the allowlist for an owner or repo name. It also keeps "." and
// ".." out of URL paths.
var segmentRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,95}$`)

// linkRe and relRe parse a Link header: each <url> and the parameters up to
// the next "<".
var (
	linkRe = regexp.MustCompile(`<([^>]*)>([^<]*)`)
	relRe  = regexp.MustCompile(`(?i)rel\s*=\s*"?([^";,]*)"?`)
)

// HFClient talks to the Hugging Face Hub catalog API. BaseURL must be set. The
// client is safe for concurrent use.
type HFClient struct {
	BaseURL string       // "https://huggingface.co" in production; tests point it at httptest
	HTTP    *http.Client // nil uses http.DefaultClient
	Token   string       // optional; sent as "Authorization: Bearer <token>" ONLY on requests to BaseURL

	mu       sync.Mutex
	verified map[string]bool // lower-case owner -> isVerified; a 404 is cached as false
}

// HFQuery describes a model search.
type HFQuery struct {
	Search string
	Format string // "gguf" | "mlx" | ""
	Sort   string // "downloads" | "likes" | "trending"; always descending
	Author string
	Limit  int    // 1..100
	Cursor string // the Next URL of a previous page, on the BaseURL host
}

// HFPage is one page of search results. Next is the absolute URL of the next
// page, or empty when there is none.
type HFPage struct {
	Models []HFModel
	Next   string
}

// HFModel is one catalog entry.
type HFModel struct {
	ID           string
	Author       string
	Downloads    int64
	Likes        int64
	Gated        bool
	Tags         []string
	PipelineTag  string
	LibraryName  string
	LastModified time.Time
}

// HFFile is one file of a repository. SHA256 comes from the LFS pointer and is
// empty for files that are not stored in LFS.
type HFFile struct {
	Path   string
	Size   int64
	SHA256 string
}

// hfWireModel is the wire shape of one entry of /api/models.
type hfWireModel struct {
	ID           string    `json:"id"`
	Author       string    `json:"author"`
	Gated        hfGate    `json:"gated"`
	Downloads    int64     `json:"downloads"`
	Likes        int64     `json:"likes"`
	Tags         []string  `json:"tags"`
	PipelineTag  string    `json:"pipeline_tag"`
	LibraryName  string    `json:"library_name"`
	LastModified time.Time `json:"lastModified"`
}

func (w hfWireModel) model() HFModel {
	author := w.Author
	if author == "" {
		author, _, _ = strings.Cut(w.ID, "/")
	}
	return HFModel{
		ID:           w.ID,
		Author:       author,
		Downloads:    w.Downloads,
		Likes:        w.Likes,
		Gated:        bool(w.Gated),
		Tags:         w.Tags,
		PipelineTag:  w.PipelineTag,
		LibraryName:  w.LibraryName,
		LastModified: w.LastModified,
	}
}

// hfGate decodes the "gated" field. The API sends false, or a string such as
// "auto" or "manual". Any string means gated, and null means not gated.
type hfGate bool

func (g *hfGate) UnmarshalJSON(b []byte) error {
	s := bytes.TrimSpace(b)
	switch {
	case len(s) == 0 || bytes.Equal(s, []byte("null")) || bytes.Equal(s, []byte("false")):
		*g = false
	case bytes.Equal(s, []byte("true")):
		*g = true
	case s[0] == '"':
		var str string
		if err := json.Unmarshal(s, &str); err != nil {
			return err
		}
		*g = true
	default:
		return fmt.Errorf("localhub: unexpected gated value")
	}
	return nil
}

// hfTreeEntry is one entry of /api/models/{repo}/tree/main.
type hfTreeEntry struct {
	Type string `json:"type"`
	Path string `json:"path"`
	Size int64  `json:"size"`
	LFS  struct {
		OID string `json:"oid"`
	} `json:"lfs"`
}

// SearchModels returns one page of the model catalog, sorted descending. A
// Cursor is fetched as given, after checking that it is on the BaseURL host.
// Sort, Limit, Format and Author are validated even when a Cursor is set.
func (c *HFClient) SearchModels(ctx context.Context, q HFQuery) (HFPage, error) {
	base, err := c.base()
	if err != nil {
		return HFPage{}, err
	}
	sortKey, err := hfSortParam(q.Sort)
	if err != nil {
		return HFPage{}, err
	}
	if q.Limit < 1 || q.Limit > maxSearchLimit {
		return HFPage{}, fmt.Errorf("localhub: limit must be 1..%d, got %d", maxSearchLimit, q.Limit)
	}
	switch q.Format {
	case "", "gguf", "mlx":
	default:
		return HFPage{}, fmt.Errorf("localhub: format must be gguf, mlx or empty, got %q", q.Format)
	}
	if q.Author != "" && !segmentRe.MatchString(q.Author) {
		return HFPage{}, errors.New("localhub: author is not a valid owner name")
	}

	var target *url.URL
	if q.Cursor != "" {
		cu, err := url.Parse(q.Cursor)
		if err != nil || !cu.IsAbs() {
			return HFPage{}, errors.New("localhub: cursor must be an absolute URL")
		}
		if !sameOrigin(cu, base) {
			return HFPage{}, errors.New("localhub: cursor is not on the BaseURL host")
		}
		target = cu
	} else {
		v := url.Values{}
		if q.Search != "" {
			v.Set("search", q.Search)
		}
		if q.Format != "" {
			v.Set("filter", q.Format)
		}
		if q.Author != "" {
			v.Set("author", q.Author)
		}
		v.Set("sort", sortKey)
		v.Set("direction", "-1")
		v.Set("limit", strconv.Itoa(q.Limit))
		v.Set("full", "false")
		target, err = url.Parse(c.apiRoot() + "/api/models?" + v.Encode())
		if err != nil {
			return HFPage{}, fmt.Errorf("localhub: build search URL: %w", err)
		}
	}

	var raw []hfWireModel
	hdr, err := c.getJSON(ctx, base, target, &raw)
	if err != nil {
		return HFPage{}, err
	}
	page := HFPage{Models: make([]HFModel, 0, len(raw)), Next: nextLink(hdr, target)}
	for _, w := range raw {
		page.Models = append(page.Models, w.model())
	}
	return page, nil
}

// ListFiles returns every file of repo (owner/name, main branch), following
// pagination to the end, sorted by Path. Directories are omitted. A pagination
// link on another host is an error, so the token is never sent there.
func (c *HFClient) ListFiles(ctx context.Context, repo string) ([]HFFile, error) {
	base, err := c.base()
	if err != nil {
		return nil, err
	}
	if err := checkRepo(repo); err != nil {
		return nil, err
	}
	target, err := url.Parse(c.apiRoot() + "/api/models/" + repo + "/tree/main?recursive=true")
	if err != nil {
		return nil, fmt.Errorf("localhub: build tree URL: %w", err)
	}

	files := []HFFile{}
	seen := map[string]bool{}
	for {
		seen[target.String()] = true
		var entries []hfTreeEntry
		hdr, err := c.getJSON(ctx, base, target, &entries)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if e.Type != "file" {
				continue
			}
			files = append(files, HFFile{Path: e.Path, Size: e.Size, SHA256: e.LFS.OID})
		}
		next := nextLink(hdr, target)
		if next == "" {
			break
		}
		nu, err := url.Parse(next)
		if err != nil {
			return nil, errors.New("localhub: malformed pagination link")
		}
		if !sameOrigin(nu, base) {
			return nil, errors.New("localhub: pagination link is not on the BaseURL host")
		}
		if seen[nu.String()] {
			return nil, errors.New("localhub: pagination link loops")
		}
		target = nu
	}
	slices.SortFunc(files, func(a, b HFFile) int { return strings.Compare(a.Path, b.Path) })
	return files, nil
}

// FileSpec returns the download spec for path inside repo on the main branch.
// The Authorization header is included when Token is set. Go's HTTP client
// drops it on the redirect to the CDN host. An invalid repo or path gives a
// spec with an empty URL, which Download rejects.
func (c *HFClient) FileSpec(repo, path string) DownloadSpec {
	var spec DownloadSpec
	if checkRepo(repo) != nil {
		return spec
	}
	escaped, ok := escapeRepoPath(path)
	if !ok {
		return spec
	}
	spec.URL = c.apiRoot() + "/" + repo + "/resolve/main/" + escaped
	if c.Token != "" {
		spec.Header = http.Header{"Authorization": {"Bearer " + c.Token}}
	}
	return spec
}

// OwnerVerified reports whether owner is a verified organization. A 404 means
// the owner is a user, which gives false and no error. Results are cached in
// memory, and errors are never cached.
func (c *HFClient) OwnerVerified(ctx context.Context, owner string) (bool, error) {
	if !segmentRe.MatchString(owner) {
		return false, errors.New("localhub: owner is not a valid name")
	}
	key := strings.ToLower(owner)
	c.mu.Lock()
	v, ok := c.verified[key]
	c.mu.Unlock()
	if ok {
		return v, nil
	}

	base, err := c.base()
	if err != nil {
		return false, err
	}
	target, err := url.Parse(c.apiRoot() + "/api/organizations/" + owner + "/overview")
	if err != nil {
		return false, fmt.Errorf("localhub: build organization URL: %w", err)
	}
	var org struct {
		IsVerified bool `json:"isVerified"`
	}
	if _, err := c.getJSON(ctx, base, target, &org); err != nil {
		var se *statusError
		if errors.As(err, &se) && se.code == http.StatusNotFound {
			c.remember(key, false)
			return false, nil
		}
		return false, err
	}
	c.remember(key, org.IsVerified)
	return org.IsVerified, nil
}

func (c *HFClient) remember(key string, verified bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.verified == nil {
		c.verified = map[string]bool{}
	}
	c.verified[key] = verified
}

// base validates BaseURL and returns it parsed.
func (c *HFClient) base() (*url.URL, error) {
	u, err := url.Parse(c.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("localhub: HFClient.BaseURL must be an absolute http or https URL")
	}
	return u, nil
}

func (c *HFClient) apiRoot() string {
	return strings.TrimRight(c.BaseURL, "/")
}

// get performs a GET. The bearer token goes only to targets on the BaseURL
// origin.
func (c *HFClient) get(ctx context.Context, base, target *url.URL) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("localhub: build request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", hfUserAgent)
	if c.Token != "" && sameOrigin(target, base) {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, requestError(ctx, target, err)
	}
	return resp, nil
}

// getJSON decodes a 200 JSON response into v and returns its headers.
func (c *HFClient) getJSON(ctx context.Context, base, target *url.URL, v any) (http.Header, error) {
	resp, err := c.get(ctx, base, target)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &statusError{host: target.Host, code: resp.StatusCode}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxJSONBytes)).Decode(v); err != nil {
		return nil, fmt.Errorf("localhub: decode response from %s: %w", target.Host, err)
	}
	return resp.Header, nil
}

func hfSortParam(sort string) (string, error) {
	switch sort {
	case "downloads", "likes":
		return sort, nil
	case "trending":
		return "trendingScore", nil
	}
	return "", fmt.Errorf("localhub: sort must be downloads, likes or trending, got %q", sort)
}

// checkRepo accepts only owner/name built from the segment allowlist.
func checkRepo(repo string) error {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || !segmentRe.MatchString(owner) || !segmentRe.MatchString(name) {
		return fmt.Errorf("localhub: repo must be owner/name")
	}
	return nil
}

// escapeRepoPath URL-escapes each segment of a file path inside a repo.
func escapeRepoPath(p string) (string, bool) {
	if p == "" {
		return "", false
	}
	parts := strings.Split(p, "/")
	for i, seg := range parts {
		if seg == "" || seg == "." || seg == ".." {
			return "", false
		}
		parts[i] = url.PathEscape(seg)
	}
	return strings.Join(parts, "/"), true
}

// nextLink returns the rel="next" target of a Link header, resolved against
// from, or "" when there is none.
func nextLink(h http.Header, from *url.URL) string {
	for _, v := range h.Values("Link") {
		for _, m := range linkRe.FindAllStringSubmatch(v, -1) {
			rel := relRe.FindStringSubmatch(m[2])
			if rel == nil || !slices.Contains(strings.Fields(strings.ToLower(rel[1])), "next") {
				continue
			}
			u, err := url.Parse(m[1])
			if err != nil {
				return ""
			}
			return from.ResolveReference(u).String()
		}
	}
	return ""
}

// sameOrigin compares scheme, host name and effective port.
func sameOrigin(a, b *url.URL) bool {
	return originKey(a) == originKey(b)
}

func originKey(u *url.URL) string {
	port := u.Port()
	if port == "" {
		if strings.EqualFold(u.Scheme, "https") {
			port = "443"
		} else {
			port = "80"
		}
	}
	return strings.ToLower(u.Scheme) + "://" + net.JoinHostPort(strings.ToLower(u.Hostname()), port)
}
