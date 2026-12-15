# GolangCodesys

A zero-dependency Go library (`netvars`) for exchanging **CODESYS Network Variable Lists (NVL)** over UDP.

Inspired by [EasyNetVars](https://github.com/rossmann-engineering/EasyNetVars).

## Features

- Bidirectional UDP NVL client (`ReadValues` / `SendValues`) with `CobID` filtering
- Automatic 256-byte datagram fragmentation and reassembly
- Support for standard IEC 61131-3 scalar types and `STRING(N)`
- `.gvl` XML import (`ReadGVLFile`) and export (`WriteGVLFile`)

## Examples

- `main.go` — Interactive CLI for reading controller outputs and sending inputs
- `api/main.go` — HTTP API based on `input.gvl` and `output.gvl`
- `GVL/main.go` — Generates `input.gvl` for values sent to the controller

## HTTP API

Run the API from the project root with `go run ./api`. It listens on `127.0.0.1:8080` by default.
Use `-http` to change the listen address and `-remote` to set the PLC destination IP address.

- `GET /ui/` — JavaScript interface for selecting controller input/output variables
- `GET /docs` — Swagger UI
- `GET /openapi.json` — OpenAPI 3 specification generated from both GVL files
- `GET /schema/input` — schema for values sent into the controller
- `GET /schema/output` — schema for values read from the controller
- `GET /input` — last successfully sent input values (returns `503` until initialized)
- `POST /input` — validate and send input values as `{"values":{"cmdVal":123}}`
- `GET /output` — latest complete controller output snapshot (returns `503` until one is received)
- `GET /healthz` — API process health

`input.gvl` describes values sent to the controller; `output.gvl` describes values received from it.
The first input request must initialize every variable from `input.gvl`; later UI edits preserve the other values and resend the complete list.
Input requests must include every variable with a value matching its IEC type and range.
Strings are rejected if they exceed their declared byte length or contain a null byte.
