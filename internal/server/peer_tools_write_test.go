package server

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/config"
)

// peerWriteToolNamesAll is every write tool, so each table below can prove it
// covers all of them.
var peerWriteToolNamesAll = []string{
	"new_session", "session_setting", "extra_dir_add", "extra_dir_remove", "skill_set_enabled", "run_git",
}

// peerSettingNamesAll is the closed session_setting enum. internal/mcpcli carries
// the same list (sessionSettingNames) and its test checks it against this one.
var peerSettingNamesAll = []string{
	"advisor_enabled", "advisor_model", "agent", "auto_continue_enabled", "auto_continue_model",
	"auto_permission_enabled", "context_enabled", "context_model", "discovery_enabled",
	"explorer_enabled", "explorer_model", "main_model", "permission_mode", "permission_model",
	"small_enabled", "small_model", "speech_summary_enabled", "speech_summary_model", "thinking_level",
}

// peerGlobalNewSettingNames are the settings added with the sidebar's global
// handlers. Each one refuses a session_id.
var peerGlobalNewSettingNames = []string{
	"auto_continue_model", "context_enabled", "context_model", "discovery_enabled",
	"explorer_enabled", "explorer_model", "speech_summary_enabled", "speech_summary_model",
}

// requirePeerWriteErr fails unless the call is refused and the message contains want.
func requirePeerWriteErr(t *testing.T, h *Handler, tool, args, want string) {
	t.Helper()
	out, err := peerCall(t, h, tool, args)
	if err == nil {
		t.Fatalf("%s %s: want an error containing %q, got success %s", tool, args, want, out)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("%s %s: error %q does not contain %q", tool, args, err.Error(), want)
	}
}

// TestPeerWriteSettingsTable: the table holds exactly the closed enum, no more
// and no fewer, so a setting cannot be added without the enum changing too.
func TestPeerWriteSettingsTable(t *testing.T) {
	var got []string
	for name := range sessionSettings {
		got = append(got, name)
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, peerSettingNamesAll) {
		t.Fatalf("session_setting table = %v, want %v", got, peerSettingNamesAll)
	}
}

// TestPeerWriteToolsServedOnSocket: every write tool is in the dispatch table and
// allowed on the socket, and no write tool is in the Pulse allowlist.
func TestPeerWriteToolsServedOnSocket(t *testing.T) {
	var got []string
	for name := range peerWriteTools {
		got = append(got, name)
	}
	sort.Strings(got)
	want := append([]string(nil), peerWriteToolNamesAll...)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("peerWriteTools = %v, want %v", got, want)
	}
	for _, name := range peerWriteToolNamesAll {
		if !peerToolAllowed(name) {
			t.Fatalf("%s is not allowed on the peer socket", name)
		}
		for _, pulse := range peerPulseToolNames {
			if pulse == name {
				t.Fatalf("%s is in peerPulseToolNames; write tools must go through peerWriteTools", name)
			}
		}
	}
}

// TestPeerWriteHostRefused: a non-empty host is refused for every write tool, as
// it is for every peer tool.
func TestPeerWriteHostRefused(t *testing.T) {
	h, id := peerTarget(t)
	for _, tool := range peerWriteToolNamesAll {
		args := `{"session_id":"` + id + `","host":"box"}`
		if tool == "new_session" {
			args = `{"project":"` + h.sessions.Lookup(id).ProjectRoot + `","content":"x","host":"box"}`
		}
		requirePeerWriteErr(t, h, tool, args, "host is not accepted")
	}
}

