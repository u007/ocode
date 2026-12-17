package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/u007/ocode/internal/changes"
)

// Claude Code runs Edit, Write and NotebookEdit inside its own CLI. Its stream
// reports each successful file write in the user event's tool_use_result, which
// carries the file's original content. These helpers turn that into the same
// undo snapshot an ocode write tool leaves, so the Changes tab can undo it.

// claudeCodeIsFileEdit reports whether a Claude Code tool writes one file whose
// original content its tool result carries.
func claudeCodeIsFileEdit(name string) bool {
	switch name {
	case "Edit", "Write", "NotebookEdit":
		return true
	}
	return false
}

// claudeCodeToolName maps a Claude Code tool name to ocode's name for it. A
// NotebookEdit is an edit of a file, so it counts as "edit" for the advisor.
func claudeCodeToolName(name string) string {
	if name == "NotebookEdit" {
		return "edit"
	}
	return strings.ToLower(name)
}

// claudeCodeReportedPath returns the file path a file-edit tool result reports.
// NotebookEdit names it notebook_path; Edit and Write name it filePath.
func claudeCodeReportedPath(name string, result map[string]any) string {
	key := "filePath"
	if name == "NotebookEdit" {
		key = "notebook_path"
	}
	p, _ := result[key].(string)
	return p
}

// claudeCodeInputPath returns the file a file-edit tool call names in its input.
// It is the fallback when a result does not report the path.
func claudeCodeInputPath(name string, input map[string]any) string {
	key := "file_path"
	if name == "NotebookEdit" {
		key = "notebook_path"
	}
	p, _ := input[key].(string)
	return p
}

// claudeCodeResolvePath maps a path Claude Code reports to the spelling the stat
// recorder and the snapshot store use: absolute, under workDir. A relative path is
// joined onto workDir. A path under workDir's symlink-resolved form is folded back
// to workDir, because on macOS /var is /private/var and the CLI may report either.
// shortcut: only the workDir prefix is folded. A file reached through some other
// symlink keeps the spelling the CLI reported.
func claudeCodeResolvePath(workDir, p string) string {
	return claudeCodeResolveFrom(workDir, workDir, p)
}

// claudeCodeResolveFrom is claudeCodeResolvePath with the directory a relative
// path is joined onto split from the containment root. base is the claude CLI's
// run directory (the chat folder when one is set); workDir stays the root that
// the fold and the change recorder use. An empty base falls back to workDir.
func claudeCodeResolveFrom(workDir, base, p string) string {
	if p == "" {
		return ""
	}
	if !filepath.IsAbs(p) {
		if base == "" {
			base = workDir
		}
		if base == "" {
			return ""
		}
		p = filepath.Join(base, p)
	}
	p = filepath.Clean(p)
	if workDir == "" {
		return p
	}
	real, err := filepath.EvalSymlinks(workDir)
	if err != nil {
		emitDebug("CLAUDE-CODE", fmt.Sprintf("resolve project dir %s: %v", workDir, err))
		return p
	}
	if rest, ok := strings.CutPrefix(p, real+string(filepath.Separator)); ok && real != workDir {
		return filepath.Join(workDir, rest)
	}
	return p
}

// claudeCodePreImage returns the content a file held before one Claude Code file
// edit, read from its tool result. newFile marks a file the edit created, which
// has no pre-image. reason is non-empty when the result cannot be trusted as a
// pre-image; the caller then records nothing.
func claudeCodePreImage(name string, result map[string]any) (pre string, newFile bool, reason string) {
	if typ, _ := result["type"].(string); name == "Write" && typ == "create" {
		return "", true, ""
	}
	pre, reason = claudeCodeOriginal(name, result)
	if reason != "" {
		return "", false, reason
	}
	// The CLI decodes the file as UTF-8, so bytes it could not decode came out as
	// U+FFFD. Restoring that would write different bytes than the file held.
	if strings.ContainsRune(pre, '�') {
		return "", false, "pre-image is not valid UTF-8 (lossy decode)"
	}
	return pre, false, ""
}

// claudeCodeOriginal returns the original file content a file-edit result
// reports: originalFile for Edit and Write, original_file for NotebookEdit. reason
// is non-empty when the result does not carry one.
func claudeCodeOriginal(name string, result map[string]any) (orig, reason string) {
	field := "originalFile"
	if name == "NotebookEdit" {
		field = "original_file"
		// A NotebookEdit can fail with is_error false; its error is then in the result.
		if e, _ := result["error"].(string); e != "" {
			return "", "notebook edit reported an error: " + e
		}
	}
	orig, ok := result[field].(string)
	if !ok {
		return "", field + " is missing or null on a non-create edit"
	}
	return orig, ""
}

