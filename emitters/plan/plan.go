// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
)

const (
	// codeUnencodable reports a document that has no canonical JSON, so no
	// digest for the plan's version to hash.
	codeUnencodable = "emitters/plan/unencodable"
	// codePolicyInvalid reports a policy entry the plan cannot read, which it
	// plans as if left out (docs/emitters/plan/policy.md#the-policy-is-data).
	codePolicyInvalid = "emitters/plan/policy-invalid"
	// codeUnarrangedValue reports a parameter binding holding a value no
	// style arranges, whose input is its caller's text
	// (docs/emitters/refine/text.md#a-value-no-style-arranges).
	codeUnarrangedValue = "emitters/plan/unarranged-value"
)

// Plan is what [Build] derives from one document under one policy
// (docs/emitters/plan/overview.md). Every entity map is keyed by one of the
// document's stable IDs; an Inferred map is keyed by the path of the field it
// marks. A plan points into the document it was built from and copies none of
// it but the bounds and encodings a scalar chain merges, so it describes that
// document as it was. It is safe for concurrent reads: nothing writes one once
// Build returns.
type Plan struct {
	// Ops holds one entry for each operation [ir.ForEachOperation] reaches,
	// keyed by its ID; of two sharing an ID, the first.
	Ops map[ir.OperationID]OpPlan `json:"ops,omitempty"`
	// Types holds one entry for each type of the document's registry.
	Types map[ir.TypeID]TypePlan `json:"types,omitempty"`
	// Policy is the policy Build ran under.
	Policy Policy `json:"policy"`
	// Version hashes the document and the policy the plan was built from
	// (docs/emitters/plan/overview.md#the-plans-version): two plans share one
	// exactly when both were built from one document, its sources and
	// diagnostics aside, under one policy. It is empty for a document that
	// does not encode.
	Version string `json:"version,omitempty"`
}

// MarshalJSONTo encodes the Plan under [ir.CanonicalOptions], whatever options
// the caller passed, though a marshaler the caller registers for Plan runs in
// its place. Only whitespace, such as indentation, stays the caller's.
func (p *Plan) MarshalJSONTo(encoder *jsontext.Encoder) error {
	type alias Plan
	return json.MarshalEncode(encoder, (*alias)(p), ir.CanonicalOptions())
}

// UnmarshalJSONFrom decodes a Plan strictly, refusing an unknown member, a
// duplicate name or a string that is not UTF-8. Once it runs, those refusals
// do not depend on the caller's options, because the plan is decoded again
// here under strict options; an unmarshaler the caller registers for Plan runs
// in its place. The plan is read alone: a member it leaves out is zero
// whatever p held, and a refused one leaves p as it was.
func (p *Plan) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	raw, err := decoder.ReadValue()
	if err != nil {
		return err
	}
	type alias Plan
	held := *p
	*p = Plan{}
	if err = json.Unmarshal(raw, (*alias)(p), json.RejectUnknownMembers(true)); err != nil {
		*p = held
		return namedPlan(err, reflect.TypeFor[alias]())
	}
	return nil
}

// namedPlan rewrites a SemanticError raised on internal, the alias
// UnmarshalJSONFrom decodes through, to name Plan so a caller reads plan.Plan
// rather than an unexported type it cannot spell.
func namedPlan(err error, internal reflect.Type) error {
	if semanticErr, ok := errors.AsType[*json.SemanticError](err); ok && semanticErr.GoType == internal {
		semanticErr.GoType = reflect.TypeFor[Plan]()
	}
	return err
}

// Build derives the plan of doc under policy. It is pure: it writes neither
// input, and one document under one policy builds one plan. A nil doc plans as
// an empty one. Findings are coded emitters/plan/…, leaving doc's diagnostics
// untouched. An unreadable ContentRanking entry is left out, reported as
// emitters/plan/policy-invalid; the plan copies the ranking's UTF-8 entries.
// An unencodable doc reports emitters/plan/unencodable with Version empty and
// Ops and Types still planned.
//
// The second parameter carries doc's derived facts. No field built so far reads
// them; the shapes a document exercises a type in and the groups reaching it
// will.
func Build(doc *ir.Document, _ *irfacts.DocumentFacts, policy Policy) (*Plan, []ir.Diagnostic) {
	if doc == nil {
		doc = &ir.Document{}
	}
	ranking, held, rankingFindings := readRanking(policy.ContentRanking)
	policy.ContentRanking = held
	types, diags := typePlans(doc.Types, policy)
	diags = append(diags, rankingFindings...)
	ops, bindingFindings := operationPlans(doc, types, policy, ranking)
	diags = append(diags, bindingFindings...)
	built := &Plan{Ops: ops, Types: types, Policy: policy}

	version, err := versionOf(doc, policy)
	if err != nil {
		return built, append(diags, ir.NewDiagnostic(ir.SeverityError, codeUnencodable,
			fmt.Sprintf("the document has no canonical JSON, so its plan has no version: %v", err),
			ir.Provenance{Source: ir.NoSource}))
	}
	built.Version = version
	return built, diags
}
