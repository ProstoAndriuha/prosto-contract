# ProstoContract Specification

## 1. Sample vs. Schema Separation

ProstoContract distinguishes two contract kinds:

- **`sample`** (`json`, `yaml`, `toml`, `csv`, `env`): Concrete payload, config, or tabular instances. Type changes (even `integer` -> `number`) are treated as breaking because sample consumers may deserialize exact scalar types. In JSON, YAML, and `.env`, missing sibling properties with identical types and matching value hashes or similar names trigger `PC003` (`possible rename`).
- **`schema`** (`jsonschema`, `sql`, `graphql`, `proto`): Formal validation contracts. Widening (`integer` -> `number`, or adding an allowed union type) is backward-compatible, whereas tightening constraints (`required`, `minLength`, `maxLength`, `minimum`, `maximum`, `enum`, `additionalProperties: false`, removing `nullable`) is breaking.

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

## 7. SQL DDL Schema Contracts

The `sql` adapter reads `.sql` files and treats each `CREATE TABLE` statement as an object whose properties are the table's columns. Other statements are skipped, except the `ALTER TABLE ... ALTER [COLUMN] ...` forms that set or drop a default, add an identity, or set or drop `NOT NULL`, which `pg_dump` writes after the tables. `CREATE TABLE ... AS SELECT` and `PARTITION OF` tables have no column list and are skipped. A file without any `CREATE TABLE` statement fails with exit code `2`.

Comments, string literals, `"quoted"`, `` `quoted` `` and `[quoted]` identifiers, and PostgreSQL dollar-quoted bodies are read as single tokens. Unquoted names are folded to lower case and quoted names are kept as written. A schema-qualified name such as `public.users` is kept with its dot.

Columns map to types as follows:

| SQL type | Contract |
| :--- | :--- |
| `smallint`, `integer`, `bigint`, `serial` and their aliases, with `UNSIGNED` | `integer` with the type's `minimum` and `maximum` |
| `numeric(p, s)`, `decimal(p, s)` | `number` with `exclusiveMinimum` and `exclusiveMaximum` of ±10^(p−s) |
| `real`, `float`, `double precision`, `money` | `number` |
| `boolean` | `boolean` |
| `char(n)`, `varchar(n)` and their aliases | `string` with `maxLength` n (`char` without a length is 1) |
| `text` and its aliases | `string` |
| `uuid`, `date`, `time`, `timestamp`, `interval`, binary and network types | `string` with a `format` |
| `enum('a', 'b')` | `string` with `enum` |
| `json`, `jsonb` | `any` |
| `T[]`, `T ARRAY` | `array` of `T`, one level per dimension |
| other types | `any` with the type name as `format` |

A column is nullable unless it is `NOT NULL`, a `PRIMARY KEY` column, or a `serial` column. A non-nullable column is required unless it has a `DEFAULT`, is generated, or is an identity, `AUTO_INCREMENT` or `serial` column, because only required columns make an `INSERT` that leaves them out fail.

SQL checks therefore report a dropped table or column (`PC002`), a narrowed length or numeric range (`PC007`), an incompatible type change (`PC001`), a column that became `NOT NULL` (`PC013`), and a new or existing column that an `INSERT` must now supply (`PC005`). New tables and columns are informational (`PC004`). A column renamed to a similar name can be reported as a possible rename (`PC003`). Column order, indexes, foreign keys and `CHECK` constraints are not compared.

The root, each table, each column and each array level count toward `MaxNodes`. Tables are at depth 2 and columns at depth 3.

## 8. GraphQL SDL Schema Contracts

The `graphql` adapter reads `.graphql`, `.graphqls` and `.gql` schema files. Each named type becomes an object under the root, and `extend` definitions add to the type they extend. `schema` and `directive` definitions are skipped. A file without any type definition, or one that holds operations such as `query { ... }`, fails with exit code `2`.

