package cdp

import (
	"testing"
)

// adoptedByTargetID returns the registered target whose Chrome targetID is id.
func adoptedByTargetID(m *Manager, id string) *Target {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.targets {
		if t.targetID == id {
			return t
		}
	}
	return nil
}

// TestManagerPopupAdoptsOpenerScope pins the scope and proxy credentials an
// adopted popup gets. A popup shares its opener's browser context, so it must
// authenticate as the opener's egress scope: from a live target in that context,
// else from the pooled partition that owns it. Its own state key must never
// become its scope.
func TestManagerPopupAdoptsOpenerScope(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	m := NewManager(ManagerOptions{})

	proxy, err := NewEgressProxy(newRefuseAllDialer())
	if err != nil {
		t.Fatalf("NewEgressProxy: %v", err)
	}
	t.Cleanup(func() { _ = proxy.Close() })
	m.mu.Lock()
	m.proxy = proxy
	m.mu.Unlock()
	_, pass := proxy.UserPass()

	// A live opener in ctx-A (its own scope) and a pooled partition projB
	// owning ctx-B with no live target yet.
	m.mu.Lock()
	m.targets["tab:opener"] = &Target{
		stateKey:         "tab:opener",
		browserContextID: "ctx-A",
		scope:            "partition:projA",
		targetID:         "target-opener",
	}
	m.partitionCtxs["projB"] = "ctx-B"
	m.mu.Unlock()

	cases := []struct {
		name      string
		targetID  string
		bcID      string
		wantScope string
	}{
		{"live opener in the same context", "target-popA", "ctx-A", "partition:projA"},
		{"pooled partition owns the context", "target-popB", "ctx-B", "partition:projB"},
		{"unknown context gets no scope", "target-popX", "ctx-none", ""},
	}
	for _, tc := range cases {
		m.maybeRegisterNewTab(tc.targetID, "page", "https://localhost:1/", tc.bcID, "sess-"+tc.targetID, stub.Conn())
		got := adoptedByTargetID(m, tc.targetID)
		if got == nil {
			t.Fatalf("%s: popup %s was not registered", tc.name, tc.targetID)
		}
		if got.scope != tc.wantScope {
			t.Fatalf("%s: scope = %q, want %q", tc.name, got.scope, tc.wantScope)
		}
		if got.scope != "" && got.scope == "state:"+got.stateKey {
			t.Fatalf("%s: popup took its own state key as scope", tc.name)
		}
		if tc.wantScope == "" {
			if got.proxyUser != "" || got.proxyPass != "" {
				t.Fatalf("%s: unscoped popup got proxy credentials", tc.name)
			}
			continue
		}
		if want := proxy.ScopedUser(tc.wantScope); got.proxyUser != want {
			t.Fatalf("%s: proxyUser = %q, want %q", tc.name, got.proxyUser, want)
		}
		if got.proxyPass != pass {
			t.Fatalf("%s: proxyPass not the shared proxy password", tc.name)
		}
	}
}
