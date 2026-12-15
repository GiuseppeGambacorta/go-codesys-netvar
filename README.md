# GolangCodesys

A zero-dependency Go library (`easynetvars`) for exchanging **CODESYS Network Variable Lists (NVL)** over UDP.

Inspired by [EasyNetVars](https://github.com/rossmann-engineering/EasyNetVars).

## Features

- Bidirectional UDP NVL client (`ReadValues` / `SendValues`) with `CobID` filtering
- Automatic 256-byte datagram fragmentation and reassembly
- Support for standard IEC 61131-3 scalar types and `STRING(N)`
- `.gvl` XML import (`ReadGVLFile`) and export (`WriteGVLFile`)

## Examples

- `main.go` — UDP receiver reading its variable schema from `input.gvl`
- `sender/main.go` — Interactive CLI sender transmitting an `INT` variable
- `GVL/main.go` — Generates an `output.gvl` file for CODESYS
