# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- TOML sample adapter that checks configuration structure and types without exposing scalar values (#1).
- Protobuf adapter that detects removed fields, reused or changed field numbers, wire type changes, removed enum values and removed or renamed RPC methods in `.proto` files (#16).
- SQL DDL adapter that detects dropped tables and columns, narrowed types, `NULL` to `NOT NULL` changes and new columns that inserts must supply (#13).
- GraphQL SDL adapter that detects removed types, fields and enum values, changed field types and new required arguments (#12).
- CSV sample adapter that detects removed, added, reordered, and type-changed columns (#6).
- An `env` adapter that checks environment files for removed, added, and possibly renamed keys without exposing values (#2).

## [0.1.1] - 2026-12-08

### Added
- Support for JSON Schema `allOf`, `oneOf`, and `anyOf` composition in `adapters/jsonschema`, including `$ref` merging, stricter bound resolution, and nullable `[T, null]` branch unwrapping (#11).
- `--quiet` CLI flag for `check` text output to suppress info-level findings in CI logs (#9).
- GitHub Action step summary and SARIF upload workflow recipes in `integrations/github-action/README.md` (#10).
- SARIF 2.1.0 output validation unit tests in `pkg/report/sarif_test.go` (#19).
- OpenSSF Scorecard workflow, CodeQL SAST analysis, Dependabot configuration, and keyless Cosign + SLSA build provenance release signing (#20).

### Fixed
- Use the published OASIS SARIF 2.1.0 schema URI in `pkg/report/sarif.go` (#19).
- Pin all remaining GitHub Actions, `govulncheck`, and Docker base images by commit SHA / digest, and restore canonical Apache-2.0 `LICENSE` formatting (#20).

## [0.1.0] - 2026-12-06

### Added
- Public Go SDK under `pkg/contract`, `pkg/diff`, `pkg/rules`, `pkg/policy`, and `pkg/report`.
- P0 format adapters: `json` (structural samples), `jsonschema` (Draft 4–2020-12 with safe local `$ref` resolution), and `yaml` (AST-preserving scalar types with alias-bomb protection).
- Strict separation between concrete data samples (`KindSample`) and formal schemas (`KindSchema`).
- Built-in compatibility rules `PC001`–`PC015` with `backward`, `strict`, and `lenient` modes, `ignore_paths`, and rule-level overrides via `.prosto-contract.yaml`.
- Deterministic output reporters: `text`, `json`, `markdown`, and `sarif` (v2.1.0).
- Cobra CLI (`check`, `adapters`, `rules`, `version`) with documented exit codes (`0`, `1`, `2`).
- Composite GitHub Action (`action.yml`) with SHA-256 checksum verification, `.pre-commit-hooks.yaml`, `Dockerfile`, and `.goreleaser.yaml`.
- Unit, integration, regression, fuzz, and benchmark test suites.
