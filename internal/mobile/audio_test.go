package mobile

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"
	"time"
)

// waitForAudioStatus polls until the device's first audio value has been
// interpreted and returns the resulting status.
func waitForAudioStatus(t *testing.T, s *Session) AudioStatus {
	t.Helper()
	var status AudioStatus
	waitForCondition(t, "audio status known", func() bool {
		st, known := s.AudioStatus()
		status = st
		return known
	})
	return status
}

func recvPacketOrFail(t *testing.T, sub *Subscription) Packet {
	t.Helper()
	select {
	case pkt := <-sub.Packets():
		return pkt
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for a video packet")
		return Packet{}
	}
}

func TestAudioStatusForCodec(t *testing.T) {
	cases := []struct {
		name      string
		codec     uint32
		available bool
	}{
		{"raw", CodecIDRaw, true},
		{"disabled sentinel", AudioCodecDisabled, false},
		{"configuration error sentinel", AudioCodecConfigError, false},
		{"unsupported codec", CodecIDOpus, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := audioStatusForCodec(tc.codec)
			if got.Available != tc.available {
				t.Fatalf("Available = %v, want %v (status %+v)", got.Available, tc.available, got)
			}
			if tc.available {
				if got.SampleRate != 48000 || got.Channels != 2 || got.Format != "pcm_s16le" || got.Codec != "raw" {
					t.Fatalf("raw status = %+v, want 48000 Hz, 2 channels, pcm_s16le", got)
				}
			} else if got.Message == "" {
				t.Fatalf("unavailable status has no message: %+v", got)
			}
		})
	}
}

func TestAudioUnavailableVideoStillStreams(t *testing.T) {
	m, f := newTestManager("SER-AUDIO-OFF")
	f.setAudioMode("disabled")
	s, err := m.Start(context.Background(), "SER-AUDIO-OFF", StartOptions{})
	if err != nil {
		t.Fatalf("Start with audio disabled: %v", err)
	}
	conns := waitForConns(t, f)
	t.Cleanup(func() {
		_ = s.Stop()
		_ = conns.video.Close()
		_ = conns.audio.Close()
		_ = conns.control.Close()
	})

	status := waitForAudioStatus(t, s)
	if status.Available || status.Message == "" {
		t.Fatalf("audio status = %+v, want unavailable with a message", status)
	}
	if s.State() != SessionStateStreaming {
		t.Fatalf("state = %q, want streaming", s.State())
	}

	sub, err := s.Subscribe()
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer func() { _ = sub.Close() }()
	expectControlType(t, conns.control, ControlTypeResetVideo)

	writeMediaPacket(t, conns.video, false, true, []byte{0, 0, 0, 1, 0x65})
	if pkt := recvPacketOrFail(t, sub); pkt.Media == nil || !pkt.Media.KeyFrame {
		t.Fatalf("video packet = %+v, want a keyframe", pkt)
	}

	if err := s.SendKey(KeyActionDown, 4, 0, 0); err != nil {
		t.Fatalf("SendKey: %v", err)
	}
	expectControlType(t, conns.control, ControlTypeInjectKeycode)
}

func TestAudioStreamFailuresLeaveVideoAndControlRunning(t *testing.T) {
	cases := []struct {
		name       string
		mode       string
		closeAudio bool // raw stream that then ends mid-session
	}{
		{"disabled sentinel", "disabled", false},
		{"configuration error sentinel", "error", false},
		{"unsupported codec", "opus", false},
		{"raw stream ends mid-session", "raw", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, f := newTestManager("SER-AUDIO-FAIL")
			f.setAudioMode(tc.mode)
			s, err := m.Start(context.Background(), "SER-AUDIO-FAIL", StartOptions{})
			if err != nil {
				t.Fatalf("Start: %v", err)
			}
			conns := waitForConns(t, f)
			t.Cleanup(func() {
				_ = s.Stop()
				_ = conns.video.Close()
				_ = conns.audio.Close()
				_ = conns.control.Close()
			})

			if tc.closeAudio {
				if st := waitForAudioStatus(t, s); !st.Available {
					t.Fatalf("raw audio status = %+v, want available before the stream ends", st)
				}
				_ = conns.audio.Close()
			}
			waitForCondition(t, "audio unavailable", func() bool {
				st, known := s.AudioStatus()
				return known && !st.Available
			})
			st, _ := s.AudioStatus()
			if st.Message == "" {
				t.Fatalf("unavailable audio status has no message: %+v", st)
			}
			if s.State() != SessionStateStreaming {
				t.Fatalf("state = %q after audio failure, want streaming (err %v)", s.State(), s.Err())
			}

			sub, err := s.Subscribe()
			if err != nil {
				t.Fatalf("Subscribe: %v", err)
			}
			defer func() { _ = sub.Close() }()
			expectControlType(t, conns.control, ControlTypeResetVideo)

			writeMediaPacket(t, conns.video, false, true, []byte{1, 2, 3, 4})
			if pkt := recvPacketOrFail(t, sub); pkt.Media == nil {
				t.Fatalf("video packet after audio failure = %+v", pkt)
			}
			if err := s.SendKey(KeyActionUp, 4, 0, 0); err != nil {
				t.Fatalf("SendKey after audio failure: %v", err)
			}
			expectControlType(t, conns.control, ControlTypeInjectKeycode)
		})
	}
}

