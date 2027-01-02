// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/merge"
	"github.com/dexpace/morphic/compilers/openapi/internal/promotion"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// discriminatorLowering says whether a Model lowers the discriminator its
// schema writes (lowerModelAt).
type discriminatorLowering uint8

const (
	// lowersDiscriminator lowers it onto the Model.
	lowersDiscriminator discriminatorLowering = iota + 1
	// leavesDiscriminator leaves it to the Union of the type list the Model is
	// the object variant of, which keeps it unread.
	leavesDiscriminator
)

// lowerModelAt hoists an object schema as a Model at at, or as a Map when the
// object is a map alone (objectNode), lowering its discriminator as
// discriminator says. It reads the property-set cardinality itself, as an
// object-shaped schema owns its node before lowerComponentSchema's internAlias
// fallback runs (GitHub #129). A type list's object variant reads schema where
// it is written, at pointer (docs/compilers/openapi.md#type-arrays), with
// flattenedEntries and objectConjuncts, the conjuncts beside the list.
func lowerModelAt(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, pointer, at jsontext.Pointer,
	discriminator discriminatorLowering, takes kindSet, flattenedEntries []annotation.FlattenedAllOfEntry, objectConjuncts []objectConjunct,
) (builtPosition, []ir.Diagnostic) {
	var diags []ir.Diagnostic
	held := modelTakes(takes)
	built := internNode(loweringContext, types, at, func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		cons, consDiags := ConstraintsOf(loweringContext, &common.Unmodeled, schema, flattenedEntries, pointer, held)
		diags = append(diags, consDiags...)
		model := &ir.Model{TypeCommon: common, Constraints: cons}
		fields := newModelFields(loweringContext, types, model)
		diags = append(diags, fillModelProperties(loweringContext, types, depth, fields, schema, pointer)...)
		requireMembers(model, schema.ObjectKeywords().Required)
		for _, objectConjunct := range objectConjuncts {
			diags = append(diags, fillModelProperties(loweringContext, types, depth, fields, objectConjunct.schema, objectConjunct.at)...)
			requireMembers(model, objectConjunct.schema.ObjectKeywords().Required)
		}
		diags = append(diags, fillCatchAll(loweringContext, types, depth, model, schema.ObjectKeywords().AdditionalProperties, schema, pointer, closesAfterComposition(loweringContext, schema))...)
		diags = append(diags, typeUnevaluatedCatchAll(loweringContext, types, depth, model, schema, pointer)...)
		// Patterns matching a member the object declares apply to it too.
		diags = append(diags, diagCatchAllScopeFor(loweringContext, &model.Unmodeled, catchAllSource{schema: schema, at: pointer, own: true}, schema,
			conjunctionMembersReader(loweringContext, schema))...)
		if discriminator == lowersDiscriminator {
			lowered, discDiags := lowerDiscriminator(loweringContext, types, schema.Discriminator(), pointer, model, nil)
			diags = append(diags, discDiags...)
			model.Discriminator = lowered
			holdModelDiscriminator(loweringContext, types, writtenDiscriminator{discriminator: schema.Discriminator(), conjunctSchema: schema}, pointer, model)
		}
		return objectNode(model), modelReads(schema, model, held)
	})
	return built, diags
}

// modelReads returns what the build of model read of schema, a Model's or a
// Map's schema: its members and their catch-alls, a type naming an object, the
// discriminator model holds, and the value bounds of the kinds held model's
// reader took.
func modelReads(schema *schemaast.Schema, model *ir.Model, held kindSet) keySet {
	read := objectKeys | typeReadAs(schema, schemaast.KindObject) | nodeBoundsRead(schema, held, model.Unmodeled)
	if model.Discriminator != nil {
		read |= keyBit("discriminator")
	}
	return read
}

