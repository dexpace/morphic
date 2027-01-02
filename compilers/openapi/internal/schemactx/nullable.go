// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schemactx

import "github.com/dexpace/morphic/ir"

// NullableInferenceHeuristic is the name ir.TypeRef.Inferred carries on a
// reference whose null the nullable-inference policy read in where the document's
// version does not. It is a constant for the reason StreamingInferenceHeuristic
// is: an auditor greps for it.
const NullableInferenceHeuristic ir.Inferred = "nullable-inference"

// NullableInference is the nullable-inference policy: whether a null a schema
// spells widens what it is written on rather than conjoining with it, so that
// `nullable: true` admits null for its whole schema wherever it is written, and
// keywords beside a $ref that admit null admit it for the whole reference.
//
// It is a policy because the wider reading guesses at intent (architecture
// principle 6): OpenAPI 3.0 makes `nullable` a member of the `type` beside it,
// 3.1 removed it, and JSON Schema conjoins a $ref with its siblings, yet
// documents written to 3.0.0's wording, or carried to 3.1, mean null is sent.
type NullableInference struct {
	// Disabled turns the wider reading off: a null then admits only what the
	// document's version says it does, and `nullable` in a schema read as JSON
	// Schema 2020-12 is a keyword that dialect does not define.
	Disabled bool `json:"disabled,omitzero"`
}

// Enabled reports whether the policy is on, so that a null a schema spells
// widens what it is written on.
func (p NullableInference) Enabled() bool { return !p.Disabled }
