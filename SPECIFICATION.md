# ProstoContract Specification

## 1. Sample vs. Schema Separation

ProstoContract distinguishes two contract kinds:

- **`sample`** (`json`, `yaml`, `csv`, `env`): Concrete payload, config, or tabular instances. Type changes (even `integer` -> `number`) are treated as breaking because sample consumers may deserialize exact scalar types. In JSON, YAML, and `.env`, missing sibling properties with identical types and matching value hashes or similar names trigger `PC003` (`possible rename`).
- **`schema`** (`jsonschema`): Formal validation contracts. Widening (`integer` -> `number`, or adding an allowed union type) is backward-compatible, whereas tightening constraints (`required`, `minLength`, `maxLength`, `minimum`, `maximum`, `enum`, `additionalProperties: false`, removing `nullable`) is breaking.

Comparing a `sample` file directly against a `schema` file is rejected with exit code `2`.

### Environment files

The `env` adapter recognizes files ending in `.env` and templates named `.env.example`. Use `--adapter env` for other filenames.
Each line defines one `KEY=VALUE` pair with an optional `export` prefix. Keys match `[A-Za-z_][A-Za-z0-9_]*`. The last assignment to a key wins.
Blank lines and `#` comments are ignored. In unquoted values, whitespace before `#` starts a comment. Single quotes preserve literal text and double quotes support escaped quotes, backslashes, newlines, carriage returns, and tabs.
Values are strings, including empty values. The adapter hashes them for rename detection without expanding variables or storing the original values in the document.

## 2. Exit Codes

| Exit Code | Meaning |
| :---: | :--- |
| `0` | Compatible (no findings meeting `fail_on` threshold) |
| `1` | Compatibility check failed (breaking findings detected) |
| `2` | Usage error, I/O error, parse/limit failure, invalid policy, or sample/schema mismatch |

## 3. Built-in Rules (`PC001`–`PC016`)

| Rule ID | Default Severity | Description |
| :--- | :---: | :--- |
| `PC001` | `error` | Value or schema type changed incompatibly |
| `PC002` | `error` | Existing property was removed |
| `PC003` | `warning` | Removed property appears renamed to a sibling property |
| `PC004` | `info` | New property was added |
| `PC005` | `error` | Required property added in schema |
| `PC006` | `info` | Property is no longer required in schema |
| `PC007` | `error` | Schema validation constraint became stricter |
| `PC008` | `info` | Schema validation constraint became more permissive |
| `PC009` | `error` | Allowed enum value was removed |
| `PC010` | `info` | New allowed enum value was added |
| `PC011` | `error` | `additionalProperties` restricted to `false` |
| `PC012` | `info` | `additionalProperties` relaxed to `true` |
| `PC013` | `error` | Nullable field no longer permits `null` |
| `PC014` | `error` | Array item type or schema changed incompatibly |
| `PC015` | `warning` | Field or schema node marked as deprecated |
| `PC016` | `error` | Existing CSV columns changed relative order |

## 4. Policy Modes

- **`backward` (default):** Errors fail; warnings (`PC003`, `PC015`) do not fail unless `fail_on: warning`.
- **`strict`:** Upgrades warnings to errors.
- **`lenient`:** Downgrades `PC007` and `PC011` from `error` to `warning`.

## 5. JSON Schema Composition (`allOf`, `oneOf`, `anyOf`)

- **`allOf`:** Sub-schemas are merged conjunctively—properties are combined recursively, `required` sets are unioned, `additionalProperties: false` takes precedence, and validation bounds pick the stricter constraint.
- **`oneOf` / `anyOf`:** Branch types are normalized into sorted union `Types`, `{"type": "null"}` branches mark the node `Nullable`, single non-null branches preserve their properties and constraints alongside nullability, and multi-branch object unions merge properties while intersecting universally required fields.

## 6. CSV Sample Contracts

The CSV adapter reads UTF-8 comma-delimited files with a header, supports quoted fields and an optional BOM, and requires each row to have the header's field count. Header names are matched exactly and must be nonblank and unique.

Type inference treats whitespace-only cells as blank, recognizes `true` and `false` as booleans, and recognizes decimal integers and numbers. Leading-zero integer identifiers stay strings. A mix of integers and numbers infers number. Other mixed types infer string. Columns with no nonblank samples have an unknown type, including when compared with a JSON or YAML sample. Only the header names and inferred types are retained.

CSV checks report a removed column (`PC002`), added column (`PC004`), changed inferred type (`PC001`), or different relative order of shared columns (`PC016`). A rename is reported as a removal and an addition.

The root, each header column and each visited data cell count toward `MaxNodes`. The adapter checks this budget and rejects rows wider than the header before allocating parsed fields. Over-limit input fails with exit code `2`.
