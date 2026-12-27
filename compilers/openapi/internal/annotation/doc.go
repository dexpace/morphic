// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package annotation reads documentation-adjacent schema and use-site facts:
// titles, descriptions, deprecation, redaction, lifecycle visibility, XML
// hints, extensions, examples, and value constraints.
//
// SchemaPositionAnnotationSources and Owner decide once whether a
// $ref-adjacent fact belongs to the referent or the use site, delegating
// verbatim preservation to package unmodeled.
package annotation
