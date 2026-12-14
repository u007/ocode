package mcpcli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// read_logs is a read-only tool: the app's browser console, its debug log, or
// a file in the ocode logs directory. It is not a resolver, so it stays listed
// when the resolver tools are hidden. The app does the reading and the
// redaction (internal/server/peer_logs.go); this side checks the arguments and
// forwards them through the OpTool path, to the first tool host that answers.
const (
	readLogsDefaultLimit = 100
	readLogsMaxLimit     = 500
)

func readLogsToolSpec() toolSpec {
	return toolSpec{
		name: "read_logs",
		description: "Read recent logs from the running ocode app, newest first, with secrets redacted. " +
			"source=frontend is the browser console captured from open ocode windows; " +
			"source=backend is the app's in-memory debug log; " +
			"source=file reads one log file from the ocode logs directory (omit file to list the files, then pass one name). " +
			"Filter with search, level and session_id. Paginated.",
		schema: objectSchema(map[string]any{
			"source": map[string]any{
				"type":        "string",
				"enum":        []string{"frontend", "backend", "file"},
				"description": "Which log to read",
			},
			"file":       stringSchema("With source=file only: a file name from the listing (omit to list the files)"),
			"search":     stringSchema("Only lines containing this text (case-insensitive)"),
			"level":      stringSchema("Only this level: frontend debug, info, log, warn or error; backend kind such as ERROR; with source=file, lines containing this word"),
			"session_id": stringSchema("Only lines that mention this session id"),
			"limit":      intSchema("How many to return (1-500, default 100)"),
			"offset":     intSchema("How many to skip, default 0"),
		}, "source"),
		run: runReadLogs,
	}
}

func runReadLogs(s *mcpServer, ctx context.Context, args json.RawMessage) (string, error) {
	var a struct {
		Source    string `json:"source"`
		File      string `json:"file,omitempty"`
		Search    string `json:"search,omitempty"`
		Level     string `json:"level,omitempty"`
		SessionID string `json:"session_id,omitempty"`
		peerPage
	}
	if err := decodeToolArgs(args, &a); err != nil {
		return "", err
	}
	if _, _, err := a.bounds(readLogsDefaultLimit, readLogsMaxLimit); err != nil {
		return "", err
	}
	switch a.Source {
	case "frontend", "backend", "file":
	default:
		return "", fmt.Errorf(`source must be "frontend", "backend" or "file", got %q`, a.Source)
	}
	if a.File != "" && a.Source != "file" {
		return "", errors.New("file is only valid with source=file")
	}
	// No session id: the first tool host answers, like open_tabs. Each app
	// process keeps its own console ring and debug log.
	return s.callTool(ctx, "", false, "read_logs", a)
}
