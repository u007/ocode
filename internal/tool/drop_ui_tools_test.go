package tool

import "testing"

// TestDropUIToolsRemovesOnlyUITools: the shared headless exclusion removes
// ui_render and ui_ask and keeps every other tool, in order.
func TestDropUIToolsRemovesOnlyUITools(t *testing.T) {
	in := []Tool{&UIRenderTool{}, &ReadTool{}, &UIAskTool{}, &BashTool{}}
	out := DropUITools(append([]Tool(nil), in...))
	var names []string
	for _, tl := range out {
		names = append(names, tl.Name())
	}
	want := []string{"read", "bash"}
	if len(names) != len(want) || names[0] != want[0] || names[1] != want[1] {
		t.Fatalf("DropUITools kept %v, want %v", names, want)
	}
}

// TestDropUIToolsLeavesInputUnchanged: the caller's slice is passed as-is (no
// defensive copy in the test), and it must still hold every tool in its original
// order afterwards. An in-place filter (kept := tools[:0]) writes the survivors
// over the caller's backing array, which is the aliasing bug this pins.
func TestDropUIToolsLeavesInputUnchanged(t *testing.T) {
	render, read, ask, bash := &UIRenderTool{}, &ReadTool{}, &UIAskTool{}, &BashTool{}
	in := []Tool{render, read, ask, bash}

	out := DropUITools(in)
	if len(out) != 2 || out[0] != Tool(read) || out[1] != Tool(bash) {
		t.Fatalf("DropUITools output = %v, want [read bash]", out)
	}
	if len(in) != 4 || in[0] != Tool(render) || in[1] != Tool(read) || in[2] != Tool(ask) || in[3] != Tool(bash) {
		t.Fatalf("DropUITools wrote into its input: %v", in)
	}
}
