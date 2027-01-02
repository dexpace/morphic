// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/value"
	"github.com/dexpace/morphic/ir"
)

// nullabilityState is what a schema says of null under one reading
// (docs/compilers/openapi.md#nullable). The admitting answers are ordered, so
// the one holding more of the null is the greater.
type nullabilityState uint8

const (
	// nullUnconstrained is the zero value: a schema saying nothing of null, which forbids nothing.
	nullUnconstrained nullabilityState = iota
	// nullForbidden is a schema null is no value of.
	nullForbidden
	// nullAdmittedByVariants is a schema admitting null that only a variant
	// of its union holds, as a branch naming a nullable schema does.
	nullAdmittedByVariants
	// nullAdmittedByReference is a schema admitting null the reference naming
	// it holds.
	nullAdmittedByReference
)

// admits reports whether v admits null, wherever the IR holds it.
func (v nullabilityState) admits() bool {
	return v == nullAdmittedByReference || v == nullAdmittedByVariants
}

// conjoinNullAnswers is what two conjuncts say of null together: a forbidding
// one decides, else the one holding more of it.
func conjoinNullAnswers(a, b nullabilityState) nullabilityState {
	if a == nullForbidden || b == nullForbidden {
		return nullForbidden
	}
	return max(a, b)
}

// nullAnswerReadings is a schema's answer as its document's version defines its
// keywords (asDeclared), as the nullable-inference policy reads them
// (underInference), which admits wherever asDeclared does, and as the policy's
// lowering holds the declared one (asLowered): a union it collapses to the
// reference to its one non-null branch holds that branch's null there.
type nullAnswerReadings struct {
	asDeclared, underInference, asLowered nullabilityState
}

// nullAnswerLookup returns the settled null answers of a normalized schema.
type nullAnswerLookup func(*schemaast.NormalizedSchema) nullAnswerReadings

// nullAnswerReadingsAlike is the reading of what reads the same under both
// policies.
func nullAnswerReadingsAlike(answer nullabilityState) nullAnswerReadings {
	return nullAnswerReadings{asDeclared: answer, underInference: answer, asLowered: answer}
}

// conjoin is r and other read as conjuncts, each reading on its own.
func (r nullAnswerReadings) conjoin(other nullAnswerReadings) nullAnswerReadings {
	return nullAnswerReadings{asDeclared: conjoinNullAnswers(r.asDeclared, other.asDeclared), underInference: conjoinNullAnswers(r.underInference, other.underInference),
		asLowered: conjoinNullAnswers(r.asLowered, other.asLowered)}
}

// selected is the answer of the reading loweringContext's policy selects:
// underInference while it is on, asDeclared once it is off.
func (r nullAnswerReadings) selected(loweringContext schemactx.Context) nullabilityState {
	if loweringContext.NullableInference.Enabled() {
		return r.underInference
	}
	return r.asDeclared
}

// admits reports whether the reference naming the schema holds a null as
// loweringContext's policy reads it.
func (r nullAnswerReadings) admits(loweringContext schemactx.Context) bool {
	return r.selected(loweringContext) == nullAdmittedByReference
}

// mayAdmit reports whether the schema admits null as loweringContext's policy
// reads it, wherever the IR holds it, a variant of its union included.
func (r nullAnswerReadings) mayAdmit(loweringContext schemactx.Context) bool {
	return r.selected(loweringContext).admits()
}

// forbids reports whether the reading loweringContext's policy selects keeps
// null out.
func (r nullAnswerReadings) forbids(loweringContext schemactx.Context) bool {
	return r.selected(loweringContext) == nullForbidden
}

// ref returns a reference to target that holds a null as loweringContext's
// policy reads it (nullRef).
func (r nullAnswerReadings) ref(loweringContext schemactx.Context, target ir.TypeID) ir.TypeRef {
	return nullRef(loweringContext, target, r.declaredOnReference(loweringContext), r.underInference == nullAdmittedByReference)
}

// declaredOnReference reports whether the reference naming the schema holds a
// declared null, as the policy's lowering places it while the policy is on
// (asLowered), so only a null the policy alone reads in marks it inferred.
func (r nullAnswerReadings) declaredOnReference(loweringContext schemactx.Context) bool {
	if loweringContext.NullableInference.Enabled() {
		return r.asLowered == nullAdmittedByReference
	}
	return r.asDeclared == nullAdmittedByReference
}

