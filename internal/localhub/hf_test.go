package localhub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

// seenRequest is what a test server recorded about one request.
type seenRequest struct {
	path  string
	query url.Values
	auth  string
}

// seenLog records requests received by a test server. Safe for concurrent use.
type seenLog struct {
	mu   sync.Mutex
	reqs []seenRequest
}

func (l *seenLog) add(r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reqs = append(l.reqs, seenRequest{path: r.URL.Path, query: r.URL.Query(), auth: r.Header.Get("Authorization")})
}

func (l *seenLog) list() []seenRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]seenRequest(nil), l.reqs...)
}

func (l *seenLog) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.reqs)
}

func (l *seenLog) countPath(path string) int {
	n := 0
	for _, r := range l.list() {
		if r.path == path {
			n++
		}
	}
	return n
}

// writeFixture serves a file from testdata as a JSON body. It runs on server
// goroutines, so it reports a missing fixture as a 500 rather than t.Fatal.
func writeFixture(w http.ResponseWriter, name string) {
	body, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return b
}

// realSearchLink is the Link header of the real search response, with the
// absolute huggingface.co URL as it came over the wire.
func realSearchLink(t *testing.T) string {
	t.Helper()
	return strings.TrimSpace(string(fixture(t, "hf_search_link_header.txt")))
}

func TestSearchModelsMapsFieldsAndNext(t *testing.T) {
	rawLink := realSearchLink(t)
	var seen seenLog
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.add(r)
		if r.URL.Path != "/api/models" {
			http.NotFound(w, r)
			return
		}
		// Point the real next link at this test server so it stays on the BaseURL host.
		w.Header().Set("Link", strings.Replace(rawLink, "https://huggingface.co", "http://"+r.Host, 1))
		writeFixture(w, "hf_search_page1.json")
	}))
	defer srv.Close()

	c := &HFClient{BaseURL: srv.URL}
	page, err := c.SearchModels(context.Background(), HFQuery{Search: "qwen", Format: "gguf", Sort: "downloads", Limit: 2})
	if err != nil {
		t.Fatalf("SearchModels: %v", err)
	}
	reqs := seen.list()
	if len(reqs) != 1 {
		t.Fatalf("got %d requests, want 1", len(reqs))
	}
	want := map[string]string{"search": "qwen", "filter": "gguf", "sort": "downloads", "direction": "-1", "limit": "2", "full": "false"}
	for k, v := range want {
		if got := reqs[0].query.Get(k); got != v {
			t.Errorf("query %s = %q, want %q", k, got, v)
		}
	}
	if reqs[0].auth != "" {
		t.Errorf("Authorization sent without a token: %q", reqs[0].auth)
	}

	if len(page.Models) != 4 {
		t.Fatalf("got %d models, want 4", len(page.Models))
	}
	first := page.Models[0]
	if first.ID != "unsloth/Qwen3.8-27B-GGUF" || first.Author != "unsloth" {
		t.Errorf("first model id/author = %q/%q", first.ID, first.Author)
	}
	if first.Downloads != 8965700 || first.Likes != 6128 {
		t.Errorf("first model downloads/likes = %d/%d", first.Downloads, first.Likes)
	}
	if first.Gated {
		t.Errorf("first model should not be gated")
	}
	if want := time.Date(2026, 11, 12, 2, 15, 52, 0, time.UTC); !first.LastModified.Equal(want) {
		t.Errorf("LastModified = %v, want %v", first.LastModified, want)
	}
	if len(first.Tags) == 0 || first.Tags[0] != "gguf" {
		t.Errorf("tags = %v", first.Tags)
	}
	second := page.Models[1]
	if second.PipelineTag != "image-text-to-text" || second.LibraryName != "gguf" {
		t.Errorf("pipeline/library = %q/%q", second.PipelineTag, second.LibraryName)
	}
	if !page.Models[2].Gated || !page.Models[3].Gated {
		t.Errorf("manual and auto gated models should both be Gated: %v %v", page.Models[2].Gated, page.Models[3].Gated)
	}

	if !strings.HasPrefix(page.Next, srv.URL+"/api/models?") || !strings.Contains(page.Next, "cursor=") {
		t.Fatalf("Next = %q, want the cursor URL on the test server", page.Next)
	}

	// The cursor is fetched as given: the request query is exactly the cursor's
	// own query (the real next URL repeats the original search parameters).
	if _, err := c.SearchModels(context.Background(), HFQuery{Sort: "downloads", Limit: 2, Cursor: page.Next}); err != nil {
		t.Fatalf("follow Next: %v", err)
	}
	nextURL, err := url.Parse(page.Next)
	if err != nil {
		t.Fatal(err)
	}
	if got := seen.list()[1].query; !reflect.DeepEqual(got, nextURL.Query()) || got.Get("cursor") == "" {
		t.Errorf("cursor request query = %v, want %v", got, nextURL.Query())
	}
}

