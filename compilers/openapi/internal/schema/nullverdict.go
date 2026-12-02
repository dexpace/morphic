// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/compilers/openapi/internal/value"
	"github.com/dexpace/morphic/ir"
)

// nullVerdict is what a schema says of null under one reading
// (docs/compilers/openapi.md#nullable): nothing, that null is no value of it,
// or that it admits null, held by the reference naming the schema or only by
// the variants of a union the schema writes. The admitting verdicts are
// ordered, so the one holding more of the null is the greater.
type nullVerdict uint8

const (
	// nullSaysNothing is a schema saying nothing of null, which forbids nothing.
	nullSaysNothing nullVerdict = iota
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
func (v nullVerdict) admits() bool {
	return v == nullAdmittedByReference || v == nullAdmittedByVariants
}

// conjoinNullVerdicts is what two conjuncts say of null together: one
// forbidding it decides, otherwise the one holding more of it does, and two
// saying nothing say nothing.
func conjoinNullVerdicts(a, b nullVerdict) nullVerdict {
	if a == nullForbidden || b == nullForbidden {
		return nullForbidden
	}
	return max(a, b)
}

// nullVerdictReadings is a schema's verdict under each reading: asDeclared, as
// the version of the document holding it defines its keywords, and
// underInference, as the nullable-inference policy reads them, a null
// `nullable: true` or a keyword beside a $ref states widening what it is
// written on. The reading under inference admits wherever the declared one
// does. asLowered is the declared reading where the policy's lowering holds it:
// a union the policy collapses to the reference to its one non-null branch
// holds that branch's null on the reference (branchesNull).
type nullVerdictReadings struct {
	asDeclared, underInference, asLowered nullVerdict
}

// nullVerdictReadingsAlike is the reading of what reads the same under both
// policies.
func nullVerdictReadingsAlike(verdict nullVerdict) nullVerdictReadings {
	return nullVerdictReadings{asDeclared: verdict, underInference: verdict, asLowered: verdict}
}

// conjoin is r and other read as conjuncts, each reading on its own.
func (r nullVerdictReadings) conjoin(other nullVerdictReadings) nullVerdictReadings {
	return nullVerdictReadings{asDeclared: conjoinNullVerdicts(r.asDeclared, other.asDeclared), underInference: conjoinNullVerdicts(r.underInference, other.underInference),
		asLowered: conjoinNullVerdicts(r.asLowered, other.asLowered)}
}

// selected is the verdict of the reading loweringContext's policy selects:
// underInference while it is on, asDeclared once it is off.
func (r nullVerdictReadings) selected(loweringContext lowering.Ctx) nullVerdict {
	if loweringContext.NullableInference.Honours() {
		return r.underInference
	}
	return r.asDeclared
}

// admits reports whether the reference naming the schema holds a null as
// loweringContext's policy reads it.
func (r nullVerdictReadings) admits(loweringContext lowering.Ctx) bool {
	return r.selected(loweringContext) == nullAdmittedByReference
}

// mayAdmit reports whether the schema admits null as loweringContext's policy
// reads it, wherever the IR holds it, a variant of its union included.
func (r nullVerdictReadings) mayAdmit(loweringContext lowering.Ctx) bool {
	return r.selected(loweringContext).admits()
}

// forbids reports whether the reading loweringContext's policy selects keeps
// null out.
func (r nullVerdictReadings) forbids(loweringContext lowering.Ctx) bool {
	return r.selected(loweringContext) == nullForbidden
}

// ref returns a reference to target that holds a null as loweringContext's
// policy reads it (nullRef).
func (r nullVerdictReadings) ref(loweringContext lowering.Ctx, target ir.TypeID) ir.TypeRef {
	return nullRef(loweringContext, target, r.declaredOnReference(loweringContext), r.underInference == nullAdmittedByReference)
}

// declaredOnReference reports whether the reference naming the schema holds a
// null the declared reading admits: with the policy off, as that reading places
// it; with it on, as the policy's lowering does (asLowered), so a null only the
// policy reads in, and no other, marks the reference inferred.
func (r nullVerdictReadings) declaredOnReference(loweringContext lowering.Ctx) bool {
	if loweringContext.NullableInference.Honours() {
		return r.asLowered == nullAdmittedByReference
	}
	return r.asDeclared == nullAdmittedByReference
}

// nullRef returns a reference to target that admits null where the reading
// loweringContext's policy selects does: lenient while it is on, declared once
// it is off. Where only lenient admits null, the reference names the policy's
// heuristic in Inferred, so the declared bit is still Nullable with Inferred
// empty.
func nullRef(loweringContext lowering.Ctx, target ir.TypeID, declared, lenient bool) ir.TypeRef {
	if !loweringContext.NullableInference.Honours() {
		return ir.TypeRef{Target: target, Nullable: declared}
	}
	out := ir.TypeRef{Target: target, Nullable: lenient}
	if lenient && !declared {
		out.Inferred = lowering.NullableInferenceHeuristic
	}
	return out
}

// schemaAdmitsNull reports whether the reference naming schema holds a null as
// loweringContext's policy reads it, from schema's verdict
// (nullVerdictReadingsOf), the one reading every site computing a Nullable bit
// goes through: a definition site, a union, an allOf conjunct and a $ref use
// site never disagree about one schema. It reports nothing; schemaNullRef is
// the reading a position takes its own bit from.
func schemaAdmitsNull(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	return nullVerdictReadingsOf(loweringContext, loweringContext.Statements().Read(schema)).admits(loweringContext)
}

// schemaNullRef returns a reference to target from schema, written at
// pointer, carrying what schema says about null, and reports each null the
// policy reads in where schema writes it (nullFindings).
func schemaNullRef(loweringContext lowering.Ctx, target ir.TypeID, schema *statement.Schema, pointer jsontext.Pointer) (ir.TypeRef, []ir.Diagnostic) {
	return refNullRef(loweringContext, target, loweringContext.Statements().Read(schema), pointer)
}

// refNullRef is schemaNullRef for the statement schemaStatement, a $ref usage
// among them, written at pointer.
func refNullRef(loweringContext lowering.Ctx, target ir.TypeID, schemaStatement *statement.Statement, pointer jsontext.Pointer) (ir.TypeRef, []ir.Diagnostic) {
	ref := nullVerdictReadingsOf(loweringContext, schemaStatement).ref(loweringContext, target)
	return ref, append(nullFindings(loweringContext, schemaStatement, pointer), nullBoundFindings(loweringContext, schemaStatement, pointer)...)
}

// nullBoundFindings is the error schemaStatement, written at pointer, draws
// where the fixpoint settling the cycle holding it passed its bound
// (fixpointReadLimit), which no cycle can, or its union reading was asked
// inside another's (settleUnionNull), which reads none unsettled: its null is
// the compiler's fault, not the source's.
func nullBoundFindings(loweringContext lowering.Ctx, schemaStatement *statement.Statement, pointer jsontext.Pointer) []ir.Diagnostic {
	store := nullVerdictStore(loweringContext)
	switch {
	case store.overran[schemaStatement]:
		return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityError, diag.InternalInvariant, pointer,
			"the null this schema admits was read past the bound its cycle's fixpoint is held to, which no cycle reaches")}
	case store.askedDuringUnionReading[schemaStatement]:
		return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityError, diag.InternalInvariant, pointer,
			"the null this schema admits was read inside another schema's union reading, which reads no schema unsettled")}
	default:
		return nil
	}
}

