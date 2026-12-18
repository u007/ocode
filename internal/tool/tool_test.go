package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/lsp"
	"github.com/u007/ocode/internal/paths"
)

// expectedBuiltinTools lists the canonical tool names in the order they
// must appear. Any addition or removal from InitBuiltinTools must update
// this list — it is the single source of truth for "what tools exist".
var expectedBuiltinTools = []string{
	"sqlite_schema",
	"sqlite_query",
	"sqlite_exec",
	"chat_accounts",
	"chat_list_chats",
	"chat_read_messages",
	"chat_search_messages",
	"chat_send",
	"cloud_storage",
	"read",
	"undo_file_change",
	"write",
	"replace_lines",
	"delete",
	"glob",
	"grep",
	"bash",
	"edit",
	"multiedit",
	"multi_file_edit",
	"apply_patch",
	"todowrite",
	"todoread",
	"todo_update",
	"skill",
	"question",
	"webfetch",
	"websearch",
	"load_skill",
	"repo_clone",
	"repo_overview",
	"plan_enter",
	"plan_exit",
	"list",
	"lsp",
	"lsp_diagnostics",
	"format",
	"github_pr",
	"github_issue",
	"github_workflow",
	"ocr",
	"imagegen",
	"videogen",
	"audiogen",
	"preview_open",
	"viewer_control",
	"ui_render",
	"ui_ask",
}

// ast and ast_grep are conditionally appended; they are tested separately
// in TestBuiltinToolsIncludesConditionalNames.

func TestInitBuiltinToolsReturnsAllTools(t *testing.T) {
	lspMgr := lsp.NewManager(".")
	tools := InitBuiltinTools(lspMgr, nil, nil)

	// Collect unconditionally-registered names up to the conditional append
	// point. We verify the full conditional set separately below.
	got := make([]string, 0, len(tools))
	for _, tt := range tools {
		got = append(got, tt.Name())
	}

	// Check all expected tools are present (regardless of conditional adds).
	for _, want := range expectedBuiltinTools {
		found := false
		for _, g := range got {
			if g == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("InitBuiltinTools missing expected tool %q", want)
		}
	}

	// Verify no unexpected tools either.
	for _, g := range got {
		if g == "ast" || g == "ast_grep" || g == "rgrep" {
			continue // handled by TestBuiltinToolsIncludesConditionalNames
		}
		found := false
		for _, want := range expectedBuiltinTools {
			if g == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("InitBuiltinTools returned unexpected tool %q", g)
		}
	}
}

// Every built-in must return the canonical FLAT descriptor
// ({name, description, parameters}). The OpenAI transport reshapes it into the
// nested {type:function, function:{...}} form; the Anthropic transport reads
// name/parameters directly with no nested-form normalization. preview_open used
// to return the nested form, so it reached Anthropic as an empty name with a
// nil input_schema and every Anthropic-protocol request was rejected 400.
func TestBuiltinToolDefinitionsAreFlat(t *testing.T) {
	for _, tl := range InitBuiltinTools(nil, nil, nil) {
		d := tl.Definition()
		if _, nested := d["function"]; nested {
			t.Errorf("%s: Definition must be flat; found nested \"function\" object", tl.Name())
		}
		name, _ := d["name"].(string)
		if name != tl.Name() {
			t.Errorf("%s: Definition name = %q, want %q", tl.Name(), name, tl.Name())
		}
		if _, ok := d["parameters"].(map[string]interface{}); !ok {
			t.Errorf("%s: Definition parameters must be a JSON object, got %T", tl.Name(), d["parameters"])
		}
	}
}