func TestSearchModelsTrendingMapsToTrendingScore(t *testing.T) {
	var seen seenLog
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.add(r)
		_, _ = w.Write([]byte("[]"))
	}))
	defer srv.Close()
	c := &HFClient{BaseURL: srv.URL}
	if _, err := c.SearchModels(context.Background(), HFQuery{Sort: "trending", Limit: 1}); err != nil {
		t.Fatal(err)
	}
	if got := seen.list()[0].query.Get("sort"); got != "trendingScore" {
		t.Fatalf("sort = %q, want trendingScore", got)
	}
}

func TestSearchModelsForeignCursorRejected(t *testing.T) {
	var local, other seenLog
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		local.add(r)
		_, _ = w.Write([]byte("[]"))
	}))
	defer srv.Close()
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		other.add(r)
		_, _ = w.Write([]byte("[]"))
	}))
	defer foreign.Close()

	cursors := []string{
		"https://huggingface.co/api/models?cursor=abc", // the real host, while BaseURL is a test server
		foreign.URL + "/api/models?cursor=abc",         // another test server, another port
		"/api/models?cursor=abc",                       // relative, not absolute
	}
	c := &HFClient{BaseURL: srv.URL}
	for _, cur := range cursors {
		if _, err := c.SearchModels(context.Background(), HFQuery{Sort: "downloads", Limit: 2, Cursor: cur}); err == nil {
			t.Errorf("cursor %q: returned nil error", cur)
		}
	}
	if local.count() != 0 || other.count() != 0 {
		t.Fatalf("rejected cursors reached a server: local=%d foreign=%d", local.count(), other.count())
	}
}

func TestSearchModelsValidationRejectsWithoutRequest(t *testing.T) {
	var seen seenLog
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.add(r)
		_, _ = w.Write([]byte("[]"))
	}))
	defer srv.Close()
	c := &HFClient{BaseURL: srv.URL}
	cases := map[string]HFQuery{
		"empty sort":         {Sort: "", Limit: 2},
		"unknown sort":       {Sort: "stars", Limit: 2},
		"limit zero":         {Sort: "downloads", Limit: 0},
		"limit too big":      {Sort: "downloads", Limit: 101},
		"unknown format":     {Sort: "downloads", Limit: 2, Format: "pytorch"},
		"bad author":         {Sort: "downloads", Limit: 2, Author: "bad owner"},
		"bad sort on cursor": {Sort: "stars", Limit: 2, Cursor: srv.URL + "/api/models?cursor=abc"},
	}
	for name, q := range cases {
		if _, err := c.SearchModels(context.Background(), q); err == nil {
			t.Errorf("%s: returned nil error", name)
		}
	}
	if n := seen.count(); n != 0 {
		t.Fatalf("invalid queries made %d requests", n)
	}
}

func TestSearchModelsGatedValues(t *testing.T) {
	body := `[
		{"id":"a/open","gated":false},
		{"id":"a/auto","gated":"auto"},
		{"id":"a/manual","gated":"manual"},
		{"id":"a/bool","gated":true},
		{"id":"a/null","gated":null},
		{"id":"a/missing"}
	]`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	page, err := (&HFClient{BaseURL: srv.URL}).SearchModels(context.Background(), HFQuery{Sort: "likes", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	want := []bool{false, true, true, true, false, false}
	if len(page.Models) != len(want) {
		t.Fatalf("got %d models", len(page.Models))
	}
	for i, m := range page.Models {
		if m.Gated != want[i] {
			t.Errorf("%s: Gated = %v, want %v", m.ID, m.Gated, want[i])
		}
	}
	if page.Models[0].Author != "a" {
		t.Errorf("author fallback = %q, want a", page.Models[0].Author)
	}
}

func TestSearchModelsSendsTokenOnlyToBaseURL(t *testing.T) {
	var seen seenLog
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.add(r)
		_, _ = w.Write([]byte("[]"))
	}))
	defer srv.Close()
	c := &HFClient{BaseURL: srv.URL, Token: "tok-123"}
	if _, err := c.SearchModels(context.Background(), HFQuery{Sort: "downloads", Limit: 1}); err != nil {
		t.Fatal(err)
	}
	if got := seen.list()[0].auth; got != "Bearer tok-123" {
		t.Fatalf("Authorization = %q, want the bearer token on BaseURL", got)
	}
}

