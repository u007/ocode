package server

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/skill"
)

// peerReadToolNamesAll is every read tool, so a table can prove each one is covered.
var peerReadToolNamesAll = []string{
	"session_todo", "session_changes", "lsp_status", "lsp_diagnostics", "list_files",
	"read_file", "git_status", "git_diff", "git_log", "git_show", "session_state",
}

// peerReadFixture is a registered project with a session, a secret-bearing
// file, a hidden directory, links out of the root and a binary file. The
// outside directory is a sibling temp dir that no read may reach.
type peerReadFixture struct {
	h       *Handler
	id      string
	root    string
	outside string
}

const peerReadSecret = "AKIAIOSFODNN7EXAMPLE"

func newPeerReadFixture(t *testing.T) peerReadFixture {
	t.Helper()
	h, id := peerTarget(t)
	root := h.sessions.Lookup(id).ProjectRoot
	outside := t.TempDir()
	writeTestFile(t, filepath.Join(outside, "outside.txt"), "outside secret text\n")
	writeTestFile(t, filepath.Join(root, "src", "main.go"), "package main\n\nfunc main() {}\n")
	writeTestFile(t, filepath.Join(root, "secret.txt"), "aws key "+peerReadSecret+"\nsecond line\n")
	writeTestFile(t, filepath.Join(root, ".velo", "state.json"), "{}\n")
	writeTestFile(t, filepath.Join(root, "bin.dat"), "head\x00tail")
	mustSymlink(t, outside, filepath.Join(root, "escape"))
	mustSymlink(t, filepath.Join(outside, "outside.txt"), filepath.Join(root, "linkfile"))
	return peerReadFixture{h: h, id: id, root: root, outside: outside}
}

func writeTestFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

// TestPeerReadToolsRefuseHostAndBadScope: every read tool refuses a host, takes
// only one scope, and refuses an unregistered project.
func TestPeerReadToolsRefuseHostAndBadScope(t *testing.T) {
	fx := newPeerReadFixture(t)
	for _, tool := range peerReadToolNamesAll {
		t.Run(tool+" host", func(t *testing.T) {
			_, err := peerCall(t, fx.h, tool, `{"host":"box","project":"`+fx.root+`"}`)
			if err == nil || !strings.Contains(err.Error(), "host is not accepted") {
				t.Fatalf("err = %v, want host refusal", err)
			}
		})
	}

	projectArgs := map[string]string{
		"lsp_status":      `{"project":"%s"}`,
		"lsp_diagnostics": `{"project":"%s","path":"src/main.go"}`,
		"list_files":      `{"project":"%s"}`,
		"read_file":       `{"project":"%s","path":"src/main.go"}`,
		"git_status":      `{"project":"%s"}`,
		"git_diff":        `{"project":"%s"}`,
		"git_log":         `{"project":"%s"}`,
		"git_show":        `{"project":"%s","commit":"HEAD"}`,
		"session_state":   `{"project":"%s"}`,
	}
	for tool, format := range projectArgs {
		t.Run(tool+" unregistered project", func(t *testing.T) {
			_, err := peerCall(t, fx.h, tool, fmt.Sprintf(format, "/not/registered"))
			if err == nil || !strings.Contains(err.Error(), "not a registered project root") {
				t.Fatalf("err = %v, want unregistered-project refusal", err)
			}
		})
	}

	t.Run("session and project together", func(t *testing.T) {
		_, err := peerCall(t, fx.h, "lsp_diagnostics", `{"session_id":"`+fx.id+`","project":"`+fx.root+`","path":"src/main.go"}`)
		if err == nil || !strings.Contains(err.Error(), "not both") {
			t.Fatalf("err = %v, want refusal of both scopes", err)
		}
	})
	t.Run("no scope", func(t *testing.T) {
		_, err := peerCall(t, fx.h, "read_file", `{"path":"src/main.go"}`)
		if err == nil || !strings.Contains(err.Error(), "session_id or project is required") {
			t.Fatalf("err = %v, want missing-scope refusal", err)
		}
	})
	t.Run("unknown field refused by the strict decode", func(t *testing.T) {
		_, err := peerCall(t, fx.h, "git_status", `{"project":"`+fx.root+`","path":"x"}`)
		if err == nil || !strings.Contains(err.Error(), "invalid arguments") {
			t.Fatalf("err = %v, want invalid arguments for path on git_status", err)
		}
	})
}

