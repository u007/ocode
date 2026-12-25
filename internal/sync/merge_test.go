package sync

import (
	"encoding/json"
	"reflect"
	"testing"
)

func mustJSON(t *testing.T, s string) json.RawMessage {
	t.Helper()
	var v interface{}
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("invalid test fixture JSON %q: %v", s, err)
	}
	return json.RawMessage(s)
}

func TestMergeNonConflictingKeysUnion(t *testing.T) {
	base := mustJSON(t, `{"a":1,"b":2}`)
	local := mustJSON(t, `{"a":1,"b":2,"c":3}`)
	remote := mustJSON(t, `{"a":1,"b":9}`)

	merged, err := Merge(BlobTypeConfig, base, local, remote)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}

	var out map[string]float64
	json.Unmarshal(merged, &out)
	if out["a"] != 1 {
		t.Errorf("expected a=1, got %v", out["a"])
	}
	if out["b"] != 9 {
		t.Errorf("expected b=9 (remote wins unchanged locally), got %v", out["b"])
	}
	if out["c"] != 3 {
		t.Errorf("expected c=3 (local addition), got %v", out["c"])
	}
}

func TestMergeLocalWinsOnConflictForConfig(t *testing.T) {
	base := mustJSON(t, `{"theme":"light","font":"sans"}`)
	local := mustJSON(t, `{"theme":"dark","font":"sans"}`)
	remote := mustJSON(t, `{"theme":"system","font":"serif"}`)

	merged, err := Merge(BlobTypeConfig, base, local, remote)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}

	var out map[string]string
	json.Unmarshal(merged, &out)
	if out["theme"] != "dark" {
		t.Errorf("expected theme=dark (local wins for config), got %v", out["theme"])
	}
}

func TestMergeRemoteWinsOnConflictForAuth(t *testing.T) {
	base := mustJSON(t, `{"key":"old","region":"us"}`)
	local := mustJSON(t, `{"key":"local-key","region":"us"}`)
	remote := mustJSON(t, `{"key":"remote-key","region":"eu"}`)

	merged, err := Merge(BlobTypeAuth, base, local, remote)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}

	var out map[string]string
	json.Unmarshal(merged, &out)
	if out["key"] != "remote-key" {
		t.Errorf("expected key=remote-key (remote wins for auth), got %v", out["key"])
	}
	if out["region"] != "eu" {
		t.Errorf("expected region=eu (remote change), got %v", out["region"])
	}
}

func TestMergeRemoteWinsOnConflictForAuthProfiles(t *testing.T) {
	base := mustJSON(t, `{"work":{"anthropic":{"key":"old"}}}`)
	local := mustJSON(t, `{"work":{"anthropic":{"key":"local-key"}}}`)
	remote := mustJSON(t, `{"work":{"anthropic":{"key":"remote-key"}}}`)

	merged, err := Merge(BlobTypeAuthProfiles, base, local, remote)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}

	var out map[string]map[string]map[string]string
	json.Unmarshal(merged, &out)
	if out["work"]["anthropic"]["key"] != "remote-key" {
		t.Errorf("expected key=remote-key (remote wins for auth profiles), got %v", out)
	}
}

func TestMergeNewKeysInBothFollowPolicy(t *testing.T) {
	base := mustJSON(t, `{"a":1}`)
	local := mustJSON(t, `{"a":1,"localOnly":"local-val"}`)
	remote := mustJSON(t, `{"a":1,"remoteOnly":"remote-val"}`)

	// Config: local wins
	merged, err := Merge(BlobTypeConfig, base, local, remote)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	var out map[string]string
	json.Unmarshal(merged, &out)
	if out["localOnly"] != "local-val" {
		t.Errorf("expected localOnly='local-val' (local wins for config), got %v", out["localOnly"])
	}
	if out["remoteOnly"] != "remote-val" {
		t.Errorf("expected remoteOnly='remote-val', got %v", out["remoteOnly"])
	}

	// Auth: remote wins on conflict, but new local-only key is kept.
	merged2, err := Merge(BlobTypeAuth, base, local, remote)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	var out2 map[string]string
	json.Unmarshal(merged2, &out2)
	if out2["localOnly"] != "local-val" {
		t.Errorf("expected localOnly='local-val' for auth (new local key is kept), got %v", out2["localOnly"])
	}
	if out2["remoteOnly"] != "remote-val" {
		t.Errorf("expected remoteOnly='remote-val' for auth, got %v", out2["remoteOnly"])
	}
}

func TestMergeLocalOnlyAuthKeySurvivesWhenRemoteAbsent(t *testing.T) {
	// A brand new key in local that exists in neither base nor remote
	// must be preserved for BlobTypeAuth, not silently dropped.
	base := mustJSON(t, `{"a":1}`)
	local := mustJSON(t, `{"a":1,"newKey":"secret"}`)
	remote := mustJSON(t, `{"a":1}`)

	merged, err := Merge(BlobTypeAuth, base, local, remote)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	var out map[string]string
	json.Unmarshal(merged, &out)
	if out["newKey"] != "secret" {
		t.Errorf("expected newKey='secret' (local-only auth key must be kept), got %v", out["newKey"])
	}
}