// treeFixture decodes a real tree fixture so tests can derive their expectations.
func treeFixture(t *testing.T, name string) []hfTreeEntry {
	t.Helper()
	var entries []hfTreeEntry
	if err := json.Unmarshal(fixture(t, name), &entries); err != nil {
		t.Fatalf("decode %s: %v", name, err)
	}
	return entries
}

// expectedFiles derives the ListFiles result from raw entries: files only,
// sorted by path.
func expectedFiles(entries []hfTreeEntry) []HFFile {
	var out []HFFile
	for _, e := range entries {
		if e.Type == "file" {
			out = append(out, HFFile{Path: e.Path, Size: e.Size, SHA256: e.LFS.OID})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func TestListFilesSingleRealPage(t *testing.T) {
	var seen seenLog
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.add(r)
		if r.URL.Path != "/api/models/ggml-org/gemma-3-1b-it-GGUF/tree/main" {
			http.NotFound(w, r)
			return
		}
		writeFixture(w, "hf_tree_gemma3_1b.json")
	}))
	defer srv.Close()

	files, err := (&HFClient{BaseURL: srv.URL}).ListFiles(context.Background(), "ggml-org/gemma-3-1b-it-GGUF")
	if err != nil {
		t.Fatalf("ListFiles: %v", err)
	}
	want := expectedFiles(treeFixture(t, "hf_tree_gemma3_1b.json"))
	if !reflect.DeepEqual(files, want) {
		t.Fatalf("files = %+v\nwant %+v", files, want)
	}
	for _, f := range files {
		if strings.HasSuffix(f.Path, ".gguf") && f.SHA256 == "" {
			t.Errorf("%s: LFS file has no sha256", f.Path)
		}
		if f.Path == "README.md" && f.SHA256 != "" {
			t.Errorf("README.md is not LFS but has sha256 %q", f.SHA256)
		}
	}
}

func TestListFilesFollowsPaginationAndSorts(t *testing.T) {
	const repoPath = "/api/models/unsloth/Qwen3.8-27B-GGUF/tree/main"
	var raw []json.RawMessage
	if err := json.Unmarshal(fixture(t, "hf_tree_unsloth_dirs.json"), &raw); err != nil {
		t.Fatal(err)
	}
	half := len(raw) / 2
	// Page 1 holds the second half, so concatenation is not already sorted.
	var seen seenLog
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.add(r)
		if r.URL.Path != repoPath {
			http.NotFound(w, r)
			return
		}
		var page []json.RawMessage
		if r.URL.Query().Get("cursor") == "p2" {
			page = raw[:half]
		} else {
			page = raw[half:]
			w.Header().Set("Link", fmt.Sprintf(`<http://%s%s?recursive=true&cursor=p2>; rel="next"`, r.Host, repoPath))
		}
		body, _ := json.Marshal(page)
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	files, err := (&HFClient{BaseURL: srv.URL}).ListFiles(context.Background(), "unsloth/Qwen3.8-27B-GGUF")
	if err != nil {
		t.Fatalf("ListFiles: %v", err)
	}
	if seen.count() != 2 {
		t.Fatalf("got %d requests, want 2 pages", seen.count())
	}
	want := expectedFiles(treeFixture(t, "hf_tree_unsloth_dirs.json"))
	if len(files) != 34 {
		t.Fatalf("got %d files, want 34 (directories excluded)", len(files))
	}
	if !reflect.DeepEqual(files, want) {
		t.Fatal("files differ from the sorted, files-only expectation")
	}
	for _, f := range files {
		if f.Path == "BF16" || f.Path == "MTP" {
			t.Fatalf("directory %q listed as a file", f.Path)
		}
	}
}

func TestListFilesForeignNextNeverGetsToken(t *testing.T) {
	var foreignSeen seenLog
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		foreignSeen.add(r)
		_, _ = w.Write([]byte("[]"))
	}))
	defer foreign.Close()

	var local seenLog
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		local.add(r)
		w.Header().Set("Link", fmt.Sprintf(`<%s/api/models/acme/tiny/tree/main?recursive=true&cursor=x>; rel="next"`, foreign.URL))
		_, _ = w.Write([]byte("[]"))
	}))
	defer srv.Close()

	c := &HFClient{BaseURL: srv.URL, Token: "tok-123"}
	if _, err := c.ListFiles(context.Background(), "acme/tiny"); err == nil {
		t.Fatal("foreign pagination link returned nil error")
	}
	if n := foreignSeen.count(); n != 0 {
		t.Fatalf("foreign host was contacted %d times", n)
	}
	if got := local.list()[0].auth; got != "Bearer tok-123" {
		t.Fatalf("local Authorization = %q", got)
	}
}

