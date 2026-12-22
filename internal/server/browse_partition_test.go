package server

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/browse"
)

func testRequest() *http.Request {
	return httptest.NewRequest(http.MethodPost, "/api/browse/grant", nil)
}

// redeemForTest redeems a grant on bs through its HTTP handler on the
// grant's own stateKey, returning the session cookie value.
func redeemForTest(t *testing.T, bs *browse.Server, grant, stateKey string) (string, string, bool) {
	t.Helper()
	req := httptest.NewRequest("GET", "/b/"+stateKey+"/http/127.0.0.1:1/?__grant="+grant, nil)
	req.RemoteAddr = "127.0.0.1:5555"
	w := httptest.NewRecorder()
	bs.Handler().ServeHTTP(w, req)
	if w.Code != http.StatusFound {
		return "", "", false
	}
	for _, c := range w.Result().Cookies() {
		if strings.HasPrefix(c.Name, "ocode_browse") {
			return c.Value, c.Name, true
		}
	}
	return "", "", false
}

// browsePartitionForProject must pool ONLY an exact allowedProjectRoots
// match. A forged path, a traversal, or an unknown project degrades to ""
// (per-surface), never to another project's pool.
func TestBrowsePartitionForProjectValidates(t *testing.T) {
	root := t.TempDir()
	s := &Server{handler: &Handler{workDir: root}}

	if got, want := s.browsePartitionForProject(root), "local:"+filepath.Clean(root); got != want {
		t.Fatalf("valid root: got %q want %q", got, want)
	}
	// Trailing-slash and ./ spellings of the same root still pool.
	if got := s.browsePartitionForProject(root + "/"); got == "" {
		t.Fatal("trailing slash spelling must pool")
	}
	if got := s.browsePartitionForProject(filepath.Join(root, ".", "sub", "..")); got == "" {
		t.Fatal("dot-segment spelling of the root must pool")
	}
	for _, forged := range []string{
		"",
		"/etc",
		root + "/subdir",
		root + "/../" + "sibling",
		"~root-not-home",
		"/tmp/project-a",
	} {
		if got := s.browsePartitionForProject(forged); got != "" {
			t.Errorf("forged %q pooled as %q, want per-surface", forged, got)
		}
	}
}

// A grant minted with a valid project path joins the pool; a forged path
// mints a legacy per-surface grant (no partition on the redeemed session).
func TestMintGrantForProjectPoolsOnlyWhenValid(t *testing.T) {
	root := t.TempDir()
	bs := browse.New("", nil)
	s := &Server{handler: &Handler{workDir: root}}
	s.browse = bs

	// Valid: session carries the pool.
	grant := s.mintBrowseGrantForProject(testRequest(), "tab:a", root)
	cookie, _, ok := redeemForTest(t, bs, grant, "tab:a")
	if !ok {
		t.Fatal("valid grant did not redeem")
	}
	if key, ok := bs.PartitionKeyForCookie(cookie); !ok || key != "local:"+filepath.Clean(root) {
		t.Fatalf("valid grant pool key = %q,%v want local root", key, ok)
	}

	// Forged: session is legacy — its own stateKey is the pool key.
	grant = s.mintBrowseGrantForProject(testRequest(), "tab:b", "/etc/passwd")
	cookie, _, ok = redeemForTest(t, bs, grant, "tab:b")
	if !ok {
		t.Fatal("forged-path grant did not redeem")
	}
	if key, _ := bs.PartitionKeyForCookie(cookie); key != "tab:b" {
		t.Fatalf("forged grant pool key = %q, want legacy tab:b", key)
	}
}
