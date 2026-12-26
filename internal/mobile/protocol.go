// Package mobile implements the pure-Go scrcpy v5.2 protocol framing and
// control codec used by ocode's mobile mirroring backend.
//
// Every wire layout is pinned to the in-repo scrcpy v5.2 source under
// .superpowers/swarm/mobile-mirror/spike/s2/src/scrcpy-5.2/.
package mobile

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Handshake, packet-header and codec constants from scrcpy v5.2.
const (
	// DeviceNameFieldLength is the fixed 64-byte device-name field sent first
	// on the video socket (server DesktopConnection.java:18, app/src/server.h:16).
	DeviceNameFieldLength = 64

	// Scrcpy codec ids (app/src/demuxer.c:23-31, "fourcc" big-endian in ASCII).
	CodecIDH264 uint32 = 0x68323634 // "h264" (demuxer.c:23)
	CodecIDH265 uint32 = 0x68323635 // "h265" (demuxer.c:24)
	CodecIDAV1  uint32 = 0x00617631 // "av1"  (demuxer.c:25)
	CodecIDVP8  uint32 = 0x00767038 // "vp8"  (demuxer.c:26)
	CodecIDVP9  uint32 = 0x00767039 // "vp9"  (demuxer.c:27)
	CodecIDOpus uint32 = 0x6f707573 // "opus" (demuxer.c:28)
	CodecIDAAC  uint32 = 0x00616163 // "aac"  (demuxer.c:29)
	CodecIDFLAC uint32 = 0x666c6163 // "flac" (demuxer.c:30)
	CodecIDRaw  uint32 = 0x00726177 // "raw"  (demuxer.c:31)

	// PacketHeaderSize is the fixed 12-byte header before both session and
	// media packets (app/src/demuxer.c:12, server Streamer.java:26,91-125).
	PacketHeaderSize = 12

	// MaxPacketSize is the largest accepted media payload
	// (SC_PACKET_MAX_SIZE, app/src/demuxer.c:14).
	MaxPacketSize = 64 * 1024 * 1024

	// Media packet PTS+flags word (8 bytes big-endian, server Streamer.java:17-19,
	// app/src/demuxer.c:16-19).
	PacketFlagSession  uint64 = 1 << 63
	PacketFlagConfig   uint64 = 1 << 62
	PacketFlagKeyFrame uint64 = 1 << 61
	PacketPTSMask             = PacketFlagKeyFrame - 1

	// Session packet header word (4 bytes big-endian): high bit set plus bit 0
	// when the size change was initiated by the client
	// (server Streamer.java:95-99, app/src/demuxer.c:124-135).
	SessionFlag              uint32 = 0x80000000
	SessionFlagClientResized uint32 = 0x00000001

	// Audio socket (scrcpy v5.2). Before any packet the device writes one u32
	// big-endian value: a codec id, or a sentinel. Sentinels are
	// AudioEncoder.java writeDisableStream(false) (all zero bytes: disabled,
	// used for pre-Android-11 and capture refusal) and writeDisableStream(true)
	// (last byte 1: configuration error). Streamer.java:writeDisableStream.
	AudioCodecDisabled    uint32 = 0
	AudioCodecConfigError uint32 = 1

	// Raw PCM format of the "raw" audio codec (AudioConfig.java: SAMPLE_RATE
	// 48000, CHANNELS 2, ENCODING_PCM_16BIT; app/src/demuxer.c maps raw to
	// AV_CODEC_ID_PCM_S16LE, so samples are signed 16-bit little-endian).
	AudioSampleRate = 48000
	AudioChannels   = 2

	// MaxAudioPayloadSize bounds one raw audio packet. The server reads at most
	// AudioConfig.MAX_READ_SIZE (4096) bytes per packet; this cap only guards
	// against a corrupt size field.
	MaxAudioPayloadSize = 64 * 1024

	// AudioFrameFlag tags a WebSocket audio frame: bit 63 of the 8-byte word.
	// Video media frames never set it (ParseMediaHeader rejects it and the
	// server masks the PTS to 61 bits), so a first byte >= 0x80 can only be an
	// audio frame.
	AudioFrameFlag uint64 = 1 << 63
)

// ErrInvalidCodec reports a codec id that the scrcpy demuxer rejects: the
// disabled-stream (0) and configuration-error (1) sentinels, or an unknown id
// (app/src/demuxer.c:208-228).
var ErrInvalidCodec = errors.New("mobile: invalid codec id")

