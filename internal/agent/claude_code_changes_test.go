package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/u007/ocode/internal/changes"
	"github.com/u007/ocode/internal/snapshot"
)

// claudeToolUseEvent is an assistant event carrying one tool_use block, shaped
// like the CLI's stream-json. A non-empty parent marks a sub-agent's call.
func claudeToolUseEvent(id, name string, input map[string]any, parent string) map[string]any {
	ev := map[string]any{
		"type": "assistant",
		"message": map[string]any{"content": []any{
			map[string]any{"type": "tool_use", "id": id, "name": name, "input": input},
		}},
	}
	if parent != "" {
		ev["parent_tool_use_id"] = parent
	}
	return ev
}

// claudeToolResultEvent is the user event that answers one tool_use. toolUseResult
// is the top-level tool_use_result object (or string on a failed edit); nil omits
// it, as the CLI does for a sub-agent's result.
func claudeToolResultEvent(id string, isErr bool, toolUseResult any, parent string) map[string]any {
	block := map[string]any{"type": "tool_result", "tool_use_id": id, "content": "ok"}
	if isErr {
		block["is_error"] = true
	}
	ev := map[string]any{
		"type":    "user",
		"message": map[string]any{"role": "user", "content": []any{block}},
	}
	if toolUseResult != nil {
		ev["tool_use_result"] = toolUseResult
	}
	if parent != "" {
		ev["parent_tool_use_id"] = parent
	}
	return ev
}

// claudeResultEvent ends the CLI's turn.
func claudeResultEvent() map[string]any {
	return map[string]any{"type": "result", "result": "done", "is_error": false}
}

// claudeFakeWriteStep is the fake CLI's step for a file Claude Code changed: it
// copies content over target, before the stream is read, as Claude Code's own
// Edit would.
func claudeFakeWriteStep(t *testing.T, target string, content []byte) string {
	t.Helper()
	src := filepath.Join(t.TempDir(), "post")
	if err := os.WriteFile(src, content, 0o644); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("cp '%s' '%s'\n", src, target)
}

// claudeFakeRemoveStep is the fake CLI's step for a Bash rm.
func claudeFakeRemoveStep(target string) string {
	return fmt.Sprintf("rm -f '%s'\n", target)
}

// claudeFixture is one fake-CLI run: the steps the CLI takes on disk, then its
// stream of events.
type claudeFixture struct {
	work      string
	sessionID string
	sideQuery bool
	steps     []string
	events    []map[string]any
}

// claudeRun is what a fixture run produced.
type claudeRun struct {
	store   *snapshot.Store
	reg     *changes.Registry
	baseDir string
	msg     *Message
}

