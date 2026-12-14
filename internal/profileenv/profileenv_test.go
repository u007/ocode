package profileenv

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/paths"
)

// setHomeTree points HOME and the XDG variables at one temp home, as
// internal/config's helper does, so the global config and data dirs resolve
// under it on every platform.
func setHomeTree(t *testing.T, home string) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("OCODE_PROFILE", "")
}

// addProjectEntry writes root into the global projects.json with the given
// profile binding ("" = unbound). It writes the file directly rather than via
// internal/projects, which would close an import cycle in this test.
func addProjectEntry(t *testing.T, root, profile string) {
	t.Helper()
	dataDir, err := paths.GlobalDataDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dataDir, "projects.json")
	var list []map[string]string
	if raw, err := os.ReadFile(file); err == nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, &list); err != nil {
			t.Fatal(err)
		}
	}
	list = append(list, map[string]string{"path": root, "profile": profile})
	raw, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// bindProject saves the profile, creates the project root and binds it.
func bindProject(t *testing.T, profile string, delta config.ProfileDelta, root string) {
	t.Helper()
	if err := config.SaveProfile(profile, delta); err != nil {
		t.Fatalf("SaveProfile(%s): %v", profile, err)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	addProjectEntry(t, root, profile)
}

func hasEntry(env []string, kv string) bool {
	for _, e := range env {
		if e == kv {
			return true
		}
	}
	return false
}

func fullIdentity() config.ProfileDelta {
	return config.ProfileDelta{
		GitName:         "Ada Work",
		GitEmail:        "ada@work.example",
		GitSSHKey:       "~/.ssh/id_work",
		ClaudeConfigDir: "~/.claude-work",
	}
}

func TestForUnboundDirIsNil(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := For(root); got != nil {
		t.Fatalf("no projects file: For = %v, want nil", got)
	}
	// Project exists but has no profile binding.
	addProjectEntry(t, root, "")
	if got := For(root); got != nil {
		t.Fatalf("unbound project: For = %v, want nil", got)
	}
	if got := For(""); got != nil {
		t.Fatalf("empty dir: For = %v, want nil", got)
	}
}

func TestForBoundRootAndSubdirsGetIdentity(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	root := filepath.Join(t.TempDir(), "proj")
	bindProject(t, "work", fullIdentity(), root)

	want := []string{
		"GIT_AUTHOR_NAME=Ada Work",
		"GIT_COMMITTER_NAME=Ada Work",
		"GIT_AUTHOR_EMAIL=ada@work.example",
		"GIT_COMMITTER_EMAIL=ada@work.example",
		"GIT_SSH_COMMAND=ssh -i '" + filepath.Join(home, ".ssh", "id_work") + "' -o IdentitiesOnly=yes",
		"CLAUDE_CONFIG_DIR=" + filepath.Join(home, ".claude-work"),
	}
	for _, dir := range []string{
		root,
		filepath.Join(root, "sub", "deeper"), // subdir, not yet created
		filepath.Join(root, ".worktrees", "feat"),
	} {
		got := For(dir)
		if len(got) != len(want) {
			t.Fatalf("For(%s) = %v, want %v", dir, got, want)
		}
		for _, kv := range want {
			if !hasEntry(got, kv) {
				t.Fatalf("For(%s) missing %q; got %v", dir, kv, got)
			}
		}
	}
	// A sibling sharing the root as a string prefix is not inside the project.
	if got := For(root + "-other"); got != nil {
		t.Fatalf("sibling dir matched project: %v", got)
	}
}

func TestForLongestMatchWins(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	outer := filepath.Join(t.TempDir(), "outer")
	inner := filepath.Join(outer, "inner")
	bindProject(t, "work", config.ProfileDelta{GitName: "Outer"}, outer)
	bindProject(t, "personal", config.ProfileDelta{GitName: "Inner"}, inner)

	if got := For(filepath.Join(inner, "x")); !hasEntry(got, "GIT_AUTHOR_NAME=Inner") {
		t.Fatalf("inner subdir: For = %v, want Inner", got)
	}
	if got := For(filepath.Join(outer, "y")); !hasEntry(got, "GIT_AUTHOR_NAME=Outer") {
		t.Fatalf("outer subdir: For = %v, want Outer", got)
	}
}

func TestForEmptyIdentityIsNil(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := filepath.Join(t.TempDir(), "proj")
	bindProject(t, "bare", config.ProfileDelta{}, root)
	if got := For(root); got != nil {
		t.Fatalf("bound profile with no identity fields: For = %v, want nil", got)
	}
}

func TestForOcodeProfileEnvOverridesBinding(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := filepath.Join(t.TempDir(), "proj")
	bindProject(t, "work", config.ProfileDelta{GitName: "Work"}, root)
	if err := config.SaveProfile("other", config.ProfileDelta{GitName: "Other"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OCODE_PROFILE", "other")
	if got := For(root); !hasEntry(got, "GIT_AUTHOR_NAME=Other") {
		t.Fatalf("OCODE_PROFILE=other: For = %v, want Other", got)
	}
}

// The SSH command is run by sh. Parsing it back with sh must yield the key path
// unchanged, including spaces, a quote and an apostrophe.
func TestSSHCommandQuotesPathForShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell quoting")
	}
	home := t.TempDir()
	setHomeTree(t, home)
	key := filepath.Join(home, `keys dir`, `it's "my" key`)
	root := filepath.Join(t.TempDir(), "proj")
	bindProject(t, "work", config.ProfileDelta{GitSSHKey: key}, root)

	env := For(root)
	var value string
	for _, kv := range env {
		if strings.HasPrefix(kv, "GIT_SSH_COMMAND=") {
			value = strings.TrimPrefix(kv, "GIT_SSH_COMMAND=")
		}
	}
	if value == "" {
		t.Fatalf("no GIT_SSH_COMMAND in %v", env)
	}
	out, err := exec.Command("sh", "-c", `eval "set -- $1"; for a in "$@"; do printf '%s\n' "$a"; done`, "sh", value).Output()
	if err != nil {
		t.Fatalf("sh: %v", err)
	}
	got := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	want := []string{"ssh", "-i", key, "-o", "IdentitiesOnly=yes"}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("sh parsed %q, want %q (command %q)", got, want, value)
	}
}