// definesNullableIn reports whether the dialect the schemas of document doc
// are read in defines the nullable keyword.
func definesNullableIn(loweringContext lowering.Ctx, doc reftable.DocID) bool {
	return loweringContext.Rules().In(doc).Defines("nullable")
}

// definesNullableFor reports whether the dialect of the document holding
// schema defines nullable: where loweringContext's bindings place schema, that
// document's, and loweringContext's own for a schema they do not place.
func definesNullableFor(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	at, ok := siteOf(schema)
	if !ok {
		return loweringContext.SchemaRules().Defines("nullable")
	}
	return definesNullableIn(loweringContext, at.Doc)
}

// typedNull is what schema's type, const and enum say of null under each
// reading, its `nullable: true` adding null to its type where its own dialect
// defines the keyword (declaredTypeVerdict); the lenient reading reads the type
// as written, as the policy's widening is read apart (ownNull).
func typedNull(loweringContext lowering.Ctx, schema *statement.Schema) nullVerdictReadings {
	constant, enum := constNullVerdict(schema), enumNullVerdict(schema)
	declared := foldNullVerdicts(declaredTypeVerdict(schema, definesNullableFor(loweringContext, schema)), constant, enum)
	return nullVerdictReadings{asDeclared: declared, underInference: foldNullVerdicts(typeNullVerdict(schema), constant, enum), asLowered: declared}
}

