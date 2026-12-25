package mobile

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

// Control message type ids (app/src/control_msg.h:29-53, server
// ControlMessage.java:10-32).
const (
	ControlTypeInjectKeycode            byte = 0  // ControlMessage.java:10, control_msg.h:30
	ControlTypeInjectText               byte = 1  // ControlMessage.java:11, control_msg.h:31
	ControlTypeInjectTouch              byte = 2  // ControlMessage.java:12, control_msg.h:32
	ControlTypeInjectScroll             byte = 3  // ControlMessage.java:13, control_msg.h:33
	ControlTypeBackOrScreenOn           byte = 4  // ControlMessage.java:14, control_msg.h:34
	ControlTypeExpandNotificationPanel  byte = 5  // ControlMessage.java:15, control_msg.h:35
	ControlTypeExpandSettingsPanel      byte = 6  // ControlMessage.java:16, control_msg.h:36
	ControlTypeCollapsePanels           byte = 7  // ControlMessage.java:17, control_msg.h:37
	ControlTypeGetClipboard             byte = 8  // ControlMessage.java:18, control_msg.h:38
	ControlTypeSetClipboard             byte = 9  // ControlMessage.java:19, control_msg.h:39
	ControlTypeSetDisplayPower          byte = 10 // ControlMessage.java:20, control_msg.h:40
	ControlTypeRotateDevice             byte = 11 // ControlMessage.java:21, control_msg.h:41
	ControlTypeUhidCreate               byte = 12 // ControlMessage.java:22, control_msg.h:42 (not encoded)
	ControlTypeUhidInput                byte = 13 // ControlMessage.java:23, control_msg.h:43 (not encoded)
	ControlTypeUhidDestroy              byte = 14 // ControlMessage.java:24, control_msg.h:44 (not encoded)
	ControlTypeOpenHardKeyboardSettings byte = 15 // ControlMessage.java:25, control_msg.h:45 (not encoded)
	ControlTypeStartApp                 byte = 16 // ControlMessage.java:26, control_msg.h:46
	ControlTypeResetVideo               byte = 17 // ControlMessage.java:27, control_msg.h:47
	ControlTypeCameraSetTorch           byte = 18 // ControlMessage.java:28, control_msg.h:48 (not encoded)
	ControlTypeCameraZoomIn             byte = 19 // ControlMessage.java:29, control_msg.h:49 (not encoded)
	ControlTypeCameraZoomOut            byte = 20 // ControlMessage.java:30, control_msg.h:50 (not encoded)
	ControlTypeResizeDisplay            byte = 21 // ControlMessage.java:31, control_msg.h:51 (not encoded)
	ControlTypeScanFile                 byte = 22 // ControlMessage.java:32, control_msg.h:52 (not encoded)
)

// Key event actions used by InjectKeycode and BackOrScreenOn
// (app/src/android/input.h:97,100).
const (
	KeyActionDown byte = 0
	KeyActionUp   byte = 1
)

// Touch actions sent by the client. Only DOWN/UP/MOVE are legal: when more
// than one pointer is active the server itself rewrites DOWN/UP into
// ACTION_POINTER_DOWN/UP | (pointerIndex << 8)
// (app/src/android/input.h:211,217,224; server Controller.java:544,554-559).
const (
	TouchActionDown byte = 0
	TouchActionUp   byte = 1
	TouchActionMove byte = 2
)

// Clipboard copy keys (app/src/control_msg.h:55-58, ControlMessage.java:36-38).
const (
	CopyKeyNone byte = 0
	CopyKeyCopy byte = 1
	CopyKeyCut  byte = 2
)

// Control-message limits (app/src/control_msg.h:15-19,
// server ControlMessageReader.java:14-17).
const (
	ControlMessageMaxSize  = 1 << 18 // SC_CONTROL_MSG_MAX_SIZE
	InjectTextMaxLength    = 300     // SC_CONTROL_MSG_INJECT_TEXT_MAX_LENGTH
	ClipboardTextMaxLength = ControlMessageMaxSize - 14
	StartAppNameMaxLength  = 255 // control_msg.c:182 (write_string_tiny max)
)