// Handshake is the device metadata read from the video socket: a 64-byte
// zero-padded device name followed by the 4-byte codec id
// (server DesktopConnection.java:165-175, app/src/server.c:603-615).
type Handshake struct {
	DeviceName string
	CodecID    uint32
}

// SessionInfo is the 12-byte session packet describing the current video size
// (server Streamer.java:91-104, app/src/demuxer.c:124-135).
type SessionInfo struct {
	Width         uint32
	Height        uint32
	ClientResized bool
}

// MediaHeader is the parsed 12-byte header of a media packet.
type MediaHeader struct {
	PTS      int64
	Config   bool
	KeyFrame bool
	Size     uint32
}

// MediaPacket is one media packet header plus its raw payload.
type MediaPacket struct {
	PTS      int64
	Config   bool
	KeyFrame bool
	Payload  []byte
}

// Packet is one item of a scrcpy video stream: either Session or Media is set.
type Packet struct {
	Session *SessionInfo
	Media   *MediaPacket
}

// ReadHandshake reads the 64-byte device name and 4-byte codec id from r.
// It rejects a truncated handshake and codec ids rejected by the demuxer.
func ReadHandshake(r io.Reader) (Handshake, error) {
	var nameField [DeviceNameFieldLength]byte
	if _, err := io.ReadFull(r, nameField[:]); err != nil {
		return Handshake{}, fmt.Errorf("mobile: read device name: %w", err)
	}
	var codecField [4]byte
	if _, err := io.ReadFull(r, codecField[:]); err != nil {
		return Handshake{}, fmt.Errorf("mobile: read codec id: %w", err)
	}
	codecID := binary.BigEndian.Uint32(codecField[:])
	if err := validateCodecID(codecID); err != nil {
		return Handshake{}, err
	}
	return Handshake{DeviceName: parseDeviceName(nameField[:]), CodecID: codecID}, nil
}

func validateCodecID(id uint32) error {
	switch id {
	case CodecIDH264, CodecIDH265, CodecIDAV1, CodecIDVP8, CodecIDVP9,
		CodecIDOpus, CodecIDAAC, CodecIDFLAC, CodecIDRaw:
		return nil
	default:
		return fmt.Errorf("%w: 0x%08x", ErrInvalidCodec, id)
	}
}

// parseDeviceName mirrors the C client: it forces byte 63 to NUL and treats
// the field as a C string (app/src/server.c:611-614). The server zero-pads
// the field and truncates the name to 63 bytes on a UTF-8 boundary
// (server DesktopConnection.java:165-173).
func parseDeviceName(field []byte) string {
	end := len(field)
	if end > DeviceNameFieldLength-1 {
		end = DeviceNameFieldLength - 1
	}
	if i := bytes.IndexByte(field[:end], 0); i >= 0 {
		end = i
	}
	return string(field[:end])
}

// ParseSessionHeader parses a 12-byte session packet header:
//
//	bytes 0..3  flags (0x80000000 session bit, bit 0 client resized)
//	bytes 4..7  video width  (u32 big-endian)
//	bytes 8..11 video height (u32 big-endian)
//
// It rejects a wrong length, a header without the session bit, and a zero
// width or height (app/src/demuxer.c:129-135,258-262).
func ParseSessionHeader(hdr []byte) (SessionInfo, error) {
	if len(hdr) != PacketHeaderSize {
		return SessionInfo{}, fmt.Errorf("mobile: session header length %d, want %d", len(hdr), PacketHeaderSize)
	}
	flags := binary.BigEndian.Uint32(hdr[0:4])
	if flags&SessionFlag == 0 {
		return SessionInfo{}, fmt.Errorf("mobile: header flags 0x%08x do not set the session bit", flags)
	}
	width := binary.BigEndian.Uint32(hdr[4:8])
	height := binary.BigEndian.Uint32(hdr[8:12])
	if width == 0 || height == 0 {
		return SessionInfo{}, fmt.Errorf("mobile: invalid session video size %dx%d", width, height)
	}
	return SessionInfo{
		Width:         width,
		Height:        height,
		ClientResized: flags&SessionFlagClientResized != 0,
	}, nil
}

