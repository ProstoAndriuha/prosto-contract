# ProstoContract

[![CI](https://github.com/ProstoAndriuha/prosto-contract/actions/workflows/ci.yml/badge.svg)](https://github.com/ProstoAndriuha/prosto-contract/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/License-Apache_2.0-blue.svg)](LICENSE)
[![Go Report Card](https://goreportcard.com/badge/github.com/ProstoAndriuha/prosto-contract)](https://goreportcard.com/report/github.com/ProstoAndriuha/prosto-contract)
[![OpenSSF Scorecard](https://api.scorecard.dev/projects/github.com/ProstoAndriuha/prosto-contract/badge)](https://scorecard.dev/viewer/?uri=github.com/ProstoAndriuha/prosto-contract)
[![OpenSSF Criticality](https://img.shields.io/endpoint?url=https://raw.githubusercontent.com/ProstoAndriuha/openssf-scores/main/badges/prosto-contract.json)](https://github.com/ossf/criticality_score)

**Catch breaking changes in data contracts, schemas, and configurations before you ship.**

ProstoContract is a fast, deterministic Go CLI, Go SDK, and GitHub Action that verifies backward compatibility across **JSON payloads**, **JSON Schema (Draft 4–2020-12)**, **YAML configurations**, **TOML configurations**, **CSV exports**, **`.env` files**, **SQL DDL (`CREATE TABLE`)**, **GraphQL SDL schemas**, and **Protobuf (`.proto`)**, explicitly separating concrete structural samples from formal validation schemas.

---

## Why ProstoContract?

Existing tools focus on single ecosystems (`oasdiff` for OpenAPI, `Buf` for Protobuf, `dotenv-linter` for `.env` formatting). ProstoContract provides one lightweight, zero-AI-dependency engine for **data contracts, schemas, and application configs** with:

- **Strict Sample vs. Schema separation** — never confuses concrete payload examples with formal JSON Schemas.
- **Actionable rules (`PC001`–`PC016`)** — catches removed properties, type narrowing, newly required fields, tightened bounds, narrowed enums, restricted `additionalProperties`, removed nullability, likely renames, and reordered CSV columns.
- **Policy-driven CI gates** — customize `backward` / `strict` / `lenient` modes, `ignore_paths`, and per-rule severities in `.prosto-contract.yaml`.
- **Multiple report formats** — `text`, `json`, `markdown` (for PR comments), and `sarif` 2.1.0 (for GitHub Code Scanning).
- **Safe by default** — bounded input sizes, depth limits, node-count caps against YAML alias bombs, cyclic `$ref` protection, and SHA-256 scalar hashing so raw secret values never appear in reports.

See [docs/COMPARISON.md](docs/COMPARISON.md) for a detailed comparison with `oasdiff`, `Buf`, and JSON Schema tools.

---

## 30-Second Quickstart

### Install

```bash
go install github.com/ProstoAndriuha/prosto-contract/cmd/prosto-contract@latest
```

Or build from source:

```bash
git clone https://github.com/ProstoAndriuha/prosto-contract.git
cd prosto-contract
make build
```

### Run

```bash
./bin/prosto-contract check examples/json/old.json examples/json/new.json
```

```text
ProstoContract v0.1.0
Comparing data contracts...
✖ PC001  /id: integer → string
✖ PC002  /email: property removed
⚠ PC003  /name: possible rename
✓ PC004  /username: property added

Compatibility check failed
2 errors · 1 warning · 1 information
Exit code: 1
```

Use `--quiet` (or `-q`) to hide info-level findings in text reports without
changing the summary, policy result, or exit code. JSON, Markdown, and SARIF
reports are unaffected.

### More Examples

```bash
# Keep warnings and errors visible while hiding info-level text rows
./bin/prosto-contract check examples/json/old.json examples/json/new.json --quiet

# Check JSON Schema evolution and render Markdown for a PR comment
./bin/prosto-contract check examples/jsonschema/old.schema.json examples/jsonschema/new.schema.json --format markdown

# Check YAML configs and export SARIF 2.1.0
./bin/prosto-contract check examples/yaml/old.yaml examples/yaml/new.yaml --format sarif -o results.sarif

# Compare environment keys without printing their values
./bin/prosto-contract check .env.example .env

# Compare two SQL schema dumps (CREATE TABLE statements)
./bin/prosto-contract check schema-old.sql schema-new.sql

# Compare two GraphQL schemas
./bin/prosto-contract check schema-old.graphql schema-new.graphql

# Compare two Protobuf definitions for wire-breaking changes
./bin/prosto-contract check api/v1/user-old.proto api/v1/user.proto

# Apply a custom compatibility policy
./bin/prosto-contract check examples/json/old.json examples/json/new.json --policy examples/.prosto-contract.yaml

# Inspect registered adapters and built-in rules
./bin/prosto-contract adapters
./bin/prosto-contract rules
```

---

## GitHub Action

The composite Action downloads a prebuilt, SHA-256-verified release binary in seconds (no Go compilation per PR):

```yaml
- uses: ProstoAndriuha/prosto-contract@v0.1.0
  with:
    old: contracts/v1/user.schema.json
    new: contracts/v2/user.schema.json
    format: markdown
```

See [integrations/github-action/README.md](integrations/github-action/README.md) and [integrations/pre-commit/README.md](integrations/pre-commit/README.md) for CI/CD recipes.

---

## Badges & CI Integration

If your project uses ProstoContract, you can add this badge to its README:

```markdown
[![Contracts checked with ProstoContract](https://img.shields.io/badge/contracts-ProstoContract-blue)](https://github.com/ProstoAndriuha/prosto-contract)
```

It links to this project and does not report a live check result. Keep your
CI provider's status badge alongside it if you want to show the latest build.

To run a check before committing, install the ProstoContract binary on
`PATH` and add this entry to the `repos:` list in your project's
`.pre-commit-config.yaml`:

```yaml
- repo: https://github.com/ProstoAndriuha/prosto-contract
  rev: v0.1.1
  hooks:
    - id: prosto-contract-check
      args: [contracts/v1/user.schema.json, contracts/v2/user.schema.json]
```

Run `pre-commit install`, then `pre-commit run prosto-contract-check --all-files`
to verify the setup. The hook uses the two paths you give it, not the set of
staged filenames. Keep the [GitHub Action above](#github-action) or your CI
equivalent for a shared gate; local hooks are not a replacement for CI.

---

## Documentation

- [ARCHITECTURE.md](ARCHITECTURE.md) — modular SDK design and extension points
- [SPECIFICATION.md](SPECIFICATION.md) — rule catalog, exit codes, and compatibility semantics
- [CONTRIBUTING.md](CONTRIBUTING.md) — how to add a new format adapter or compatibility rule
- [ROADMAP.md](ROADMAP.md) — planned P1/P2 adapters (TOML, OpenAPI, CSV, Protobuf, GraphQL)
- [docs/STARTER_ISSUES.md](docs/STARTER_ISSUES.md) — curated newcomer-friendly tasks
- [SECURITY.md](SECURITY.md) — threat model, resource limits, and vulnerability reporting

---

## License

Licensed under the [Apache License, Version 2.0](LICENSE).
