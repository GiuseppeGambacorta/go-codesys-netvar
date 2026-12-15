# GolangCodesys

A zero-dependency Go library (`netvars`) for exchanging **CODESYS Network Variable Lists (NVL)** over UDP.

Inspired by [EasyNetVars](https://github.com/rossmann-engineering/EasyNetVars).

## Features

- Bidirectional UDP NVL client (`ReadValues` / `SendValues`) with `CobID` filtering
- Automatic 256-byte datagram fragmentation and reassembly
- Support for standard IEC 61131-3 scalar types and `STRING(N)`
- `.gvl` XML import (`ReadGVLFile`) and export (`WriteGVLFile`)

## Examples

- `main.go` — Single bidirectional CLI program: reads `input.gvl` and sends according to `output.gvl`
- `GVL/main.go` — Generates an `output.gvl` file for CODESYS
