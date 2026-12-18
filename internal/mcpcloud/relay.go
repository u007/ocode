package mcpcloud

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/mcpcli"
	ocodesync "github.com/u007/ocode/internal/sync"
)

// RequestHandler answers one relayed JSON-RPC message. *mcpcli.CloudRelay
// satisfies it, serving only the cloud allowlist (no ask resolvers).
type RequestHandler interface {
	Handle(ctx context.Context, raw []byte) ([]byte, bool)
}

// Config wires a Relay. The zero values pick production defaults; tests inject
// BaseURL, Token and HTTP.
type Config struct {
	BaseURL         func() (string, error)
	Token           func() (string, bool, error)
	Device          Device
	Handler         RequestHandler
	HTTP            *http.Client
	PollWaitSeconds int
	RetryMin        time.Duration
	RetryMax        time.Duration
}

// Status is the relay state exposed to the Settings UI.
type Status struct {
	Running    bool       `json:"running"`
	LastError  string     `json:"last_error,omitempty"`
	LastPollAt *time.Time `json:"last_poll_at,omitempty"`
	DeviceID   string     `json:"device_id"`
	DeviceName string     `json:"device_name"`
}

// Relay maintains the outbound long-poll to the hub. A revoked sync token
// (401/403) stops the loop; transient failures back off and retry.
type Relay struct {
	baseURL         func() (string, error)
	token           func() (string, bool, error)
	device          Device
	handler         RequestHandler
	http            *http.Client
	pollWaitSeconds int
	retryMin        time.Duration
	retryMax        time.Duration

	mu         sync.Mutex
	running    bool
	cancel     context.CancelFunc
	wg         sync.WaitGroup
	lastError  string
	lastPollAt *time.Time
}

var errRelayUnauthorized = errors.New("sync token was rejected (login expired or revoked)")

func New(cfg Config) *Relay {
	r := &Relay{
		baseURL:         cfg.BaseURL,
		token:           cfg.Token,
		device:          cfg.Device,
		handler:         cfg.Handler,
		http:            cfg.HTTP,
		pollWaitSeconds: cfg.PollWaitSeconds,
		retryMin:        cfg.RetryMin,
		retryMax:        cfg.RetryMax,
	}
	if r.baseURL == nil {
		r.baseURL = defaultBaseURL
	}
	if r.token == nil {
		r.token = ocodesync.LoadToken
	}
	if r.http == nil {
		r.http = &http.Client{}
	}
	if r.handler == nil {
		r.handler = mcpcli.NewCloudRelay()
	}
	if r.pollWaitSeconds <= 0 {
		r.pollWaitSeconds = 25
	}
	if r.retryMin <= 0 {
		r.retryMin = 2 * time.Second
	}
	if r.retryMax <= 0 {
		r.retryMax = 30 * time.Second
	}
	return r
}

func defaultBaseURL() (string, error) {
	cfg, err := config.Load()
	if err != nil {
		return "", fmt.Errorf("load config for sync_url: %w", err)
	}
	return ocodesync.ResolveBaseURL(cfg.Ocode.SyncURL), nil
}

// Start launches the long-poll loop. Calling it while already running is a
// no-op.
func (r *Relay) Start() {
	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	r.running = true
	r.mu.Unlock()

	r.wg.Add(1)
	crashguard.Go(func() {
		defer r.wg.Done()
		defer func() {
			r.mu.Lock()
			r.running = false
			r.cancel = nil
			r.mu.Unlock()
		}()
		r.loop(ctx)
	})
}

// Stop cancels the loop and waits for it to exit.
func (r *Relay) Stop() {
	r.mu.Lock()
	cancel := r.cancel
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	r.wg.Wait()
}

func (r *Relay) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	return Status{
		Running:    r.running,
		LastError:  r.lastError,
		LastPollAt: r.lastPollAt,
		DeviceID:   r.device.ID,
		DeviceName: r.device.Name,
	}
}

func (r *Relay) setError(err string) {
	r.mu.Lock()
	r.lastError = err
	r.mu.Unlock()
}

func (r *Relay) clearError() {
	r.mu.Lock()
	r.lastError = ""
	r.mu.Unlock()
}

