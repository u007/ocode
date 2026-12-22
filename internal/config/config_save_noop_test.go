package config

import (
	"bytes"
	"os"
	"testing"
	"time"
)

// pastMtime is far enough back that any rewrite shows as a moved mtime, whatever
// the filesystem's timestamp resolution.
var pastMtime = time.Date(2001, 1, 2, 3, 4, 5, 0, time.UTC)

// seedOcodeConfigNoop writes the canonical ocodeconfig.json through a real save,
// saves it once more so the file is at its fixed point, then pins its mtime. A
// later identical save must leave that pin in place.
func seedOcodeConfigNoop(t *testing.T) string {
	t.Helper()
	chdirTempForConfigTest(t)
	setHomeTree(t, t.TempDir())
	setMaxSteps := func(cfg *OcodeConfig) error {
		cfg.MaxSteps = 7
		return nil
	}
	if err := withOcodeConfigLock(setMaxSteps); err != nil {
		t.Fatal(err)
	}
	if err := withOcodeConfigLock(setMaxSteps); err != nil {
		t.Fatal(err)
	}
	path, err := ActiveOcodeConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, pastMtime, pastMtime); err != nil {
		t.Fatal(err)
	}
	return path
}

func requireMtimePinned(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(pastMtime) {
		t.Fatalf("mtime of %s moved to %v; an identical save must not rewrite the file", path, info.ModTime())
	}
}

// An identical save writes nothing and does not fire OnConfigSaved.
func TestIdenticalOcodeConfigSaveLeavesMtimeAndDoesNotFire(t *testing.T) {
	path := seedOcodeConfigNoop(t)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	fired := 0
	remove := OnConfigSaved.Add(func() { fired++ })
	defer remove()

	if err := withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.MaxSteps = 7 // already on disk
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if fired != 0 {
		t.Fatalf("OnConfigSaved fired %d times for an identical save, want 0", fired)
	}
	requireMtimePinned(t, path)
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatalf("identical save changed the bytes:\nbefore %s\nafter  %s", before, after)
	}
}

// A save that changes content rewrites the file and fires exactly once.
func TestChangedOcodeConfigSaveRewritesAndFires(t *testing.T) {
	path := seedOcodeConfigNoop(t)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	fired := 0
	remove := OnConfigSaved.Add(func() { fired++ })
	defer remove()

	if err := withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.MaxSteps = 9
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if fired != 1 {
		t.Fatalf("OnConfigSaved fired %d times for a changed save, want 1", fired)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(before, after) {
		t.Fatal("changed save did not rewrite the file")
	}
}

// An identical save still restores the 0644 mode every rewrite used to produce,
// without touching mtime or firing.
func TestIdenticalOcodeConfigSaveCorrectsModeWithoutRewrite(t *testing.T) {
	path := seedOcodeConfigNoop(t)
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}

	fired := 0
	remove := OnConfigSaved.Add(func() { fired++ })
	defer remove()

	if err := withOcodeConfigLock(func(cfg *OcodeConfig) error {
		cfg.MaxSteps = 7
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if fired != 0 {
		t.Fatalf("OnConfigSaved fired %d times for an identical save, want 0", fired)
	}
	requireMtimePinned(t, path)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o644 {
		t.Fatalf("mode after identical save = %o, want 644", got)
	}
}

// An upstash mutation that changes nothing must not fire either.
func TestNoopUpstashBoxMutationDoesNotFire(t *testing.T) {
	path := seedOcodeConfigNoop(t)

	fired := 0
	remove := OnConfigSaved.Add(func() { fired++ })
	defer remove()

	if err := MutateUpstashBox(func(c *UpstashBoxConfig) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if fired != 0 {
		t.Fatalf("OnConfigSaved fired %d times for a no-op upstash mutation, want 0", fired)
	}
	requireMtimePinned(t, path)
}

// The project skill-prefs save reports whether it wrote, and an identical save
// neither rewrites settings.json nor fires.
func TestProjectSkillPrefsIdenticalSaveDoesNotFire(t *testing.T) {
	chdirTempForConfigTest(t)
	setHomeTree(t, t.TempDir())
	root := t.TempDir()

	if err := withProjectSkillsLock(root, func(p *SkillsConfig) {
		p.Disabled = []string{"alpha"}
	}); err != nil {
		t.Fatal(err)
	}
	path := ProjectSettingsPathForRoot(root)
	if err := os.Chtimes(path, pastMtime, pastMtime); err != nil {
		t.Fatal(err)
	}

	changed, err := saveProjectSkillPrefs(root, SkillsConfig{Disabled: []string{"alpha"}})
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("saveProjectSkillPrefs reported a change for an identical save")
	}
	requireMtimePinned(t, path)

	fired := 0
	remove := OnConfigSaved.Add(func() { fired++ })
	defer remove()
	if err := withProjectSkillsLock(root, func(p *SkillsConfig) {
		p.Disabled = []string{"alpha"}
	}); err != nil {
		t.Fatal(err)
	}
	if fired != 0 {
		t.Fatalf("OnConfigSaved fired %d times for an identical skill-prefs save, want 0", fired)
	}
	requireMtimePinned(t, path)

	changed, err = saveProjectSkillPrefs(root, SkillsConfig{Disabled: []string{"beta"}})
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("saveProjectSkillPrefs reported no change for a real edit")
	}
}
