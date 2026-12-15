package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"codesys/netvars"
)

type testSender struct {
	values []any
	calls  int
}

func (s *testSender) SendValues(values []any) error {
	s.calls++
	s.values = values
	return nil
}

func testSpecs() (netvars.GVLSpec, netvars.GVLSpec) {
	input := netvars.GVLSpec{
		CobID: 2,
		Port:  1202,
		Variables: []netvars.CodesysVar{
			{Name: "cmdVal", Type: netvars.TypeInt},
		},
	}
	output := netvars.GVLSpec{
		CobID: 1,
		Port:  1203,
		Variables: []netvars.CodesysVar{
			{Name: "count", Type: netvars.TypeInt},
		},
	}
	return input, output
}

func TestSchemaEndpoints(t *testing.T) {
	input, output := testSpecs()
	service, err := newAPIService(input, output, &testSender{})
	if err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		path string
		name string
		port int
	}{
		{path: "/schema/input", name: "cmdVal", port: 1202},
		{path: "/schema/output", name: "count", port: 1203},
	} {
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, test.path, nil)
		service.handler().ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("%s: expected status %d, got %d", test.path, http.StatusOK, response.Code)
		}

		var got gvlSchema
		if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
			t.Fatalf("%s: decode response: %v", test.path, err)
		}
		if got.Port != test.port || len(got.Variables) != 1 || got.Variables[0].Name != test.name {
			t.Errorf("%s: unexpected schema: %+v", test.path, got)
		}
	}
}

func TestOutputEndpointRequiresSnapshot(t *testing.T) {
	input, output := testSpecs()
	service, err := newAPIService(input, output, &testSender{})
	if err != nil {
		t.Fatal(err)
	}

	response := httptest.NewRecorder()
	service.handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/output", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected status %d, got %d", http.StatusServiceUnavailable, response.Code)
	}

	service.setOutput(output.Variables, []any{int16(42)})
	response = httptest.NewRecorder()
	service.handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/output", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"count":42`) {
		t.Fatalf("expected output snapshot, got status %d and body %s", response.Code, response.Body.String())
	}
}

func TestInputEndpointValidatesAndSends(t *testing.T) {
	input, output := testSpecs()
	sender := &testSender{}
	service, err := newAPIService(input, output, sender)
	if err != nil {
		t.Fatal(err)
	}

	for _, body := range []string{
		`{"values":{"cmdVal":"123"}}`,
		`{"values":{"cmdVal":32768}}`,
		`{"values":{}}`,
		`{"values":{"cmdVal":1,"extra":2}}`,
	} {
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/input", strings.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		service.handler().ServeHTTP(response, request)
		if response.Code != http.StatusBadRequest {
			t.Errorf("body %s: expected status %d, got %d", body, http.StatusBadRequest, response.Code)
		}
	}
	if sender.calls != 0 {
		t.Fatalf("invalid requests sent values %d times", sender.calls)
	}

	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/input", strings.NewReader(`{"values":{"cmdVal":123}}`))
	request.Header.Set("Content-Type", "application/json")
	service.handler().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d: %s", http.StatusOK, response.Code, response.Body.String())
	}
	if sender.calls != 1 || len(sender.values) != 1 || sender.values[0] != int16(123) {
		t.Fatalf("unexpected sent values: calls=%d, values=%#v", sender.calls, sender.values)
	}

	response = httptest.NewRecorder()
	service.handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/input", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"cmdVal":123`) {
		t.Fatalf("expected last sent input state, got status %d and body %s", response.Code, response.Body.String())
	}
}

func TestInputStringValidation(t *testing.T) {
	variable := variableSchema{Name: "label", Type: "STRING", MaxLength: 3}
	for _, value := range []string{`"long"`, `"a\u0000b"`} {
		if _, err := decodeValue(variable, json.RawMessage(value)); err == nil {
			t.Errorf("expected %s to be rejected", value)
		}
	}
	if got, err := decodeValue(variable, json.RawMessage(`"ok"`)); err != nil || got != "ok" {
		t.Errorf("expected valid string, got %#v, %v", got, err)
	}
}

func TestOpenAPIDocumentReflectsGVLSchemas(t *testing.T) {
	input, output := testSpecs()
	service, err := newAPIService(input, output, &testSender{})
	if err != nil {
		t.Fatal(err)
	}

	response := httptest.NewRecorder()
	service.handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("expected status %d, got %d", http.StatusOK, response.Code)
	}

	var document map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	if document["openapi"] != "3.0.3" {
		t.Fatalf("expected OpenAPI 3.0.3, got %v", document["openapi"])
	}

	components := document["components"].(map[string]any)
	schemas := components["schemas"].(map[string]any)
	inputValues := schemas["InputValues"].(map[string]any)
	properties := inputValues["properties"].(map[string]any)
	cmdVal := properties["cmdVal"].(map[string]any)
	if cmdVal["type"] != "integer" || cmdVal["minimum"] != float64(-32768) || cmdVal["maximum"] != float64(32767) {
		t.Fatalf("OpenAPI schema does not match input GVL: %#v", cmdVal)
	}

	paths := document["paths"].(map[string]any)
	inputPath := paths["/input"].(map[string]any)
	outputPath := paths["/output"].(map[string]any)
	if _, ok := inputPath["post"]; !ok {
		t.Fatal("OpenAPI must describe POST /input as controller input")
	}
	if _, ok := outputPath["get"]; !ok {
		t.Fatal("OpenAPI must describe GET /output as controller output")
	}
}

func TestSwaggerUIDocsAreServedLocally(t *testing.T) {
	input, output := testSpecs()
	service, err := newAPIService(input, output, &testSender{})
	if err != nil {
		t.Fatal(err)
	}

	response := httptest.NewRecorder()
	service.handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/docs/index.html", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("expected Swagger UI status %d, got %d", http.StatusOK, response.Code)
	}
	if !strings.Contains(response.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("expected HTML response, got %q", response.Header().Get("Content-Type"))
	}
}

func TestFrontendIsServedLocally(t *testing.T) {
	input, output := testSpecs()
	service, err := newAPIService(input, output, &testSender{})
	if err != nil {
		t.Fatal(err)
	}

	response := httptest.NewRecorder()
	service.handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/ui/", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "CODESYS Controller") {
		t.Fatalf("expected frontend page, got status %d and body %s", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	service.handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/ui/app.js", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Header().Get("Content-Type"), "javascript") {
		t.Fatalf("expected frontend JavaScript, got status %d and content type %q", response.Code, response.Header().Get("Content-Type"))
	}
}
