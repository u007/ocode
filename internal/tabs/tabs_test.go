package tabs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/session"
)

func newTestStore(t *testing.T, path string) *Store {
	t.Helper()
	s, err := NewStoreAt(path)
	if err != nil {
		t.Fatalf("NewStoreAt(%s): %v", path, err)
	}
	return s
}

func pt(ids ...string) ProjectTabs {
	tabs := make([]Tab, 0, len(ids))
	for _, id := range ids {
		tabs = append(tabs, Tab{ID: id, Title: id})
	}
	return ProjectTabs{Tabs: tabs, Active: ids[len(ids)-1]}
}

// A later merge must not drop a project the caller didn't mention. This is
// the whole-map-clobber regression: two clients with divergent project sets
// would otherwise overwrite each other's tabs.json.
func TestApplyBulkPreservesProjectsAbsentFromPatch(t *testing.T) {
	s := newTestStore(t, filepath.Join(t.TempDir(), "tabs.json"))

	if err := s.ApplyBulk(map[string]ProjectTabs{"/mail-archive": pt("m1")}); err != nil {
		t.Fatalf("ApplyBulk(mail): %v", err)
	}
	if err := s.ApplyBulk(map[string]ProjectTabs{"/ocode": pt("o1")}); err != nil {
		t.Fatalf("ApplyBulk(ocode): %v", err)
	}

	all := s.All()
	if _, ok := all["/mail-archive"]; !ok {
		t.Fatalf("/mail-archive must survive a merge that doesn't mention it: %+v", all)
	}
	if _, ok := all["/ocode"]; !ok {
		t.Fatalf("/ocode should be stored: %+v", all)
	}
}

// Two store instances model two server processes sharing one tabs.json (the
// desktop .app plus a dev server). Each writes its own project; neither may
// lose the other's, and a read must pick up the other process's write.
func TestApplyBulkMergesAcrossStoreInstances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tabs.json")
	storeA := newTestStore(t, path)
	storeB := newTestStore(t, path)

	if err := storeA.ApplyBulk(map[string]ProjectTabs{"/mail-archive": pt("m1")}); err != nil {
		t.Fatalf("storeA.ApplyBulk: %v", err)
	}
	// storeB still has an empty in-memory cache; its merge must reload the
	// file so storeA's project survives.
	if err := storeB.ApplyBulk(map[string]ProjectTabs{"/ocode": pt("o1")}); err != nil {
		t.Fatalf("storeB.ApplyBulk: %v", err)
	}

	for name, s := range map[string]*Store{"A": storeA, "B": storeB} {
		all := s.All()
		if _, ok := all["/mail-archive"]; !ok {
			t.Fatalf("store%s lost /mail-archive: %+v", name, all)
		}
		if _, ok := all["/ocode"]; !ok {
			t.Fatalf("store%s lost /ocode: %+v", name, all)
		}
	}
}

// An empty tab list is the explicit deletion signal (how a client persists
// "the last tab of this project was closed").
func TestApplyBulkEmptyListDeletes(t *testing.T) {
	s := newTestStore(t, filepath.Join(t.TempDir(), "tabs.json"))
	if err := s.ApplyBulk(map[string]ProjectTabs{"/a": pt("a1"), "/b": pt("b1")}); err != nil {
		t.Fatalf("ApplyBulk: %v", err)
	}
	if err := s.ApplyBulk(map[string]ProjectTabs{"/a": {Tabs: nil}}); err != nil {
		t.Fatalf("ApplyBulk(empty): %v", err)
	}
	all := s.All()
	if _, ok := all["/a"]; ok {
		t.Fatalf("/a should be deleted by the empty entry: %+v", all)
	}
	if _, ok := all["/b"]; !ok {
		t.Fatalf("/b must survive: %+v", all)
	}
}

func TestSetEmptyDeletes(t *testing.T) {
	s := newTestStore(t, filepath.Join(t.TempDir(), "tabs.json"))
	if err := s.Set("/a", pt("a1")); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := s.Set("/a", ProjectTabs{}); err != nil {
		t.Fatalf("Set(empty): %v", err)
	}
	if _, ok := s.All()["/a"]; ok {
		t.Fatalf("/a should be cleared by an empty Set")
	}
}

// A read must not leave temp files behind (atomic writes are renamed away).
func TestSaveLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tabs.json")
	s := newTestStore(t, path)
	if err := s.ApplyBulk(map[string]ProjectTabs{"/a": pt("a1")}); err != nil {
		t.Fatalf("ApplyBulk: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".tmp" {
			t.Fatalf("temp file left behind: %s", e.Name())
		}
	}
}

