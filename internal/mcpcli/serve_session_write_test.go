package mcpcli

import (
	"sort"
	"strconv"
	"strings"
	"testing"
)

// sessionWriteNames is every write tool this file serves.
var sessionWriteNames = []string{
	"new_session", "session_setting", "extra_dir_add", "extra_dir_remove", "skill_set_enabled", "run_git",
}

// TestMCPSessionWriteSettingEnum: the MCP enum is the closed list the app's
// table serves (peer_tools_write.go, TestPeerWriteSettingsTable). A change to one
// side must change the other.
func TestMCPSessionWriteSettingEnum(t *testing.T) {
	want := []string{
		"advisor_enabled", "advisor_model", "agent", "auto_continue_enabled", "auto_continue_model",
		"auto_permission_enabled", "context_enabled", "context_model", "discovery_enabled",
		"explorer_enabled", "explorer_model", "main_model", "permission_mode", "permission_model",
		"small_enabled", "small_model", "speech_summary_enabled", "speech_summary_model", "thinking_level",
	}
	got := append([]string(nil), sessionSettingNames...)
	sort.Strings(got)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("sessionSettingNames = %v, want %v", got, want)
	}
}

// TestMCPSessionWriteListedWhenAgentFree: an unguarded server (not started by an
// ocode agent) lists every write tool, sorted.
func TestMCPSessionWriteListedWhenAgentFree(t *testing.T) {
	shortPeerDir(t)
	setHomeTree(t, t.TempDir())

	names := toolNames(t, serveLines(t, false, accessInit, accessToolsLst), "3")
	if !sort.StringsAreSorted(names) {
		t.Fatalf("tools not sorted: %v", names)
	}
	have := map[string]bool{}
	for _, n := range names {
		have[n] = true
	}
	for _, want := range sessionWriteNames {
		if !have[want] {
			t.Fatalf("%s missing from tools/list of an unguarded server: %v", want, names)
		}
	}
}

// TestMCPSessionWriteHiddenWhenAgentStarted: a server started by an ocode agent
// lists none of the write tools, and it still lists the read tools.
func TestMCPSessionWriteHiddenWhenAgentStarted(t *testing.T) {
	shortPeerDir(t)
	setHomeTree(t, t.TempDir())

	names := toolNames(t, serveLines(t, true, accessInit, accessToolsLst), "3")
	have := map[string]bool{}
	for _, n := range names {
		have[n] = true
	}
	for _, hidden := range sessionWriteNames {
		if have[hidden] {
			t.Fatalf("%s listed to an agent started by ocode: %v", hidden, names)
		}
	}
	if !have["git_status"] || !have["session_todo"] {
		t.Fatalf("read tools must stay listed to an agent started by ocode: %v", names)
	}
}

// TestMCPSessionWriteNotCloudScoped: the relay is an explicit allowlist, so no
// write tool may be in it.
func TestMCPSessionWriteNotCloudScoped(t *testing.T) {
	for _, name := range sessionWriteNames {
		if scope, ok := cloudRelayScopes[name]; ok {
			t.Fatalf("%s is in cloudRelayScopes with scope %q; write tools must stay off the relay", name, scope)
		}
	}
}

// TestMCPSessionWriteUnknownArgumentRefused: a key no write tool takes is a tool
// error, and nothing reaches the app.
func TestMCPSessionWriteUnknownArgumentRefused(t *testing.T) {
	shortPeerDir(t)
	setHomeTree(t, t.TempDir())
	host := accessTestPeer(t)

	bad := map[string]string{
		"unknown key on session_setting": `{"name":"session_setting","arguments":{"session_id":"ses_a","setting":"main_model","value":"a/b","bogus":true}}`,
		"unknown key on new_session":     `{"name":"new_session","arguments":{"project":"/x","content":"hi","bogus":true}}`,
	}
	id := 20
	for name, params := range bad {
		id++
		line := `{"jsonrpc":"2.0","id":` + strconv.Itoa(id) + `,"method":"tools/call","params":` + params + `}`
		replies := serveLines(t, false, accessInit, line)
		text, isErr := toolText(t, resultOf(t, replies, strconv.Itoa(id)))
		if !isErr {
			t.Fatalf("%s: expected a tool error, got %q", name, text)
		}
	}
	if calls := host.toolCalls(); len(calls) != 0 {
		t.Fatalf("a refused call reached the app: %v", calls)
	}
}

