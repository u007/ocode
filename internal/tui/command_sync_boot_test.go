package tui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	syncpkg "github.com/u007/ocode/internal/sync"
)

// stubSyncWatcher replaces syncStartWatcher with a counter, so no test hooks
// the real config/auth save callbacks or starts a real watcher.
type stubWatcherCounts struct {
	starts int32
	stops  int32
}

func stubSyncWatcher(t *testing.T) *stubWatcherCounts {
	t.Helper()
	counts := &stubWatcherCounts{}
	prev := syncStartWatcher
	syncStartWatcher = func(*syncpkg.Client) func() {
		atomic.AddInt32(&counts.starts, 1)
		return func() { atomic.AddInt32(&counts.stops, 1) }
	}
	t.Cleanup(func() { syncStartWatcher = prev })
	return counts
}

// loggedInSyncHome points HOME at a private tree and stores a token and the
// auto-sync intent, so the boot resume gets past its early returns.
func loggedInSyncHome(t *testing.T) {
	t.Helper()
	setHomeTree(t, t.TempDir())
	if err := syncpkg.SaveToken("test-token"); err != nil {
		t.Fatal(err)
	}
	if err := syncpkg.SaveSyncEnabled(true); err != nil {
		t.Fatal(err)
	}
}

// failingSyncServer answers every sync request with 500, so each pull fails.
// It is the only sync endpoint the tests reach; nothing touches the network.
func failingSyncServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// Bug 2: a failed pull at boot used to return early and never start the
// watcher. The resume must start it anyway and report the errors.
func TestSyncBootStartsWatcherDespiteNetworkErrors(t *testing.T) {
	loggedInSyncHome(t)
	counts := stubSyncWatcher(t)
	srv := failingSyncServer(t)

	msg := runSyncBoot(srv.URL, 0)
	done, ok := msg.(syncBootDoneMsg)
	if !ok {
		t.Fatalf("expected syncBootDoneMsg, got %T (%v)", msg, msg)
	}
	if got := atomic.LoadInt32(&counts.starts); got != 1 {
		t.Fatalf("expected the watcher to start once despite errors, started %d times", got)
	}
	if done.stop == nil {
		t.Fatal("expected a stop func from the started watcher")
	}
	joined := strings.Join(done.errs, "; ")
	if !strings.Contains(joined, "pull config") || !strings.Contains(joined, "pull auth") {
		t.Fatalf("expected pull failures to be reported, got %q", joined)
	}
	if !strings.Contains(joined, "pull auth profiles") {
		t.Fatalf("expected the auth profiles pull failure to be reported, got %q", joined)
	}
}

// The status line must say both that sync is active and what failed.
func TestSyncBootStatusShowsErrorsAndActiveWatcher(t *testing.T) {
	loggedInSyncHome(t)
	counts := stubSyncWatcher(t)
	srv := failingSyncServer(t)
	done := runSyncBoot(srv.URL, 0).(syncBootDoneMsg)

	m := newTestModel()
	updated, _ := m.Update(done)
	got := updated.(model)
	if got.syncStop == nil {
		t.Fatal("expected the boot watcher to be owned by the model")
	}
	last := got.messages[len(got.messages)-1].text
	if !strings.Contains(last, "automatic sync active") || !strings.Contains(last, "pull config") {
		t.Fatalf("expected status with errors and active sync, got %q", last)
	}
	if atomic.LoadInt32(&counts.stops) != 0 {
		t.Fatal("the installed watcher must not be stopped")
	}
}

// Bug 1: the watcher started by a boot resume used to be assigned to a copy of
// the model that Update never kept. A boot result must reach the live model.
func TestSyncBootWatcherInstalledOnLiveModel(t *testing.T) {
	m := newTestModel()
	stopped := int32(0)
	updated, _ := m.Update(syncBootDoneMsg{gen: m.syncGen, stop: func() { atomic.AddInt32(&stopped, 1) }})
	got := updated.(model)
	if got.syncStop == nil {
		t.Fatal("expected the live model to own the watcher")
	}
	if atomic.LoadInt32(&stopped) != 0 {
		t.Fatalf("the installed watcher must keep running, stops=%d", atomic.LoadInt32(&stopped))
	}
}

