package discovery

import (
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/tool"
)

func TestStartModelInstanceUnknownManifestErrors(t *testing.T) {
	spawn := func(string) (ChatLiveness, error) { return nil, nil }
	err := StartModelInstance(spawn, "local/does-not-exist", 19999, 1, 50000, t.TempDir(), "")
	if err == nil {
		t.Fatal("expected error for a model id with no chat manifest")
	}
}

func TestGetModelInstanceUnknownReturnsFalse(t *testing.T) {
	if _, ok := GetModelInstance("local/never-started"); ok {
		t.Fatal("expected ok=false for a model that was never started")
	}
}

func TestStopModelInstanceNotRunningIsNoop(t *testing.T) {
	if err := StopModelInstance("local/never-started"); err != nil {
		t.Fatalf("stopping a never-started instance should be a no-op, got: %v", err)
	}
}

// TestStopModelInstanceKillsThroughSpawningRegistry guards the cross-surface
// stop: a server spawned through one registry (a chat session's agent) must be
// stopped by StopModelInstance(modelID) from any caller, including one that
// holds a different registry (the Models view). The old API killed through the
// caller's registry, which never held the process and returned an error.
func TestStopModelInstanceKillsThroughSpawningRegistry(t *testing.T) {
	const id = "local/test-stop-through-spawner"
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
	if !OwnsModelInstance(id) {
		t.Fatal("instance should be owned after SetModelInstanceProcessID")
	}
	if err := StopModelInstance(id); err != nil {
		t.Fatalf("StopModelInstance through the spawning registry: %v", err)
	}
	if OwnsModelInstance(id) {
		t.Fatal("instance still owned after StopModelInstance")
	}
	deadline := time.Now().Add(5 * time.Second)
	for p.SnapshotStatus() == tool.ProcRunning && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if p.SnapshotStatus() == tool.ProcRunning {
		t.Fatal("process is still running after StopModelInstance")
	}
}

// TestStopModelInstanceWithoutRegistryErrorsAndKeepsRecord guards the stop that
// cannot reach its process: a record with a process id but no owning registry
// must not report success, because the server would keep running and holding
// its port. The record stays so the instance is still visible as owned.
func TestStopModelInstanceWithoutRegistryErrorsAndKeepsRecord(t *testing.T) {
	const id = "local/test-stop-no-registry"
	t.Cleanup(func() {
		instMu.Lock()
		delete(instances, id)
		instMu.Unlock()
	})

	SetModelInstanceStateForTest(id, InstanceReady)
	SetModelInstanceProcessID(id, "proc-without-registry", nil)
	if err := StopModelInstance(id); err == nil {
		t.Fatal("StopModelInstance with no owning registry must return an error, not report success")
	}
	if !OwnsModelInstance(id) {
		t.Fatal("record must be kept when the process could not be killed")
	}
}

// TestWaitForChatHealthFailsFastWhenProcessAlreadyExited guards against the
// 16-minute stall seen in the wild: a spawned server process that died on
// launch (bad interpreter PATH, missing dependency, ...) must fail within
// roughly one poll interval, not exhaust the full 900-attempt/15-minute
// first-start budget polling a port nothing will ever answer on.
func TestWaitForChatHealthFailsFastWhenProcessAlreadyExited(t *testing.T) {
	man := ServerManifest{HealthPath: "/v1/models"}
	dead := func() (bool, string) {
		return false, "exit code 1: ModuleNotFoundError: No module named 'mlx_lm'"
	}
	start := time.Now()
	err := waitForChatHealth("local/test-dead-proc", "http://127.0.0.1:1", man, dead)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected an error when the spawned process already exited")
	}
	if !strings.Contains(err.Error(), "ModuleNotFoundError") {
		t.Fatalf("error should carry the process's diagnostic, got: %v", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("expected the liveness check to fail fast, took %s", elapsed)
	}
}

// An architecture the bundled llama.cpp build does not know (e.g. a GGUF
// converted with a vendor fork) gets a hint naming the cause, not just the
// server's raw exit tail.
func TestWaitForChatHealthUnknownArchitectureHint(t *testing.T) {
	man := ServerManifest{HealthPath: "/v1/models"}
	dead := func() (bool, string) {
		return false, "exit code 1: llama_model_load: error loading model: unknown model architecture: 'raon1nano'"
	}
	err := waitForChatHealth("local/test-unknown-arch", "http://127.0.0.1:1", man, dead)
	if err == nil {
		t.Fatal("expected an error when the spawned process already exited")
	}
	if !strings.Contains(err.Error(), "unknown model architecture: 'raon1nano'") {
		t.Fatalf("error should keep the server diagnostic, got: %v", err)
	}
	if !strings.Contains(err.Error(), "does not support this model's architecture") {
		t.Fatalf("error should explain the cause, got: %v", err)
	}
}

// A start the user stopped must not count toward the failure breaker. The
// process died because StopModelInstance killed it (and removed the record);
// counting that as a failure would make the next start fail fast for ten
// minutes.
func TestWaitForChatHealthUserStopDoesNotTripBreaker(t *testing.T) {
	const id = "local/test-user-stop-breaker"
	chatBreakerReset(id)
	t.Cleanup(func() { chatBreakerReset(id) })
	man := ServerManifest{HealthPath: "/v1/models"}
	dead := func() (bool, string) { return false, "exit code -15" }
	if err := waitForChatHealth(id, "http://127.0.0.1:1", man, dead); err == nil {
		t.Fatal("expected an error for a stopped start")
	}
	if blocked, failures, _ := chatBreakerBlocked(id); blocked || failures != 0 {
		t.Fatalf("a user stop counted as a failed start: blocked=%v failures=%d", blocked, failures)
	}
}

