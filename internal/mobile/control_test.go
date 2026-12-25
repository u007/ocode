package mobile

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestEncodeInjectKeycodeGolden(t *testing.T) {
	// app/tests/test_control_msg_serialize.c:9-31: ACTION_UP, ENTER, repeat 5,
	// META_SHIFT_ON | META_SHIFT_LEFT_ON.
	got := EncodeInjectKeycode(KeyActionUp, 0x42, 5, 0x41)
	assertHex(t, got, "0001000000420000000500000041")
	if len(got) != 14 {
		t.Fatalf("length = %d, want 14", len(got))
	}
}

func TestEncodeInjectTextGolden(t *testing.T) {
	t.Run("hello world", func(t *testing.T) {
		got, err := EncodeInjectText("hello, world!")
		if err != nil {
			t.Fatalf("EncodeInjectText: %v", err)
		}
		assertHex(t, got, "010000000d68656c6c6f2c20776f726c6421")
		if len(got) != 18 {
			t.Fatalf("length = %d, want 18", len(got))
		}
	})
	t.Run("empty", func(t *testing.T) {
		got, err := EncodeInjectText("")
		if err != nil {
			t.Fatalf("EncodeInjectText: %v", err)
		}
		assertHex(t, got, "0100000000")
	})
	t.Run("UTF-8 aéûoç", func(t *testing.T) {
		got, err := EncodeInjectText("aéûoç")
		if err != nil {
			t.Fatalf("EncodeInjectText: %v", err)
		}
		assertHex(t, got, "010000000861c3a9c3bb6fc3a7")
		if len(got) != 13 {
			t.Fatalf("length = %d, want 13", len(got))
		}
	})
	t.Run("max 300 bytes", func(t *testing.T) {
		got, err := EncodeInjectText(strings.Repeat("a", 300))
		if err != nil {
			t.Fatalf("EncodeInjectText: %v", err)
		}
		assertHex(t, got, "010000012c"+strings.Repeat("61", 300))
		if len(got) != 305 {
			t.Fatalf("length = %d, want 305", len(got))
		}
	})
	t.Run("UTF-8 exact 300 bytes", func(t *testing.T) {
		text := strings.Repeat("a", 298) + "é" // 298 + 2 = 300 bytes
		got, err := EncodeInjectText(text)
		if err != nil {
			t.Fatalf("EncodeInjectText: %v", err)
		}
		assertHex(t, got, "010000012c"+strings.Repeat("61", 298)+"c3a9")
	})
	t.Run("over 300 bytes rejected", func(t *testing.T) {
		if got, err := EncodeInjectText(strings.Repeat("a", 301)); err == nil {
			t.Fatalf("expected error for 301 bytes, got %x", got)
		}
		if got, err := EncodeInjectText(strings.Repeat("a", 299) + "é"); err == nil {
			t.Fatalf("expected error for 301 UTF-8 bytes, got %x", got)
		}
	})
}

