package session

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/u007/ocode/internal/agent"
)

// seedRawSession writes a session straight to sqlite, so the rows are stored
// exactly as given (no LLM-side filtering on the way in).
func seedRawSession(t *testing.T, root, id string, msgs []agent.Message) {
	t.Helper()
	dir := mustStorageDir(t, root)
	if err := writeSqliteSessionFull(dir, Session{ID: id, Messages: msgs}); err != nil {
		t.Fatalf("seed %s: %v", id, err)
	}
}

func TestRawTrailingRoundForDirNothingStored(t *testing.T) {
	root := t.TempDir()
	got, err := RawTrailingRoundForDir(root, "ses_2026-01-02-030405-00000001")
	if err != nil || got != nil {
		t.Fatalf("nothing stored: got %v, err %v; want nil, nil", got, err)
	}
}

// TestRawTrailingRoundForDirKeepsAskRows: the reader returns the opening
// assistant row and the trailing tool rows, ask rows included, and nothing
// before the round.
func TestRawTrailingRoundForDirKeepsAskRows(t *testing.T) {
	root := t.TempDir()
	SetWorkDir(root)
	t.Cleanup(func() { SetWorkDir("") })
	const id = "ses_2026-01-02-030405-00000002"
	const ask = "PERMISSION_ASK: run the tool"
	seedRawSession(t, root, id, []agent.Message{
		{Role: "user", Content: "older"},
		{Role: "assistant", Content: "older reply"},
		{Role: "user", Content: "hi"},
		{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "t1"}, {ID: "t2"}}},
		{Role: "tool", ToolID: "t1", Content: ask},
		{Role: "tool", ToolID: "t2", Content: "done"},
	})
	got, err := RawTrailingRoundForDir(root, id)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("round has %d rows, want the opener and two tool rows: %+v", len(got), got)
	}
	if got[0].Role != "assistant" || len(got[0].ToolCalls) != 2 {
		t.Fatalf("first row is not the opening assistant: %+v", got[0])
	}
	if got[1].Content != ask {
		t.Fatalf("ask row was filtered or altered: %q", got[1].Content)
	}
}

// TestRawTrailingRoundForDirNoticeEndsTheRound: a row that is not a tool row
// after an ask ends the trailing run, so the ask is not in the round.
func TestRawTrailingRoundForDirNoticeEndsTheRound(t *testing.T) {
	root := t.TempDir()
	const id = "ses_2026-01-02-030405-00000003"
	seedRawSession(t, root, id, []agent.Message{
		{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "t1"}}},
		{Role: "tool", ToolID: "t1", Content: "PERMISSION_ASK: x"},
		{Role: "assistant", Notice: "auto-continue paused"},
	})
	got, err := RawTrailingRoundForDir(root, id)
	if err != nil || got != nil {
		t.Fatalf("round after a notice: got %+v, err %v; want nil, nil", got, err)
	}
}

// TestRawTrailingRoundForDirCorruptSqliteIsAnError: an unreadable sqlite
// transcript is an error, not an empty chat.
func TestRawTrailingRoundForDirCorruptSqliteIsAnError(t *testing.T) {
	root := t.TempDir()
	const id = "ses_2026-01-02-030405-00000004"
	seedRawSession(t, root, id, []agent.Message{{Role: "user", Content: "hi"}})
	dir := mustStorageDir(t, root)
	if err := os.WriteFile(sqliteSessionPath(dir, id), []byte("garbage, not sqlite"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := RawTrailingRoundForDir(root, id); err == nil {
		t.Fatalf("corrupt transcript read as %+v with no error", got)
	}
}

// TestRawTrailingRoundForDirUnreadableLegacyFileIsAnError: loadRawMessages
// swallows a legacy .json read failure as an empty transcript. This reader must
// report it instead.
func TestRawTrailingRoundForDirUnreadableLegacyFileIsAnError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a 0000 file, so the permission failure cannot happen")
	}
	root := t.TempDir()
	const id = "ses_2026-01-02-030405-00000005"
	dir := mustStorageDir(t, root)
	legacy := filepath.Join(dir, id+".json")
	if err := os.WriteFile(legacy, []byte(`{"id":"x","messages":[]}`), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(legacy, 0o644) })
	if got, err := RawTrailingRoundForDir(root, id); err == nil {
		t.Fatalf("unreadable legacy transcript read as %+v with no error", got)
	}
}
