package remote

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/paths"
)

// fpSetup isolates HOME, XDG and the global config dir for one test and returns
// the home directory.
func fpSetup(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	setHomeTree(t, home)
	cfgDir := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	orig := globalConfigDirFn
	globalConfigDirFn = func() (string, error) { return cfgDir, nil }
	t.Cleanup(func() { globalConfigDirFn = orig })
	return home
}

func fingerprintOf(t *testing.T) string {
	t.Helper()
	fp, err := syncFingerprint()
	if err != nil {
		t.Fatalf("syncFingerprint: %v", err)
	}
	return fp
}

func TestSyncFingerprintStableWhenUnchanged(t *testing.T) {
	home := fpSetup(t)
	writeHomeFile(t, home, ".claude/CLAUDE.md", "rules", 0o644)
	writeHomeFile(t, home, ".claude/skills/foo/SKILL.md", "skill body", 0o644)

	first := fingerprintOf(t)
	second := fingerprintOf(t)
	if first != second {
		t.Fatalf("fingerprint moved with nothing changed: %s vs %s", first, second)
	}
}

// The case the gate most needs: a same-size edit whose mtime is restored. The
// ctime still moves, so the fingerprint must too.
func TestSyncFingerprintSeesSameSizeEditWithRestoredMtime(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ctime is not available on Windows; see sync_fingerprint_stat_other.go")
	}
	home := fpSetup(t)
	path := filepath.Join(home, ".claude", "skills", "foo", "SKILL.md")
	writeHomeFile(t, home, ".claude/skills/foo/SKILL.md", "aaaa", 0o644)
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	fp1 := fingerprintOf(t)

	// Coarse kernel clocks can give the edit the same ctime tick as the create.
	time.Sleep(50 * time.Millisecond)
	// Edit IN PLACE (same inode, same size), then put the mtime back.
	if err := os.WriteFile(path, []byte("bbbb"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, before.ModTime(), before.ModTime()); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("test setup failed to hold size and mtime: size %d->%d mtime %v->%v",
			before.Size(), after.Size(), before.ModTime(), after.ModTime())
	}

	if fp2 := fingerprintOf(t); fp2 == fp1 {
		t.Fatal("same-size edit with restored mtime left the fingerprint unchanged")
	}
}

func TestSyncFingerprintChangesWhenSkillIsAddedOrRemoved(t *testing.T) {
	home := fpSetup(t)
	writeHomeFile(t, home, ".claude/skills/foo/SKILL.md", "foo", 0o644)
	fp1 := fingerprintOf(t)

	writeHomeFile(t, home, ".claude/skills/bar/SKILL.md", "bar is a longer body", 0o644)
	fp2 := fingerprintOf(t)
	if fp2 == fp1 {
		t.Fatal("adding a skill left the fingerprint unchanged")
	}

	if err := os.RemoveAll(filepath.Join(home, ".claude", "skills", "bar")); err != nil {
		t.Fatal(err)
	}
	if fp3 := fingerprintOf(t); fp3 == fp2 {
		t.Fatal("removing a skill left the fingerprint unchanged")
	}
}

