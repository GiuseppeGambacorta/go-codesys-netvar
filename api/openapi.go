package main

import (
	"net/http"
	"strconv"
)

func (s *apiService) openAPIDocument() map[string]any {
	return map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{
			"title":       "CODESYS NVL API",
			"version":     "1.0.0",
			"description": "Read and write CODESYS Network Variable Lists using schemas loaded from GVL files.",
		},
		"servers": []any{map[string]any{"url": "/"}},
		"paths": map[string]any{
			"/schema/input": map[string]any{
				"get": map[string]any{
					"operationId": "getInputSchema",
					"summary":     "Get the input GVL schema",
					"responses":   map[string]any{"200": jsonResponse("Input GVL schema", schemaRef("GVLSchema"))},
				},
			},
			"/schema/output": map[string]any{
				"get": map[string]any{
					"operationId": "getOutputSchema",
					"summary":     "Get the output GVL schema",
					"responses":   map[string]any{"200": jsonResponse("Output GVL schema", schemaRef("GVLSchema"))},
				},
			},
			"/input": map[string]any{
				"get": map[string]any{
					"operationId": "getControllerInputState",
					"summary":     "Get the last successfully sent input values",
					"responses": map[string]any{
						"200": jsonResponse("Last sent controller inputs", schemaRef("InputSnapshot")),
						"503": jsonResponse("Input state has not been initialized", schemaRef("APIError")),
					},
				},
				"post": map[string]any{
					"operationId": "sendControllerInputs",
					"summary":     "Validate and send input values to the controller",
					"requestBody": map[string]any{
						"required": true,
						"content": map[string]any{
							"application/json": map[string]any{
								"schema": schemaRef("InputRequest"),
							},
						},
					},
					"responses": map[string]any{
						"200": jsonResponse("UDP datagrams were sent", schemaRef("SentResponse")),
						"400": jsonResponse("Request validation failed", schemaRef("APIError")),
						"502": jsonResponse("UDP send failed", schemaRef("APIError")),
					},
				},
			},
			"/output": map[string]any{
				"get": map[string]any{
					"operationId": "getControllerOutputs",
					"summary":     "Get the latest complete output snapshot from the controller",
					"responses": map[string]any{
						"200": jsonResponse("Latest controller output values", schemaRef("OutputSnapshot")),
						"503": jsonResponse("No complete output cycle has been received yet", schemaRef("APIError")),
					},
				},
			},
			"/healthz": map[string]any{
				"get": map[string]any{
					"operationId": "getHealth",
					"summary":     "Check whether the API process is running",
					"responses":   map[string]any{"200": jsonResponse("API is running", schemaRef("HealthResponse"))},
				},
			},
		},
		"components": map[string]any{
			"schemas": map[string]any{
				"GVLSchema":      gvlSchemaDocument(),
				"InputValues":    valuesDocument(s.inputSchema),
				"OutputValues":   valuesDocument(s.outputSchema),
				"InputSnapshot":  inputSnapshotDocument(),
				"OutputSnapshot": outputSnapshotDocument(),
				"InputRequest":   inputRequestDocument(),
				"SentResponse":   objectDocument(map[string]any{"status": map[string]any{"type": "string", "example": "sent"}}, "status"),
				"HealthResponse": objectDocument(map[string]any{"status": map[string]any{"type": "string", "example": "ok"}}, "status"),
				"APIError":       errorDocument(),
			},
		},
	}
}

func (s *apiService) handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	if !allowMethod(w, r, http.MethodGet) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, s.openAPIDocument())
}

func gvlSchemaDocument() map[string]any {
	variable := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"name":           map[string]any{"type": "string"},
			"type":           map[string]any{"type": "string"},
			"jsonType":       map[string]any{"type": "string", "enum": []string{"boolean", "integer", "number", "string"}},
			"required":       map[string]any{"type": "boolean"},
			"min":            map[string]any{"type": "number"},
			"max":            map[string]any{"type": "number"},
			"maxLengthBytes": map[string]any{"type": "integer", "minimum": 1},
		},
		"required":             []string{"name", "type", "jsonType", "required"},
		"additionalProperties": false,
	}
	return objectDocument(map[string]any{
		"cobId": map[string]any{"type": "integer", "minimum": 1, "maximum": 65535},
		"port":  map[string]any{"type": "integer", "minimum": 1, "maximum": 65535},
		"variables": map[string]any{
			"type":     "array",
			"minItems": 1,
			"items":    variable,
		},
	}, "cobId", "port", "variables")
}

func valuesDocument(schema gvlSchema) map[string]any {
	properties := make(map[string]any, len(schema.Variables))
	required := make([]string, 0, len(schema.Variables))
	for _, variable := range schema.Variables {
		field := map[string]any{
			"type":        variable.JSONType,
			"description": "CODESYS " + variable.Type,
		}
		if variable.Min != nil {
			field["minimum"] = variable.Min
		}
		if variable.Max != nil {
			field["maximum"] = variable.Max
		}
		if variable.MaxLength > 0 {
			field["x-maxLengthBytes"] = variable.MaxLength
			field["description"] = fmtStringLengthDescription(variable)
		}
		properties[variable.Name] = field
		if variable.Required {
			required = append(required, variable.Name)
		}
	}
	result := map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		result["required"] = required
	}
	return result
}

func fmtStringLengthDescription(variable variableSchema) string {
	return "CODESYS " + variable.Type + "; maximum length " + strconv.Itoa(variable.MaxLength) + " bytes"
}

func outputSnapshotDocument() map[string]any {
	return objectDocument(map[string]any{
		"values":    schemaRef("OutputValues"),
		"updatedAt": map[string]any{"type": "string", "format": "date-time"},
	}, "values", "updatedAt")
}

func inputSnapshotDocument() map[string]any {
	return objectDocument(map[string]any{
		"values":    schemaRef("InputValues"),
		"updatedAt": map[string]any{"type": "string", "format": "date-time"},
	}, "values", "updatedAt")
}

func inputRequestDocument() map[string]any {
	return objectDocument(map[string]any{
		"values": schemaRef("InputValues"),
	}, "values")
}

func errorDocument() map[string]any {
	return objectDocument(map[string]any{
		"error":   map[string]any{"type": "string"},
		"message": map[string]any{"type": "string"},
	}, "error", "message")
}

func objectDocument(properties map[string]any, required ...string) map[string]any {
	return map[string]any{
		"type":                 "object",
		"properties":           properties,
		"required":             required,
		"additionalProperties": false,
	}
}

func schemaRef(name string) map[string]any {
	return map[string]any{"$ref": "#/components/schemas/" + name}
}

func jsonResponse(description string, schema map[string]any) map[string]any {
	return map[string]any{
		"description": description,
		"content": map[string]any{
			"application/json": map[string]any{"schema": schema},
		},
	}
}