func TestListFilesLoopingPaginationRejected(t *testing.T) {
	const repoPath = "/api/models/acme/loop/tree/main"
	var seen seenLog
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.add(r)
		w.Header().Set("Link", fmt.Sprintf(`<http://%s%s?recursive=true>; rel="next"`, r.Host, repoPath))
		_, _ = w.Write([]byte("[]"))
	}))
	defer srv.Close()
	if _, err := (&HFClient{BaseURL: srv.URL}).ListFiles(context.Background(), "acme/loop"); err == nil {
		t.Fatal("looping pagination returned nil error")
	}
	if n := seen.count(); n != 1 {
		t.Fatalf("looping pagination made %d requests, want 1", n)
	}
}

func TestListFilesRejectsBadRepoWithoutRequest(t *testing.T) {
	var seen seenLog
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.add(r)
		_, _ = w.Write([]byte("[]"))
	}))
	defer srv.Close()
	c := &HFClient{BaseURL: srv.URL}
	for _, repo := range []string{"", "noslash", "a/b/c", "../etc", "a/..", "own er/name", "a/b?x=1", "a/", "/b", "-a/b", "a/b#frag"} {
		if _, err := c.ListFiles(context.Background(), repo); err == nil {
			t.Errorf("repo %q: returned nil error", repo)
		}
	}
	if n := seen.count(); n != 0 {
		t.Fatalf("bad repos made %d requests", n)
	}
}

func TestFileSpecBuildsEscapedURLAndHeader(t *testing.T) {
	c := &HFClient{BaseURL: "https://huggingface.co", Token: "tok"}
	spec := c.FileSpec("ggml-org/gemma-3-1b-it-GGUF", "sub dir/model #1.gguf")
	want := "https://huggingface.co/ggml-org/gemma-3-1b-it-GGUF/resolve/main/sub%20dir/model%20%231.gguf"
	if spec.URL != want {
		t.Fatalf("URL = %q, want %q", spec.URL, want)
	}
	if got := spec.Header.Get("Authorization"); got != "Bearer tok" {
		t.Fatalf("Authorization = %q", got)
	}

	anon := (&HFClient{BaseURL: "https://huggingface.co"}).FileSpec("a/b", "m.gguf")
	if anon.Header.Get("Authorization") != "" {
		t.Fatal("anonymous spec carries an Authorization header")
	}
	if bad := c.FileSpec("not a repo", "m.gguf"); bad.URL != "" {
		t.Fatalf("invalid repo produced URL %q", bad.URL)
	}
	if bad := c.FileSpec("a/b", "../escape"); bad.URL != "" {
		t.Fatalf("traversal path produced URL %q", bad.URL)
	}
}

// TestFileSpecTokenNotSentToCDN proves the token stays on the BaseURL host
// through a redirect to a second host, using two httptest servers. The redirect
// target is a different host name that the test dialer maps to the CDN server.
// Hostname-only comparison in Go's redirect logic would forward the header
// between two 127.0.0.1 ports, so the host name has to differ.
func TestFileSpecTokenNotSentToCDN(t *testing.T) {
	data := testData(50_000)
	var cdnSeen seenLog
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cdnSeen.add(r)
		http.ServeContent(w, r, "m.gguf", time.Time{}, bytes.NewReader(data))
	}))
	defer cdn.Close()
	cdnPort := cdn.Listener.Addr().(*net.TCPAddr).Port
	cdnAddr := cdn.Listener.Addr().String()

	var hfSeen seenLog
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hfSeen.add(r)
		http.Redirect(w, r, fmt.Sprintf("http://cdn.example.test:%d/blob/m.gguf", cdnPort), http.StatusFound)
	}))
	defer hub.Close()

	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if strings.HasPrefix(addr, "cdn.example.test:") {
				addr = cdnAddr
			}
			var d net.Dialer
			return d.DialContext(ctx, network, addr)
		},
	}
	defer tr.CloseIdleConnections()

	c := &HFClient{BaseURL: hub.URL, Token: "tok-123"}
	spec := c.FileSpec("ggml-org/tiny", "m.gguf")
	spec.Dest = filepath.Join(t.TempDir(), "m.gguf")
	spec.SHA256 = sha256Hex(data)
	if err := Download(context.Background(), &http.Client{Transport: tr}, spec, nil); err != nil {
		t.Fatalf("Download through redirect: %v", err)
	}
	if got := hfSeen.list()[0].auth; got != "Bearer tok-123" {
		t.Fatalf("hub saw Authorization %q, want the bearer token", got)
	}
	if got := cdnSeen.list()[0].auth; got != "" {
		t.Fatalf("CDN host received Authorization %q; the token must not leave BaseURL", got)
	}
	assertFile(t, spec.Dest, data)
}

