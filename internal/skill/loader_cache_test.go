package skill

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/u007/ocode/internal/bundled"
)

// resetSkillResultCache drops only the TTL result cache that LoadSkillsForRoot
// consults, so the next call performs a full scan. It leaves the per-file parse
// cache warm: a rescan the TTL no longer short-circuits is what is measured.
func resetSkillResultCache() {
	skillCacheMu.Lock()
	skillCache = map[string]skillCacheEntry{}
	skillCacheMu.Unlock()
}

// skillCacheBody is roughly the size of a real SKILL.md, so the read+parse cost
// being measured is representative rather than dominated by frontmatter.
func skillCacheBody(name string) string {
	var b strings.Builder
	b.WriteString("---\nname: " + name + "\ndescription: Benchmark skill " + name + ".\nwhen_to_use: Whenever benchmarked.\n---\n\n# " + name + "\n\n")
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&b, "Paragraph %d of %s: the quick brown fox jumps over the lazy dog, repeatedly.\n\n", i, name)
	}
	return b.String()
}

// skillCacheFixture builds a user-global skill set (30 skills) plus a
// project-local set (10 skills) and returns the project root. HOME and the XDG
// roots point into one temp tree so nothing reads the developer's real skills.
func skillCacheFixture(tb testing.TB) string {
	tb.Helper()
	home := tb.TempDir()
	tb.Setenv("HOME", home)
	tb.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	tb.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	tb.Setenv("CLAUDE_CONFIG_DIR", "")
	prevBundled := bundled.SkillsDir
	bundled.SkillsDir = tb.TempDir()
	tb.Cleanup(func() { bundled.SkillsDir = prevBundled })

	for i := 0; i < 30; i++ {
		name := fmt.Sprintf("global-%02d", i)
		writeSkillFile(tb, filepath.Join(home, ".config", "opencode", "skills", name, "SKILL.md"), skillCacheBody(name))
	}
	root := tb.TempDir()
	for i := 0; i < 10; i++ {
		name := fmt.Sprintf("project-%02d", i)
		writeSkillFile(tb, filepath.Join(root, ".claude", "skills", name, "SKILL.md"), skillCacheBody(name))
	}
	return root
}

func writeSkillFile(tb testing.TB, path, content string) {
	tb.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		tb.Fatal(err)
	}
}

// loadNamedSkill performs a fresh scan (result TTL dropped, per-file cache kept)
// and returns the skill with the given name.
func loadNamedSkill(t *testing.T, root, name string) Skill {
	t.Helper()
	resetSkillResultCache()
	s := findSkill(LoadSkillsForRoot(root), name)
	if s == nil {
		t.Fatalf("skill %q not loaded", name)
	}
	return *s
}

// TestSkillFileCacheRereadsEditedFile: a changed file is parsed again, even
// though the TTL result cache has been dropped.
func TestSkillFileCacheRereadsEditedFile(t *testing.T) {
	root := skillCacheFixture(t)
	path := filepath.Join(root, ".claude", "skills", "edited", "SKILL.md")
	writeSkillFile(t, path, "---\nname: edited\ndescription: first version\n---\nbody\n")
	if got := loadNamedSkill(t, root, "edited").Description; got != "first version" {
		t.Fatalf("first load description = %q", got)
	}

	writeSkillFile(t, path, "---\nname: edited\ndescription: second version, a longer description\n---\nbody\n")
	before := skillFileParses.Load()
	got := loadNamedSkill(t, root, "edited")
	if got.Description != "second version, a longer description" {
		t.Fatalf("edited file served stale description %q", got.Description)
	}
	if skillFileParses.Load() == before {
		t.Fatal("edited file was not re-parsed")
	}
}

// TestSkillFileCacheSkipsUnchangedFile: a scan over unchanged files parses
// nothing. The check uses same-size content with the original mtime restored,
// so only the stored stamp can tell the file apart: the cached copy must still
// be served, and InvalidateSkillCache must bring the new bytes in.
func TestSkillFileCacheSkipsUnchangedFile(t *testing.T) {
	root := skillCacheFixture(t)
	path := filepath.Join(root, ".claude", "skills", "stable", "SKILL.md")
	fixed := time.Unix(1_700_000_000, 0)
	writeSkillFile(t, path, "---\nname: stable\ndescription: alpha\n---\nbody\n")
	if err := os.Chtimes(path, fixed, fixed); err != nil {
		t.Fatal(err)
	}
	if got := loadNamedSkill(t, root, "stable").Description; got != "alpha" {
		t.Fatalf("first load description = %q", got)
	}

	before := skillFileParses.Load()
	if got := loadNamedSkill(t, root, "stable").Description; got != "alpha" {
		t.Fatalf("second load description = %q", got)
	}
	if n := skillFileParses.Load() - before; n != 0 {
		t.Fatalf("unchanged scan re-parsed %d file(s), want 0", n)
	}

	// Same size ("alpha" and "bravo" are both 5 bytes), mtime restored: the
	// stamp matches, so the cached parse is still served.
	writeSkillFile(t, path, "---\nname: stable\ndescription: bravo\n---\nbody\n")
	if err := os.Chtimes(path, fixed, fixed); err != nil {
		t.Fatal(err)
	}
	before = skillFileParses.Load()
	if got := loadNamedSkill(t, root, "stable").Description; got != "alpha" {
		t.Fatalf("matching stamp should serve the cached parse, got %q", got)
	}
	if n := skillFileParses.Load() - before; n != 0 {
		t.Fatalf("stamp-matched file re-parsed %d time(s), want 0", n)
	}

	InvalidateSkillCache()
	if got := loadNamedSkill(t, root, "stable").Description; got != "bravo" {
		t.Fatalf("after InvalidateSkillCache description = %q, want bravo", got)
	}
}