// claudeCodeBOM is the UTF-8 byte order mark the CLI's text pre-image drops.
const claudeCodeBOM = "\xEF\xBB\xBF"

// claudeCodeNormalize folds file text to the form the CLI's pre-image uses: no
// leading BOM and LF line endings. Disk content and the reported post-edit content
// are compared in this form.
func claudeCodeNormalize(s string) string {
	return strings.ReplaceAll(strings.TrimPrefix(s, claudeCodeBOM), "\r\n", "\n")
}

// claudeCodeExpectedPost returns the whole-file content the reported edit leaves
// on disk, derived from the result alone. pre is the result's original file. An
// Edit replaces oldString once, or every occurrence under replaceAll; a Write's
// content is the file. reason is non-empty when the result does not determine the
// content.
func claudeCodeExpectedPost(name string, result map[string]any, pre string) (post, reason string) {
	switch name {
	case "Write":
		content, ok := result["content"].(string)
		if !ok {
			return "", "the written content is missing from the result"
		}
		return content, ""
	case "Edit":
		oldStr, _ := result["oldString"].(string)
		newStr, _ := result["newString"].(string)
		if oldStr == "" {
			return "", "oldString is missing from the result"
		}
		if !strings.Contains(pre, oldStr) {
			return "", "oldString is not in the original file"
		}
		n := 1
		if all, _ := result["replaceAll"].(bool); all {
			n = -1
		}
		return strings.Replace(pre, oldStr, newStr, n), ""
	case "NotebookEdit":
		// updated_file is the notebook after the edit (the CLI reads it beside
		// original_file). The disk must equal it before any undo is recorded, so a
		// field that means something else fails closed.
		post, ok := result["updated_file"].(string)
		if !ok {
			return "", "updated_file is missing from the result, so the post-edit notebook is not determined"
		}
		return post, ""
	}
	return "", name + " result does not determine the post-edit file"
}

// claudeCodeOriginalFormat reads the line endings and BOM the file had before one
// Edit, from the post-edit bytes on disk. The CLI's pre-image is LF-normalised and
// BOM-less, so the format must come from bytes the edit did not write. An Edit
// whose own text carries CR or a BOM changes the format, so its original is not
// determined. A Write replaces the whole file, and its result does not show what
// the file held before. reason is non-empty when the format is not determined, and
// the caller then records no snapshot.
func claudeCodeOriginalFormat(name string, result map[string]any, onDisk []byte) (crlf, bom bool, reason string) {
	if name != "Edit" {
		return false, false, name + " replaces the whole file, so its original line endings and BOM are not in the result"
	}
	oldStr, _ := result["oldString"].(string)
	newStr, _ := result["newString"].(string)
	if strings.ContainsAny(oldStr+newStr, "\r\uFEFF") {
		return false, false, "the edit's own text changes CR or BOM bytes"
	}
	text := string(onDisk)
	bom = strings.HasPrefix(text, claudeCodeBOM)
	body := strings.TrimPrefix(text, claudeCodeBOM)
	crlfN := strings.Count(body, "\r\n")
	lfN := strings.Count(body, "\n") - crlfN
	loneCR := strings.Count(body, "\r") - crlfN
	switch {
	case loneCR > 0:
		return false, false, "the file holds a bare CR"
	case crlfN > 0 && lfN > 0:
		return false, false, "the file mixes CRLF and LF line endings"
	}
	return crlfN > 0, bom, ""
}

