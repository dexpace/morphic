# OpenAPI matrix witnesses

The rows of [`ir-spec-matrix.md`](../../../docs/ir-spec-matrix.md) that its `openapi` column marks
expressible, each with the specs in this directory that witness it, named by file name without the
extension, or the reason none does yet. A reason names what blocks a spec and what retires it. A
test holds the entries to the column and the names to the directory. Whether a spec exercises the
row it names is for a reviewer to judge: touching a construct on the way to another subject is not
witnessing it.

### `named-objects`

- Witnesses: `named-types`, `component-reuse`, `shared-response-across-status`, `ref-site-docs`

### `inline-anonymous`

- Witnesses: `inline-types`, `component-reuse`, `shared-response-across-status`,
  `inline-hoist-positions`, `inline-annotations`, `inline-residue`

### `inheritance`

- Witnesses: `allof-inheritance`, `discriminator-inheritance`, `discriminator-inline-subtype`,
  `discriminator-transitive`, `discriminated-union-beside-model`, `required-members`,
  `type-array-discriminator`

### `tagged-unions`

- Witnesses: `oneof-discriminated`, `anyof-discriminated`, `discriminator-inheritance`,
  `discriminator-inline-subtype`, `discriminator-default-mapping`, `discriminator-transitive`,
  `discriminator-alias-mapping`, `discriminated-union-beside-model`, `nullable-union-discriminator`,
  `discriminator-aliased-branch`, `discriminated-union-distributed`, `discriminator-inferred`,
  `discriminator-decode-only`

### `untagged-unions`

- Witnesses: `allof-oneof-cooccurrence`, `allof-ref-branch-siblings`, `union-beside-ref`,
  `anyof-untagged`, `union-decorated-branch`, `type-array-numeric`, `union-restated-type`,
  `union-inline-branches`, `allof-union-branch`, `type-array-bounds`

### `intersection`

- Witnesses: `allof-mixins`, `allof-inline-merge`, `allof-required-only`,
  `allof-oneof-cooccurrence`, `allof-inline-residue`, `allof-nested-inline`,
  `allof-ref-branch-siblings`, `allof-boolean-branch`, `allof-narrowing-redeclaration`,
  `allof-redeclared-models`, `allof-redeclared-bounds`, `allof-position-constraints`,
  `allof-refinement`, `codeclared-keywords`, `allof-union-branch`, `allof-entry-infers-array`

### `negation`

- Witnesses: `negation-not`, `kept-ref-landings`

### `enums-string`

- Witnesses: `codeclared-keywords`, `enum-string`, `nullable-enum-31`, `enum-member-identity`,
  `string-const-union`

### `enums-numeric`

- Witnesses: `enum-numeric`, `enum-member-identity`

### `open-enums`

- Witnesses: `extension-promotion`

### `open-unions`

- Witnesses: `extension-promotion`

### `custom-scalars`

- Witnesses: `scalar-format`

### `encoding-hints`

- Witnesses: `encoding-byte`, `content-vocabulary`, `http-date-inference`

### `wire-name-distinct`

- Witnesses: `neutral-naming`, `empty-names`

### `optionality-vs-nullability`

- Witnesses: `nullable-union-discriminator`, `nullability-four-states`, `nullable-30`,
  `nullable-31-ref`, `nullable-enum-31`, `nullability-conjunction`, `null-only-union`,
  `nullable-keyword-30`, `nullable-keyword-31`, `enum-null-member`, `null-alone`

### `defaults`

- Witnesses: `defaults`, `yaml-timestamp-scalars`, `numeric-precision`, `param-ref-inheritance`,
  `ref-chain-annotations`

### `constraints`

- Witnesses: `constraints`, `numeric-precision`, `ref-chain-conjunction`, `ref-collection-bounds`,
  `reference-bounds`, `type-array-bounds`, `enum-bounds`

### `visibility`

- Witnesses: `readonly-writeonly`, `ref-use-bound-keywords`

### `redaction`

- Witnesses: `secret-format`, `extension-redaction`, `secret-inference`, `carried-keys`

### `recursive-types`

- Witnesses: `recursive`

### `maps`

- Witnesses: `maps`, `required-members`

### `tuples`

- Witnesses: `tuples-prefixitems`

### `tuple-rest`

- Witnesses: `tuples-prefixitems`

### `literal-types`

- Witnesses: `codeclared-keywords`, `yaml-timestamp-scalars`, `numeric-precision`, `literal-const`

### `operation-grouping`

- Witnesses: `tags-grouping`, `group-identity`, `tags-grouping-32`, `path-prefix-query`

### `http-binding`

- Witnesses: `param-identity`, `http-binding`, `path-item-operations`, `path-key-fragments`

### `exclusive-parameters`

- Witnesses: `param-choices`

### `param-styles`

- Witnesses: `param-styles`, `param-style-matrix`

### `multi-content`

- Witnesses: `multi-content`, `param-content-fields`

### `multipart-encoding`

- Witnesses: `multipart-encoding`, `media-type-spelling`, `nested-encoding-32`, `file-media`,
  `file-items-32`, `encoding-unkeyed`, `encoding-union-branches`, `encoding-outside-form`,
  `multipart-defaults-30`, `multipart-defaults-31`, `multipart-defaults-32`, `catch-all-encoding`

### `per-status-errors`

- Witnesses: `per-status-errors`, `default-response`

### `streaming-server`

- Witnesses: `sequential-media`, `streaming-media-30`, `streaming-media-31`, `stream-terminator`

### `streaming-client`

- Witnesses: `streaming-media-31`

### `events-channels`

- Witnesses: `webhooks`

### `callbacks`

- Witnesses: `callbacks`

### `operation-links`

- Witnesses: `response-links`, `body-alias`

### `pagination`

- Witnesses: `extension-pagination`, `pagination-inferred`, `body-alias`, `pagination-flag`,
  `pagination-body`, `pagination-links`, `extension-pagination-root`

### `long-running-operations`

- Uncovered: OpenAPI states it only through vendor extensions, so a spec for this row would assert
  what extensions-x already asserts — that x-* survives. ir.LongRunning models the capability; the
  missing half is a pass reading those extensions into it, and this retires when one lands

### `idempotency`

- Witnesses: `idempotency-inference`

### `auth-schemes`

- Witnesses: `security-schemes`, `oauth-flow-fields`

### `per-op-auth`

- Witnesses: `security-or-and`, `security-root-empty`, `security-unresolved`, `security-states`,
  `security-root-absent`, `security-root-optional`

### `servers`

- Witnesses: `servers-variables`

### `per-op-servers`

- Witnesses: `webhooks`, `callbacks`, `path-item-ref-siblings`, `yaml-merge-keys`

### `deprecation`

- Witnesses: `param-ref-inheritance`, `deprecation`, `extension-promotion`, `extension-stability`,
  `replacement-inference`

### `stability`

- Witnesses: `extension-stability`, `carried-keys`

### `examples`

- Witnesses: `examples`, `examples-32`, `parameter-serialized-examples`

### `docs-summary-description`

- Witnesses: `param-ref-inheritance`, `path-item-docs`, `docs-summary-desc`, `request-body-docs`,
  `ref-site-docs`, `response-summary-32`, `ref-chain-annotations`

### `vendor-extensions`

- Witnesses: `extensions-x`, `inline-annotations`, `carried-keys`, `ref-beside-keys`

### `positional-encoding`

- Witnesses: `tuples-prefixitems`

### `server-initiated-messages`

- Witnesses: `webhooks`
