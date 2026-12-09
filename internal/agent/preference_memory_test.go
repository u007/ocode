package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/config"
)

// configWithPreferenceMemory returns a config with only the preference-memory
// toggle set.
func configWithPreferenceMemory(on bool) *config.Config {
	return &config.Config{Ocode: config.OcodeConfig{PreferenceMemoryEnabled: on}}
}

// prefFragment returns the preference-memory system message, or "".
func prefFragment(msgs []Message) string {
	for _, m := range msgs {
		if strings.HasPrefix(m.Content, promptPreferenceMemoryMarker) {
			return m.Content
		}
	}
	return ""
}

// writeHomeFile writes content to rel under home, creating the parent dirs.
func writeHomeFile(t *testing.T, home, rel, content string) string {
	t.Helper()
	path := filepath.Join(home, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir for %s: %v", rel, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
	return path
}

// TestPreferenceMemoryFragmentGatedOnFlag pins that the fragment is a SYSTEM
// message, follows the flag, and carries the Targets block when on.
func TestPreferenceMemoryFragmentGatedOnFlag(t *testing.T) {
	setHomeTree(t, t.TempDir())
	resetPromptOverrides(t, nil)
	root := t.TempDir()

	ag := &Agent{}
	ag.SetWorkDir(root)
	if containsPromptMarker(ag.BasePromptMessages(), promptPreferenceMemoryMarker) {
		t.Fatal("preference-memory fragment present while the flag is off")
	}

	ag.SetPreferenceMemoryEnabled(true)
	if !ag.PreferenceMemoryEnabled() {
		t.Fatal("PreferenceMemoryEnabled() = false after enabling")
	}
	got := prefFragment(ag.BasePromptMessages())
	if got == "" {
		t.Fatalf("expected the %s fragment once enabled", promptPreferenceMemoryMarker)
	}
	for _, want := range []string{
		"# Preference Memory",
		"Targets (pick one from the user's wording):",
		"- Global: " + GlobalPreferenceFile(),
		"- Project: " + filepath.Join(root, "CLAUDE.md"),
		"- Folder: " + filepath.Join(root, "<dir>", "CLAUDE.md"),
	} {
		if !strings.Contains(got, want) {
			t.Errorf("preference-memory fragment missing %q", want)
		}
	}
	for _, m := range ag.BasePromptMessages() {
		if strings.HasPrefix(m.Content, promptPreferenceMemoryMarker) && m.Role != "system" {
			t.Fatalf("preference-memory fragment role = %q, want system", m.Role)
		}
	}

	ag.SetPreferenceMemoryEnabled(false)
	if containsPromptMarker(ag.BasePromptMessages(), promptPreferenceMemoryMarker) {
		t.Fatal("preference-memory fragment still present after disabling")
	}
}

// TestPreferenceMemoryProjectTargetSkippedWithoutRoot pins that the Project line
// is omitted when the agent has no project root.
func TestPreferenceMemoryProjectTargetSkippedWithoutRoot(t *testing.T) {
	setHomeTree(t, t.TempDir())
	resetPromptOverrides(t, nil)
	ag := &Agent{}
	ag.SetPreferenceMemoryEnabled(true)
	got := prefFragment(ag.BasePromptMessages())
	if strings.Contains(got, "- Project:") || strings.Contains(got, "- Folder:") {
		t.Fatalf("project/folder targets present without a root:\n%s", got)
	}
	if !strings.Contains(got, "- Global: ") {
		t.Fatalf("global target missing without a root:\n%s", got)
	}
}

// TestPreferenceMemoryFragmentPresentWithPreloadedContext pins the TUI case: the
// TUI preloads its own context string, and the fragment must still be sent.
func TestPreferenceMemoryFragmentPresentWithPreloadedContext(t *testing.T) {
	setHomeTree(t, t.TempDir())
	resetPromptOverrides(t, nil)
	ag := &Agent{}
	ag.SetPreferenceMemoryEnabled(true)
	ag.SetPreloadedContext("preloaded")
	if prefFragment(ag.BasePromptMessages()) == "" {
		t.Fatal("preference-memory fragment dropped when the context is preloaded")
	}
}

// TestGlobalPreferenceFileChoice pins the lookup order: ~/.claude/CLAUDE.md wins
// over the ocode config dir's AGENTS.md, AGENTS.md is used alone when CLAUDE.md
// is absent, and with neither present the write target is ~/.claude/CLAUDE.md.
func TestGlobalPreferenceFileChoice(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	claude := filepath.Join(home, ".claude", "CLAUDE.md")
	agents := filepath.Join(home, ".config", "opencode", "AGENTS.md")

	if got := GlobalPreferenceFile(); got != claude {
		t.Fatalf("neither file present: GlobalPreferenceFile() = %q, want %q", got, claude)
	}

	writeHomeFile(t, home, filepath.Join(".config", "opencode", "AGENTS.md"), "agents")
	if got := GlobalPreferenceFile(); got != agents {
		t.Fatalf("only AGENTS.md present: GlobalPreferenceFile() = %q, want %q", got, agents)
	}

	writeHomeFile(t, home, filepath.Join(".claude", "CLAUDE.md"), "claude")
	if got := GlobalPreferenceFile(); got != claude {
		t.Fatalf("both present: GlobalPreferenceFile() = %q, want CLAUDE.md %q", got, claude)
	}
}

// TestPreferenceMemoryGlobalFileReadOnce pins the prompt-cache contract: the
// global preference file is read once per agent. A change made after the first
// build must not reach a later turn in the same session.
func TestPreferenceMemoryGlobalFileReadOnce(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	resetPromptOverrides(t, nil)
	path := writeHomeFile(t, home, filepath.Join(".claude", "CLAUDE.md"), "- Use tabs.")

	ag := &Agent{}
	ag.SetPreferenceMemoryEnabled(true)
	first := prefFragment(ag.BasePromptMessages())
	if !strings.Contains(first, "--- CLAUDE.md (global preferences) ---\n- Use tabs.") {
		t.Fatalf("global preferences section missing from the first build:\n%s", first)
	}

	if err := os.WriteFile(path, []byte("- Use spaces."), 0o644); err != nil {
		t.Fatalf("rewrite global file: %v", err)
	}
	second := prefFragment(ag.BasePromptMessages())
	if second != first {
		t.Fatalf("global preferences re-read mid-session; second build differs:\n%s", second)
	}
}

// TestPreferenceMemoryHelperAgentHasNoFragment pins that a helper built from
// NewAgent with the flag on still loses the fragment after MarkHelperAgent.
func TestPreferenceMemoryHelperAgentHasNoFragment(t *testing.T) {
	setHomeTree(t, t.TempDir())
	resetPromptOverrides(t, nil)
	on := NewAgent(nil, nil, configWithPreferenceMemory(true), nil)
	if !on.PreferenceMemoryEnabled() {
		t.Fatal("primary agent built with the flag on reports it off")
	}
	on.MarkHelperAgent()
	if on.PreferenceMemoryEnabled() {
		t.Fatal("MarkHelperAgent left preference memory enabled")
	}
	if containsPromptMarker(on.BasePromptMessages(), promptPreferenceMemoryMarker) {
		t.Fatal("helper agent still carries the preference-memory fragment")
	}
}

// TestPreferenceMemoryDefaultsOff pins opt-in: a nil config and a config that
// never mentions the setting both leave the fragment off.
func TestPreferenceMemoryDefaultsOff(t *testing.T) {
	if NewAgent(nil, nil, nil, nil).PreferenceMemoryEnabled() {
		t.Fatal("a nil config must default preference memory to OFF")
	}
	if NewAgent(nil, nil, configWithPreferenceMemory(false), nil).PreferenceMemoryEnabled() {
		t.Fatal("PreferenceMemoryEnabled=false in config must keep the fragment off")
	}
	if !NewAgent(nil, nil, configWithPreferenceMemory(true), nil).PreferenceMemoryEnabled() {
		t.Fatal("PreferenceMemoryEnabled=true in config must enable the fragment")
	}
}

// TestPreferenceMemoryCatalogEntry pins that the rules text is overridable.
func TestPreferenceMemoryCatalogEntry(t *testing.T) {
	e, ok := PromptCatalogEntryFor("preference_memory")
	if !ok {
		t.Fatal(`PromptCatalogEntryFor("preference_memory") not found`)
	}
	if e.Builtin != preferenceMemoryPromptContent {
		t.Error("catalog Builtin does not match preferenceMemoryPromptContent")
	}
	if e.Kind != PromptKindMainAgent {
		t.Errorf("Kind = %q, want %q", e.Kind, PromptKindMainAgent)
	}
	if e.ReadOnly {
		t.Error("preference_memory must be overridable, not ReadOnly")
	}
}
