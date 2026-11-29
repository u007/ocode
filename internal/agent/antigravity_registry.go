package agent

import (
	"context"
	"errors"
	"sync"
)

// antigravitySession is one ocode conversation's gemini process. It is keyed by
// the conversation id and pinned to one model: a model change replaces it.
// turn holds one slot so handshakes and prompts never overlap (ACP allows one
// prompt per session at a time). Close never waits on turn, so it can always
// kill a stuck prompt.
type antigravitySession struct {
	key   string
	model string
	turn  chan struct{}

	mu     sync.Mutex
	proc   *antigravityProc
	closed bool
}

var (
	antigravityRegistryMu sync.Mutex
	antigravityRegistry   = map[string]*antigravitySession{}
)

// acquireAntigravitySession returns the live session for key, replacing one
// that was started with a different model. The replaced session is closed
// outside the registry lock.
func acquireAntigravitySession(key, model string) *antigravitySession {
	antigravityRegistryMu.Lock()
	s := antigravityRegistry[key]
	var stale *antigravitySession
	if s == nil || s.model != model {
		stale = s
		s = &antigravitySession{key: key, model: model, turn: make(chan struct{}, 1)}
		antigravityRegistry[key] = s
	}
	antigravityRegistryMu.Unlock()
	if stale != nil {
		stale.close()
	}
	return s
}

// closeAntigravitySession kills and forgets the gemini process for key. It is a
// no-op when none is running, so every close site can call it unconditionally.
func closeAntigravitySession(key string) {
	if key == "" {
		return
	}
	antigravityRegistryMu.Lock()
	s := antigravityRegistry[key]
	delete(antigravityRegistry, key)
	antigravityRegistryMu.Unlock()
	if s != nil {
		s.close()
	}
}

// dropAntigravitySession removes s, but only if it is still the registered
// session for its key, so a newer session is never removed by mistake.
func dropAntigravitySession(s *antigravitySession) {
	antigravityRegistryMu.Lock()
	if antigravityRegistry[s.key] == s {
		delete(antigravityRegistry, s.key)
	}
	antigravityRegistryMu.Unlock()
	s.close()
}

func (s *antigravitySession) close() {
	s.mu.Lock()
	s.closed = true
	p := s.proc
	s.proc = nil
	s.mu.Unlock()
	if p != nil {
		p.kill()
	}
}

// lockTurn takes the single turn slot, giving up when ctx ends first.
func (s *antigravitySession) lockTurn(ctx context.Context) error {
	select {
	case s.turn <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *antigravitySession) unlockTurn() {
	<-s.turn
}

var errAntigravitySessionClosed = errors.New("antigravity: session was closed; start the turn again")

// ensureProc returns a live process. fresh is true when this call started one,
// so the caller knows the agent has no memory of the conversation and must be
// sent the transcript. The process is registered before the handshake, so a close
// during the start-up can still kill it. Caller holds the turn slot.
func (s *antigravitySession) ensureProc(ctx context.Context, workDir string) (*antigravityProc, bool, error) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, false, errAntigravitySessionClosed
	}
	if p := s.proc; p != nil && p.alive() {
		s.mu.Unlock()
		return p, false, nil
	}
	dead := s.proc
	s.proc = nil
	s.mu.Unlock()
	if dead != nil {
		dead.kill()
	}

	conn, err := antigravityLaunch(s.model, workDir)
	if err != nil {
		return nil, false, err
	}
	p := newAntigravityProc(conn)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		p.kill()
		return nil, false, errAntigravitySessionClosed
	}
	s.proc = p
	s.mu.Unlock()

	if err := p.handshake(ctx, workDir); err != nil {
		p.kill()
		s.mu.Lock()
		if s.proc == p {
			s.proc = nil
		}
		s.mu.Unlock()
		return nil, false, err
	}
	return p, true, nil
}
