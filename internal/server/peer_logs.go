package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/u007/ocode/internal/debuglog"
	"github.com/u007/ocode/internal/paths"
	"github.com/u007/ocode/internal/redact"
)

// read_logs is served on the peer socket (OpTool) like open_tabs: it reads
// the browser console captured by handleClientLogs, the in-memory debug log,
// or a file in the ocode logs directory. It is read-only. Every line leaves
// this process redacted; a redaction failure returns an error, never raw text.
const (
	peerToolReadLogs = "read_logs"

	readLogsDefaultLimit = 100
	readLogsMaxLimit     = 500
	// readLogsTailBytes bounds how much of one file is read: its newest bytes.
	readLogsTailBytes = 256 << 10
	// readLogsLineMaxRunes clips one returned line.
	readLogsLineMaxRunes = 2000
	// readLogsResultMaxBytes is the result cap, the same 32 KB as the browser
	// peer tool's result (peerctl.MaxBrowserResultBytes).
	readLogsResultMaxBytes = 32 << 10
)

// readLogsArgs is the strict argument object. Every field is listed here, so
// an unknown key is refused by decodePulseArgs.
type readLogsArgs struct {
	Source    string `json:"source"`
	File      string `json:"file"`
	Search    string `json:"search"`
	Level     string `json:"level"`
	SessionID string `json:"session_id"`
	peerPage
}

// readLogsLine is one returned line, newest first. session is kept only to
// filter by session id and is never encoded.
type readLogsLine struct {
	Level   string `json:"level,omitempty"`
	Window  string `json:"window,omitempty"`
	Time    string `json:"time,omitempty"`
	Text    string `json:"text"`
	session string
}

type readLogsFile struct {
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	Modified string `json:"modified"`
}

type readLogsResult struct {
	Source    string         `json:"source"`
	File      string         `json:"file,omitempty"`
	Files     []readLogsFile `json:"files,omitempty"`
	Total     int            `json:"total"`
	Truncated bool           `json:"truncated,omitempty"`
	Lines     []readLogsLine `json:"lines"`
}

// peerReadLogs answers one read_logs call.
func peerReadLogs(raw json.RawMessage) (string, error) {
	var a readLogsArgs
	if err := decodePulseArgs(raw, &a); err != nil {
		return "", err
	}
	limit, offset, err := a.resolve(readLogsDefaultLimit, readLogsMaxLimit)
	if err != nil {
		return "", err
	}
	if a.File != "" && a.Source != "file" {
		return "", errors.New("file is only valid with source=file")
	}
	res := readLogsResult{Source: a.Source, File: a.File}

	var lines []readLogsLine
	switch a.Source {
	case "frontend":
		lines, err = readLogsFrontend()
	case "backend":
		lines, err = readLogsBackend()
	case "file":
		dir, derr := paths.LogsDir()
		if derr != nil {
			return "", derr
		}
		if a.File == "" {
			all, lerr := listLogFiles(dir)
			if lerr != nil {
				return "", lerr
			}
			res.Total = len(all)
			start := min(offset, len(all))
			end := min(start+limit, len(all))
			res.Files = all[start:end]
			return fitLogsResult(res)
		}
		lines, err = readLogFileTail(dir, a.File)
	default:
		return "", errors.New(`source must be "frontend", "backend" or "file"`)
	}
	if err != nil {
		return "", err
	}

	search := strings.ToLower(strings.TrimSpace(a.Search))
	level := strings.TrimSpace(a.Level)
	session := strings.TrimSpace(a.SessionID)
	filtered := make([]readLogsLine, 0, len(lines))
	for _, l := range lines {
		if logLineMatches(l, a.Source, search, level, session) {
			filtered = append(filtered, l)
		}
	}
	res.Total = len(filtered)
	start := min(offset, len(filtered))
	end := min(start+limit, len(filtered))
	res.Lines = filtered[start:end]
	return fitLogsResult(res)
}

