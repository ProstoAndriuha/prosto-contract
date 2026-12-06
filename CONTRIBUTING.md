# Contributing to ProstoContract

Thank you for your interest in contributing! ProstoContract is designed around a small, stable core (`pkg/`) and independent extensions (`adapters/`, `pkg/rules/`, `pkg/report/`) so you can contribute a new format adapter, rule, or integration without having to master the whole repository.

## Development Setup

1. Install **Go 1.24+** (developed on Go 1.27.4).
2. Fork and clone the repository:
   ```bash
   git clone https://github.com/ProstoAndriuha/prosto-contract.git
   cd prosto-contract
   ```
3. Run the verification suite:
   ```bash
   make vet
   make test
   ```

## Adding a Format Adapter (`good first issue` / `help wanted`)

1. Create a new package under `adapters/<format>/`.
2. Implement `contract.Adapter` from `pkg/contract/adapter.go`:
   - `Name() string`
   - `Kind() contract.Kind` (`contract.KindSample` or `contract.KindSchema`)
   - `Extensions() []string`
   - `Parse(r io.Reader, limits contract.ParseLimits) (*contract.Document, error)`
3. Always enforce `contract.ReadLimited(r, limits.MaxBytes)`, `limits.MaxDepth`, and `limits.MaxNodes`.
4. Never retain raw secret scalar values in `contract.Node`; use `contract.HashScalar` for sample values.
5. Register the adapter in `adapters/register.go`.
6. Add unit tests, resource-limit tests, and a `Fuzz*` test in `adapters/<format>/`.

## Adding a Compatibility Rule

1. Define a new `ChangeType` in `pkg/diff/diff.go` if needed and emit it in deterministic key order.
2. Add the rule metadata (`PCxxx`) in `pkg/rules/rules.go` (`catalog` + `mapChangeToRule`).
3. Add unit tests in `pkg/diff/` and `pkg/rules/` and update `SPECIFICATION.md`.

## Pull Request Guidelines

- Link your PR to an existing issue (`Closes #...`).
- Keep commits focused and logical.
- Ensure `go vet ./...` and `go test -race ./...` pass.
- Do not add unnecessary external dependencies without discussing in an issue first.

By contributing, you agree to abide by our [Code of Conduct](CODE_OF_CONDUCT.md) and license your contributions under the [Apache 2.0 License](LICENSE).