func TestBuiltinToolsIncludesConditionalNames(t *testing.T) {
	lspMgr := lsp.NewManager(".")
	tools := InitBuiltinTools(lspMgr, nil, nil)

	got := make([]string, 0, len(tools))
	for _, tt := range tools {
		got = append(got, tt.Name())
	}

	hasAST := false
	hasAstGrep := false
	hasRgrep := false
	rgrepCount := 0
	for _, g := range got {
		if g == "ast" {
			hasAST = true
		}
		if g == "ast_grep" {
			hasAstGrep = true
		}
		if g == "rgrep" {
			hasRgrep = true
			rgrepCount++
		}
	}

	// ast is included when LSP is installed on PATH (varies per environment).
	// We can't predict it here, but verify it's present at most once.
	astCount := 0
	for _, g := range got {
		if g == "ast" {
			astCount++
		}
	}
	if astCount > 1 {
		t.Errorf("ast appears %d times (should be 0 or 1)", astCount)
	}

	// ast_grep requires plugins.ast to be enabled; nil config means disabled,
	// so it should NOT appear.
	if hasAstGrep {
		t.Error("ast_grep should not be present when config is nil (plugins.ast disabled)")
	}

	// rgrep is included when the rg binary resolves, and at most once. The
	// test environment may or may not have ripgrep on PATH, so only the
	// duplicate invariant is asserted here.
	if rgrepCount > 1 {
		t.Errorf("rgrep appears %d times (should be 0 or 1)", rgrepCount)
	}

	// ast is included when lsp.AnyServerInstalled() is true.
	_ = hasAST // environment-dependent; just check it didn't duplicate
	_ = hasRgrep
}