// nullRef returns a reference to target that admits null where the reading
// loweringContext's policy selects does: lenient while it is on, declared once
// it is off. Where only lenient admits null, the reference names the policy's
// heuristic in Inferred, so the declared bit is still Nullable with Inferred
// empty.
func nullRef(loweringContext schemactx.Context, target ir.TypeID, declared, lenient bool) ir.TypeRef {
	if !loweringContext.NullableInference.Enabled() {
		return ir.TypeRef{Target: target, Nullable: declared}
	}
	out := ir.TypeRef{Target: target, Nullable: lenient}
	if lenient && !declared {
		out.Inferred = schemactx.NullableInferenceHeuristic
	}
	return out
}

// schemaAdmitsNull reports whether the reference naming schema holds a null as
// loweringContext's policy reads it. Every site computing a Nullable bit reads
// it so (nullAnswerReadingsOf), and none disagrees about one schema. It reports
// nothing; a position takes its own bit from schemaNullRef.
func schemaAdmitsNull(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	return nullAnswerReadingsOf(loweringContext, loweringContext.Statements().Read(schema)).admits(loweringContext)
}

// schemaNullRef returns a reference to target from schema, written at
// pointer, carrying what schema says about null, and reports each null the
// policy reads in where schema writes it (nullFindings).
func schemaNullRef(loweringContext schemactx.Context, target ir.TypeID, schema *schemaast.Schema, pointer jsontext.Pointer) (ir.TypeRef, []ir.Diagnostic) {
	return refNullRef(loweringContext, target, loweringContext.Statements().Read(schema), pointer)
}

// refNullRef is schemaNullRef for the statement schemaStatement, a $ref usage
// among them, written at pointer.
func refNullRef(loweringContext schemactx.Context, target ir.TypeID, schemaStatement *schemaast.NormalizedSchema, pointer jsontext.Pointer) (ir.TypeRef, []ir.Diagnostic) {
	ref := nullAnswerReadingsOf(loweringContext, schemaStatement).ref(loweringContext, target)
	return ref, append(nullFindings(loweringContext, schemaStatement, pointer), nullBoundFindings(loweringContext, schemaStatement, pointer)...)
}

// nullBoundFindings is the error schemaStatement draws where its cycle's
// fixpoint passed fixpointReadLimit or its union reading was asked inside
// another's (settleUnionNull): neither can happen, so its null is the
// compiler's fault, not the source's.
func nullBoundFindings(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema, pointer jsontext.Pointer) []ir.Diagnostic {
	store := nullAnswerMemoOf(loweringContext)
	switch {
	case store.overran[schemaStatement]:
		return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityError, diag.InternalInvariant, pointer,
			"internal: the null this schema admits was read past the bound its cycle's fixpoint is held to, which no cycle reaches")}
	case store.askedDuringUnionReading[schemaStatement]:
		return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityError, diag.InternalInvariant, pointer,
			"internal: the null this schema admits was read inside another schema's union reading, which reads no schema unsettled")}
	default:
		return nil
	}
}

// definesNullableIn reports whether the dialect the schemas of document doc
// are read in defines the nullable keyword.
func definesNullableIn(loweringContext schemactx.Context, doc reftable.DocID) bool {
	return loweringContext.Rules().DocumentDefaultRules(doc).Defines("nullable")
}

// definesNullableFor reports whether the dialect of the document the bindings
// place schema in, else loweringContext's own, defines nullable.
func definesNullableFor(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	at, ok := siteOf(schema)
	if !ok {
		return loweringContext.SchemaRules().Defines("nullable")
	}
	return definesNullableIn(loweringContext, at.Doc)
}

// typedNull is what schema's type, const and enum say of null under each
// reading. Only the declared reading adds a `nullable: true` to the type
// (declaredTypeAnswer): the policy's widening is read apart (ownNull).
func typedNull(loweringContext schemactx.Context, schema *schemaast.Schema) nullAnswerReadings {
	constant, enum := constNullAnswer(schema), enumNullAnswer(schema)
	declared := foldNullAnswers(declaredTypeAnswer(schema, definesNullableFor(loweringContext, schema)), constant, enum)
	return nullAnswerReadings{asDeclared: declared, underInference: foldNullAnswers(typeNullAnswer(schema), constant, enum), asLowered: declared}
}

// declaredTypeAnswer is typeNullAnswer as a dialect defining nullable where
// nullable says reads a `nullable: true` beside the type. Where it defines the
// keyword, as 3.0 does, it adds null to a type written in the same Schema
// Object, beside a $ref as anywhere, as `type: [T, "null"]` spells it from 3.1,
// so the result then conjoins like any type. Where it does not, nullable says
// nothing.
func declaredTypeAnswer(schema *schemaast.Schema, nullable bool) nullabilityState {
	answer := typeNullAnswer(schema)
	if answer == nullForbidden && nullable && nullableTrue(schema) {
		return nullAdmittedByReference
	}
	return answer
}

