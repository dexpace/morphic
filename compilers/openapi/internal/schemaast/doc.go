// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package schemaast normalizes each schema position into one value: the schema
// object there, every written key placed in its specrules.Slot, typed slot
// values, and flattened inline allOf entries
// (docs/compilers/openapi.md#allof-classification). SchemaCache reads each
// parsed schema object once and remembers the resulting NormalizedSchema.
//
// model.go is the one file that reads the parser library's schema type: the
// rest of the package, and every reader of a NormalizedSchema, sees what the
// parser read only through the values it holds.
package schemaast
