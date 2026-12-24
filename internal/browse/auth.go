package browse

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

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
// the panel; partition is the project login pool the session shares site
// cookies with ("" = legacy per-surface pool). The session cookie itself stays
// per-surface (tabCookieName(stateKey)): browsers match cookies by host, not
// port, so every tab origin on 127.0.0.1 would overwrite a project-named
// cookie. Sharing happens in the jar and the Chrome context, keyed by partition.
type browseSession struct {
	stateKey  string
	partition string
}

// authStore holds one-time grants and live browse sessions. Grants are
// minted by the main server (after it has authenticated the API token) and
// redeemed exactly once for a session cookie (see ServeCDP).
type authStore struct {
	mu       sync.Mutex
	grants   map[string]grantEntry
	sessions map[string]browseSession // cookie value -> session state
	// origins records, per stateKey, the SPA origin that minted the grant. The
	// CDP websocket's Origin header must equal it (see ServeCDP in
	// cdpsocket.go). It is the Origin header of the grant request, not the
	// server's bound listener address.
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
func (a *authStore) redeem(grant string) (cookie, stateKey string, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	e, present := a.grants[grant]
	if !present || time.Now().After(e.expires) {
		delete(a.grants, grant)
		return "", "", false
	}
	delete(a.grants, grant)
	cookie = randToken()
	a.sessions[cookie] = browseSession{stateKey: e.stateKey, partition: e.partition}
	return cookie, e.stateKey, true
}

// sessionPartition reports the project login pool a session belongs to (""
// for a legacy per-surface session). The jar and Chrome context key off it.
func (a *authStore) sessionPartition(cookie string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sessions[cookie].partition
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