// Position is the scrcpy touch/scroll position block: x, y (i32 big-endian)
// followed by screen width and height (u16 big-endian)
// (app/src/control_msg.c:67-73).
type Position struct {
	X            int32
	Y            int32
	ScreenWidth  uint16
	ScreenHeight uint16
}

// EncodeInjectKeycode encodes an InjectKeycode message (14 bytes):
//
//	byte  0     type = 0
//	byte  1     action (u8)
//	bytes 2..5  keycode (i32 big-endian)
//	bytes 6..9  repeat (u32 big-endian)
//	bytes 10..13 metaState (i32 big-endian)
//
// Source: app/src/control_msg.c:107-112, server ControlMessageReader.java:72-77,
// test app/tests/test_control_msg_serialize.c:9-31.
func EncodeInjectKeycode(action byte, keycode int32, repeat uint32, metaState uint32) []byte {
	buf := make([]byte, 14)
	buf[0] = ControlTypeInjectKeycode
	buf[1] = action
	binary.BigEndian.PutUint32(buf[2:6], uint32(keycode))
	binary.BigEndian.PutUint32(buf[6:10], repeat)
	binary.BigEndian.PutUint32(buf[10:14], metaState)
	return buf
}

// EncodeInjectText encodes an InjectText message (1 + 4 + len bytes):
//
//	byte  0    type = 1
//	bytes 1..4 UTF-8 byte length (u32 big-endian)
//	bytes 5..  UTF-8 text
//
// Text longer than 300 bytes is rejected. The C client truncates on a UTF-8
// boundary instead (app/src/control_msg.c:76-92, app/src/util/str.c:178-191);
// the protocol limit is 300 bytes (app/src/control_msg.h:17,
// server ControlMessageReader.java:17).
func EncodeInjectText(text string) ([]byte, error) {
	if len(text) > InjectTextMaxLength {
		return nil, fmt.Errorf("mobile: inject text length %d exceeds max %d", len(text), InjectTextMaxLength)
	}
	buf := make([]byte, 5+len(text))
	buf[0] = ControlTypeInjectText
	binary.BigEndian.PutUint32(buf[1:5], uint32(len(text)))
	copy(buf[5:], text)
	return buf, nil
}

// EncodeInjectTouch encodes an InjectTouch message (32 bytes):
//
//	byte  0     type = 2
//	byte  1     action (u8: 0 DOWN, 1 UP, 2 MOVE)
//	bytes 2..9  pointerId (i64 big-endian)
//	bytes 10..13 x (i32)
//	bytes 14..17 y (i32)
//	bytes 18..19 screenWidth (u16)
//	bytes 20..21 screenHeight (u16)
//	bytes 22..23 pressure (u16 fixed point, 0xffff = 1.0)
//	bytes 24..27 actionButton (i32)
//	bytes 28..31 buttons (i32)
//
// pressure must be in [0,1] and is converted like sc_float_to_u16fp
// (app/src/util/binary.h:69-78); the server decodes it back with
// Binary.u16FixedPointToFloat (Binary.java:22-26). On UP pressure must be 0
// (server Controller.java:544 marks the pointer up; spike s3 UP frames carry 0).
// Sources: app/src/control_msg.c:118-127, ControlMessageReader.java:111-119,
// test_control_msg_serialize.c:77-114.
func EncodeInjectTouch(action byte, pointerID int64, pos Position, pressure float32, actionButton, buttons int32) ([]byte, error) {
	switch action {
	case TouchActionDown, TouchActionUp, TouchActionMove:
	default:
		return nil, fmt.Errorf("mobile: invalid touch action %d (want 0 DOWN, 1 UP or 2 MOVE)", action)
	}
	if math.IsNaN(float64(pressure)) || pressure < 0 || pressure > 1 {
		return nil, fmt.Errorf("mobile: pressure %v outside [0,1]", pressure)
	}
	if action == TouchActionUp && pressure != 0 {
		return nil, errors.New("mobile: pressure must be 0 on touch UP")
	}
	buf := make([]byte, 32)
	buf[0] = ControlTypeInjectTouch
	buf[1] = action
	binary.BigEndian.PutUint64(buf[2:10], uint64(pointerID))
	writePosition(buf[10:22], pos)
	fp := uint32(pressure * float32(1<<16))
	if fp > 0xffff {
		fp = 0xffff
	}
	binary.BigEndian.PutUint16(buf[22:24], uint16(fp))
	binary.BigEndian.PutUint32(buf[24:28], uint32(actionButton))
	binary.BigEndian.PutUint32(buf[28:32], uint32(buttons))
	return buf, nil
}

