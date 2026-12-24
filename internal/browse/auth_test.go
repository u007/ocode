package browse

import "testing"

// TestRedeemIsOneTime: a grant redeems once for a session on its own stateKey;
// a second redeem of the same grant fails. (Replaces the page-route grant test,
// whose handler is removed; redeem is the kept path ServeCDP uses.)
func TestRedeemIsOneTime(t *testing.T) {
	s := New("apitoken", nil)
	grant := s.MintGrant("tab:abc", "")

	cookie, stateKey, ok := s.auth.redeem(grant)
	if !ok || cookie == "" || stateKey != "tab:abc" {
		t.Fatalf("first redeem = (%q, %q, %v), want a session for tab:abc", cookie, stateKey, ok)
	}
	if _, _, ok := s.auth.redeem(grant); ok {
		t.Fatal("grant was reusable; must be one-time")
	}
}

// TestSPAOriginFollowsGrantUntilRevoke: the origin recorded when a grant is minted
// is the one spaOriginFor returns (the origin the CDP websocket must match); after
// Revoke it falls back to the server-wide SPA origin. (Replaces the page-route
// bootstrap test, whose handler is removed.)
func TestSPAOriginFollowsGrantUntilRevoke(t *testing.T) {
	s := New("apitoken", nil)
	s.SetSPAOrigin("http://127.0.0.1:4096")
	s.MintGrant("tab:o", "http://localhost:4096")
	if got := s.spaOriginFor("tab:o"); got != "http://localhost:4096" {
		t.Fatalf("spaOriginFor after mint = %q, want the grant's origin", got)
	}

	s.Revoke("tab:o")
	if got := s.spaOriginFor("tab:o"); got != "http://127.0.0.1:4096" {
		t.Fatalf("after revoke spaOriginFor = %q, want the server-wide origin", got)
	}
}