// TestPeerWriteMCPAccessOffRefusesEveryWriteTool: with the MCP access toggle off,
// every write tool is refused with the Settings message, before any scope check
// or write runs.
func TestPeerWriteMCPAccessOffRefusesEveryWriteTool(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, id := peerTarget(t)
	if err := config.SaveMCPAccessEnabled(false); err != nil {
		t.Fatal(err)
	}
	args := map[string]string{
		"new_session":       `{"project":"` + h.sessions.Lookup(id).ProjectRoot + `","content":"x"}`,
		"session_setting":   `{"session_id":"` + id + `","setting":"small_enabled","value":true}`,
		"extra_dir_add":     `{"session_id":"` + id + `","path":"/tmp/x"}`,
		"extra_dir_remove":  `{"session_id":"` + id + `","path":"/tmp/x"}`,
		"skill_set_enabled": `{"session_id":"` + id + `","name":"x","enabled":false}`,
		"run_git":           `{"session_id":"` + id + `","args":["status"]}`,
	}
	for _, tool := range peerWriteToolNamesAll {
		_, err := peerCall(t, h, tool, args[tool])
		if err == nil || err.Error() != config.MCPAccessOffMessage {
			t.Fatalf("%s with MCP access off: err = %v, want %q", tool, err, config.MCPAccessOffMessage)
		}
	}
}

// TestPeerWriteSettingRefusesUnknownSetting: a name outside the enum is refused
// and the message lists the allowed names.
func TestPeerWriteSettingRefusesUnknownSetting(t *testing.T) {
	h, id := peerTarget(t)
	requirePeerWriteErr(t, h, "session_setting", `{"session_id":"`+id+`","setting":"bogus","value":"x"}`, "unknown setting")
	requirePeerWriteErr(t, h, "session_setting", `{"session_id":"`+id+`","setting":"session_send","value":"x"}`, "unknown setting")
}

// TestPeerWriteSettingRefusesUnknownField: a key the setting tool does not take
// is refused by the strict decode.
func TestPeerWriteSettingRefusesUnknownField(t *testing.T) {
	h, id := peerTarget(t)
	requirePeerWriteErr(t, h, "session_setting", `{"session_id":"`+id+`","setting":"main_model","value":"a/b","bogus":1}`, "invalid arguments")
	requirePeerWriteErr(t, h, "extra_dir_add", `{"project":"/x","path":"/tmp/x","value":"a"}`, "invalid arguments")
}

// TestPeerWriteGlobalSettingRefusesSessionID: a global setting does not take a
// session_id. The handler would ignore it, so it is refused here instead.
func TestPeerWriteGlobalSettingRefusesSessionID(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, id := peerTarget(t)
	for _, name := range []string{"small_model", "small_enabled", "auto_permission_enabled", "permission_model"} {
		args := `{"session_id":"` + id + `","setting":"` + name + `","value":"x"}`
		requirePeerWriteErr(t, h, "session_setting", args, "is a global setting")
	}
}

// TestPeerWriteSessionSettingNeedsSessionID: a per-session setting without a
// session_id is refused, so it can never change a global default by accident.
func TestPeerWriteSessionSettingNeedsSessionID(t *testing.T) {
	h, _ := peerTarget(t)
	for _, name := range []string{"main_model", "thinking_level", "permission_mode"} {
		requirePeerWriteErr(t, h, "session_setting", `{"setting":"`+name+`","value":"med"}`, "session_id is required")
	}
}

// TestPeerWriteBlankSessionIDRefused: a blank session_id on an optional-scope
// setting must not become a global write.
func TestPeerWriteBlankSessionIDRefused(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, _ := peerTarget(t)
	requirePeerWriteErr(t, h, "session_setting", `{"session_id":"  ","setting":"advisor_enabled","value":false}`, "session_id is blank")
	requirePeerWriteErr(t, h, "session_setting", `{"session_id":"","setting":"main_model","value":"a/b"}`, "session_id is blank")
}

// TestPeerWriteSessionSettingNotLive: a session-only setting on a stored session
// that no live agent holds is refused with a clear error.
func TestPeerWriteSessionSettingNotLive(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, id := peerTarget(t)
	h.mu.Lock()
	delete(h.agents, agentKey(id))
	h.mu.Unlock()
	requirePeerWriteErr(t, h, "session_setting", `{"session_id":"`+id+`","setting":"thinking_level","value":"med"}`, "is not live here")
}

