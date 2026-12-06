package main

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/agent"
)

// TestBundledModelConfigsResolve verifies that the files compiled into the
// binary via //go:embed (the concrete, non-wildcard *.OCODE.md at the repo
// root) are actually reachable through LoadModelContext's bundled fallback.
// This catches the regression where a new model prompt file is added at the
// repo root but not listed in the //go:embed directive in main.go, so it is
// never baked into the build.
func TestBundledModelConfigsResolve(t *testing.T) {
	agent.SetBundledModelConfigFS(bundledModelConfigFS())
	defer agent.SetBundledModelConfigFS(nil)

	cases := []struct {
		model    string
		wantText string
	}{
		{"muse-spark-1.2", "Engineering conventions"},
		{"deepseek-v4-flash", "Model-Specific Instructions"},
		{"minimax-m3", "Model-Specific Instructions for minimax-m3"},
	}
	for _, tc := range cases {
		ctx := agent.LoadModelContext(tc.model)
		if ctx == "" {
			t.Fatalf("embedded model context for %s is empty; is it listed in the //go:embed directive in main.go?", tc.model)
		}
		if !strings.Contains(ctx, tc.wantText) {
			t.Fatalf("embedded context for %s missing expected content %q:\n%s", tc.model, tc.wantText, ctx)
		}
	}
}

// TestBundledSkillsEmbedded verifies the skills that `/plugin install` and
// `/skills install` hand out are compiled into the binary via
// //go:embed all:skills, not only present in the source tree.
func TestBundledSkillsEmbedded(t *testing.T) {
	fsys := bundledSkillsFS()
	for _, name := range []string{"changes", "standup", "mock-demo-foundation-review", "security-review", "merge-cleanup"} {
		if _, err := fs.Stat(fsys, "skills/"+name+"/SKILL.md"); err != nil {
			t.Fatalf("bundled skill %q missing from embedded FS: %v", name, err)
		}
	}
	// security-review's SKILL.md is only a workflow; the method and rubric it
	// points at must ship with it.
	for _, ref := range []string{"method.md", "rubric.md"} {
		if _, err := fs.Stat(fsys, "skills/security-review/references/"+ref); err != nil {
			t.Fatalf("security-review reference %q missing from embedded FS: %v", ref, err)
		}
	}
}
