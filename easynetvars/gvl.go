package easynetvars

import (
	"encoding/xml"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

type gvlDocument struct {
	XMLName        xml.Name       `xml:"GVL"`
	Declarations   gvlCData       `xml:"Declarations"`
	NetvarSettings netvarSettings `xml:"NetvarSettings"`
}

type gvlCData struct {
	Text string `xml:",cdata"`
}

type netvarSettings struct {
	Protocol             string `xml:"Protocol,attr"`
	ListIdentifier       uint16 `xml:"ListIdentifier"`
	Pack                 string `xml:"Pack"`
	Checksum             string `xml:"Checksum"`
	Acknowledge          string `xml:"Acknowledge"`
	CyclicTransmission   string `xml:"CyclicTransmission"`
	TransmissionOnChange string `xml:"TransmissionOnChange"`
	TransmissionOnEvent  string `xml:"TransmissionOnEvent"`
	Interval             string `xml:"Interval"`
	MinGap               string `xml:"MinGap"`
}

// GVLOptions permette di personalizzare i parametri di rete nel file .gvl esportato.
// I campi lasciati a zero assumono i valori predefiniti del protocollo (UDP, Pack=TRUE, T#50ms, T#20ms).
type GVLOptions struct {
	CobID    uint16
	Interval string // Default: "T#50ms"
	MinGap   string // Default: "T#20ms"
}

// GVLSpec rappresenta lo schema estratto da un file .gvl di CODESYS.
type GVLSpec struct {
	CobID     uint16
	Interval  string
	MinGap    string
	Pack      bool
	Checksum  bool
	Variables []VarDef
}

var (
	// Cattura "nomeVar : TIPO;" o "nomeVar : STRING(N);" ignorando eventuali valori iniziali ":= ..."
	varDeclRegex   = regexp.MustCompile(`(?i)^\s*([a-zA-Z_][a-zA-Z0-9_]*)\s*:\s*([a-zA-Z0-9_]+)(?:\s*\(\s*(\d+)\s*\))?\s*(?::=.*)?;`)
	blockCommentRe = regexp.MustCompile(`(?s)\(\*.*?\*\)`)
	pragmaRe       = regexp.MustCompile(`(?s)\{.*?\}`)
)

// MarshalGVL genera il contenuto XML di una Network Variable List importabile in CODESYS.
func MarshalGVL(defs []VarDef, opts GVLOptions) ([]byte, error) {
	if len(defs) == 0 {
		return nil, ErrEmptyVarList
	}
	if opts.CobID == 0 {
		opts.CobID = 1
	}
	if opts.Interval == "" {
		opts.Interval = "T#50ms"
	}
	if opts.MinGap == "" {
		opts.MinGap = "T#20ms"
	}

	var decl strings.Builder
	decl.WriteString("VAR_GLOBAL\n")
	for i, v := range defs {
		name := strings.TrimSpace(v.Name)
		if name == "" {
			name = fmt.Sprintf("variable%d", i)
		}

		var typeDecl string
		switch v.Type {
		case TypeBool, TypeByte, TypeWord, TypeDWord,
			TypeSInt, TypeUSInt, TypeInt, TypeUInt,
			TypeDInt, TypeUDInt, TypeReal, TypeLReal:
			typeDecl = v.Type.String()
		case TypeString:
			length := v.StringLen
			if length <= 0 {
				length = DefaultStringLength
			}
			typeDecl = fmt.Sprintf("STRING(%d)", length)
		default:
			return nil, fmt.Errorf("var %d (%s): unsupported data type %d", i, name, v.Type)
		}

		fmt.Fprintf(&decl, "\t%s: %s;\n", name, typeDecl)
	}
	decl.WriteString("END_VAR")

	doc := gvlDocument{
		Declarations: gvlCData{Text: decl.String()},
		NetvarSettings: netvarSettings{
			Protocol:             "UDP",
			ListIdentifier:       opts.CobID,
			Pack:                 "TRUE",
			Checksum:             "FALSE",
			Acknowledge:          "FALSE",
			CyclicTransmission:   "TRUE",
			TransmissionOnChange: "FALSE",
			TransmissionOnEvent:  "FALSE",
			Interval:             opts.Interval,
			MinGap:               opts.MinGap,
		},
	}

	out, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal GVL XML: %w", err)
	}

	return append([]byte(xml.Header), append(out, '\n')...), nil
}

