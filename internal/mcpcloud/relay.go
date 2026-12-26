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
	"github.com/u007/ocode/internal/mcplog"
	ocodesync "github.com/u007/ocode/internal/sync"
)

// RequestHandler answers one relayed JSON-RPC message under the OAuth scopes the
// hub granted on that request. *mcpcli.CloudRelay satisfies it.
type RequestHandler interface {
	Handle(ctx context.Context, raw []byte, scopes []string) ([]byte, bool)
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
	// inFlight holds the ids of requests being answered. The hub re-delivers a
	// claimed request after 15 s while it is unexpired, so a poll can return an
	// id that is still running; that copy is skipped, not run twice.
	inFlight map[string]bool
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
		r.http = &http.Client{Transport: newRelayTransport()}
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

// newRelayTransport clones the default transport and forces HTTP/1.1. A dead
// HTTP/2 connection is reused for minutes, while HTTP/1.1 drops the connection
// when a long poll times out.
func newRelayTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Protocols = new(http.Protocols)
	t.Protocols.SetHTTP1(true)
	if t.TLSClientConfig != nil {
		// Once the default transport has been used, net/http has added "h2" to
		// its TLS config, and Clone copies that. Offer only HTTP/1.1.
		t.TLSClientConfig.NextProtos = []string{"http/1.1"}
	}
	return t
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
		// Leaving the loop (revoked token, Stop) also cancels the requests still
		// in flight, so Stop does not wait for them.
		defer cancel()
		r.loop(ctx, cancel)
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

// setError records the relay's last error. A new error text is also logged to
// the MCP traffic log. The loop retries a steady failure every few seconds, so
// only a change writes a row, and the write happens after r.mu is released.
func (r *Relay) setError(err string) {
	r.mu.Lock()
	changed := err != "" && err != r.lastError
	r.lastError = err
	r.mu.Unlock()
	if changed {
		mcplog.Record(mcplog.Entry{
			Direction: mcplog.DirectionInbound,
			Transport: mcplog.TransportCloud,
			Method:    "relay",
			Status:    mcplog.StatusError,
			Error:     err,
		})
	}
}

func (r *Relay) loop(ctx context.Context, stop context.CancelFunc) {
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
		requestID, payload, scopes, pollErr := r.poll(ctx, base, token)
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
		// Checked under mu: a reply that was refused as revoked cancels the run
		// before it records its error, so this poll must not clear that error.
		r.mu.Lock()
		if ctx.Err() != nil {
			r.mu.Unlock()
			return
		}
		r.lastError = ""
		now := time.Now()
		r.lastPollAt = &now
		r.mu.Unlock()
		if requestID == "" || !r.markInFlight(requestID) {
			continue
		}

		// Each request runs on its own goroutine, so a long tool call neither
		// blocks the next poll nor a following approval.
		r.wg.Add(1)
		crashguard.Go(func() {
			defer r.wg.Done()
			defer r.clearInFlight(requestID)
			r.answer(ctx, stop, base, token, requestID, payload, scopes)
		})
	}
}

// markInFlight records a request id as being answered. It returns false when
// that id is already being answered, so the caller must not run it again.
func (r *Relay) markInFlight(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.inFlight == nil {
		r.inFlight = map[string]bool{}
	}
	if r.inFlight[id] {
		return false
	}
	r.inFlight[id] = true
	return true
}

func (r *Relay) clearInFlight(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.inFlight, id)
}

// relayRequestTimeout bounds one relayed request. The hub gives up at 30 s, so
// the handler is cancelled before its reply would arrive late.
const relayRequestTimeout = 27 * time.Second

// answer handles one relayed request and posts its reply. A rejected sync token
// stops the run: stop cancels the loop and the requests still in flight.
func (r *Relay) answer(ctx context.Context, stop context.CancelFunc, base, token, requestID string, payload []byte, scopes []string) {
	reqCtx, cancel := context.WithTimeout(ctx, relayRequestTimeout)
	reply, hasReply := r.handler.Handle(reqCtx, payload, scopes)
	cancel()
	if !hasReply {
		// Defensive: the hub only queues requests with an id.
		reply = []byte(`{"jsonrpc":"2.0","id":null,"result":{}}`)
	}
	if err := r.reply(ctx, base, token, requestID, reply); err != nil {
		if ctx.Err() != nil {
			return
		}
		log.Printf("mcp cloud relay: reply: %v", err)
		if errors.Is(err, errRelayUnauthorized) {
			stop()
		}
		r.setError(err.Error())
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
		Scopes  []string        `json:"scopes"`
	} `json:"request"`
}

// poll returns the next relayed request (empty id when there is none) and the
// OAuth scopes the hub granted on it.
func (r *Relay) poll(ctx context.Context, base, token string) (string, []byte, []string, error) {
	body, err := json.Marshal(pollRequest{
		DeviceID:    r.device.ID,
		DeviceName:  r.device.Name,
		WaitSeconds: r.pollWaitSeconds,
	})
	if err != nil {
		return "", nil, nil, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, time.Duration(r.pollWaitSeconds)*time.Second+15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, strings.TrimRight(base, "/")+"/api/ocode/mcp/poll", bytes.NewReader(body))
	if err != nil {
		return "", nil, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.http.Do(req)
	if err != nil {
		return "", nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return "", nil, nil, errRelayUnauthorized
	}
	if resp.StatusCode != http.StatusOK {
		return "", nil, nil, fmt.Errorf("poll returned HTTP %d", resp.StatusCode)
	}
	var out pollResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out); err != nil {
		return "", nil, nil, fmt.Errorf("decode poll reply: %w", err)
	}
	if out.Request == nil || out.Request.ID == "" {
		return "", nil, nil, nil
	}
	return out.Request.ID, out.Request.Payload, out.Request.Scopes, nil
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
