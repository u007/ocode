package cdp

import (
	"context"
	"testing"
	"time"
)

// Two tabs of one project partition share ONE pooled browser context (one
// createBrowserContext call); an unpartitioned tab still gets its own.
func TestAttachPartitionSharesContextWithinProject(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	m := newTestManager(t, stub, nil, nil)
	defer m.Close(context.Background())
	ctx := context.Background()
	const proj = "local:/tmp/project-a"

	if _, err := m.AttachPartition(ctx, proj, "tab:a", &testSink{}); err != nil {
		t.Fatalf("attach a: %v", err)
	}
	if _, err := m.AttachPartition(ctx, proj, "tab:b", &testSink{}); err != nil {
		t.Fatalf("attach b: %v", err)
	}
	time.Sleep(30 * time.Millisecond)
	if n := len(stub.CallsFor("Target.createBrowserContext")); n != 1 {
		t.Fatalf("project tabs created %d contexts, want 1 shared pool", n)
	}
	// Both targets record the partition and the same context id.
	m.mu.Lock()
	ta, tb := m.targets["tab:a"], m.targets["tab:b"]
	m.mu.Unlock()
	if ta == nil || tb == nil {
		t.Fatal("missing pooled targets")
	}
	if ta.partition != proj || tb.partition != proj {
		t.Fatalf("partitions = %q/%q, want %q", ta.partition, tb.partition, proj)
	}
	if ta.browserContextID != tb.browserContextID {
		t.Fatalf("context ids differ: %q vs %q", ta.browserContextID, tb.browserContextID)
	}

	// Closing one pooled tab must NOT dispose the shared context.
	if err := m.CloseTarget(ctx, "tab:a"); err != nil {
		t.Fatalf("close a: %v", err)
	}
	time.Sleep(30 * time.Millisecond)
	if n := len(stub.CallsFor("Target.disposeBrowserContext")); n != 0 {
		t.Fatalf("tab close disposed the pooled context %d times, want 0", n)
	}
}

// A different project gets its own context, and RevokePartition disposes
// exactly that pool.
func TestAttachPartitionIsolatesProjectsAndRevokesPool(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	m := newTestManager(t, stub, nil, nil)
	defer m.Close(context.Background())
	ctx := context.Background()

	if _, err := m.AttachPartition(ctx, "local:/tmp/a", "tab:a", &testSink{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.AttachPartition(ctx, "local:/tmp/b", "tab:b", &testSink{}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	if n := len(stub.CallsFor("Target.createBrowserContext")); n != 2 {
		t.Fatalf("two projects created %d contexts, want 2", n)
	}
	m.RevokePartition("local:/tmp/a")
	time.Sleep(30 * time.Millisecond)
	m.mu.Lock()
	_, aAlive := m.targets["tab:a"]
	b, bAlive := m.targets["tab:b"]
	m.mu.Unlock()
	if aAlive {
		t.Fatal("revoked project's tab still registered")
	}
	if !bAlive || b == nil {
		t.Fatal("other project's tab was revoked too")
	}
	if n := len(stub.CallsFor("Target.disposeBrowserContext")); n != 1 {
		t.Fatalf("dispose calls = %d, want exactly the revoked pool", n)
	}
}

// EnsureHeadlessPartition joins the pool for a headless agent tab.
func TestEnsureHeadlessPartitionJoinsPool(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	m := newTestManager(t, stub, nil, nil)
	defer m.Close(context.Background())
	ctx := context.Background()
	const proj = "local:/tmp/agent-proj"

	if _, err := m.AttachPartition(ctx, proj, "tab:panel", &testSink{}); err != nil {
		t.Fatal(err)
	}
	tgt, created, err := m.EnsureHeadlessPartition(ctx, proj, "tab:agent")
	if err != nil {
		t.Fatal(err)
	}
	if !created || tgt == nil {
		t.Fatalf("created=%v tgt=%v, want a fresh pooled tab", created, tgt)
	}
	if tgt.partition != proj {
		t.Fatalf("agent tab partition = %q, want %q", tgt.partition, proj)
	}
	time.Sleep(30 * time.Millisecond)
	if n := len(stub.CallsFor("Target.createBrowserContext")); n != 1 {
		t.Fatalf("agent tab created %d contexts, want the pool's 1", n)
	}
}
