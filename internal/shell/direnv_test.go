package shell

import (
	"context"
	"slices"
	"testing"
)

// A one-shot command in a directory must carry the DirEnv entries for that
// directory. Without the hook applied in Build, shell.Run (the POST /api/shell
// one-shot path) would run with no profile identity.
func TestBuildAppliesDirEnvForDir(t *testing.T) {
	prev := DirEnv
	t.Cleanup(func() { DirEnv = prev })
	DirEnv = func(dir string) []string {
		if dir == "/proj" {
			return []string{"GIT_AUTHOR_NAME=Ada"}
		}
		return nil
	}

	c := Build(context.Background(), "true", "/proj")
	if !slices.Contains(c.Env, "GIT_AUTHOR_NAME=Ada") {
		t.Fatalf("Build(dir=/proj) env lacks DirEnv entry; Env has %d entries", len(c.Env))
	}

	// No dir means no lookup and no env override.
	if c := Build(context.Background(), "true", ""); c.Env != nil {
		t.Fatalf("Build(dir=\"\") set Env: want inherited (nil)")
	}
}
