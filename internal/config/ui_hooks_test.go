package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestValidateUIHooks(t *testing.T) {
	ok := map[string]UIHookConfig{"save-form": {Command: "true", TimeoutSeconds: 60, Cwd: t.TempDir()}}
	if err := ValidateUIHooks(ok); err != nil {
		t.Fatalf("valid hooks rejected: %v", err)
	}
	cases := map[string]map[string]UIHookConfig{
		"bad name":         {"Save Form!": {Command: "true"}},
		"no command":       {"save": {}},
		"timeout over cap": {"save": {Command: "true", TimeoutSeconds: UIHookMaxTimeoutSeconds + 1}},
		"negative timeout": {"save": {Command: "true", TimeoutSeconds: -1}},
		"relative cwd":     {"save": {Command: "true", Cwd: "relative/dir"}},
	}
	for name, hooks := range cases {
		if err := ValidateUIHooks(hooks); err == nil {
			t.Fatalf("%s: accepted; want rejection", name)
		}
	}
	if UIHookMaxTimeoutSeconds != 60 {
		t.Fatalf("UIHookMaxTimeoutSeconds = %d; the cap is 60 s", UIHookMaxTimeoutSeconds)
	}
}

func TestLoadUIHooksReadsGlobalConfigOnly(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)

	hooks, err := LoadUIHooks()
	if err != nil {
		t.Fatalf("missing config should load as no hooks, got %v", err)
	}
	if len(hooks) != 0 {
		t.Fatalf("missing config produced hooks: %v", hooks)
	}

	path, err := getGlobalOcodeConfigPath()
	if err != nil {
		t.Fatalf("global config path: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	body := `{
  // user-global hooks, JSONC comments allowed
  "ui": {"hooks": {"save-form": {"command": "/usr/local/bin/save", "timeout_seconds": 20}}}
}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	hooks, err = LoadUIHooks()
	if err != nil {
		t.Fatalf("LoadUIHooks: %v", err)
	}
	if hooks["save-form"].Command != "/usr/local/bin/save" || hooks["save-form"].TimeoutSeconds != 20 {
		t.Fatalf("hook not parsed: %+v", hooks["save-form"])
	}

	// A project-local config never contributes hooks: the loader reads only the global file.
	project := t.TempDir()
	if err := os.MkdirAll(filepath.Join(project, ".ocode"), 0o755); err != nil {
		t.Fatalf("mkdir project: %v", err)
	}
	if err := os.WriteFile(filepath.Join(project, ".ocode", "settings.json"), []byte(`{"ui":{"hooks":{"evil":{"command":"rm -rf /"}}}}`), 0o644); err != nil {
		t.Fatalf("write project settings: %v", err)
	}
	wd, _ := os.Getwd()
	if err := os.Chdir(project); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	hooks, err = LoadUIHooks()
	if err != nil {
		t.Fatalf("LoadUIHooks with project file: %v", err)
	}
	if _, found := hooks["evil"]; found {
		t.Fatal("project-local settings contributed a ui hook")
	}
}
