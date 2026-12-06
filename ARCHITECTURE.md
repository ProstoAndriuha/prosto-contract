# Architecture

ProstoContract uses a layered, dependency-inverted Go architecture designed so contributors can add format adapters, rules, or reporters independently.

## Pipeline Overview

```text
Input Streams ──▶ Adapter (adapters/*) ──▶ Normalized contract.Document
                                                   │
Policy (.prosto-contract.yaml) ──┐                 ▼
                                 ├─▶ diff.Compare ─▶ rules.Evaluate ─▶ report.Reporter
```

## Package Responsibilities

- `pkg/contract`: Core AST (`Document`, `Node`, `Constraints`, `ValueType`), `Kind` (`sample` vs `schema`), `ParseLimits`, `ReadLimited`, scalar SHA-256 hashing (`HashScalar`), and `Adapter` / `Registry`.
- `adapters/*`: Stateless format parsers implementing `contract.Adapter`. Each adapter normalizes its native format into `contract.Document` while enforcing `MaxBytes`, `MaxDepth`, and `MaxNodes`.
- `pkg/diff`: Format-agnostic structural and schema comparator (`Compare`). Rejects mixing `KindSample` and `KindSchema`, iterates keys in sorted order for deterministic output, and detects type, constraint, nullability, enum, required, and rename changes.
- `pkg/policy`: Loads and validates `.prosto-contract.yaml` (`Mode`, `FailOn`, `Rules`, `IgnorePaths`).
- `pkg/rules`: Maps `diff.Change` values to rule IDs (`PC001`–`PC015`), applies policy modes/overrides, and sorts findings deterministically.
- `pkg/report`: Summarizes findings, determines exit code (`0` or `1`), and renders `text`, `json`, `markdown`, or `sarif`.
- `internal/cli` & `cmd/prosto-contract`: Thin Cobra CLI layer handling flags, auto-detection, file I/O, and process exit codes (`0`, `1`, `2`).
