package main

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"codesys/netvars"
	httpSwagger "github.com/swaggo/http-swagger/v2"
)

type valueSender interface {
	SendValues([]any) error
}

type variableSchema struct {
	Name      string `json:"name"`
	Type      string `json:"type"`
	JSONType  string `json:"jsonType"`
	Required  bool   `json:"required"`
	Min       any    `json:"min,omitempty"`
	Max       any    `json:"max,omitempty"`
	MaxLength int    `json:"maxLengthBytes,omitempty"`
}

type gvlSchema struct {
	CobID     uint16           `json:"cobId"`
	Port      int              `json:"port"`
	Variables []variableSchema `json:"variables"`
}

type apiService struct {
	inputSchema  gvlSchema
	outputSchema gvlSchema
	sender       valueSender
	webRoot      fs.FS

	sendMu          sync.Mutex
	mu              sync.RWMutex
	inputValues     map[string]any
	inputUpdatedAt  time.Time
	hasInput        bool
	outputValues    map[string]any
	outputUpdatedAt time.Time
	hasOutput       bool
}

//go:embed web/*
var webFiles embed.FS

func newAPIService(inputSpec, outputSpec netvars.GVLSpec, sender valueSender) (*apiService, error) {
	inputSchema, err := makeSchema(inputSpec)
	if err != nil {
		return nil, fmt.Errorf("invalid input GVL schema: %w", err)
	}
	outputSchema, err := makeSchema(outputSpec)
	if err != nil {
		return nil, fmt.Errorf("invalid output GVL schema: %w", err)
	}
	if sender == nil {
		return nil, errors.New("input sender is required")
	}
	webRoot, err := fs.Sub(webFiles, "web")
	if err != nil {
		return nil, fmt.Errorf("open embedded web assets: %w", err)
	}

	return &apiService{
		inputSchema:  inputSchema,
		outputSchema: outputSchema,
		sender:       sender,
		webRoot:      webRoot,
	}, nil
}

func makeSchema(spec netvars.GVLSpec) (gvlSchema, error) {
	if _, err := netvars.PlanChunks(spec.Variables); err != nil {
		return gvlSchema{}, err
	}

	schema := gvlSchema{
		CobID:     spec.CobID,
		Port:      spec.Port,
		Variables: make([]variableSchema, 0, len(spec.Variables)),
	}
	seen := make(map[string]struct{}, len(spec.Variables))

	for _, variable := range spec.Variables {
		key := strings.ToLower(variable.Name)
		if _, exists := seen[key]; exists {
			return gvlSchema{}, fmt.Errorf("duplicate variable name %q", variable.Name)
		}
		seen[key] = struct{}{}

		field := variableSchema{
			Name:     variable.Name,
			Type:     variable.Type.String(),
			Required: true,
		}
		switch variable.Type {
		case netvars.TypeBool:
			field.JSONType = "boolean"
		case netvars.TypeByte, netvars.TypeUSInt:
			field.JSONType, field.Min, field.Max = "integer", uint64(0), uint64(255)
		case netvars.TypeSInt:
			field.JSONType, field.Min, field.Max = "integer", int64(-128), int64(127)
		case netvars.TypeWord, netvars.TypeUInt:
			field.JSONType, field.Min, field.Max = "integer", uint64(0), uint64(65535)
		case netvars.TypeInt:
			field.JSONType, field.Min, field.Max = "integer", int64(-32768), int64(32767)
		case netvars.TypeDWord, netvars.TypeUDInt:
			field.JSONType, field.Min, field.Max = "integer", uint64(0), uint64(math.MaxUint32)
		case netvars.TypeDInt:
			field.JSONType, field.Min, field.Max = "integer", int64(math.MinInt32), int64(math.MaxInt32)
		case netvars.TypeReal:
			field.JSONType = "number"
			field.Min, field.Max = -math.MaxFloat32, math.MaxFloat32
		case netvars.TypeLReal:
			field.JSONType = "number"
			field.Min, field.Max = -math.MaxFloat64, math.MaxFloat64
		case netvars.TypeString:
			field.JSONType = "string"
			field.MaxLength = variable.StringLen
			if field.MaxLength <= 0 {
				field.MaxLength = netvars.DefaultStringLength
			}
		default:
			return gvlSchema{}, fmt.Errorf("unsupported type %s for %q", variable.Type, variable.Name)
		}
		schema.Variables = append(schema.Variables, field)
	}
	return schema, nil
}

