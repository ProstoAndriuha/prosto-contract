# GitHub Action Integration

Use the composite `ProstoAndriuha/prosto-contract` Action in any workflow to check contracts in seconds using prebuilt, SHA256-verified binaries:

```yaml
name: Contract Compatibility
on: [pull_request]

permissions:
  contents: read

jobs:
  contract-check:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: ProstoAndriuha/prosto-contract@v0.1.0
        with:
          old: contracts/baseline/user.schema.json
          new: contracts/current/user.schema.json
          format: markdown
```