// ParseMediaHeader parses a 12-byte media packet header:
//
//	bytes 0..7  PTS+flags word (bit 63 session, bit 62 config, bit 61 keyframe,
//	            bits 0..60 PTS)
//	bytes 8..11 payload size (u32 big-endian)
//
// It rejects a wrong length, a session header, size 0, and a size above
// MaxPacketSize (app/src/demuxer.c:139-187).
//
// PTS is the masked 61-bit value. When Config is true the C demuxer discards
// the PTS (demuxer.c:179-181), and Streamer writes only the config flag
// (Streamer.java:109-118), so PTS is normally 0 for config packets.
func ParseMediaHeader(hdr []byte) (MediaHeader, error) {
	if len(hdr) != PacketHeaderSize {
		return MediaHeader{}, fmt.Errorf("mobile: media header length %d, want %d", len(hdr), PacketHeaderSize)
	}
	ptsFlags := binary.BigEndian.Uint64(hdr[0:8])
	if ptsFlags&PacketFlagSession != 0 {
		return MediaHeader{}, errors.New("mobile: header is a session packet, not a media packet")
	}
	size := binary.BigEndian.Uint32(hdr[8:12])
	if size == 0 {
		return MediaHeader{}, errors.New("mobile: invalid media packet length 0")
	}
	if size > MaxPacketSize {
		return MediaHeader{}, fmt.Errorf("mobile: invalid media packet length %d (max %d)", size, MaxPacketSize)
	}
	return MediaHeader{
		PTS:      int64(ptsFlags & PacketPTSMask),
		Config:   ptsFlags&PacketFlagConfig != 0,
		KeyFrame: ptsFlags&PacketFlagKeyFrame != 0,
		Size:     size,
	}, nil
}

// ReadPacket reads one 12-byte header and, for a media packet, its payload.
// A session packet returns Packet{Session: ...}; a media packet returns
// Packet{Media: ...}. It rejects truncated headers/payloads, a zero or
// oversized payload length, and an invalid session size.
func ReadPacket(r io.Reader) (Packet, error) {
	var hdr [PacketHeaderSize]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return Packet{}, fmt.Errorf("mobile: read packet header: %w", err)
	}
	if hdr[0]&0x80 != 0 {
		session, err := ParseSessionHeader(hdr[:])
		if err != nil {
			return Packet{}, err
		}
		return Packet{Session: &session}, nil
	}
	header, err := ParseMediaHeader(hdr[:])
	if err != nil {
		return Packet{}, err
	}
	payload := make([]byte, header.Size)
	if _, err := io.ReadFull(r, payload); err != nil {
		return Packet{}, fmt.Errorf("mobile: read media payload (%d bytes): %w", header.Size, err)
	}
	return Packet{Media: &MediaPacket{
		PTS:      header.PTS,
		Config:   header.Config,
		KeyFrame: header.KeyFrame,
		Payload:  payload,
	}}, nil
}

// AudioPacket is one raw PCM chunk read from the device audio socket. PTS is
// the scrcpy timestamp (microseconds) with the flag bits masked off; it may be
// zero for raw capture and must not be used for A/V sync.
type AudioPacket struct {
	PTS     int64
	Payload []byte
}

// ReadAudioCodec reads the u32 big-endian value the device writes first on the
// audio socket: a codec id or AudioCodecDisabled / AudioCodecConfigError. It
// does not judge the value; the session maps it to an AudioStatus.
func ReadAudioCodec(r io.Reader) (uint32, error) {
	var field [4]byte
	if _, err := io.ReadFull(r, field[:]); err != nil {
		return 0, fmt.Errorf("mobile: read audio codec id: %w", err)
	}
	return binary.BigEndian.Uint32(field[:]), nil
}

// ReadAudioPacket reads one 12-byte media header and its raw PCM payload from
// the audio socket. Audio has no session packets, so a session header, a zero
// size, or a size above MaxAudioPayloadSize is an error.
func ReadAudioPacket(r io.Reader) (AudioPacket, error) {
	var hdr [PacketHeaderSize]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return AudioPacket{}, fmt.Errorf("mobile: read audio packet header: %w", err)
	}
	header, err := ParseMediaHeader(hdr[:])
	if err != nil {
		return AudioPacket{}, err
	}
	if header.Size > MaxAudioPayloadSize {
		return AudioPacket{}, fmt.Errorf("mobile: audio packet length %d exceeds %d", header.Size, MaxAudioPayloadSize)
	}
	payload := make([]byte, header.Size)
	if _, err := io.ReadFull(r, payload); err != nil {
		return AudioPacket{}, fmt.Errorf("mobile: read audio payload (%d bytes): %w", header.Size, err)
	}
	return AudioPacket{PTS: header.PTS, Payload: payload}, nil
}
