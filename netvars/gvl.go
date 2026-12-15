package netvars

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
	Protocol             string           `xml:"Protocol,attr"`
	ListIdentifier       uint16           `xml:"ListIdentifier"`
	Pack                 string           `xml:"Pack"`
	Checksum             string           `xml:"Checksum"`
	Acknowledge          string           `xml:"Acknowledge"`
	CyclicTransmission   string           `xml:"CyclicTransmission"`
	TransmissionOnChange string           `xml:"TransmissionOnChange"`
	TransmissionOnEvent  string           `xml:"TransmissionOnEvent"`
	Interval             string           `xml:"Interval"`
	MinGap               string           `xml:"MinGap"`
	ProtocolSettings     protocolSettings `xml:"ProtocolSettings"`
}

type protocolSettings struct {
	Settings []protocolSetting `xml:"ProtocolSetting"`
}

type protocolSetting struct {
	Name  string `xml:"Name,attr"`
	Value string `xml:"Value,attr"`
}

// GVLOptions customizes the network settings written to a .gvl file.
// Zero values use the protocol defaults (UDP, Pack=TRUE, T#50ms, T#20ms).
type GVLOptions struct {
	CobID    uint16
	Port     int
	Interval string // Default: "T#50ms"
	MinGap   string // Default: "T#20ms"
}

// GVLSpec represents the schema extracted from a CODESYS .gvl file.
type GVLSpec struct {
	CobID     uint16
	Port      int
	Interval  string
	MinGap    string
	Pack      bool
	Checksum  bool
	Variables []CodesysVar
}

var (
	// Match "varName : TYPE;" or "varName : STRING(N);" and ignore optional ":= ..." initializers.
	varDeclRegex   = regexp.MustCompile(`(?i)^\s*([a-zA-Z_][a-zA-Z0-9_]*)\s*:\s*([a-zA-Z0-9_]+)(?:\s*\(\s*(\d+)\s*\))?\s*(?::=.*)?;`)
	blockCommentRe = regexp.MustCompile(`(?s)\(\*.*?\*\)`)
	pragmaRe       = regexp.MustCompile(`(?s)\{.*?\}`)
)

// MarshalGVL generates XML for a CODESYS-importable Network Variable List.
func MarshalGVL(defs []CodesysVar, opts GVLOptions) ([]byte, error) {
	if len(defs) == 0 {
		return nil, ErrEmptyVarList
	}
	if opts.CobID == 0 {
		opts.CobID = 1
	}
	if opts.Port == 0 {
		opts.Port = DefaultPort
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
			ProtocolSettings: protocolSettings{Settings: []protocolSetting{
				{Name: "Broadcast Adr.", Value: "255.255.255.255"},
				{Name: "Port", Value: strconv.Itoa(opts.Port)},
			}},
		},
	}

	out, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal GVL XML: %w", err)
	}

	return append([]byte(xml.Header), append(out, '\n')...), nil
}

// WriteGVLFile serializes and saves a .gvl file to disk.
func WriteGVLFile(filename string, defs []CodesysVar, opts GVLOptions) error {
	data, err := MarshalGVL(defs, opts)
	if err != nil {
		return err
	}
	return os.WriteFile(filename, data, 0o644)
}

// ParseGVL decodes CODESYS .gvl XML and returns CobID, settings, and variables.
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

	port := DefaultPort
	for _, setting := range doc.NetvarSettings.ProtocolSettings.Settings {
		if setting.Name == "Port" {
			parsedPort, err := strconv.Atoi(strings.TrimSpace(setting.Value))
			if err == nil && parsedPort > 0 {
				port = parsedPort
			}
		}
	}

	return GVLSpec{
		CobID:     cobID,
		Port:      port,
		Interval:  strings.TrimSpace(doc.NetvarSettings.Interval),
		MinGap:    strings.TrimSpace(doc.NetvarSettings.MinGap),
		Pack:      strings.EqualFold(strings.TrimSpace(doc.NetvarSettings.Pack), "TRUE"),
		Checksum:  strings.EqualFold(strings.TrimSpace(doc.NetvarSettings.Checksum), "TRUE"),
		Variables: vars,
	}, nil
}

// ReadGVLFile reads a .gvl file from disk and parses it into GVLSpec.
func ReadGVLFile(filename string) (GVLSpec, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return GVLSpec{}, err
	}
	return ParseGVL(data)
}

func parseDeclarations(decl string) ([]CodesysVar, error) {
	// Remove block comments (* ... *) and pragmas {attribute '...'}.
	cleaned := blockCommentRe.ReplaceAllString(decl, "")
	cleaned = pragmaRe.ReplaceAllString(cleaned, "")

	var defs []CodesysVar
	inVarBlock := false

	for lineNum, rawLine := range strings.Split(cleaned, "\n") {
		// Remove inline comments.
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

		defs = append(defs, CodesysVar{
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
