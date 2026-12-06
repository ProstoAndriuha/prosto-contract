# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- Support for JSON Schema `allOf`, `oneOf`, and `anyOf` composition in `adapters/jsonschema`, including `$ref` merging, stricter bound resolution, and nullable `[T, null]` branch unwrapping.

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
