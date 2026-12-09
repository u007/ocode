package remote

import "testing"

func hashOf(t *testing.T, p SyncPayload) string {
	t.Helper()
	h, err := PayloadHash(p)
	if err != nil {
		t.Fatalf("PayloadHash: %v", err)
	}
	return h
}

// basePayload returns a fresh payload on every call, so a case can mutate its
// slices without touching another case.
func basePayload() SyncPayload {
	return SyncPayload{
		Files: []SyncFile{
			{Dir: SyncDirHome, Name: ".claude/CLAUDE.md", Content: []byte("rules"), Mode: 0o644},
			{Dir: SyncDirConfig, Name: "ocodeconfig.json", Content: []byte(`{"a":1}`)},
		},
		KeepHome: []string{".config/opencode/antigravity-accounts.json"},
	}
}

func TestPayloadHashStableAcrossCalls(t *testing.T) {
	a := hashOf(t, basePayload())
	b := hashOf(t, basePayload())
	if a != b {
		t.Fatalf("same payload hashed differently: %s vs %s", a, b)
	}
	if len(a) != 64 {
		t.Fatalf("want a 64-char sha256 hex digest, got %q", a)
	}
}

func TestPayloadHashChangesWithEachField(t *testing.T) {
	base := hashOf(t, basePayload())
	cases := map[string]func(p *SyncPayload){
		"content":           func(p *SyncPayload) { p.Files[0].Content = []byte("rules!") },
		"name":              func(p *SyncPayload) { p.Files[0].Name = ".claude/AGENTS.md" },
		"dir":               func(p *SyncPayload) { p.Files[0].Dir = SyncDirConfig },
		"mode":              func(p *SyncPayload) { p.Files[0].Mode = 0o755 },
		"keep_home value":   func(p *SyncPayload) { p.KeepHome = []string{"other/path"} },
		"keep_home removed": func(p *SyncPayload) { p.KeepHome = nil },
		"file removed":      func(p *SyncPayload) { p.Files = p.Files[:1] },
	}
	for name, mutate := range cases {
		p := basePayload()
		mutate(&p)
		if got := hashOf(t, p); got == base {
			t.Errorf("changing %s did not change the payload hash", name)
		}
	}
}

// Length prefixes keep field boundaries visible: the same concatenated bytes
// split at a different point must hash differently.
func TestPayloadHashBoundariesAreUnambiguous(t *testing.T) {
	pairs := map[string][2]SyncPayload{
		"name/content shift": {
			{Files: []SyncFile{{Dir: SyncDirHome, Name: "ab", Content: []byte("c")}}},
			{Files: []SyncFile{{Dir: SyncDirHome, Name: "a", Content: []byte("bc")}}},
		},
		"dir/name shift": {
			{Files: []SyncFile{{Dir: "con", Name: "fig"}}},
			{Files: []SyncFile{{Dir: "config", Name: ""}}},
		},
		"keep_home split": {
			{KeepHome: []string{"ab", "c"}},
			{KeepHome: []string{"a", "bc"}},
		},
		"file vs keep_home": {
			{Files: []SyncFile{{Dir: SyncDirHome, Name: "x"}}},
			{KeepHome: []string{"x"}},
		},
	}
	for name, pair := range pairs {
		if hashOf(t, pair[0]) == hashOf(t, pair[1]) {
			t.Errorf("%s: distinct payloads share a hash", name)
		}
	}
}