func (f claudeFixture) run(t *testing.T) claudeRun {
	t.Helper()
	t.Setenv("FAKE_CLAUDE_ARGS", filepath.Join(t.TempDir(), "args"))
	events := append(append([]map[string]any{}, f.events...), claudeResultEvent())
	var stream strings.Builder
	for _, ev := range events {
		line, err := json.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		stream.Write(line)
		stream.WriteByte('\n')
	}
	streamPath := filepath.Join(t.TempDir(), "stream.jsonl")
	if err := os.WriteFile(streamPath, []byte(stream.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	body := strings.Join(f.steps, "") + fmt.Sprintf("cat '%s'\n", streamPath)
	cli := fakeClaude(t, body)

	baseDir := t.TempDir()
	store := snapshot.NewStore(snapshot.NewAgentID(), baseDir)
	t.Cleanup(store.Reset)
	if f.sessionID != "" {
		store.SetSessionID(f.sessionID)
	}
	reg := changes.NewRegistry()
	if err := reg.AttachSnapshotStore("main", store); err != nil {
		t.Fatal(err)
	}
	c := &GenericClient{
		Provider:              "claude-code",
		Model:                 "sonnet",
		WorkDir:               f.work,
		Changes:               reg,
		SnapshotStore:         store,
		claudeCLIPathOverride: cli,
		claudeSideQuery:       f.sideQuery,
		PermissionModeFn:      func() PermissionMode { return PermissionModeNormal },
		ClaudeCodeApproveFn:   allowAllClaudeApprove,
	}
	msg, err := runFakeClaude(t, c, []Message{{Role: "user", Content: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	return claudeRun{store: store, reg: reg, baseDir: baseDir, msg: msg}
}

// claudeRowFor returns the registry row for path, failing the test when absent.
func claudeRowFor(t *testing.T, reg *changes.Registry, path string) changes.FileChange {
	t.Helper()
	for _, row := range reg.List() {
		if row.OriginalPath == path {
			return row
		}
	}
	t.Fatalf("no registry row for %s in %+v", path, reg.List())
	return changes.FileChange{}
}

// claudeEvalDir returns dir with symlinks resolved. macOS reports /var as
// /private/var, so the CLI may name a file by either spelling.
func claudeEvalDir(t *testing.T, dir string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

func TestClaudeCodeEditRecordsUndoableSnapshot(t *testing.T) {
	work := t.TempDir()
	target := filepath.Join(work, "a.txt")
	pre := "alpha\nbeta\n"
	if err := os.WriteFile(target, []byte(pre), 0o644); err != nil {
		t.Fatal(err)
	}
	// The CLI names the file by its real path, which is what macOS reports.
	reported := filepath.Join(claudeEvalDir(t, work), "a.txt")

	run := claudeFixture{
		work:  work,
		steps: []string{claudeFakeWriteStep(t, target, []byte("alpha\ngamma\n"))},
		events: []map[string]any{
			claudeToolUseEvent("toolu_e1", "Edit", map[string]any{"file_path": reported, "old_string": "beta", "new_string": "gamma"}, ""),
			claudeToolResultEvent("toolu_e1", false, map[string]any{
				"filePath": reported, "oldString": "beta", "newString": "gamma",
				"originalFile": pre, "structuredPatch": []any{}, "userModified": false, "replaceAll": false,
			}, ""),
		},
	}.run(t)

	snaps := run.store.Snapshots()
	if len(snaps) != 1 {
		t.Fatalf("snapshots = %d, want 1: %+v", len(snaps), snaps)
	}
	snap := snaps[0]
	if snap.OriginalPath != target || snap.ToolCallID != "toolu_e1" || snap.BackupPath == "" {
		t.Fatalf("snapshot = %+v, want the edited file under toolu_e1 with a backup", snap)
	}
	if backup, _ := os.ReadFile(snap.BackupPath); string(backup) != pre {
		t.Fatalf("backup = %q, want the pre-image %q", backup, pre)
	}
	if snap.WriteSeq == 0 || snap.PostWriteHash == "" {
		t.Fatalf("snapshot not registered as a write: %+v", snap)
	}

	// The echo of the tracked write must not appear as a bash row over the snapshot.
	row := claudeRowFor(t, run.reg, target)
	if !row.Undoable {
		t.Fatalf("row not undoable: %+v", row)
	}
	if row.LastBashCommand == changes.ClaudeCodeCommand {
		t.Fatalf("a snapshot-covered row must not name claude-code as its bash command: %+v", row)
	}

	if err := run.reg.UndoFile(target); err != nil {
		t.Fatalf("UndoFile: %v", err)
	}
	if got, _ := os.ReadFile(target); string(got) != pre {
		t.Fatalf("after undo = %q, want %q", got, pre)
	}

	// The CLI's tool calls never become ToolCalls, which Step would run again.
	if len(run.msg.ToolCalls) != 0 {
		t.Fatalf("ToolCalls = %+v, want none", run.msg.ToolCalls)
	}
	if len(run.msg.ExecutedTools) != 1 {
		t.Fatalf("ExecutedTools = %+v, want the one edit", run.msg.ExecutedTools)
	}
	exec := run.msg.ExecutedTools[0]
	var args map[string]any
	if err := json.Unmarshal([]byte(exec.Function.Arguments), &args); err != nil {
		t.Fatal(err)
	}
	if exec.Function.Name != "edit" || exec.ID != "toolu_e1" || args["file_path"] != target {
		t.Fatalf("executed call = %+v (args %v), want edit of %s", exec, args, target)
	}
}

func TestClaudeCodeCreateRecordsNewFileUndo(t *testing.T) {
	work := t.TempDir()
	target := filepath.Join(work, "new.txt")
	run := claudeFixture{
		work:  work,
		steps: []string{claudeFakeWriteStep(t, target, []byte("hi"))},
		events: []map[string]any{
			claudeToolUseEvent("toolu_w1", "Write", map[string]any{"file_path": target, "content": "hi"}, ""),
			claudeToolResultEvent("toolu_w1", false, map[string]any{
				"type": "create", "filePath": target, "content": "hi",
				"structuredPatch": []any{}, "originalFile": nil, "userModified": false,
			}, ""),
		},
	}.run(t)

	snaps := run.store.Snapshots()
	if len(snaps) != 1 || snaps[0].BackupPath != "" {
		t.Fatalf("a created file must record a no-backup snapshot, got %+v", snaps)
	}
	// A created file is not registry-undoable: the Changes tab only offers undo for
	// rows with a backup, the same as for ocode's own write tools. The store still
	// undoes it, by deleting the file.
	if row := claudeRowFor(t, run.reg, target); row.Undoable {
		t.Fatalf("a created file must not be registry-undoable (no backup): %+v", row)
	}
	if _, err := run.store.UndoByToolCallID("toolu_w1", 10); err != nil {
		t.Fatalf("UndoByToolCallID: %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("undo must delete the created file, stat err = %v", err)
	}
}

func TestClaudeCodeEditRestoresCRLFAndBOM(t *testing.T) {
	work := t.TempDir()
	target := filepath.Join(work, "win.txt")
	// The file on disk keeps CRLF and a BOM. The CLI's pre-image is LF-normalised
	// and has no BOM.
	original := "\xEF\xBB\xBFone\r\ntwo\r\n"
	if err := os.WriteFile(target, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	run := claudeFixture{
		work:  work,
		steps: []string{claudeFakeWriteStep(t, target, []byte("\xEF\xBB\xBFone\r\nthree\r\n"))},
		events: []map[string]any{
			claudeToolUseEvent("toolu_e1", "Edit", map[string]any{"file_path": target, "old_string": "two", "new_string": "three"}, ""),
			claudeToolResultEvent("toolu_e1", false, map[string]any{
				"filePath": target, "oldString": "two", "newString": "three",
				"originalFile": "one\ntwo\n", "userModified": false, "replaceAll": false,
			}, ""),
		},
	}.run(t)

	if err := run.reg.UndoFile(target); err != nil {
		t.Fatalf("UndoFile: %v", err)
	}
	if got, _ := os.ReadFile(target); string(got) != original {
		t.Fatalf("after undo = %q, want the original bytes %q", got, original)
	}
}

func TestClaudeCodeRestoreFormat(t *testing.T) {
	cases := []struct {
		name string
		pre  string
		crlf bool
		bom  bool
		want string
	}{
		{"crlf is restored", "one\ntwo\n", true, false, "one\r\ntwo\r\n"},
		{"bom is restored", "x\n", false, true, "\xEF\xBB\xBFx\n"},
		{"lf file is untouched", "one\ntwo\n", false, false, "one\ntwo\n"},
		{"pre-image already crlf is not doubled", "one\r\n", true, false, "one\r\n"},
		{"crlf and bom together", "a\nb\n", true, true, "\xEF\xBB\xBFa\r\nb\r\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := string(claudeCodeRestoreFormat(tc.pre, tc.crlf, tc.bom)); got != tc.want {
				t.Fatalf("restore(%q, crlf=%v, bom=%v) = %q, want %q", tc.pre, tc.crlf, tc.bom, got, tc.want)
			}
		})
	}
}

// The original format comes from the post-edit bytes, and only when the edit's
// own text did not change CR or BOM bytes. Anything less is not determined.
func TestClaudeCodeOriginalFormat(t *testing.T) {
	edit := func(oldStr, newStr string) map[string]any {
		return map[string]any{"oldString": oldStr, "newString": newStr}
	}
	cases := []struct {
		name    string
		tool    string
		result  map[string]any
		onDisk  string
		crlf    bool
		bom     bool
		skipped bool
	}{
		{name: "lf edit on an lf file", tool: "Edit", result: edit("two", "three"), onDisk: "one\nthree\n"},
		{name: "lf edit on a crlf file", tool: "Edit", result: edit("two", "three"), onDisk: "one\r\nthree\r\n", crlf: true},
		{name: "bom and crlf", tool: "Edit", result: edit("two", "three"), onDisk: "\xEF\xBB\xBFone\r\nthree\r\n", crlf: true, bom: true},
		{name: "bom and lf", tool: "Edit", result: edit("two", "three"), onDisk: "\xEF\xBB\xBFone\nthree\n", bom: true},
		{name: "edit adds crlf to an lf file", tool: "Edit", result: edit("two", "two\r\nthree"), onDisk: "one\ntwo\r\nthree\n", skipped: true},
		{name: "edit removes crlf", tool: "Edit", result: edit("two\r\n", "two\n"), onDisk: "one\ntwo\n", skipped: true},
		{name: "edit writes a bom", tool: "Edit", result: edit("one", "\xEF\xBB\xBFone"), onDisk: "\xEF\xBB\xBFone\nthree\n", skipped: true},
		{name: "mixed endings on disk", tool: "Edit", result: edit("b", "B"), onDisk: "a\r\nB\nc\r\n", skipped: true},
		{name: "bare CR on disk", tool: "Edit", result: edit("b", "B"), onDisk: "a\rB\n", skipped: true},
		{name: "write replacing a crlf file", tool: "Write", result: map[string]any{"type": "update"}, onDisk: "new\n", skipped: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			crlf, bom, reason := claudeCodeOriginalFormat(tc.tool, tc.result, []byte(tc.onDisk))
			if (reason != "") != tc.skipped {
				t.Fatalf("reason = %q, want skipped=%v", reason, tc.skipped)
			}
			if tc.skipped {
				return
			}
			if crlf != tc.crlf || bom != tc.bom {
				t.Fatalf("format = crlf %v bom %v, want crlf %v bom %v", crlf, bom, tc.crlf, tc.bom)
			}
		})
	}
}

func TestClaudeCodeResolvePath(t *testing.T) {
	work := t.TempDir()
	real := claudeEvalDir(t, work)
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"real-path absolute folds to the project spelling", real + "/a/b.txt", work + "/a/b.txt"},
		{"relative joins onto the project", "a/b.txt", work + "/a/b.txt"},
		{"project spelling is unchanged", work + "/x.txt", work + "/x.txt"},
		{"outside the project is unchanged", "/elsewhere/y.txt", "/elsewhere/y.txt"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := claudeCodeResolvePath(work, tc.in); got != tc.want {
				t.Fatalf("resolve(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// A failed edit, an edit whose result has no pre-image, a lossy pre-image and a
// sub-agent's write all record nothing. The calls the CLI ran are still counted.
func TestClaudeCodeUntrustedResultsRecordNothing(t *testing.T) {
	work := t.TempDir()
	failed := filepath.Join(work, "failed.txt")
	noPre := filepath.Join(work, "nopre.txt")
	lossy := filepath.Join(work, "lossy.txt")
	sub := filepath.Join(work, "sub.txt")
	for _, p := range []string{failed, noPre, lossy, sub} {
		if err := os.WriteFile(p, []byte("current\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := claudeFixture{
		work: work,
		steps: []string{
			claudeFakeWriteStep(t, failed, []byte("changed\n")),
			claudeFakeWriteStep(t, noPre, []byte("changed\n")),
			claudeFakeWriteStep(t, lossy, []byte("changed\n")),
			claudeFakeWriteStep(t, sub, []byte("changed\n")),
		},
		events: []map[string]any{
			claudeToolUseEvent("toolu_f", "Edit", map[string]any{"file_path": failed}, ""),
			claudeToolResultEvent("toolu_f", true, "Error: String to replace not found in file.", ""),
			claudeToolUseEvent("toolu_n", "Edit", map[string]any{"file_path": noPre}, ""),
			claudeToolResultEvent("toolu_n", false, map[string]any{"filePath": noPre, "oldString": "a", "newString": "b"}, ""),
			claudeToolUseEvent("toolu_l", "Edit", map[string]any{"file_path": lossy}, ""),
			claudeToolResultEvent("toolu_l", false, map[string]any{"filePath": lossy, "originalFile": "bad � bytes\n"}, ""),
			claudeToolUseEvent("toolu_s", "Write", map[string]any{"file_path": sub, "content": "changed\n"}, "toolu_agent"),
			claudeToolResultEvent("toolu_s", false, nil, "toolu_agent"),
		},
	}.run(t)

	if n := run.store.Len(); n != 0 {
		t.Fatalf("untrusted results recorded %d snapshots: %+v", n, run.store.Snapshots())
	}
	var ids []string
	for _, call := range run.msg.ExecutedTools {
		ids = append(ids, call.ID)
	}
	// The failed edit did not run successfully, so it is not counted.
	if want := []string{"toolu_n", "toolu_l", "toolu_s"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("ExecutedTools ids = %v, want %v", ids, want)
	}
}

// The result's updated_file here is "{}", which is not the notebook on disk, so the
// post-edit check refuses and no undo is recorded. The call is still reported as
// executed. An undo is recorded when updated_file does match the disk: see
// TestClaudeCodeNotebookEditRecordsUndoWhenCaptured.
func TestClaudeCodeNotebookEditRecordsNoUndo(t *testing.T) {
	work := t.TempDir()
	nb := filepath.Join(work, "nb.ipynb")
	pre := `{"cells":[{"cell_type":"code","id":"c1","source":["x=1"]}],"nbformat":4}`
	post := `{"cells":[{"cell_type":"code","id":"c1","source":["x=2"]}],"nbformat":4}`
	if err := os.WriteFile(nb, []byte(pre), 0o644); err != nil {
		t.Fatal(err)
	}
	run := claudeFixture{
		work:  work,
		steps: []string{claudeFakeWriteStep(t, nb, []byte(post))},
		events: []map[string]any{
			claudeToolUseEvent("toolu_nb", "NotebookEdit", map[string]any{"notebook_path": nb, "cell_id": "c1", "new_source": "x=2"}, ""),
			claudeToolResultEvent("toolu_nb", false, map[string]any{
				"notebook_path": nb, "original_file": pre, "updated_file": "{}", "error": "",
				"new_source": "x=2", "cell_id": "c1",
			}, ""),
		},
	}.run(t)

	if n := run.store.Len(); n != 0 {
		t.Fatalf("NotebookEdit recorded %d snapshots, want none: %+v", n, run.store.Snapshots())
	}
	if got, _ := os.ReadFile(nb); string(got) != post {
		t.Fatalf("notebook = %q, want the edit left in place %q", got, post)
	}
	if len(run.msg.ExecutedTools) != 1 {
		t.Fatalf("ExecutedTools = %+v, want the notebook edit", run.msg.ExecutedTools)
	}
	call := run.msg.ExecutedTools[0]
	if call.Function.Name != "edit" || !strings.Contains(call.Function.Arguments, `"file_path":"`+nb+`"`) {
		t.Fatalf("notebook call = %+v, want name edit with the file_path advisor parsing reads", call)
	}
}

func TestClaudeCodeNotebookEditErrorRecordsNothing(t *testing.T) {
	work := t.TempDir()
	nb := filepath.Join(work, "nb.ipynb")
	if err := os.WriteFile(nb, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	run := claudeFixture{
		work: work,
		events: []map[string]any{
			claudeToolUseEvent("toolu_nb", "NotebookEdit", map[string]any{"notebook_path": nb}, ""),
			claudeToolResultEvent("toolu_nb", false, map[string]any{
				"notebook_path": nb, "original_file": `{}`, "error": "cell not found",
			}, ""),
		},
	}.run(t)
	if n := run.store.Len(); n != 0 {
		t.Fatalf("a notebook edit that reported an error recorded %d snapshots", n)
	}
}

func TestClaudeCodeSideQueryRecordsNothing(t *testing.T) {
	work := t.TempDir()
	target := filepath.Join(work, "a.txt")
	if err := os.WriteFile(target, []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := claudeFixture{
		work:      work,
		sideQuery: true,
		steps:     []string{claudeFakeWriteStep(t, target, []byte("after\n"))},
		events: []map[string]any{
			claudeToolUseEvent("toolu_e1", "Edit", map[string]any{"file_path": target}, ""),
			claudeToolResultEvent("toolu_e1", false, map[string]any{
				"filePath": target, "originalFile": "before\n",
			}, ""),
		},
	}.run(t)
	if n := run.store.Len(); n != 0 {
		t.Fatalf("a /btw side query recorded %d snapshots", n)
	}
}

func TestClaudeCodeEditSnapshotIsJournaledForSession(t *testing.T) {
	work := t.TempDir()
	target := filepath.Join(work, "a.txt")
	if err := os.WriteFile(target, []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := claudeFixture{
		work:      work,
		sessionID: "ses_claude_edit",
		steps:     []string{claudeFakeWriteStep(t, target, []byte("after\n"))},
		events: []map[string]any{
			claudeToolUseEvent("toolu_e1", "Edit", map[string]any{"file_path": target}, ""),
			claudeToolResultEvent("toolu_e1", false, map[string]any{
				"filePath": target, "originalFile": "before\n",
				"oldString": "before", "newString": "after",
			}, ""),
		},
	}.run(t)

	// A rebuilt agent rehydrates its session from the journal.
	rebuilt := snapshot.NewStore(snapshot.NewAgentID(), run.baseDir)
	t.Cleanup(rebuilt.Reset)
	rebuilt.SwitchSession("ses_claude_edit")
	if got := rebuilt.Snapshots(); len(got) != 1 || got[0].OriginalPath != target {
		t.Fatalf("journal replayed %+v, want the Claude Code edit", got)
	}
}

// A file Claude Code deleted with Bash that no snapshot covers shows as deleted,
// and its row names claude-code as the command. The snapshot-covered case is in
// changes (TestRegistryTouchFromClaudeCodeKeepsSnapshotRow).
func TestClaudeCodeBashRemovalShowsDeleted(t *testing.T) {
	work := t.TempDir()
	untracked := filepath.Join(work, "old.txt")
	if err := os.WriteFile(untracked, []byte("before\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := claudeFixture{
		work:  work,
		steps: []string{claudeFakeRemoveStep(untracked)},
		events: []map[string]any{
			claudeToolUseEvent("toolu_b1", "Bash", map[string]any{"command": "rm old.txt"}, ""),
			claudeToolResultEvent("toolu_b1", false, map[string]any{"stdout": "", "stderr": ""}, ""),
		},
	}.run(t)

	gone := claudeRowFor(t, run.reg, untracked)
	if gone.Status != changes.FileDeleted {
		t.Fatalf("file removed by Bash: status = %v, want deleted (%+v)", gone.Status, gone)
	}
	if gone.LastBashCommand != changes.ClaudeCodeCommand {
		t.Fatalf("bash-only row's command = %q, want %q", gone.LastBashCommand, changes.ClaudeCodeCommand)
	}
	if files := run.store.ChangedFiles(); !slices.Contains(files, untracked) {
		t.Fatalf("ChangedFiles = %v, want the Claude Code removal", files)
	}
}

// The done advisor checkpoint sees the calls a Claude Code turn ran. Those calls
// reach the counters through ExecutedTools, not ToolCalls, and must not run the
// plan checkpoint.
func TestClaudeCodeExecutedWritesReachDoneCheckpoint(t *testing.T) {
	t.Setenv("OPENCODE_ADVISOR_MODEL", "")
	a, fake := checkpointTestAgent(t, []string{"plan", "done"})

	executed := ToolCall{ID: "toolu_e1", Type: "function"}
	executed.Function.Name = "edit"
	executed.Function.Arguments = `{"file_path":"/work/a.txt"}`
	a.client = &MockClient{Response: &Message{
		Role:          "assistant",
		Content:       "Done, fixed.",
		ExecutedTools: []ToolCall{executed},
	}}

	if _, err := a.Step([]Message{{Role: "user", Content: "fix the bug"}}); err != nil {
		t.Fatalf("Step: %v", err)
	}
	if fake.calls != 1 {
		t.Fatalf("advisor calls = %d, want 1 (the done checkpoint only)", fake.calls)
	}
	if !strings.Contains(fake.lastPrompt, "Done, fixed.") {
		t.Fatalf("done prompt missing the final report: %q", fake.lastPrompt)
	}
}

// Two edits to one file, alpha to beta and then beta to gamma, both land before
// ocode reads either result. Result 1 reports a post-edit state the disk no longer
// holds, so it records nothing. Undoing edit 2 restores beta, and edit 1 has no
// snapshot left to fail on.
func TestClaudeCodeTwoEditsLandBeforeResultsRecordOnlyTheLastUndo(t *testing.T) {
	work := t.TempDir()
	target := filepath.Join(work, "a.txt")
	if err := os.WriteFile(target, []byte("alpha\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := claudeFixture{
		work:  work,
		steps: []string{claudeFakeWriteStep(t, target, []byte("gamma\n"))},
		events: []map[string]any{
			claudeToolUseEvent("toolu_e1", "Edit", map[string]any{"file_path": target, "old_string": "alpha", "new_string": "beta"}, ""),
			claudeToolUseEvent("toolu_e2", "Edit", map[string]any{"file_path": target, "old_string": "beta", "new_string": "gamma"}, ""),
			claudeToolResultEvent("toolu_e1", false, map[string]any{
				"filePath": target, "oldString": "alpha", "newString": "beta", "originalFile": "alpha\n",
			}, ""),
			claudeToolResultEvent("toolu_e2", false, map[string]any{
				"filePath": target, "oldString": "beta", "newString": "gamma", "originalFile": "beta\n",
			}, ""),
		},
	}.run(t)

	snaps := run.store.Snapshots()
	if len(snaps) != 1 || snaps[0].ToolCallID != "toolu_e2" {
		t.Fatalf("snapshots = %+v, want only toolu_e2", snaps)
	}
	if _, err := run.store.UndoByToolCallID("toolu_e2", 10); err != nil {
		t.Fatalf("undo edit 2: %v", err)
	}
	if got, _ := os.ReadFile(target); string(got) != "beta\n" {
		t.Fatalf("after undo of edit 2 = %q, want %q", got, "beta\n")
	}
	if _, err := run.store.UndoByToolCallID("toolu_e1", 10); !errors.Is(err, snapshot.ErrNotFound) {
		t.Fatalf("undo edit 1 err = %v, want ErrNotFound: edit 1 must record no snapshot", err)
	}
}

// The edit's own text is on disk, but a later change elsewhere in the file has
// landed too. The whole file no longer matches the reported post-edit content, so
// no snapshot is recorded.
func TestClaudeCodeEditSkipsWhenLaterChangeLanded(t *testing.T) {
	work := t.TempDir()
	target := filepath.Join(work, "a.txt")
	if err := os.WriteFile(target, []byte("alpha\nbeta\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := claudeFixture{
		work:  work,
		steps: []string{claudeFakeWriteStep(t, target, []byte("gamma\nbeta-edited\n"))},
		events: []map[string]any{
			claudeToolUseEvent("toolu_e1", "Edit", map[string]any{"file_path": target, "old_string": "alpha", "new_string": "gamma"}, ""),
			claudeToolResultEvent("toolu_e1", false, map[string]any{
				"filePath": target, "oldString": "alpha", "newString": "gamma", "originalFile": "alpha\nbeta\n",
			}, ""),
		},
	}.run(t)
	if n := run.store.Len(); n != 0 {
		t.Fatalf("recorded %d snapshots over a file that holds a later change: %+v", n, run.store.Snapshots())
	}
}

// A Write that replaces a CRLF file with LF content. The result's pre-image is
// LF-normalised, so it does not show the original line endings, and a restore
// would write the old content back as LF. No snapshot is recorded.
// The fixture writes the file before the stream, so the capture holds the
// post-write bytes and is refused. This is the lost-race case: with no verified
// capture, a Write over a CRLF file still records nothing. The captured case is
// TestClaudeCodeWriteOverCRLFRestoresExactBytes.
func TestClaudeCodeWriteOverCRLFRecordsNothing(t *testing.T) {
	work := t.TempDir()
	target := filepath.Join(work, "win.txt")
	if err := os.WriteFile(target, []byte("one\r\ntwo\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := claudeFixture{
		work:  work,
		steps: []string{claudeFakeWriteStep(t, target, []byte("fresh\nlines\n"))},
		events: []map[string]any{
			claudeToolUseEvent("toolu_w1", "Write", map[string]any{"file_path": target, "content": "fresh\nlines\n"}, ""),
			claudeToolResultEvent("toolu_w1", false, map[string]any{
				"type": "update", "filePath": target, "content": "fresh\nlines\n",
				"originalFile": "one\ntwo\n", "structuredPatch": []any{}, "userModified": false,
			}, ""),
		},
	}.run(t)
	if n := run.store.Len(); n != 0 {
		t.Fatalf("recorded %d snapshots for a Write over a CRLF file: %+v", n, run.store.Snapshots())
	}
	if got, _ := os.ReadFile(target); string(got) != "fresh\nlines\n" {
		t.Fatalf("file = %q, want the Write left in place", got)
	}
}

// An Edit whose new text adds CRLF to an LF file. The file's original format is
// LF, but the edit's own bytes are CRLF, so the format is not determined and no
// snapshot is recorded. Restoring the file as CRLF would rewrite every line.
func TestClaudeCodeEditAddingCRLFRecordsNothing(t *testing.T) {
	work := t.TempDir()
	target := filepath.Join(work, "lf.txt")
	if err := os.WriteFile(target, []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := claudeFixture{
		work:  work,
		steps: []string{claudeFakeWriteStep(t, target, []byte("one\ntwo\r\nthree\n"))},
		events: []map[string]any{
			claudeToolUseEvent("toolu_e1", "Edit", map[string]any{"file_path": target, "old_string": "two", "new_string": "two\r\nthree"}, ""),
			claudeToolResultEvent("toolu_e1", false, map[string]any{
				"filePath": target, "oldString": "two", "newString": "two\r\nthree", "originalFile": "one\ntwo\n",
			}, ""),
		},
	}.run(t)
	if n := run.store.Len(); n != 0 {
		t.Fatalf("recorded %d snapshots for an edit that adds CRLF: %+v", n, run.store.Snapshots())
	}
}

// claudeWriteFile writes content to path, failing the test on error.
func claudeWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// claudeTestClient returns a claude-code client over work with its own snapshot store.
func claudeTestClient(t *testing.T, work string) (*GenericClient, *snapshot.Store) {
	t.Helper()
	store := snapshot.NewStore(snapshot.NewAgentID(), t.TempDir())
	t.Cleanup(store.Reset)
	return &GenericClient{Provider: "claude-code", Model: "sonnet", WorkDir: work, SnapshotStore: store}, store
}

// claudeDrive feeds stream events into one hand-built run of readClaudeCodeSegment.
// run.lines is unbuffered, and feed sends an event and then a filler line. When
// feed returns, the reader has finished that event, so the script can change the
// disk at an exact point: after a tool_use is streamed, before its result.
func claudeDrive(t *testing.T, c *GenericClient, script func(run *claudeCodeRun, feed func(map[string]any))) (*claudeCodeRun, *Message) {
	t.Helper()
	cmd := exec.Command("true")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	run := &claudeCodeRun{
		cmd:        cmd,
		turn:       newClaudeCodeTurn(nil),
		toolNames:  map[string]string{},
		toolInputs: map[string]map[string]any{},
		stop:       make(chan struct{}),
		lines:      make(chan string),
		readerDone: make(chan struct{}),
		stderr:     &strings.Builder{},
	}
	close(run.readerDone) // no pump goroutine: the test feeds the lines itself
	type outcome struct {
		msg *Message
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		msg, err := c.readClaudeCodeSegment(context.Background(), run)
		done <- outcome{msg, err}
	}()
	feed := func(ev map[string]any) {
		line, err := json.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		run.lines <- string(line)
		run.lines <- `{"type":"system","subtype":"filler"}`
	}
	script(run, feed)
	feed(claudeResultEvent())
	close(run.lines)
	res := <-done
	if res.err != nil {
		t.Fatal(res.err)
	}
	return run, res.msg
}

// A Write over an existing LF file is undone from the pre-image captured as the
// tool_use streamed. The capture is released when the result arrives.
func TestClaudeCodeWriteOverExistingFileRecordsUndo(t *testing.T) {
	work := t.TempDir()
	target := filepath.Join(work, "a.txt")
	pre := "alpha\nbeta\n"
	claudeWriteFile(t, target, pre)
	c, store := claudeTestClient(t, work)

	claudeDrive(t, c, func(run *claudeCodeRun, feed func(map[string]any)) {
		feed(claudeToolUseEvent("toolu_w", "Write", map[string]any{"file_path": target, "content": "gamma\n"}, ""))
		claudeWriteFile(t, target, "gamma\n")
		feed(claudeToolResultEvent("toolu_w", false, map[string]any{
			"type": "update", "filePath": target, "content": "gamma\n",
			"originalFile": pre, "structuredPatch": []any{}, "userModified": false,
		}, ""))
		if n := len(run.captures.pending); n != 0 {
			t.Fatalf("pending captures after the result = %d, want 0", n)
		}
	})

	snaps := store.Snapshots()
	if len(snaps) != 1 || snaps[0].ToolCallID != "toolu_w" {
		t.Fatalf("snapshots = %+v, want one for toolu_w", snaps)
	}
	if backup, _ := os.ReadFile(snaps[0].BackupPath); string(backup) != pre {
		t.Fatalf("backup = %q, want the pre-image %q", backup, pre)
	}
	if _, err := store.UndoByToolCallID("toolu_w", 10); err != nil {
		t.Fatalf("undo Write: %v", err)
	}
	if got, _ := os.ReadFile(target); string(got) != pre {
		t.Fatalf("after undo = %q, want %q", got, pre)
	}
}

// A Write over a CRLF file with a BOM. The result's original is LF and BOM-less,
// so the format cannot be derived from it. The captured raw bytes restore the file
// exactly, BOM and CRLF included.
func TestClaudeCodeWriteOverCRLFRestoresExactBytes(t *testing.T) {
	work := t.TempDir()
	target := filepath.Join(work, "win.txt")
	pre := claudeCodeBOM + "one\r\ntwo\r\n"
	claudeWriteFile(t, target, pre)
	c, store := claudeTestClient(t, work)

	claudeDrive(t, c, func(_ *claudeCodeRun, feed func(map[string]any)) {
		feed(claudeToolUseEvent("toolu_w", "Write", map[string]any{"file_path": target, "content": "fresh\nlines\n"}, ""))
		claudeWriteFile(t, target, "fresh\nlines\n")
		feed(claudeToolResultEvent("toolu_w", false, map[string]any{
			"type": "update", "filePath": target, "content": "fresh\nlines\n",
			"originalFile": "one\ntwo\n", "structuredPatch": []any{}, "userModified": false,
		}, ""))
	})

	snaps := store.Snapshots()
	if len(snaps) != 1 {
		t.Fatalf("snapshots = %+v, want one", snaps)
	}
	if backup, _ := os.ReadFile(snaps[0].BackupPath); string(backup) != pre {
		t.Fatalf("backup = %q, want the exact pre-image %q", backup, pre)
	}
	if _, err := store.UndoByToolCallID("toolu_w", 10); err != nil {
		t.Fatalf("undo Write: %v", err)
	}
	if got, _ := os.ReadFile(target); string(got) != pre {
		t.Fatalf("after undo = %q, want exact bytes %q", got, pre)
	}
}

// A NotebookEdit's undo is recorded when the capture matches original_file and the
// disk matches updated_file. Both are the CLI's own fields, and the disk check is
// what makes an undo possible at all.
func TestClaudeCodeNotebookEditRecordsUndoWhenCaptured(t *testing.T) {
	work := t.TempDir()
	nb := filepath.Join(work, "nb.ipynb")
	pre := `{"cells":[{"cell_type":"code","id":"c1","source":["x=1"]}],"nbformat":4}`
	post := `{"cells":[{"cell_type":"code","id":"c1","source":["x=2"]}],"nbformat":4}`
	claudeWriteFile(t, nb, pre)
	c, store := claudeTestClient(t, work)

	claudeDrive(t, c, func(_ *claudeCodeRun, feed func(map[string]any)) {
		feed(claudeToolUseEvent("toolu_nb", "NotebookEdit", map[string]any{"notebook_path": nb, "cell_id": "c1", "new_source": "x=2"}, ""))
		claudeWriteFile(t, nb, post)
		feed(claudeToolResultEvent("toolu_nb", false, map[string]any{
			"notebook_path": nb, "original_file": pre, "updated_file": post, "error": "",
			"new_source": "x=2", "cell_id": "c1",
		}, ""))
	})

	snaps := store.Snapshots()
	if len(snaps) != 1 || snaps[0].ToolCallID != "toolu_nb" {
		t.Fatalf("snapshots = %+v, want one for toolu_nb", snaps)
	}
	if backup, _ := os.ReadFile(snaps[0].BackupPath); string(backup) != pre {
		t.Fatalf("backup = %q, want %q", backup, pre)
	}
	if _, err := store.UndoByToolCallID("toolu_nb", 10); err != nil {
		t.Fatalf("undo NotebookEdit: %v", err)
	}
	if got, _ := os.ReadFile(nb); string(got) != pre {
		t.Fatalf("after undo = %q, want %q", got, pre)
	}
}

// The file changed between the edit being streamed and running: the CLI's original
// is "sneaky", the capture is "alpha". The capture is refused, and a Write, which
// has no format in its result, records nothing.
func TestClaudeCodeCaptureRefusedWhenFileChangedBeforeEdit(t *testing.T) {
	work := t.TempDir()
	target := filepath.Join(work, "a.txt")
	claudeWriteFile(t, target, "alpha\n")
	c, store := claudeTestClient(t, work)

	claudeDrive(t, c, func(_ *claudeCodeRun, feed func(map[string]any)) {
		feed(claudeToolUseEvent("toolu_w", "Write", map[string]any{"file_path": target, "content": "gamma\n"}, ""))
		claudeWriteFile(t, target, "sneaky\n")
		claudeWriteFile(t, target, "gamma\n")
		feed(claudeToolResultEvent("toolu_w", false, map[string]any{
			"type": "update", "filePath": target, "content": "gamma\n",
			"originalFile": "sneaky\n", "structuredPatch": []any{}, "userModified": false,
		}, ""))
	})
	if n := store.Len(); n != 0 {
		t.Fatalf("recorded %d snapshots from a stale capture: %+v", n, store.Snapshots())
	}
}

// The capture was taken after the write, so it holds the post-edit LF bytes. The
// CLI's original (LF) matches it after normalisation, but the edit leaves the
// content unchanged, so the capture cannot be told from the post-edit file. Nothing
// is recorded, rather than restoring LF over the file's CRLF.
func TestClaudeCodeCaptureAfterNoOpWriteIsRefused(t *testing.T) {
	work := t.TempDir()
	target := filepath.Join(work, "win.txt")
	claudeWriteFile(t, target, "one\r\n")
	c, store := claudeTestClient(t, work)

	claudeDrive(t, c, func(_ *claudeCodeRun, feed func(map[string]any)) {
		claudeWriteFile(t, target, "one\n") // the write lands before its tool_use is read
		feed(claudeToolUseEvent("toolu_w", "Write", map[string]any{"file_path": target, "content": "one\n"}, ""))
		feed(claudeToolResultEvent("toolu_w", false, map[string]any{
			"type": "update", "filePath": target, "content": "one\n",
			"originalFile": "one\n", "structuredPatch": []any{}, "userModified": false,
		}, ""))
	})
	if n := store.Len(); n != 0 {
		t.Fatalf("recorded %d snapshots for a no-op Write: %+v", n, store.Snapshots())
	}
}

// Batch: a Write rewrites CRLF as LF with the same text, then an Edit changes
// "two". The Edit's capture would hold the CRLF bytes, which match the Edit's
// original after normalisation, so the Edit must not capture: the Write is still
// pending when it streams. The Edit's undo then comes from its result, with the LF
// pre-image the file held when the Edit ran. Restoring CRLF would also undo the
// Write's line-ending change.
func TestClaudeCodeEditBehindPendingWriteDoesNotCaptureStaleBytes(t *testing.T) {
	work := t.TempDir()
	target := filepath.Join(work, "win.txt")
	claudeWriteFile(t, target, "one\r\ntwo\r\n")
	c, store := claudeTestClient(t, work)

	claudeDrive(t, c, func(_ *claudeCodeRun, feed func(map[string]any)) {
		feed(claudeToolUseEvent("toolu_w", "Write", map[string]any{"file_path": target, "content": "one\ntwo\n"}, ""))
		feed(claudeToolUseEvent("toolu_e", "Edit", map[string]any{"file_path": target, "old_string": "two", "new_string": "2"}, ""))
		claudeWriteFile(t, target, "one\n2\n") // both calls ran before either result is read
		feed(claudeToolResultEvent("toolu_w", false, map[string]any{
			"type": "update", "filePath": target, "content": "one\ntwo\n",
			"originalFile": "one\ntwo\n", "structuredPatch": []any{}, "userModified": false,
		}, ""))
		feed(claudeToolResultEvent("toolu_e", false, map[string]any{
			"filePath": target, "oldString": "two", "newString": "2", "originalFile": "one\ntwo\n",
		}, ""))
	})

	snaps := store.Snapshots()
	if len(snaps) != 1 || snaps[0].ToolCallID != "toolu_e" {
		t.Fatalf("snapshots = %+v, want only toolu_e", snaps)
	}
	if backup, _ := os.ReadFile(snaps[0].BackupPath); string(backup) != "one\ntwo\n" {
		t.Fatalf("backup = %q, want the LF pre-image %q (a CRLF capture would undo the Write too)", backup, "one\ntwo\n")
	}
}

// The result names a different file than the call's input. The capture of the
// input file (CRLF) matches the result's original (LF) after normalisation, and the
// reported file's disk matches the post-edit content. Restoring the captured bytes
// would write the input file's CRLF onto the reported file, so the capture is refused
// and the reported file's LF pre-image comes from its result.
func TestClaudeCodeCaptureForAnotherPathIsNotUsed(t *testing.T) {
	work := t.TempDir()
	input := filepath.Join(work, "input.txt")
	reported := filepath.Join(work, "reported.txt")
	claudeWriteFile(t, input, "one\r\n")
	claudeWriteFile(t, reported, "one\n")
	c, store := claudeTestClient(t, work)

	claudeDrive(t, c, func(_ *claudeCodeRun, feed func(map[string]any)) {
		feed(claudeToolUseEvent("toolu_e", "Edit", map[string]any{"file_path": input, "old_string": "one", "new_string": "two"}, ""))
		claudeWriteFile(t, reported, "two\n")
		feed(claudeToolResultEvent("toolu_e", false, map[string]any{
			"filePath": reported, "oldString": "one", "newString": "two", "originalFile": "one\n",
		}, ""))
	})
	snaps := store.Snapshots()
	if len(snaps) != 1 || snaps[0].OriginalPath != reported {
		t.Fatalf("snapshots = %+v, want one for %s", snaps, reported)
	}
	if backup, _ := os.ReadFile(snaps[0].BackupPath); string(backup) != "one\n" {
		t.Fatalf("backup = %q, want the reported file's LF pre-image %q", backup, "one\n")
	}
}

// An Edit whose new text adds CRLF to an LF file. With the pre-image captured
// exactly, the undo restores the original LF bytes. The result alone could not
// decide this (see TestClaudeCodeEditAddingCRLFRecordsNothing for that path).
func TestClaudeCodeEditAddingCRLFRestoresCapturedBytes(t *testing.T) {
	work := t.TempDir()
	target := filepath.Join(work, "lf.txt")
	pre := "one\ntwo\n"
	claudeWriteFile(t, target, pre)
	c, store := claudeTestClient(t, work)

	claudeDrive(t, c, func(_ *claudeCodeRun, feed func(map[string]any)) {
		feed(claudeToolUseEvent("toolu_e1", "Edit", map[string]any{"file_path": target, "old_string": "two", "new_string": "two\r\nthree"}, ""))
		claudeWriteFile(t, target, "one\ntwo\r\nthree\n")
		feed(claudeToolResultEvent("toolu_e1", false, map[string]any{
			"filePath": target, "oldString": "two", "newString": "two\r\nthree", "originalFile": pre,
		}, ""))
	})
	snaps := store.Snapshots()
	if len(snaps) != 1 {
		t.Fatalf("snapshots = %+v, want one", snaps)
	}
	if backup, _ := os.ReadFile(snaps[0].BackupPath); string(backup) != pre {
		t.Fatalf("backup = %q, want the exact pre-image %q", backup, pre)
	}
	if _, err := store.UndoByToolCallID("toolu_e1", 10); err != nil {
		t.Fatalf("undo Edit: %v", err)
	}
	if got, _ := os.ReadFile(target); string(got) != pre {
		t.Fatalf("after undo = %q, want %q", got, pre)
	}
}

// A capture is used only when no earlier pending call could have written the file.
func TestClaudeCodeCaptureRuleSkipsPossiblyStaleTargets(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	other := filepath.Join(dir, "b.txt")
	claudeWriteFile(t, path, "x\n")
	claudeWriteFile(t, other, "y\n")
	cases := []struct {
		name        string
		pendingName string
		pendingPath string
		want        bool
	}{
		{"no pending call", "", "", true},
		{"pending read-only tool", "Read", "", true},
		{"pending shell command", "Bash", "", false},
		{"pending edit of another file", "Edit", other, true},
		{"pending edit of the same file", "Edit", path, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cs := &claudeCodeCaptures{}
			if tc.pendingName != "" {
				cs.begin("pending", tc.pendingName, tc.pendingPath)
			}
			cs.begin("edit", "Edit", path)
			got := cs.finish("edit")
			if (got != nil) != tc.want {
				t.Fatalf("capture taken = %v, want %v", got != nil, tc.want)
			}
		})
	}
}

// Captures are bounded: a file over the per-file size limit, or one that would
// overflow the shared budget, is not captured.
func TestClaudeCodeCaptureBounds(t *testing.T) {
	dir := t.TempDir()
	big := filepath.Join(dir, "big.txt")
	claudeWriteFile(t, big, strings.Repeat("x", claudeCodeCaptureMaxFile+1))
	cs := &claudeCodeCaptures{}
	cs.begin("big", "Write", big)
	if got := cs.finish("big"); got != nil {
		t.Fatalf("captured a file over the size bound (%d bytes)", len(got.data))
	}

	small := filepath.Join(dir, "small.txt")
	claudeWriteFile(t, small, "x\n")
	full := &claudeCodeCaptures{held: claudeCodeCaptureBudget}
	full.begin("small", "Edit", small)
	if got := full.finish("small"); got != nil {
		t.Fatal("captured while the shared budget was full")
	}
}

// Every result releases its pending entry, and the run clears what is left when it
// ends, so an abandoned tool_use cannot hold bytes past its run.
func TestClaudeCodeCapturesClearWhenRunEnds(t *testing.T) {
	work := t.TempDir()
	target := filepath.Join(work, "a.txt")
	claudeWriteFile(t, target, "alpha\n")
	c, _ := claudeTestClient(t, work)

	run, _ := claudeDrive(t, c, func(_ *claudeCodeRun, feed func(map[string]any)) {
		feed(claudeToolUseEvent("toolu_b", "Bash", map[string]any{"command": "true"}, ""))
		feed(claudeToolUseEvent("toolu_e", "Edit", map[string]any{"file_path": target, "old_string": "alpha", "new_string": "beta"}, ""))
		// No result for either call: the run ends with both still pending.
	})
	if n := len(run.captures.pending); n != 0 || run.captures.held != 0 {
		t.Fatalf("after the run: pending = %d, held = %d, want 0 and 0", n, run.captures.held)
	}
}

// Captures are shared with the reader and must stay consistent under concurrent use.
func TestClaudeCodeCapturesAreSafeForConcurrentUse(t *testing.T) {
	cs := &claudeCodeCaptures{}
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 200 {
				id := fmt.Sprintf("%d-%d", g, j)
				cs.begin(id, "Bash", "")
				cs.finish(id)
			}
		}()
	}
	wg.Wait()
	if len(cs.pending) != 0 || cs.held != 0 {
		t.Fatalf("pending = %d, held = %d after all results, want 0 and 0", len(cs.pending), cs.held)
	}
}