func (s *apiService) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/schema/input", s.handleInputSchema)
	mux.HandleFunc("/schema/output", s.handleOutputSchema)
	mux.HandleFunc("/openapi.json", s.handleOpenAPI)
	mux.HandleFunc("/ui", func(w http.ResponseWriter, r *http.Request) {
		if allowMethod(w, r, http.MethodGet) {
			http.Redirect(w, r, "/ui/", http.StatusMovedPermanently)
		}
	})
	mux.Handle("/ui/", http.StripPrefix("/ui/", http.FileServer(http.FS(s.webRoot))))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		if allowMethod(w, r, http.MethodGet) {
			http.Redirect(w, r, "/ui/", http.StatusMovedPermanently)
		}
	})
	mux.HandleFunc("/docs", func(w http.ResponseWriter, r *http.Request) {
		if allowMethod(w, r, http.MethodGet) {
			http.Redirect(w, r, "/docs/index.html", http.StatusMovedPermanently)
		}
	})
	swaggerHandler := httpSwagger.Handler(httpSwagger.URL("/openapi.json"))
	mux.HandleFunc("/docs/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/docs/" {
			http.Redirect(w, r, "/docs/index.html", http.StatusMovedPermanently)
			return
		}
		swaggerHandler.ServeHTTP(w, r)
	})
	mux.HandleFunc("/input", s.handleInput)
	mux.HandleFunc("/output", s.handleOutput)
	mux.HandleFunc("/healthz", s.handleHealth)
	return mux
}

func (s *apiService) handleInputSchema(w http.ResponseWriter, r *http.Request) {
	if !allowMethod(w, r, http.MethodGet) {
		return
	}
	writeJSON(w, http.StatusOK, s.inputSchema)
}

func (s *apiService) handleOutputSchema(w http.ResponseWriter, r *http.Request) {
	if !allowMethod(w, r, http.MethodGet) {
		return
	}
	writeJSON(w, http.StatusOK, s.outputSchema)
}

func (s *apiService) handleInput(w http.ResponseWriter, r *http.Request) {
	if !allowMethods(w, r, http.MethodGet, http.MethodPost) {
		return
	}
	if r.Method == http.MethodGet {
		s.handleInputState(w)
		return
	}
	s.sendInput(w, r)
}

func (s *apiService) handleInputState(w http.ResponseWriter) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.hasInput {
		writeError(w, http.StatusServiceUnavailable, "input_state_not_initialized", "send all input values once to initialize the controller input state")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"values":    s.inputValues,
		"updatedAt": s.inputUpdatedAt,
	})
}

func (s *apiService) sendInput(w http.ResponseWriter, r *http.Request) {
	mediaType, _, mediaTypeErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaTypeErr != nil || mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var request struct {
		Values map[string]json.RawMessage `json:"values"`
	}
	if err := decoder.Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_json", "request must contain exactly one JSON object")
		return
	}
	if request.Values == nil {
		writeError(w, http.StatusBadRequest, "invalid_values", "values must be a JSON object")
		return
	}

	values, err := decodeInputValues(s.inputSchema, request.Values)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_values", err.Error())
		return
	}
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	if err := s.sender.SendValues(values); err != nil {
		writeError(w, http.StatusBadGateway, "send_failed", err.Error())
		return
	}
	snapshot := make(map[string]any, len(s.inputSchema.Variables))
	for i, variable := range s.inputSchema.Variables {
		snapshot[variable.Name] = values[i]
	}
	s.mu.Lock()
	s.inputValues = snapshot
	s.inputUpdatedAt = time.Now().UTC()
	s.hasInput = true
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}

func (s *apiService) handleOutput(w http.ResponseWriter, r *http.Request) {
	if !allowMethod(w, r, http.MethodGet) {
		return
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.hasOutput {
		writeError(w, http.StatusServiceUnavailable, "output_not_ready", "no complete output cycle has been received yet")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"values":    s.outputValues,
		"updatedAt": s.outputUpdatedAt,
	})
}