| GraphQL | Contract |
| :--- | :--- |
| `type`, `interface`, `input` | `object` with `format` set to the kind; fields are its properties |
| field argument `arg` of field `f` | property `f(arg)` of the field's type |
| `enum` | `string` with its values as `enum` |
| `union` | `object` with its member types as `enum` |
| `scalar` | `any` with `format` `scalar` |
| `Int`, `Float`, `String`, `Boolean` | `integer`, `number`, `string`, `boolean` |
| `ID` | `string` with `format` `ID` |
| any other named type | the named type's contract type, with the type name as `format` |
| `[T]` | `array` of `T` |

Arguments and input fields are nullable unless their type ends in `!`, and they are required when it does and they have no default value. Output fields record no nullability: making an output field non-null is safe for clients while the engine treats removed nullability as breaking, so neither direction is reported for output fields.

GraphQL checks therefore report a removed type, field, argument, input field or enum value (`PC002`, `PC009`), a changed field or argument type (`PC001`, or `PC007` when the named type changes), a new argument or input field that callers must send (`PC005`), and an argument or input field that became non-null (`PC013`). New types, fields and optional arguments are informational (`PC004`), and `@deprecated` fields and arguments raise `PC015`. Implemented interfaces, directives on types and descriptions are not compared.

The root, each type, each field and argument, and each list level count toward `MaxNodes`. Types are at depth 2 and fields and arguments at depth 3.

## 9. Protobuf Schema Contracts

The `proto` adapter reads `.proto` files written for `proto2`, `proto3` or editions. Messages, enums and services become properties of the root keyed by their fully qualified name, such as `/shop.v1.Order` or `/shop.v1.Order.Line` for a nested message. Imports are not followed, so a type from another file keeps the name it is written with. Options other than `deprecated`, `extend` blocks and extension ranges are read and skipped. A file without any message, enum or service fails with exit code `2`, and so does a file that protoc would reject because a message uses a field number or name twice or uses a reserved number or name.

Each field is a property of its message keyed by its name. Its `format` records the field number, the wire encoding and the oneof, for example `field 2, varint` or `field 9, message shop.v1.Address, oneof contact`:

| Protobuf type | Contract type | Wire encoding |
| :--- | :--- | :--- |
| `int32`, `int64`, `uint32`, `uint64` | `integer` | `varint` |
| `bool` | `boolean` | `varint` |
| `sint32`, `sint64` | `integer` | `zigzag varint` |
| `fixed32`, `sfixed32` / `fixed64`, `sfixed64` | `integer` | `fixed32` / `fixed64` |
| `float` / `double` | `number` | `float` / `double` |
| `string`, `bytes` | `string` | `length-delimited` |
| enum | `string` | `enum` and its name |
| message, proto2 group | `object` | `message` or `group` and its name |
| `map<K, V>` | `object` | `map<K, V>` with the encodings of both |
| type from another file | `any` (`object` for `google.protobuf.*`) | `type` and its name |

`repeated` fields are arrays of their element type. proto2 `required` fields are required properties. A reserved field name becomes a property of type `any`, so a field that is deleted and whose name is reserved is not reported. Enums are `string` nodes whose `enum` values are `NAME = number`. Each RPC method is a property of its service with the format `rpc (Request) returns (stream Response)`.

Protobuf checks therefore report a removed field, message, enum or RPC method (`PC002`), a field whose number, wire encoding or oneof changed and an RPC whose request, response or streaming changed (`PC007`), a field whose contract type changed, such as singular to `repeated` or a number to a message (`PC001`), a removed or renumbered enum value (`PC009`), a new proto2 `required` field (`PC005`) and a new `deprecated` option (`PC015`). Types with the same wire encoding, such as `int32` and `int64` or `string` and `bytes`, can replace each other without a finding. A reused field number shows up as the removal of the old field. Renaming a field or an RPC method is reported as a removal and an addition, or as a possible rename (`PC003`) when the names are similar, because the JSON mapping and generated code use the names. New fields, messages, enums, values and methods are informational (`PC004`, `PC010`).

The root, each message, enum and service, each field, reserved name and method, and each array level count toward `MaxNodes`. Definitions are at depth 2 and fields at depth 3. Each nested message, enum, oneof or option value adds one level of nesting, which `MaxDepth` also limits. Comments aside, a file may hold at most 16 tokens per allowed node plus 64, so the parser stops early on input that could never fit the node budget.