func TestEncodeInjectTouchGolden(t *testing.T) {
	t.Run("client serialize golden", func(t *testing.T) {
		// app/tests/test_control_msg_serialize.c:77-114.
		got, err := EncodeInjectTouch(TouchActionDown, 0x1234567887654321,
			Position{X: 100, Y: 200, ScreenWidth: 1080, ScreenHeight: 1920},
			1.0, 1, 1)
		if err != nil {
			t.Fatalf("EncodeInjectTouch: %v", err)
		}
		assertHex(t, got, "0200123456788765432100000064000000c804380780ffff0000000100000001")
		if len(got) != 32 {
			t.Fatalf("length = %d, want 32", len(got))
		}
	})

	// Recorded frames from spike/s3/result.json (1080x2400 session).
	spike := []struct {
		name      string
		action    byte
		pointerID int64
		pos       Position
		pressure  float32
		hex       string
	}{
		{
			name:      "tap down",
			action:    TouchActionDown,
			pointerID: 10,
			pos:       Position{X: 350, Y: 650, ScreenWidth: 1080, ScreenHeight: 2400},
			pressure:  1.0,
			hex:       "0200000000000000000a0000015e0000028a04380960ffff0000000000000000",
		},
		{
			name:      "tap up",
			action:    TouchActionUp,
			pointerID: 10,
			pos:       Position{X: 350, Y: 650, ScreenWidth: 1080, ScreenHeight: 2400},
			pressure:  0,
			hex:       "0201000000000000000a0000015e0000028a0438096000000000000000000000",
		},
		{
			name:      "pinch down second finger",
			action:    TouchActionDown,
			pointerID: 11,
			pos:       Position{X: 540, Y: 800, ScreenWidth: 1080, ScreenHeight: 2400},
			pressure:  1.0,
			hex:       "0200000000000000000b0000021c0000032004380960ffff0000000000000000",
		},
		{
			name:      "pinch move last first finger",
			action:    TouchActionMove,
			pointerID: 10,
			pos:       Position{X: 540, Y: 380, ScreenWidth: 1080, ScreenHeight: 2400},
			pressure:  1.0,
			hex:       "0202000000000000000a0000021c0000017c04380960ffff0000000000000000",
		},
		{
			name:      "pinch up first finger",
			action:    TouchActionUp,
			pointerID: 10,
			pos:       Position{X: 540, Y: 380, ScreenWidth: 1080, ScreenHeight: 2400},
			pressure:  0,
			hex:       "0201000000000000000a0000021c0000017c0438096000000000000000000000",
		},
	}
	for _, tc := range spike {
		t.Run(tc.name, func(t *testing.T) {
			got, err := EncodeInjectTouch(tc.action, tc.pointerID, tc.pos, tc.pressure, 0, 0)
			if err != nil {
				t.Fatalf("EncodeInjectTouch: %v", err)
			}
			assertHex(t, got, tc.hex)
		})
	}

	t.Run("negative pointer and large/negative coordinates", func(t *testing.T) {
		got, err := EncodeInjectTouch(TouchActionDown, -1,
			Position{X: -5, Y: 2147483647, ScreenWidth: 0xffff, ScreenHeight: 1},
			0.5, 0, 0)
		if err != nil {
			t.Fatalf("EncodeInjectTouch: %v", err)
		}
		assertHex(t, got, "0200fffffffffffffffffffffffb7fffffffffff000180000000000000000000")
	})

	t.Run("pressure fixed point", func(t *testing.T) {
		pos := Position{X: 10, Y: 20, ScreenWidth: 1080, ScreenHeight: 2400}
		cases := []struct {
			pressure float32
			hex      string
		}{
			{0, "0200000000000000000a0000000a000000140438096000000000000000000000"},
			{0.25, "0200000000000000000a0000000a000000140438096040000000000000000000"},
			{0.5, "0200000000000000000a0000000a000000140438096080000000000000000000"},
			{0.75, "0200000000000000000a0000000a0000001404380960c0000000000000000000"},
			{1.0, "0200000000000000000a0000000a0000001404380960ffff0000000000000000"},
		}
		for _, tc := range cases {
			got, err := EncodeInjectTouch(TouchActionDown, 10, pos, tc.pressure, 0, 0)
			if err != nil {
				t.Fatalf("EncodeInjectTouch pressure %v: %v", tc.pressure, err)
			}
			assertHex(t, got, tc.hex)
		}
	})

	t.Run("invalid action rejected", func(t *testing.T) {
		for _, action := range []byte{3, 4, 5, 6, 7, 255} {
			if _, err := EncodeInjectTouch(action, 1, Position{}, 0, 0, 0); err == nil {
				t.Fatalf("action %d: expected error", action)
			}
		}
	})

	t.Run("invalid pressure rejected", func(t *testing.T) {
		for _, pressure := range []float32{-0.01, 1.01, float32NaN()} {
			if _, err := EncodeInjectTouch(TouchActionDown, 1, Position{}, pressure, 0, 0); err == nil {
				t.Fatalf("pressure %v: expected error", pressure)
			}
		}
	})

	t.Run("UP with nonzero pressure rejected", func(t *testing.T) {
		if _, err := EncodeInjectTouch(TouchActionUp, 1, Position{}, 0.5, 0, 0); err == nil {
			t.Fatal("expected error for UP with pressure 0.5")
		}
	})
}