func (s *apiService) handleHealth(w http.ResponseWriter, r *http.Request) {
	if !allowMethod(w, r, http.MethodGet) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *apiService) setOutput(vars []netvars.CodesysVar, values []any) {
	snapshot := make(map[string]any, len(vars))
	for i, variable := range vars {
		snapshot[variable.Name] = values[i]
	}

	s.mu.Lock()
	s.outputValues = snapshot
	s.outputUpdatedAt = time.Now().UTC()
	s.hasOutput = true
	s.mu.Unlock()
}

func decodeInputValues(schema gvlSchema, rawValues map[string]json.RawMessage) ([]any, error) {
	expected := make(map[string]variableSchema, len(schema.Variables))
	for _, variable := range schema.Variables {
		expected[variable.Name] = variable
	}
	for name := range rawValues {
		if _, ok := expected[name]; !ok {
			return nil, fmt.Errorf("unknown input variable %q", name)
		}
	}

	values := make([]any, len(schema.Variables))
	for i, variable := range schema.Variables {
		raw, ok := rawValues[variable.Name]
		if !ok {
			return nil, fmt.Errorf("missing input variable %q", variable.Name)
		}
		value, err := decodeValue(variable, raw)
		if err != nil {
			return nil, fmt.Errorf("input variable %q: %w", variable.Name, err)
		}
		values[i] = value
	}
	return values, nil
}

func decodeValue(variable variableSchema, raw json.RawMessage) (any, error) {
	var value any
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("invalid JSON value: %w", err)
	}

	number := func(bits int, signed bool) (int64, uint64, error) {
		jsonNumber, ok := value.(json.Number)
		if !ok {
			return 0, 0, errors.New("expected an integer")
		}
		if signed {
			parsed, err := strconv.ParseInt(jsonNumber.String(), 10, bits)
			return parsed, 0, err
		}
		parsed, err := strconv.ParseUint(jsonNumber.String(), 10, bits)
		return 0, parsed, err
	}

	switch variable.Type {
	case "BOOL":
		parsed, ok := value.(bool)
		if !ok {
			return nil, errors.New("expected a boolean")
		}
		return parsed, nil
	case "BYTE", "USINT":
		_, parsed, err := number(8, false)
		return uint8(parsed), err
	case "SINT":
		parsed, _, err := number(8, true)
		return int8(parsed), err
	case "WORD", "UINT":
		_, parsed, err := number(16, false)
		return uint16(parsed), err
	case "INT":
		parsed, _, err := number(16, true)
		return int16(parsed), err
	case "DWORD", "UDINT":
		_, parsed, err := number(32, false)
		return uint32(parsed), err
	case "DINT":
		parsed, _, err := number(32, true)
		return int32(parsed), err
	case "REAL":
		parsed, err := parseFiniteFloat(value, 32)
		return float32(parsed), err
	case "LREAL":
		parsed, err := parseFiniteFloat(value, 64)
		return parsed, err
	case "STRING":
		parsed, ok := value.(string)
		if !ok {
			return nil, errors.New("expected a string")
		}
		if !utf8.ValidString(parsed) {
			return nil, errors.New("string must be valid UTF-8")
		}
		if strings.ContainsRune(parsed, '\x00') {
			return nil, errors.New("string must not contain a null byte")
		}
		if len(parsed) > variable.MaxLength {
			return nil, fmt.Errorf("string exceeds maximum length of %d bytes", variable.MaxLength)
		}
		return parsed, nil
	default:
		return nil, fmt.Errorf("unsupported type %q", variable.Type)
	}
}

func parseFiniteFloat(value any, bits int) (float64, error) {
	jsonNumber, ok := value.(json.Number)
	if !ok {
		return 0, errors.New("expected a number")
	}
	parsed, err := strconv.ParseFloat(jsonNumber.String(), bits)
	if err != nil {
		return 0, err
	}
	if math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return 0, errors.New("number must be finite")
	}
	return parsed, nil
}

func allowMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	return allowMethods(w, r, method)
}

func allowMethods(w http.ResponseWriter, r *http.Request, methods ...string) bool {
	for _, method := range methods {
		if r.Method == method {
			return true
		}
	}
	w.Header().Set("Allow", strings.Join(methods, ", "))
	writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
	return false
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		log.Printf("cannot encode API response: %v", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	body = append(body, '\n')
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if _, err := w.Write(body); err != nil {
		log.Printf("cannot write API response: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{
		"error":   code,
		"message": message,
	})
}
