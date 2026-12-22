package browse

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"sync"
	"time"
)

const browseCookie = "ocode_browse"

type grantEntry struct {
	stateKey string
	// partition is the server-validated project login pool this grant's
	// session belongs to ("" = legacy per-surface pool). The main server
	// derives it from the requested project identity, never trusts a raw
	// client string. See PartitionKey.
	partition string
	expires   time.Time
}

// browseSession is the server-authoritative per-session state. stateKey pins
// the panel; localDoc records whether the session's LAST DOCUMENT was served
// from local mode. It is the ONLY signal used to authorize local-mode
// requests — never the Referer header (a suppressed, missing, or malicious
// Referer must not widen the surface). localDoc is set true only when a fresh
// SPA grant redeems against a local target, and is flipped back to false the
// moment an external document is served. While it is false, every local-mode
// request (documents AND subresources) is refused, so an external page cannot
// probe the local network through the panel's session.
type browseSession struct {
	stateKey string
	// partition is the project login pool this session shares site
	// cookies with ("" = legacy per-surface pool). The session cookie
	// itself stays per-surface (tabCookieName(stateKey)): browsers match
	// cookies by host, not port, so every tab origin on 127.0.0.1 would
	// overwrite a project-named cookie. Sharing happens in the jar and
	// the Chrome context, keyed by partition.
	partition string
	localDoc  bool
}

// authStore holds one-time grants and live browse sessions. Grants are
// minted by the main server (after it has authenticated the API token) and
// redeemed exactly once for a scoped HttpOnly cookie confined to /b/.
type authStore struct {
	mu       sync.Mutex
	grants   map[string]grantEntry
	sessions map[string]browseSession // cookie value -> session state
	// origins records, per stateKey, the SPA origin that minted the grant.
	// The capture script posts telemetry with this exact targetOrigin, so it
	// must be the origin the SPA page was loaded from (Origin header of the
	// grant request) — not the server's bound listener address.
	origins map[string]string
}

func newAuthStore() *authStore {
	return &authStore{grants: map[string]grantEntry{}, sessions: map[string]browseSession{}, origins: map[string]string{}}
}

func randToken() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand failure is unrecoverable and must not be swallowed.
		panic("browse: crypto/rand failed: " + err.Error())
	}
	return hex.EncodeToString(b)
}

// MintPartition is mint with the project login pool recorded on the grant.
// partition must already be server-validated by the caller (see
// Server.MintGrantPartition); "" keeps the legacy per-surface pool.
func (a *authStore) mintPartition(stateKey, partition, spaOrigin string) string {
	tok := randToken()
	a.mu.Lock()
	a.grants[tok] = grantEntry{stateKey: stateKey, partition: partition, expires: time.Now().Add(60 * time.Second)}
	if spaOrigin != "" {
		a.origins[stateKey] = spaOrigin
	}
	a.mu.Unlock()
	return tok
}

func (a *authStore) mint(stateKey, spaOrigin string) string {
	return a.mintPartition(stateKey, "", spaOrigin)
}

func (a *authStore) originFor(stateKey string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	o, ok := a.origins[stateKey]
	return o, ok
}

// redeem consumes a grant (one-time) and returns a new session cookie value.
// localDoc is whether the grant's target was a local/private upstream (the
// SPA initiated this navigation, so local mode is authorized for the session).
func (a *authStore) redeem(grant string, localDoc bool) (cookie, stateKey string, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	e, present := a.grants[grant]
	if !present || time.Now().After(e.expires) {
		delete(a.grants, grant)
		return "", "", false
	}
	delete(a.grants, grant)
	cookie = randToken()
	a.sessions[cookie] = browseSession{stateKey: e.stateKey, partition: e.partition, localDoc: localDoc}
	return cookie, e.stateKey, true
}

// grantStateKey reports the stateKey a live grant was minted for, without
// consuming it. A tab listener uses it to refuse a grant minted for another
// panel before redeem sets a cookie on the listener's origin.
func (a *authStore) grantStateKey(grant string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	e, present := a.grants[grant]
	if !present || time.Now().After(e.expires) {
		return "", false
	}
	return e.stateKey, true
}

func (a *authStore) sessionStateKey(cookie string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.sessions[cookie]
	return s.stateKey, ok
}

// sessionPartition reports the project login pool a session belongs to (""
// for a legacy per-surface session). The jar and Chrome context key off it.
func (a *authStore) sessionPartition(cookie string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sessions[cookie].partition
}

