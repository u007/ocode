package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// activeCwdFixture is a project root with a chat folder (a subfolder of it)
// and a sibling directory inside the project. Paths are symlink-resolved so
// they compare equal to what the tools return on macOS (/var is /private/var).
type activeCwdFixture struct {
	root    string
	sub     string
	sibling string
}

// projectFixtureDir returns a symlink-resolved directory that is NOT under a
// temp root. pathscope exempts every temp root from scope checks, so a project
// under t.TempDir would make containment checks pass for any path. The
// directory is created inside the package directory and removed by t.Cleanup.
func projectFixtureDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp(".", "activecwd-")
	if err != nil {
		t.Fatalf("MkdirTemp: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	return resolvedDir(t, abs)
}

func newActiveCwdFixture(t *testing.T) activeCwdFixture {
	t.Helper()
	root := projectFixtureDir(t)
	f := activeCwdFixture{
		root:    root,
		sub:     filepath.Join(root, "web"),
		sibling: filepath.Join(root, "docs"),
	}
	for _, d := range []string{f.sub, f.sibling} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("MkdirAll(%q): %v", d, err)
		}
	}
	return f
}

// chatCtx is the tool context an agent builds for a chat whose project root is
// f.root and whose chat folder is acd ("" for none).
func chatCtx(f activeCwdFixture, acd string) context.Context {
	return WithActiveCwd(WithWorkDir(context.Background(), f.root), acd)
}

// TestActiveCwd_BashStartsInChatFolder: a bash command starts in the chat
// folder, and with no chat folder in ctx it starts in the project root as before.
func TestActiveCwd_BashStartsInChatFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX pwd and bash -c")
	}
	f := newActiveCwdFixture(t)
	bt := BashTool{Procs: NewProcessRegistry()}
	pwdIn := func(ctx context.Context) string {
		t.Helper()
		args, _ := json.Marshal(map[string]string{"command": "pwd -P"})
		out, err := bt.ExecuteCtx(ctx, args)
		if err != nil {
			t.Fatalf("bash pwd: %v", err)
		}
		return strings.TrimSpace(out)
	}
	if got := pwdIn(chatCtx(f, f.sub)); got != f.sub {
		t.Errorf("pwd with chat folder = %q, want %q", got, f.sub)
	}
	if got := pwdIn(chatCtx(f, "")); got != f.root {
		t.Errorf("pwd without chat folder = %q, want project root %q", got, f.root)
	}
}

// TestActiveCwd_RelativeFilePathsResolveFromChatFolder: a relative path
// resolves from the chat folder, while containment stays on the project root:
// "../x" that lands inside the project is allowed, and one that escapes it is not.
func TestActiveCwd_RelativeFilePathsResolveFromChatFolder(t *testing.T) {
	f := newActiveCwdFixture(t)
	ctx := chatCtx(f, f.sub)

	got, err := ConfinedPath(ctx, "notes.txt")
	if err != nil || got != filepath.Join(f.sub, "notes.txt") {
		t.Errorf("ConfinedPath(notes.txt) = %q, %v; want %q", got, err, filepath.Join(f.sub, "notes.txt"))
	}
	got, err = ConfinedPath(ctx, "../docs/readme.md")
	if err != nil || got != filepath.Join(f.sibling, "readme.md") {
		t.Errorf("ConfinedPath(../docs/readme.md) = %q, %v; want %q", got, err, filepath.Join(f.sibling, "readme.md"))
	}
	if _, err := ConfinedPath(ctx, "../../../../../../../../../../../../usr/escape.txt"); err == nil {
		t.Errorf("ConfinedPath must refuse a relative path that escapes the project root")
	}
}

// TestActiveCwd_SearchRootFromChatFolder: the search root for an empty or
// relative path is the chat folder; "../sibling" inside the project is accepted;
// an escape from the project is refused.
func TestActiveCwd_SearchRootFromChatFolder(t *testing.T) {
	f := newActiveCwdFixture(t)
	ctx := chatCtx(f, f.sub)

	if got, err := resolveSearchRoot(ctx, ""); err != nil || got != f.sub {
		t.Errorf("resolveSearchRoot(\"\") = %q, %v; want chat folder %q", got, err, f.sub)
	}
	if got, err := resolveSearchRoot(ctx, "../docs"); err != nil || got != f.sibling {
		t.Errorf("resolveSearchRoot(../docs) = %q, %v; want %q", got, err, f.sibling)
	}
	if got, err := resolveSearchRoot(ctx, f.sibling); err != nil || got != f.sibling {
		t.Errorf("resolveSearchRoot(absolute path in project) = %q, %v; want %q", got, err, f.sibling)
	}
	if got, err := resolveSearchRoot(ctx, "../../../../../../../../../../../../usr"); err == nil {
		t.Errorf("resolveSearchRoot must refuse an escape from the project, got %q", got)
	}
}

// TestActiveCwd_SearchRootWithoutChatFolderUnchanged: with no chat folder the
// search root is the project root, exactly as before the feature.
func TestActiveCwd_SearchRootWithoutChatFolderUnchanged(t *testing.T) {
	f := newActiveCwdFixture(t)
	ctx := chatCtx(f, "")
	if got, err := resolveSearchRoot(ctx, ""); err != nil || got != f.root {
		t.Errorf("resolveSearchRoot(\"\") = %q, %v; want project root %q", got, err, f.root)
	}
	if got, err := resolveSearchRoot(ctx, "web"); err != nil || got != f.sub {
		t.Errorf("resolveSearchRoot(web) = %q, %v; want %q", got, err, f.sub)
	}
}

// TestActiveCwd_SkillLoadsFromProjectRootInChatFolder: a project skill in the
// project root loads for a chat whose folder is a subfolder. Skill lookup is
// keyed on the project root, never the chat folder.
func TestActiveCwd_SkillLoadsFromProjectRootInChatFolder(t *testing.T) {
	skillToolEnv(t)
	f := newActiveCwdFixture(t)
	writeSkillToolFixture(t, filepath.Join(f.root, "skills", "release-notes", "SKILL.md"),
		"---\nname: release-notes\ndescription: d\n---\nWrite the notes.\n")
	out := runSkillTool(t, chatCtx(f, f.sub), "release-notes")
	if !strings.Contains(out, "Write the notes.") {
		t.Errorf("project skill did not load from a chat-folder context:\n%s", out)
	}
}

// TestActiveCwd_ImageDefaultFolderFollowsChatFolder: a generated file with no
// output path lands in the chat folder; the containment check is unchanged.
func TestActiveCwd_ImageDefaultFolderFollowsChatFolder(t *testing.T) {
	f := newActiveCwdFixture(t)
	dir, err := execDirOrCwd(chatCtx(f, f.sub))
	if err != nil || dir != f.sub {
		t.Errorf("execDirOrCwd(chat folder) = %q, %v; want %q", dir, err, f.sub)
	}
	dir, err = execDirOrCwd(chatCtx(f, ""))
	if err != nil || dir != f.root {
		t.Errorf("execDirOrCwd(no chat folder) = %q, %v; want project root %q", dir, err, f.root)
	}
}