func TestSyncFingerprintFollowsSymlinkedTreeTarget(t *testing.T) {
	home := fpSetup(t)
	store := filepath.Join(home, "store", "skills")
	writeHomeFile(t, home, "store/skills/foo/SKILL.md", "v1", 0o644)
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(store, filepath.Join(home, ".claude", "skills")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	files, err := collectHomeSyncFiles(home)
	if err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, f := range files {
		seen = seen || f.Name == ".claude/skills/foo/SKILL.md"
	}
	if !seen {
		t.Fatal("setup: the symlinked skill was not collected")
	}
	fp1 := fingerprintOf(t)

	writeHomeFile(t, home, "store/skills/foo/SKILL.md", "version two", 0o644)
	if fp2 := fingerprintOf(t); fp2 == fp1 {
		t.Fatal("editing the symlinked skill's target left the fingerprint unchanged")
	}
}

// A dangling FILE link whose target appears later changes no visited directory's
// mtime (the link already exists in its directory), so only the unresolved
// candidate kept by the walk can show the appearance.
func TestSyncFingerprintSeesDanglingFileLinkTargetAppear(t *testing.T) {
	home := fpSetup(t)
	skill := filepath.Join(home, ".claude", "skills", "foo")
	if err := os.MkdirAll(skill, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "dotfiles", "SKILL.md"), filepath.Join(skill, "SKILL.md")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	fp1 := fingerprintOf(t)

	writeHomeFile(t, home, "dotfiles/SKILL.md", "now real", 0o644)
	if fp2 := fingerprintOf(t); fp2 == fp1 {
		t.Fatal("creating a dangling file link's target left the fingerprint unchanged")
	}
}

func TestSyncFingerprintSeesAbsentSourceAppear(t *testing.T) {
	fpSetup(t)
	fp1 := fingerprintOf(t)

	dataDir, err := paths.GlobalDataDir()
	if err != nil {
		t.Fatal(err)
	}
	writeHomeFile(t, dataDir, "auth.json", `{"k":"v"}`, 0o600)
	if fp2 := fingerprintOf(t); fp2 == fp1 {
		t.Fatal("a global auth file appearing left the fingerprint unchanged")
	}
}

// countBuilds swaps buildSyncPayloadFn for one that counts its calls.
func countBuilds(t *testing.T) *int {
	t.Helper()
	calls := new(int)
	orig := buildSyncPayloadFn
	buildSyncPayloadFn = func() (SyncPayload, error) {
		*calls++
		return orig()
	}
	t.Cleanup(func() { buildSyncPayloadFn = orig })
	return calls
}

// The second run must be skipped by the fingerprint gate BEFORE the payload is
// built. The persisted hash cache would also skip it, but only after a build, so
// the build count is what proves the gate.
func TestRunSyncStageFingerprintGateSkipsBuild(t *testing.T) {
	home := fpSetup(t)
	writeHomeFile(t, home, ".claude/CLAUDE.md", "rules", 0o644)
	hostKey := syncHostKey("gate")
	t.Cleanup(func() { clearSyncFingerprint(hostKey) })
	builds := countBuilds(t)
	tr := newFakeTransport()

	if err := runSyncStage(NewProgress(io.Discard, "sync"), tr, hostKey, "0.0.0-test", false); err != nil {
		t.Fatalf("first sync: %v", err)
	}
	if *builds != 1 || len(tr.execStdinCalls) != 1 {
		t.Fatalf("first sync: builds=%d sends=%d, want 1 and 1", *builds, len(tr.execStdinCalls))
	}

	if err := runSyncStage(NewProgress(io.Discard, "sync"), tr, hostKey, "0.0.0-test", false); err != nil {
		t.Fatalf("second sync: %v", err)
	}
	if *builds != 1 {
		t.Fatalf("second sync built the payload (builds=%d); the fingerprint gate did not skip first", *builds)
	}
	if len(tr.execStdinCalls) != 1 {
		t.Fatalf("second sync sent again (sends=%d)", len(tr.execStdinCalls))
	}

	if err := runSyncStage(NewProgress(io.Discard, "sync"), tr, hostKey, "0.0.0-test", true); err != nil {
		t.Fatalf("forced sync: %v", err)
	}
	if *builds != 2 || len(tr.execStdinCalls) != 2 {
		t.Fatalf("force=true must bypass the gate: builds=%d sends=%d, want 2 and 2", *builds, len(tr.execStdinCalls))
	}
}

// A failed push must not be recorded, so the host is retried on the next sync
// rather than skipped by a fingerprint it never actually received.
func TestRunSyncStageFailedSendDoesNotRecordFingerprint(t *testing.T) {
	home := fpSetup(t)
	writeHomeFile(t, home, ".claude/CLAUDE.md", "rules", 0o644)
	hostKey := syncHostKey("fail")
	t.Cleanup(func() { clearSyncFingerprint(hostKey) })
	builds := countBuilds(t)
	tr := newFakeTransport()
	tr.execDefault = ExecResult{ExitCode: 1, Stderr: "receiver refused"}

	var out bytes.Buffer
	err := runSyncStage(NewProgress(&out, "sync"), tr, hostKey, "0.0.0-test", false)
	if err == nil || !strings.Contains(err.Error(), "receiver refused") {
		t.Fatalf("expected the remote failure to surface, got %v", err)
	}
	if _, ok := storedSyncFingerprint(hostKey); ok {
		t.Fatal("a failed send recorded a fingerprint")
	}

	tr.execDefault = ExecResult{}
	if err := runSyncStage(NewProgress(io.Discard, "sync"), tr, hostKey, "0.0.0-test", false); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if *builds != 2 || len(tr.execStdinCalls) != 2 {
		t.Fatalf("retry was skipped: builds=%d sends=%d, want 2 and 2", *builds, len(tr.execStdinCalls))
	}
}