func TestOwnerVerifiedValuesAndCache(t *testing.T) {
	var seen seenLog
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.add(r)
		switch r.URL.Path {
		case "/api/organizations/google/overview":
			writeFixture(w, "hf_org_google.json")
		case "/api/organizations/acme/overview":
			_, _ = w.Write([]byte(`{"name":"acme","isVerified":false}`))
		default:
			http.NotFound(w, r) // a user, not an organization
		}
	}))
	defer srv.Close()

	c := &HFClient{BaseURL: srv.URL}
	cases := map[string]bool{"google": true, "acme": false, "alice": false}
	for owner, want := range cases {
		for i := 0; i < 2; i++ {
			got, err := c.OwnerVerified(context.Background(), owner)
			if err != nil {
				t.Fatalf("%s: %v", owner, err)
			}
			if got != want {
				t.Fatalf("%s: verified = %v, want %v", owner, got, want)
			}
		}
		if n := seen.countPath("/api/organizations/" + owner + "/overview"); n != 1 {
			t.Errorf("%s: %d requests for two calls, want 1 (cached)", owner, n)
		}
	}
}

func TestOwnerVerifiedErrorsAreNotCached(t *testing.T) {
	var hits hitCounter
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.add() == 1 {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"isVerified":true}`))
	}))
	defer srv.Close()
	c := &HFClient{BaseURL: srv.URL}
	if _, err := c.OwnerVerified(context.Background(), "flaky"); err == nil {
		t.Fatal("HTTP 500 returned nil error")
	}
	got, err := c.OwnerVerified(context.Background(), "flaky")
	if err != nil || !got {
		t.Fatalf("second call = %v, %v; want true, nil (error must not be cached)", got, err)
	}
}

func TestOwnerVerifiedRejectsBadOwner(t *testing.T) {
	var seen seenLog
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.add(r)
	}))
	defer srv.Close()
	c := &HFClient{BaseURL: srv.URL}
	for _, owner := range []string{"", "a/b", "..", "a b"} {
		if _, err := c.OwnerVerified(context.Background(), owner); err == nil {
			t.Errorf("owner %q: returned nil error", owner)
		}
	}
	if seen.count() != 0 {
		t.Fatal("bad owners made requests")
	}
}

// TestStatusMapping checks every catalog call maps 401/403 to ErrUnauthorized
// and 429 to ErrRateLimited, and that the error never shows the token.
func TestStatusMapping(t *testing.T) {
	const token = "tok-do-not-leak"
	ops := map[string]func(c *HFClient) error{
		"SearchModels": func(c *HFClient) error {
			_, err := c.SearchModels(context.Background(), HFQuery{Sort: "downloads", Limit: 1})
			return err
		},
		"ListFiles": func(c *HFClient) error {
			_, err := c.ListFiles(context.Background(), "acme/tiny")
			return err
		},
		"OwnerVerified": func(c *HFClient) error {
			_, err := c.OwnerVerified(context.Background(), "acme")
			return err
		},
	}
	cases := []struct {
		code int
		want error
	}{
		{http.StatusUnauthorized, ErrUnauthorized},
		{http.StatusForbidden, ErrUnauthorized},
		{http.StatusTooManyRequests, ErrRateLimited},
	}
	for name, op := range ops {
		for _, tc := range cases {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "denied", tc.code)
			}))
			c := &HFClient{BaseURL: srv.URL, Token: token}
			err := op(c)
			srv.Close()
			if !errors.Is(err, tc.want) {
				t.Errorf("%s HTTP %d: %v does not wrap %v", name, tc.code, err, tc.want)
			}
			if err != nil && strings.Contains(err.Error(), token) {
				t.Errorf("%s HTTP %d: error leaks the token", name, tc.code)
			}
		}
	}
}

func TestSearchModelsCombinedQueriesBothFormats(t *testing.T) {
	var seen seenLog
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.add(r)
		_, _ = w.Write([]byte("[]"))
	}))
	defer srv.Close()
	c := &HFClient{BaseURL: srv.URL}
	page, err := c.SearchModels(context.Background(), HFQuery{Search: "qwen", Format: FormatGGUFOrMLX, Sort: "downloads", Limit: 5, Author: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	if page.Next != "" || len(page.Models) != 0 {
		t.Fatalf("empty streams gave Next=%q models=%d", page.Next, len(page.Models))
	}
	reqs := seen.list()
	if len(reqs) != 2 {
		t.Fatalf("%d requests, want 2 (one per format)", len(reqs))
	}
	filters := map[string]bool{}
	for _, r := range reqs {
		filters[r.query.Get("filter")] = true
		for k, want := range map[string]string{"search": "qwen", "author": "acme", "sort": "downloads", "limit": "5"} {
			if got := r.query.Get(k); got != want {
				t.Errorf("query %s = %q, want %q", k, got, want)
			}
		}
	}
	if !filters["gguf"] || !filters["mlx"] {
		t.Fatalf("filters sent = %v, want gguf and mlx", filters)
	}
}

// combinedStreams serves the gguf and mlx streams of the combined listing from
// fixed rows, with the same rows for every sort.
func combinedStreams(t *testing.T, seen *seenLog) *httptest.Server {
	t.Helper()
	const gguf = `[{"id":"acme/g1","author":"acme","downloads":50,"likes":50},` +
		`{"id":"acme/both","author":"acme","downloads":30,"likes":30,"tags":["gguf"]},` +
		`{"id":"acme/g2","author":"acme","downloads":10,"likes":10}]`
	const mlx = `[{"id":"acme/m1","author":"acme","downloads":40,"likes":40},` +
		`{"id":"acme/both","author":"acme","downloads":30,"likes":30,"tags":["mlx"]},` +
		`{"id":"acme/m2","author":"acme","downloads":5,"likes":5}]`
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.add(r)
		switch r.URL.Query().Get("filter") {
		case "gguf":
			_, _ = w.Write([]byte(gguf))
		case "mlx":
			_, _ = w.Write([]byte(mlx))
		default:
			http.NotFound(w, r)
		}
	}))
}

func modelIDs(models []HFModel) []string {
	ids := make([]string, 0, len(models))
	for _, m := range models {
		ids = append(ids, m.ID)
	}
	return ids
}

func TestSearchModelsCombinedMergesAndDedupes(t *testing.T) {
	var seen seenLog
	srv := combinedStreams(t, &seen)
	defer srv.Close()
	c := &HFClient{BaseURL: srv.URL}
	for _, sortBy := range []string{"downloads", "likes"} {
		t.Run(sortBy, func(t *testing.T) {
			page, err := c.SearchModels(context.Background(), HFQuery{Format: FormatGGUFOrMLX, Sort: sortBy, Limit: 5})
			if err != nil {
				t.Fatal(err)
			}
			// acme/both sits in both streams. Its gguf row comes first on the tie.
			want := []string{"acme/g1", "acme/m1", "acme/both", "acme/g2", "acme/m2"}
			if got := modelIDs(page.Models); !reflect.DeepEqual(got, want) {
				t.Fatalf("merged ids = %v, want %v", got, want)
			}
			if page.Models[2].Tags[0] != "gguf" {
				t.Fatalf("duplicate kept the mlx row: %v", page.Models[2].Tags)
			}
		})
	}
}

func TestSearchModelsCombinedTrendingAlternates(t *testing.T) {
	var seen seenLog
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.add(r)
		if r.URL.Query().Get("filter") == "gguf" {
			_, _ = w.Write([]byte(`[{"id":"acme/g1"},{"id":"acme/g2"},{"id":"acme/g3"}]`))
			return
		}
		_, _ = w.Write([]byte(`[{"id":"acme/m1"},{"id":"acme/m2"}]`))
	}))
	defer srv.Close()
	c := &HFClient{BaseURL: srv.URL}
	page, err := c.SearchModels(context.Background(), HFQuery{Format: FormatGGUFOrMLX, Sort: "trending", Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"acme/g1", "acme/m1", "acme/g2", "acme/m2", "acme/g3"}
	if got := modelIDs(page.Models); !reflect.DeepEqual(got, want) {
		t.Fatalf("trending ids = %v, want %v", got, want)
	}
	for _, r := range seen.list() {
		if r.query.Get("sort") != "trendingScore" {
			t.Fatalf("trending stream sent sort=%q, want trendingScore", r.query.Get("sort"))
		}
	}
}

func TestSearchModelsCombinedCursorRoundTrip(t *testing.T) {
	var seen seenLog
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.add(r)
		q := r.URL.Query()
		switch {
		case q.Get("filter") == "gguf" && q.Get("page") == "":
			// Point the next link at this server so it stays on the BaseURL host.
			w.Header().Set("Link", fmt.Sprintf(`<http://%s/api/models?filter=gguf&page=2>; rel="next"`, r.Host))
			_, _ = w.Write([]byte(`[{"id":"acme/g1","downloads":9}]`))
		case q.Get("filter") == "gguf" && q.Get("page") == "2":
			_, _ = w.Write([]byte(`[{"id":"acme/g2","downloads":5}]`))
		case q.Get("filter") == "mlx":
			_, _ = w.Write([]byte(`[{"id":"acme/m1","downloads":7}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &HFClient{BaseURL: srv.URL}
	q := HFQuery{Format: FormatGGUFOrMLX, Sort: "downloads", Limit: 5}

	first, err := c.SearchModels(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"acme/g1", "acme/m1"}; !reflect.DeepEqual(modelIDs(first.Models), want) {
		t.Fatalf("first page ids = %v, want %v", modelIDs(first.Models), want)
	}
	cu, err := url.Parse(first.Next)
	if err != nil || !cu.IsAbs() || cu.Path != "/" {
		t.Fatalf("composite cursor = %q, want an absolute URL with path /", first.Next)
	}
	if cu.Query().Get("mlx") != combinedDone || cu.Query().Get("gguf") == "" {
		t.Fatalf("composite cursor params = %v, want gguf sub-cursor and mlx done", cu.Query())
	}

	before := seen.count()
	q.Cursor = first.Next
	second, err := c.SearchModels(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"acme/g2"}; !reflect.DeepEqual(modelIDs(second.Models), want) {
		t.Fatalf("second page ids = %v, want %v", modelIDs(second.Models), want)
	}
	added := seen.list()[before:]
	if len(added) != 1 || added[0].query.Get("page") != "2" {
		t.Fatalf("second page sent %d requests %v, want one request for gguf page 2", len(added), added)
	}
	if second.Next != "" {
		t.Fatalf("both streams exhausted but Next = %q", second.Next)
	}
}

func TestSearchModelsCombinedCursorRejectsForeignSubCursor(t *testing.T) {
	var local, other seenLog
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		local.add(r)
		_, _ = w.Write([]byte("[]"))
	}))
	defer srv.Close()
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		other.add(r)
		_, _ = w.Write([]byte("[]"))
	}))
	defer foreign.Close()

	evil := url.Values{"gguf": {foreign.URL + "/api/models?filter=gguf&page=2"}, "mlx": {combinedDone}}
	cursors := []string{
		srv.URL + "/?" + evil.Encode(),
		srv.URL + "/?gguf=relative%2Fpath",
		srv.URL + "/api/models?filter=gguf&page=2", // a single-stream cursor, not a composite one
	}
	c := &HFClient{BaseURL: srv.URL}
	for _, cur := range cursors {
		if _, err := c.SearchModels(context.Background(), HFQuery{Format: FormatGGUFOrMLX, Sort: "downloads", Limit: 2, Cursor: cur}); err == nil {
			t.Errorf("cursor %q: returned nil error", cur)
		}
	}
	if local.count() != 0 || other.count() != 0 {
		t.Fatalf("rejected cursors reached a server: local=%d foreign=%d", local.count(), other.count())
	}
}

func TestTrimPartialRune(t *testing.T) {
	cases := []struct{ in, want string }{
		{"abc", "abc"},
		{"café", "café"},               // whole two-byte rune
		{"caf\xc3", "caf"},             // first byte of a two-byte rune
		{"x\xf0\x9f", "x"},             // two of four bytes
		{"x\xf0\x9f\x98", "x"},         // three of four bytes
		{"x\U0001F600", "x\U0001F600"}, // whole four-byte rune
		{"ab\xff", "ab"},               // a stray invalid byte at the end
	}
	for _, tc := range cases {
		if got := string(trimPartialRune([]byte(tc.in))); got != tc.want {
			t.Errorf("trimPartialRune(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestModelCardTrimsRuneSplitAtCap(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The two-byte é straddles the cap, so the read ends after its first byte.
		_, _ = w.Write([]byte(strings.Repeat("a", maxCardBytes-1) + "é"))
	}))
	defer srv.Close()
	c := &HFClient{BaseURL: srv.URL}
	got, err := c.ModelCard(context.Background(), "acme/tiny")
	if err != nil {
		t.Fatal(err)
	}
	if want := maxCardBytes - 1; len(got) != want {
		t.Fatalf("ModelCard length = %d, want %d", len(got), want)
	}
	if !utf8.ValidString(got) {
		t.Fatal("ModelCard kept a partial rune at the cap")
	}
}

func TestModelCardStripsFrontmatterAndTrims(t *testing.T) {
	var seen seenLog
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.add(r)
		if r.URL.Path != "/acme/tiny/raw/main/README.md" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("---\nlicense: mit\ntags:\n  - gguf\n---\n\n# Tiny\n\nA small model.\n"))
	}))
	defer srv.Close()
	c := &HFClient{BaseURL: srv.URL}
	got, err := c.ModelCard(context.Background(), "acme/tiny")
	if err != nil {
		t.Fatal(err)
	}
	if want := "# Tiny\n\nA small model."; got != want {
		t.Fatalf("ModelCard = %q, want %q", got, want)
	}
}

func TestModelCardWithoutFrontmatterIsUnchanged(t *testing.T) {
	cases := map[string]string{
		"no frontmatter":        "# Plain\n\nBody\n",
		"unclosed frontmatter":  "---\nlicense: mit\n# not closed\n",
		"rule later in the doc": "# Title\n\n---\n\nmore\n",
	}
	for name, body := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(body))
		}))
		c := &HFClient{BaseURL: srv.URL}
		got, err := c.ModelCard(context.Background(), "acme/tiny")
		srv.Close()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if want := strings.TrimSpace(body); got != want {
			t.Errorf("%s: ModelCard = %q, want %q", name, got, want)
		}
	}
}

func TestModelCardMissingIsEmptyNoError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()
	c := &HFClient{BaseURL: srv.URL}
	got, err := c.ModelCard(context.Background(), "acme/tiny")
	if err != nil || got != "" {
		t.Fatalf("ModelCard on 404 = %q, %v; want \"\", nil", got, err)
	}
}

func TestModelCardErrorStatusIsReturned(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "slow down", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	c := &HFClient{BaseURL: srv.URL}
	if _, err := c.ModelCard(context.Background(), "acme/tiny"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("ModelCard on 429 = %v, want ErrRateLimited", err)
	}
}

func TestModelCardBodyIsCapped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("a", maxCardBytes+4096)))
	}))
	defer srv.Close()
	c := &HFClient{BaseURL: srv.URL}
	got, err := c.ModelCard(context.Background(), "acme/tiny")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != maxCardBytes {
		t.Fatalf("ModelCard length = %d, want %d", len(got), maxCardBytes)
	}
}

func TestModelCardRejectsBadRepoWithoutRequest(t *testing.T) {
	var seen seenLog
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.add(r)
		_, _ = w.Write([]byte("# card"))
	}))
	defer srv.Close()
	c := &HFClient{BaseURL: srv.URL}
	for _, repo := range []string{"", "noslash", "a/b/c", "../etc", "a/..", "a/b?x=1"} {
		if _, err := c.ModelCard(context.Background(), repo); err == nil {
			t.Errorf("repo %q: returned nil error", repo)
		}
	}
	if n := seen.count(); n != 0 {
		t.Fatalf("bad repos made %d requests", n)
	}
}

func TestModelArchitectureReadsGGUFArchitecture(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/models/acme/tiny" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"id":"acme/tiny","gguf":{"architecture":"qwen3moe","total":1}}`))
	}))
	defer srv.Close()
	c := &HFClient{BaseURL: srv.URL}
	got, err := c.ModelArchitecture(context.Background(), "acme/tiny")
	if err != nil {
		t.Fatal(err)
	}
	if got != "qwen3moe" {
		t.Fatalf("ModelArchitecture = %q, want qwen3moe", got)
	}
}

