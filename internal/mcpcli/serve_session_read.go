package mcpcli

import (
	"context"
	"encoding/json"
	"strings"
)

// Read-only project and session tools: a session's todo plan and changed files,
// the language servers and their diagnostics, a project's files, and git read
// commands. Each is forwarded through the OpTool path to the app, which checks
// the scope and does the reading (internal/server/peer_tools_read.go). None is a
// resolver, and none is in cloudRelayScopes: the relay is an explicit allowlist.
//
// The argument struct lists every field any of these tools takes. decodeToolArgs
// refuses an unknown key here, and the app refuses a key a tool does not take.
type sessionReadArgs struct {
	SessionID string `json:"session_id,omitempty"`
	Project   string `json:"project,omitempty"`
	Path      string `json:"path,omitempty"`
	Commit    string `json:"commit,omitempty"`
	Staged    bool   `json:"staged,omitempty"`
	peerPage
}

// runSessionRead returns the run function for one read tool. A session_id is
// used only to route the call to the app that owns the session.
func runSessionRead(tool string) func(*mcpServer, context.Context, json.RawMessage) (string, error) {
	return func(s *mcpServer, ctx context.Context, args json.RawMessage) (string, error) {
		var a sessionReadArgs
		if err := decodeToolArgs(args, &a); err != nil {
			return "", err
		}
		return s.callTool(ctx, strings.TrimSpace(a.SessionID), false, tool, a)
	}
}

func sessionReadToolSpecs() []toolSpec {
	sessionOrProject := " Give session_id or project, not both."
	return []toolSpec{
		{
			name:        "session_todo",
			description: "The full persistent todo plan of a session: every item with its id, text, state, deps, blocked flag and run link, plus the done and total counts and the current item. A session without a plan returns an empty list.",
			schema:      objectSchema(map[string]any{"session_id": stringSchema("Session id, live or stored")}, "session_id"),
			run:         runSessionRead("session_todo"),
		},
		{
			name:        "session_changes",
			description: "The files a session added or edited, sorted by path (paginated). With path, returns the unified diff of that one file against the session's first backup instead. The file must be in the change list and inside the project.",
			schema: objectSchema(map[string]any{
				"session_id": stringSchema("Session id, live or stored"),
				"path":       stringSchema("A changed file: absolute, or relative to the project. Given: the diff of that file, and limit/offset are ignored"),
				"limit":      intSchema("How many to return (1-200, default 50)"),
				"offset":     intSchema("How many to skip, default 0"),
			}, "session_id"),
			run: runSessionRead("session_changes"),
		},
		{
			name:        "lsp_status",
			description: "The language servers of a registered project (or of every registered project when project is omitted): command, language, root, state and diagnostic counts. Never starts a server.",
			schema:      objectSchema(map[string]any{"project": stringSchema("A registered project root")}),
			run:         runSessionRead("lsp_status"),
		},
		{
			name:        "lsp_diagnostics",
			description: "The diagnostics of one file, with the state of the project's language servers. A file has diagnostics only once its language server has it open, so an empty list is not proof of no problems: read servers first." + sessionOrProject,
			schema: objectSchema(map[string]any{
				"session_id": stringSchema("Session id, live or stored"),
				"project":    stringSchema("A registered project root"),
				"path":       stringSchema("The file, absolute or relative to the project"),
			}, "path"),
			run: runSessionRead("lsp_diagnostics"),
		},
		{
			name:        "list_files",
			description: "The entries of one directory of a session's or registered project's tree, sorted by name (paginated). Symlinks are listed as symlinks and not followed. .git and .velo are left out. Nothing outside the project and its extra allowed directories is listed." + sessionOrProject,
			schema: objectSchema(map[string]any{
				"session_id": stringSchema("Session id, live or stored"),
				"project":    stringSchema("A registered project root"),
				"path":       stringSchema("A directory, relative to the project (default: the project root)"),
				"limit":      intSchema("How many to return (1-500, default 200)"),
				"offset":     intSchema("How many to skip, default 0"),
			}),
			run: runSessionRead("list_files"),
		},
		{
			name:        "read_file",
			description: "A line-numbered window of one text file, capped at 256 KB. Secrets are redacted. Refuses binary files, non-regular files, files over 8 MiB, symlinks that leave the project, and .git or .velo paths. Use offset and limit (lines) to page." + sessionOrProject,
			schema: objectSchema(map[string]any{
				"session_id": stringSchema("Session id, live or stored"),
				"project":    stringSchema("A registered project root"),
				"path":       stringSchema("The file, absolute or relative to the project"),
				"limit":      intSchema("How many lines to return (1-5000, default 2000)"),
				"offset":     intSchema("How many lines to skip, default 0"),
			}, "path"),
			run: runSessionRead("read_file"),
		},
		{
			name:        "git_status",
			description: "The git status of a registered project: branch, staged and changed files. A project that is not a repository is an error.",
			schema:      objectSchema(map[string]any{"project": stringSchema("A registered project root")}, "project"),
			run:         runSessionRead("git_status"),
		},
		{
			name:        "git_diff",
			description: "The git diff of a registered project: the index when staged is true, otherwise the working tree with untracked files. Secrets are redacted; the result is capped at 256 KB.",
			schema: objectSchema(map[string]any{
				"project": stringSchema("A registered project root"),
				"path":    stringSchema("Only this repository-relative path"),
				"staged":  map[string]any{"type": "boolean", "description": "Diff the index instead of the working tree"},
			}, "project"),
			run: runSessionRead("git_diff"),
		},
		{
			name:        "git_log",
			description: "The commit history of a registered project, newest first (paginated). With path, only commits that touch that path. Read-only.",
			schema: objectSchema(map[string]any{
				"project": stringSchema("A registered project root"),
				"path":    stringSchema("Only commits that touch this repository-relative path"),
				"limit":   intSchema("How many commits to return (1-200, default 50)"),
				"offset":  intSchema("How many commits to skip, default 0"),
			}, "project"),
			run: runSessionRead("git_log"),
		},
		{
			name:        "git_show",
			description: "The diff of one commit in a registered project. The commit must be a single revision (a hash, branch or tag); ranges and options are refused. Secrets are redacted; the result is capped at 256 KB.",
			schema: objectSchema(map[string]any{
				"project": stringSchema("A registered project root"),
				"commit":  stringSchema("A single revision: a hash, branch or tag"),
			}, "project", "commit"),
			run: runSessionRead("git_show"),
		},
		{
			name:        "session_state",
			description: "The settings the web sidebar shows, read-only: for a session_id, its main model, thinking level, permission mode, advisor (model, enabled, checkpoints) and auto-continue flag; for a session or a registered project, its extra allowed paths and its skills with their enabled state; and the global settings (small, explorer and context models, auto-permission and its model, speech-summary model and gate, discovery gate, auto-continue judge model). Never the config as a whole: only these fields are returned." + sessionOrProject,
			schema: objectSchema(map[string]any{
				"session_id": stringSchema("Session id, live or stored"),
				"project":    stringSchema("A registered project root"),
			}),
			run: runSessionRead("session_state"),
		},
	}
}
