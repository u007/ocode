package mobile

import (
	"bytes"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"testing"
)

func decodeHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("bad test hex %q: %v", s, err)
	}
	return b
}

func assertHex(t *testing.T, got []byte, wantHex string) {
	t.Helper()
	want := decodeHex(t, wantHex)
	if !bytes.Equal(got, want) {
		t.Fatalf("bytes mismatch:\n got  %x (%d bytes)\n want %x (%d bytes)", got, len(got), want, len(want))
	}
}

func handshakeBytes(name string, codec uint32) []byte {
	field := make([]byte, DeviceNameFieldLength+4)
	copy(field, name)
	field[DeviceNameFieldLength] = byte(codec >> 24)
	field[DeviceNameFieldLength+1] = byte(codec >> 16)
	field[DeviceNameFieldLength+2] = byte(codec >> 8)
	field[DeviceNameFieldLength+3] = byte(codec)
	return field
}

func TestReadHandshakeGolden(t *testing.T) {
	// Recorded on the spike device: device name "22021211RG", codec h264.
	raw := make([]byte, 68)
	copy(raw, "22021211RG")
	copy(raw[64:], []byte{0x68, 0x32, 0x36, 0x34})

	got, err := ReadHandshake(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("ReadHandshake: %v", err)
	}
	if got.DeviceName != "22021211RG" {
		t.Fatalf("DeviceName = %q, want %q", got.DeviceName, "22021211RG")
	}
	if got.CodecID != 0x68323634 {
		t.Fatalf("CodecID = 0x%08x, want 0x68323634", got.CodecID)
	}
}

func TestReadHandshakeAcceptsKnownCodecs(t *testing.T) {
	cases := []struct {
		name string
		id   uint32
	}{
		{"h264", 0x68323634},
		{"h265", 0x68323635},
		{"av1", 0x00617631},
		{"vp8", 0x00767038},
		{"vp9", 0x00767039},
		{"opus", 0x6f707573},
		{"aac", 0x00616163},
		{"flac", 0x666c6163},
		{"raw", 0x00726177},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hs, err := ReadHandshake(bytes.NewReader(handshakeBytes("dev", tc.id)))
			if err != nil {
				t.Fatalf("ReadHandshake(0x%08x): %v", tc.id, err)
			}
			if hs.CodecID != tc.id {
				t.Fatalf("CodecID = 0x%08x, want 0x%08x", hs.CodecID, tc.id)
			}
		})
	}
}

func TestReadHandshakeRejectsInvalidCodec(t *testing.T) {
	for _, id := range []uint32{0, 1, 2, 0xdeadbeef, 0xffffffff} {
		_, err := ReadHandshake(bytes.NewReader(handshakeBytes("dev", id)))
		if err == nil {
			t.Fatalf("ReadHandshake codec 0x%08x: expected error", id)
		}
		if !errors.Is(err, ErrInvalidCodec) {
			t.Fatalf("ReadHandshake codec 0x%08x: error %v does not wrap ErrInvalidCodec", id, err)
		}
	}
}

func TestReadHandshakeTruncated(t *testing.T) {
	cases := []struct {
		name string
		raw  []byte
	}{
		{"empty", nil},
		{"short name", make([]byte, 63)},
		{"no codec", make([]byte, 64)},
		{"partial codec", make([]byte, 67)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ReadHandshake(bytes.NewReader(tc.raw)); err == nil {
				t.Fatal("expected error for truncated handshake")
			}
		})
	}
}

