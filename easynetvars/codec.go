package easynetvars

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

var (
	ErrValueCountMismatch = errors.New("number of values does not match variable definitions")
	ErrPayloadTruncated   = errors.New("payload shorter than expected for variable definitions")
	ErrTypeMismatch       = errors.New("value type does not match variable definition")
)

// MarshalPayload serializza una fetta di valori secondo le relative VarDef in un buffer Little Endian.
// Se expectedSize > 0 (es. da ChunkPlan.ByteSize), prealloca il buffer esatto senza riallocazioni.
func MarshalPayload(defs []VarDef, values []any, expectedSize int) ([]byte, error) {
	if len(defs) != len(values) {
		return nil, fmt.Errorf("%w: defs=%d, values=%d", ErrValueCountMismatch, len(defs), len(values))
	}

	if expectedSize <= 0 {
		for i, d := range defs {
			sz, err := d.Size()
			if err != nil {
				return nil, fmt.Errorf("var %d (%s): %w", i, d.Name, err)
			}
			expectedSize += sz
		}
	}

	buf := make([]byte, expectedSize)
	offset := 0

	for i, def := range defs {
		val := values[i]
		switch def.Type {
		case TypeBool:
			v, ok := val.(bool)
			if !ok {
				return nil, fmt.Errorf("var %d (%s): expected bool, got %T: %w", i, def.Name, val, ErrTypeMismatch)
			}
			if v {
				buf[offset] = 1
			}
			offset++

		case TypeByte, TypeUSInt:
			v, ok := val.(uint8)
			if !ok {
				return nil, fmt.Errorf("var %d (%s): expected uint8, got %T: %w", i, def.Name, val, ErrTypeMismatch)
			}
			buf[offset] = v
			offset++

		case TypeSInt:
			v, ok := val.(int8)
			if !ok {
				return nil, fmt.Errorf("var %d (%s): expected int8, got %T: %w", i, def.Name, val, ErrTypeMismatch)
			}
			buf[offset] = byte(v)
			offset++

		case TypeWord, TypeUInt:
			v, ok := val.(uint16)
			if !ok {
				return nil, fmt.Errorf("var %d (%s): expected uint16, got %T: %w", i, def.Name, val, ErrTypeMismatch)
			}
			binary.LittleEndian.PutUint16(buf[offset:offset+2], v)
			offset += 2

		case TypeInt:
			v, ok := val.(int16)
			if !ok {
				return nil, fmt.Errorf("var %d (%s): expected int16, got %T: %w", i, def.Name, val, ErrTypeMismatch)
			}
			binary.LittleEndian.PutUint16(buf[offset:offset+2], uint16(v))
			offset += 2

		case TypeDWord, TypeUDInt:
			v, ok := val.(uint32)
			if !ok {
				return nil, fmt.Errorf("var %d (%s): expected uint32, got %T: %w", i, def.Name, val, ErrTypeMismatch)
			}
			binary.LittleEndian.PutUint32(buf[offset:offset+4], v)
			offset += 4

		case TypeDInt:
			v, ok := val.(int32)
			if !ok {
				return nil, fmt.Errorf("var %d (%s): expected int32, got %T: %w", i, def.Name, val, ErrTypeMismatch)
			}
			binary.LittleEndian.PutUint32(buf[offset:offset+4], uint32(v))
			offset += 4

		case TypeReal:
			v, ok := val.(float32)
			if !ok {
				return nil, fmt.Errorf("var %d (%s): expected float32, got %T: %w", i, def.Name, val, ErrTypeMismatch)
			}
			binary.LittleEndian.PutUint32(buf[offset:offset+4], math.Float32bits(v))
			offset += 4

		case TypeLReal:
			v, ok := val.(float64)
			if !ok {
				return nil, fmt.Errorf("var %d (%s): expected float64, got %T: %w", i, def.Name, val, ErrTypeMismatch)
			}
			binary.LittleEndian.PutUint64(buf[offset:offset+8], math.Float64bits(v))
			offset += 8

		case TypeString:
			v, ok := val.(string)
			if !ok {
				return nil, fmt.Errorf("var %d (%s): expected string, got %T: %w", i, def.Name, val, ErrTypeMismatch)
			}
			maxLen := def.StringLen
			if maxLen <= 0 {
				maxLen = DefaultStringLength
			}
			wireLen := maxLen + 1
			// Tronca se la stringa eccede FieldLength, lasciando sempre il terminatore nullo finale
			raw := []byte(v)
			if len(raw) > maxLen {
				raw = raw[:maxLen]
			}
			copy(buf[offset:offset+wireLen], raw)
			// Il resto del blocco (incluso buf[offset+len(raw)]) è già 0x00 per make([]byte)
			offset += wireLen

		default:
			return nil, fmt.Errorf("var %d (%s): unsupported type %d", i, def.Name, def.Type)
		}
	}

	return buf, nil
}

// UnmarshalPayload decodifica i byte di un singolo datagramma nei valori tipizzati corrispondenti a defs.
func UnmarshalPayload(defs []VarDef, data []byte) ([]any, error) {
	values := make([]any, 0, len(defs))
	offset := 0

	for i, def := range defs {
		size, err := def.Size()
		if err != nil {
			return nil, fmt.Errorf("var %d (%s): %w", i, def.Name, err)
		}
		if offset+size > len(data) {
			return nil, fmt.Errorf("var %d (%s): need %d bytes at offset %d, got %d: %w",
				i, def.Name, size, offset, len(data), ErrPayloadTruncated)
		}

		switch def.Type {
		case TypeBool:
			values = append(values, data[offset] != 0)
		case TypeByte, TypeUSInt:
			values = append(values, data[offset])
		case TypeSInt:
			values = append(values, int8(data[offset]))
		case TypeWord, TypeUInt:
			values = append(values, binary.LittleEndian.Uint16(data[offset:offset+2]))
		case TypeInt:
			values = append(values, int16(binary.LittleEndian.Uint16(data[offset:offset+2])))
		case TypeDWord, TypeUDInt:
			values = append(values, binary.LittleEndian.Uint32(data[offset:offset+4]))
		case TypeDInt:
			values = append(values, int32(binary.LittleEndian.Uint32(data[offset:offset+4])))
		case TypeReal:
			bits := binary.LittleEndian.Uint32(data[offset : offset+4])
			values = append(values, math.Float32frombits(bits))
		case TypeLReal:
			bits := binary.LittleEndian.Uint64(data[offset : offset+8])
			values = append(values, math.Float64frombits(bits))
		case TypeString:
			field := data[offset : offset+size]
			if nullIdx := bytes.IndexByte(field, 0x00); nullIdx >= 0 {
				field = field[:nullIdx]
			}
			values = append(values, string(field))
		}

		offset += size
	}

	return values, nil
}