func TestMergeAuthProfilesNested(t *testing.T) {
	cases := []struct {
		name   string
		base   string
		local  string
		remote string
		want   string
	}{
		{
			name:   "first sync different providers in one profile",
			base:   `{}`,
			local:  `{"work":{"anthropic":"a"}}`,
			remote: `{"work":{"openai":"o"}}`,
			want:   `{"work":{"anthropic":"a","openai":"o"}}`,
		},
		{
			name:   "different providers edited on each side",
			base:   `{"work":{"anthropic":"a","openai":"o"}}`,
			local:  `{"work":{"anthropic":"a2","openai":"o"}}`,
			remote: `{"work":{"anthropic":"a","openai":"o2"}}`,
			want:   `{"work":{"anthropic":"a2","openai":"o2"}}`,
		},
		{
			name:   "remote removes last provider while local adds another",
			base:   `{"work":{"anthropic":"a"}}`,
			local:  `{"work":{"anthropic":"a","openai":"o"}}`,
			remote: `{}`,
			want:   `{"work":{"openai":"o"}}`,
		},
		{
			name:   "local removes last provider while remote adds another",
			base:   `{"work":{"anthropic":"a"}}`,
			local:  `{}`,
			remote: `{"work":{"anthropic":"a","openai":"o"}}`,
			want:   `{"work":{"openai":"o"}}`,
		},
		{
			name:   "local deletion with remote unchanged",
			base:   `{"work":{"anthropic":"a"}}`,
			local:  `{}`,
			remote: `{"work":{"anthropic":"a"}}`,
			want:   `{}`,
		},
		{
			name:   "local deletion against remote edit",
			base:   `{"work":{"anthropic":"a"}}`,
			local:  `{}`,
			remote: `{"work":{"anthropic":"a2"}}`,
			want:   `{"work":{"anthropic":"a2"}}`,
		},
		{
			name:   "both sides empty a profile",
			base:   `{"work":{"anthropic":"a"}}`,
			local:  `{}`,
			remote: `{}`,
			want:   `{}`,
		},
		{
			name:   "local removes one provider",
			base:   `{"work":{"anthropic":"a","openai":"o"}}`,
			local:  `{"work":{"anthropic":"a"}}`,
			remote: `{"work":{"anthropic":"a","openai":"o"}}`,
			want:   `{"work":{"anthropic":"a"}}`,
		},
		{
			name:   "same provider both changed remote wins",
			base:   `{"work":{"anthropic":"a"}}`,
			local:  `{"work":{"anthropic":"local"}}`,
			remote: `{"work":{"anthropic":"remote"}}`,
			want:   `{"work":{"anthropic":"remote"}}`,
		},
		{
			name:   "local deletes profile remote unchanged other profile kept",
			base:   `{"work":{"anthropic":"a"},"home":{"openai":"h"}}`,
			local:  `{"home":{"openai":"h"}}`,
			remote: `{"work":{"anthropic":"a"},"home":{"openai":"h"}}`,
			want:   `{"home":{"openai":"h"}}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			merged, err := Merge(BlobTypeAuthProfiles, mustJSON(t, tc.base), mustJSON(t, tc.local), mustJSON(t, tc.remote))
			if err != nil {
				t.Fatalf("Merge: %v", err)
			}
			var got, want map[string]map[string]string
			if err := json.Unmarshal(merged, &got); err != nil {
				t.Fatalf("decode merged %s: %v", merged, err)
			}
			if err := json.Unmarshal([]byte(tc.want), &want); err != nil {
				t.Fatalf("decode want: %v", err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("merged = %s, want %s", merged, tc.want)
			}
		})
	}
}

func TestMergeAuthProfilesRejectsMalformedProfile(t *testing.T) {
	cases := []struct {
		name   string
		base   string
		local  string
		remote string
	}{
		{"malformed local profile", `{}`, `{"work":"not-an-object"}`, `{}`},
		{"malformed remote profile", `{}`, `{}`, `{"work":[]}`},
		{"malformed base profile", `{"work":"bad"}`, `{"work":{}}`, `{"work":{}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Merge(BlobTypeAuthProfiles, mustJSON(t, tc.base), mustJSON(t, tc.local), mustJSON(t, tc.remote)); err == nil {
				t.Fatal("expected error for malformed profile")
			}
		})
	}
}

func TestMergeHandlesEmptyBase(t *testing.T) {
	base := mustJSON(t, `{}`)
	local := mustJSON(t, `{"theme":"dark"}`)
	remote := mustJSON(t, `{}`)

	merged, err := Merge(BlobTypeConfig, base, local, remote)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	var out map[string]string
	json.Unmarshal(merged, &out)
	if out["theme"] != "dark" {
		t.Errorf("expected local-only key to survive an empty base, got %v", out)
	}
}

func TestMergeNilInputs(t *testing.T) {
	merged, err := Merge(BlobTypeConfig, nil, mustJSON(t, `{"a":1}`), nil)
	if err != nil {
		t.Fatalf("Merge: %v", err)
	}
	var out map[string]float64
	json.Unmarshal(merged, &out)
	if out["a"] != 1 {
		t.Errorf("expected a=1, got %v", out["a"])
	}
}
