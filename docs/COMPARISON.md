# Comparison with Existing Tools

Before designing ProstoContract, we evaluated established compatibility tools in adjacent ecosystems:

| Tool | Primary Target | Strengths | Gap Addressed by ProstoContract |
| :--- | :--- | :--- | :--- |
| **oasdiff** | OpenAPI 3.x / Swagger specs | Comprehensive REST endpoint, parameter, and response breaking-change detection | Tied to OpenAPI spec structure; not designed for standalone config files, raw JSON samples, or general JSON Schema workflows |
| **Buf (`buf breaking`)** | Protocol Buffers (`.proto`) | Wire-level and package compatibility across gRPC schemas | Specific to `.proto` files and BSR workflows; does not cover JSON, YAML, or JSON Schema contracts |
| **JSON Schema libraries** | JSON Schema payloads | Validate documents against a single schema version | Most tools validate *data against a schema* rather than comparing *schema v1 vs. schema v2* with CI policies and SARIF/Markdown reports |
| **`dotenv-linter` / `.env` linters** | `.env` formatting | Fast syntax and key-order linting | Focus on formatting style rather than cross-version data contract compatibility |

## ProstoContract Advantages

1. **Unified, extensible core:** One Go engine (`pkg/contract`, `pkg/diff`, `pkg/rules`) supports multiple formats via clean `Adapter` implementations.
2. **Explicit Sample vs. Schema semantics:** Prevents false positives/negatives caused by treating example payloads and formal schemas identically.
3. **CI-first outputs & policy:** Built-in Text, JSON, Markdown, and SARIF 2.1.0 outputs plus `.prosto-contract.yaml` policies.
4. **Security-hardened parsing:** Enforces byte, depth, and node caps (neutralizing YAML alias bombs and cyclic `$ref`s) and hashes sample scalar values so secrets are never echoed in logs.
5. **Fast composite GitHub Action:** Downloads prebuilt SHA-256-verified binaries in 1–2 seconds instead of compiling Go on every PR.