// claudeCodeRestoreFormat re-applies the line endings and BOM that
// claudeCodeOriginalFormat read from the file before the edit onto the LF,
// BOM-less pre-image.
func claudeCodeRestoreFormat(pre string, crlf, bom bool) []byte {
	out := strings.ReplaceAll(pre, "\r\n", "\n")
	if crlf {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	if bom {
		out = claudeCodeBOM + strings.TrimPrefix(out, claudeCodeBOM)
	}
	return []byte(out)
}

// recordClaudeCodeFileEdit records the undo snapshot of one successful top-level
// Claude Code file edit. The CLI has already written the file, and a later edit to
// the same file may have landed too. So a snapshot is recorded only when the disk
// holds exactly the content this result reports. Every check runs before the
// backup is written, so a skip leaves nothing journaled. Otherwise the result
// records nothing and says why in the debug log. Side queries never reach here.
func (c *GenericClient) recordClaudeCodeFileEdit(run *claudeCodeRun, name, toolUseID string, result map[string]any, capture *claudeCodeCapture) {
	store := c.SnapshotStore
	if store == nil || c.claudeSideQuery {
		return
	}
	reported := claudeCodeReportedPath(name, result)
	if reported == "" {
		reported = claudeCodeInputPath(name, run.toolInputs[toolUseID])
	}
	path := claudeCodeResolveFrom(c.WorkDir, c.claudeRunDir(), reported)
	if path == "" {
		emitDebug("CLAUDE-CODE", fmt.Sprintf("undo snapshot skipped for %s %s: no file path in the result", name, toolUseID))
		return
	}
	onDisk, err := os.ReadFile(path)
	if err != nil {
		emitDebug("CLAUDE-CODE", fmt.Sprintf("undo snapshot skipped for %s: read after edit: %v", path, err))
		return
	}
	undo, reason := claudeCodeUndoFor(name, path, result, capture, onDisk)
	if reason != "" {
		emitDebug("CLAUDE-CODE", fmt.Sprintf("undo snapshot skipped for %s: %s", path, reason))
		return
	}
	if err := store.BackupPreImage(path, toolUseID, undo.data, undo.newFile); err != nil {
		emitDebug("CLAUDE-CODE", fmt.Sprintf("undo snapshot for %s: %v", path, err))
		return
	}
	store.RegisterVerifiedWrite(path, toolUseID, onDisk)
}

// claudeCodeUndo is one verified undo: the exact bytes the file held before the
// edit, or newFile when the edit created the file (the undo deletes it).
type claudeCodeUndo struct {
	data    []byte
	newFile bool
}

// claudeCodeUndoFor returns the verified undo for one successful file edit. A
// captured pre-image is used when it verifies, because it holds the file's exact
// bytes. Otherwise the result alone must prove the undo, as it did before captures.
func claudeCodeUndoFor(name, path string, result map[string]any, capture *claudeCodeCapture, onDisk []byte) (claudeCodeUndo, string) {
	if capture != nil {
		undo, reason := claudeCodeCapturedUndo(name, path, result, capture, onDisk)
		if reason == "" {
			return undo, ""
		}
		emitDebug("CLAUDE-CODE", fmt.Sprintf("captured pre-image not used for %s: %s", path, reason))
	}
	return claudeCodeResultUndo(name, result, onDisk)
}

// claudeCodeCapturedUndo proves an undo from a capture taken when the tool_use
// streamed, before the CLI ran the edit. The capture is the exact pre-image when
// the CLI's original content for this edit equals it after normalisation: a
// change between the capture and the edit fails that comparison. An edit that
// leaves the content unchanged is refused, because a capture taken after the
// write would then match the original text while holding the post-edit bytes.
// The Edit line-ending check is not needed here: the raw bytes are exact, and the
// disk-versus-result comparison below still has to hold.
func claudeCodeCapturedUndo(name, path string, result map[string]any, capture *claudeCodeCapture, onDisk []byte) (claudeCodeUndo, string) {
	if capture.path != path {
		return claudeCodeUndo{}, "the capture was taken for " + capture.path
	}
	if typ, _ := result["type"].(string); name == "Write" && typ == "create" {
		// A file that did not exist has no capture; a created file is undone from its result.
		return claudeCodeUndo{}, "the result reports a new file, but the file existed before the edit"
	}
	orig, reason := claudeCodeOriginal(name, result)
	if reason != "" {
		return claudeCodeUndo{}, reason
	}
	captured := claudeCodeNormalize(string(capture.data))
	if captured != claudeCodeNormalize(orig) {
		return claudeCodeUndo{}, "the file changed between the edit being streamed and running"
	}
	expected, reason := claudeCodeExpectedPost(name, result, orig)
	if reason != "" {
		return claudeCodeUndo{}, reason
	}
	if claudeCodeNormalize(expected) == captured {
		return claudeCodeUndo{}, "the edit leaves the content unchanged, so the capture cannot be told from the post-edit file"
	}
	if reason := claudeCodeCheckPost(expected, onDisk); reason != "" {
		return claudeCodeUndo{}, reason
	}
	return claudeCodeUndo{data: capture.data}, ""
}

// claudeCodeResultUndo derives the undo from the result alone. An Edit's line
// endings and BOM come from the post-edit bytes on disk, the only place they
// survive. Write and NotebookEdit replace the whole file, so their original format
// is not in the result: they record an undo only when the file was created.
func claudeCodeResultUndo(name string, result map[string]any, onDisk []byte) (claudeCodeUndo, string) {
	pre, newFile, reason := claudeCodePreImage(name, result)
	if reason != "" {
		return claudeCodeUndo{}, reason
	}
	expected, reason := claudeCodeExpectedPost(name, result, pre)
	if reason != "" {
		return claudeCodeUndo{}, reason
	}
	if reason := claudeCodeCheckPost(expected, onDisk); reason != "" {
		return claudeCodeUndo{}, reason
	}
	if newFile {
		return claudeCodeUndo{newFile: true}, ""
	}
	crlf, bom, why := claudeCodeOriginalFormat(name, result, onDisk)
	if why != "" {
		return claudeCodeUndo{}, "original format not determined: " + why
	}
	return claudeCodeUndo{data: claudeCodeRestoreFormat(pre, crlf, bom)}, ""
}

// claudeCodeCheckPost reports why the disk is not the post-edit content the
// result reports, or "" when it is. A later change to the file lands here too.
func claudeCodeCheckPost(expected string, onDisk []byte) string {
	if claudeCodeNormalize(string(onDisk)) != claudeCodeNormalize(expected) {
		return "the file on disk is not the content this edit reports, so a later change may have landed"
	}
	return ""
}

// claudeCodeCaptureMaxFile bounds the size of one captured file. A result cannot
// carry a larger original through the stream reader's line cap anyway.
const claudeCodeCaptureMaxFile = 4 << 20

// claudeCodeCaptureBudget bounds the bytes all pending captures hold together.
const claudeCodeCaptureBudget = 32 << 20

// claudeCodeReadOnlyTools never write a file, so a pending call of one of them
// cannot make a capture stale. Every other tool is treated as a possible writer.
var claudeCodeReadOnlyTools = map[string]bool{
	"Read": true, "Grep": true, "Glob": true, "LS": true, "WebFetch": true, "WebSearch": true,
}

// claudeCodeCapture is the raw bytes of one file edit's target as the edit was
// streamed, before the CLI ran it.
type claudeCodeCapture struct {
	path string
	data []byte
}

// claudeCodePendingCall is one tool_use whose tool_result has not arrived. path
// is the resolved target of a file edit, "" for any other tool.
type claudeCodePendingCall struct {
	name    string
	path    string
	capture *claudeCodeCapture
}

// claudeCodeCaptures holds the captures of the calls the CLI has been asked to
// run. An entry lives from its tool_use to its tool_result, and the run clears
// what is left when it ends. It is safe for concurrent use.
type claudeCodeCaptures struct {
	mu      sync.Mutex
	pending map[string]*claudeCodePendingCall
	held    int64 // bytes held by the captures in pending
}

// begin records a tool_use the CLI is about to run. A file edit captures its
// target only when no pending call could have written that file first: a call
// on the same path, or any call outside claudeCodeReadOnlyTools that has no path
// of its own. Otherwise the CLI may run the edit after an earlier write, and the
// capture would hold bytes that are not the edit's pre-image.
func (cs *claudeCodeCaptures) begin(id, name, path string) {
	if id == "" {
		return
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.pending == nil {
		cs.pending = map[string]*claudeCodePendingCall{}
	}
	call := &claudeCodePendingCall{name: name, path: path}
	if path != "" && cs.captureAllowed(path) {
		call.capture = cs.read(path)
	}
	cs.pending[id] = call
}

// captureAllowed reports whether no pending call can have written path before
// the edit being streamed runs. Caller holds cs.mu.
func (cs *claudeCodeCaptures) captureAllowed(path string) bool {
	for _, call := range cs.pending {
		if call.path == path {
			return false
		}
		if call.path == "" && !claudeCodeReadOnlyTools[call.name] {
			return false
		}
	}
	return true
}

// read takes the raw bytes of path. A missing file, a file over the size bound, or
// one that would push the held bytes past the budget is not captured, and the
// edit then records through its result alone. Caller holds cs.mu.
func (cs *claudeCodeCaptures) read(path string) *claudeCodeCapture {
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		emitDebug("CLAUDE-CODE", fmt.Sprintf("pre-image not captured for %s: stat: %v", path, err))
		return nil
	}
	if !info.Mode().IsRegular() || info.Size() > claudeCodeCaptureMaxFile || cs.held+info.Size() > claudeCodeCaptureBudget {
		emitDebug("CLAUDE-CODE", fmt.Sprintf("pre-image not captured for %s: too large or not a regular file", path))
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		emitDebug("CLAUDE-CODE", fmt.Sprintf("pre-image not captured for %s: read: %v", path, err))
		return nil
	}
	if int64(len(data)) > claudeCodeCaptureMaxFile || cs.held+int64(len(data)) > claudeCodeCaptureBudget {
		emitDebug("CLAUDE-CODE", fmt.Sprintf("pre-image not captured for %s: the file grew past the capture bounds", path))
		return nil
	}
	cs.held += int64(len(data))
	return &claudeCodeCapture{path: path, data: data}
}

// finish releases the pending call id, whatever its result was, and returns its
// capture (nil when none was taken). A result with no pending entry returns nil.
func (cs *claudeCodeCaptures) finish(id string) *claudeCodeCapture {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	call, ok := cs.pending[id]
	if !ok {
		return nil
	}
	delete(cs.pending, id)
	if call.capture != nil {
		cs.held -= int64(len(call.capture.data))
	}
	return call.capture
}

// clear drops every pending call and its capture. The run calls it when it ends.
func (cs *claudeCodeCaptures) clear() {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	cs.pending = nil
	cs.held = 0
}

// beginClaudeCodeCall records a tool_use the CLI streamed, before the CLI runs it.
func (c *GenericClient) beginClaudeCodeCall(run *claudeCodeRun, id, name string, input map[string]any) {
	path := ""
	if claudeCodeIsFileEdit(name) {
		path = claudeCodeResolveFrom(c.WorkDir, c.claudeRunDir(), claudeCodeInputPath(name, input))
	}
	run.captures.begin(id, name, path)
}

// claudeCodeExecutedCall builds the display and counting record of one Claude
// Code tool call. Arguments are the tool input as JSON. A file-edit call also
// carries its resolved path as file_path, so the advisor's path parsing sees it
// for NotebookEdit too.
func claudeCodeExecutedCall(workDir, runDir, id, name string, input map[string]any) ToolCall {
	args := input
	if claudeCodeIsFileEdit(name) {
		args = make(map[string]any, len(input)+1)
		for k, v := range input {
			args[k] = v
		}
		if p := claudeCodeResolveFrom(workDir, runDir, claudeCodeInputPath(name, input)); p != "" {
			args["file_path"] = p
		}
	}
	raw, err := json.Marshal(args)
	if err != nil {
		emitDebug("CLAUDE-CODE", fmt.Sprintf("encode %s arguments: %v", name, err))
		raw = []byte("{}")
	}
	tc := ToolCall{ID: id, Type: "function"}
	tc.Function.Name = claudeCodeToolName(name)
	tc.Function.Arguments = string(raw)
	return tc
}

// claudeCodeUntrackedTouches drops the touches the snapshot store already tracks.
// A file whose content is still the post-write state of a Claude Code edit is that
// edit's echo, not a new external change. It keeps the echo out of the external
// watermark, the bash rows and the touch cap.
func (c *GenericClient) claudeCodeUntrackedTouches(touches []changes.BashTouch) []changes.BashTouch {
	store := c.SnapshotStore
	if store == nil {
		return touches
	}
	kept := make([]changes.BashTouch, 0, len(touches))
	for _, t := range touches {
		if !store.TrackedWriteCurrent(t.Path) {
			kept = append(kept, t)
		}
	}
	return kept
}

// claudeCodeCall is one tool call the CLI ran within a segment. sub marks a call a
// sub-agent made, which is counted once it is seen. A top-level call is counted
// only when its result came back successful.
type claudeCodeCall struct {
	call ToolCall
	sub  bool
	ok   bool
}

// noteExecuted records a tool call the CLI ran, once per tool_use id.
func (s *claudeCodeSegment) noteExecuted(call ToolCall, sub bool) {
	if _, seen := s.executedRow[call.ID]; seen {
		return
	}
	s.executedRow[call.ID] = len(s.executed)
	s.executed = append(s.executed, claudeCodeCall{call: call, sub: sub})
}

// noteResult marks the top-level call with id as successfully run. A result whose
// call is not in this segment (a parked run) is not counted.
func (s *claudeCodeSegment) noteResult(id string, ok bool) {
	if !ok {
		return
	}
	if i, seen := s.executedRow[id]; seen {
		s.executed[i].ok = true
	}
}

// ranCalls returns the calls this segment counts as executed, in stream order.
func (s *claudeCodeSegment) ranCalls() []ToolCall {
	var out []ToolCall
	for _, c := range s.executed {
		if c.sub || c.ok {
			out = append(out, c.call)
		}
	}
	return out
}
