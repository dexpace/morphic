// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package annotation reads documentation-adjacent schema and carrier facts
// (descriptions, deprecation, redaction, visibility, XML hints, extensions),
// validation-only keywords, and verbatim Unmodeled entries.
//
// SchemaPositionAnnotationSources and Home decide once whether a $ref-adjacent
// fact belongs to the referent or the reference site. RawFromNode and
// RenderDroppingExtensions convert YAML nodes to canonical JSON; PendingKeeps
// settles multi-conjunct verbatim keeps into a pure SettlementPlan using
// CanonicalRendering for member-order-independent comparison.
package annotation
