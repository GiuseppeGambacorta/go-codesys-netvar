package netvars

// Implementing MarshalBinary() ([]byte, error) also satisfies encoding.BinaryMarshaler.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

const (
	HeaderSize     = 20
	MaxPayloadSize = 256
)

// ProtocolIdentity is the "3S-0" wire signature in reverse order: {0x00, '-', 'S', '3'}.
var ProtocolIdentity = [4]byte{0x00, 0x2D, 0x53, 0x33}

var (
	ErrPacketTooShort  = errors.New("telegram shorter than 20-byte header")
	ErrInvalidIdentity = errors.New("invalid CODESYS protocol identity")
	ErrLengthMismatch  = errors.New("telegram declared length does not match packet size")
)

// Telegram represents one CODESYS NVL UDP datagram.
type Telegram struct {
	Identity [4]byte
	ID       uint32
	Index    uint16 // Network Variable List CobID
	SubIndex uint16 // Zero-based fragment index
	Items    uint16 // Number of variables in this packet
	Length   uint16 // Total length (HeaderSize + len(Data))
	Counter  uint16 // Cyclic packet counter
	Flags    uint8
	Checksum uint8
	Data     []byte
}

// NewTelegram creates a telegram with the standard CODESYS protocol identity.
func NewTelegram(cobID, subIndex, items, counter uint16, payload []byte) Telegram {
	return Telegram{
		Identity: ProtocolIdentity,
		ID:       0,
		Index:    cobID,
		SubIndex: subIndex,
		Items:    items,
		Length:   uint16(HeaderSize + len(payload)),
		Counter:  counter,
		Data:     payload,
	}
}

// MarshalBinary serializes the 20-byte Little Endian header and payload into bytes.
func (t Telegram) MarshalBinary() ([]byte, error) {
	totalLen := HeaderSize + len(t.Data)
	if totalLen > 0xFFFF {
		return nil, fmt.Errorf("telegram too large: %d bytes", totalLen)
	}

	buf := make([]byte, totalLen)
	copy(buf[0:4], t.Identity[:])
	binary.LittleEndian.PutUint32(buf[4:8], t.ID)
	binary.LittleEndian.PutUint16(buf[8:10], t.Index)
	binary.LittleEndian.PutUint16(buf[10:12], t.SubIndex)
	binary.LittleEndian.PutUint16(buf[12:14], t.Items)
	binary.LittleEndian.PutUint16(buf[14:16], uint16(totalLen))
	binary.LittleEndian.PutUint16(buf[16:18], t.Counter)
	buf[18] = t.Flags
	buf[19] = t.Checksum
	copy(buf[20:], t.Data)

	return buf, nil
}

// UnmarshalTelegram decodes and validates a raw UDP datagram.
func UnmarshalTelegram(raw []byte) (Telegram, error) {
	if len(raw) < HeaderSize {
		return Telegram{}, ErrPacketTooShort
	}

	var t Telegram
	copy(t.Identity[:], raw[0:4])
	if !bytes.Equal(t.Identity[:], ProtocolIdentity[:]) {
		return Telegram{}, fmt.Errorf("%w: got %v", ErrInvalidIdentity, t.Identity)
	}

	t.ID = binary.LittleEndian.Uint32(raw[4:8])
	t.Index = binary.LittleEndian.Uint16(raw[8:10])
	t.SubIndex = binary.LittleEndian.Uint16(raw[10:12])
	t.Items = binary.LittleEndian.Uint16(raw[12:14])
	t.Length = binary.LittleEndian.Uint16(raw[14:16])
	t.Counter = binary.LittleEndian.Uint16(raw[16:18])
	t.Flags = raw[18]
	t.Checksum = raw[19]

	if int(t.Length) != len(raw) {
		return Telegram{}, fmt.Errorf("%w: header=%d, actual=%d", ErrLengthMismatch, t.Length, len(raw))
	}

	// Defensively copy the payload to avoid aliasing the UDP receive buffer.
	t.Data = make([]byte, len(raw)-HeaderSize)
	copy(t.Data, raw[HeaderSize:])

	return t, nil
}