// TestPeerReadPathEscapesRefused: .. components, symlinks out of the root,
// absolute paths outside it, and hidden directories are all refused for both
// session and project scope.
func TestPeerReadPathEscapesRefused(t *testing.T) {
	fx := newPeerReadFixture(t)
	scopes := map[string]string{
		"session": `"session_id":"` + fx.id + `"`,
		"project": `"project":"` + fx.root + `"`,
	}
	escapes := []struct{ name, path, wantErr string }{
		{"dot-dot", "../outside/outside.txt", ".."},
		{"symlinked dir out of root", "escape/outside.txt", "outside the project root"},
		{"symlink file out of root", "linkfile", "outside the project root"},
		{"absolute outside", filepath.Join(fx.outside, "outside.txt"), "outside the project root"},
		{"git dir", ".git/config", "not readable"},
		{"velo dir", ".velo/state.json", "not readable"},
	}
	for scope, field := range scopes {
		for _, e := range escapes {
			t.Run(scope+" read_file "+e.name, func(t *testing.T) {
				args := fmt.Sprintf(`{%s,"path":%q}`, field, e.path)
				_, err := peerCall(t, fx.h, "read_file", args)
				if err == nil || !strings.Contains(err.Error(), e.wantErr) {
					t.Fatalf("err = %v, want refusal containing %q", err, e.wantErr)
				}
			})
		}
		t.Run(scope+" list_files symlinked dir", func(t *testing.T) {
			_, err := peerCall(t, fx.h, "list_files", fmt.Sprintf(`{%s,"path":"escape"}`, field))
			if err == nil || !strings.Contains(err.Error(), "outside the project root") {
				t.Fatalf("err = %v, want refusal of a link out of the root", err)
			}
		})
		t.Run(scope+" lsp_diagnostics symlink out", func(t *testing.T) {
			_, err := peerCall(t, fx.h, "lsp_diagnostics", fmt.Sprintf(`{%s,"path":"linkfile"}`, field))
			if err == nil || !strings.Contains(err.Error(), "outside the project root") {
				t.Fatalf("err = %v, want refusal of a link out of the root", err)
			}
		})
	}
}

