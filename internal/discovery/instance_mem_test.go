package discovery

import (
	"os"
	"testing"
	"time"

	"github.com/u007/ocode/internal/tool"
)

func TestRSSBytesForCurrentProcessIsNonZero(t *testing.T) {
	rss, err := RSSBytes(os.Getpid())
	if err != nil {
		t.Fatalf("RSSBytes(self): %v", err)
	}
	if rss == 0 {
		t.Fatal("expected a non-zero RSS for the running test process")
	}
}

func TestRSSBytesUnknownPIDErrors(t *testing.T) {
	// PID 0 is never a real process id on any supported platform.
	if _, err := RSSBytes(0); err == nil {
		t.Fatal("expected an error for pid 0")
	}
}

// A spawned server's recorded PID is its parent-monitor wrapper shell; the
// model itself (llama-server/mlx) is a child. treeRSSBytes must therefore
// exceed the wrapper's own RSS whenever a real child is present — here a
// `sleep` standing in for the server, spawned through the same registry
// path production uses.
func TestTreeRSSBytesExceedsWrapperAlone(t *testing.T) {
	spawner := tool.NewProcessRegistry()
	p := spawner.StartBackground(tool.WrapWithParentMonitor("sleep 30"))
	if p == nil {
		t.Fatal("StartBackground returned nil")
	}
	t.Cleanup(func() { _, _ = spawner.Kill(p.ID) })
	if p.PID == 0 {
		t.Fatal("spawned process has no pid")
	}
	// Let the wrapper fork its child.
	time.Sleep(200 * time.Millisecond)

	alone, err := RSSBytes(p.PID)
	if err != nil {
		t.Fatalf("RSSBytes(wrapper): %v", err)
	}
	tree, err := treeRSSBytes(p.PID)
	if err != nil {
		t.Fatalf("treeRSSBytes(wrapper): %v", err)
	}
	if tree <= alone {
		t.Fatalf("tree RSS (%d) should exceed wrapper-only RSS (%d) with a live child", tree, alone)
	}
}

// ModelInstanceRSS must refuse (not report a number) once the owned process
// is no longer running — its pid may be recycled — and for models this
// process never spawned.
func TestModelInstanceRSSErrorsAfterStopAndForUnknown(t *testing.T) {
	if _, err := ModelInstanceRSS("local/never-spawned-test"); err == nil {
		t.Fatal("expected an error for an unknown model")
	}

	const id = "local/test-rss-after-stop"
	t.Cleanup(func() {
		instMu.Lock()
		delete(instances, id)
		instMu.Unlock()
	})
	spawner := tool.NewProcessRegistry()
	p := spawner.StartBackground("sleep 30")
	if p == nil {
		t.Fatal("StartBackground returned nil")
	}
	t.Cleanup(func() { _, _ = spawner.Kill(p.ID) })

	SetModelInstanceStateForTest(id, InstanceReady)
	SetModelInstanceProcessID(id, p.ID, spawner)
	SetModelInstancePID(id, p.PID)

	if _, err := ModelInstanceRSS(id); err != nil {
		t.Fatalf("ModelInstanceRSS while running: %v", err)
	}
	if err := StopModelInstance(id); err != nil {
		t.Fatalf("StopModelInstance: %v", err)
	}
	// StopModelInstance deleted the record; an exited-but-recorded process
	// must error too, not read whatever now holds the recycled pid.
	SetModelInstanceStateForTest(id, InstanceReady)
	SetModelInstanceProcessID(id, p.ID, spawner)
	SetModelInstancePID(id, p.PID)
	deadline := time.Now().Add(5 * time.Second)
	for p.SnapshotStatus() == tool.ProcRunning && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := ModelInstanceRSS(id); err == nil {
		t.Fatal("expected an error once the owned process exited")
	}
}