// TestMCPSessionWriteFalseValuesForwarded: false is a real value, not an absent
// one. A session_setting value of false and a skill_set_enabled enabled:false
// both reach the app unchanged, so the app can apply them.
func TestMCPSessionWriteFalseValuesForwarded(t *testing.T) {
	shortPeerDir(t)
	setHomeTree(t, t.TempDir())
	host := accessTestPeer(t)

	lines := []string{
		`{"jsonrpc":"2.0","id":30,"method":"tools/call","params":{"name":"session_setting","arguments":{"session_id":"ses_a","setting":"advisor_enabled","value":false}}}`,
		`{"jsonrpc":"2.0","id":31,"method":"tools/call","params":{"name":"skill_set_enabled","arguments":{"project":"/x","name":"demo","enabled":false}}}`,
	}
	serveLines(t, false, append([]string{accessInit}, lines...)...)

	// The two requests run concurrently, so the order of the calls is not fixed:
	// each is found by its tool name.
	calls := host.toolCalls()
	if len(calls) != 2 {
		t.Fatalf("want two forwarded calls, got %v", calls)
	}
	setting := findCall(calls, " session_setting ")
	if !strings.Contains(setting, `"value":false`) {
		t.Fatalf("session_setting value false lost on the way to the app: %s", setting)
	}
	skill := findCall(calls, " skill_set_enabled ")
	if !strings.Contains(skill, `"enabled":false`) {
		t.Fatalf("skill_set_enabled enabled:false lost on the way to the app: %s", skill)
	}
}

// TestMCPRunGitArgsForwarded: run_git's argv reaches the app as the same array,
// in order, with the session id, so the app's own checks see what the peer sent.
// An unknown key is still refused here.
func TestMCPRunGitArgsForwarded(t *testing.T) {
	shortPeerDir(t)
	setHomeTree(t, t.TempDir())
	host := accessTestPeer(t)

	ok := `{"jsonrpc":"2.0","id":50,"method":"tools/call","params":{"name":"run_git","arguments":{"session_id":"ses_a","args":["log","-n","5","--format=%H %s"]}}}`
	bad := `{"jsonrpc":"2.0","id":51,"method":"tools/call","params":{"name":"run_git","arguments":{"session_id":"ses_a","args":["status"],"cwd":"/"}}}`
	replies := serveLines(t, false, accessInit, ok, bad)
	if _, isErr := toolText(t, resultOf(t, replies, "51")); !isErr {
		t.Fatal("run_git with an unknown key was not refused")
	}
	call := findCall(host.toolCalls(), " run_git ")
	if !strings.Contains(call, `"args":["log","-n","5","--format=%H %s"]`) || !strings.Contains(call, `"session_id":"ses_a"`) {
		t.Fatalf("run_git args or session_id lost on the way to the app: %s", call)
	}
	if got := len(host.toolCalls()); got != 1 {
		t.Fatalf("want exactly one call forwarded (the refused key never leaves), got %d", got)
	}
}

// findCall returns the recorded call that names tool, or "".
func findCall(calls []string, tool string) string {
	for _, c := range calls {
		if strings.Contains(c, tool) {
			return c
		}
	}
	return ""
}

// TestMCPSessionWriteGuardedCallNotForwarded: an agent-started server does not
// route a write tool at all. The call is refused as an unknown tool and no
// request reaches the app.
func TestMCPSessionWriteGuardedCallNotForwarded(t *testing.T) {
	shortPeerDir(t)
	setHomeTree(t, t.TempDir())
	host := accessTestPeer(t)

	line := `{"jsonrpc":"2.0","id":40,"method":"tools/call","params":{"name":"extra_dir_add","arguments":{"project":"/x","path":"/tmp/y"}}}`
	replies := serveLines(t, true, accessInit, line)
	if _, ok := replies["40"]; !ok {
		t.Fatal("no reply to the guarded tools/call")
	}
	if res, ok := replies["40"]["result"].(map[string]any); ok {
		if isErr, _ := res["isError"].(bool); !isErr {
			t.Fatalf("guarded server ran extra_dir_add: %v", res)
		}
	}
	if calls := host.toolCalls(); len(calls) != 0 {
		t.Fatalf("guarded server reached the app: %v", calls)
	}
}