func (r *Relay) loop(ctx context.Context) {
	backoff := r.retryMin
	for {
		if ctx.Err() != nil {
			return
		}
		base, err := r.baseURL()
		if err != nil {
			log.Printf("mcp cloud relay: resolve hub URL: %v", err)
			r.setError("hub URL: " + err.Error())
			if !sleepCtx(ctx, backoff) {
				return
			}
			backoff = nextBackoff(backoff, r.retryMax)
			continue
		}
		token, ok, err := r.token()
		if err != nil {
			log.Printf("mcp cloud relay: load sync token: %v", err)
			r.setError("load sync token: " + err.Error())
			if !sleepCtx(ctx, backoff) {
				return
			}
			backoff = nextBackoff(backoff, r.retryMax)
			continue
		}
		if !ok || token == "" {
			r.setError("not logged in to sync (kakiit)")
			if !sleepCtx(ctx, 10*time.Second) {
				return
			}
			continue
		}
		requestID, payload, pollErr := r.poll(ctx, base, token)
		if pollErr != nil {
			if ctx.Err() != nil {
				return
			}
			if errors.Is(pollErr, errRelayUnauthorized) {
				log.Printf("mcp cloud relay: %v", pollErr)
				r.setError(errRelayUnauthorized.Error())
				return
			}
			log.Printf("mcp cloud relay: poll: %v", pollErr)
			r.setError(pollErr.Error())
			if !sleepCtx(ctx, backoff) {
				return
			}
			backoff = nextBackoff(backoff, r.retryMax)
			continue
		}
		backoff = r.retryMin
		r.mu.Lock()
		now := time.Now()
		r.lastPollAt = &now
		r.mu.Unlock()
		if requestID == "" {
			continue
		}

		reply, hasReply := r.handler.Handle(ctx, payload)
		if !hasReply {
			// Defensive: the hub only queues requests with an id.
			reply = []byte(`{"jsonrpc":"2.0","id":null,"result":{}}`)
		}
		if err := r.reply(ctx, base, token, requestID, reply); err != nil {
			if ctx.Err() != nil {
				return
			}
			if errors.Is(err, errRelayUnauthorized) {
				log.Printf("mcp cloud relay: %v", err)
				r.setError(errRelayUnauthorized.Error())
				return
			}
			log.Printf("mcp cloud relay: reply: %v", err)
			r.setError(err.Error())
			continue
		}
		r.clearError()
	}
}

type pollRequest struct {
	DeviceID    string `json:"device_id"`
	DeviceName  string `json:"device_name"`
	WaitSeconds int    `json:"wait_seconds"`
}

type pollResponse struct {
	Request *struct {
		ID      string          `json:"id"`
		Payload json.RawMessage `json:"payload"`
	} `json:"request"`
}

func (r *Relay) poll(ctx context.Context, base, token string) (string, []byte, error) {
	body, err := json.Marshal(pollRequest{
		DeviceID:    r.device.ID,
		DeviceName:  r.device.Name,
		WaitSeconds: r.pollWaitSeconds,
	})
	if err != nil {
		return "", nil, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(r.pollWaitSeconds)*time.Second+15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, strings.TrimRight(base, "/")+"/api/ocode/mcp/poll", bytes.NewReader(body))
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.http.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", nil, errRelayUnauthorized
	}
	if resp.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("poll returned HTTP %d", resp.StatusCode)
	}
	var out pollResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out); err != nil {
		return "", nil, fmt.Errorf("decode poll reply: %w", err)
	}
	if out.Request == nil || out.Request.ID == "" {
		return "", nil, nil
	}
	return out.Request.ID, out.Request.Payload, nil
}

type replyRequest struct {
	DeviceID  string          `json:"device_id"`
	RequestID string          `json:"request_id"`
	Response  json.RawMessage `json:"response"`
}

func (r *Relay) reply(ctx context.Context, base, token, requestID string, response []byte) error {
	body, err := json.Marshal(replyRequest{
		DeviceID:  r.device.ID,
		RequestID: requestID,
		Response:  json.RawMessage(response),
	})
	if err != nil {
		return fmt.Errorf("encode reply: %w", err)
	}
	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, strings.TrimRight(base, "/")+"/api/ocode/mcp/reply", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return errRelayUnauthorized
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("reply returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func nextBackoff(current, max time.Duration) time.Duration {
	next := current * 2
	if next > max {
		return max
	}
	return next
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