// TestPeerReadListFiles: sorted, paginated, symlinks not followed, hidden
// directories left out.
func TestPeerReadListFiles(t *testing.T) {
	fx := newPeerReadFixture(t)
	out, err := peerCall(t, fx.h, "list_files", `{"session_id":"`+fx.id+`"}`)
	if err != nil {
		t.Fatalf("list_files: %v", err)
	}
	var got struct {
		Entries []peerFileEntry `json:"entries"`
		Total   int             `json:"total"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("decode %s: %v", out, err)
	}
	names := []string{}
	types := map[string]string{}
	for _, e := range got.Entries {
		names = append(names, e.Name)
		types[e.Name] = e.Type
	}
	for _, hidden := range []string{".git", ".velo"} {
		if types[hidden] != "" {
			t.Fatalf("hidden %s listed: %v", hidden, names)
		}
	}
	if types["linkfile"] != "symlink" || types["escape"] != "symlink" {
		t.Fatalf("links must be reported as symlinks, got %v", types)
	}
	if types["src"] != "dir" || types["secret.txt"] != "file" {
		t.Fatalf("types = %v", types)
	}
	if got.Total != len(got.Entries) {
		t.Fatalf("total %d, entries %d", got.Total, len(got.Entries))
	}
	for i := 1; i < len(names); i++ {
		if names[i-1] > names[i] {
			t.Fatalf("not sorted by name: %v", names)
		}
	}

	page, err := peerCall(t, fx.h, "list_files", `{"session_id":"`+fx.id+`","limit":1,"offset":1}`)
	if err != nil {
		t.Fatalf("paged list_files: %v", err)
	}
	var paged struct {
		Entries []peerFileEntry `json:"entries"`
	}
	if err := json.Unmarshal([]byte(page), &paged); err != nil {
		t.Fatal(err)
	}
	if len(paged.Entries) != 1 || paged.Entries[0].Name != names[1] {
		t.Fatalf("page = %+v, want the second entry %q", paged.Entries, names[1])
	}
}

// TestPeerReadFileWindowAndRedaction: a line window is numbered from the
// requested line, a planted secret never leaves, binary and directory targets
// are refused, and a large file is cut at the byte cap.
func TestPeerReadFileWindowAndRedaction(t *testing.T) {
	fx := newPeerReadFixture(t)
	out, err := peerCall(t, fx.h, "read_file", `{"session_id":"`+fx.id+`","path":"src/main.go","offset":1,"limit":2}`)
	if err != nil {
		t.Fatalf("read_file: %v", err)
	}
	var win struct {
		FromLine int    `json:"from_line"`
		ToLine   int    `json:"to_line"`
		HasMore  bool   `json:"has_more"`
		Content  string `json:"content"`
	}
	if err := json.Unmarshal([]byte(out), &win); err != nil {
		t.Fatal(err)
	}
	// The file has three lines; the window reaches the last one, so nothing is left.
	if win.FromLine != 2 || win.ToLine != 3 || win.HasMore {
		t.Fatalf("window = %+v, want lines 2-3 and no more", win)
	}
	if !strings.HasPrefix(win.Content, "     2\t\n     3\tfunc main() {}\n") {
		t.Fatalf("content = %q, want numbered lines 2 and 3", win.Content)
	}

	out, err = peerCall(t, fx.h, "read_file", `{"session_id":"`+fx.id+`","path":"secret.txt"}`)
	if err != nil {
		t.Fatalf("read secret.txt: %v", err)
	}
	if strings.Contains(out, peerReadSecret) {
		t.Fatalf("secret leaked through read_file: %s", out)
	}
	if !strings.Contains(out, "[REDACTED:") {
		t.Fatalf("expected a redaction marker: %s", out)
	}

	if _, err := peerCall(t, fx.h, "read_file", `{"session_id":"`+fx.id+`","path":"bin.dat"}`); err == nil || !strings.Contains(err.Error(), "binary") {
		t.Fatalf("binary file: err = %v, want refusal", err)
	}
	if _, err := peerCall(t, fx.h, "read_file", `{"session_id":"`+fx.id+`","path":"src"}`); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("directory: err = %v, want refusal", err)
	}

	big := strings.Repeat(strings.Repeat("x", 99)+"\n", 3000) // 300 KB
	writeTestFile(t, filepath.Join(fx.root, "big.txt"), big)
	out, err = peerCall(t, fx.h, "read_file", `{"session_id":"`+fx.id+`","path":"big.txt","limit":5000}`)
	if err != nil {
		t.Fatalf("big read_file: %v", err)
	}
	var capped struct {
		Truncated bool   `json:"truncated"`
		Content   string `json:"content"`
	}
	if err := json.Unmarshal([]byte(out), &capped); err != nil {
		t.Fatal(err)
	}
	if !capped.Truncated || len(capped.Content) > peerReadTextMaxBytes {
		t.Fatalf("truncated=%v len=%d, want truncation at the cap", capped.Truncated, len(capped.Content))
	}
}

// TestPeerReadGit: status, diff with a redacted secret, log, show, and the
// refusals for option-shaped and out-of-root arguments. An untracked symlink
// out of the root is left out of the diff.
func TestPeerReadGit(t *testing.T) {
	fx := newPeerReadFixture(t)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", fx.root, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	git("add", "src/main.go")
	git("commit", "-q", "-m", "first")
	writeTestFile(t, filepath.Join(fx.root, "src", "main.go"), "package main\n\nfunc main() { println(\""+peerReadSecret+"\") }\n")

	out, err := peerCall(t, fx.h, "git_status", `{"project":"`+fx.root+`"}`)
	if err != nil || !strings.Contains(out, "is_repo") || !strings.Contains(out, "src/main.go") {
		t.Fatalf("git_status = %s, %v", out, err)
	}

	out, err = peerCall(t, fx.h, "git_diff", `{"project":"`+fx.root+`","path":"src/main.go"}`)
	if err != nil {
		t.Fatalf("git_diff: %v", err)
	}
	if strings.Contains(out, peerReadSecret) || !strings.Contains(out, "[REDACTED:") {
		t.Fatalf("git_diff must redact the secret: %s", out)
	}

	writeTestFile(t, filepath.Join(fx.root, "untracked.txt"), "new\n")
	mustSymlink(t, filepath.Join(fx.outside, "outside.txt"), filepath.Join(fx.root, "leak"))
	out, err = peerCall(t, fx.h, "git_diff", `{"project":"`+fx.root+`"}`)
	if err != nil {
		t.Fatalf("git_diff all: %v", err)
	}
	if strings.Contains(out, `"path":"leak"`) || strings.Contains(out, "outside secret text") {
		t.Fatalf("an untracked link out of the root must be left out: %s", out)
	}

	out, err = peerCall(t, fx.h, "git_log", `{"project":"`+fx.root+`","limit":5}`)
	if err != nil || !strings.Contains(out, `"message":"first"`) {
		t.Fatalf("git_log = %s, %v", out, err)
	}

	out, err = peerCall(t, fx.h, "git_show", `{"project":"`+fx.root+`","commit":"HEAD"}`)
	if err != nil || !strings.Contains(out, "src/main.go") {
		t.Fatalf("git_show = %s, %v", out, err)
	}

	refused := map[string]string{
		"git_diff option path": `{"project":"` + fx.root + `","path":"-x"}`,
		"git_diff pathspec":    `{"project":"` + fx.root + `","path":":/"}`,
		"git_diff dot-dot":     `{"project":"` + fx.root + `","path":"../x"}`,
		"git_log .git path":    `{"project":"` + fx.root + `","path":".git/config"}`,
		"git_show option":      `{"project":"` + fx.root + `","commit":"-p"}`,
		"git_show range":       `{"project":"` + fx.root + `","commit":"HEAD..HEAD"}`,
		"git_show path form":   `{"project":"` + fx.root + `","commit":"HEAD:src/main.go"}`,
	}
	for name, args := range refused {
		if _, err := peerCall(t, fx.h, strings.Fields(name)[0], args); err == nil {
			t.Fatalf("%s: %s was not refused", name, args)
		}
	}
}

// TestPeerReadSessionTodoAndChanges: an empty plan and an empty change list are
// empty results, not errors; a path outside the change list is refused.
func TestPeerReadSessionTodoAndChanges(t *testing.T) {
	fx := newPeerReadFixture(t)
	out, err := peerCall(t, fx.h, "session_todo", `{"session_id":"`+fx.id+`"}`)
	if err != nil {
		t.Fatalf("session_todo: %v", err)
	}
	if !strings.Contains(out, `"items":[]`) {
		t.Fatalf("an empty plan must be an empty list: %s", out)
	}

	out, err = peerCall(t, fx.h, "session_changes", `{"session_id":"`+fx.id+`"}`)
	if err != nil {
		t.Fatalf("session_changes: %v", err)
	}
	if !strings.Contains(out, `"changes":[]`) || !strings.Contains(out, `"total":0`) {
		t.Fatalf("empty change list = %s", out)
	}
	if _, err := peerCall(t, fx.h, "session_changes", `{"session_id":"`+fx.id+`","path":"src/main.go"}`); err == nil || !strings.Contains(err.Error(), "not in the session's change list") {
		t.Fatalf("path outside the change list: err = %v", err)
	}
	if _, err := peerCall(t, fx.h, "session_todo", `{"session_id":"`+fx.id+`","project":"`+fx.root+`"}`); err == nil {
		t.Fatal("session_todo must refuse a project argument")
	}
}

// TestPeerReadLSPNeverStartsAServer: lsp_status and lsp_diagnostics answer with
// the state they find and create no language-server manager.
func TestPeerReadLSPNeverStartsAServer(t *testing.T) {
	fx := newPeerReadFixture(t)
	before := len(fx.h.lspMgrs)
	out, err := peerCall(t, fx.h, "lsp_status", `{"project":"`+fx.root+`"}`)
	if err != nil || !strings.Contains(out, `"servers":[]`) {
		t.Fatalf("lsp_status = %s, %v", out, err)
	}
	out, err = peerCall(t, fx.h, "lsp_diagnostics", `{"session_id":"`+fx.id+`","path":"src/main.go"}`)
	if err != nil {
		t.Fatalf("lsp_diagnostics: %v", err)
	}
	if !strings.Contains(out, `"diagnostics":[]`) || !strings.Contains(out, "no language server is running") {
		t.Fatalf("lsp_diagnostics must say no server runs, got %s", out)
	}
	if after := len(fx.h.lspMgrs); after != before {
		t.Fatalf("read tools created %d language-server managers", after-before)
	}
}

// TestPeerReadToolsRefusedWhenMCPAccessOff: with mcp_access_enabled false, every
// read tool is refused before it reads anything.
func TestPeerReadToolsRefusedWhenMCPAccessOff(t *testing.T) {
	setHomeTree(t, t.TempDir())
	fx := newPeerReadFixture(t)
	if code := mcpAccessPut(t, fx.h, `{"enabled": false}`); code != 200 {
		t.Fatalf("PUT mcp access off = %d", code)
	}
	for _, tool := range peerReadToolNamesAll {
		_, err := peerCall(t, fx.h, tool, `{"session_id":"`+fx.id+`","project":"`+fx.root+`"}`)
		if err == nil || !strings.Contains(err.Error(), config.MCPAccessOffMessage) {
			t.Fatalf("%s: err = %v, want the MCP-access refusal", tool, err)
		}
	}
}

// TestPeerReadToolTableMatchesNames pins that the dispatch table and this test's
// tool list agree, so a tool cannot be served without being named here. The
// cloud-relay exclusion is pinned in internal/mcpcli (TestMCPSessionReadNotCloudScoped).
func TestPeerReadToolTableMatchesNames(t *testing.T) {
	if len(peerReadTools) != len(peerReadToolNamesAll) {
		t.Fatalf("dispatch table has %d tools, the test lists %d", len(peerReadTools), len(peerReadToolNamesAll))
	}
	for _, name := range peerReadToolNamesAll {
		if peerReadTools[name] == nil {
			t.Fatalf("%s is not in the dispatch table", name)
		}
	}
}

// TestPeerFitItemsKeepsWhatFits: items are kept in order while their encodings
// (plus one separator each) fit the budget; a nil list stays a non-nil empty one.
func TestPeerFitItemsKeepsWhatFits(t *testing.T) {
	items := []string{strings.Repeat("a", 10), strings.Repeat("b", 10), strings.Repeat("c", 10)}
	// Each item encodes to 12 bytes with its quotes, so 13 with the separator.
	kept, used, truncated, err := peerFitItems(items, 26)
	if err != nil || len(kept) != 2 || used != 26 || !truncated || kept[1] != items[1] {
		t.Fatalf("budget 26: kept=%d used=%d truncated=%v err=%v", len(kept), used, truncated, err)
	}
	kept, _, truncated, err = peerFitItems(items, 39)
	if err != nil || len(kept) != 3 || truncated {
		t.Fatalf("budget 39: kept=%d truncated=%v err=%v", len(kept), truncated, err)
	}
	empty, _, truncated, err := peerFitItems[string](nil, 10)
	if err != nil || empty == nil || len(empty) != 0 || truncated {
		t.Fatalf("nil list: got %v (nil=%v) truncated=%v err=%v", empty, empty == nil, truncated, err)
	}
}

// peerStateKeys is every key session_state may return. Nothing else may appear.
var peerStateKeys = []string{
	"session_id", "project", "session", "project_settings", "global",
	"main_model", "thinking_level", "permission_mode", "advisor_model", "advisor_enabled",
	"advisor_checkpoints", "auto_continue_enabled",
	"extra_allowed_paths", "skills", "name", "enabled",
	"small_model", "small_model_enabled", "explorer_model", "explorer_model_enabled",
	"context_model", "context_model_enabled", "auto_permission_enabled", "permission_model",
	"speech_summary_model", "speech_summary_enabled", "discovery_enabled", "auto_continue_model",
}

// peerStateDoc runs session_state and decodes the reply as a generic object.
func peerStateDoc(t *testing.T, h *Handler, args string) (string, map[string]any) {
	t.Helper()
	out, err := peerCall(t, h, "session_state", args)
	if err != nil {
		t.Fatalf("session_state %s: %v", args, err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("session_state reply is not a JSON object: %v: %s", err, out)
	}
	return out, doc
}

// collectJSONKeys gathers every object key in a decoded document, at any depth.
func collectJSONKeys(v any, into map[string]bool) {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			into[k] = true
			collectJSONKeys(val, into)
		}
	case []any:
		for _, e := range x {
			collectJSONKeys(e, into)
		}
	}
}

// TestPeerSessionStateAllowlist: session_state returns only the listed fields and
// never a key that names a secret. The config as a whole is never serialised.
func TestPeerSessionStateAllowlist(t *testing.T) {
	setHomeTree(t, t.TempDir())
	fx := newPeerReadFixture(t)
	out, doc := peerStateDoc(t, fx.h, `{"session_id":"`+fx.id+`"}`)

	keys := map[string]bool{}
	collectJSONKeys(doc, keys)
	allowed := map[string]bool{}
	for _, k := range peerStateKeys {
		allowed[k] = true
	}
	for k := range keys {
		if !allowed[k] {
			t.Fatalf("session_state returned key %q, which is not in the allowlist: %s", k, out)
		}
		for _, bad := range []string{"api", "token", "key", "secret", "password"} {
			if strings.Contains(strings.ToLower(k), bad) {
				t.Fatalf("session_state returned a secret-looking key %q: %s", k, out)
			}
		}
	}
	for _, want := range []string{"session", "project_settings", "global", "small_model", "discovery_enabled", "auto_continue_model"} {
		if !keys[want] {
			t.Fatalf("session_state omitted %q: %s", want, out)
		}
	}
}

// TestPeerSessionStateScopes: a project-only call has no session part, and a
// session call carries its project's extra paths and skills too.
func TestPeerSessionStateScopes(t *testing.T) {
	setHomeTree(t, t.TempDir())
	fx := newPeerReadFixture(t)
	_, doc := peerStateDoc(t, fx.h, `{"project":"`+fx.root+`"}`)
	if _, ok := doc["session"]; ok {
		t.Fatalf("a project-only call returned a session part: %v", doc)
	}
	if _, ok := doc["project_settings"].(map[string]any); !ok {
		t.Fatalf("project_settings missing for a project call: %v", doc)
	}
	_, doc = peerStateDoc(t, fx.h, `{"session_id":"`+fx.id+`"}`)
	if _, ok := doc["session"].(map[string]any); !ok {
		t.Fatalf("session part missing for a session_id: %v", doc)
	}
	ps, _ := doc["project_settings"].(map[string]any)
	if ps == nil || ps["extra_allowed_paths"] == nil || ps["skills"] == nil {
		t.Fatalf("session call lacks its project's extra paths or skills: %v", doc)
	}
}

// TestPeerSessionStateRefusesUnknownProject: an unregistered project, a missing
// scope, both scopes and an unknown session are each refused.
func TestPeerSessionStateRefusesUnknownProject(t *testing.T) {
	setHomeTree(t, t.TempDir())
	fx := newPeerReadFixture(t)
	cases := []struct {
		name string
		args string
		want string
	}{
		{"unknown project", `{"project":"/not/registered"}`, "not a registered project root"},
		{"no scope", `{}`, "session_id or project is required"},
		{"both scopes", `{"session_id":"` + fx.id + `","project":"` + fx.root + `"}`, "not both"},
		{"unknown session", `{"session_id":"ses_does_not_exist_zz9"}`, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := peerCall(t, fx.h, "session_state", c.args)
			if err == nil {
				t.Fatalf("%s: session_state succeeded, want a refusal", c.name)
			}
			if c.want != "" && !strings.Contains(err.Error(), c.want) {
				t.Fatalf("%s: error %q does not contain %q", c.name, err.Error(), c.want)
			}
		})
	}
}

// TestPeerSessionStateSortsLists: extra paths and skills come back sorted, whatever
// order they were added in.
func TestPeerSessionStateSortsLists(t *testing.T) {
	setHomeTree(t, t.TempDir())
	fx := newPeerReadFixture(t)
	skill.InvalidateSkillCache()
	t.Cleanup(skill.InvalidateSkillCache)
	writeServerSkill(t, fx.root, "zeta-helper")
	writeServerSkill(t, fx.root, "alpha-helper")
	for _, d := range []string{t.TempDir(), t.TempDir()} {
		if _, err := peerCall(t, fx.h, "extra_dir_add", `{"project":"`+fx.root+`","path":"`+d+`"}`); err != nil {
			t.Fatalf("add %s: %v", d, err)
		}
	}
	_, doc := peerStateDoc(t, fx.h, `{"project":"`+fx.root+`"}`)
	ps := doc["project_settings"].(map[string]any)
	var paths, names []string
	for _, p := range ps["extra_allowed_paths"].([]any) {
		paths = append(paths, p.(string))
	}
	for _, s := range ps["skills"].([]any) {
		names = append(names, s.(map[string]any)["name"].(string))
	}
	if len(paths) < 2 || !sort.StringsAreSorted(paths) {
		t.Fatalf("extra_allowed_paths = %v, want at least two, sorted", paths)
	}
	if !sort.StringsAreSorted(names) {
		t.Fatalf("skills = %v, want sorted by name", names)
	}
}

// TestPeerSessionStateReflectsExtraDirAndSkill: a directory added with
// extra_dir_add and a skill turned off with skill_set_enabled both show in the
// next session_state call of the same project.
func TestPeerSessionStateReflectsExtraDirAndSkill(t *testing.T) {
	setHomeTree(t, t.TempDir())
	fx := newPeerReadFixture(t)
	skill.InvalidateSkillCache()
	t.Cleanup(skill.InvalidateSkillCache)
	writeServerSkill(t, fx.root, "zeta-helper")
	dir := t.TempDir()
	args := `{"project":"` + fx.root + `"}`

	stateOf := func() ([]string, map[string]bool) {
		_, doc := peerStateDoc(t, fx.h, args)
		ps := doc["project_settings"].(map[string]any)
		var paths []string
		for _, p := range ps["extra_allowed_paths"].([]any) {
			paths = append(paths, p.(string))
		}
		enabled := map[string]bool{}
		for _, s := range ps["skills"].([]any) {
			m := s.(map[string]any)
			enabled[m["name"].(string)] = m["enabled"].(bool)
		}
		return paths, enabled
	}

	paths, enabled := stateOf()
	for _, p := range paths {
		if sameExtraRoot(p, dir) {
			t.Fatalf("extra path %s listed before it was added", dir)
		}
	}
	if !enabled["zeta-helper"] {
		t.Fatalf("zeta-helper should be enabled before the toggle: %v", enabled)
	}

	if _, err := peerCall(t, fx.h, "extra_dir_add", `{"project":"`+fx.root+`","path":"`+dir+`"}`); err != nil {
		t.Fatalf("extra_dir_add: %v", err)
	}
	if _, err := peerCall(t, fx.h, "skill_set_enabled", `{"project":"`+fx.root+`","name":"zeta-helper","enabled":false}`); err != nil {
		t.Fatalf("skill_set_enabled: %v", err)
	}

	paths, enabled = stateOf()
	found := false
	for _, p := range paths {
		if sameExtraRoot(p, dir) {
			found = true
		}
	}
	if !found {
		t.Fatalf("extra_allowed_paths %v does not hold the added %s", paths, dir)
	}
	if enabled["zeta-helper"] {
		t.Fatalf("zeta-helper still enabled after skill_set_enabled false: %v", enabled)
	}
}

// TestPeerSessionStateGlobalFieldsMatchWrites: the global fields read back the
// values session_setting wrote, so the read and the write agree.
func TestPeerSessionStateGlobalFieldsMatchWrites(t *testing.T) {
	setHomeTree(t, t.TempDir())
	fx := newPeerReadFixture(t)
	for _, args := range []string{
		`{"setting":"explorer_enabled","value":true}`,
		`{"setting":"explorer_model","value":"openai/gpt-4o"}`,
		`{"setting":"discovery_enabled","value":true}`,
	} {
		if _, err := peerCall(t, fx.h, "session_setting", args); err != nil {
			t.Fatalf("session_setting %s: %v", args, err)
		}
	}
	_, doc := peerStateDoc(t, fx.h, `{"project":"`+fx.root+`"}`)
	g := doc["global"].(map[string]any)
	want := map[string]any{
		"explorer_model":         "openai/gpt-4o",
		"explorer_model_enabled": true,
		"discovery_enabled":      true,
	}
	for k, v := range want {
		if !reflect.DeepEqual(g[k], v) {
			t.Fatalf("global %s = %v, want %v (global %v)", k, g[k], v, g)
		}
	}
}