func TestToolResultCacheDirWindowsFallbackUsesLocalAppData(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows-specific path behavior")
	}
	base := filepath.Join(`C:\`, "Users", "tester", "AppData", "Local")
	t.Setenv("XDG_STATE_HOME", "")
	t.Setenv("LOCALAPPDATA", base)
	if got, want := toolResultCacheDir(), filepath.Join(base, "opencode", "tool-results"); got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

func TestFileTools(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "tool-test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	origWd, _ := os.Getwd()
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(origWd) //nolint:errcheck

	content := "hello world"

	writeTool := WriteTool{}
	writeArgs, _ := json.Marshal(map[string]string{
		"path":    "test.txt",
		"content": content,
	})
	if _, err = writeTool.Execute(writeArgs); err != nil {
		t.Fatalf("WriteTool failed: %v", err)
	}

	readTool := ReadTool{}
	readArgs, _ := json.Marshal(map[string]string{
		"path": "test.txt",
	})
	res, err := readTool.Execute(readArgs)
	if err != nil {
		t.Fatalf("ReadTool failed: %v", err)
	}
	wantRead := "1\thello world\n"
	if res != wantRead {
		t.Errorf("expected %s, got %s", wantRead, res)
	}

	badArgs, _ := json.Marshal(map[string]string{"path": "../../../etc/passwd"})
	if _, err := readTool.Execute(badArgs); err == nil {
		t.Error("expected error for path traversal, got nil")
	}
}

// TestReadToolOffsetLimitAliases guards against the silent-pagination bug where
// a model emits Claude-Code-style {offset, limit} keys (instead of
// start_line/end_line). Previously Execute ignored them, so every paginated
// read returned lines 1..50 again — an infinite reread loop in sub-agents.
func TestReadToolOffsetLimitAliases(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "tool-test-read")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	origWd, _ := os.Getwd()
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(origWd) //nolint:errcheck

	// 100 lines: "line1".."line100".
	var b strings.Builder
	for i := 1; i <= 100; i++ {
		fmt.Fprintf(&b, "line%d\n", i)
	}
	writeArgs, _ := json.Marshal(map[string]string{"path": "big.txt", "content": b.String()})
	if _, err := (WriteTool{}).Execute(writeArgs); err != nil {
		t.Fatalf("WriteTool failed: %v", err)
	}

	readTool := ReadTool{}

	// offset/limit aliases must advance and bound the window: lines 51..60.
	readArgs, _ := json.Marshal(struct {
		Path   string `json:"path"`
		Offset int    `json:"offset"`
		Limit  int    `json:"limit"`
	}{"big.txt", 51, 10})
	res, err := readTool.Execute(readArgs)
	if err != nil {
		t.Fatalf("ReadTool failed: %v", err)
	}
	if !strings.Contains(res, "51\tline51\n") {
		t.Errorf("offset=51 should return line 51, got:\n%s", res)
	}
	if strings.Contains(res, "1\tline1\n") {
		t.Errorf("offset=51 must NOT return line 1 (the reread bug), got:\n%s", res)
	}
	if strings.Contains(res, "61\tline61\n") {
		t.Errorf("limit=10 must stop at line 60, got:\n%s", res)
	}
	if !strings.Contains(res, "60\tline60\n") {
		t.Errorf("limit=10 from offset=51 should include line 60, got:\n%s", res)
	}
}

func TestReadToolImageReturnsStubNotBinary(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "tool-test-img")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	origWd, _ := os.Getwd()
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(origWd) //nolint:errcheck

	// A 3x2 PNG written straight to disk.
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("pic.png", buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	readArgs, _ := json.Marshal(map[string]string{"path": "pic.png"})

	// Text path must return a description, never split binary into "lines".
	res, err := (ReadTool{}).Execute(readArgs)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(res, "image file: pic.png") || !strings.Contains(res, "3x2") || !strings.Contains(res, "image/png") {
		t.Errorf("stub missing expected fields, got: %q", res)
	}
	if strings.Contains(res, "1\t") {
		t.Errorf("image must not be rendered as numbered text lines, got: %q", res)
	}

	// ExecuteImage returns the raw bytes and sniffed mime for the vision path.
	raw, mime, err := (ReadTool{}).ExecuteImage(readArgs)
	if err != nil {
		t.Fatalf("ExecuteImage: %v", err)
	}
	if mime != "image/png" {
		t.Errorf("mime = %q, want image/png", mime)
	}
	if !bytes.Equal(raw, buf.Bytes()) {
		t.Errorf("ExecuteImage returned %d bytes, want the %d source bytes", len(raw), buf.Len())
	}
}

func TestReadToolNonImageIsNotSniffedAsImage(t *testing.T) {
	if got := sniffImageMIME([]byte("package main\n\nfunc main() {}\n")); got != "" {
		t.Errorf("Go source sniffed as image: %q", got)
	}
}

func TestWriteToolAllowsTempDirOutsideWorkspace(t *testing.T) {
	workspace := t.TempDir()
	targetRoot := t.TempDir()

	origWd, _ := os.Getwd()
	if err := os.Chdir(workspace); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(origWd) //nolint:errcheck

	want := "hello temp"
	target := filepath.Join(targetRoot, "temp.txt")
	args, _ := json.Marshal(map[string]string{
		"path":    target,
		"content": want,
	})

	if _, err := (WriteTool{}).Execute(args); err != nil {
		t.Fatalf("expected temp-dir write to succeed, got %v", err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read temp file: %v", err)
	}
	if string(got) != want {
		t.Fatalf("expected %q, got %q", want, string(got))
	}
}

func TestConfinedPathAllowsConfiguredExtraRoot(t *testing.T) {
	workspace := t.TempDir()
	extra := t.TempDir()

	origWd, _ := os.Getwd()
	if err := os.Chdir(workspace); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(origWd) //nolint:errcheck

	setExtraAllowedPaths([]string{extra})
	t.Cleanup(func() { setExtraAllowedPaths(nil) })

	target := filepath.Join(extra, "allowed.txt")
	if err := os.WriteFile(target, []byte("ok"), 0644); err != nil {
		t.Fatal(err)
	}

	if _, err := confinedPath(context.Background(), target); err != nil {
		t.Fatalf("expected path to be allowed, got error: %v", err)
	}
}

func TestAddExtraAllowedPath_AllowsNonexistentRootThenConfinesInsideIt(t *testing.T) {
	workspace := t.TempDir()
	extraBase := t.TempDir()
	nonexistentRoot := filepath.Join(extraBase, "newdir")

	origWd, _ := os.Getwd()
	if err := os.Chdir(workspace); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(origWd) //nolint:errcheck

	setExtraAllowedPaths(nil)
	t.Cleanup(func() { setExtraAllowedPaths(nil) })

	if ok := AddExtraAllowedPath(nonexistentRoot); !ok {
		t.Fatalf("expected AddExtraAllowedPath to accept nonexistent root %q", nonexistentRoot)
	}
	if err := os.MkdirAll(nonexistentRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(nonexistentRoot, "allowed.txt")
	if err := os.WriteFile(target, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := confinedPath(context.Background(), target); err != nil {
		t.Fatalf("expected path under newly-added root to be allowed, got error: %v", err)
	}
}

func TestRemoveExtraAllowedPath_RemovesOnlyAddedRoot(t *testing.T) {
	workspace := t.TempDir()
	extra := t.TempDir()

	origWd, _ := os.Getwd()
	if err := os.Chdir(workspace); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(origWd) //nolint:errcheck

	setExtraAllowedPaths(nil)
	t.Cleanup(func() { setExtraAllowedPaths(nil) })

	if ok := AddExtraAllowedPath(extra); !ok {
		t.Fatalf("expected AddExtraAllowedPath to succeed for %q", extra)
	}
	if !HasExtraAllowedPath(extra) {
		t.Fatalf("expected %q in extra allowlist", extra)
	}
	if !RemoveExtraAllowedPath(extra) {
		t.Fatalf("expected %q to be removed", extra)
	}
	if HasExtraAllowedPath(extra) {
		t.Fatalf("did not expect %q in allowlist after removal", extra)
	}
}

func TestTemporaryAllowedPath_ReferenceCounted(t *testing.T) {
	setExtraAllowedPaths(nil)
	t.Cleanup(func() { setExtraAllowedPaths(nil) })

	root := filepath.Join(t.TempDir(), "outside")
	if ok := AcquireTemporaryAllowedPath(root); !ok {
		t.Fatalf("expected first temporary acquire to succeed")
	}
	if ok := AcquireTemporaryAllowedPath(root); !ok {
		t.Fatalf("expected second temporary acquire to succeed")
	}
	if !HasExtraAllowedPath(root) {
		t.Fatalf("expected %q to be temporarily allowed", root)
	}
	if !ReleaseTemporaryAllowedPath(root) {
		t.Fatalf("expected first temporary release to succeed")
	}
	if !HasExtraAllowedPath(root) {
		t.Fatalf("expected %q to remain allowed after one release", root)
	}
	if !ReleaseTemporaryAllowedPath(root) {
		t.Fatalf("expected second temporary release to succeed")
	}
	if HasExtraAllowedPath(root) {
		t.Fatalf("did not expect %q to remain allowed after final release", root)
	}
}

func TestTemporaryRelease_DoesNotRemovePersistentRoot(t *testing.T) {
	setExtraAllowedPaths(nil)
	t.Cleanup(func() { setExtraAllowedPaths(nil) })

	root := filepath.Join(t.TempDir(), "outside")
	if ok := AddExtraAllowedPath(root); !ok {
		t.Fatalf("expected persistent add to succeed")
	}
	if ok := AcquireTemporaryAllowedPath(root); !ok {
		t.Fatalf("expected temporary acquire to succeed")
	}
	if !ReleaseTemporaryAllowedPath(root) {
		t.Fatalf("expected temporary release to succeed")
	}
	if !HasExtraAllowedPath(root) {
		t.Fatalf("expected persistent root %q to remain allowed", root)
	}
}

func TestMultiEditToolSequentialReplaceAndDiff(t *testing.T) {
	tmpDir := t.TempDir()
	origWd, _ := os.Getwd()
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(origWd) //nolint:errcheck

	path := "sample.txt"
	if err := os.WriteFile(path, []byte("alpha\nbeta\nalpha\n"), 0644); err != nil {
		t.Fatal(err)
	}

	tool := MultiEditTool{}
	args, _ := json.Marshal(map[string]interface{}{
		"file_path": path,
		"edits": []map[string]interface{}{
			{"oldString": "beta", "newString": "gamma"},
			{"oldString": "alpha", "newString": "delta", "replaceAll": true},
		},
	})

	res, err := tool.Execute(args)
	if err != nil {
		t.Fatalf("MultiEditTool failed: %v", err)
	}
	if !strings.HasPrefix(res, "DIFF:"+path) {
		t.Fatalf("expected diff output, got %q", res)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "delta\ngamma\ndelta\n" {
		t.Fatalf("unexpected file contents: %q", string(got))
	}
}

func TestMultiEditToolCreateNewFile(t *testing.T) {
	tmpDir := t.TempDir()
	origWd, _ := os.Getwd()
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(origWd) //nolint:errcheck

	path := "new.txt"
	tool := MultiEditTool{}
	args, _ := json.Marshal(map[string]interface{}{
		"file_path": path,
		"edits": []map[string]interface{}{
			{"oldString": "", "newString": "hello\nworld\n"},
			{"oldString": "world", "newString": "gopher"},
		},
	})

	if _, err := tool.Execute(args); err != nil {
		t.Fatalf("MultiEditTool create failed: %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "hello\ngopher\n" {
		t.Fatalf("unexpected created file contents: %q", string(got))
	}
}

func TestMultiEditToolMultipleMatchesRequireReplaceAll(t *testing.T) {
	tmpDir := t.TempDir()
	origWd, _ := os.Getwd()
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(origWd) //nolint:errcheck

	path := "repeat.txt"
	if err := os.WriteFile(path, []byte("x\nx\n"), 0644); err != nil {
		t.Fatal(err)
	}

	tool := MultiEditTool{}
	args, _ := json.Marshal(map[string]interface{}{
		"file_path": path,
		"edits": []map[string]interface{}{
			{"oldString": "x", "newString": "y"},
		},
	})

	_, err := tool.Execute(args)
	if err == nil || !strings.Contains(err.Error(), "Found multiple matches for oldString") {
		t.Fatalf("expected multiple match error, got %v", err)
	}
}

func TestMultiFileEditToolAcrossFiles(t *testing.T) {
	tmpDir := t.TempDir()
	origWd, _ := os.Getwd()
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(origWd) //nolint:errcheck

	if err := os.WriteFile("a.txt", []byte("foo\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("b.txt", []byte("bar\nbar\n"), 0644); err != nil {
		t.Fatal(err)
	}

	tool := MultiFileEditTool{}
	args, _ := json.Marshal(map[string]interface{}{
		"edits": []map[string]interface{}{
			{"path": "a.txt", "search": "foo", "replace": "baz"},
			{"path": "b.txt", "search": "bar", "replace": "qux", "replace_all": true},
		},
	})

	res, err := tool.Execute(args)
	if err != nil {
		t.Fatalf("MultiFileEditTool failed: %v", err)
	}
	if !strings.Contains(res, "2 edits across 2 file(s)") {
		t.Fatalf("unexpected result: %q", res)
	}

	gotA, _ := os.ReadFile("a.txt")
	gotB, _ := os.ReadFile("b.txt")
	if string(gotA) != "baz\n" || string(gotB) != "qux\nqux\n" {
		t.Fatalf("unexpected contents: a=%q b=%q", string(gotA), string(gotB))
	}
}

// A multiedit-shaped call (top-level path, oldString/newString edits) must be
// rejected with a schema error, not "cannot read : ... is a directory".
func TestMultiFileEditToolRejectsWrongSchema(t *testing.T) {
	tmpDir := t.TempDir()
	origWd, _ := os.Getwd()
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(origWd) //nolint:errcheck

	if err := os.WriteFile("config.py", []byte("PORT = 8080\n"), 0644); err != nil {
		t.Fatal(err)
	}

	tool := MultiFileEditTool{}
	args, _ := json.Marshal(map[string]interface{}{
		"path": "config.py",
		"edits": []map[string]interface{}{
			{"oldString": "PORT = 8080", "newString": "PORT = 9090"},
		},
	})

	_, err := tool.Execute(args)
	if err == nil || !strings.Contains(err.Error(), "edit 1: missing required field(s)") {
		t.Fatalf("expected schema error, got %v", err)
	}
	if !strings.Contains(err.Error(), "multiedit shape") {
		t.Fatalf("schema error must name the multiedit shape so the model can self-correct, got %v", err)
	}
	got, _ := os.ReadFile("config.py")
	if string(got) != "PORT = 8080\n" {
		t.Fatalf("file must be untouched, got %q", string(got))
	}
}

func TestExpandTilde(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("cannot determine home directory")
	}

	tests := []struct {
		input string
		want  string
	}{
		{"~/foo", filepath.Join(home, "foo")},
		{"~", home},
		{"~/", home},
		{"~/path/to/file.txt", filepath.Join(home, "path/to/file.txt")},
		{"./relative", "./relative"},
		{"/absolute/path", "/absolute/path"},
		{"relative/path", "relative/path"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := expandTilde(tt.input)
			if got != tt.want {
				t.Errorf("expandTilde(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestConfinedPathExpandsTildeToToolResults(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("cannot determine home directory")
	}

	// confinedPath should accept ~/... paths that resolve into allowed roots
	// such as the tool-results cache directory.
	p := filepath.Join("~", ".local", "state", "opencode", "tool-results")
	got, err := confinedPath(context.Background(), p)
	if err != nil {
		t.Fatalf("confinedPath(%q) error: %v", p, err)
	}
	want := filepath.Join(home, ".local", "state", "opencode", "tool-results")
	if got != want {
		t.Errorf("confinedPath(%q) = %q, want %q", p, got, want)
	}
}

// isolateConfigHome points HOME at a temp dir so paths.GlobalConfigDir()
// resolves to <home>/.config/opencode without touching the live config.
//
// The home lives under the package source dir, NOT t.TempDir(): temp dirs
// (and on macOS the per-user /var/folders T dir regardless of $TMPDIR) are
// pre-authorized roots, so a test home there would make every path under it
// (including the boundary cases) vacuously allowed. TMPDIR stays at its
// ambient value: re-pointing it (e.g. at a second t.TempDir) would recruit a
// second pre-authorized root and let the boundary cases escape through it;
// see TestConfinedPathAllowsGlobalConfigDir.
func isolateConfigHome(t *testing.T) {
	t.Helper()
	home, err := os.MkdirTemp(".", ".isolated-home-")
	if err != nil {
		t.Fatal(err)
	}
	home, err = filepath.Abs(home)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
}

func TestConfinedPathAllowsGlobalConfigDir(t *testing.T) {
	isolateConfigHome(t)
	cfgDir, err := paths.GlobalConfigDir()
	if err != nil {
		t.Fatalf("GlobalConfigDir() error: %v", err)
	}
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Scope the call to an unrelated workdir so workDir containment cannot
	// vacuously allow the boundary paths below: only the config-dir-exactness
	// may pass them. The context workdir must exist (confinedPath resolves
	// it); a sibling temp dir keeps the isolated home outside of it.
	ctx := WithWorkDir(context.Background(), t.TempDir())

	// Children of the config dir must pass confinement — the auto-LLM
	// permission layer pre-authorizes this root, so a hard "outside the
	// working directory" error here would make the grant unexecutable.
	target := filepath.Join(cfgDir, "ocodeconfig.json")
	got, err := confinedPath(ctx, target)
	if err != nil {
		t.Fatalf("confinedPath(%q) error: %v", target, err)
	}
	if filepath.Base(got) != "ocodeconfig.json" {
		t.Fatalf("confinedPath(%q) = %q", target, got)
	}

	// Boundary: the parent ~/.config itself and sibling dirs stay confined.
	// The isolated home sits under the package dir (NOT t.TempDir) so ambient
	// temp pre-authorization cannot vacuously allow these boundary paths.
	parent := filepath.Dir(cfgDir)
	sibling := filepath.Join(parent, "other-app")
	if err := os.MkdirAll(sibling, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(parent, "secrets"), filepath.Join(sibling, "conf")} {
		if _, err := confinedPath(ctx, p); err == nil {
			t.Errorf("confinedPath(%q) must fail: scope leak beyond ~/.config/opencode", p)
		}
	}
}

func TestResolveSearchRootAllowsGlobalConfigDir(t *testing.T) {
	isolateConfigHome(t)
	cfgDir, err := paths.GlobalConfigDir()
	if err != nil {
		t.Fatalf("GlobalConfigDir() error: %v", err)
	}
	skills := filepath.Join(cfgDir, "skills")
	if err := os.MkdirAll(skills, 0o755); err != nil {
		t.Fatal(err)
	}

	ctx := WithWorkDir(context.Background(), t.TempDir())
	got, err := resolveSearchRoot(ctx, skills)
	if err != nil {
		t.Fatalf("resolveSearchRoot(%q) error: %v", skills, err)
	}
	want, err := filepath.EvalSymlinks(skills)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(got) != filepath.Clean(want) {
		t.Fatalf("resolveSearchRoot(%q) = %q, want %q", skills, got, want)
	}

	// The parent ~/.config itself must stay outside search scope.
	if _, err := resolveSearchRoot(ctx, filepath.Dir(cfgDir)); err == nil {
		t.Errorf("resolveSearchRoot(%q) must fail: only ~/.config/opencode is pre-authorized", filepath.Dir(cfgDir))
	}
}

func TestConfinedPathAllowsGitIgnoreFiles(t *testing.T) {
	isolateConfigHome(t)
	// Scope the call to an unrelated workdir so workDir containment cannot
	// vacuously allow the boundary paths below: only the git-ignore
	// exact-file match may pass them. The context workdir must exist
	// (confinedPath resolves it); a sibling temp dir keeps the isolated home
	// outside of it.
	ctx := WithWorkDir(context.Background(), t.TempDir())
	files := paths.GitIgnoreFiles()
	if len(files) == 0 {
		t.Fatal("GitIgnoreFiles() returned no candidates")
	}
	for _, f := range files {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("*.log\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := confinedPath(ctx, f)
		if err != nil {
			t.Fatalf("confinedPath(%q) error: %v", f, err)
		}
		if filepath.Base(got) != filepath.Base(f) {
			t.Fatalf("confinedPath(%q) = %q", f, got)
		}
		if err := os.Remove(f); err != nil {
			t.Fatal(err)
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		home,
		filepath.Join(home, ".config"),
		filepath.Join(home, ".config", "other-app", "file"),
	} {
		if _, err := confinedPath(ctx, p); err == nil {
			t.Errorf("confinedPath(%q) must fail: git-ignore scope is exact files", p)
		}
	}
}

func TestResolveSearchRootAllowsGitIgnoreFiles(t *testing.T) {
	isolateConfigHome(t)
	files := paths.GitIgnoreFiles()
	if len(files) == 0 {
		t.Fatal("GitIgnoreFiles() returned no candidates")
	}
	target := files[0]
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("*.log\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(target) })

	ctx := WithWorkDir(context.Background(), t.TempDir())
	got, err := resolveSearchRoot(ctx, target)
	if err != nil {
		t.Fatalf("resolveSearchRoot(%q) error: %v", target, err)
	}
	want, err := filepath.EvalSymlinks(target)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(got) != filepath.Clean(want) {
		t.Fatalf("resolveSearchRoot(%q) = %q, want %q", target, got, want)
	}

	// The parent dir of the ignore file stays outside search scope.
	if _, err := resolveSearchRoot(ctx, filepath.Dir(target)); err == nil {
		t.Errorf("resolveSearchRoot(%q) must fail: git-ignore scope is the exact file", filepath.Dir(target))
	}
}

// TestNormalizeLazyDirResolvesMissingCacheDir: cache dirs are created on first
// write, so their sandbox root must resolve before they exist. Contract: ACTUAL
// PATH (asserts the resolver output, symlinks resolved through the existing
// ancestor), HARMLESS (everything lives under t.TempDir), CROSS-PLATFORM (no
// OS-specific separators or build tags).
func TestNormalizeLazyDirResolvesMissingCacheDir(t *testing.T) {
	base := t.TempDir()
	resolvedBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(base, "opencode", "tool-results")
	got, ok := normalizeLazyDir(missing)
	if !ok {
		t.Fatalf("normalizeLazyDir(%q) unresolvable", missing)
	}
	if want := filepath.Join(resolvedBase, "opencode", "tool-results"); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("resolver must not create the dir, stat err=%v", err)
	}
	// Existing dir resolves identically to normalizeRootPath.
	if err := os.MkdirAll(missing, 0o755); err != nil {
		t.Fatal(err)
	}
	strict, ok := normalizeRootPath(missing)
	if !ok || strict != got {
		t.Fatalf("existing dir: normalizeRootPath=%q ok=%v, normalizeLazyDir=%q", strict, ok, got)
	}
}

func TestSetExtraAllowedPaths_ExpandsLeadingTilde(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	project := filepath.Join(home, "www", "proj")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}

	setExtraAllowedPaths([]string{"~/www/proj"})
	t.Cleanup(func() { setExtraAllowedPaths(nil) })

	want, err := filepath.EvalSymlinks(project)
	if err != nil {
		t.Fatal(err)
	}
	roots := getExtraAllowedRoots()
	if len(roots) != 1 || roots[0] != want {
		t.Fatalf("extra roots = %v, want [%s]", roots, want)
	}
}
