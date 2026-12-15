package messaging

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/u007/ocode/internal/crashguard"
	"go.mau.fi/whatsmeow"
	waProto "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	_ "modernc.org/sqlite"
)

type WhatsAppProvider struct {
	acc       Account
	client    *whatsmeow.Client
	container *sqlstore.Container
	cancel    context.CancelFunc
	status    string
	qr        string
	mu        sync.Mutex
	dataDir   string
}

func NewWhatsAppProvider(acc Account, dataDir string) *WhatsAppProvider {
	return &WhatsAppProvider{acc: acc, status: "disconnected", dataDir: dataDir}
}

func (p *WhatsAppProvider) Name() string { return "whatsapp" }

func (p *WhatsAppProvider) Start(ctx context.Context, acc Account, store *Store, onInbound InboundHandler) error {
	// ctx is the caller's request context, which ends as soon as the start
	// call returns. whatsmeow disconnects the client and closes the QR channel
	// when the ctx it was given ends, so the provider runs on its own lifetime
	// and Stop cancels it.
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	p.cancel = cancel
	started := false
	defer func() {
		if !started {
			cancel()
		}
	}()

	p.acc = acc
	dir := filepath.Join(p.dataDir, "whatsapp", acc.ID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	dbPath := filepath.Join(dir, "session.db")
	container, err := sqlstore.New(ctx, "sqlite", "file:"+dbPath+"?_pragma=foreign_keys(1)", waLog.Noop)
	if err != nil {
		return err
	}
	p.container = container
	deviceStore, err := container.GetFirstDevice(ctx)
	if err != nil {
		return err
	}
	client := whatsmeow.NewClient(deviceStore, waLog.Noop)
	p.client = client

	client.AddEventHandler(func(evt interface{}) {
		switch v := evt.(type) {
		case *events.Message:
			chatID := v.Info.Chat.String()
			sender := v.Info.Sender.String()
			name := v.Info.PushName
			if name == "" {
				name = sender
			}
			text := ""
			if v.Message != nil {
				if c := v.Message.GetConversation(); c != "" {
					text = c
				} else if e := v.Message.GetExtendedTextMessage(); e != nil {
					text = e.GetText()
				}
			}
			_ = store.UpsertChat(Chat{AccountID: acc.ID, ID: chatID, Title: chatID, Type: "dm", LastMessageAt: time.Now()})
			onInbound(Message{
				ID:         v.Info.ID,
				AccountID:  acc.ID,
				ChatID:     chatID,
				SenderID:   sender,
				SenderName: name,
				Direction:  "in",
				Text:       text,
				Timestamp:  v.Info.Timestamp,
			})
		}
	})

	if client.Store.ID == nil {
		// Need pairing; get QR
		qrChan, err := client.GetQRChannel(ctx)
		if err != nil {
			return err
		}
		if err := client.Connect(); err != nil {
			return err
		}
		// Set before the reader starts: a channel that ends at once (timeout)
		// must not be overwritten by a status write made after it.
		p.mu.Lock()
		p.status = "awaiting_qr"
		p.mu.Unlock()
		crashguard.Go(func() {
			for evt := range qrChan {
				p.applyQREvent(evt.Event, evt.Code)
			}
		})
		started = true
		return nil
	}

	if err := client.Connect(); err != nil {
		return err
	}
	p.mu.Lock()
	p.status = "connected"
	p.mu.Unlock()
	started = true
	return nil
}

// applyQREvent folds one pairing-channel event into the provider state. A
// "code" event is a fresh QR to show. Any other event makes the code on screen
// stale, so it is cleared: "success" means the device is paired and connected,
// and anything else (timeout, error) is reported as the status itself.
func (p *WhatsAppProvider) applyQREvent(event, code string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if event == whatsmeow.QRChannelEventCode {
		p.qr = code
		p.status = "awaiting_qr"
		return
	}
	p.qr = ""
	if event == "success" {
		p.status = "connected"
		return
	}
	p.status = event
}

func (p *WhatsAppProvider) Stop() {
	if p.client != nil {
		p.client.Disconnect()
	}
	if p.container != nil {
		_ = p.container.Close()
	}
	if p.cancel != nil {
		p.cancel()
	}
	p.mu.Lock()
	p.status = "disconnected"
	p.mu.Unlock()
}

func (p *WhatsAppProvider) Send(ctx context.Context, chatID, text string) (string, error) {
	if p.client == nil {
		return "", fmt.Errorf("not connected")
	}
	jid, err := types.ParseJID(chatID)
	if err != nil {
		return "", err
	}
	resp, err := p.client.SendMessage(ctx, jid, &waProto.Message{Conversation: &text})
	if err != nil {
		return "", err
	}
	return resp.ID, nil
}

func (p *WhatsAppProvider) Status() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.qr != "" {
		return "awaiting_qr:" + p.qr
	}
	return p.status
}