// EncodeInjectScroll encodes an InjectScroll message (21 bytes):
//
//	byte  0     type = 3
//	bytes 1..12 position (x i32, y i32, screenWidth u16, screenHeight u16)
//	bytes 13..14 hScroll (i16 fixed point, range [-16,16])
//	bytes 15..16 vScroll (i16 fixed point, range [-16,16])
//	bytes 17..20 buttons (i32)
//
// Like the C client, scroll values are normalized by /16, clamped to [-1,1]
// and converted with sc_float_to_i16fp (value * 2^15, +1 clamped to 0x7fff,
// -1 encoded as 0x8000) (app/src/control_msg.c:128-141,
// app/src/util/binary.h:83-93). The server decodes with
// i16FixedPointToFloat * 16 (ControlMessageReader.java:121-128, Binary.java:34-37).
func EncodeInjectScroll(pos Position, hScroll, vScroll float32, buttons int32) ([]byte, error) {
	if math.IsNaN(float64(hScroll)) || math.IsNaN(float64(vScroll)) {
		return nil, errors.New("mobile: scroll value is NaN")
	}
	buf := make([]byte, 21)
	buf[0] = ControlTypeInjectScroll
	writePosition(buf[1:13], pos)
	binary.BigEndian.PutUint16(buf[13:15], encodeScrollFP(hScroll))
	binary.BigEndian.PutUint16(buf[15:17], encodeScrollFP(vScroll))
	binary.BigEndian.PutUint32(buf[17:21], uint32(buttons))
	return buf, nil
}

func writePosition(dst []byte, pos Position) {
	binary.BigEndian.PutUint32(dst[0:4], uint32(pos.X))
	binary.BigEndian.PutUint32(dst[4:8], uint32(pos.Y))
	binary.BigEndian.PutUint16(dst[8:10], pos.ScreenWidth)
	binary.BigEndian.PutUint16(dst[10:12], pos.ScreenHeight)
}

// encodeScrollFP mirrors control_msg.c:132-137 plus sc_float_to_i16fp
// (app/src/util/binary.h:83-93).
func encodeScrollFP(v float32) uint16 {
	norm := v / 16
	if norm > 1 {
		norm = 1
	} else if norm < -1 {
		norm = -1
	}
	i := int32(norm * float32(1<<15))
	if i > 0x7fff {
		i = 0x7fff
	}
	return uint16(int16(i))
}

// EncodeBackOrScreenOn encodes a BackOrScreenOn message (2 bytes):
// type 4 followed by action (u8) (app/src/control_msg.c:142-144,
// ControlMessageReader.java:130-133, test_control_msg_serialize.c:151-168).
func EncodeBackOrScreenOn(action byte) []byte {
	return []byte{ControlTypeBackOrScreenOn, action}
}

// EncodeExpandNotificationPanel encodes the empty message with type 5
// (app/src/control_msg.c:197-206, ControlMessageReader.java:44-52).
func EncodeExpandNotificationPanel() []byte {
	return []byte{ControlTypeExpandNotificationPanel}
}

