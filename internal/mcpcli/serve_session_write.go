package mcpcli

import (
	"context"
	"encoding/json"
	"strings"
)

// Write tools: start a session, change one of the settings the web sidebar
// changes, add or remove an extra allowed directory, and enable or disable a
// skill, or run one git command at a project root. Each is forwarded through the
// OpTool path to the app, which checks the scope, runs the sidebar's own handler
// (run_git: the session's bash tool) and does the write
// (internal/server/peer_tools_write.go). Every one is agentHidden, so an agent
// started by ocode never lists them, and none is in cloudRelayScopes.
//
// The argument struct lists every field any of these tools takes. decodeToolArgs
// refuses an unknown key here, and the app refuses a key a tool does not take.
// Pointers keep "absent" apart from false and null, so the app can refuse a
// value that was sent but is not valid.
type sessionWriteArgs struct {
	SessionID string          `json:"session_id,omitempty"`
	Project   string          `json:"project,omitempty"`
	Content   string          `json:"content,omitempty"`
	Setting   string          `json:"setting,omitempty"`
	Value     json.RawMessage `json:"value,omitempty"`
	Path      string          `json:"path,omitempty"`
	Name      string          `json:"name,omitempty"`
	Enabled   *bool           `json:"enabled,omitempty"`
	Args      []string        `json:"args,omitempty"`
}

// sessionSettingNames is the closed enum of session_setting. The app's table
// (peer_tools_write.go) must list the same names; its test checks that.
var sessionSettingNames = []string{
	"main_model", "advisor_model", "advisor_enabled", "thinking_level", "permission_mode",
	"small_model", "small_enabled", "auto_continue_enabled", "auto_continue_model",
	"auto_permission_enabled", "permission_model",
	"explorer_model", "explorer_enabled", "context_model", "context_enabled",
	"speech_summary_model", "speech_summary_enabled", "discovery_enabled", "agent",
}

// runSessionWrite returns the run function for one write tool. session_id only
// routes the call to the app that owns the session; the app does the live and
// scope checks, because whether a session must be live depends on the setting.
func runSessionWrite(tool string) func(*mcpServer, context.Context, json.RawMessage) (string, error) {
	return func(s *mcpServer, ctx context.Context, args json.RawMessage) (string, error) {
		var a sessionWriteArgs
		if err := decodeToolArgs(args, &a); err != nil {
			return "", err
		}
		return s.callTool(ctx, strings.TrimSpace(a.SessionID), false, tool, a)
	}
}

func sessionWriteToolSpecs() []toolSpec {
	sessionOrProject := " Give session_id or project, not both."
	return []toolSpec{
		{
			name:        "new_session",
			description: "Start a new chat session in a registered project with its first message, and return its id. Uses the same chat endpoint as the Pulse session_new tool, asynchronously: the reply returns once the session is bound, before its first turn finishes.",
			schema: objectSchema(map[string]any{
				"project": stringSchema("A registered project root"),
				"content": stringSchema("The first message of the new session (required)"),
			}, "project", "content"),
			agentHidden: true,
			run:         runSessionWrite("new_session"),
		},
		{
			name:        "session_setting",
			description: "Change one setting of a session or of the global config, the same way the web sidebar does. setting is one of: main_model (session; null clears the session's model override), advisor_model (session or global), advisor_enabled (session or process-wide), thinking_level (session), permission_mode (session), agent (session: swaps the live session's agent in memory), auto_continue_enabled (session or global), small_model, small_enabled, auto_continue_model, auto_permission_enabled, permission_model, explorer_model, explorer_enabled, context_model, context_enabled, speech_summary_model, speech_summary_enabled, discovery_enabled (global). Session settings need a live session_id. Global settings take no session_id. A setting the app rejects is an error, never a silent success.",
			schema: objectSchema(map[string]any{
				"session_id": stringSchema("Live session id; required for main_model, thinking_level and permission_mode, live when given for agent, optional for advisor_model, advisor_enabled and auto_continue_enabled, refused for the global settings"),
				"setting": map[string]any{
					"type":        "string",
					"enum":        sessionSettingNames,
					"description": "The setting to change",
				},
				"value": map[string]any{
					"description": "A string for main_model and advisor_model (provider/model; main_model also accepts null to clear the session's override), agent (an agent name), and the model settings small_model, permission_model, explorer_model, context_model, auto_continue_model and speech_summary_model (provider/model, or \"auto\" to reset to the default); thinking_level (off, low, med, high, xhigh, max) and permission_mode (normal, yolo, locked, sandbox); true or false for the enabled settings",
				},
			}, "setting", "value"),
			agentHidden: true,
			run:         runSessionWrite("session_setting"),
		},
		{
			name:        "extra_dir_add",
			description: "Add one absolute directory to a registered project's extra allowed paths, so the agent may read and write there. Existing entries are kept. Give session_id or project, not both.",
			schema: objectSchema(map[string]any{
				"session_id": stringSchema("Session whose project gets the directory"),
				"project":    stringSchema("A registered project root"),
				"path":       stringSchema("An absolute directory (or one starting with ~)"),
			}, "path"),
			agentHidden: true,
			run:         runSessionWrite("extra_dir_add"),
		},
		{
			name:        "extra_dir_remove",
			description: "Remove one directory from a registered project's extra allowed paths. Other entries are kept." + sessionOrProject,
			schema: objectSchema(map[string]any{
				"session_id": stringSchema("Session whose project loses the directory"),
				"project":    stringSchema("A registered project root"),
				"path":       stringSchema("The directory to remove, as it was added"),
			}, "path"),
			agentHidden: true,
			run:         runSessionWrite("extra_dir_remove"),
		},
		{
			name:        "skill_set_enabled",
			description: "Enable or disable one skill for a registered project (its project layer only; global skill settings are not changed). Skill files are never deleted. An unknown skill is an error." + sessionOrProject,
			schema: objectSchema(map[string]any{
				"session_id": stringSchema("Session whose project the skill belongs to"),
				"project":    stringSchema("A registered project root"),
				"name":       stringSchema("The skill's name"),
				"enabled":    map[string]any{"type": "boolean", "description": "true to enable, false to disable"},
			}, "name", "enabled"),
			agentHidden: true,
			run:         runSessionWrite("skill_set_enabled"),
		},
		{
			name:        "run_git",
			description: "Run one git command at a live session's project root, through that session's own bash tool, so the same bans, permission rules and approval prompts apply as to a bash call from the session. args is the git argv without the word git: args[0] is the subcommand, and no option may come before it (no -c, no --git-dir). Every element is passed literally. The working directory is always the project root; no path is accepted. The command needs the session's human to approve it, or the auto-permission judge to allow it; a session with no interactive approver refuses with needs_approval. Output is capped by the bash tool, about 30,000 characters.",
			schema: objectSchema(map[string]any{
				"session_id": stringSchema("Live session whose project root the command runs in"),
				"args": map[string]any{
					"type":        "array",
					"items":       map[string]any{"type": "string"},
					"minItems":    1,
					"description": "git argv without the leading word git, for example [\"log\", \"--oneline\", \"-5\"]",
				},
			}, "session_id", "args"),
			agentHidden: true,
			run:         runSessionWrite("run_git"),
		},
	}
}
