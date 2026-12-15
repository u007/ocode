package messaging

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestTelegramPollOutlivesStartContextAndStopEndsIt checks the two halves of the
// poll lifetime: polling keeps running after the start request's context ends,
// and Stop halts it (so a replaced provider does not keep polling the token).
func TestTelegramPollOutlivesStartContextAndStopEndsIt(t *testing.T) {
	var polls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"ok":     true,
				"result": map[string]interface{}{"id": 1, "is_bot": true, "first_name": "Bot", "username": "bot"},
			})
		case strings.HasSuffix(r.URL.Path, "/getUpdates"):
			n := polls.Add(1)
			time.Sleep(10 * time.Millisecond)
			result := []interface{}{}
			if n == 1 {
				result = append(result, map[string]interface{}{
					"update_id": 1,
					"message": map[string]interface{}{
						"message_id": 5,
						"date":       1,
						"chat":       map[string]interface{}{"id": 42, "type": "private", "first_name": "A"},
						"from":       map[string]interface{}{"id": 7, "first_name": "B"},
						"text":       "hi",
					},
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "result": result})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	old := telegramAPIEndpoint
	telegramAPIEndpoint = srv.URL + "/bot%s/%s"
	defer func() { telegramAPIEndpoint = old }()

	st, err := NewStore(filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	acc := Account{ID: "tg-1", Provider: ProviderTelegram, Credentials: "123:ABC"}
	got := make(chan Message, 4)
	p := NewTelegramProvider(acc)
	ctx, cancel := context.WithCancel(context.Background())
	if err := p.Start(ctx, acc, st, func(m Message) { got <- m }); err != nil {
		t.Fatalf("start: %v", err)
	}
	// The start request ends here. Polling must keep delivering.
	cancel()
	select {
	case m := <-got:
		if m.Text != "hi" {
			t.Fatalf("update text = %q, want hi", m.Text)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no update delivered after the start context ended")
	}

	p.Stop()
	// One in-flight poll may finish after Stop; after that polling must stop.
	time.Sleep(150 * time.Millisecond)
	before := polls.Load()
	time.Sleep(300 * time.Millisecond)
	if after := polls.Load(); after != before {
		t.Fatalf("polling continued after Stop: %d -> %d getUpdates calls", before, after)
	}

	// A second Stop must not panic (StopReceivingUpdates closes a channel).
	p.Stop()
}