// TestSkillFileCacheDeletedFileDisappears: once a skill directory is removed, a
// fresh scan no longer returns it and the others are unaffected.
func TestSkillFileCacheDeletedFileDisappears(t *testing.T) {
	root := skillCacheFixture(t)
	writeSkillFile(t, filepath.Join(root, ".claude", "skills", "gone", "SKILL.md"), "---\nname: gone\ndescription: going away\n---\n")
	writeSkillFile(t, filepath.Join(root, ".claude", "skills", "kept", "SKILL.md"), "---\nname: kept\ndescription: stays\n---\n")
	if findSkill(loadNamedSkillsOrFail(t, root), "gone") == nil {
		t.Fatal("gone skill not loaded before deletion")
	}

	if err := os.RemoveAll(filepath.Join(root, ".claude", "skills", "gone")); err != nil {
		t.Fatal(err)
	}
	resetSkillResultCache()
	all := LoadSkillsForRoot(root)
	if findSkill(all, "gone") != nil {
		t.Fatal("deleted skill still returned after rescan")
	}
	if findSkill(all, "kept") == nil {
		t.Fatal("unrelated skill lost after deletion")
	}
}

func loadNamedSkillsOrFail(t *testing.T, root string) []Skill {
	t.Helper()
	resetSkillResultCache()
	return LoadSkillsForRoot(root)
}

// TestSkillFileCacheRootsShareContent: two roots that load the same global
// skill get the same Content bytes, not one copy per root.
func TestSkillFileCacheRootsShareContent(t *testing.T) {
	rootA := skillCacheFixture(t)
	rootB := t.TempDir()
	writeSkillFile(t, filepath.Join(rootB, ".claude", "skills", "only-b", "SKILL.md"), "---\nname: only-b\n---\n")

	a := loadNamedSkill(t, rootA, "global-00")
	b := loadNamedSkill(t, rootB, "global-00")
	if unsafe.StringData(a.Content) != unsafe.StringData(b.Content) {
		t.Fatal("two roots hold separate copies of the same skill's Content")
	}
}

// TestSkillFileCacheSymlinkAliasKeepsOwnNameAndSource: one directory reached
// through two names shares the parse, but each name keeps its own Name (from
// the directory entry, since the file has no name or heading) and Source.
func TestSkillFileCacheSymlinkAliasKeepsOwnNameAndSource(t *testing.T) {
	root := skillCacheFixture(t)
	home := os.Getenv("HOME")
	realDir := filepath.Join(home, ".claude", "skills", "real-dir")
	writeSkillFile(t, filepath.Join(realDir, "SKILL.md"), "Body line describing the real dir.\n")
	aliasParent := filepath.Join(home, ".config", "opencode", "skills")
	if err := os.Symlink(realDir, filepath.Join(aliasParent, "alias-dir")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	realSkill := loadNamedSkill(t, root, "real-dir")
	aliasSkill := loadNamedSkill(t, root, "alias-dir")
	if realSkill.Name != "real-dir" || aliasSkill.Name != "alias-dir" {
		t.Fatalf("names = %q / %q, want real-dir / alias-dir", realSkill.Name, aliasSkill.Name)
	}
	if realSkill.Source != filepath.Join(home, ".claude", "skills", "real-dir", "SKILL.md") {
		t.Fatalf("real Source = %q", realSkill.Source)
	}
	if aliasSkill.Source != filepath.Join(aliasParent, "alias-dir", "SKILL.md") {
		t.Fatalf("alias Source = %q, want the alias path", aliasSkill.Source)
	}
	if unsafe.StringData(realSkill.Content) != unsafe.StringData(aliasSkill.Content) {
		t.Fatal("alias and real directory do not share one parse")
	}
}

// BenchmarkLoadSkillsForRoot_NoResultCache measures a full LoadSkillsForRoot
// with the 3s result TTL bypassed on every iteration: what each status snapshot
// paid once the TTL expired.
func BenchmarkLoadSkillsForRoot_NoResultCache(b *testing.B) {
	root := skillCacheFixture(b)
	if n := len(LoadSkillsForRoot(root)); n == 0 {
		b.Fatal("fixture produced no skills")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		resetSkillResultCache()
		if got := LoadSkillsForRoot(root); len(got) == 0 {
			b.Fatal("no skills loaded")
		}
	}
}
