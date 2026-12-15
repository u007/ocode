package messaging

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// Provider drives a platform connector for a single account.
type Platform interface {
	Name() string
	Start(ctx context.Context, acc Account, store *Store, onInbound InboundHandler) error
	Stop()
	Send(ctx context.Context, chatID, text string) (string, error) // returns provider message id
	Status() string
}

// Manager owns accounts + active providers.
type Manager struct {
	store     *Store
	providers map[string]Platform // accountID -> provider
	mu        sync.RWMutex
	// acctLocks serialises the stop-old, start-new, store sequence per account.
	// It is held across a slow provider Start, so it is never mu: mu only
	// guards the map lookups. Guarded by mu.
	acctLocks map[string]*sync.Mutex
	dataDir   string
	// newPlatform, when set, builds the provider in place of the platform
	// switch. Tests use it to avoid the network-bound clients.
	newPlatform func(acc Account) (Platform, error)
	// OnInbound is called for every persisted inbound message (for SSE/hooks).
	OnInbound func(Message)
}

func NewManager(store *Store, dataDir string) *Manager {
	return &Manager{store: store, providers: map[string]Platform{}, dataDir: dataDir}
}

func (m *Manager) Store() *Store { return m.store }

func (m *Manager) newProvider(acc Account) (Platform, error) {
	if m.newPlatform != nil {
		return m.newPlatform(acc)
	}
	switch acc.Provider {
	case ProviderTelegram:
		return NewTelegramProvider(acc), nil
	case ProviderWhatsApp:
		return NewWhatsAppProvider(acc, m.dataDir), nil
	case ProviderFacebook, ProviderMessenger:
		return NewMessengerProvider(acc), nil
	default:
		return nil, fmt.Errorf("unknown provider %s", acc.Provider)
	}
}

// accountLock returns the per-account lock, creating it on first use.
func (m *Manager) accountLock(id string) *sync.Mutex {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.acctLocks == nil {
		m.acctLocks = map[string]*sync.Mutex{}
	}
	l, ok := m.acctLocks[id]
	if !ok {
		l = &sync.Mutex{}
		m.acctLocks[id] = l
	}
	return l
}

func (m *Manager) StartAccount(ctx context.Context, acc Account) error {
	p, err := m.newProvider(acc)
	if err != nil {
		return err
	}
	// Starting an account that already runs replaces its client. Two WhatsApp
	// clients on one session.db would share the device store, and a second
	// messenger provider would fail to register its page. The old provider is
	// removed and stopped first. Its Stop only touches that provider, not the
	// account row, which the new start below writes.
	// The account lock spans the whole stop, start, store sequence: without it
	// two overlapping calls both see no provider, both start one, and both
	// stored clients stay live.
	lock := m.accountLock(acc.ID)
	lock.Lock()
	defer lock.Unlock()
	m.mu.Lock()
	old, had := m.providers[acc.ID]
	delete(m.providers, acc.ID)
	m.mu.Unlock()
	if had {
		old.Stop()
	}
	if err := p.Start(ctx, acc, m.store, func(msg Message) {
		_ = m.store.AddMessage(msg)
		if m.OnInbound != nil {
			m.OnInbound(msg)
		}
	}); err != nil {
		acc.Status = "error"
		acc.Error = err.Error()
		_ = m.store.UpsertAccount(acc)
		return err
	}
	m.mu.Lock()
	m.providers[acc.ID] = p
	m.mu.Unlock()
	acc.Status = "connected"
	acc.Error = ""
	_ = m.store.UpsertAccount(acc)
	return nil
}

func (m *Manager) StopAccount(id string) {
	// Same lock as StartAccount: a Stop that ran during an in-flight Start
	// would return early, and the Start would then store a live client.
	lock := m.accountLock(id)
	lock.Lock()
	defer lock.Unlock()
	m.mu.Lock()
	p, ok := m.providers[id]
	if ok {
		delete(m.providers, id)
	}
	m.mu.Unlock()
	if ok {
		p.Stop()
	}
	if acc, err := m.store.GetAccount(id); err == nil {
		acc.Status = "disconnected"
		_ = m.store.UpsertAccount(acc)
	}
}

func (m *Manager) Send(ctx context.Context, accountID, chatID, text string) (string, error) {
	m.mu.RLock()
	p, ok := m.providers[accountID]
	m.mu.RUnlock()
	if !ok {
		return "", fmt.Errorf("account %s not connected", accountID)
	}
	mid, err := p.Send(ctx, chatID, text)
	if err != nil {
		return "", err
	}
	acc, _ := m.store.GetAccount(accountID)
	_ = m.store.AddMessage(Message{
		ID:         mid,
		AccountID:  accountID,
		ChatID:     chatID,
		SenderID:   "me",
		SenderName: acc.Label,
		Direction:  "out",
		Text:       text,
		Timestamp:  time.Now(),
	})
	return mid, nil
}

func (m *Manager) Status(id string) string {
	m.mu.RLock()
	p, ok := m.providers[id]
	m.mu.RUnlock()
	if ok {
		return p.Status()
	}
	if acc, err := m.store.GetAccount(id); err == nil {
		return acc.Status
	}
	return "unknown"
}

func (m *Manager) StopAll() {
	m.mu.RLock()
	ids := make([]string, 0, len(m.providers))
	for id := range m.providers {
		ids = append(ids, id)
	}
	m.mu.RUnlock()
	for _, id := range ids {
		m.StopAccount(id)
	}
}

// DefaultManager is the process-wide messaging manager, set by the server at boot.
var DefaultManager *Manager