// WriteGVLFile serializza e salva il file .gvl su disco.
func WriteGVLFile(filename string, defs []VarDef, opts GVLOptions) error {
	data, err := MarshalGVL(defs, opts)
	if err != nil {
		return err
	}
	return os.WriteFile(filename, data, 0o644)
}

// ParseGVL decodifica un file XML .gvl esportato da CODESYS e restituisce CobID, impostazioni e lista variabili.
func ParseGVL(xmlData []byte) (GVLSpec, error) {
	var doc gvlDocument
	if err := xml.Unmarshal(xmlData, &doc); err != nil {
		return GVLSpec{}, fmt.Errorf("unmarshal GVL XML: %w", err)
	}

	vars, err := parseDeclarations(doc.Declarations.Text)
	if err != nil {
		return GVLSpec{}, err
	}
	if len(vars) == 0 {
		return GVLSpec{}, ErrEmptyVarList
	}

	cobID := doc.NetvarSettings.ListIdentifier
	if cobID == 0 {
		cobID = 1
	}

	return GVLSpec{
		CobID:     cobID,
		Interval:  strings.TrimSpace(doc.NetvarSettings.Interval),
		MinGap:    strings.TrimSpace(doc.NetvarSettings.MinGap),
		Pack:      strings.EqualFold(strings.TrimSpace(doc.NetvarSettings.Pack), "TRUE"),
		Checksum:  strings.EqualFold(strings.TrimSpace(doc.NetvarSettings.Checksum), "TRUE"),
		Variables: vars,
	}, nil
}

// ReadGVLFile legge un file .gvl da disco e lo parsa in GVLSpec.
func ReadGVLFile(filename string) (GVLSpec, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return GVLSpec{}, err
	}
	return ParseGVL(data)
}

func parseDeclarations(decl string) ([]VarDef, error) {
	// Rimuove commenti a blocco (* ... *) e pragma {attribute '...'}
	cleaned := blockCommentRe.ReplaceAllString(decl, "")
	cleaned = pragmaRe.ReplaceAllString(cleaned, "")

	var defs []VarDef
	inVarBlock := false

	for lineNum, rawLine := range strings.Split(cleaned, "\n") {
		// Rimuove commenti inline //
		if idx := strings.Index(rawLine, "//"); idx >= 0 {
			rawLine = rawLine[:idx]
		}
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}

		upper := strings.ToUpper(line)
		if strings.HasPrefix(upper, "VAR_GLOBAL") {
			inVarBlock = true
			continue
		}
		if upper == "END_VAR" {
			inVarBlock = false
			continue
		}
		if !inVarBlock {
			continue
		}

		matches := varDeclRegex.FindStringSubmatch(line)
		if matches == nil {
			return nil, fmt.Errorf("line %d: cannot parse declaration %q", lineNum+1, line)
		}

		name := matches[1]
		typeName := strings.ToUpper(matches[2])
		lenParam := matches[3]

		dt, err := parseIECDataType(typeName)
		if err != nil {
			return nil, fmt.Errorf("line %d (%s): %w", lineNum+1, name, err)
		}

		var strLen int
		if dt == TypeString {
			if lenParam != "" {
				strLen, err = strconv.Atoi(lenParam)
				if err != nil || strLen <= 0 {
					return nil, fmt.Errorf("line %d (%s): invalid STRING length %q", lineNum+1, name, lenParam)
				}
			} else {
				strLen = DefaultStringLength
			}
		}

		defs = append(defs, VarDef{
			Name:      name,
			Type:      dt,
			StringLen: strLen,
		})
	}

	return defs, nil
}

func parseIECDataType(typeName string) (DataType, error) {
	switch typeName {
	case "BOOL":
		return TypeBool, nil
	case "BYTE":
		return TypeByte, nil
	case "WORD":
		return TypeWord, nil
	case "DWORD":
		return TypeDWord, nil
	case "SINT":
		return TypeSInt, nil
	case "USINT":
		return TypeUSInt, nil
	case "INT":
		return TypeInt, nil
	case "UINT":
		return TypeUInt, nil
	case "DINT":
		return TypeDInt, nil
	case "UDINT":
		return TypeUDInt, nil
	case "REAL":
		return TypeReal, nil
	case "LREAL":
		return TypeLReal, nil
	case "STRING":
		return TypeString, nil
	default:
		return 0, fmt.Errorf("unsupported IEC type %q", typeName)
	}
}