// EncodeExpandSettingsPanel encodes the empty message with type 6
// (app/src/control_msg.c:197-206, ControlMessageReader.java:44-52).
func EncodeExpandSettingsPanel() []byte {
	return []byte{ControlTypeExpandSettingsPanel}
}

// EncodeCollapsePanels encodes the empty message with type 7
// (app/src/control_msg.c:197-206, ControlMessageReader.java:44-52).
func EncodeCollapsePanels() []byte {
	return []byte{ControlTypeCollapsePanels}
}

// EncodeGetClipboard encodes a GetClipboard message (2 bytes): type 8 followed
// by copyKey (u8) (app/src/control_msg.c:145-147,
// ControlMessageReader.java:135-138, test_control_msg_serialize.c:215-232).
func EncodeGetClipboard(copyKey byte) []byte {
	return []byte{ControlTypeGetClipboard, copyKey}
}

// EncodeSetClipboard encodes a SetClipboard message (14 + len bytes):
//
//	byte  0     type = 9
//	bytes 1..8  sequence (i64 big-endian)
//	byte  9     paste (u8, 0 or 1)
//	bytes 10..13 UTF-8 byte length (u32 big-endian)
//	bytes 14..  UTF-8 text (max 262130 bytes, total max 262144)
//
// Text longer than ClipboardTextMaxLength is rejected. The C client truncates
// on a UTF-8 boundary instead (app/src/control_msg.c:148-153,
// app/src/util/str.c:178-191). Source: ControlMessageReader.java:140-145,
// test_control_msg_serialize.c:234-290.
func EncodeSetClipboard(sequence int64, paste bool, text string) ([]byte, error) {
	if len(text) > ClipboardTextMaxLength {
		return nil, fmt.Errorf("mobile: clipboard text length %d exceeds max %d", len(text), ClipboardTextMaxLength)
	}
	buf := make([]byte, 14+len(text))
	buf[0] = ControlTypeSetClipboard
	binary.BigEndian.PutUint64(buf[1:9], uint64(sequence))
	if paste {
		buf[9] = 1
	}
	binary.BigEndian.PutUint32(buf[10:14], uint32(len(text)))
	copy(buf[14:], text)
	return buf, nil
}

// EncodeSetDisplayPower encodes a SetDisplayPower message (2 bytes): type 10
// followed by on (u8, 0 or 1) (app/src/control_msg.c:154-156,
// ControlMessageReader.java:147-150, test_control_msg_serialize.c:292-309).
func EncodeSetDisplayPower(on bool) []byte {
	value := byte(0)
	if on {
		value = 1
	}
	return []byte{ControlTypeSetDisplayPower, value}
}

// EncodeRotateDevice encodes the empty message with type 11
// (app/src/control_msg.c:197-206, ControlMessageReader.java:44-52).
func EncodeRotateDevice() []byte {
	return []byte{ControlTypeRotateDevice}
}

// EncodeStartApp encodes a StartApp message: type 16, a 1-byte UTF-8 byte
// length, then the UTF-8 app name (max 255 bytes). The C client truncates with
// write_string_tiny(..., 255) (app/src/control_msg.c:96-101,181-184); names
// longer than 255 bytes are rejected. Source:
// ControlMessageReader.java:172-175, test_control_msg_serialize.c:414-431.
func EncodeStartApp(name string) ([]byte, error) {
	if len(name) > StartAppNameMaxLength {
		return nil, fmt.Errorf("mobile: app name length %d exceeds max %d", len(name), StartAppNameMaxLength)
	}
	buf := make([]byte, 2+len(name))
	buf[0] = ControlTypeStartApp
	buf[1] = byte(len(name))
	copy(buf[2:], name)
	return buf, nil
}

// EncodeResetVideo encodes the empty message with type 17
// (app/src/control_msg.c:197-206, ControlMessageReader.java:44-52,
// test_control_msg_serialize.c:434-446).
func EncodeResetVideo() []byte {
	return []byte{ControlTypeResetVideo}
}