func TestApplyAppendsAfterInheritedEnv(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := filepath.Join(t.TempDir(), "proj")
	bindProject(t, "work", config.ProfileDelta{GitName: "Ada"}, root)

	cmd := exec.Command("true")
	cmd.Dir = filepath.Join(root, "sub")
	Apply(cmd)
	if !hasEntry(cmd.Env, "GIT_AUTHOR_NAME=Ada") {
		t.Fatalf("Apply did not add identity: %v", cmd.Env)
	}
	if len(cmd.Env) < 2 || cmd.Env[len(cmd.Env)-1] != "GIT_COMMITTER_NAME=Ada" {
		t.Fatalf("identity must be last so it overrides inherited values")
	}

	unbound := exec.Command("true")
	unbound.Dir = t.TempDir()
	Apply(unbound)
	if unbound.Env != nil {
		t.Fatalf("unbound command Env changed: %v", unbound.Env)
	}
}

// TestForProjectsJsonRewrite takes effect after rewriting projects.json with a
// new binding, once ResetCache drops the stale parsed data.
func TestForProjectsJsonRewrite(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := filepath.Join(t.TempDir(), "proj")
	bindProject(t, "work", config.ProfileDelta{GitName: "Work"}, root)

	if got := For(root); !hasEntry(got, "GIT_AUTHOR_NAME=Work") {
		t.Fatalf("before rewrite: For = %v, want Work", got)
	}

	// Rewrite projects.json to bind the same root to a different profile,
	// replacing the old entry rather than appending.
	dataDir, err := paths.GlobalDataDir()
	if err != nil {
		t.Fatal(err)
	}
	projectsFile := filepath.Join(dataDir, "projects.json")
	raw, err := os.ReadFile(projectsFile)
	if err != nil {
		t.Fatal(err)
	}
	var list []map[string]string
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatal(err)
	}
	for i := range list {
		if list[i]["path"] == root {
			list[i]["profile"] = "other"
		}
	}
	raw, err = json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(projectsFile, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	// Save the "other" profile so its identity exists in ocodeconfig.json.
	if err := config.SaveProfile("other", config.ProfileDelta{GitName: "Other"}); err != nil {
		t.Fatal(err)
	}
	ResetCache()

	if got := For(root); !hasEntry(got, "GIT_AUTHOR_NAME=Other") {
		t.Fatalf("after rewrite: For = %v, want Other", got)
	}
}

// TestForProfileChange takes effect after changing a profile's identity in
// ocodeconfig.json, once ResetCache drops the stale parsed profiles.
func TestForProfileChange(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := filepath.Join(t.TempDir(), "proj")
	bindProject(t, "work", config.ProfileDelta{GitName: "First", GitEmail: "first@example.com"}, root)

	if got := For(root); !hasEntry(got, "GIT_AUTHOR_EMAIL=first@example.com") {
		t.Fatalf("before change: For = %v, want first@example.com", got)
	}

	// Change the profile's email in ocodeconfig.json.
	if err := config.SaveProfile("work", config.ProfileDelta{GitName: "First", GitEmail: "second@example.com"}); err != nil {
		t.Fatal(err)
	}
	ResetCache()

	if got := For(root); !hasEntry(got, "GIT_AUTHOR_EMAIL=second@example.com") {
		t.Fatalf("after change: For = %v, want second@example.com", got)
	}
}

// TestForFollowsHomeChange follows setHomeTree: after moving HOME, the cache
// must resolve to the new data dir and not leak the old bindings.
func TestForFollowsHomeChange(t *testing.T) {
	home1 := t.TempDir()
	setHomeTree(t, home1)
	root1 := filepath.Join(t.TempDir(), "proj1")
	bindProject(t, "work", config.ProfileDelta{GitName: "HomeOne"}, root1)

	if got := For(root1); !hasEntry(got, "GIT_AUTHOR_NAME=HomeOne") {
		t.Fatalf("home1: For = %v, want HomeOne", got)
	}

	// Move to a different HOME; the old binding must not leak.
	home2 := t.TempDir()
	setHomeTree(t, home2)
	ResetCache()

	root2 := filepath.Join(t.TempDir(), "proj2")
	bindProject(t, "work", config.ProfileDelta{GitName: "HomeTwo"}, root2)

	if got := For(root2); !hasEntry(got, "GIT_AUTHOR_NAME=HomeTwo") {
		t.Fatalf("home2: For = %v, want HomeTwo", got)
	}
	// The old root is no longer under any bound project in the new data dir.
	if got := For(root1); got != nil {
		t.Fatalf("old root under new HOME: For = %v, want nil", got)
	}
}