// objectNode is the node an object lowering yields: the Map model is when it
// is a map and nothing else, else model (docs/ir/containers.md). It reads the
// built Model rather than the schema, so a keyword that comes to fill a Model
// field keeps the position a Model without a second predicate to update. A
// union variant composing its branch holds it as a Base or Mixin, and a false
// schema is closed, so neither is ever a map.
func objectNode(model *ir.Model) ir.TypeDef {
	if mt, ok := ir.AsMap(model); ok {
		return mt
	}
	return model
}

// modelFields is how the walk fills one model's properties: the context the
// model is lowered in, the types its nodes are registered with, the model, and
// the index of what it declares and composes (merge.ModelPropertyDeclarations).
// A member more than one declaration decides settles once every lowering has
// returned (settleMembers), so a settlement reading the merged field, such as a
// form part's flags, finds it folded, and a fold mid-walk would follow the
// order the declarations lower in (GitHub #898). It is the walk the fold asks
// (merge.FieldDeclarationContext). pointer is where the model is written.
type modelFields struct {
	loweringContext schemactx.Context
	types           *compilerkit.TypeInterner
	model           *ir.Model
	idx             *merge.ModelPropertyDeclarations
	meaningBudget   *budget.Counter
	pointer         jsontext.Pointer
}

// newModelFields returns the fields of model, which holds no property yet,
// lowered in loweringContext and registered with types.
func newModelFields(loweringContext schemactx.Context, types *compilerkit.TypeInterner, model *ir.Model) modelFields {
	shared := budget.New(budget.AtMost(maxMeaningPairs))
	return modelFields{loweringContext: loweringContext, types: types, model: model, idx: merge.NewModelPropertyDeclarations(model),
		meaningBudget: &shared, pointer: model.Provenance.Pointer}
}

// merge lands property on the model, or records it as one more declaration of
// the field its wire name names
// (merge.ModelPropertyDeclarations.MergeProperty), noting the model at its
// first redeclaration.
func (f modelFields) merge(property ir.Property, source merge.DeclarationConstructRenderer, secretBy ir.Inferred) {
	if f.idx.MergeProperty(property, source, secretBy) {
		membersOf(f.loweringContext).note(f)
	}
}

// compose records that the model composes target, written at at, where the
// walk meets it (merge.ModelPropertyDeclarations.Compose), and notes the model.
func (f modelFields) compose(target ir.TypeID, at jsontext.Pointer) {
	f.idx.Compose(target, at)
	membersOf(f.loweringContext).note(f)
}

// Interned reports whether a node sits at the pointer at names, in at's own
// document (merge.FieldDeclarationContext.Interned).
func (f modelFields) Interned(at ir.Provenance) bool {
	in, placed := schemactx.InDocumentOf(f.loweringContext, at)
	if !placed {
		return false
	}
	_, ok := f.loweredAt(in.IDs().Coordinate(at.Pointer))
	return ok
}

// InDiscriminatorHierarchy is merge.FieldDeclarationContext's: whether the
// declaration written at provenance, read in its own document, writes a $ref
// whose run ends on a stated schema in a discriminator hierarchy, as a written
// allOf's choice reads one (selectAllOfBase).
func (f modelFields) InDiscriminatorHierarchy(provenance ir.Provenance) bool {
	in, at, placed := f.place(provenance)
	if !placed {
		return false
	}
	target := refBranchTarget(in, in.Statements().At(at))
	return stated(target) && inHierarchy(in, target)
}

// loweredAt returns the ID of the node lowered at coordinate, and false where
// none was (compilerkit.TypeInterner.Lookup).
func (f modelFields) loweredAt(coordinate string) (ir.TypeID, bool) {
	return f.types.Lookup(coordinate)
}

// Primitive is merge.FieldDeclarationContext.Primitive: the primitive of kind,
// interned in the compile's registry.
func (f modelFields) Primitive(kind ir.PrimitiveKind) ir.TypeID {
	return f.types.PrimitiveID(kind)
}

