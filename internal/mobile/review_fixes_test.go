package mobile

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestViewerAttachTimeoutCleansUpAndAllowsRestart(t *testing.T) {
	m, f := newTestManager("SER-VIEWER")
	m.viewerAttachTimeout = 60 * time.Millisecond
	s, err := m.Start(context.Background(), "SER-VIEWER", StartOptions{})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	conns := waitForConns(t, f)
	select {
	case <-s.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("viewer-less session did not stop after timeout")
	}
	waitForCondition(t, "manager drop after viewer timeout", func() bool {
		return m.Get("SER-VIEWER") == nil
	})
	_ = conns.video.Close()
	_ = conns.control.Close()

	s2, err := m.Start(context.Background(), "SER-VIEWER", StartOptions{})
	if err != nil {
		t.Fatalf("restart after viewer timeout: %v", err)
	}
	conns2 := waitForConns(t, f)
	t.Cleanup(func() {
		_ = s2.Stop()
		_ = conns2.video.Close()
		_ = conns2.control.Close()
	})
}

func TestViewerSubscribeBeforeTimeoutKeepsSessionAlive(t *testing.T) {
	m, f := newTestManager("SER-SUB")
	m.viewerAttachTimeout = 80 * time.Millisecond
	s, err := m.Start(context.Background(), "SER-SUB", StartOptions{})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	conns := waitForConns(t, f)
	t.Cleanup(func() {
		_ = s.Stop()
		_ = conns.video.Close()
		_ = conns.control.Close()
	})
	sub, err := s.Subscribe()
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	expectControlType(t, conns.control, ControlTypeResetVideo)
	time.Sleep(180 * time.Millisecond)
	if s.State() != SessionStateStreaming {
		t.Fatalf("state after timeout window = %q, want streaming", s.State())
	}
	if err := sub.Close(); err != nil {
		t.Fatalf("sub.Close: %v", err)
	}
}

func TestTouchScrollDropStaleSizeAndReleaseUpWithStoredPosition(t *testing.T) {
	_, _, s, conns := startTestSession(t, "SER-ROT")
	sub, err := s.Subscribe()
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	expectControlType(t, conns.control, ControlTypeResetVideo)

	if err := s.SendTouch(TouchActionDown, 1, 10, 20, 2400, 1080, 1, 0, 0); err != nil {
		t.Fatalf("stale DOWN should be a benign drop: %v", err)
	}
	if err := s.SendTouch(TouchActionDown, 1, 100, 200, 1080, 2400, 1, 0, 0); err != nil {
		t.Fatalf("DOWN: %v", err)
	}
	down := decodeTouch(t, expectControlType(t, conns.control, ControlTypeInjectTouch))
	if down.action != TouchActionDown || down.id != 1 || down.x != 100 || down.y != 200 {
		t.Fatalf("DOWN = %+v", down)
	}

	if err := s.SendTouch(TouchActionMove, 1, 150, 250, 2400, 1080, 1, 0, 0); err != nil {
		t.Fatalf("stale MOVE should be a benign drop: %v", err)
	}
	// UP carries a stale size and bogus coords: it must still release using the
	// stored pointer position and the current video size.
	if err := s.SendTouch(TouchActionUp, 1, 999, 999, 2400, 1080, 0, 0, 0); err != nil {
		t.Fatalf("UP: %v", err)
	}
	up := decodeTouch(t, expectControlType(t, conns.control, ControlTypeInjectTouch))
	if up.action != TouchActionUp || up.x != 100 || up.y != 200 || up.width != 1080 || up.height != 2400 {
		t.Fatalf("UP payload = %+v, want stored 100,200 at 1080x2400", up)
	}

	if err := s.SendScroll(5, 6, 2400, 1080, 0, 1, 0); err != nil {
		t.Fatalf("stale scroll should be a benign drop: %v", err)
	}
	if err := s.SendScroll(5, 6, 1080, 2400, 0, 1, 0); err != nil {
		t.Fatalf("SendScroll: %v", err)
	}
	scroll := expectControlType(t, conns.control, ControlTypeInjectScroll)
	if len(scroll) != 21 {
		t.Fatalf("scroll message = %v", scroll)
	}
	if err := sub.Close(); err != nil {
		t.Fatalf("sub.Close: %v", err)
	}
}

func TestStartFailsFastWhenServerExits(t *testing.T) {
	for _, tc := range []struct {
		name       string
		exitBefore string
	}{
		{"before video socket", "video"},
		{"between video and control sockets", "control"},
		{"during handshake", "handshake"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, f := newTestManager("SER-EXIT")
			f.exitBefore = tc.exitBefore
			f.serverOutput = "scrcpy server exploded"
			f.serverExitErr = errors.New("exit status 1")
			started := time.Now()
			_, err := m.Start(context.Background(), "SER-EXIT", StartOptions{})
			if err == nil {
				t.Fatal("Start succeeded despite early server exit")
			}
			if !errors.Is(err, ErrServerStart) {
				t.Fatalf("error = %v, want ErrServerStart", err)
			}
			if !strings.Contains(err.Error(), "scrcpy server exploded") {
				t.Fatalf("error missing captured server output: %v", err)
			}
			if elapsed := time.Since(started); elapsed > 3*time.Second {
				t.Fatalf("Start took %s, want prompt failure", elapsed)
			}
		})
	}
}
