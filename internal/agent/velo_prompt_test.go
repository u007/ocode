package agent

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestEnvironmentPrompt_VeloSectionOnlyWhenEnabled: an enabled velo context adds
// the Velo: facts to <env>; clearing it removes them and refreshes the cache.
func TestEnvironmentPrompt_VeloSectionOnlyWhenEnabled(t *testing.T) {
	dir := t.TempDir()
	a := &Agent{workDir: dir}
	a.SetVeloContext(VeloContext{
		Enabled: true,
		Binary:  "/opt/velo/bin/velo",
		Store:   filepath.Join(dir, ".velo"),
	})

	enabled := a.environmentPrompt()
	if !strings.Contains(enabled, "Velo:") {
		t.Fatalf("enabled velo context missing the Velo: section:\n%s", enabled)
	}
	if !strings.Contains(enabled, "/opt/velo/bin/velo") {
		t.Fatalf("Velo section must name the absolute binary:\n%s", enabled)
	}
	// The read-command line must spell the commands with the absolute binary:
	// the read-only auto-allow only matches an absolute-path invocation, so a
	// bare "velo status" would never auto-allow.
	if !strings.Contains(enabled, "/opt/velo/bin/velo status") ||
		!strings.Contains(enabled, "/opt/velo/bin/velo log --oneline") {
		t.Fatalf("Velo read commands must use the absolute binary path:\n%s", enabled)
	}
	if !strings.Contains(enabled, ".env") || !strings.Contains(enabled, "deleted") {
		t.Fatalf("Velo section must state the .env/deleted-file retention:\n%s", enabled)
	}

	a.SetVeloContext(VeloContext{})
	if disabled := a.environmentPrompt(); strings.Contains(disabled, "Velo:") {
		t.Fatalf("disabled velo context must not emit the Velo: section:\n%s", disabled)
	}
}

// TestEnvironmentPrompt_VeloCacheInvalidatedOnChange: changing the binary must
// rebuild the cached block, not serve the previous one.
func TestEnvironmentPrompt_VeloCacheInvalidatedOnChange(t *testing.T) {
	dir := t.TempDir()
	a := &Agent{workDir: dir}
	a.SetVeloContext(VeloContext{Enabled: true, Binary: "/opt/velo/v1", Store: filepath.Join(dir, ".velo")})
	if p := a.environmentPrompt(); !strings.Contains(p, "/opt/velo/v1") {
		t.Fatalf("first prompt missing binary:\n%s", p)
	}
	a.SetVeloContext(VeloContext{Enabled: true, Binary: "/opt/velo/v2", Store: filepath.Join(dir, ".velo")})
	if p := a.environmentPrompt(); !strings.Contains(p, "/opt/velo/v2") || strings.Contains(p, "/opt/velo/v1") {
		t.Fatalf("SetVeloContext did not refresh the cached <env> block:\n%s", p)
	}
}

// TestPrepareMessages_RefreshesVeloEnvAfterToggle: a turned-off velo must not
// leave the persisted <env> block claiming it is enabled. PrepareMessages strips
// the persisted block and re-adds the fresh one.
func TestPrepareMessages_RefreshesVeloEnvAfterToggle(t *testing.T) {
	dir := t.TempDir()
	a := &Agent{workDir: dir}
	a.SetVeloContext(VeloContext{Enabled: true, Binary: "/opt/velo/v1", Store: filepath.Join(dir, ".velo")})

	old := a.PrepareMessages(nil, "")
	if env := findMarker(old, promptEnvMarker); !strings.Contains(env, "Velo:") {
		t.Fatalf("first prompt is missing the velo section:\n%s", env)
	}

	a.SetVeloContext(VeloContext{})
	got := a.PrepareMessages(old, "")
	env := findMarker(got, promptEnvMarker)
	if env == "" {
		t.Fatal("second prompt lost the <env> block")
	}
	if strings.Contains(env, "Velo:") {
		t.Fatalf("stale enabled velo line survived the toggle:\n%s", env)
	}
	count := 0
	for _, m := range got {
		if strings.HasPrefix(m.Content, promptEnvMarker) {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("prepared prompt holds %d <env> blocks, want 1", count)
	}
}
