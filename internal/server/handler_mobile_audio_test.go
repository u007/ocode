package server

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/u007/ocode/internal/mobile"
)

// TestMobileStreamSendsAudioStatusThenBinaryAudioFrame checks the WS contract
// for raw audio: a JSON audio_status with the PCM format, then binary frames
// tagged with bit 63 and carrying the PCM payload unchanged.
func TestMobileStreamSendsAudioStatusThenBinaryAudioFrame(t *testing.T) {
	sess := newFakeMobileSession("dev-audio")
	sess.setAudioStatus(mobile.AudioStatus{
		Available:  true,
		Codec:      "raw",
		SampleRate: 48000,
		Channels:   2,
		Format:     "pcm_s16le",
	})
	mgr := newFakeMobileManager(sess)
	_, ts := newMobileTestServer(t, mgr)
	conn := mustDialMobileWS(t, ts, "dev-audio")

	expectMobileWSMeta(t, conn, "h264", 1080, 2400, false)
	status := readMobileWSJSON(t, conn)
	if status["type"] != "audio_status" || status["available"] != true ||
		status["sampleRate"] != float64(48000) || status["channels"] != float64(2) ||
		status["format"] != "pcm_s16le" || status["codec"] != "raw" {
		t.Fatalf("audio_status = %v, want available raw 48000 Hz / 2 channels / pcm_s16le", status)
	}

	payload := []byte{0x01, 0x00, 0xff, 0x7f}
	if !sess.pushAudio(mobile.AudioPacket{PTS: 42, Payload: payload}) {
		t.Fatal("pushAudio: no viewer subscribed")
	}
	frame := readMobileWSBinary(t, conn)
	if len(frame) != mobile.PacketHeaderSize+len(payload) {
		t.Fatalf("audio frame length = %d, want %d", len(frame), mobile.PacketHeaderSize+len(payload))
	}
	flags := binary.BigEndian.Uint64(frame[0:8])
	if flags&mobile.AudioFrameFlag == 0 {
		t.Fatalf("audio frame flags %#x lack the audio tag bit", flags)
	}
	if pts := flags &^ mobile.AudioFrameFlag; pts != 42 {
		t.Fatalf("audio frame PTS = %d, want 42", pts)
	}
	if size := binary.BigEndian.Uint32(frame[8:12]); size != uint32(len(payload)) {
		t.Fatalf("audio frame size = %d, want %d", size, len(payload))
	}
	if !bytes.Equal(frame[mobile.PacketHeaderSize:], payload) {
		t.Fatalf("audio payload = %x, want %x", frame[mobile.PacketHeaderSize:], payload)
	}
}

// TestMobileStreamAudioUnavailableIsNoticeAndVideoContinues checks that an
// unavailable audio state is only a JSON notice, and that the next video frame
// is still a plain video frame (first byte below 0x80).
func TestMobileStreamAudioUnavailableIsNoticeAndVideoContinues(t *testing.T) {
	sess := newFakeMobileSession("dev-audio-off")
	sess.setAudioStatus(mobile.AudioStatus{Message: "audio is disabled on the device"})
	mgr := newFakeMobileManager(sess)
	_, ts := newMobileTestServer(t, mgr)
	conn := mustDialMobileWS(t, ts, "dev-audio-off")

	expectMobileWSMeta(t, conn, "h264", 1080, 2400, false)
	status := readMobileWSJSON(t, conn)
	if status["type"] != "audio_status" || status["available"] != false ||
		status["message"] != "audio is disabled on the device" {
		t.Fatalf("audio_status = %v, want available:false with the message", status)
	}
	if _, ok := status["sampleRate"]; ok {
		t.Fatalf("unavailable audio_status carries a sampleRate: %v", status)
	}

	keyframe := []byte{0, 0, 0, 1, 0x65}
	if !sess.push(mobile.Packet{Media: &mobile.MediaPacket{KeyFrame: true, Payload: keyframe}}) {
		t.Fatal("push video: no viewer subscribed")
	}
	frame := readMobileWSBinary(t, conn)
	if len(frame) != mobile.PacketHeaderSize+len(keyframe) {
		t.Fatalf("video frame length = %d, want %d", len(frame), mobile.PacketHeaderSize+len(keyframe))
	}
	if frame[0]&0x80 != 0 {
		t.Fatalf("video frame first byte %#x carries the audio tag", frame[0])
	}
}