func TestReadHandshakeNameParsing(t *testing.T) {
	t.Run("full 64-byte name forced to 63", func(t *testing.T) {
		// app/src/server.c:612 forces byte 63 to NUL, so byte 63 is discarded.
		raw := handshakeBytes(strings.Repeat("A", 64), CodecIDH264)
		hs, err := ReadHandshake(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("ReadHandshake: %v", err)
		}
		if hs.DeviceName != strings.Repeat("A", 63) {
			t.Fatalf("DeviceName = %q, want 63 A's", hs.DeviceName)
		}
	})
	t.Run("embedded NUL terminates name", func(t *testing.T) {
		raw := handshakeBytes("ABC\x00DEF", CodecIDH264)
		hs, err := ReadHandshake(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("ReadHandshake: %v", err)
		}
		if hs.DeviceName != "ABC" {
			t.Fatalf("DeviceName = %q, want %q", hs.DeviceName, "ABC")
		}
	})
	t.Run("UTF-8 name", func(t *testing.T) {
		raw := handshakeBytes("POCO-é", CodecIDH264)
		hs, err := ReadHandshake(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("ReadHandshake: %v", err)
		}
		if hs.DeviceName != "POCO-é" {
			t.Fatalf("DeviceName = %q, want %q", hs.DeviceName, "POCO-é")
		}
	})
}

func TestParseSessionHeaderGolden(t *testing.T) {
	t.Run("1080x2400 from s3 spike", func(t *testing.T) {
		info, err := ParseSessionHeader(decodeHex(t, "800000000000043800000960"))
		if err != nil {
			t.Fatalf("ParseSessionHeader: %v", err)
		}
		want := SessionInfo{Width: 1080, Height: 2400, ClientResized: false}
		if info != want {
			t.Fatalf("SessionInfo = %+v, want %+v", info, want)
		}
	})
	t.Run("client resized bit", func(t *testing.T) {
		info, err := ParseSessionHeader(decodeHex(t, "800000010000043800000960"))
		if err != nil {
			t.Fatalf("ParseSessionHeader: %v", err)
		}
		if !info.ClientResized {
			t.Fatal("ClientResized = false, want true")
		}
		if info.Width != 1080 || info.Height != 2400 {
			t.Fatalf("size = %dx%d, want 1080x2400", info.Width, info.Height)
		}
	})
	t.Run("header only inspects bit 0 of flags", func(t *testing.T) {
		info, err := ParseSessionHeader(decodeHex(t, "800000020000043800000960"))
		if err != nil {
			t.Fatalf("ParseSessionHeader: %v", err)
		}
		if info.ClientResized {
			t.Fatal("ClientResized = true, want false for flags 0x80000002")
		}
	})
}

