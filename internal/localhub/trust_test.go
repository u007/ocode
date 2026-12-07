package localhub

import (
	"slices"
	"strings"
	"testing"
)

func TestOwnerTags(t *testing.T) {
	cases := []struct {
		owner    string
		verified bool
		want     []string
	}{
		{"alice", false, []string{}},
		{"alice", true, []string{"verified"}},
		{"google", false, []string{"official"}},
		{"google", true, []string{"official", "verified"}},
		{"bartowski", false, []string{"converter"}},
		{"bartowski", true, []string{"converter", "verified"}},
		// Case-insensitive, in both lists.
		{"Qwen", false, []string{"official"}},
		{"MLX-Community", true, []string{"converter", "verified"}},
		{"GGML-ORG", false, []string{"official"}},
	}
	for _, tc := range cases {
		got := OwnerTags(tc.owner, tc.verified)
		if !slices.Equal(got, tc.want) {
			t.Errorf("OwnerTags(%q, %v) = %v, want %v", tc.owner, tc.verified, got, tc.want)
		}
	}
}

func TestTrustListsAreSortedAndLowerCase(t *testing.T) {
	for name, list := range map[string][]string{"official": officialOwners, "converter": converterOwners} {
		if !slices.IsSorted(list) {
			t.Errorf("%s list is not alphabetically sorted", name)
		}
		for _, s := range list {
			if s != strings.ToLower(s) {
				t.Errorf("%s list entry %q is not lower-case", name, s)
			}
		}
	}
}