// IsComposedOf reports whether id is composed of target, as the round's reach
// index answers (merge.FieldDeclarationContext.IsComposedOf;
// members.isComposedOf).
func (f modelFields) IsComposedOf(id, target ir.TypeID) bool {
	return membersOf(f.loweringContext).isComposedOf(id, target)
}

// place returns the context reading provenance's own document, and where
// provenance is in the bindings' table, and false for a Source no document
// the compile read records (schemactx.InDocumentOf), so a site is read alike
// whichever model's walk asks.
func (f modelFields) place(provenance ir.Provenance) (schemactx.Context, reftable.DocumentPointer, bool) {
	in, placed := schemactx.InDocumentOf(f.loweringContext, provenance)
	return in, in.DocPointer(provenance.Pointer), placed
}

// DeclarationsEquivalent is merge.FieldDeclarationContext's, judged on the
// nodes the settlement's registry holds (sameMeaning).
func (f modelFields) DeclarationsEquivalent(a, b ir.Provenance) bool {
	return newSameMeaningWithBudget(f.loweringContext, f.lowered(), f.meaningBudget).declarations(a, b)
}

// TypesEquivalent is merge.FieldDeclarationContext.TypesEquivalent, judged on
// the nodes the settlement's registry holds (sameMeaning).
func (f modelFields) TypesEquivalent(a, b ir.TypeID) bool {
	return newSameMeaningWithBudget(f.loweringContext, f.lowered(), f.meaningBudget).admitAlike([][2]ir.TypeID{{a, b}})
}

// CompareTypeAnnotations is merge.FieldDeclarationContext.CompareTypeAnnotations,
// judged on the nodes the settlement's registry holds (sameMeaning).
func (f modelFields) CompareTypeAnnotations(kept, other ir.TypeID) merge.AnnotationCarriage {
	return newSameMeaningWithBudget(f.loweringContext, f.lowered(), f.meaningBudget).annotationsCarried(kept, other)
}

// lowered finds the nodes lowered at a coordinate and those the settlement's
// registry holds, which a judgment of meaning reads.
func (f modelFields) lowered() loweredNodes {
	return loweredNodes{at: f.loweredAt, lookup: membersOf(f.loweringContext).registry.Lookup}
}

// InstanceTypeAcceptance is merge.FieldDeclarationContext.InstanceTypeAcceptance, reading the schema at
// provenance as the run reads it (admissionOf), a variant with every schema
// holding it (variantHolders). A site it cannot read, or a read a keyword it
// does not follow could narrow (logicKinds), is not exact, which keeps the
// answer a structure had before its source was read.
func (f modelFields) InstanceTypeAcceptance(provenance ir.Provenance, kind merge.JSONInstanceType) (admits merge.TypeAcceptance, exact bool) {
	in, at, placed := f.place(provenance)
	if !placed {
		return merge.AdmitsSomeOfKind, false
	}
	schemaStatement := in.Statements().At(at)
	if schemaStatement.Form != schemaast.FormObject {
		return merge.AdmitsSomeOfKind, false
	}
	kinds, partial, inexact := everyKindButNull, kindSet(0), false
	for _, read := range variantHolders(in, at, schemaStatement) {
		admission := admissionOf(in, read)
		kinds, partial, inexact = kinds&admission.admits, partial|admission.partial, inexact || admission.loose
	}
	if inexact {
		return merge.AdmitsSomeOfKind, false
	}
	return kindAdmission(kinds, partial, instanceKinds(kind)), true
}

// kindAdmission is what a read admitting kinds, partial of them only in part,
// admits of the instances want names; some where want names none, as of the
// null.
func kindAdmission(kinds, partial, want kindSet) merge.TypeAcceptance {
	switch {
	case want == 0:
		return merge.AdmitsSomeOfKind
	case kinds&want == 0:
		return merge.AdmitsNoneOfKind
	case kinds&want == want && partial&want == 0:
		return merge.AdmitsEveryOfKind
	default:
		return merge.AdmitsSomeOfKind
	}
}