func TestModelArchitectureMissingGGUFIsEmptyNoError(t *testing.T) {
	bodies := []string{`{"id":"acme/tiny"}`, `{"id":"acme/tiny","gguf":{}}`}
	for _, body := range bodies {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(body))
		}))
		c := &HFClient{BaseURL: srv.URL}
		got, err := c.ModelArchitecture(context.Background(), "acme/tiny")
		srv.Close()
		if err != nil || got != "" {
			t.Fatalf("body %s: ModelArchitecture = %q, %v; want \"\", nil", body, got, err)
		}
	}
}

func TestModelArchitectureNotFoundIsStatusError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()
	c := &HFClient{BaseURL: srv.URL}
	_, err := c.ModelArchitecture(context.Background(), "acme/tiny")
	var se *statusError
	if !errors.As(err, &se) || se.code != http.StatusNotFound {
		t.Fatalf("ModelArchitecture on 404 = %v, want a statusError with code 404", err)
	}
}

func TestModelArchitectureMalformedBodyIsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"gguf":`))
	}))
	defer srv.Close()
	c := &HFClient{BaseURL: srv.URL}
	if _, err := c.ModelArchitecture(context.Background(), "acme/tiny"); err == nil {
		t.Fatal("ModelArchitecture on a malformed body returned nil error")
	}
}
