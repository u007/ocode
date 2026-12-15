package messaging

import "testing"

// applyQREvent is the whole pairing-status transition; Status() is what the
// account list and /qr endpoint read, so the tests assert through Status().
func TestWhatsAppQRTransitions(t *testing.T) {
	p := NewWhatsAppProvider(Account{ID: "wa-1"}, t.TempDir())

	steps := []struct {
		name  string
		event string
		code  string
		want  string
	}{
		{"code shows the QR", "code", "CODE-1", "awaiting_qr:CODE-1"},
		{"a newer code replaces the old", "code", "CODE-2", "awaiting_qr:CODE-2"},
		{"success clears the QR and connects", "success", "", "connected"},
		{"code after success re-enters pairing", "code", "CODE-3", "awaiting_qr:CODE-3"},
		{"timeout clears the QR and is the status", "timeout", "", "timeout"},
		{"code then error clears the QR", "code", "CODE-4", "awaiting_qr:CODE-4"},
		{"error event is the status", "err-client-outdated", "", "err-client-outdated"},
	}
	for _, s := range steps {
		p.applyQREvent(s.event, s.code)
		if got := p.Status(); got != s.want {
			t.Fatalf("%s: Status() = %q, want %q", s.name, got, s.want)
		}
	}
}

func TestWhatsAppQRClearedOnNonCodeEvent(t *testing.T) {
	p := NewWhatsAppProvider(Account{ID: "wa-1"}, t.TempDir())
	p.applyQREvent("code", "CODE-1")
	p.applyQREvent("timeout", "")
	p.mu.Lock()
	qr := p.qr
	p.mu.Unlock()
	if qr != "" {
		t.Fatalf("qr after timeout = %q, want empty", qr)
	}
}

func TestWhatsAppStatusWithoutQR(t *testing.T) {
	p := NewWhatsAppProvider(Account{ID: "wa-1"}, t.TempDir())
	if got := p.Status(); got != "disconnected" {
		t.Fatalf("initial Status() = %q, want disconnected", got)
	}
}
