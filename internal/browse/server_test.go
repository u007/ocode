package browse

import (
	"strings"
	"testing"
)

func TestListenReturnsListenerAndBaseURL(t *testing.T) {
	s := New("apitoken", nil)
	ln, base, err := s.Listen("127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer ln.Close()
	if !strings.HasPrefix(base, "http://127.0.0.1:") || base == "http://127.0.0.1:0" {
		t.Fatalf("unexpected base URL %q", base)
	}
}