// TestStoreCapsOversizedTabTitles covers the write cap: a tab label mirrors a
// session title, which can be multi-megabyte. GET /api/tabs echoes the store,
// so an unbounded label would ride every tab fetch and the rendered tab strip.
func TestStoreCapsOversizedTabTitles(t *testing.T) {
	s := newTestStore(t, filepath.Join(t.TempDir(), "tabs.json"))
	huge := strings.Repeat("q", 100000)

	if err := s.Set("/proj", ProjectTabs{Tabs: []Tab{{ID: "s1", Title: huge}}, Active: "s1"}); err != nil {
		t.Fatalf("Set: %v", err)
	}
	got := s.Get("/proj").Tabs[0].Title
	if n := len([]rune(got)); n > session.MaxStoredTitleRunes {
		t.Fatalf("Set stored %d runes, want <= %d", n, session.MaxStoredTitleRunes)
	}

	// ApplyBulk must cap too (the multi-window/multi-project path).
	if err := s.ApplyBulk(map[string]ProjectTabs{
		"/proj2": {Tabs: []Tab{{ID: "s2", Title: huge}}, Active: "s2"},
	}); err != nil {
		t.Fatalf("ApplyBulk: %v", err)
	}
	got = s.Get("/proj2").Tabs[0].Title
	if n := len([]rune(got)); n > session.MaxStoredTitleRunes {
		t.Fatalf("ApplyBulk stored %d runes, want <= %d", n, session.MaxStoredTitleRunes)
	}
}

// TestLoadCapsOversizedTabTitleFromDisk covers the read cap: an already-poisoned
// tabs.json (written before this fix, or by an older binary sharing the same
// data dir) must self-heal on the next load rather than jank the tab strip.
func TestLoadCapsOversizedTabTitleFromDisk(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tabs.json")
	huge := strings.Repeat("w", 100000)
	raw := `{"/proj":{"tabs":[{"id":"s1","title":"` + huge + `"}],"active":"s1"}}`
	if err := os.WriteFile(path, []byte(raw), 0644); err != nil {
		t.Fatalf("write poisoned tabs.json: %v", err)
	}
	s := newTestStore(t, path)
	got := s.Get("/proj").Tabs[0].Title
	if n := len([]rune(got)); n > session.MaxStoredTitleRunes {
		t.Fatalf("load kept %d runes, want <= %d", n, session.MaxStoredTitleRunes)
	}
}

// A session created by the Pulse assistant must not pull the operator out of
// their current tab. AddTab appends without touching Active.
func TestAddTabKeepsActiveTab(t *testing.T) {
	s := newTestStore(t, filepath.Join(t.TempDir(), "tabs.json"))
	if err := s.ApplyBulk(map[string]ProjectTabs{"/proj": pt("s1")}); err != nil {
		t.Fatalf("ApplyBulk: %v", err)
	}
	if err := s.AddTab("/proj", Tab{ID: "s2", Title: "Created", SubTab: "chat"}); err != nil {
		t.Fatalf("AddTab: %v", err)
	}
	got := s.Get("/proj")
	if len(got.Tabs) != 2 || got.Tabs[1].ID != "s2" {
		t.Fatalf("tabs = %+v, want s1 then s2", got.Tabs)
	}
	if got.Active != "s1" {
		t.Fatalf("Active = %q, want s1 (unchanged)", got.Active)
	}
}

func TestAddTabIsIdempotent(t *testing.T) {
	s := newTestStore(t, filepath.Join(t.TempDir(), "tabs.json"))
	if err := s.AddTab("/proj", Tab{ID: "s1", Title: "One"}); err != nil {
		t.Fatalf("AddTab: %v", err)
	}
	if err := s.AddTab("/proj", Tab{ID: "s1", Title: "Replacement"}); err != nil {
		t.Fatalf("AddTab duplicate: %v", err)
	}
	if got := s.Get("/proj").Tabs; len(got) != 1 || got[0].Title != "One" {
		t.Fatalf("tabs = %+v, want one unchanged tab", got)
	}
}

func TestAddTabRefusesEmptyID(t *testing.T) {
	s := newTestStore(t, filepath.Join(t.TempDir(), "tabs.json"))
	if err := s.AddTab("/proj", Tab{Title: "No id"}); err == nil {
		t.Fatal("AddTab with no id must fail")
	}
}

// Two server processes share tabs.json; a tab added by one must be visible to
// the other without either clobbering the other's projects.
func TestAddTabVisibleAcrossStoreInstances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tabs.json")
	writer := newTestStore(t, path)
	reader := newTestStore(t, path)
	if err := reader.ApplyBulk(map[string]ProjectTabs{"/other": pt("o1")}); err != nil {
		t.Fatalf("reader ApplyBulk: %v", err)
	}
	if err := writer.AddTab("/proj", Tab{ID: "s2", Title: "Created"}); err != nil {
		t.Fatalf("writer AddTab: %v", err)
	}
	all := reader.All()
	if len(all["/proj"].Tabs) != 1 || all["/proj"].Tabs[0].ID != "s2" {
		t.Fatalf("reader did not see added tab: %+v", all)
	}
	if len(all["/other"].Tabs) != 1 {
		t.Fatalf("reader lost its own project: %+v", all)
	}
}

// tabIDs returns the ids of tabs in order, for order-sensitive assertions.
func tabIDs(tabs []Tab) []string {
	ids := make([]string, 0, len(tabs))
	for _, tb := range tabs {
		ids = append(ids, tb.ID)
	}
	return ids
}

