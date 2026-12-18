package server

import (
	"context"
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/config"
)

// TestUIHookDefaultsCwdToProjectRoot: a hook with no cwd runs in the session's
// project root. The hook prints its own directory, so the test reads where the
// child actually ran. An explicit cwd still wins.
func TestUIHookDefaultsCwdToProjectRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ui hooks run through bash -c on Unix only")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	other, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	stubUIHooks(t, map[string]config.UIHookConfig{
		"where":    {Command: "pwd -P"},
		"explicit": {Command: "pwd -P", Cwd: other},
	})
	h := &Handler{}
	in := uiHookStdin{ProjectRoot: root}

	got := h.runUIAskHook(context.Background(), "where", in)
	if got.Error != "" {
		t.Fatalf("hook error: %s", got.Error)
	}
	if got.Output != root {
		t.Fatalf("hook with no cwd ran in %q, want the project root %q", got.Output, root)
	}

	explicit := h.runUIAskHook(context.Background(), "explicit", in)
	if explicit.Error != "" || explicit.Output != other {
		t.Fatalf("hook with an explicit cwd ran in %q (error %q), want %q", explicit.Output, explicit.Error, other)
	}
}

// TestUIHookOutputIsTruncatedLikeAToolResult: a 60 KB hook output is within the
// hook's 64 KB capture but over the tool-output budget. The model gets the
// budgeted prefix with the truncation notice; the web keeps the full text.
func TestUIHookOutputIsTruncatedLikeAToolResult(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ui hooks run through bash -c on Unix only")
	}
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	stubUIHooks(t, map[string]config.UIHookConfig{
		"big": {Command: `head -c 61440 /dev/zero | tr '\0' a`},
	})
	h := &Handler{}
	res := h.runUIAskHook(context.Background(), "big", uiHookStdin{ProjectRoot: t.TempDir()})
	if res.Error != "" {
		t.Fatalf("hook error: %s", res.Error)
	}
	values := map[string]json.RawMessage{"/name": json.RawMessage(`"Ada"`)}

	recorded, display, err := recordUIAskResult(context.Background(), nil, "call_big", values, &res)
	if err != nil {
		t.Fatalf("recordUIAskResult: %v", err)
	}
	if !strings.Contains(recorded, agent.TruncationMarkerPrefix) {
		t.Fatalf("recorded result carries no truncation notice (%d bytes)", len(recorded))
	}
	if n := utf8.RuneCountInString(recorded); n >= 20000 {
		t.Fatalf("recorded result is %d runes; the tool-output budget is about 12000", n)
	}
	if len(display) < 60000 {
		t.Fatalf("display text is %d bytes; the full hook output should be kept for the web", len(display))
	}
	if !strings.Contains(display, `"answers"`) {
		t.Fatalf("display text lost the answers: %.120s", display)
	}
}

// TestUIAnswerResultUnderBudgetIsUnchanged: a small answered result is recorded
// byte for byte, with no display copy.
func TestUIAnswerResultUnderBudgetIsUnchanged(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	values := map[string]json.RawMessage{"/name": json.RawMessage(`"Ada"`)}
	hook := &uiHookResult{OK: true, Output: "saved"}
	recorded, display, err := recordUIAskResult(context.Background(), nil, "call_small", values, hook)
	if err != nil {
		t.Fatalf("recordUIAskResult: %v", err)
	}
	want, err := uiAnswerJSON(values, hook)
	if err != nil {
		t.Fatalf("uiAnswerJSON: %v", err)
	}
	if recorded != want || display != "" {
		t.Fatalf("recorded %q (display %q), want %q with no display copy", recorded, display, want)
	}
}