func float32NaN() float32 {
	var zero float32
	return zero / zero
}

func TestEncodeInjectScrollGolden(t *testing.T) {
	t.Run("client serialize golden", func(t *testing.T) {
		// app/tests/test_control_msg_serialize.c:116-149.
		got, err := EncodeInjectScroll(
			Position{X: 260, Y: 1026, ScreenWidth: 1080, ScreenHeight: 1920},
			16, -16, 1)
		if err != nil {
			t.Fatalf("EncodeInjectScroll: %v", err)
		}
		assertHex(t, got, "030000010400000402043807807fff800000000001")
		if len(got) != 21 {
			t.Fatalf("length = %d, want 21", len(got))
		}
	})
	t.Run("fractions and negative scroll", func(t *testing.T) {
		got, err := EncodeInjectScroll(
			Position{X: 10, Y: 20, ScreenWidth: 1080, ScreenHeight: 2400},
			0.5, -4, 0)
		if err != nil {
			t.Fatalf("EncodeInjectScroll: %v", err)
		}
		// hScroll 0.5/16*2^15 = 1024 (0x0400); vScroll -4/16*2^15 = -8192 (0xe000).
		assertHex(t, got, "030000000a00000014043809600400e00000000000")
	})
	t.Run("out of range clamped like CLAMP", func(t *testing.T) {
		got, err := EncodeInjectScroll(
			Position{X: 260, Y: 1026, ScreenWidth: 1080, ScreenHeight: 1920},
			100, -100, 0)
		if err != nil {
			t.Fatalf("EncodeInjectScroll: %v", err)
		}
		assertHex(t, got, "030000010400000402043807807fff800000000000")
	})
	t.Run("NaN rejected", func(t *testing.T) {
		if _, err := EncodeInjectScroll(Position{}, float32NaN(), 0, 0); err == nil {
			t.Fatal("expected error for NaN hScroll")
		}
		if _, err := EncodeInjectScroll(Position{}, 0, float32NaN(), 0); err == nil {
			t.Fatal("expected error for NaN vScroll")
		}
	})
}

func TestEncodeSimpleControlMessagesGolden(t *testing.T) {
	cases := []struct {
		name string
		got  []byte
		hex  string
	}{
		{"back down", EncodeBackOrScreenOn(KeyActionDown), "0400"},
		{"back up", EncodeBackOrScreenOn(KeyActionUp), "0401"},
		{"expand notification panel", EncodeExpandNotificationPanel(), "05"},
		{"expand settings panel", EncodeExpandSettingsPanel(), "06"},
		{"collapse panels", EncodeCollapsePanels(), "07"},
		{"get clipboard none", EncodeGetClipboard(CopyKeyNone), "0800"},
		{"get clipboard copy", EncodeGetClipboard(CopyKeyCopy), "0801"},
		{"get clipboard cut", EncodeGetClipboard(CopyKeyCut), "0802"},
		{"display power on", EncodeSetDisplayPower(true), "0a01"},
		{"display power off", EncodeSetDisplayPower(false), "0a00"},
		{"rotate device", EncodeRotateDevice(), "0b"},
		{"reset video", EncodeResetVideo(), "11"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertHex(t, tc.got, tc.hex)
		})
	}
}

