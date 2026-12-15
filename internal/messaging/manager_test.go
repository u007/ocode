package messaging

import (
	"context"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

type fakeProv struct{ sent []string }

func (f *fakeProv) Name() string { return "fake" }
func (f *fakeProv) Start(ctx context.Context, acc Account, store *Store, onInbound InboundHandler) error {
	return nil
}
func (f *fakeProv) Stop() {}
func (f *fakeProv) Send(ctx context.Context, chatID, text string) (string, error) {
	f.sent = append(f.sent, chatID+":"+text)
	return "msg-1", nil
}
func (f *fakeProv) Status() string { return "connected" }

func TestManagerSend(t *testing.T) {
	dir := t.TempDir()
	st, _ := NewStore(filepath.Join(dir, "m.db"))
	defer st.Close()
	_ = st.UpsertAccount(Account{ID: "a1", Provider: ProviderTelegram, Label: "bot"})
	mgr := NewManager(st, dir)
	fp := &fakeProv{}
	mgr.providers["a1"] = fp
	mid, err := mgr.Send(context.Background(), "a1", "chat1", "hi")
	if err != nil || mid != "msg-1" {
		t.Fatalf("send: %v %s", err, mid)
	}
	msgs, _ := st.ListMessages("a1", "chat1", 10)
	if len(msgs) != 1 || msgs[0].Direction != "out" {
		t.Fatalf("outbound not persisted: %+v", msgs)
	}
}

// logPlatform records its lifecycle into a shared log, and records the account
// status it sees at Stop, so the test can check what the old Stop wrote.
type logPlatform struct {
	name  string
	store *Store
	log   *[]string
}

func (l *logPlatform) Name() string { return l.name }
func (l *logPlatform) Start(ctx context.Context, acc Account, store *Store, onInbound InboundHandler) error {
	*l.log = append(*l.log, l.name+":start")
	return nil
}
func (l *logPlatform) Stop() {
	acc, _ := l.store.GetAccount("a1")
	*l.log = append(*l.log, l.name+":stop:"+acc.Status)
}
func (l *logPlatform) Send(ctx context.Context, chatID, text string) (string, error) {
	return "", nil
}
func (l *logPlatform) Status() string { return "connected" }

func TestStartAccountStopsReplacedProviderFirst(t *testing.T) {
	dir := t.TempDir()
	st, err := NewStore(filepath.Join(dir, "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	acc := Account{ID: "a1", Provider: ProviderWhatsApp, Label: "wa"}
	if err := st.UpsertAccount(acc); err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(st, dir)
	var order []string
	n := 0
	mgr.newPlatform = func(Account) (Platform, error) {
		n++
		return &logPlatform{name: fmt.Sprintf("p%d", n), store: st, log: &order}, nil
	}

	if err := mgr.StartAccount(context.Background(), acc); err != nil {
		t.Fatalf("first start: %v", err)
	}
	if err := mgr.StartAccount(context.Background(), acc); err != nil {
		t.Fatalf("second start: %v", err)
	}

	// The old provider must stop before the new one starts, and its Stop must
	// not have marked the account disconnected (it still reads connected from
	// the first start).
	want := []string{"p1:start", "p1:stop:connected", "p2:start"}
	if fmt.Sprint(order) != fmt.Sprint(want) {
		t.Fatalf("lifecycle order = %v, want %v", order, want)
	}
	mgr.mu.RLock()
	cur := mgr.providers["a1"].(*logPlatform).name
	mgr.mu.RUnlock()
	if cur != "p2" {
		t.Fatalf("provider in map = %s, want p2", cur)
	}
	got, _ := st.GetAccount("a1")
	if got.Status != "connected" || got.Error != "" {
		t.Fatalf("stored account = status %q error %q, want connected", got.Status, got.Error)
	}
}

// gatedPlatform holds inside Start until release is closed. live and peak are
// shared by every instance the manager builds, so the test can see how many
// clients were running at once.
type gatedPlatform struct {
	live    *int32
	peak    *int32
	started chan struct{}
	release chan struct{}
}

func (g *gatedPlatform) Name() string { return "gated" }
func (g *gatedPlatform) Start(ctx context.Context, acc Account, store *Store, onInbound InboundHandler) error {
	n := atomic.AddInt32(g.live, 1)
	for {
		p := atomic.LoadInt32(g.peak)
		if n <= p || atomic.CompareAndSwapInt32(g.peak, p, n) {
			break
		}
	}
	g.started <- struct{}{}
	<-g.release
	return nil
}
func (g *gatedPlatform) Stop() { atomic.AddInt32(g.live, -1) }
func (g *gatedPlatform) Send(context.Context, string, string) (string, error) {
	return "", nil
}
func (g *gatedPlatform) Status() string { return "connected" }

// Two overlapping StartAccount calls for one account must not both run a
// provider Start: the second waits until the first has stopped nothing, started
// and stored its client, then replaces it.
func TestStartAccountSerialisesOverlappingStarts(t *testing.T) {
	dir := t.TempDir()
	st, err := NewStore(filepath.Join(dir, "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	acc := Account{ID: "a1", Provider: ProviderWhatsApp, Label: "wa"}
	if err := st.UpsertAccount(acc); err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(st, dir)
	var live, peak int32
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	mgr.newPlatform = func(Account) (Platform, error) {
		return &gatedPlatform{live: &live, peak: &peak, started: started, release: release}, nil
	}

	done := make(chan error, 2)
	ctx := context.Background()
	go func() { done <- mgr.StartAccount(ctx, acc) }()
	<-started // first Start is now in flight and has not stored its provider
	go func() { done <- mgr.StartAccount(ctx, acc) }()

	select {
	case <-started:
		close(release)
		t.Fatal("second StartAccount called Start while the first was still starting")
	case <-time.After(200 * time.Millisecond):
	}
	close(release)
	for i := 0; i < 2; i++ {
		if err := <-done; err != nil {
			t.Fatalf("start %d: %v", i, err)
		}
	}
	if p := atomic.LoadInt32(&peak); p != 1 {
		t.Fatalf("peak live clients = %d, want 1", p)
	}
	if l := atomic.LoadInt32(&live); l != 1 {
		t.Fatalf("live clients at end = %d, want 1", l)
	}
}