func TestChatBreakerBlocksAfterThreshold(t *testing.T) {
	modelID := "local/test-breaker-threshold"
	t.Cleanup(func() { chatBreakerReset(modelID) })

	if blocked, _, _ := chatBreakerBlocked(modelID); blocked {
		t.Fatal("fresh model should not be blocked")
	}
	chatBreakerRecordFailure(modelID)
	if blocked, _, _ := chatBreakerBlocked(modelID); blocked {
		t.Fatal("single failure should not trip the breaker (threshold=2)")
	}
	if !chatBreakerRecentFailure(modelID) {
		t.Fatal("a single recent failure should still shorten the retry poll budget")
	}
	chatBreakerRecordFailure(modelID)
	blocked, failures, _ := chatBreakerBlocked(modelID)
	if !blocked {
		t.Fatal("two consecutive failures should trip the breaker")
	}
	if failures != 2 {
		t.Fatalf("failures = %d, want 2", failures)
	}
}

func TestChatBreakerResetClearsFailures(t *testing.T) {
	modelID := "local/test-breaker-reset"
	t.Cleanup(func() { chatBreakerReset(modelID) })

	chatBreakerRecordFailure(modelID)
	chatBreakerRecordFailure(modelID)
	if blocked, _, _ := chatBreakerBlocked(modelID); !blocked {
		t.Fatal("expected breaker to be tripped before reset")
	}
	chatBreakerReset(modelID)
	if blocked, _, _ := chatBreakerBlocked(modelID); blocked {
		t.Fatal("expected breaker to clear after a successful health check")
	}
	if chatBreakerRecentFailure(modelID) {
		t.Fatal("expected no recent failure after reset")
	}
}

func TestChatBreakerCooldownExpires(t *testing.T) {
	modelID := "local/test-breaker-cooldown"
	t.Cleanup(func() { chatBreakerReset(modelID) })

	chatFailuresMu.Lock()
	chatFailures[modelID] = &chatFailureState{
		consecutiveFailures: chatBreakerThreshold,
		lastFailureAt:       time.Now().Add(-chatBreakerCooldown - time.Second),
	}
	chatFailuresMu.Unlock()

	if blocked, _, _ := chatBreakerBlocked(modelID); blocked {
		t.Fatal("expected breaker to no longer block once the cooldown window has passed")
	}
}

func TestFilterMLXArgsDropsUnsupportedFlag(t *testing.T) {
	argv := []string{"python3", "-m", "mlx_lm.server",
		"--model", "{repo}",
		"--host", "127.0.0.1",
		"--port", "{port}",
		"--decode-concurrency", "{parallel}"}
	// mlx_lm 0.30.5 (the PrismML fork pairing) lacks --decode-concurrency.
	supported := map[string]bool{"--model": true, "--host": true, "--port": true}
	out := filterMLXArgs(argv, "prism-ml/Bonsai-8B-mlx-1bit", 11459, 2, supported)
	for _, a := range out {
		if a == "--decode-concurrency" {
			t.Fatalf("unsupported flag --decode-concurrency was not dropped: %v", out)
		}
	}
	// The placeholder should have been expanded and the flag's value dropped
	// alongside it: python3 -m mlx_lm.server --model <repo> --host 127.0.0.1
	// --port <port> = 9 args.
	if got := len(out); got != 9 {
		t.Fatalf("filtered argv has %d args, want 9: %v", got, out)
	}
}

func TestFilterMLXArgsKeepsSupportedFlag(t *testing.T) {
	argv := []string{"python3", "-m", "mlx_lm.server",
		"--model", "{repo}",
		"--decode-concurrency", "{parallel}"}
	supported := map[string]bool{"--model": true, "--decode-concurrency": true}
	out := filterMLXArgs(argv, "prism-ml/Bonsai-8B-mlx-1bit", 11459, 2, supported)
	joined := strings.Join(out, " ")
	if !strings.Contains(joined, "--decode-concurrency") {
		t.Fatalf("supported flag was dropped: %v", out)
	}
	if !strings.Contains(joined, "2") {
		t.Fatalf("{parallel} not expanded to 2: %v", out)
	}
}

// TestFilterMLXArgsNilSupportedKeepsEverything guards the fail-open fix: a
// nil `supported` map (the flag probe failed — python3 missing, mlx_lm not
// installed, --help timed out) must keep every flag, including required ones
// like --model/--host/--port, rather than treating "probe failed" the same as
// "probed successfully and found zero supported flags" (which would silently
// produce a broken spawn command with no required arguments at all).
func TestFilterMLXArgsNilSupportedKeepsEverything(t *testing.T) {
	argv := []string{"python3", "-m", "mlx_lm.server",
		"--model", "{repo}",
		"--host", "127.0.0.1",
		"--port", "{port}",
		"--decode-concurrency", "{parallel}"}
	out := filterMLXArgs(argv, "prism-ml/Bonsai-8B-mlx-1bit", 11459, 2, nil)
	if len(out) != len(argv) {
		t.Fatalf("nil supported map dropped flags: got %v, want all %d args kept: %v", out, len(argv), argv)
	}
	joined := strings.Join(out, " ")
	for _, want := range []string{"--model", "--host", "--port", "--decode-concurrency"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("nil supported map should keep every flag; missing %s in %v", want, out)
		}
	}
}