func TestParseSessionHeaderRejectsInvalid(t *testing.T) {
	cases := []struct {
		name string
		hex  string
	}{
		{"empty", ""},
		{"short header", "8000000000000438000009"},
		{"long header", "80000000000004380000096000"},
		{"media header not session", "400000000000000000000005"},
		{"zero width", "800000000000000000000960"},
		{"zero height", "800000000000043800000000"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseSessionHeader(decodeHex(t, tc.hex)); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestParseMediaHeaderGolden(t *testing.T) {
	cases := []struct {
		name string
		hex  string
		want MediaHeader
	}{
		{
			name: "config packet",
			hex:  "400000000000000000000005",
			want: MediaHeader{PTS: 0, Config: true, KeyFrame: false, Size: 5},
		},
		{
			name: "key frame with PTS",
			hex:  "200000000001e24000000010",
			want: MediaHeader{PTS: 123456, Config: false, KeyFrame: true, Size: 16},
		},
		{
			name: "plain frame with PTS",
			hex:  "000000000001e24000000010",
			want: MediaHeader{PTS: 123456, Config: false, KeyFrame: false, Size: 16},
		},
		{
			name: "config and key frame flags both masked out of PTS",
			hex:  "600000000001e24000000007",
			want: MediaHeader{PTS: 123456, Config: true, KeyFrame: true, Size: 7},
		},
		{
			name: "max 61-bit PTS",
			hex:  "1fffffffffffffff00000001",
			want: MediaHeader{PTS: 0x1fffffffffffffff, Size: 1},
		},
		{
			name: "exact max payload size",
			hex:  "000000000001e24004000000",
			want: MediaHeader{PTS: 123456, Size: 0x04000000},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseMediaHeader(decodeHex(t, tc.hex))
			if err != nil {
				t.Fatalf("ParseMediaHeader: %v", err)
			}
			if got != tc.want {
				t.Fatalf("MediaHeader = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestParseMediaHeaderRejectsInvalid(t *testing.T) {
	cases := []struct {
		name string
		hex  string
	}{
		{"empty", ""},
		{"short header", "4000000000000000000000"},
		{"long header", "40000000000000000000000500"},
		{"session header", "800000000000043800000960"},
		{"zero length", "400000000000000000000000"},
		{"length over max by one", "000000000001e24004000001"},
		{"length all ones", "000000000001e240ffffffff"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseMediaHeader(decodeHex(t, tc.hex)); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestReadPacketSequence(t *testing.T) {
	stream := strings.Join([]string{
		"800000000000043800000960",             // session 1080x2400
		"400000000000000000000004", "6742c01f", // config, 4 bytes
		"200000000001e24000000003", "658884", // keyframe, PTS 123456
		"800000010000078000000438",         // session 1920x1080, client resized
		"00000000000f424000000002", "aacd", // plain, PTS 1000000
	}, "")
	r := bytes.NewReader(decodeHex(t, stream))

	p, err := ReadPacket(r)
	if err != nil {
		t.Fatalf("ReadPacket #1: %v", err)
	}
	if p.Session == nil || p.Media != nil {
		t.Fatalf("packet #1 = %+v, want session", p)
	}
	if *p.Session != (SessionInfo{Width: 1080, Height: 2400, ClientResized: false}) {
		t.Fatalf("packet #1 session = %+v", *p.Session)
	}

	p, err = ReadPacket(r)
	if err != nil {
		t.Fatalf("ReadPacket #2: %v", err)
	}
	if p.Media == nil || p.Session != nil {
		t.Fatalf("packet #2 = %+v, want media", p)
	}
	if !p.Media.Config || p.Media.KeyFrame || p.Media.PTS != 0 {
		t.Fatalf("packet #2 flags = %+v", *p.Media)
	}
	assertHex(t, p.Media.Payload, "6742c01f")

	p, err = ReadPacket(r)
	if err != nil {
		t.Fatalf("ReadPacket #3: %v", err)
	}
	if p.Media == nil || p.Media.Config || !p.Media.KeyFrame || p.Media.PTS != 123456 {
		t.Fatalf("packet #3 = %+v", p)
	}
	assertHex(t, p.Media.Payload, "658884")

	p, err = ReadPacket(r)
	if err != nil {
		t.Fatalf("ReadPacket #4: %v", err)
	}
	if p.Session == nil || !p.Session.ClientResized || p.Session.Width != 1920 || p.Session.Height != 1080 {
		t.Fatalf("packet #4 = %+v", p)
	}

	p, err = ReadPacket(r)
	if err != nil {
		t.Fatalf("ReadPacket #5: %v", err)
	}
	if p.Media == nil || p.Media.Config || p.Media.KeyFrame || p.Media.PTS != 1000000 {
		t.Fatalf("packet #5 = %+v", p)
	}
	assertHex(t, p.Media.Payload, "aacd")

	if _, err := ReadPacket(r); !errors.Is(err, io.EOF) {
		t.Fatalf("ReadPacket at EOF: err = %v, want io.EOF", err)
	}
}

func TestReadPacketRejectsTruncatedAndImpossible(t *testing.T) {
	cases := []struct {
		name string
		hex  string
	}{
		{"truncated header", "8000000000000438000009"},
		{"truncated media payload", "000000000001e2400000000a6162636465"},
		{"media payload zero length", "400000000000000000000000"},
		{"media payload over max", "000000000001e24004000001"},
		{"media payload all ones", "000000000001e240ffffffff"},
		{"session zero size", "800000000000000000000960"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ReadPacket(bytes.NewReader(decodeHex(t, tc.hex))); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}
