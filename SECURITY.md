# Security Policy

## Supported Versions

| Version | Supported |
| :--- | :--- |
| `v0.1.x` (main) | Yes |

## Security Design & Untrusted Input Hardening

ProstoContract routinely inspects untrusted configuration files, schemas, and payloads in CI pipelines. All built-in adapters enforce:

- **Input size limits** (`--max-bytes`, default `10 MiB`) via `contract.ReadLimited`.
- **Nesting depth limits** (`--max-depth`, default `64`) to prevent stack exhaustion.
- **Node-count limits** (`50,000` nodes) applied during traversal—including YAML alias expansion—to neutralize "billion laughs" alias bombs.
- **Cycle-safe local `$ref` resolution** in `jsonschema`; external network `$ref` fetches are disallowed by default.
- **No raw scalar storage**: concrete sample values are hashed via SHA-256 (`contract.HashScalar`) before diffing so secrets in configuration samples are not leaked in reports.
- **Action input hygiene**: `action.yml` passes all inputs through `env:` rather than interpolating `${{ inputs.* }}` directly into shell scripts, and verifies SHA-256 checksums on downloaded release binaries.

## Reporting a Vulnerability

**Please do not open a public GitHub issue for security vulnerabilities.**

Instead, report vulnerabilities privately via GitHub Security Advisories (`Security` -> `Advisories` -> `Report a vulnerability`) or by emailing `tomaandreiw@gmail.com` with:

- Affected version and component
- Minimal reproduction input or proof-of-concept
- Impact assessment

You will receive an acknowledgment within 72 hours and coordinated disclosure timelines once a fix is verified.