// logLineMatches applies the level, search and session_id filters to a line
// that is already redacted. A file line has no parsed level, so level matches
// its text there.
func logLineMatches(l readLogsLine, source, search, level, session string) bool {
	if level != "" {
		if source == "file" {
			if !strings.Contains(strings.ToLower(l.Text), strings.ToLower(level)) {
				return false
			}
		} else if !strings.EqualFold(l.Level, level) {
			return false
		}
	}
	if search != "" && !strings.Contains(strings.ToLower(l.Text), search) {
		return false
	}
	if session != "" && l.session != session && !strings.Contains(l.Text, session) {
		return false
	}
	return true
}

// readLogsFrontend returns the captured browser console, newest first.
func readLogsFrontend() ([]readLogsLine, error) {
	entries := clientLogs.newestFirst()
	out := make([]readLogsLine, 0, len(entries))
	for _, e := range entries {
		text, err := redactLogText(e.Message)
		if err != nil {
			return nil, err
		}
		out = append(out, readLogsLine{
			Level:  e.Level,
			Window: e.Window,
			Time:   e.Time,
			Text:   clipLogRunes(text, readLogsLineMaxRunes),
		})
	}
	return out, nil
}

// readLogsBackend returns the in-memory debug log, newest first.
func readLogsBackend() ([]readLogsLine, error) {
	snap := debuglog.Log.Snapshot()
	out := make([]readLogsLine, 0, len(snap))
	for i := len(snap) - 1; i >= 0; i-- {
		e := snap[i]
		text, err := redactLogText(e.Message)
		if err != nil {
			return nil, err
		}
		out = append(out, readLogsLine{
			Level:   string(e.Kind),
			Text:    clipLogRunes(text, readLogsLineMaxRunes),
			session: e.SessionID,
		})
	}
	return out, nil
}

// listLogFiles lists the regular files directly in dir. A directory, a symlink
// or a device is not listed, so it can never be named by read_logs.
func listLogFiles(dir string) ([]readLogsFile, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	type listed struct {
		f  readLogsFile
		mt time.Time
	}
	var files []listed
	for _, de := range entries {
		if !de.Type().IsRegular() {
			continue
		}
		info, err := de.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		files = append(files, listed{
			f: readLogsFile{
				Name:     de.Name(),
				Size:     info.Size(),
				Modified: info.ModTime().UTC().Format(time.RFC3339),
			},
			mt: info.ModTime(),
		})
	}
	// Newest first, so the active log is at the top of a page.
	sort.Slice(files, func(i, j int) bool {
		if !files[i].mt.Equal(files[j].mt) {
			return files[i].mt.After(files[j].mt)
		}
		return files[i].f.Name < files[j].f.Name
	})
	out := make([]readLogsFile, len(files))
	for i := range files {
		out[i] = files[i].f
	}
	return out, nil
}

// readLogFileTail reads the newest readLogsTailBytes of one file in dir, newest
// line first. name must exactly match a listed regular file, so a path, a
// traversal or a symlink is refused before any open. The file is checked again
// after open: if the name now points somewhere else, the read is refused.
func readLogFileTail(dir, name string) ([]readLogsLine, error) {
	listed, err := listLogFiles(dir)
	if err != nil {
		return nil, err
	}
	known := false
	for _, f := range listed {
		if f.Name == name {
			known = true
			break
		}
	}
	if !known {
		return nil, fmt.Errorf("no such log file: %q (list them with source=file and no file)", name)
	}

	path := filepath.Join(dir, name)
	li, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !li.Mode().IsRegular() {
		return nil, fmt.Errorf("log file %q is not a regular file", name)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(li, fi) || !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("log file %q changed while it was opened; try again", name)
	}

	var start int64
	if fi.Size() > readLogsTailBytes {
		start = fi.Size() - readLogsTailBytes
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(f, readLogsTailBytes))
	if err != nil {
		return nil, err
	}
	if start > 0 {
		// The first bytes may be the end of a line that began before the window.
		i := bytes.IndexByte(data, '\n')
		if i < 0 {
			return nil, nil
		}
		data = data[i+1:]
	}

	// Redact the whole tail before splitting, so a multi-line secret (a PEM
	// block) is matched as one piece, not cut at a newline.
	text, err := redactLogText(string(data))
	if err != nil {
		return nil, err
	}
	raw := strings.Split(text, "\n")
	out := make([]readLogsLine, 0, len(raw))
	for i := len(raw) - 1; i >= 0; i-- {
		line := strings.TrimRight(raw[i], "\r")
		if line == "" {
			continue
		}
		out = append(out, readLogsLine{Text: clipLogRunes(line, readLogsLineMaxRunes)})
	}
	return out, nil
}

