package browse

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/u007/ocode/internal/browse/cdp"
)

// gatedMouse blocks each Mouse call until released, like a renderer that has
// not yet acked the previous wheel.
type gatedMouse struct {
	mu             sync.Mutex
	got            []cdp.MouseEvent
	gate           chan struct{}
	started        chan struct{}
	ctxHasDeadline bool
}

func (g *gatedMouse) Mouse(ctx context.Context, ev cdp.MouseEvent) error {
	_, has := ctx.Deadline()
	g.mu.Lock()
	g.got = append(g.got, ev)
	g.ctxHasDeadline = has
	g.mu.Unlock()
	g.started <- struct{}{}
	<-g.gate
	return nil
}

func TestInputQueue_WheelBurstCollapsesAndClickFollows(t *testing.T) {
	g := &gatedMouse{gate: make(chan struct{}), started: make(chan struct{}, 16)}
	q := newInputQueue(func(what string, err error) { t.Errorf("%s: %v", what, err) })
	defer q.close()

	q.pushMouse(g, cdp.MouseEvent{Kind: "wheel", X: 1, Y: 1, DeltaY: 10})
	<-g.started // first wheel is in flight, unacked
	for i := 0; i < 200; i++ {
		q.pushMouse(g, cdp.MouseEvent{Kind: "wheel", X: 5, Y: 6, DeltaY: -3})
	}
	q.pushMouse(g, cdp.MouseEvent{Kind: "down", X: 5, Y: 6, Button: "left", Buttons: 1, ClickCount: 1})
	q.pushMouse(g, cdp.MouseEvent{Kind: "up", X: 5, Y: 6, Button: "left", ClickCount: 1})

	for i := 0; i < 4; i++ {
		g.gate <- struct{}{}
		if i < 3 {
			select {
			case <-g.started:
			case <-time.After(2 * time.Second):
				t.Fatalf("event %d never dispatched", i+2)
			}
		}
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.got) != 4 {
		t.Fatalf("dispatched %d events, want 4 (wheel, merged wheel, down, up): %+v", len(g.got), g.got)
	}
	if m := g.got[1]; m.Kind != "wheel" || m.DeltaY != -600 || m.X != 5 || m.Y != 6 {
		t.Fatalf("merged wheel = %+v, want deltaY -600 at (5,6)", m)
	}
	if g.got[2].Kind != "down" || g.got[3].Kind != "up" {
		t.Fatalf("click out of order: %+v", g.got[2:])
	}
	if !g.ctxHasDeadline {
		t.Fatal("input dispatched without a deadline")
	}
}

func TestInputQueue_MoveMergeKeepsDragButtons(t *testing.T) {
	g := &gatedMouse{gate: make(chan struct{}), started: make(chan struct{}, 16)}
	q := newInputQueue(func(what string, err error) { t.Errorf("%s: %v", what, err) })
	defer q.close()

	q.pushMouse(g, cdp.MouseEvent{Kind: "down", Button: "left", Buttons: 1})
	<-g.started
	q.pushMouse(g, cdp.MouseEvent{Kind: "move", X: 1, Button: "left", Buttons: 1})
	q.pushMouse(g, cdp.MouseEvent{Kind: "move", X: 2, Button: "left", Buttons: 1})
	q.pushMouse(g, cdp.MouseEvent{Kind: "move", X: 3, Button: "none"})

	for i := 0; i < 3; i++ {
		g.gate <- struct{}{}
		if i < 2 {
			<-g.started
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.got) != 3 || g.got[1].X != 2 || g.got[1].Buttons != 1 || g.got[2].X != 3 || g.got[2].Buttons != 0 {
		t.Fatalf("got %+v, want down, held move x=2, free move x=3", g.got)
	}
}