// Device message type ids sent by the server on the control socket
// (server DeviceMessage.java:5-7, app/src/device_msg.h:15-17).
const (
	DeviceMessageClipboard    byte = 0 // DeviceMessage.java:5, device_msg.h:15
	DeviceMessageAckClipboard byte = 1 // DeviceMessage.java:6, device_msg.h:16
	DeviceMessageUhidOutput   byte = 2 // DeviceMessage.java:7, device_msg.h:17

	DeviceMessageMaxSize       = 1 << 18                  // DEVICE_MSG_MAX_SIZE (device_msg.h:10, DeviceMessageWriter.java:13)
	DeviceMessageTextMaxLength = DeviceMessageMaxSize - 5 // device_msg.h:12, DeviceMessageWriter.java:14
)

// DeviceMessage is a decoded message from the server on the control socket.
// Type selects which fields are set: Clipboard uses Text, AckClipboard uses
// Sequence, UhidOutput uses ID and Data.
type DeviceMessage struct {
	Type     byte
	Text     string
	Sequence uint64
	ID       uint16
	Data     []byte
}

// ReadDeviceMessage reads one device message from r:
//
//	Clipboard (type 0):    u32 length + UTF-8 text bytes
//	AckClipboard (type 1): u64 sequence
//	UhidOutput (type 2):   u16 id, u16 size, size data bytes
//
// Source: server DeviceMessageWriter.java:22-45, app/src/device_msg.c:10-78,
// tests app/tests/test_device_msg_deserialize.c and
// DeviceMessageWriterTest.java. Unknown types and a clipboard length above
// DeviceMessageTextMaxLength are rejected.
func ReadDeviceMessage(r io.Reader) (DeviceMessage, error) {
	var typeField [1]byte
	if _, err := io.ReadFull(r, typeField[:]); err != nil {
		return DeviceMessage{}, fmt.Errorf("mobile: read device message type: %w", err)
	}
	msg := DeviceMessage{Type: typeField[0]}
	switch msg.Type {
	case DeviceMessageClipboard:
		var lengthField [4]byte
		if _, err := io.ReadFull(r, lengthField[:]); err != nil {
			return DeviceMessage{}, fmt.Errorf("mobile: read clipboard length: %w", err)
		}
		length := binary.BigEndian.Uint32(lengthField[:])
		if length > DeviceMessageTextMaxLength {
			return DeviceMessage{}, fmt.Errorf("mobile: clipboard length %d exceeds max %d", length, DeviceMessageTextMaxLength)
		}
		text := make([]byte, length)
		if _, err := io.ReadFull(r, text); err != nil {
			return DeviceMessage{}, fmt.Errorf("mobile: read clipboard text (%d bytes): %w", length, err)
		}
		msg.Text = string(text)
	case DeviceMessageAckClipboard:
		var seqField [8]byte
		if _, err := io.ReadFull(r, seqField[:]); err != nil {
			return DeviceMessage{}, fmt.Errorf("mobile: read clipboard ack sequence: %w", err)
		}
		msg.Sequence = binary.BigEndian.Uint64(seqField[:])
	case DeviceMessageUhidOutput:
		var header [4]byte
		if _, err := io.ReadFull(r, header[:]); err != nil {
			return DeviceMessage{}, fmt.Errorf("mobile: read uhid output header: %w", err)
		}
		msg.ID = binary.BigEndian.Uint16(header[0:2])
		size := binary.BigEndian.Uint16(header[2:4])
		data := make([]byte, size)
		if _, err := io.ReadFull(r, data); err != nil {
			return DeviceMessage{}, fmt.Errorf("mobile: read uhid output data (%d bytes): %w", size, err)
		}
		msg.Data = data
	default:
		return DeviceMessage{}, fmt.Errorf("mobile: unknown device message type %d", msg.Type)
	}
	return msg, nil
}
