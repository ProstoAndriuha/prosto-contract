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

## Write Markdown Report to Job Summary

Use `format: markdown` and redirect the output to `$GITHUB_STEP_SUMMARY` so reviewers can read the contract diff directly on the workflow run summary page:

```yaml
name: Contract Compatibility (Step Summary)
on: [pull_request]

permissions:
  contents: read

jobs:
  contract-check:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - name: Check contract and write summary
        uses: ProstoAndriuha/prosto-contract@v0.1.0
        with:
          old: contracts/baseline/user.schema.json
          new: contracts/current/user.schema.json
          format: markdown
      - name: Append report to step summary
        if: always()
        run: |
          prosto-contract diff \
            --old contracts/baseline/user.schema.json \
            --new contracts/current/user.schema.json \
            --format markdown >> "$GITHUB_STEP_SUMMARY"
```

## Upload SARIF 2.1.0 to GitHub Code Scanning

Use `format: sarif` to generate a SARIF 2.1.0 report and upload it with `github/codeql-action/upload-sarif`:

```yaml
name: Contract Compatibility (SARIF)
on: [pull_request]

permissions:
  contents: read
  security-events: write

jobs:
  contract-check:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - name: Generate SARIF report
        id: contract
        continue-on-error: true
        run: |
          prosto-contract diff \
            --old contracts/baseline/user.schema.json \
            --new contracts/current/user.schema.json \
            --format sarif > contract-results.sarif
      - name: Upload SARIF to Code Scanning
        if: always()
        uses: github/codeql-action/upload-sarif@v3
        with:
          sarif_file: contract-results.sarif
      - name: Fail if breaking changes found
        if: steps.contract.outcome == 'failure'
        run: exit 1
```