func sameIDs(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// A tab the Pulse assistant added server-side must survive a stale window's
// debounced PUT that predates it: the window never saw c, so its omission is
// not a close.
func TestUnseenAddedTabSurvivesStaleApplyBulk(t *testing.T) {
	s := newTestStore(t, filepath.Join(t.TempDir(), "tabs.json"))
	if err := s.AddTab("/proj", Tab{ID: "c", Title: "c"}); err != nil {
		t.Fatalf("AddTab: %v", err)
	}
	if err := s.ApplyBulk(map[string]ProjectTabs{"/proj": pt("a", "b")}); err != nil {
		t.Fatalf("ApplyBulk: %v", err)
	}
	got := s.Get("/proj")
	if ids := tabIDs(got.Tabs); !sameIDs(ids, "a", "b", "c") {
		t.Fatalf("tab ids = %v, want [a b c]", ids)
	}
	if got.Active != "b" {
		t.Fatalf("Active = %q, want b (as the client sent it)", got.Active)
	}
}

// Once a client has included the tab in a write, the tab is known to that
// client, so a later omission is a real close and must be honoured.
func TestUnseenTabForgottenOnceClientSeesIt(t *testing.T) {
	s := newTestStore(t, filepath.Join(t.TempDir(), "tabs.json"))
	if err := s.AddTab("/proj", Tab{ID: "c", Title: "c"}); err != nil {
		t.Fatalf("AddTab: %v", err)
	}
	if err := s.ApplyBulk(map[string]ProjectTabs{"/proj": pt("a", "b", "c")}); err != nil {
		t.Fatalf("ApplyBulk with c: %v", err)
	}
	if err := s.ApplyBulk(map[string]ProjectTabs{"/proj": pt("a", "b")}); err != nil {
		t.Fatalf("ApplyBulk without c: %v", err)
	}
	if ids := tabIDs(s.Get("/proj").Tabs); !sameIDs(ids, "a", "b") {
		t.Fatalf("tab ids = %v, want [a b] (c was seen and then closed)", ids)
	}
}

// A read adopts the server-added tab: the client has it in hand and can close
// it, so the marker must not survive the read. Otherwise every close is
// reverted by keepUnseenLocked and the tab can never be closed.
func TestUnseenTabIsConsumedByRead(t *testing.T) {
	for _, read := range []struct {
		name  string
		adopt func(*Store)
	}{
		{"All", func(s *Store) { s.All() }},
		{"Get", func(s *Store) { s.Get("/proj") }},
	} {
		t.Run(read.name, func(t *testing.T) {
			s := newTestStore(t, filepath.Join(t.TempDir(), "tabs.json"))
			if err := s.AddTab("/proj", Tab{ID: "c", Title: "c"}); err != nil {
				t.Fatalf("AddTab: %v", err)
			}
			read.adopt(s)
			if err := s.ApplyBulk(map[string]ProjectTabs{"/proj": pt("a", "b")}); err != nil {
				t.Fatalf("ApplyBulk after read: %v", err)
			}
			if ids := tabIDs(s.Get("/proj").Tabs); !sameIDs(ids, "a", "b") {
				t.Fatalf("tab ids = %v, want [a b] after the reader closed c", ids)
			}
		})
	}
}

// An empty PUT from a stale window must not delete a project that still holds
// a tab the window has never seen.
func TestUnseenAddedTabSurvivesEmptySet(t *testing.T) {
	s := newTestStore(t, filepath.Join(t.TempDir(), "tabs.json"))
	if err := s.AddTab("/proj", Tab{ID: "c", Title: "c"}); err != nil {
		t.Fatalf("AddTab: %v", err)
	}
	if err := s.Set("/proj", ProjectTabs{}); err != nil {
		t.Fatalf("Set empty: %v", err)
	}
	if ids := tabIDs(s.Get("/proj").Tabs); !sameIDs(ids, "c") {
		t.Fatalf("tab ids = %v, want [c] after an empty Set", ids)
	}
}

// Removing a project discards its unseen tabs; a later write of that project
// must not bring them back.
func TestRemoveDiscardsUnseenTabs(t *testing.T) {
	s := newTestStore(t, filepath.Join(t.TempDir(), "tabs.json"))
	if err := s.AddTab("/proj", Tab{ID: "c", Title: "c"}); err != nil {
		t.Fatalf("AddTab: %v", err)
	}
	if err := s.Remove("/proj"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	// The write below would pass even if Remove kept the unseen id (the cache
	// check alone forgets it), so assert the bookkeeping directly.
	if left := s.unseen[filepath.Clean("/proj")]; len(left) != 0 {
		t.Fatalf("Remove left unseen ids %v", left)
	}
	if err := s.ApplyBulk(map[string]ProjectTabs{"/proj": pt("a")}); err != nil {
		t.Fatalf("ApplyBulk: %v", err)
	}
	if ids := tabIDs(s.Get("/proj").Tabs); !sameIDs(ids, "a") {
		t.Fatalf("tab ids = %v, want [a] (removed unseen tab must not return)", ids)
	}
}
