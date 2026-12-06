# Pre-commit Integration

Add `prosto-contract` to `.pre-commit-config.yaml` (ensure `prosto-contract` is installed on `PATH`, e.g. via `go install github.com/ProstoAndriuha/prosto-contract/cmd/prosto-contract@latest`):

```yaml
repos:
  - repo: https://github.com/ProstoAndriuha/prosto-contract
    rev: v0.1.0
    hooks:
      - id: prosto-contract-check
        args:
          - contracts/v1/user.schema.json
          - contracts/v2/user.schema.json
```
