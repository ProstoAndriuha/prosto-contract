# Roadmap

## v0.1.0 — Core MVP (Current)
- Go Core SDK (`pkg/contract`, `pkg/diff`, `pkg/rules`, `pkg/policy`, `pkg/report`)
- P0 Adapters: JSON samples, JSON Schema (Draft 4–2020-12), YAML configs
- CLI (`check`, `adapters`, `rules`, `version`)
- Outputs: Text, JSON, Markdown, SARIF 2.1.0
- Composite GitHub Action & pre-commit hook

## v0.2.0 — Configuration & API Ecosystem (P1)
- TOML configuration adapter (`adapters/toml`)
- `.env` contract adapter (`adapters/env` — presence, types, required keys without exposing values)
- CSV header/column schema adapter (`adapters/csv`)
- OpenAPI adapter (`adapters/openapi`)
- Plugin SDK documentation & external adapter loading examples

## v0.3.0+ — Multi-Language & Extended Formats (P2)
- Python (`pip install prosto-contract`) and Node.js (`npm install prosto-contract`) wrapper packages
- SQL DDL schema diffing
- GraphQL & Protobuf contract adapters
- GitHub PR comment helper & VS Code extension