// A watcher installed while the boot pull was running (a /login that finished
// first) must not be replaced: the boot's watcher is stopped instead.
func TestSyncBootStopsWatcherWhenOneIsAlreadyInstalled(t *testing.T) {
	m := newTestModel()
	existingStops := int32(0)
	m.syncStop = func() { atomic.AddInt32(&existingStops, 1) }
	bootStops := int32(0)

	updated, _ := m.Update(syncBootDoneMsg{gen: m.syncGen, stop: func() { atomic.AddInt32(&bootStops, 1) }})
	got := updated.(model)
	if atomic.LoadInt32(&bootStops) != 1 {
		t.Fatalf("expected the boot watcher to be stopped, stops=%d", atomic.LoadInt32(&bootStops))
	}
	if atomic.LoadInt32(&existingStops) != 0 {
		t.Fatal("the existing watcher must be left running")
	}
	if got.syncStop == nil {
		t.Fatal("the existing watcher must stay installed")
	}
}

// A logout during the boot pull bumps the generation. The watcher the boot
// starts afterwards must be stopped, not installed over a logged-out session.
func TestSyncBootWatcherStoppedAfterLogout(t *testing.T) {
	loggedInSyncHome(t)
	counts := stubSyncWatcher(t)
	srv := failingSyncServer(t)

	m := newTestModel()
	// The boot captures the generation when it starts, before the logout.
	done := runSyncBoot(srv.URL, m.syncGen).(syncBootDoneMsg)
	if atomic.LoadInt32(&counts.starts) != 1 {
		t.Fatalf("expected the boot to start a watcher, starts=%d", atomic.LoadInt32(&counts.starts))
	}

	// The user logs out while the boot result is still on its way.
	m.handleCommand("/logout")
	if m.syncGen == done.gen {
		t.Fatal("logout must bump the sync generation")
	}

	updated, _ := m.Update(done)
	got := updated.(model)
	if got.syncStop != nil {
		t.Fatal("a stale boot watcher must not be installed after logout")
	}
	if atomic.LoadInt32(&counts.stops) != 1 {
		t.Fatalf("expected the stale boot watcher to be stopped once, stops=%d", atomic.LoadInt32(&counts.stops))
	}
}

// Logout must stop the watcher the live model owns. Before the fix the stop
// ran inside the returned closure on a stale copy, so the watcher kept running
// and a later login could close the same stop func a second time.
func TestLogoutThroughCommandStopsLiveWatcherOnce(t *testing.T) {
	setHomeTree(t, t.TempDir())
	m := newTestModel()
	stops := int32(0)
	updated, _ := m.Update(syncBootDoneMsg{gen: m.syncGen, stop: func() { atomic.AddInt32(&stops, 1) }})
	m = updated.(model)
	if m.syncStop == nil {
		t.Fatal("setup: expected the boot watcher installed before logout")
	}

	m.handleCommand("/logout")
	if got := atomic.LoadInt32(&stops); got != 1 {
		t.Fatalf("expected logout to stop the live watcher once, stops=%d", got)
	}
	if m.syncStop != nil {
		t.Fatal("expected the live model to forget the stopped watcher")
	}
	if m.syncGen == 0 {
		t.Fatal("logout must bump the sync generation")
	}
}

// Shutdown is the existing cleanup point: the watcher's save hooks must be
// removed when the TUI exits.
func TestCleanupCurrentSessionStopsSyncWatcher(t *testing.T) {
	setHomeTree(t, t.TempDir())
	m := newTestModel()
	stops := int32(0)
	m.syncStop = func() { atomic.AddInt32(&stops, 1) }

	m.cleanupCurrentSession()
	if got := atomic.LoadInt32(&stops); got != 1 {
		t.Fatalf("expected shutdown to stop the watcher once, stops=%d", got)
	}
	if m.syncStop != nil {
		t.Fatal("expected syncStop cleared on shutdown")
	}
}

// Early returns stay: logged out means no watcher and no network.
func TestSyncBootLoggedOutStartsNothing(t *testing.T) {
	setHomeTree(t, t.TempDir())
	counts := stubSyncWatcher(t)
	if msg := runSyncBoot("http://127.0.0.1:1", 0); msg != nil {
		t.Fatalf("expected no message when logged out, got %T", msg)
	}
	if atomic.LoadInt32(&counts.starts) != 0 {
		t.Fatal("no watcher may start when logged out")
	}
}