func TestEncodeSetClipboardGolden(t *testing.T) {
	t.Run("client serialize golden", func(t *testing.T) {
		// app/tests/test_control_msg_serialize.c:234-256.
		got, err := EncodeSetClipboard(0x0102030405060708, true, "hello, world!")
		if err != nil {
			t.Fatalf("EncodeSetClipboard: %v", err)
		}
		assertHex(t, got, "090102030405060708010000000d68656c6c6f2c20776f726c6421")
		if len(got) != 27 {
			t.Fatalf("length = %d, want 27", len(got))
		}
	})
	t.Run("no paste with UTF-8 text", func(t *testing.T) {
		got, err := EncodeSetClipboard(0x1122334455667788, false, "aé")
		if err != nil {
			t.Fatalf("EncodeSetClipboard: %v", err)
		}
		assertHex(t, got, "091122334455667788000000000361c3a9")
	})
	t.Run("empty text", func(t *testing.T) {
		got, err := EncodeSetClipboard(1, false, "")
		if err != nil {
			t.Fatalf("EncodeSetClipboard: %v", err)
		}
		assertHex(t, got, "0900000000000000010000000000")
	})
	t.Run("max text length", func(t *testing.T) {
		got, err := EncodeSetClipboard(1, true, strings.Repeat("a", ClipboardTextMaxLength))
		if err != nil {
			t.Fatalf("EncodeSetClipboard: %v", err)
		}
		if len(got) != ControlMessageMaxSize {
			t.Fatalf("length = %d, want %d", len(got), ControlMessageMaxSize)
		}
		assertHex(t, got, "090000000000000001010003fff2"+strings.Repeat("61", ClipboardTextMaxLength))
	})
	t.Run("over max text length rejected", func(t *testing.T) {
		if _, err := EncodeSetClipboard(1, false, strings.Repeat("a", ClipboardTextMaxLength+1)); err == nil {
			t.Fatal("expected error for clipboard text over max")
		}
	})
}

func TestEncodeStartAppGolden(t *testing.T) {
	t.Run("firefox", func(t *testing.T) {
		// app/tests/test_control_msg_serialize.c:414-431.
		got, err := EncodeStartApp("firefox")
		if err != nil {
			t.Fatalf("EncodeStartApp: %v", err)
		}
		assertHex(t, got, "100766697265666f78")
		if len(got) != 9 {
			t.Fatalf("length = %d, want 9", len(got))
		}
	})
	t.Run("empty", func(t *testing.T) {
		got, err := EncodeStartApp("")
		if err != nil {
			t.Fatalf("EncodeStartApp: %v", err)
		}
		assertHex(t, got, "1000")
	})
	t.Run("UTF-8 name", func(t *testing.T) {
		got, err := EncodeStartApp("app-é")
		if err != nil {
			t.Fatalf("EncodeStartApp: %v", err)
		}
		assertHex(t, got, "10066170702dc3a9")
	})
	t.Run("max 255 bytes", func(t *testing.T) {
		got, err := EncodeStartApp(strings.Repeat("a", StartAppNameMaxLength))
		if err != nil {
			t.Fatalf("EncodeStartApp: %v", err)
		}
		assertHex(t, got, "10ff"+strings.Repeat("61", 255))
		if len(got) != 257 {
			t.Fatalf("length = %d, want 257", len(got))
		}
	})
	t.Run("over 255 bytes rejected", func(t *testing.T) {
		if _, err := EncodeStartApp(strings.Repeat("a", 256)); err == nil {
			t.Fatal("expected error for app name over 255 bytes")
		}
	})
}

