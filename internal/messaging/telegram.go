package messaging

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/u007/ocode/internal/crashguard"
)

// telegramAPIEndpoint is the Bot API URL format. Tests point it at an httptest
// server.
var telegramAPIEndpoint = tgbotapi.APIEndpoint

type TelegramProvider struct {
	acc    Account
	bot    *tgbotapi.BotAPI
	cancel context.CancelFunc
	status string
	// stopped guards StopReceivingUpdates, which closes a channel and would
	// panic on a second call.
	stopped bool
	mu      sync.Mutex
}

func NewTelegramProvider(acc Account) *TelegramProvider {
	return &TelegramProvider{acc: acc, status: "disconnected"}
}

func (p *TelegramProvider) Name() string { return "telegram" }

func (p *TelegramProvider) Start(ctx context.Context, acc Account, store *Store, onInbound InboundHandler) error {
	p.acc = acc
	bot, err := tgbotapi.NewBotAPIWithAPIEndpoint(strings.TrimSpace(acc.Credentials), telegramAPIEndpoint)
	if err != nil {
		return err
	}
	p.bot = bot
	p.mu.Lock()
	p.stopped = false
	p.status = "connected"
	p.mu.Unlock()
	// ctx is the start request's context and ends when that call returns.
	// Polling must outlive it, so the poll loop runs on its own lifetime that
	// Stop cancels.
	cctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	p.cancel = cancel
	crashguard.Go(func() {
		u := tgbotapi.NewUpdate(0)
		u.Timeout = 30
		updates := bot.GetUpdatesChan(u)
		for {
			select {
			case <-cctx.Done():
				return
			case upd, ok := <-updates:
				// Closed by StopReceivingUpdates: nothing more to read.
				if !ok {
					return
				}
				if upd.Message == nil {
					continue
				}
				m := upd.Message
				chatID := fmt.Sprintf("%d", m.Chat.ID)
				title := m.Chat.Title
				if title == "" {
					title = m.Chat.FirstName
				}
				if title == "" {
					title = chatID
				}
				_ = store.UpsertChat(Chat{AccountID: acc.ID, ID: chatID, Title: title, Type: chatType(m.Chat), LastMessageAt: time.Now()})
				msg := Message{
					ID:         fmt.Sprintf("%d", m.MessageID),
					AccountID:  acc.ID,
					ChatID:     chatID,
					SenderID:   fmt.Sprintf("%d", m.From.ID),
					SenderName: strings.TrimSpace(m.From.FirstName + " " + m.From.LastName),
					Direction:  "in",
					Text:       m.Text,
					Timestamp:  time.Unix(int64(m.Date), 0),
				}
				if m.Photo != nil && len(m.Photo) > 0 {
					msg.MediaURL = "photo"
				}
				raw, _ := json.Marshal(m)
				msg.Raw = string(raw)
				onInbound(msg)
			}
		}
	})
	return nil
}

// Stop ends the update poll. StopReceivingUpdates is what stops the library's
// GetUpdatesChan goroutine, so it must run; the goroutine exits after its
// current long-poll request returns (up to the 30s poll timeout).
func (p *TelegramProvider) Stop() {
	p.mu.Lock()
	if p.bot != nil && !p.stopped {
		p.stopped = true
		p.bot.StopReceivingUpdates()
	}
	p.status = "disconnected"
	p.mu.Unlock()
	if p.cancel != nil {
		p.cancel()
	}
}

func (p *TelegramProvider) Send(ctx context.Context, chatID, text string) (string, error) {
	if p.bot == nil {
		return "", fmt.Errorf("not connected")
	}
	cid, err := parseChatID(chatID)
	if err != nil {
		return "", err
	}
	msg := tgbotapi.NewMessage(cid, text)
	sent, err := p.bot.Send(msg)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d", sent.MessageID), nil
}

func (p *TelegramProvider) Status() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status
}

func chatType(c *tgbotapi.Chat) string {
	if c.IsPrivate() {
		return "dm"
	}
	if c.IsGroup() || c.IsSuperGroup() {
		return "group"
	}
	if c.IsChannel() {
		return "channel"
	}
	return "dm"
}

func parseChatID(s string) (int64, error) {
	var id int64
	_, err := fmt.Sscanf(s, "%d", &id)
	return id, err
}

// ValidateBotToken reports whether a Telegram bot token is accepted by the
// Telegram API (a getMe call), without starting to poll. A nil error means the
// token is valid; it makes a real network call with a short timeout, so tests
// should use ValidateBotTokenWithClient to avoid hitting the network.
func ValidateBotToken(token string) error {
	client := &http.Client{Timeout: 10 * time.Second}
	_, err := tgbotapi.NewBotAPIWithClient(strings.TrimSpace(token), tgbotapi.APIEndpoint, client)
	return err
}

// ValidateBotTokenWithClient is ValidateBotToken with an injected HTTP client
// and API endpoint, so the check can be exercised against an httptest server.
func ValidateBotTokenWithClient(token, apiEndpoint string, client tgbotapi.HTTPClient) error {
	_, err := tgbotapi.NewBotAPIWithClient(strings.TrimSpace(token), apiEndpoint, client)
	return err
}
