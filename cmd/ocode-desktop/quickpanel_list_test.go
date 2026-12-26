package main

import (
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/skins"
)

// newTestQuickPanel is a panel with its state and no window, for building the
// real widget tree headlessly.
func newTestQuickPanel() *quickPanel {
	return &quickPanel{
		rows:     fluidui.NewProperty([]quickRow(nil)),
		selected: fluidui.NewProperty(quickRow{}),
		connErr:  fluidui.NewProperty(""),
		notice:   fluidui.NewProperty(""),
		kick:     make(chan struct{}, 1),
	}
}

func TestQuickRowKeyIncludesRequestID(t *testing.T) {
	first := quickRow{ID: "s1", RequestID: "r1"}
	second := quickRow{ID: "s1", RequestID: "r2"}
	if first.key() == second.key() {
		t.Fatal("two asks on one session share a list key")
	}
	if first.key() != (quickRow{ID: "s1", RequestID: "r1", Title: "changed"}).key() {
		t.Fatal("key changes with fields that are not identity")
	}
	if (quickRow{ID: "s1"}).key() == first.key() {
		t.Fatal("a row with no ask shares a key with an ask row")
	}
}

func TestQuickPanelFollowSelectionOnNewAsk(t *testing.T) {
	p := newTestQuickPanel()
	old := quickRow{ID: "s1", Title: "T", RequestID: "r1", Ask: quickAskAllow}
	p.selected.Set(old)

	next := old
	next.RequestID = "r2"
	p.followSelection([]quickRow{next})
	if got := p.selected.Get(); got.RequestID != "r2" {
		t.Fatalf("selection after new ask = %q, want r2", got.RequestID)
	}

	p.selected.Set(quickRow{ID: "other", RequestID: "x"})
	p.followSelection([]quickRow{next})
	if got := p.selected.Get(); got.ID != "other" {
		t.Fatalf("unrelated selection moved to %q", got.ID)
	}
}

// TestQuickPanelListShowsChangedAsk drives the real List and row builder: the
// second ask on the same session must replace the first card's text, not keep it.
func TestQuickPanelListShowsChangedAsk(t *testing.T) {
	p := newTestQuickPanel()
	fam, ok := skins.Lookup(skins.Borealis)
	if !ok {
		t.Fatal("borealis skin missing")
	}
	ui := fluidui.NewUI()
	ui.SetSkin(fam.Skin)
	p.ui = ui
	root := p.content().Width(fluidui.Px(440)).Height(fluidui.Px(620))
	if err := ui.AddTree(root); err != nil {
		t.Fatalf("AddTree: %v", err)
	}

	first := quickRow{
		ID: "s1", Title: "Build", Project: "p", Task: "build", Status: "needs_permission",
		Tone: fluidui.ToneInfo, Ask: quickAskAllow, RequestID: "r1", Tool: "bash",
		Detail: "echo first-command",
	}
	p.rows.Set([]quickRow{first})
	p.selected.Set(first)
	settleQuickUI(t, ui)
	if !quickShown(ui, "echo first-command") {
		t.Fatal("first ask's detail is not rendered")
	}

	second := first
	second.RequestID = "r2"
	second.Detail = "echo second-command"
	p.publishRows([]quickRow{second})
	settleQuickUI(t, ui)
	if quickShown(ui, "echo first-command") {
		t.Fatal("the old ask's detail is still on screen after a new ask arrived")
	}
	if !quickShown(ui, "echo second-command") {
		t.Fatal("the new ask's detail is not rendered")
	}
	if got := p.selected.Get(); got.RequestID != "r2" {
		t.Fatalf("selection = %q after the list rebuilt, want r2", got.RequestID)
	}
}

// TestQuickPanelDetailFitsWithoutScrolling lays the panel out at its MinWidth
// (360) with the worst details the cost bound accepts. The detail must be drawn
// in full. A text widget at 160px or taller means ApprovalRequest capped it and
// the rest scrolls, which would let Allow be offered on text the user never saw.
func TestQuickPanelDetailFitsWithoutScrolling(t *testing.T) {
	worst := map[string]string{
		"one 125-column line": strings.Repeat("x", 125),
		"seven short lines":   strings.Repeat("x\n", 6) + "x",
		"62 wide runes":       strings.Repeat("é", 62),
	}
	for name, detail := range worst {
		t.Run(name, func(t *testing.T) {
			if cost := quickDetailCost(detail); cost > quickDetailCostLimit {
				t.Fatalf("test detail costs %d, above the limit %d", cost, quickDetailCostLimit)
			}
			p := newTestQuickPanel()
			fam, ok := skins.Lookup(skins.Borealis)
			if !ok {
				t.Fatal("borealis skin missing")
			}
			ui := fluidui.NewUI()
			ui.SetSkin(fam.Skin)
			p.ui = ui
			root := p.content().Width(fluidui.Px(360)).Height(fluidui.Px(620))
			if err := ui.AddTree(root); err != nil {
				t.Fatalf("AddTree: %v", err)
			}
			p.publishRows([]quickRow{{
				ID: "s1", Title: "Build", Status: "needs_permission",
				Tone: fluidui.ToneInfo, Ask: quickAskAllow, RequestID: "r1",
				Tool: "bash", Detail: detail,
			}})
			settleQuickUIAt(t, ui, 360, 620)

			// A token from the first line identifies the detail's text widgets.
			runes := []rune(strings.SplitN(detail, "\n", 2)[0])
			if len(runes) > 8 {
				runes = runes[:8]
			}
			token := string(runes)
			found := 0
			for _, w := range ui.Inspect() {
				if !strings.Contains(w.Text, token) {
					continue
				}
				found++
				if w.Bounds.H >= 160 {
					t.Errorf("widget %s is %.0fpx tall: the detail is capped and scrolls", w.ID, w.Bounds.H)
				}
			}
			if found == 0 {
				t.Fatal("the detail is not drawn")
			}
		})
	}
}

func settleQuickUIAt(t *testing.T, ui *fluidui.UI, width, height float64) {
	t.Helper()
	ui.Flush()
	if err := ui.Layout(fluidui.Rect{W: width, H: height}); err != nil {
		t.Fatalf("Layout: %v", err)
	}
	ui.Flush()
}

func settleQuickUI(t *testing.T, ui *fluidui.UI) {
	t.Helper()
	ui.Flush()
	if err := ui.Layout(fluidui.Rect{W: 440, H: 620}); err != nil {
		t.Fatalf("Layout: %v", err)
	}
	ui.Flush()
}

func quickShown(ui *fluidui.UI, text string) bool {
	for _, w := range ui.Inspect() {
		if strings.Contains(w.Text, text) {
			return true
		}
	}
	return false
}