// TestPeerWriteSettingRejectsBadValues: a null, blank, mistyped or unknown value
// is refused before any handler runs, and the handler's own refusal comes back
// as an error, never as success.
func TestPeerWriteSettingRejectsBadValues(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, id := peerTarget(t)
	cases := []struct {
		name string
		args string
		want string
	}{
		{"enabled null", `{"session_id":"` + id + `","setting":"advisor_enabled","value":null}`, "value is required"},
		{"enabled as string", `{"session_id":"` + id + `","setting":"advisor_enabled","value":"true"}`, "must be true or false"},
		{"enabled missing", `{"session_id":"` + id + `","setting":"auto_continue_enabled"}`, "value is required"},
		{"thinking level outside enum", `{"session_id":"` + id + `","setting":"thinking_level","value":"ultra"}`, "must be one of off, low, med, high, xhigh, max"},
		{"permission mode outside enum", `{"session_id":"` + id + `","setting":"permission_mode","value":"root"}`, "must be one of normal, yolo, locked, sandbox"},
		{"main model with no provider", `{"session_id":"` + id + `","setting":"main_model","value":"justamodel"}`, "no provider prefix"},
		{"advisor model with empty provider", `{"session_id":"` + id + `","setting":"advisor_model","value":"/gpt"}`, `"provider/model"`},
		{"permission model blank", `{"setting":"permission_model","value":"  "}`, "value is required"},
		{"small model as number", `{"setting":"small_model","value":3}`, "must be a string"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			requirePeerWriteErr(t, h, "session_setting", c.args, c.want)
		})
	}
}