// variantHolders returns schemaStatement, written at at, and where it is a
// oneOf or anyOf branch, every schema an instance of that variant also
// satisfies: each holding it in turn as an allOf entry or a union branch, as a
// distributed variant composes what each writes beside it. Each holder sits
// two tokens up the pointer, so the climb ends within half its tokens.
func variantHolders(loweringContext schemactx.Context, at reftable.DocumentPointer, schemaStatement *schemaast.NormalizedSchema) []*schemaast.NormalizedSchema {
	out := []*schemaast.NormalizedSchema{schemaStatement}
	for range strings.Count(string(at.Pointer), "/") / 2 {
		holder, keyword, ok := holderOf(loweringContext, at, schemaStatement)
		if !ok || len(out) == 1 && keyword == "allOf" {
			break
		}
		out = append(out, holder)
		at, schemaStatement = reftable.DocumentPointer{Doc: at.Doc, Pointer: at.Pointer.Parent().Parent()}, holder
	}
	return out
}

// holderOf returns the statement writing the oneOf, anyOf or allOf an entry of
// which schemaStatement, at at, is, with that keyword, and false where it is
// no such entry.
func holderOf(loweringContext schemactx.Context, at reftable.DocumentPointer, schemaStatement *schemaast.NormalizedSchema) (*schemaast.NormalizedSchema, string, bool) {
	index, err := strconv.Atoi(at.Pointer.LastToken())
	if err != nil {
		return nil, "", false
	}
	keyword := at.Pointer.Parent().LastToken()
	holder := loweringContext.Statements().At(reftable.DocumentPointer{Doc: at.Doc, Pointer: at.Pointer.Parent().Parent()})
	var entries []schemaast.Subschema
	switch keyword {
	case string(oneOfKeyword), string(anyOfKeyword):
		entries = unionKeyword(keyword).branchesOf(holder.Schema)
	case "allOf":
		entries = holder.AllOf
	default:
		return nil, "", false
	}
	if index < 0 || index >= len(entries) || loweringContext.Statements().Subschema(entries[index]) != schemaStatement {
		return nil, "", false
	}
	return holder, keyword, true
}

// SynthesizeType registers node, the type of the field the declaration at pointer names
// (merge.FieldDeclarationContext.SynthesizeType). That pointer denotes the declaration's
// own schema, so node takes the ID of a node no schema occupies
// (ids.ComposedType) and points back at it, as a distributed variant points at
// its branch. The variants of one distributed union fold the same declarations,
// so each mints this one node, alike. A model composes each part where brought
// says, and is noted so its members settle (Members). A node minted where no
// schema is written is placed by the positions it is assembled from
// (assembled).
func (f modelFields) SynthesizeType(pointer jsontext.Pointer, node ir.TypeDef, brought, assembled []jsontext.Pointer) ir.TypeID {
	id := f.loweringContext.IDs().ComposedType(pointer)
	site, common := commonFor(f.loweringContext, id, pointer), node.Common()
	site.Provenance = f.loweringContext.Place().At(pointer, assembled...)
	from := common.ID
	common.ID, common.Name, common.Anonymous, common.Provenance = site.ID, site.Name, site.Anonymous, site.Provenance
	if enum, ok := node.(*ir.Enum); ok {
		enum.Members = membersBeneath(enum.Members, from, func(tail string) ir.EnumMemberID {
			return f.loweringContext.IDs().ComposedMember(pointer, tail)
		})
	}
	f.types.Register(id, node)
	membersOf(f.loweringContext).mint(id)
	if model, ok := node.(*ir.Model); ok {
		minted := newModelFields(f.loweringContext, f.types, model)
		for i, part := range ir.ComposedOf(model) {
			minted.compose(part, brought[i])
		}
	}
	return id
}