// foldNullAnswers conjoins keyword answers (conjoinNullAnswers): a schema no
// keyword speaks for says nothing, which is not the same answer as forbidding,
// since a conjunct saying nothing must not veto a sibling that admits.
func foldNullAnswers(answers ...nullabilityState) nullabilityState {
	out := nullUnconstrained
	for _, answer := range answers {
		out = conjoinNullAnswers(out, answer)
	}
	return out
}

// typeNullAnswer reads the `type` keyword. A schema writing none constrains no
// instance kind at all, so it says nothing rather than forbidding.
func typeNullAnswer(schema *schemaast.Schema) nullabilityState {
	if !writesType(schema) {
		return nullUnconstrained
	}
	if slices.Contains(schema.Types(), schemaast.KindNull) {
		return nullAdmittedByReference
	}
	return nullForbidden
}

// constNullAnswer reads `const`, which fixes the value space to one member.
func constNullAnswer(schema *schemaast.Schema) nullabilityState {
	node := schema.Const()
	if node == nil {
		return nullUnconstrained
	}
	if isNullValue(node) {
		return nullAdmittedByReference
	}
	return nullForbidden
}

// enumNullAnswer reads `enum`, which fixes the value space to its members: the
// position admits null exactly when a member is null.
//
// An empty enum says nothing rather than forbidding. It lists no member at all,
// so reading it as "no null member" would let a degenerate keyword strip a
// co-declared type array's null; what an empty enum lowers to is GitHub #278's
// question, and this rule leaves it open.
func enumNullAnswer(schema *schemaast.Schema) nullabilityState {
	nodes := schema.Enum()
	if len(nodes) == 0 {
		return nullUnconstrained
	}
	if slices.ContainsFunc(nodes, isNullValue) {
		return nullAdmittedByReference
	}
	return nullForbidden
}

// isNullValue reports whether an enum member or const node is the null literal,
// read through the same converter enumEntries drops a member by. Both must
// recognize one spelling: the null this predicate lifts onto a reference is
// exactly the member that lowering strips.
func isNullValue(node *yaml.Node) bool {
	val, err := value.FromNode(node)
	return err == nil && val.Kind == ir.ValueNull
}

// NullAlone reports whether schema admits null and no other value by its own
// keywords, as loweringContext's policy reads null
// (docs/compilers/openapi.md#null-alone). Such a schema lowers to an Enum with
// no member behind a nullable reference, and a union branch written so is the
// union's null.
func NullAlone(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	return leavesOnlyNull(loweringContext, schema) && schemaAdmitsNull(loweringContext, schema)
}

// leavesOnlyNull reports whether the keywords schema itself writes leave it no
// value but null, whether or not they admit it. A $ref, allOf, oneOf, anyOf or
// $dynamicRef admits what other schemas do, so a schema writing one never does.
func leavesOnlyNull(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	return stated(schema) && !refWritten(schema) && !writesConjuncts(schema) && !declaresUnion(schema) && !declaresDynamicRef(schema) &&
		writesNullAlone(loweringContext, schema)
}

// writesNullAlone reports whether schema's type, enum and const leave it no
// value but null. A type naming null alone decides over an enum beside it; an
// enum past the member budget lowers to the top type (lowerEnum), and an empty
// enum is never null alone.
func writesNullAlone(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	members := schema.Enum()
	switch {
	case enumWritten(schema) && len(members) == 0:
		return false
	case typeOfNullAlone(schema):
		return true
	case enumWritten(schema):
		return loweringContext.Limits.MaxEnumMembers.Allows(len(members)) &&
			!slices.ContainsFunc(members, func(node *yaml.Node) bool { return !isNullValue(node) })
	default:
		return schema.Const() != nil && isNullValue(schema.Const())
	}
}

// typeOfNullAlone reports whether schema writes a type naming null alone, which
// admits no value but null whatever an enum beside it lists
// (docs/compilers/openapi.md#null-alone) and lowers to the value set of null
// (lowerNullAlone).
func typeOfNullAlone(schema *schemaast.Schema) bool {
	return writesType(schema) && len(effectiveTypes(schema)) == 0
}

// nullableAt is the pointer of the `nullable` keyword of the schema written at
// pointer.
func nullableAt(pointer jsontext.Pointer) jsontext.Pointer {
	return jsonpointer.Append(pointer, "nullable")
}
