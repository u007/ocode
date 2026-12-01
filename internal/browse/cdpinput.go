package browse

import (
	"context"
	"sync"
	"time"

	"github.com/u007/ocode/internal/browse/cdp"
	"github.com/u007/ocode/internal/crashguard"
)

// inputCallTimeout bounds one dispatched input event. Chrome acks
// Input.dispatchMouseEvent only after the renderer handles it, so a slow or
// stalled renderer must cost one event, not the socket's whole input stream.
const inputCallTimeout = 2 * time.Second

// inputItem is one queued user input. mouse is set for mouse events, which may
// merge with the next event of the same kind while still queued.
type inputItem struct {
	mouse *cdp.MouseEvent
	run   func(ctx context.Context) error
	what  string
}

// inputQueue dispatches a socket's user input in order on one goroutine, off
// the websocket reader. Back-to-back queued wheels merge (deltas summed) and
// back-to-back moves keep only the newest position, so a trackpad burst that
// outruns Chrome's acks collapses into one event instead of a backlog that
// stalls every later click.
type inputQueue struct {
	mu     sync.Mutex
	items  []*inputItem
	wake   chan struct{}
	done   chan struct{}
	onFail func(what string, err error)
}

func newInputQueue(onFail func(what string, err error)) *inputQueue {
	q := &inputQueue{wake: make(chan struct{}, 1), done: make(chan struct{}), onFail: onFail}
	crashguard.Go(q.loop)
	return q
}

func (q *inputQueue) close() { close(q.done) }

// pushMouse queues a mouse event, merging it into a queued tail of the same
// mergeable kind. A move merges only when the held buttons match, so a drag
// never loses its press state.
func (q *inputQueue) pushMouse(target interface {
	Mouse(context.Context, cdp.MouseEvent) error
}, ev cdp.MouseEvent) {
	q.mu.Lock()
	if n := len(q.items); n > 0 {
		if last := q.items[n-1].mouse; last != nil && last.Kind == ev.Kind && last.Modifiers == ev.Modifiers {
			switch {
			case ev.Kind == "wheel":
				last.X, last.Y = ev.X, ev.Y
				last.DeltaX += ev.DeltaX
				last.DeltaY += ev.DeltaY
				q.mu.Unlock()
				return
			case ev.Kind == "move" && last.Button == ev.Button && last.Buttons == ev.Buttons:
				last.X, last.Y = ev.X, ev.Y
				q.mu.Unlock()
				return
			}
		}
	}
	m := ev
	q.items = append(q.items, &inputItem{
		mouse: &m,
		what:  "mouse " + ev.Kind,
		// Reads m when dispatched; merges only touch items still queued.
		run: func(ctx context.Context) error { return target.Mouse(ctx, m) },
	})
	q.mu.Unlock()
	q.signal()
}

// push queues a non-mergeable input (key, touch, text) in order.
func (q *inputQueue) push(what string, run func(ctx context.Context) error) {
	q.mu.Lock()
	q.items = append(q.items, &inputItem{what: what, run: run})
	q.mu.Unlock()
	q.signal()
}

func (q *inputQueue) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *inputQueue) loop() {
	for {
		select {
		case <-q.done:
			return
		case <-q.wake:
		}
		for {
			q.mu.Lock()
			if len(q.items) == 0 {
				q.mu.Unlock()
				break
			}
			it := q.items[0]
			q.items = q.items[1:]
			q.mu.Unlock()
			select {
			case <-q.done:
				return
			default:
			}
			ctx, cancel := context.WithTimeout(context.Background(), inputCallTimeout)
			err := it.run(ctx)
			cancel()
			if err != nil {
				q.onFail(it.what, err)
			}
		}
	}
}
