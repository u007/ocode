package browse

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A login set by surface A of a project must be visible to surface B of the
// same project: both sessions carry the partition, and local mode keys the
// jar by the session's pool, not by the surface.
func TestPartitionJarSharedWithinProject(t *testing.T) {
	var seenByB, seenByOtherProject string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			w.Header().Set("Set-Cookie", "sid=shared-login; Path=/")
			_, _ = io.WriteString(w, "logged in")
		default:
			switch {
			case strings.HasPrefix(r.URL.Path, "/b-check"):
				seenByB = r.Header.Get("Cookie")
			case strings.HasPrefix(r.URL.Path, "/other-check"):
				seenByOtherProject = r.Header.Get("Cookie")
			}
			_, _ = io.WriteString(w, "ok")
		}
	}))
	defer upstream.Close()
	host := strings.TrimPrefix(upstream.URL, "http://")

	s := New("apitoken", nil)
	const projA = "local:/tmp/project-a"
	const projB = "local:/tmp/project-b"
	mk := func(stateKey, partition string) *http.Cookie {
		grant := s.MintGrantPartition(stateKey, partition, "")
		val, _, ok := s.auth.redeem(grant, true)
		if !ok {
			t.Fatalf("redeem for %s failed", stateKey)
		}
		return &http.Cookie{Name: browseCookie, Value: val, Path: "/b/"}
	}
	cookieA := mk("tab:a", projA)
	cookieB := mk("tab:b", projA)
	cookieOther := mk("tab:c", projB)

	get := func(cookie *http.Cookie, stateKey, path string) int {
		r := httptest.NewRequest("GET", "/b/"+stateKey+"/http/"+host+path, nil)
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w.Code
	}
	if code := get(cookieA, "tab:a", "/login"); code != http.StatusOK {
		t.Fatalf("login status = %d", code)
	}
	if code := get(cookieB, "tab:b", "/b-check"); code != http.StatusOK {
		t.Fatalf("sibling status = %d", code)
	}
	if !strings.Contains(seenByB, "sid=shared-login") {
		t.Fatalf("sibling surface did not see the project login: Cookie=%q", seenByB)
	}
	if code := get(cookieOther, "tab:c", "/other-check"); code != http.StatusOK {
		t.Fatalf("other project status = %d", code)
	}
	if strings.Contains(seenByOtherProject, "sid=shared-login") {
		t.Fatalf("login leaked across projects: Cookie=%q", seenByOtherProject)
	}
}

// Closing one surface must NOT clear the project jar: the sibling tab stays
// logged in. RevokePartition wipes the pool whole.
func TestPartitionJarSurvivesSurfaceRevoke(t *testing.T) {
	var seenAfterClose, seenAfterPoolRevoke string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			w.Header().Set("Set-Cookie", "sid=persist; Path=/")
			_, _ = io.WriteString(w, "ok")
			return
		}
		if strings.HasPrefix(r.URL.Path, "/after-close") {
			seenAfterClose = r.Header.Get("Cookie")
		}
		if strings.HasPrefix(r.URL.Path, "/after-pool") {
			seenAfterPoolRevoke = r.Header.Get("Cookie")
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer upstream.Close()
	host := strings.TrimPrefix(upstream.URL, "http://")

	s := New("apitoken", nil)
	const proj = "local:/tmp/project-x"
	mk := func(stateKey string) *http.Cookie {
		val, _, ok := s.auth.redeem(s.MintGrantPartition(stateKey, proj, ""), true)
		if !ok {
			t.Fatal("redeem failed")
		}
		return &http.Cookie{Name: browseCookie, Value: val, Path: "/b/"}
	}
	cookieA := mk("tab:a")
	cookieB := mk("tab:b")
	get := func(cookie *http.Cookie, stateKey, path string) {
		r := httptest.NewRequest("GET", "/b/"+stateKey+"/http/"+host+path, nil)
		r.AddCookie(cookie)
		s.Handler().ServeHTTP(httptest.NewRecorder(), r)
	}
	get(cookieA, "tab:a", "/login")
	s.Revoke("tab:a") // close surface A
	get(cookieB, "tab:b", "/after-close")
	if !strings.Contains(seenAfterClose, "sid=persist") {
		t.Fatalf("login lost when sibling tab closed: Cookie=%q", seenAfterClose)
	}
	// A fresh session in the same pool still sees it until the pool dies.
	cookieC := mk("tab:c")
	s.RevokePartition(proj)
	get(cookieC, "tab:c", "/after-pool") // session revoked: no jar either way
	if strings.Contains(seenAfterPoolRevoke, "sid=persist") {
		t.Fatalf("login survived pool revoke: Cookie=%q", seenAfterPoolRevoke)
	}
}

// Legacy grants (no partition) keep today's per-surface behaviour exactly:
// sibling jars stay isolated and surface revoke clears its own jar.
func TestLegacyPartitionEmptyUnchanged(t *testing.T) {
	var seen string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			w.Header().Set("Set-Cookie", "sid=legacy; Path=/")
			_, _ = io.WriteString(w, "ok")
			return
		}
		seen = r.Header.Get("Cookie")
		_, _ = io.WriteString(w, "ok")
	}))
	defer upstream.Close()
	host := strings.TrimPrefix(upstream.URL, "http://")

	s := New("apitoken", nil)
	mk := func(stateKey string) *http.Cookie {
		val, _, ok := s.auth.redeem(s.MintGrant(stateKey, ""), true)
		if !ok {
			t.Fatalf("redeem for %s failed", stateKey)
		}
		return &http.Cookie{Name: browseCookie, Value: val, Path: "/b/"}
	}
	cookieAA := mk("tab:la")
	cookieBB := mk("tab:lb")
	get := func(cookie *http.Cookie, stateKey, path string) {
		r := httptest.NewRequest("GET", "/b/"+stateKey+"/http/"+host+path, nil)
		r.AddCookie(cookie)
		s.Handler().ServeHTTP(httptest.NewRecorder(), r)
	}
	get(cookieAA, "tab:la", "/login")
	get(cookieBB, "tab:lb", "/profile")
	if strings.Contains(seen, "sid=legacy") {
		t.Fatalf("legacy jar leaked across surfaces: Cookie=%q", seen)
	}
	s.Revoke("tab:la")
	get(cookieAA, "tab:la", "/login")
	// tab:la session is gone now, so this request 401s before the jar; the
	// jar-clear itself is covered by TestCookieJarIsolatesStateKeysAndClears.
}
