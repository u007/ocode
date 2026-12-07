package snapshot

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// newPreImageStore returns a store with its backup directory in a temp dir, and
// a file path in that dir. The store is reset on cleanup so its global write
// registrations are dropped.
func newPreImageStore(t *testing.T) (*Store, string, string) {
	t.Helper()
	backupDir := t.TempDir()
	store := NewStore(NewAgentID(), backupDir)
	t.Cleanup(store.Reset)
	return store, backupDir, filepath.Join(t.TempDir(), "file.txt")
}

func TestBackupPreImageUndoRestoresPreImage(t *testing.T) {
	store, _, path := newPreImageStore(t)
	pre := []byte("alpha\nbeta\n")
	if err := os.WriteFile(path, []byte("alpha\ngamma\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := store.BackupPreImage(path, "tc1", pre, false); err != nil {
		t.Fatalf("BackupPreImage: %v", err)
	}
	store.RegisterWrite(path, "tc1")

	snaps := store.Snapshots()
	if len(snaps) != 1 {
		t.Fatalf("snapshots = %d, want 1", len(snaps))
	}
	snap := snaps[0]
	if snap.WriteSeq == 0 || snap.PostWriteHash == "" {
		t.Fatalf("RegisterWrite did not set WriteSeq/PostWriteHash: %+v", snap)
	}
	if backup, err := os.ReadFile(snap.BackupPath); err != nil || string(backup) != string(pre) {
		t.Fatalf("backup = %q (err %v), want the pre-image", backup, err)
	}

	if _, err := store.UndoByToolCallID("tc1", 10); err != nil {
		t.Fatalf("UndoByToolCallID: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != string(pre) {
		t.Fatalf("restored content = %q, want %q", got, pre)
	}
}

func TestBackupPreImageNewFileUndoDeletes(t *testing.T) {
	store, _, path := newPreImageStore(t)
	// The pre-image bytes are ignored for a new file: undo must delete, not restore.
	if err := store.BackupPreImage(path, "tc1", []byte("ignored"), true); err != nil {
		t.Fatalf("BackupPreImage: %v", err)
	}
	if err := os.WriteFile(path, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	store.RegisterWrite(path, "tc1")

	snaps := store.Snapshots()
	if len(snaps) != 1 || snaps[0].BackupPath != "" {
		t.Fatalf("new-file snapshot must have no backup, got %+v", snaps)
	}
	if _, err := store.UndoByToolCallID("tc1", 10); err != nil {
		t.Fatalf("UndoByToolCallID: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("undo of a created file must delete it, stat err = %v", err)
	}
}

func TestBackupPreImageEmptyExistingFileIsNotNew(t *testing.T) {
	store, _, path := newPreImageStore(t)
	// An existing empty file has an empty pre-image, which is not a new file.
	if err := store.BackupPreImage(path, "tc1", []byte{}, false); err != nil {
		t.Fatalf("BackupPreImage: %v", err)
	}
	snaps := store.Snapshots()
	if len(snaps) != 1 || snaps[0].BackupPath == "" {
		t.Fatalf("an existing empty file must keep a backup, got %+v", snaps)
	}
}

func TestBackupPreImageRetiredStoreIsNoop(t *testing.T) {
	store, backupDir, path := newPreImageStore(t)
	store.Retire()
	if err := store.BackupPreImage(path, "tc1", []byte("pre"), false); err != nil {
		t.Fatalf("BackupPreImage on a retired store: %v", err)
	}
	store.RegisterWrite(path, "tc1")
	if n := store.Len(); n != 0 {
		t.Fatalf("retired store recorded %d snapshots", n)
	}
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("retired store wrote %d backup files", len(entries))
	}
}

func TestBackupPreImageJournaledForSession(t *testing.T) {
	store, backupDir, path := newPreImageStore(t)
	store.SetSessionID("ses_preimage")
	if err := store.BackupPreImage(path, "tc1", []byte("pre\n"), false); err != nil {
		t.Fatalf("BackupPreImage: %v", err)
	}

	// A rebuilt agent rehydrates the session from the journal.
	rebuilt := NewStore(NewAgentID(), backupDir)
	t.Cleanup(rebuilt.Reset)
	rebuilt.SwitchSession("ses_preimage")
	got := rebuilt.Snapshots()
	if len(got) != 1 || got[0].OriginalPath != path || got[0].ToolCallID != "tc1" {
		t.Fatalf("journal did not replay the pre-image snapshot: %+v", got)
	}
}

// A stat recorder reports a tracked write's own content as an external write
// that lands after the snapshot. That echo must not block the write's undo.
func TestRecordExternalWriteEchoDoesNotBlockUndo(t *testing.T) {
	store, _, path := newPreImageStore(t)
	pre := []byte("before\n")
	if err := os.WriteFile(path, []byte("after\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := store.BackupPreImage(path, "tc1", pre, false); err != nil {
		t.Fatal(err)
	}
	store.RegisterWrite(path, "tc1")

	store.RecordExternalWrite(path)
	if _, err := store.UndoByToolCallID("tc1", 10); err != nil {
		t.Fatalf("the echo of a tracked write blocked its undo: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != string(pre) {
		t.Fatalf("restored content = %q, want %q", got, pre)
	}
}

// A real change made after a tracked write still blocks its undo.
func TestRecordExternalWriteRealChangeBlocksUndo(t *testing.T) {
	store, _, path := newPreImageStore(t)
	if err := os.WriteFile(path, []byte("after\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := store.BackupPreImage(path, "tc1", []byte("before\n"), false); err != nil {
		t.Fatal(err)
	}
	store.RegisterWrite(path, "tc1")

	if err := os.WriteFile(path, []byte("changed outside\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store.RecordExternalWrite(path)
	_, err := store.UndoByToolCallID("tc1", 10)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("undo over a real external change: err = %v, want ErrConflict", err)
	}
}

func TestTrackedWriteCurrentFollowsContent(t *testing.T) {
	store, _, path := newPreImageStore(t)
	if store.TrackedWriteCurrent(path) {
		t.Fatal("a path with no snapshot cannot be a tracked write")
	}
	if err := os.WriteFile(path, []byte("after\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := store.BackupPreImage(path, "tc1", []byte("before\n"), false); err != nil {
		t.Fatal(err)
	}
	store.RegisterWrite(path, "tc1")
	if !store.TrackedWriteCurrent(path) {
		t.Fatal("the file still holds its tracked post-write content")
	}
	if err := os.WriteFile(path, []byte("drifted\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if store.TrackedWriteCurrent(path) {
		t.Fatal("changed content must not match the tracked write")
	}
}

func TestChangedFilesIncludesExternalWrites(t *testing.T) {
	store, _, path := newPreImageStore(t)
	other := filepath.Join(filepath.Dir(path), "b.txt")
	if err := store.BackupPreImage(path, "tc1", []byte("x"), false); err != nil {
		t.Fatal(err)
	}
	store.RecordExternalWrite(other)
	store.RecordExternalWrite(other)

	want := []string{path, other}
	if path > other {
		want = []string{other, path}
	}
	if got := store.ChangedFiles(); !reflect.DeepEqual(got, want) {
		t.Fatalf("ChangedFiles = %v, want %v (deduplicated and sorted)", got, want)
	}
}

// RegisterVerifiedWrite fingerprints the bytes the caller verified, not the disk
// at call time: a later change between the check and the registration must not
// be recorded as the tracked post-write state.
func TestRegisterVerifiedWriteFingerprintsVerifiedBytes(t *testing.T) {
	store, _, path := newPreImageStore(t)
	if err := os.WriteFile(path, []byte("verified\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := store.BackupPreImage(path, "tc1", []byte("before\n"), false); err != nil {
		t.Fatal(err)
	}
	// A later write lands before the registration runs.
	if err := os.WriteFile(path, []byte("landed later\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store.RegisterVerifiedWrite(path, "tc1", []byte("verified\n"))

	snaps := store.Snapshots()
	if len(snaps) != 1 || snaps[0].WriteSeq == 0 {
		t.Fatalf("snapshots = %+v, want one registered write", snaps)
	}
	if want := fingerprintBytes([]byte("verified\n")); snaps[0].PostWriteHash != want {
		t.Fatalf("PostWriteHash = %s, want the verified bytes' fingerprint %s", snaps[0].PostWriteHash, want)
	}
	if store.TrackedWriteCurrent(path) {
		t.Fatal("the later content is not the tracked write, so it must not read as its echo")
	}
}
