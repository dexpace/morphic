// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package unmodeled preserves OpenAPI and JSON Schema constructs that do not
// lower into dedicated IR fields: canonical YAML-to-JSON rendering, validation-only
// and unknown keyword preservation, reference-key detection, and multi-conjunct
// resolution through UnmodeledCollector into a pure ResolutionPlan.
package unmodeled
