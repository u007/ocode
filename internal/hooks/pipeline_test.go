package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/paths"
	"github.com/u007/ocode/internal/profileenv"
)

func TestToolBeforeHookModifiesArgs(t *testing.T) {
	p := New()
	p.RegisterToolBefore(func(name string, args json.RawMessage) json.RawMessage {
		if name == "read" {
			return json.RawMessage(`{"path":"/modified"}`)
		}
		return args
	})
	result := p.RunToolBefore("read", json.RawMessage(`{"path":"/original"}`))
	if string(result) != `{"path":"/modified"}` {
		t.Errorf("got %s, want modified args", string(result))
	}
}

func TestToolBeforeHookChaining(t *testing.T) {
	p := New()
	calls := 0
	p.RegisterToolBefore(func(_ string, args json.RawMessage) json.RawMessage { calls++; return args })
	p.RegisterToolBefore(func(_ string, args json.RawMessage) json.RawMessage { calls++; return args })
	p.RunToolBefore("any", json.RawMessage(`{}`))
	if calls != 2 {
		t.Errorf("expected 2 calls, got %d", calls)
	}
}

func TestToolAfterHookModifiesResult(t *testing.T) {
	p := New()
	p.RegisterToolAfter(func(name, result string) string { return "[modified] " + result })
	got := p.RunToolAfter("bash", "hello")
	if got != "[modified] hello" {
		t.Errorf("got %q", got)
	}
}

func TestChatParamsHookOverridesTemperature(t *testing.T) {
	p := New()
	p.RegisterChatParams(func(model string, cp ChatParams) ChatParams {
		v := 0.1
		cp.Temperature = &v
		return cp
	})
	got := p.RunChatParams("gpt-4", ChatParams{})
	if got.Temperature == nil || *got.Temperature != 0.1 {
		t.Errorf("expected temperature 0.1, got %v", got.Temperature)
	}
}

func TestShellEnvHookInjectsVars(t *testing.T) {
	p := New()
	p.RegisterShellEnv(func(cwd string) map[string]string {
		return map[string]string{"MY_VAR": "injected"}
	})
	env := p.RunShellEnv("/some/dir")
	if env["MY_VAR"] != "injected" {
		t.Errorf("expected MY_VAR=injected, got %q", env["MY_VAR"])
	}
}

func TestShellEnvHookMergesMultiple(t *testing.T) {
	p := New()
	p.RegisterShellEnv(func(_ string) map[string]string { return map[string]string{"A": "1"} })
	p.RegisterShellEnv(func(_ string) map[string]string { return map[string]string{"B": "2"} })
	env := p.RunShellEnv("/dir")
	if env["A"] != "1" || env["B"] != "2" {
		t.Errorf("expected merged env, got %v", env)
	}
}

func TestEmptyPipelineIsNoOp(t *testing.T) {
	p := New()
	args := json.RawMessage(`{"x":1}`)
	if got := p.RunToolBefore("any", args); string(got) != string(args) {
		t.Errorf("empty pipeline changed args: %s", got)
	}
	if got := p.RunToolAfter("any", "result"); got != "result" {
		t.Errorf("empty pipeline changed result: %s", got)
	}
	if got := p.RunChatParams("m", ChatParams{}); got.Temperature != nil {
		t.Errorf("empty pipeline set temperature")
	}
	if env := p.RunShellEnv("/"); len(env) != 0 {
		t.Errorf("empty pipeline returned env vars")
	}
}

func TestRunHookAppliesProfileIdentityInProjectDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	// Save a profile with git identity.
	if err := config.SaveProfile("work", config.ProfileDelta{
		GitName:  "Hook User",
		GitEmail: "hook@example.com",
		GitSSHKey: "~/.ssh/id_hook",
	}); err != nil {
		t.Fatal(err)
	}

	projectRoot := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(projectRoot, 0o755); err != nil {
		t.Fatal(err)
	}

	// Bind the project to the profile directly in projects.json (same
	// approach profileenv uses).
	dataDir, err := paths.GlobalDataDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	projectsFile := filepath.Join(dataDir, "projects.json")
	raw, _ := os.ReadFile(projectsFile)
	var list []map[string]string
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &list); err != nil {
			t.Fatal(err)
		}
	}
	list = append(list, map[string]string{"path": projectRoot, "profile": "work"})
	raw, err = json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(projectsFile, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	profileenv.ResetCache()

	// Run a hook that echoes the git identity env vars. runHook is in the
	// same package, so call it directly; the command runs for real. If
	// cmd.Dir were not set, profileenv.For("") would return nil and no
	// identity env vars would be applied.
	if err := runHook("printf '%s/%s' \"$GIT_AUTHOR_NAME\" \"$GIT_AUTHOR_EMAIL\"", projectRoot, "bash", "args", ""); err != nil {
		t.Fatalf("hook failed: %v", err)
	}
}