// TestPeerWriteAdvisorEnabledFalseIsApplied: false is a real value. The handler
// receives it, and the reply carries enabled:false for the session.
func TestPeerWriteAdvisorEnabledFalseIsApplied(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, id := peerTarget(t)
	out, err := peerCall(t, h, "session_setting", `{"session_id":"`+id+`","setting":"advisor_enabled","value":false}`)
	if err != nil {
		t.Fatalf("advisor_enabled false refused: %v", err)
	}
	var got struct {
		Setting string `json:"setting"`
		Result  struct {
			Enabled   *bool  `json:"enabled"`
			SessionID string `json:"session_id"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("reply is not JSON: %v: %s", err, out)
	}
	if got.Setting != "advisor_enabled" || got.Result.Enabled == nil || *got.Result.Enabled {
		t.Fatalf("reply = %s, want advisor_enabled with enabled:false", out)
	}
	if got.Result.SessionID != id {
		t.Fatalf("reply session = %q, want %q", got.Result.SessionID, id)
	}
}

// TestPeerWriteThinkingAndModeSettings: a session-only change reaches its handler.
// The value is normalised to lower case, and yolo is accepted (a deliberate
// choice: any local MCP client may set it while MCP access is on).
func TestPeerWriteThinkingAndModeSettings(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, id := peerTarget(t)
	out, err := peerCall(t, h, "session_setting", `{"session_id":"`+id+`","setting":"thinking_level","value":"MED"}`)
	if err != nil {
		t.Fatalf("thinking_level MED refused: %v", err)
	}
	if !strings.Contains(out, `"level":"med"`) {
		t.Fatalf("thinking_level reply = %s, want level med", out)
	}
	out, err = peerCall(t, h, "session_setting", `{"session_id":"`+id+`","setting":"permission_mode","value":"yolo"}`)
	if err != nil {
		t.Fatalf("permission_mode yolo refused: %v", err)
	}
	if !strings.Contains(out, `"mode":"yolo"`) {
		t.Fatalf("permission_mode reply = %s, want mode yolo", out)
	}
}

// TestPeerWriteGlobalSettingsApply: a global setting reaches its handler and the
// reply carries the value the handler stored.
func TestPeerWriteGlobalSettingsApply(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, _ := peerTarget(t)
	out, err := peerCall(t, h, "session_setting", `{"setting":"small_enabled","value":false}`)
	if err != nil {
		t.Fatalf("small_enabled false refused: %v", err)
	}
	if !strings.Contains(out, `"enabled":false`) {
		t.Fatalf("small_enabled reply = %s, want enabled:false", out)
	}
	out, err = peerCall(t, h, "session_setting", `{"setting":"auto_permission_enabled","value":false}`)
	if err != nil {
		t.Fatalf("auto_permission_enabled false refused: %v", err)
	}
	if !strings.Contains(out, `"enabled":false`) {
		t.Fatalf("auto_permission_enabled reply = %s, want enabled:false", out)
	}
}

// TestPeerWriteExtraDirKeepsOtherRoots: the single-root endpoints keep every
// other entry. Two roots are added, one is removed, and the other survives.
func TestPeerWriteExtraDirKeepsOtherRoots(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, id := peerTarget(t)
	root := h.sessions.Lookup(id).ProjectRoot
	dirA := t.TempDir()
	dirB := t.TempDir()

	if _, err := peerCall(t, h, "extra_dir_add", `{"project":"`+root+`","path":"`+dirA+`"}`); err != nil {
		t.Fatalf("add A: %v", err)
	}
	if _, err := peerCall(t, h, "extra_dir_add", `{"session_id":"`+id+`","path":"`+dirB+`"}`); err != nil {
		t.Fatalf("add B: %v", err)
	}
	out, err := peerCall(t, h, "extra_dir_remove", `{"session_id":"`+id+`","path":"`+dirA+`"}`)
	if err != nil {
		t.Fatalf("remove A: %v", err)
	}
	var got struct {
		Paths []string `json:"extra_allowed_paths"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("reply is not JSON: %v: %s", err, out)
	}
	if len(got.Paths) != 1 || !sameExtraRoot(got.Paths[0], dirB) {
		t.Fatalf("after removing A the extra paths are %v, want only B (%s)", got.Paths, dirB)
	}
}

// TestPeerWriteExtraDirRefusals: an unknown project, a relative path, a blank
// scope, a missing scope and both scopes at once are each refused.
func TestPeerWriteExtraDirRefusals(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, id := peerTarget(t)
	abs := t.TempDir()
	cases := []struct {
		name string
		tool string
		args string
		want string
	}{
		{"unknown project", "extra_dir_add", `{"project":"/not/registered","path":"` + abs + `"}`, "not a registered project root"},
		{"relative path", "extra_dir_add", `{"session_id":"` + id + `","path":"rel/dir"}`, "must be absolute"},
		{"blank session", "extra_dir_add", `{"session_id":" ","path":"` + abs + `"}`, "session_id is blank"},
		{"no scope", "extra_dir_remove", `{"path":"` + abs + `"}`, "session_id or project is required"},
		{"both scopes", "extra_dir_remove", `{"session_id":"` + id + `","project":"/x","path":"` + abs + `"}`, "not both"},
		{"empty path", "extra_dir_add", `{"session_id":"` + id + `","path":" "}`, "path is required"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { requirePeerWriteErr(t, h, c.tool, c.args, c.want) })
	}
}

// TestPeerWriteSkillRefusals: an unknown project, an unknown skill name, a blank
// name and a missing enabled flag are each refused.
func TestPeerWriteSkillRefusals(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, id := peerTarget(t)
	root := h.sessions.Lookup(id).ProjectRoot
	cases := []struct {
		name string
		args string
		want string
	}{
		{"unknown project", `{"project":"/not/registered","name":"x","enabled":false}`, "not a registered project root"},
		{"unknown skill", `{"project":"` + root + `","name":"no-such-skill-zz9","enabled":false}`, "not found"},
		{"blank name", `{"project":"` + root + `","name":" ","enabled":true}`, "name is required"},
		{"enabled missing", `{"project":"` + root + `","name":"x"}`, "enabled is required"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { requirePeerWriteErr(t, h, "skill_set_enabled", c.args, c.want) })
	}
}

// TestPeerWriteNewSessionRefusals: an unknown project and a missing first message
// are refused by the same checks the Pulse session_new tool makes.
func TestPeerWriteNewSessionRefusals(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, id := peerTarget(t)
	root := h.sessions.Lookup(id).ProjectRoot
	requirePeerWriteErr(t, h, "new_session", `{"project":"/not/registered","content":"hi"}`, "not a registered project root")
	requirePeerWriteErr(t, h, "new_session", `{"content":"hi"}`, "session_id or project is required")
	requirePeerWriteErr(t, h, "new_session", `{"project":"`+root+`","content":"  "}`, "content is required")
	requirePeerWriteErr(t, h, "new_session", `{"project":"`+root+`","content":"hi","session_id":"`+id+`"}`, "unknown field")
}

// TestPeerWriteSkillDoesNotTouchGlobalLayer: a skill write for a project never
// names the global scope. The sidebar's scope=global is not reachable from here.
func TestPeerWriteSkillDoesNotTouchGlobalLayer(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, id := peerTarget(t)
	requirePeerWriteErr(t, h, "skill_set_enabled", `{"session_id":"`+id+`","name":"x","enabled":false,"scope":"global"}`, "invalid arguments")
}

// TestPeerWriteProjectScopedExtraDirDoesNotUseWorkDir: the extra-dir handler is
// given the exact project root, so a project other than the server's default is
// the one written. The fixture root differs from h.workDir.
func TestPeerWriteProjectScopedExtraDirDoesNotUseWorkDir(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, id := peerTarget(t)
	root := h.sessions.Lookup(id).ProjectRoot
	h.mu.Lock()
	h.workDir = filepath.Join(t.TempDir(), "other-default")
	h.mu.Unlock()
	abs := t.TempDir()
	if _, err := peerCall(t, h, "extra_dir_add", `{"project":"`+root+`","path":"`+abs+`"}`); err != nil {
		t.Fatalf("add to the named project: %v", err)
	}
	if !projectHasExtraDir(t, root, abs) {
		t.Fatalf("the directory was not written to the named project %s", root)
	}
}

// projectHasExtraDir reports whether the project's extra paths hold dir.
func projectHasExtraDir(t *testing.T, root, dir string) bool {
	t.Helper()
	list, err := config.LoadProjectExtraAllowedPaths(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if sameExtraRoot(p, dir) {
			return true
		}
	}
	return false
}

// TestPeerWriteAdvisorModelSwitchesProvider: a provider/model id sets both
// fields, so a second call can change the provider. Sending the qualified id as
// the model alone would keep the first provider in front of it.
func TestPeerWriteAdvisorModelSwitchesProvider(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, id := peerTarget(t)
	cases := []struct{ value, provider, model string }{
		{"openai/gpt-4o", "openai", "gpt-4o"},
		{"anthropic/claude-sonnet-x", "anthropic", "claude-sonnet-x"},
	}
	for _, c := range cases {
		out, err := peerCall(t, h, "session_setting", `{"session_id":"`+id+`","setting":"advisor_model","value":"`+c.value+`"}`)
		if err != nil {
			t.Fatalf("advisor_model %s refused: %v", c.value, err)
		}
		var got struct {
			Result struct {
				Provider string `json:"provider"`
				Model    string `json:"model"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("reply is not JSON: %v: %s", err, out)
		}
		if got.Result.Provider != c.provider || got.Result.Model != c.model {
			t.Fatalf("advisor_model %s: provider=%q model=%q, want %q %q (reply %s)",
				c.value, got.Result.Provider, got.Result.Model, c.provider, c.model, out)
		}
	}
}

// TestPeerWriteMainModelSetsSessionOverride: a valid provider/model id is applied
// to the session and the handler's reply names it.
func TestPeerWriteMainModelSetsSessionOverride(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, id := peerTarget(t)
	out, err := peerCall(t, h, "session_setting", `{"session_id":"`+id+`","setting":"main_model","value":"openai/gpt-4o"}`)
	if err != nil {
		t.Fatalf("main_model refused: %v", err)
	}
	if !strings.Contains(out, "openai/gpt-4o") {
		t.Fatalf("main_model reply = %s, want the model named", out)
	}
}

// TestPeerWriteNewSettingsReachTheirHandler: each added setting runs its sidebar
// handler, and the handler's reply carries the value it stored.
func TestPeerWriteNewSettingsReachTheirHandler(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, id := peerTarget(t)
	cases := []struct {
		name string
		args string
		want string
	}{
		{"explorer model", `{"setting":"explorer_model","value":"openai/gpt-4o"}`, `"model":"openai/gpt-4o"`},
		{"explorer model auto clears", `{"setting":"explorer_model","value":"auto"}`, `"model":""`},
		{"explorer enabled", `{"setting":"explorer_enabled","value":false}`, `"enabled":false`},
		{"context model", `{"setting":"context_model","value":"openai/gpt-4o"}`, `"model":"openai/gpt-4o"`},
		{"context enabled", `{"setting":"context_enabled","value":true}`, `"enabled":true`},
		{"speech summary model", `{"setting":"speech_summary_model","value":"openai/gpt-4o"}`, `"model":"openai/gpt-4o"`},
		{"speech summary enabled", `{"setting":"speech_summary_enabled","value":false}`, `"enabled":false`},
		{"auto continue model auto clears", `{"setting":"auto_continue_model","value":"auto"}`, `"model":""`},
		{"discovery enabled", `{"setting":"discovery_enabled","value":true}`, `"enabled":true`},
		{"agent in a live session", `{"session_id":"` + id + `","setting":"agent","value":"plan"}`, `"name":"plan"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, err := peerCall(t, h, "session_setting", c.args)
			if err != nil {
				t.Fatalf("%s refused: %v", c.name, err)
			}
			if !strings.Contains(out, c.want) {
				t.Fatalf("%s reply = %s, want it to contain %s", c.name, out, c.want)
			}
		})
	}
}

// TestPeerWriteGlobalNewSettingsRefuseSessionID: the added global settings refuse
// a session_id, as the existing global settings do.
func TestPeerWriteGlobalNewSettingsRefuseSessionID(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, id := peerTarget(t)
	for _, name := range peerGlobalNewSettingNames {
		args := `{"session_id":"` + id + `","setting":"` + name + `","value":"x"}`
		requirePeerWriteErr(t, h, "session_setting", args, "is a global setting")
	}
}

// TestPeerWriteMainModelNullClears: a JSON null clears the session's model
// override (DELETE on the session model), and the reply names the session. Null
// is not accepted by any other setting.
func TestPeerWriteMainModelNullClears(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, id := peerTarget(t)
	if _, err := peerCall(t, h, "session_setting", `{"session_id":"`+id+`","setting":"main_model","value":"openai/gpt-4o"}`); err != nil {
		t.Fatalf("set main_model: %v", err)
	}
	out, err := peerCall(t, h, "session_setting", `{"session_id":"`+id+`","setting":"main_model","value":null}`)
	if err != nil {
		t.Fatalf("clear main_model: %v", err)
	}
	if !strings.Contains(out, `"session_id":"`+id+`"`) || strings.Contains(out, "openai/gpt-4o") {
		t.Fatalf("clear reply = %s, want the session named and the override gone", out)
	}
	requirePeerWriteErr(t, h, "session_setting", `{"session_id":"`+id+`","setting":"thinking_level","value":null}`, "value is required")
	requirePeerWriteErr(t, h, "session_setting", `{"setting":"explorer_model","value":null}`, "value is required")
}

// TestPeerWriteNewSettingsRejectBadValues: a bare model id, a mistyped flag, a
// null on a non-clearable setting, a blank agent and an unknown agent are each
// refused with the reason, and no handler runs.
func TestPeerWriteNewSettingsRejectBadValues(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, id := peerTarget(t)
	cases := []struct {
		name string
		args string
		want string
	}{
		{"explorer bare model", `{"setting":"explorer_model","value":"gpt-4o"}`, `must be a "provider/model" id or "auto"`},
		{"context bare model", `{"setting":"context_model","value":"gpt-4o"}`, `must be a "provider/model" id or "auto"`},
		{"speech summary bare model", `{"setting":"speech_summary_model","value":"gpt-4o"}`, `must be a "provider/model" id or "auto"`},
		{"auto continue bare model", `{"setting":"auto_continue_model","value":"gpt-4o"}`, `must be a "provider/model" id or "auto"`},
		// The handler probes the provider before it saves, and this test home has
		// no credentials, so the judge model is refused rather than saved.
		{"auto continue unresolvable provider", `{"setting":"auto_continue_model","value":"openai/gpt-4o"}`, "unknown provider or missing configuration"},
		{"explorer flag as string", `{"setting":"explorer_enabled","value":"true"}`, "must be true or false"},
		{"discovery flag null", `{"setting":"discovery_enabled","value":null}`, "value is required"},
		{"agent blank", `{"session_id":"` + id + `","setting":"agent","value":" "}`, "value is required"},
		{"agent unknown", `{"session_id":"` + id + `","setting":"agent","value":"no-such-agent-zz9"}`, "agent not found"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { requirePeerWriteErr(t, h, "session_setting", c.args, c.want) })
	}
}

// TestPeerWriteAgentNeedsLiveSession: an agent change naming a session that no
// live agent holds is refused. The handler would otherwise report success for a
// swap that never happened.
func TestPeerWriteAgentNeedsLiveSession(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, id := peerTarget(t)
	h.mu.Lock()
	delete(h.agents, agentKey(id))
	h.mu.Unlock()
	requirePeerWriteErr(t, h, "session_setting", `{"session_id":"`+id+`","setting":"agent","value":"explore"}`, "is not live here")
}

// TestPeerWriteDiscoveryEnabledKeepsOtherFields: the discovery handler writes the
// whole block, so the flip must keep every other field. The block is read from
// disk: a pinned-skills change made by another process after this server loaded
// must survive the flip, and the server's stale copy must not be written back.
func TestPeerWriteDiscoveryEnabledKeepsOtherFields(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h, _ := peerTarget(t)
	if err := config.SaveOcodeDiscoveryConfig(config.DiscoveryConfig{
		Enabled: false, EmbeddingModel: "m1", IgnorePaths: []string{"vendor"}, PinnedSkills: []string{"disk-pin"},
	}); err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	h.cfg.Ocode.Discovery.PinnedSkills = []string{"stale-pin"}
	h.mu.Unlock()

	if _, err := peerCall(t, h, "session_setting", `{"setting":"discovery_enabled","value":true}`); err != nil {
		t.Fatalf("discovery_enabled true refused: %v", err)
	}
	ocfg, err := config.LoadOcodeConfigCopy()
	if err != nil {
		t.Fatal(err)
	}
	d := ocfg.Discovery
	// The loader merges the ignore list with its defaults, so the saved entry is
	// checked as a member, not as the whole list.
	if !d.Enabled || d.EmbeddingModel != "m1" || !slices.Contains(d.IgnorePaths, "vendor") {
		t.Fatalf("discovery block after the flip = %+v, want enabled with the other fields kept", d)
	}
	if len(d.PinnedSkills) != 1 || d.PinnedSkills[0] != "disk-pin" {
		t.Fatalf("pinned skills = %v, want the on-disk value (disk-pin), not the server's stale copy", d.PinnedSkills)
	}
}
