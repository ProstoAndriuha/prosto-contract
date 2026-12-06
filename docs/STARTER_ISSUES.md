# Starter Issues for Contributors

These real, self-contained tasks are designed as entry points for external contributors once the repository is live on GitHub.

## `good first issue`

1. **Add TOML sample adapter (`adapters/toml`)**
   - **Scope:** Implement `contract.Adapter` (`KindSample`, `.toml`) using a lightweight Go TOML parser, enforcing `MaxBytes`, `MaxDepth`, and `MaxNodes`.
   - **Files:** `adapters/toml/`, `adapters/register.go`, `tests/integration/`.
   - **Acceptance criteria:** Unit tests, limit tests, and `FuzzTOMLAdapter` pass under `go test -race`.

2. **Add `.env` contract adapter (`adapters/env`)**
   - **Scope:** Parse `.env` files (`KEY=VALUE`) into `KindSample` keys, hashing values with `contract.HashScalar` so secrets are never stored or printed.
   - **Files:** `adapters/env/`, `adapters/register.go`.
   - **Acceptance criteria:** Detects removed/added/renamed env keys without echoing secret values.

3. **Support JSON Schema `allOf` / `oneOf` / `anyOf` composition (`help wanted`)**
   - **Scope:** Extend `adapters/jsonschema/jsonschema.go` to flatten `allOf` properties/required fields and collect `oneOf`/`anyOf` type unions.
   - **Files:** `adapters/jsonschema/jsonschema.go`, `adapters/jsonschema/jsonschema_test.go`.

4. **Add `--quiet` and `--no-color` / summary-only CLI flags**
   - **Scope:** Add `--quiet` flag to `internal/cli/root.go` to suppress info-level findings in CI logs.
   - **Files:** `internal/cli/root.go`, `pkg/report/text.go`, `tests/integration/`.

5. **Add GitHub PR comment workflow example (`documentation`, `integration`)**
   - **Scope:** Document how to post `--format markdown` output as a PR comment using `GITHUB_STEP_SUMMARY` or `actions/github-script`.
   - **Files:** `integrations/github-action/README.md`.

## `help wanted` / `enhancement`

6. **CSV header & column schema adapter (`adapters/csv`)**
   - Detect removed, renamed, or reordered required columns in CSV data contracts.

7. **OpenAPI compatibility adapter (`adapters/openapi`)**
   - Compare OpenAPI 3.x path/method/schema contracts (evaluating native parsing or `oasdiff` integration).

8. **Python (`packages/python`) and npm (`packages/npm`) binary wrapper packages**
   - Publish thin cross-platform CLI wrappers to PyPI and npm after `v0.1.0` release binaries are published.