func TestAudioFramesReachViewer(t *testing.T) {
	m, f := newTestManager("SER-AUDIO-PCM")
	s, err := m.Start(context.Background(), "SER-AUDIO-PCM", StartOptions{})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	conns := waitForConns(t, f)
	t.Cleanup(func() {
		_ = s.Stop()
		_ = conns.video.Close()
		_ = conns.audio.Close()
		_ = conns.control.Close()
	})

	status := waitForAudioStatus(t, s)
	if !status.Available || status.SampleRate != AudioSampleRate || status.Channels != AudioChannels || status.Format != "pcm_s16le" {
		t.Fatalf("audio status = %+v, want available 48000 Hz / 2 channels / pcm_s16le", status)
	}

	sub, err := s.Subscribe()
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer func() { _ = sub.Close() }()
	expectControlType(t, conns.control, ControlTypeResetVideo)

	payload := []byte{0x01, 0x00, 0xff, 0x7f, 0x00, 0x80, 0x10, 0x20}
	if err := conns.audio.SetWriteDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatalf("set audio write deadline: %v", err)
	}
	if err := writeMediaPacketTo(conns.audio, 42, false, false, payload); err != nil {
		t.Fatalf("write audio packet: %v", err)
	}
	select {
	case pkt := <-sub.AudioPackets():
		if pkt.PTS != 42 || !bytes.Equal(pkt.Payload, payload) {
			t.Fatalf("audio packet = PTS %d payload %x, want PTS 42 payload %x", pkt.PTS, pkt.Payload, payload)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("audio packet did not reach the viewer")
	}
}

func TestAudioStatusReachesLateViewer(t *testing.T) {
	m, f := newTestManager("SER-AUDIO-LATE")
	s, err := m.Start(context.Background(), "SER-AUDIO-LATE", StartOptions{})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	conns := waitForConns(t, f)
	t.Cleanup(func() {
		_ = s.Stop()
		_ = conns.video.Close()
		_ = conns.audio.Close()
		_ = conns.control.Close()
	})
	waitForAudioStatus(t, s)

	sub, err := s.Subscribe()
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer func() { _ = sub.Close() }()
	select {
	case <-sub.AudioStatusChanged():
	case <-time.After(time.Second):
		t.Fatal("late viewer was not told the audio status that was already known")
	}
	if st, known := s.AudioStatus(); !known || !st.Available {
		t.Fatalf("AudioStatus = %+v known=%v, want available", st, known)
	}
}

func TestAudioQueueDropsOldestWithoutVideoReset(t *testing.T) {
	sub := &Subscription{
		audioCh:  make(chan AudioPacket, 2),
		statusCh: make(chan struct{}, 1),
	}
	for i := 1; i <= 3; i++ {
		sub.enqueueAudio(AudioPacket{PTS: int64(i), Payload: []byte{byte(i)}})
	}
	if sub.needKeyframe || sub.needsConfig {
		t.Fatal("audio overflow changed video keyframe/config state")
	}
	first := <-sub.AudioPackets()
	second := <-sub.AudioPackets()
	if first.PTS != 2 || second.PTS != 3 {
		t.Fatalf("queued PTS = %d,%d, want the oldest (1) dropped and 2,3 kept", first.PTS, second.PTS)
	}
	select {
	case extra := <-sub.AudioPackets():
		t.Fatalf("queue held an extra packet %+v", extra)
	default:
	}
}

func TestReadAudioPacketRejectsSessionAndOversizedHeaders(t *testing.T) {
	var session [PacketHeaderSize]byte
	binary.BigEndian.PutUint32(session[0:4], SessionFlag)
	binary.BigEndian.PutUint32(session[4:8], 1080)
	binary.BigEndian.PutUint32(session[8:12], 2400)
	if _, err := ReadAudioPacket(bytes.NewReader(session[:])); err == nil {
		t.Fatal("ReadAudioPacket accepted a session header")
	}

	var oversized [PacketHeaderSize]byte
	binary.BigEndian.PutUint32(oversized[8:12], MaxAudioPayloadSize+1)
	if _, err := ReadAudioPacket(bytes.NewReader(oversized[:])); err == nil {
		t.Fatal("ReadAudioPacket accepted a payload above MaxAudioPayloadSize")
	}
}