// redactLogText masks every secret span in text with [REDACTED:<kind>]. It is
// the secrets-only pass (no PII categories). DetectSecrets does not return an
// error, so a panic inside it is the only failure this can see. That failure
// returns an error and never the raw text.
func redactLogText(text string) (out string, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = "", fmt.Errorf("redaction failed, log line withheld: %v", r)
		}
	}()
	spans := redact.DetectSecrets(text, nil, redact.DetectOpts{})
	return renderLogRedaction(text, spans), nil
}

// renderLogRedaction replaces the union of all spans with one marker each.
// Overlapping spans are merged, not skipped: skipping the later one would leave
// the tail of a secret visible.
func renderLogRedaction(text string, spans []redact.Span) string {
	if len(spans) == 0 {
		return text
	}
	sorted := make([]redact.Span, 0, len(spans))
	for _, s := range spans {
		if s.Start < 0 {
			s.Start = 0
		}
		if s.End > len(text) {
			s.End = len(text)
		}
		if s.Start < s.End {
			sorted = append(sorted, s)
		}
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Start < sorted[j].Start })
	merged := make([]redact.Span, 0, len(sorted))
	for _, s := range sorted {
		if n := len(merged); n > 0 && s.Start <= merged[n-1].End {
			if s.End > merged[n-1].End {
				merged[n-1].End = s.End
			}
			continue
		}
		merged = append(merged, s)
	}
	var b strings.Builder
	cursor := 0
	for _, m := range merged {
		b.WriteString(text[cursor:m.Start])
		fmt.Fprintf(&b, "[REDACTED:%s]", m.Kind)
		cursor = m.End
	}
	b.WriteString(text[cursor:])
	return b.String()
}

// fitLogsResult encodes res within readLogsResultMaxBytes (about). Lines are
// dropped from the end, the oldest, and Truncated says so.
func fitLogsResult(res readLogsResult) (string, error) {
	if res.Lines == nil {
		res.Lines = []readLogsLine{}
	}
	base := res
	base.Lines = []readLogsLine{}
	base.Files = nil
	bb, err := json.Marshal(base)
	if err != nil {
		return "", err
	}
	budget := readLogsResultMaxBytes - len(bb)

	// A listing carries files, a read carries lines; each list is cut from its end.
	keepFiles := 0
	for i, f := range res.Files {
		fb, err := json.Marshal(f)
		if err != nil {
			return "", err
		}
		if budget-len(fb)-1 < 0 {
			break
		}
		budget -= len(fb) + 1
		keepFiles = i + 1
	}
	if keepFiles < len(res.Files) {
		res.Files = res.Files[:keepFiles]
		res.Truncated = true
	}

	keepLines := 0
	for i, l := range res.Lines {
		lb, err := json.Marshal(l)
		if err != nil {
			return "", err
		}
		if budget-len(lb)-1 < 0 {
			break
		}
		budget -= len(lb) + 1
		keepLines = i + 1
	}
	if keepLines < len(res.Lines) {
		res.Lines = res.Lines[:keepLines]
		res.Truncated = true
	}
	b, err := json.Marshal(res)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