// membersBeneath returns a copy of ms, the members of the enum identified by
// from, each identified beneath the enum a mint registers instead (idAt), by the
// tail its ID adds to from's path. A member ID outside from's path keeps it, for
// irverify to report (docs/ir/identity.md#enum-members).
func membersBeneath(ms []ir.EnumMember, from ir.TypeID, idAt func(tail string) ir.EnumMemberID) []ir.EnumMember {
	enumPath, ok := ir.IDPath(ir.IDKindType, string(from))
	out := slices.Clone(ms)
	for i, enumMember := range out {
		path, hasPath := ir.IDPath(ir.IDKindEnumMember, string(enumMember.ID))
		if ok && hasPath && strings.HasPrefix(path, enumPath+"/") {
			out[i].ID = idAt(strings.TrimPrefix(path, enumPath))
		}
	}
	return out
}

// fillModelProperties lowers a model's own properties in source order, each with
// its full property-level detail (constraints, visibility, defaults, docs, ...).
// Which are required is requireMembers' to say, once every property is in.
func fillModelProperties(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, fields modelFields, schema *schemaast.Schema,
	pointer jsontext.Pointer,
) []ir.Diagnostic {
	var diags []ir.Diagnostic
	for _, statementProperty := range schema.ObjectKeywords().Properties {
		schemaStatement := loweringContext.Statements().Subschema(statementProperty)
		ppointer := jsonpointer.Append(pointer, "properties", statementProperty.Name)
		ref, refDiags := LowerUseSiteRef(loweringContext, types, depth, schemaStatement, ppointer)
		diags = append(diags, refDiags...)
		property := ir.Property{
			ID:         loweringContext.IDs().Property(ppointer),
			Name:       ir.NamingFor(statementProperty.Name),
			WireName:   statementProperty.Name,
			Type:       ref,
			Provenance: loweringContext.Place().At(ppointer),
		}
		diags = append(diags, FillPropertyDetail(loweringContext, types, &property, schemaStatement, ppointer)...)
		declared := property.Secret
		diags = append(diags, PromoteUse(loweringContext, UseSiteExtensionFallbacks(loweringContext, schemaStatement, property.Type, ppointer), property.Unmodeled, &property.Deprecation, &property.Secret, &property.Provenance)...)
		var secretBy ir.Inferred
		if property.Secret && !declared {
			secretBy = promotion.ExtensionPromotionHeuristic
		}
		fields.merge(property, redeclarationSource(schemaStatement), secretBy)
	}
	return diags
}

// redeclarationSource renders the schema written at a property position
// verbatim, as the merge keeps it when the position declares a field another
// declares too and the fold cannot carry all of what it says. It is a
// function rather than the bytes because nearly every property is declared
// once, and rendering a node nobody will keep is the cost the merge asks for
// only when it has something to keep.
//
// A boolean schema has no node of its own to render, so its value is spelled
// out; a `$ref` is rendered as the `$ref` the position wrote, not the target.
func redeclarationSource(schemaStatement *schemaast.NormalizedSchema) merge.DeclarationConstructRenderer {
	return func() (ir.RawValue, error) {
		switch schemaStatement.Form {
		case schemaast.FormTrue, schemaast.FormFalse, schemaast.FormMalformed:
			return ir.RawValue(strconv.FormatBool(schemaStatement.Form == schemaast.FormTrue)), nil
		default:
			return unmodeled.RawFromNode(schemaStatement.Node)
		}
	}
}

// requireMembers lands each name of required on model, once model holds every
// own property: as Required on the property of that wire name, never cleared
// once set, and otherwise in model.RequiredProperties, once, in the order required names
// it. A name no own property declares is one a Base or Mixin declares, or one
// only the catch-all governs, and JSON Schema requires it all the same
// (docs/ir/models.md). Each object lowering calls it once, on a model that
// lists none yet.
func requireMembers(model *ir.Model, required []string) {
	byWire := merge.WireNameIndex(model.Properties)
	listed := make(map[string]bool, len(required))
	for _, name := range required {
		if i, ok := byWire[name]; ok {
			model.Properties[i].Required = true
			continue
		}
		if !listed[name] {
			listed[name] = true
			model.RequiredProperties = append(model.RequiredProperties, name)
		}
	}
}