// partitionForCookie resolves a request's session cookie to its jar key: the
// session's partition when it has one, else its stateKey (legacy behaviour).
func (a *authStore) partitionForCookie(cookie string) (string, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.sessions[cookie]
	if !ok {
		return "", false
	}
	if s.partition != "" {
		return s.partition, true
	}
	return s.stateKey, true
}

// partitionsForStateKey returns the distinct pools the surface's live
// sessions belong to ("" entries are legacy per-surface sessions).
func (a *authStore) partitionsForStateKey(stateKey string) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	seen := map[string]bool{}
	var out []string
	for _, s := range a.sessions {
		if s.stateKey == stateKey && !seen[s.partition] {
			seen[s.partition] = true
			out = append(out, s.partition)
		}
	}
	return out
}

// revokePartition drops every session of one project pool. Tab close does
// NOT call this: closing one surface ends only its own sessions (revoke).
func (a *authStore) revokePartition(partition string) {
	if partition == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for c, s := range a.sessions {
		if s.partition == partition {
			delete(a.sessions, c)
		}
	}
}

// isValidSession reports whether the cookie belongs to a live session for
// stateKey. Used by non-/b/ endpoints (the TLS __bypass POST) that must
// authorize without minting a redirect.
func (a *authStore) isValidSession(cookie, stateKey string) bool {
	sk, ok := a.sessionStateKey(cookie)
	return ok && sk == stateKey
}

// sessionLocalDoc reports whether the session is currently in local mode.
// The session is only ever marked local by a fresh local-target grant.
func (a *authStore) sessionLocalDoc(cookie string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.sessions[cookie]
	return ok && s.localDoc
}

// setLocalDoc transitions the session's mode. Called on every document load:
// an external document sets local=false (the session left local mode); a
// local document keeps it true. Unknown/expired cookies are a no-op.
func (a *authStore) setLocalDoc(cookie string, v bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.sessions[cookie]
	if !ok {
		return
	}
	s.localDoc = v
	a.sessions[cookie] = s
}

func (a *authStore) revoke(stateKey string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for c, sk := range a.sessions {
		if sk.stateKey == stateKey {
			delete(a.sessions, c)
		}
	}
	delete(a.origins, stateKey)
}

// authenticate resolves the request to a stateKey, redeeming a ?__grant= on
// first navigation. Returns (stateKey, redirectURL, ok). When redirectURL is
// non-empty the caller must 302 there after setting the returned cookie.
// A grant whose target is a local upstream marks the new session local
// (localDoc=true) — the sole way private-host mode is entered. Remote-workspace
// mode changes the transport used for public hosts, not this security state.
//
// local is whether the request's target is a local upstream; the caller knows
// it (prefix mode parses it from the path, a tab listener has it bound).
// cookieName is the session cookie this origin reads and sets: browseCookie for
// the prefix origin, a per-tab name for a tab listener (tab_origin.go).
//
// basePath is the mount prefix the origin is served under ("" = root-mounted).
// It must be applied to BOTH the session cookie's Path and the redemption
// redirect: a redirect to a bare "/b/..." would leave the mount and land on
// the wrong origin, and a cookie scoped to "/b/" would never be sent for the
// prefixed path. See basepath.go.
func (a *authStore) authenticate(w http.ResponseWriter, r *http.Request, basePath, cookieName string, local bool) (string, string, bool) {
	if g := r.URL.Query().Get("__grant"); g != "" {
		cookieVal, stateKey, ok := a.redeem(g, local)
		if !ok {
			return "", "", false
		}
		// The cookie must cover BOTH the /b/ route tree AND the capture
		// script ("/__ocode_capture.js"), because the injected <script src>
		// is a ROOT-RELATIVE path: a cookie scoped to "/b/" is not sent for
		// it, so the capture bundle would 401 at the proxy gate and the
		// panel would lose its console/network/telemetry bridge entirely.
		// Path is the mount prefix itself ("" = root) so it covers every
		// path the origin serves under this mount.
		http.SetCookie(w, &http.Cookie{
			Name: cookieName, Value: cookieVal, Path: cookiePath(basePath),
			HttpOnly: true, SameSite: http.SameSiteLaxMode,
		})
		clean := *r.URL
		// Origin-form requests carry no scheme or host. An absolute-form
		// request URI does, and must not turn the redirect into an
		// off-origin one.
		clean.Scheme = ""
		clean.Host = ""
		q := clean.Query()
		q.Del("__grant")
		clean.RawQuery = q.Encode()
		return stateKey, withBasePath(basePath, clean.String()), true
	}
	c, err := r.Cookie(cookieName)
	if err != nil {
		return "", "", false // no cookie, no grant: reject.
	}
	sk, ok := a.sessionStateKey(c.Value)
	return sk, "", ok
}
