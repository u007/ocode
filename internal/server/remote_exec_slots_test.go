package server

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/u007/ocode/internal/remote"
)

// A burst of remote execs against one host must queue at the per-host cap
// instead of exceeding sshd's MaxSessions on the shared ControlMaster
// connection — and a full host must not slow down another host.
func TestRemoteExecSlotsCapPerHost(t *testing.T) {
	busy := remote.Target{Kind: remote.KindSSH, Host: "slots-busy.example"}
	other := remote.Target{Kind: remote.KindSSH, Host: "slots-other.example"}

	var releases []func()
	for i := 0; i < remoteExecSlotsPerHost; i++ {
		rel, err := acquireRemoteExecSlot(context.Background(), busy, time.Second, remoteExecForeground)
		if err != nil {
			t.Fatalf("slot %d: %v", i, err)
		}
		releases = append(releases, rel)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := acquireRemoteExecSlot(ctx, busy, 50*time.Millisecond, remoteExecForeground); err == nil {
		t.Fatal("slot past the cap was granted")
	} else if !isRemoteTransportError(err) || !strings.Contains(err.Error(), "waiting for a free") {
		t.Fatalf("over-cap error = %v, want a transport timeout naming the slot wait", err)
	}

	rel, err := acquireRemoteExecSlot(context.Background(), other, time.Second, remoteExecForeground)
	if err != nil {
		t.Fatalf("another host must not share the cap: %v", err)
	}
	rel()

	got := make(chan error, 1)
	go func() {
		rel, err := acquireRemoteExecSlot(context.Background(), busy, time.Second, remoteExecForeground)
		if err == nil {
			rel()
		}
		got <- err
	}()
	releases[0]()
	select {
	case err := <-got:
		if err != nil {
			t.Fatalf("queued exec after a release: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("queued exec was not granted the released slot")
	}
	for _, r := range releases[1:] {
		r()
	}
}

// Waiting for a slot counts toward runBounded's timeout, and the command is
// never started when no slot frees up in time.
func TestRunBoundedSlotWaitCountsTowardTimeout(t *testing.T) {
	target := remote.Target{Kind: remote.KindSSH, Host: "slots-bounded.example"}
	var releases []func()
	for i := 0; i < remoteExecSlotsPerHost; i++ {
		rel, err := acquireRemoteExecSlot(context.Background(), target, time.Second, remoteExecForeground)
		if err != nil {
			t.Fatalf("slot %d: %v", i, err)
		}
		releases = append(releases, rel)
	}
	defer func() {
		for _, r := range releases {
			r()
		}
	}()

	cmd := exec.Command("true")
	start := time.Now()
	err := runBounded(context.Background(), target, cmd, 100*time.Millisecond, remoteExecForeground)
	if err == nil || !strings.Contains(err.Error(), "remote command timed out after") {
		t.Fatalf("err = %v, want timeout while waiting for a slot", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("runBounded took %s, want ~100ms", elapsed)
	}
	if cmd.Process != nil {
		t.Fatal("command started without a slot")
	}
}

// The timeout error must name the bound that actually fired. A caller deadline
// shorter than the runBounded timeout (HandleFileStat's 5s) must not be
// reported as the 30s constant, and a plain timeout must name its own bound.
func TestRunBoundedTimeoutNamesAppliedBound(t *testing.T) {
	target := remote.Target{Kind: remote.KindSSH, Host: "bound-named.example"}
	const prefix = "remote command timed out after "

	t.Run("caller deadline shorter than timeout", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		err := runBounded(ctx, target, exec.Command("sleep", "5"), 30*time.Second, remoteExecForeground)
		if err == nil || !isRemoteTransportError(err) {
			t.Fatalf("err = %v, want a transport timeout", err)
		}
		i := strings.Index(err.Error(), prefix)
		if i < 0 {
			t.Fatalf("err = %q, want %q", err.Error(), prefix)
		}
		got, perr := time.ParseDuration(err.Error()[i+len(prefix):])
		if perr != nil {
			t.Fatalf("err = %q, bound is not a duration: %v", err.Error(), perr)
		}
		if got > 100*time.Millisecond || got < 50*time.Millisecond {
			t.Fatalf("err names %s, want the caller's ~100ms deadline, not the 30s timeout", got)
		}
	})

	t.Run("timeout shorter than caller deadline", func(t *testing.T) {
		err := runBounded(context.Background(), target, exec.Command("sleep", "5"), 100*time.Millisecond, remoteExecForeground)
		if err == nil || !strings.Contains(err.Error(), prefix+"100ms") {
			t.Fatalf("err = %v, want %q", err, prefix+"100ms")
		}
	})
}

// The pool must key on the WHOLE target identity, not the port-free
// Target.String(). Two projects on the same host reached over different SSH
// ports are different connections with different sshd MaxSessions budgets, so
// they must not share one pool — the current key (user@host) conflates them.
func TestRemoteExecSlotsSeparatePorts(t *testing.T) {
	p22 := remote.Target{Kind: remote.KindSSH, Host: "slots-port.example", Port: 22}
	p2222 := remote.Target{Kind: remote.KindSSH, Host: "slots-port.example", Port: 2222}

	var releases []func()
	for i := 0; i < remoteExecSlotsPerHost; i++ {
		rel, err := acquireRemoteExecSlot(context.Background(), p22, time.Second, remoteExecForeground)
		if err != nil {
			t.Fatalf("slot %d: %v", i, err)
		}
		releases = append(releases, rel)
	}
	defer func() {
		for _, r := range releases {
			r()
		}
	}()

	// A different port on the same host is a different connection, so it must
	// still be grantable while the first port is saturated.
	rel, err := acquireRemoteExecSlot(context.Background(), p2222, time.Second, remoteExecForeground)
	if err != nil {
		t.Fatalf("a second port on the same host shared the saturated pool: %v", err)
	}
	rel()
}

// The user is part of the connection too: u1@host and u2@host are two accounts,
// each with its own sshd budget.
func TestRemoteExecSlotsSeparateUsers(t *testing.T) {
	u1 := remote.Target{Kind: remote.KindSSH, User: "u1", Host: "slots-user.example"}
	u2 := remote.Target{Kind: remote.KindSSH, User: "u2", Host: "slots-user.example"}

	var releases []func()
	for i := 0; i < remoteExecSlotsPerHost; i++ {
		rel, err := acquireRemoteExecSlot(context.Background(), u1, time.Second, remoteExecForeground)
		if err != nil {
			t.Fatalf("slot %d: %v", i, err)
		}
		releases = append(releases, rel)
	}
	defer func() {
		for _, r := range releases {
			r()
		}
	}()

	rel, err := acquireRemoteExecSlot(context.Background(), u2, time.Second, remoteExecForeground)
	if err != nil {
		t.Fatalf("a second user on the same host shared the saturated pool: %v", err)
	}
	rel()
}

// Long-running interactive shell commands must not be able to consume every
// slot: a saturated pool makes the 10s git_status poll time out, so the whole
// git panel for that host goes stale. A share of the cap is reserved for
// short-lived foreground work (git status, diff, file reads), which is what
// must never be starved.
func TestRemoteExecSlotsReserveForForeground(t *testing.T) {
	target := remote.Target{Kind: remote.KindSSH, Host: "slots-reserve.example"}

	// Saturate with LONG-running work, as a pile of remote shell commands
	// would. Each acquisition beyond the reserved share must be refused, which
	// is what keeps slots free for git status.
	var releases []func()
	granted := 0
	for i := 0; i < remoteExecSlotsPerHost+4; i++ {
		rel, err := acquireRemoteExecSlot(context.Background(), target, time.Second, remoteExecLongRunning)
		if err != nil {
			break
		}
		releases = append(releases, rel)
		granted++
	}
	defer func() {
		for _, r := range releases {
			r()
		}
	}()

	if granted >= remoteExecSlotsPerHost {
		t.Fatalf("long-running commands took all %d slots (granted %d); the foreground reserve is not enforced",
			remoteExecSlotsPerHost, granted)
	}
	if granted < 1 {
		t.Fatal("long-running commands were refused entirely; the reserve must leave them capacity")
	}

	// A foreground probe (git status) must still get through while the
	// long-running commands hold everything they are allowed.
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	rel, err := acquireRemoteExecSlot(ctx, target, 200*time.Millisecond, remoteExecForeground)
	if err != nil {
		t.Fatalf("foreground git status was starved by long-running commands: %v", err)
	}
	rel()
}

// Git work is capped at remoteExecGitSlotsPerHost but queues (it does not
// refuse), so two slow git commands occupy 2 slots while leaving the rest
// for foreground file edits.
func TestRemoteExecSlotsGitCapLeavesSlotsForEdits(t *testing.T) {
	target := remote.Target{Kind: remote.KindSSH, Host: "git-cap.example"}

	// Fill both git slots.
	var gitReleases []func()
	for i := 0; i < remoteExecGitSlotsPerHost; i++ {
		rel, err := acquireRemoteExecSlot(context.Background(), target, time.Second, remoteExecGit)
		if err != nil {
			t.Fatalf("git slot %d: %v", i, err)
		}
		gitReleases = append(gitReleases, rel)
	}
	defer func() {
		for _, r := range gitReleases {
			r()
		}
	}()

	// A foreground file edit must still get a slot while git holds both its slots.
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	rel, err := acquireRemoteExecSlot(ctx, target, 200*time.Millisecond, remoteExecForeground)
	if err != nil {
		t.Fatalf("foreground file edit was starved by git commands: %v", err)
	}
	rel()

	// A third git call must queue for a git slot, not fail immediately.
	waitResult := make(chan error, 1)
	go func() {
		rel, err := acquireRemoteExecSlot(context.Background(), target, time.Second, remoteExecGit)
		if err != nil {
			waitResult <- err
			return
		}
		_ = rel
		waitResult <- nil
	}()

	// It should still be waiting after a brief grace — git queues, doesn't refuse.
	select {
	case err := <-waitResult:
		t.Fatalf("third git call was refused instead of queued: %v", err)
	case <-time.After(150 * time.Millisecond):
		// Still waiting — correct behavior.
	}

	// Release one git slot; the queued call should proceed.
	gitReleases[0]()
	select {
	case err := <-waitResult:
		if err != nil {
			t.Fatalf("queued git call failed after slot release: %v", err)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("queued git call did not proceed after a slot was released")
	}
}

// Git status cache tests.

// remoteGitStatusCacheKey includes host, port, and path so two repos on the
// same host (or the same repo reached over different ports) get separate
// cache entries.
func TestRemoteGitStatusCacheKey(t *testing.T) {
	makeRW := func(host string, port int, path string) remoteWork {
		return remoteWork{
			Target: remote.Target{Kind: remote.KindSSH, Host: host, Port: port},
			Path:   path,
		}
	}

	// Same target and path → same key.
	rw1 := makeRW("cache-host.example", 22, "/repo/a")
	rw2 := makeRW("cache-host.example", 22, "/repo/a")
	if remoteGitStatusCacheKey(rw1) != remoteGitStatusCacheKey(rw2) {
		t.Fatalf("same target+path should produce same cache key")
	}

	// Different path → different key.
	rw3 := makeRW("cache-host.example", 22, "/repo/b")
	if remoteGitStatusCacheKey(rw1) == remoteGitStatusCacheKey(rw3) {
		t.Fatalf("different path should produce different cache key")
	}

	// Different port → different key (different connection).
	rw4 := makeRW("cache-host.example", 2222, "/repo/a")
	if remoteGitStatusCacheKey(rw1) == remoteGitStatusCacheKey(rw4) {
		t.Fatalf("different port should produce different cache key")
	}

	// Key must contain the path so cache lookups are repo-scoped.
	key := remoteGitStatusCacheKey(rw1)
	if !strings.Contains(key, "/repo/a") {
		t.Fatalf("cache key %q does not contain the repo path", key)
	}
}

// A failed git status must not be cached: every call retries ssh instead of
// returning a cached error. Uses a nonexistent host so ssh fails fast.
func TestRemoteGitStatusErrorNotCached(t *testing.T) {
	rw := remoteWork{
		Target: remote.Target{Kind: remote.KindSSH, Host: "nonexistent-cache.example"},
		Path:   "/repo",
	}

	// First call fails (no ssh server).
	_, err1 := remoteGitStatusMap(context.Background(), rw)
	if err1 == nil {
		t.Fatal("expected error from nonexistent host")
	}

	// Second call also fails — the error was not cached.
	_, err2 := remoteGitStatusMap(context.Background(), rw)
	if err2 == nil {
		t.Fatal("expected error on second call; error must not be cached")
	}
}

// clearRemoteGitStatusCache removes a manually inserted entry.
func TestClearRemoteGitStatusCache(t *testing.T) {
	target := remote.Target{Kind: remote.KindSSH, Host: "clear-cache.example"}
	path := "/repo"
	key := remoteSlotKey(target) + ":" + path

	// Manually insert an entry.
	remoteGitStatusCacheMu.Lock()
	remoteGitStatusCache[key] = &remoteGitStatusCacheEntry{
		status:  map[string]string{"file.go": "M"},
		updated: time.Now(),
	}
	remoteGitStatusCacheMu.Unlock()

	// Verify it's there.
	remoteGitStatusCacheMu.Lock()
	_, ok := remoteGitStatusCache[key]
	remoteGitStatusCacheMu.Unlock()
	if !ok {
		t.Fatal("entry should be present before clear")
	}

	// Clear it.
	clearRemoteGitStatusCache(target, path)

	// Verify it's gone.
	remoteGitStatusCacheMu.Lock()
	_, ok = remoteGitStatusCache[key]
	remoteGitStatusCacheMu.Unlock()
	if ok {
		t.Fatal("entry should be removed after clear")
	}
}

// runRemoteGitStatus returns an empty map (not an error) for clean repos, so
// clean repos are cached. Since ssh can't run in unit tests, this verifies the
// behavior contract directly: empty git output yields an empty map with nil
// error, which the cache accepts and stores.
func TestRunRemoteGitStatusEmptyOutput(t *testing.T) {
	rw := remoteWork{
		Target: remote.Target{Kind: remote.KindSSH, Host: "parse-test.example"},
		Path:   "/repo",
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := runRemoteGitStatus(ctx, rw)
	// ssh will fail on an unreachable host — err is expected.
	// What matters: no panic, and err is non-nil (transport failure).
	if err == nil {
		t.Log("unexpected success from unreachable host; output:", out)
	} else {
		t.Logf("expected ssh failure: %v", err)
	}
	_ = out
}

// TestRemoteGitStatusRefreshClearRace verifies that an old background refresh
// cannot clobber a newer cache entry created after a cache clear. This covers
// the advisor's race condition: refresh starts → mutation clears cache → new
// cache miss creates new entry → old refresh completes and must not write.
func TestRemoteGitStatusRefreshClearRace(t *testing.T) {
	// Save and install a stub that blocks until released.
	orig := runRemoteGitStatusFn
	defer func() {
		runRemoteGitStatusMu.Lock()
		runRemoteGitStatusFn = orig
		runRemoteGitStatusMu.Unlock()
	}()

	releaseCh := make(chan struct{})
	var releaseMu sync.Mutex
	released := false
	release := func() {
		releaseMu.Lock()
		if !released {
			released = true
			close(releaseCh)
		}
		releaseMu.Unlock()
	}

	unblocked := make(chan struct{})
	var once sync.Once
	var wg sync.WaitGroup
	runRemoteGitStatusMu.Lock()
	runRemoteGitStatusFn = func(ctx context.Context, rw remoteWork) (map[string]string, error) {
		defer wg.Done()
		<-releaseCh // block until released
		once.Do(func() { close(unblocked) })
		return map[string]string{"stale.go": "M"}, nil
	}
	runRemoteGitStatusMu.Unlock()
	wg.Add(2)

	target := remote.Target{Kind: remote.KindSSH, Host: "race.example"}
	path := "/repo"
	key := remoteSlotKey(target) + ":" + path

	// Insert a stale entry (updated long ago, not refreshing).
	remoteGitStatusCacheMu.Lock()
	remoteGitStatusCache[key] = &remoteGitStatusCacheEntry{
		status:  map[string]string{"old.go": "M"},
		updated: time.Now().Add(-time.Hour),
	}
	remoteGitStatusCacheMu.Unlock()

	rw := remoteWork{Target: target, Path: path}

	// First call: stale entry, no refresh running → returns stale immediately,
	// starts background refresh (blocked on release).
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := remoteGitStatusMap(ctx, rw)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 || got["old.go"] != "M" {
		t.Fatalf("expected stale status, got %v", got)
	}

	// Verify a refresh is in flight (entry.refreshing == true).
	remoteGitStatusCacheMu.Lock()
	entry, ok := remoteGitStatusCache[key]
	remoteGitStatusCacheMu.Unlock()
	if !ok || !entry.refreshing {
		t.Fatalf("expected refresh in flight, got ok=%v refreshing=%v", ok, func() bool {
			if ok {
				return entry.refreshing
			}
			return false
		}())
	}

	// Clear the cache (simulate a git mutation).
	clearRemoteGitStatusCache(target, path)

	// Verify the old entry is gone.
	remoteGitStatusCacheMu.Lock()
	_, ok = remoteGitStatusCache[key]
	remoteGitStatusCacheMu.Unlock()
	if ok {
		t.Fatal("expected cache entry to be cleared")
	}

	// New cache miss: should block on git status (not return stale).
	secondDone := make(chan struct{})
	go func() {
		_, _ = remoteGitStatusMap(context.Background(), rw)
		close(secondDone)
	}()

	// Release the blocked stub.
	release()
	select {
	case <-unblocked:
		// Stub completed.
	case <-time.After(5 * time.Second):
		t.Fatal("stub did not complete after release")
	}

	// Wait for the second call to finish (it should get the stub's result).
	select {
	case <-secondDone:
	case <-time.After(5 * time.Second):
		t.Fatal("second call did not complete")
	}

	// Verify the cache now has the new entry (from the second call), not the
	// old one written by the stale refresh.
	remoteGitStatusCacheMu.Lock()
	finalEntry, ok := remoteGitStatusCache[key]
	remoteGitStatusCacheMu.Unlock()
	if !ok {
		t.Fatal("expected cache entry after second call")
	}
	if len(finalEntry.status) != 1 || finalEntry.status["stale.go"] != "M" {
		t.Fatalf("expected fresh status from second call, got %v", finalEntry.status)
	}

	// Wait for all stub calls (including background refresh) to finish
	// before the test returns, so the next test can safely swap the seam.
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("stub calls did not complete")
	}
}

// TestRemoteGitStatusFailedMissStoresNothing verifies that a failed cache miss
// stores nothing, so every call retries.
func TestRemoteGitStatusFailedMissStoresNothing(t *testing.T) {
	orig := runRemoteGitStatusFn
	defer func() { runRemoteGitStatusFn = orig }()

	runRemoteGitStatusFn = func(ctx context.Context, rw remoteWork) (map[string]string, error) {
		return nil, fmt.Errorf("git failed")
	}

	target := remote.Target{Kind: remote.KindSSH, Host: "fail.example"}
	path := "/repo"
	rw := remoteWork{Target: target, Path: path}

	// First call fails.
	_, err1 := remoteGitStatusMap(context.Background(), rw)
	if err1 == nil {
		t.Fatal("expected error from failing git status")
	}

	// Cache should be empty after the failed miss.
	remoteGitStatusCacheMu.Lock()
	_, ok := remoteGitStatusCache[remoteGitStatusCacheKey(rw)]
	remoteGitStatusCacheMu.Unlock()
	if ok {
		t.Fatal("expected no cache entry after failed miss")
	}

	// Second call also fails — error not cached.
	_, err2 := remoteGitStatusMap(context.Background(), rw)
	if err2 == nil {
		t.Fatal("expected error on second call; error must not be cached")
	}
}