// fillCatchAll lowers the additionalProperties additional, the
// patternProperties schema writes, and whether an unevaluatedProperties: false
// closes model after composition into the model's openness and catch-all shape
// (docs/compilers/openapi.md#additional-properties).
// `additionalProperties: true` types the catch-all as the top type, as `{}`
// does: the two are one schema in JSON Schema.
func fillCatchAll(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, model *ir.Model, additional schemaast.Subschema,
	schema *schemaast.Schema, pointer jsontext.Pointer, closes bool,
) []ir.Diagnostic {
	var diags []ir.Diagnostic
	additionalProperties := loweringContext.Statements().Subschema(additional)
	switch {
	case additionalProperties.Form == schemaast.FormAbsent:
		// Left out, or a null, which states nothing: no catch-all is written.
	case additionalProperties.Form.IsFalseSchema():
		model.AdditionalPropertiesMode = ir.AdditionalClosed
	default:
		ref, refDiags := LowerTypeRef(loweringContext, types, depth, additionalProperties, jsonpointer.Append(pointer, "additionalProperties"))
		diags = append(diags, refDiags...)
		model.AdditionalProperties = &ir.AdditionalProperties{Value: &ref}
	}
	patterns, patternDiags := patternProperties(loweringContext, types, depth, schema, pointer)
	diags = append(diags, patternDiags...)
	if len(patterns) > 0 {
		if model.AdditionalProperties == nil {
			// A key no pattern matches is unconstrained unless a closure says
			// otherwise. Beside one after composition the source writes no schema
			// for it, so none is supplied: such a key is admitted only where
			// composition evaluates it.
			model.AdditionalProperties = &ir.AdditionalProperties{}
			if !closes {
				top := types.PrimitiveRef(ir.PrimitiveAny)
				model.AdditionalProperties.Value = &top
			}
		}
		model.AdditionalProperties.Patterns = patterns
	}
	forbidRest(loweringContext, model)
	if closes {
		model.AdditionalPropertiesMode = ir.AdditionalClosedAfterComposition
	}
	return diags
}

// forbidRest drops from a closed model's catch-all the value typing the keys no
// pattern matches, which the closure allows none of, and the catch-all itself
// when no pattern is left (docs/ir/models.md#catch-alls). Each conjunct of a
// closure beside a catch-all calls it once the closure is decided.
func forbidRest(loweringContext schemactx.Context, model *ir.Model) {
	if model.AdditionalPropertiesMode != ir.AdditionalClosed || model.AdditionalProperties == nil {
		return
	}
	if model.AdditionalProperties.Value != nil {
		recordDiscarded(loweringContext, model.AdditionalProperties.Value.Target)
	}
	model.AdditionalProperties.Value = nil
	if len(model.AdditionalProperties.Patterns) == 0 {
		model.AdditionalProperties = nil
	}
}

// patternProperties lowers patternProperties into pattern/value bindings in
// source order.
func patternProperties(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, pointer jsontext.Pointer) ([]ir.PatternProperty, []ir.Diagnostic) {
	pp := schema.ObjectKeywords().PatternProperties
	if len(pp) == 0 {
		return nil, nil
	}
	var diags []ir.Diagnostic
	out := make([]ir.PatternProperty, 0, len(pp))
	for _, subschema := range pp {
		ref, refDiags := LowerTypeRef(loweringContext, types, depth, loweringContext.Statements().Subschema(subschema), jsonpointer.Append(pointer, "patternProperties", subschema.Name))
		diags = append(diags, refDiags...)
		out = append(out, ir.PatternProperty{Pattern: subschema.Name, Value: ref})
	}
	return out, diags
}