func TestReadDeviceMessageGolden(t *testing.T) {
	t.Run("clipboard", func(t *testing.T) {
		// app/tests/test_device_msg_deserialize.c:10-26.
		msg, err := ReadDeviceMessage(bytes.NewReader(decodeHex(t, "0000000003414243")))
		if err != nil {
			t.Fatalf("ReadDeviceMessage: %v", err)
		}
		if msg.Type != DeviceMessageClipboard || msg.Text != "ABC" {
			t.Fatalf("message = %+v, want clipboard ABC", msg)
		}
	})
	t.Run("clipboard UTF-8", func(t *testing.T) {
		// DeviceMessageWriterTest.java:13-33 ("aéûoç").
		msg, err := ReadDeviceMessage(bytes.NewReader(decodeHex(t, "000000000861c3a9c3bb6fc3a7")))
		if err != nil {
			t.Fatalf("ReadDeviceMessage: %v", err)
		}
		if msg.Type != DeviceMessageClipboard || msg.Text != "aéûoç" {
			t.Fatalf("message = %+v, want clipboard aéûoç", msg)
		}
	})
	t.Run("clipboard empty", func(t *testing.T) {
		msg, err := ReadDeviceMessage(bytes.NewReader(decodeHex(t, "0000000000")))
		if err != nil {
			t.Fatalf("ReadDeviceMessage: %v", err)
		}
		if msg.Type != DeviceMessageClipboard || msg.Text != "" {
			t.Fatalf("message = %+v, want empty clipboard", msg)
		}
	})
	t.Run("clipboard max length", func(t *testing.T) {
		raw := decodeHex(t, "000003fffb"+strings.Repeat("61", DeviceMessageTextMaxLength))
		msg, err := ReadDeviceMessage(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("ReadDeviceMessage: %v", err)
		}
		if msg.Type != DeviceMessageClipboard || len(msg.Text) != DeviceMessageTextMaxLength {
			t.Fatalf("message type=%d len=%d, want clipboard len %d", msg.Type, len(msg.Text), DeviceMessageTextMaxLength)
		}
	})
	t.Run("ack clipboard", func(t *testing.T) {
		// app/tests/test_device_msg_deserialize.c:50-62.
		msg, err := ReadDeviceMessage(bytes.NewReader(decodeHex(t, "010102030405060708")))
		if err != nil {
			t.Fatalf("ReadDeviceMessage: %v", err)
		}
		if msg.Type != DeviceMessageAckClipboard || msg.Sequence != 0x0102030405060708 {
			t.Fatalf("message = %+v, want ack 0x0102030405060708", msg)
		}
	})
	t.Run("uhid output", func(t *testing.T) {
		// app/tests/test_device_msg_deserialize.c:64-84.
		msg, err := ReadDeviceMessage(bytes.NewReader(decodeHex(t, "02002a00050102030405")))
		if err != nil {
			t.Fatalf("ReadDeviceMessage: %v", err)
		}
		if msg.Type != DeviceMessageUhidOutput || msg.ID != 42 || !bytes.Equal(msg.Data, []byte{1, 2, 3, 4, 5}) {
			t.Fatalf("message = %+v, want uhid id 42 data 0102030405", msg)
		}
	})
	t.Run("uhid output empty data", func(t *testing.T) {
		msg, err := ReadDeviceMessage(bytes.NewReader(decodeHex(t, "02002a0000")))
		if err != nil {
			t.Fatalf("ReadDeviceMessage: %v", err)
		}
		if msg.Type != DeviceMessageUhidOutput || msg.ID != 42 || len(msg.Data) != 0 {
			t.Fatalf("message = %+v, want uhid id 42 empty data", msg)
		}
	})
}

func TestReadDeviceMessageSequence(t *testing.T) {
	stream := "0000000003616263" + "010a0b0c0d0e0f1011"
	r := bytes.NewReader(decodeHex(t, stream))

	first, err := ReadDeviceMessage(r)
	if err != nil {
		t.Fatalf("ReadDeviceMessage #1: %v", err)
	}
	if first.Type != DeviceMessageClipboard || first.Text != "abc" {
		t.Fatalf("message #1 = %+v, want clipboard abc", first)
	}
	second, err := ReadDeviceMessage(r)
	if err != nil {
		t.Fatalf("ReadDeviceMessage #2: %v", err)
	}
	if second.Type != DeviceMessageAckClipboard || second.Sequence != 0x0a0b0c0d0e0f1011 {
		t.Fatalf("message #2 = %+v, want ack 0x0a0b0c0d0e0f1011", second)
	}
	if _, err := ReadDeviceMessage(r); !errors.Is(err, io.EOF) {
		t.Fatalf("ReadDeviceMessage at EOF: err = %v, want io.EOF", err)
	}
}

func TestReadDeviceMessageRejectsInvalid(t *testing.T) {
	cases := []struct {
		name string
		hex  string
	}{
		{"truncated clipboard length", "00000000"},
		{"truncated clipboard text", "00000000036142"},
		{"clipboard over max length", "000003fffc"},
		{"truncated ack", "0101020304050607"},
		{"truncated uhid header", "02002a00"},
		{"truncated uhid data", "02002a00050102"},
		{"unknown type 3", "03"},
		{"unknown type 255", "ff"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ReadDeviceMessage(bytes.NewReader(decodeHex(t, tc.hex))); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}
