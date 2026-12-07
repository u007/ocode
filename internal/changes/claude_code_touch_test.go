package changes

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/u007/ocode/internal/snapshot"
)

// A stat-recorder touch reported as claude-code, on a path a snapshot covers,
// keeps the snapshot row: the row stays undoable, the removal shows as deleted,
// and the row does not name claude-code as its bash command.
func TestRegistryTouchFromClaudeCodeKeepsSnapshotRow(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(path, []byte("after\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store := snapshot.NewStore(snapshot.NewAgentID(), t.TempDir())
	t.Cleanup(store.Reset)
	if err := store.BackupPreImage(path, "tc1", []byte("before\n"), false); err != nil {
		t.Fatal(err)
	}
	store.RegisterWrite(path, "tc1")

	reg := NewRegistry()
	if err := reg.AttachSnapshotStore("main", store); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	reg.NotifyBashWrite(BashWriteEvent{
		Command: ClaudeCodeCommand,
		WorkDir: dir,
		Touches: []BashTouch{{Path: path, Op: BashDeleted}},
	})

	var row *FileChange
	for _, c := range reg.List() {
		if c.OriginalPath == path {
			c := c
			row = &c
		}
	}
	if row == nil {
		t.Fatal("no row for the snapshot-covered path")
	}
	if !row.Undoable {
		t.Fatalf("snapshot row lost its undo: %+v", row)
	}
	if row.Status != FileDeleted {
		t.Fatalf("removed file status = %v, want deleted", row.Status)
	}
	if row.LastBashCommand == ClaudeCodeCommand {
		t.Fatalf("snapshot-covered row names %q as its bash command: %+v", ClaudeCodeCommand, row)
	}
}

// A real shell command on a snapshot-covered path still names that command.
func TestRegistryTouchFromShellStillNamesCommand(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(path, []byte("after\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	store := snapshot.NewStore(snapshot.NewAgentID(), t.TempDir())
	t.Cleanup(store.Reset)
	if err := store.BackupPreImage(path, "tc1", []byte("before\n"), false); err != nil {
		t.Fatal(err)
	}
	store.RegisterWrite(path, "tc1")

	reg := NewRegistry()
	if err := reg.AttachSnapshotStore("main", store); err != nil {
		t.Fatal(err)
	}
	reg.NotifyBashWrite(BashWriteEvent{
		Command: "sed -i s/after/x/ a.txt",
		WorkDir: dir,
		Touches: []BashTouch{{Path: path, Op: BashModified}},
	})
	found := false
	for _, c := range reg.List() {
		if c.OriginalPath != path {
			continue
		}
		found = true
		if c.LastBashCommand != "sed -i s/after/x/ a.txt" {
			t.Fatalf("shell command not recorded on the row: %+v", c)
		}
	}
	if !found {
		t.Fatal("no row for the snapshot-covered path")
	}
}