// declaredTypeVerdict is typeNullVerdict as a dialect defining nullable where
// nullable says reads a `nullable: true` beside the type. Where it defines the
// keyword, as 3.0 does, it adds null to a type written in the same Schema
// Object, beside a $ref as anywhere, as `type: [T, "null"]` spells it from 3.1,
// so the result then conjoins like any type. Where it does not, nullable says
// nothing.
func declaredTypeVerdict(schema *statement.Schema, nullable bool) nullVerdict {
	nullVerdictValue := typeNullVerdict(schema)
	if nullVerdictValue == nullForbidden && nullable && nullableTrue(schema) {
		return nullAdmittedByReference
	}
	return nullVerdictValue
}

// foldNullVerdicts conjoins keyword verdicts (conjoinNullVerdicts): a schema
// no keyword speaks for stays silent, which is not the same answer as
// forbidding, since a silent conjunct must not veto a sibling that admits.
func foldNullVerdicts(verdicts ...nullVerdict) nullVerdict {
	out := nullSaysNothing
	for _, verdict := range verdicts {
		out = conjoinNullVerdicts(out, verdict)
	}
	return out
}

// typeNullVerdict reads the `type` keyword. A schema writing none constrains no
// instance kind at all, so it is silent rather than forbidding.
func typeNullVerdict(schema *statement.Schema) nullVerdict {
	if !writesType(schema) {
		return nullSaysNothing
	}
	if slices.Contains(schema.Types(), statement.KindNull) {
		return nullAdmittedByReference
	}
	return nullForbidden
}

// constNullVerdict reads `const`, which fixes the value space to one member.
func constNullVerdict(schema *statement.Schema) nullVerdict {
	node := schema.Const()
	if node == nil {
		return nullSaysNothing
	}
	if isNullValue(node) {
		return nullAdmittedByReference
	}
	return nullForbidden
}

// enumNullVerdict reads `enum`, which fixes the value space to its members: the
// position admits null exactly when a member is null.
//
// An empty enum is silent rather than forbidding. It lists no member at all, so
// reading it as "no null member" would let a degenerate keyword strip a
// co-declared type array's null; what an empty enum lowers to is GitHub #278's
// question, and this rule leaves it open.
func enumNullVerdict(schema *statement.Schema) nullVerdict {
	nodes := schema.Enum()
	if len(nodes) == 0 {
		return nullSaysNothing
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
func NullAlone(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	return leavesOnlyNull(loweringContext, schema) && schemaAdmitsNull(loweringContext, schema)
}

// leavesOnlyNull reports whether the keywords schema itself writes leave it no
// value but null, whether or not they admit that one: it writes no $ref,
// allOf, oneOf, anyOf or $dynamicRef, which admit what other schemas do, and
// its value keywords leave null alone (writesNullAlone).
func leavesOnlyNull(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	return stated(schema) && !refWritten(schema) && !writesConjuncts(schema) && !declaresUnion(schema) && !declaresDynamicRef(schema) &&
		writesNullAlone(loweringContext, schema)
}

// writesNullAlone reports whether schema's type, enum and const leave it no
// value but null: a type naming null alone (typeOfNullAlone), which decides
// over an enum beside it, an enum listing null and nothing else, within the
// member budget an enum past which lowers to the top type (lowerEnum), or a
// const of null; no empty enum, which lowers as one does (GitHub #278).
func writesNullAlone(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	members := schema.Enum()
	switch {
	case enumWritten(schema) && len(members) == 0:
		return false
	case typeOfNullAlone(schema):
		return true
	case enumWritten(schema):
		return loweringContext.Limits.MaxEnumMembers.Admits(len(members)) &&
			!slices.ContainsFunc(members, func(node *yaml.Node) bool { return !isNullValue(node) })
	default:
		return schema.Const() != nil && isNullValue(schema.Const())
	}
}

// typeOfNullAlone reports whether schema writes a type naming null alone, which
// admits no value but null whatever an enum beside it lists
// (docs/compilers/openapi.md#null-alone) and lowers to the value set of null
// (lowerNullAlone).
func typeOfNullAlone(schema *statement.Schema) bool {
	return writesType(schema) && len(effectiveTypes(schema)) == 0
}

// nullableAt is the pointer of the `nullable` keyword of the schema written at
// pointer.
func nullableAt(pointer jsontext.Pointer) jsontext.Pointer {
	return pointer + ids.Ptr("nullable")
}
