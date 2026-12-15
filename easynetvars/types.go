package easynetvars

import "fmt"

// DataType rappresenta i tipi IEC 61131-3 supportati dal protocollo CODESYS NVL.
type DataType uint8

const (
	TypeBool   DataType = iota + 1 // BOOL (1 byte)
	TypeByte                       // BYTE (1 byte)
	TypeWord                       // WORD (2 byte)
	TypeDWord                      // DWORD (4 byte)
	TypeSInt                       // SINT (1 byte, int8)
	TypeUSInt                      // USINT (1 byte, uint8)
	TypeInt                        // INT (2 byte, int16)
	TypeUInt                       // UINT (2 byte, uint16)
	TypeDInt                       // DINT (4 byte, int32)
	TypeUDInt                      // UDINT (4 byte, uint32)
	TypeReal                       // REAL (4 byte, float32)
	TypeLReal                      // LREAL (8 byte, float64)
	TypeString                     // STRING(N) (N + 1 byte con terminatore null)
)

const DefaultStringLength = 80

// WireSize restituisce la dimensione in byte occupata dal tipo nel payload UDP.
func (dt DataType) WireSize(stringLen int) (int, error) {
	switch dt {
	case TypeBool, TypeByte, TypeSInt, TypeUSInt:
		return 1, nil
	case TypeWord, TypeInt, TypeUInt:
		return 2, nil
	case TypeDWord, TypeDInt, TypeUDInt, TypeReal:
		return 4, nil
	case TypeLReal:
		return 8, nil
	case TypeString:
		if stringLen <= 0 {
			stringLen = DefaultStringLength
		}
		return stringLen + 1, nil
	default:
		return 0, fmt.Errorf("unsupported data type: %d", dt)
	}
}

// String restituisce il nome IEC 61131-3 del tipo (utile per debug ed export GVL).
func (dt DataType) String() string {
	switch dt {
	case TypeBool:
		return "BOOL"
	case TypeByte:
		return "BYTE"
	case TypeWord:
		return "WORD"
	case TypeDWord:
		return "DWORD"
	case TypeSInt:
		return "SINT"
	case TypeUSInt:
		return "USINT"
	case TypeInt:
		return "INT"
	case TypeUInt:
		return "UINT"
	case TypeDInt:
		return "DINT"
	case TypeUDInt:
		return "UDINT"
	case TypeReal:
		return "REAL"
	case TypeLReal:
		return "LREAL"
	case TypeString:
		return "STRING"
	default:
		return fmt.Sprintf("UNKNOWN(%d)", dt)
	}
}

// VarDef descrive una singola variabile all'interno di una Network Variable List (NVL).
type VarDef struct {
	Name      string
	Type      DataType
	StringLen int // Usato solo se Type == TypeString; 0 implica DefaultStringLength (80)
}

// Size restituisce i byte occupati dalla variabile nel datagramma.
func (v VarDef) Size() (int, error) {
	return v.Type.WireSize(v.StringLen)
}
