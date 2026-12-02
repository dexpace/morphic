// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/merge"
	"github.com/dexpace/morphic/compilers/openapi/internal/promotion"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// lowerModel hoists an object schema as a Model, or as a MapT when the object
// is a map and nothing else (objectNode): its value constraints, those that
// apply to a value of the kinds takes, the property-set cardinality among them,
// its own properties and which are required, its catch-all (fillAdditional)
// and the discriminator it declares. Outer frames finish
// its annotations. Cardinality is read here, as an object-shaped schema owns
// its node before lowerComponentSchema's internAlias fallback would run
// (GitHub #129).
func lowerModel(loweringContext lowering.Ctx, types *compile.Types, depth int, schema *statement.Schema, pointer jsontext.Pointer, takes kindSet,
) (builtPosition, []ir.Diagnostic) {
	return lowerModelAt(loweringContext, types, depth, schema, pointer, pointer, lowersDiscriminator, takes, nil, nil)
}

// discriminatorLowering says whether a Model lowers the discriminator its
// schema writes (lowerModelAt).
type discriminatorLowering uint8

const (
	// lowersDiscriminator lowers it onto the Model.
	lowersDiscriminator discriminatorLowering = iota
	// leavesDiscriminator leaves it to the Union of the type list the Model is
	// the object variant of, which keeps it unread.
	leavesDiscriminator
)

// lowerModelAt is lowerModel for a Model at at, a type list's object variant's,
// while what it reads of schema it reads where schema is written, at pointer,
// as its properties, kept entries and reports name
// (docs/compilers/openapi.md#type-arrays), its bounds read of flattenedEntries
// too, the list's flattened entries, and the members of conjuncts, the
// conjuncts beside the list, lowering the discriminator schema writes as
// discriminator says.
func lowerModelAt(loweringContext lowering.Ctx, types *compile.Types, depth int, schema *statement.Schema, pointer, at jsontext.Pointer,
	discriminator discriminatorLowering, takes kindSet, flattenedEntries []annotation.FlattenedAllOfEntry, objectConjuncts []objectConjunct,
) (builtPosition, []ir.Diagnostic) {
	var diags []ir.Diagnostic
	// takes names the kinds of the bounds schema and flattenedEntries, the
	// flattened entries a type list's object variant reads, write, of which the
	// Model holds an object's (modelTakes).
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
		diags = append(diags, fillAdditional(loweringContext, types, depth, model, schema, pointer)...)
		diags = append(diags, typeUnevaluatedCatchAll(loweringContext, types, depth, model, schema, pointer)...)
		// Patterns matching a member the object declares apply to it too.
		diags = append(diags, diagCatchAllScope(loweringContext, &model.Unmodeled, catchAllSource{schema: schema, at: pointer, own: true},
			func() composedMembers { return membersOfConjunction(loweringContext, schema) })...)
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
// MapT's schema: its members and their catch-alls, a type naming an object, the
// discriminator model holds, and the value bounds of the kinds held model's
// reader took.
func modelReads(schema *statement.Schema, model *ir.Model, held kindSet) keySet {
	read := objectKeys | typeReadAs(schema, statement.KindObject) | nodeBoundsRead(schema, held, model.Constraints, model.Unmodeled)
	if model.Discriminator != nil {
		read |= keyBit("discriminator")
	}
	return read
}

// objectNode is the node an object lowering yields: the MapT model is when it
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
	loweringContext lowering.Ctx
	types           *compile.Types
	model           *ir.Model
	idx             *merge.ModelPropertyDeclarations
	pointer         jsontext.Pointer
}

// newModelFields returns the fields of model, which holds no property yet,
// lowered in loweringContext and registered with types.
func newModelFields(loweringContext lowering.Ctx, types *compile.Types, model *ir.Model) modelFields {
	return modelFields{loweringContext: loweringContext, types: types, model: model, idx: merge.NewModelPropertyDeclarations(model), pointer: model.Provenance.Pointer}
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
	in, placed := lowering.InDocumentOf(f.loweringContext, at)
	if !placed {
		return false
	}
	_, ok := f.loweredAt(in.IDs().Coordinate(at.Pointer))
	return ok
}

// InDiscriminatorHierarchy reports whether the declaration written at
// provenance, read in its own document, writes a $ref whose run ends on a
// stated schema taking part in a discriminator hierarchy (inHierarchy), as a
// written allOf's choice reads one (selectAllOfBase)
// (merge.FieldDeclarationContext.InDiscriminatorHierarchy). A site place does
// not place takes part in none.
func (f modelFields) InDiscriminatorHierarchy(provenance ir.Provenance) bool {
	in, at, placed := f.place(provenance)
	if !placed {
		return false
	}
	target := refBranchTarget(in, in.Statements().At(at))
	return stated(target) && inHierarchy(in, target)
}

// loweredAt returns the ID of the node lowered at coordinate, and false where
// none was (compile.Types.Lookup).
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
// the compile read records (lowering.InDocumentOf), so a site is read alike
// whichever model's walk asks.
func (f modelFields) place(provenance ir.Provenance) (lowering.Ctx, reftable.DocumentPointer, bool) {
	in, placed := lowering.InDocumentOf(f.loweringContext, provenance)
	return in, in.Position(provenance.Pointer), placed
}

// DeclarationsAdmitAlike is merge.FieldDeclarationContext's: the declarations
// at a and at b admit exactly the same values, each read in its own document
// and dialect (sameMeaning), judged on the nodes the settlement's registry
// holds.
func (f modelFields) DeclarationsAdmitAlike(a, b ir.Provenance) bool {
	return newSameMeaning(f.loweringContext, f.lowered()).declarations(a, b)
}

// NodesAdmitAlike is merge.FieldDeclarationContext.NodesAdmitAlike, judged on
// the nodes the settlement's registry holds (sameMeaning).
func (f modelFields) NodesAdmitAlike(a, b ir.TypeID) bool {
	return newSameMeaning(f.loweringContext, f.lowered()).admitAlike([][2]ir.TypeID{{a, b}})
}

// AnnotationsCarried is merge.FieldDeclarationContext.AnnotationsCarried,
// judged on the nodes the settlement's registry holds (sameMeaning).
func (f modelFields) AnnotationsCarried(kept, other ir.TypeID) merge.AnnotationCarriage {
	return newSameMeaning(f.loweringContext, f.lowered()).annotationsCarried(kept, other)
}

// lowered finds the nodes lowered at a coordinate and those the settlement's
// registry holds, which a judgment of meaning reads.
func (f modelFields) lowered() loweredNodes {
	return loweredNodes{at: f.loweredAt, node: membersOf(f.loweringContext).reg.Lookup}
}

// Admits is merge.FieldDeclarationContext.Admits: what the schema written at
// provenance, read in its own document and dialect, admits of the instances of
// kind, as the run reads its statement (admissionOf), a variant read with every
// schema holding it (variantHolders), by kindAdmission. A site place does not
// place, one holding no schema object, and a read cut short or meeting a
// keyword it does not follow that could refuse a kind (logicKinds) are not
// exact, which keeps the answer a structure had before its source was read.
func (f modelFields) Admits(provenance ir.Provenance, kind merge.JSONInstanceKind) (admits merge.KindAdmission, exact bool) {
	in, at, placed := f.place(provenance)
	if !placed {
		return merge.AdmitsSomeOfKind, false
	}
	schemaStatement := in.Statements().At(at)
	if schemaStatement.Truth != statement.Stated {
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

// kindAdmission is what a read admitting kinds, partial of them in part, admits
// of the instances want names: every one where it admits them and no keyword
// it takes in refuses some (narrowedWithin), none where it admits none, and
// some otherwise, or where want names none, as of the null.
func kindAdmission(kinds, partial, want kindSet) merge.KindAdmission {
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

// variantHolders returns schemaStatement, written at at, and where
// schemaStatement is an entry of a oneOf or an anyOf, every schema an instance
// of that variant also satisfies: the one writing the union, and each holding
// that one in turn as an entry of its allOf or a branch of its union, as a
// distributed variant composes what each writes beside it. A schema
// schemaStatement is an allOf entry of, and no union branch, is no variant, so
// schemaStatement alone is read. Each holder sits two tokens up the pointer, so
// the climb ends within half its tokens.
func variantHolders(loweringContext lowering.Ctx, at reftable.DocumentPointer, schemaStatement *statement.Statement) []*statement.Statement {
	out := []*statement.Statement{schemaStatement}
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
// which schemaStatement, at at, is, with that keyword, and false where
// schemaStatement is no such entry: its pointer ends elsewhere, names an entry
// its holder lacks, or schemaStatement is read elsewhere.
func holderOf(loweringContext lowering.Ctx, at reftable.DocumentPointer, schemaStatement *statement.Statement) (*statement.Statement, string, bool) {
	index, err := strconv.Atoi(at.Pointer.LastToken())
	if err != nil {
		return nil, "", false
	}
	keyword := at.Pointer.Parent().LastToken()
	holder := loweringContext.Statements().At(reftable.DocumentPointer{Doc: at.Doc, Pointer: at.Pointer.Parent().Parent()})
	var entries []statement.Subschema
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

// instanceKinds returns the kinds an instance of kind may be, none for the
// null, which a reader of what a schema admits leaves to nulls.
func instanceKinds(kind merge.JSONInstanceKind) kindSet {
	switch kind {
	case merge.InstanceString:
		return kindString
	case merge.InstanceInteger:
		return kindInteger
	case merge.InstanceNumber:
		return kindNumber
	case merge.InstanceBoolean:
		return kindBoolean
	case merge.InstanceArray:
		return kindArray
	case merge.InstanceObject:
		return kindObject
	default:
		return 0
	}
}

// Mint registers node, the type of the field the declaration at pointer names
// (merge.FieldDeclarationContext.Mint). That pointer denotes the declaration's
// own schema, so node takes the ID of a node no schema occupies
// (ids.ComposedType) and points back at it, as a distributed variant points at
// its branch. The variants of one distributed union fold the same declarations,
// so each mints this one node, alike. A model composes each part where brought
// says, and is noted so its members settle (Members). A node minted where no
// schema is written is placed by the positions it is assembled from
// (assembled).
func (f modelFields) Mint(pointer jsontext.Pointer, node ir.TypeDef, brought, assembled []jsontext.Pointer) ir.TypeID {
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
func fillModelProperties(loweringContext lowering.Ctx, types *compile.Types, depth int, fields modelFields, schema *statement.Schema,
	pointer jsontext.Pointer,
) []ir.Diagnostic {
	var diags []ir.Diagnostic
	for _, statementProperty := range schema.ObjectKeywords().Properties {
		schemaStatement := loweringContext.Statements().Subschema(statementProperty)
		ppointer := pointer + ids.Ptr("properties", statementProperty.Name)
		ref, refDiags := CarriedRef(loweringContext, types, depth, schemaStatement, ppointer)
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
		diags = append(diags, PromoteUse(loweringContext, FallbackKeysForCarrier(loweringContext, schemaStatement, property.Type, ppointer), property.Unmodeled, &property.Deprecation, &property.Secret, &property.Provenance)...)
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
func redeclarationSource(schemaStatement *statement.Statement) merge.DeclarationConstructRenderer {
	return func() (ir.RawValue, error) {
		switch schemaStatement.Truth {
		case statement.Anything, statement.Nothing, statement.Unread:
			return ir.RawValue(strconv.FormatBool(schemaStatement.Truth == statement.Anything)), nil
		default:
			return annotation.RawFromNode(schemaStatement.Node)
		}
	}
}

// requireMembers lands each name of required on model, once model holds every
// own property: as Required on the property of that wire name, never cleared
// once set, and otherwise in model.Requires, once, in the order required names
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
			model.Requires = append(model.Requires, name)
		}
	}
}

// fillAdditional lowers additionalProperties, patternProperties, and
// unevaluatedProperties into the model's openness and catch-all shape
// (docs/compilers/openapi.md#additional-properties).
//
// `additionalProperties: true` types the catch-all as the top type, as `{}`
// does: the two are one schema in JSON Schema, and both state that members
// beyond the declared ones are allowed. Only an absent keyword writes no
// catch-all, unless patterns need one. Neither spelling touches Additional,
// which this sets only for `false` and for an `unevaluatedProperties: false` no
// additionalProperties leaves saying nothing
// (annotation.ClosesAfterComposition).
func fillAdditional(loweringContext lowering.Ctx, types *compile.Types, depth int, model *ir.Model, schema *statement.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
	return fillCatchAll(loweringContext, types, depth, model, schema.ObjectKeywords().AdditionalProperties, schema, pointer, closesAfterComposition(loweringContext, schema))
}

// fillCatchAll is fillAdditional with its sources named: the
// additionalProperties additional, and the patternProperties schema writes,
// both written in the schema object at pointer, and whether an
// unevaluatedProperties: false closes model after composition. A composition
// reads them off the object closing it (fillComposedAdditional).
func fillCatchAll(loweringContext lowering.Ctx, types *compile.Types, depth int, model *ir.Model, additional statement.Subschema,
	schema *statement.Schema, pointer jsontext.Pointer, closes bool,
) []ir.Diagnostic {
	var diags []ir.Diagnostic
	additionalProperties := loweringContext.Statements().Subschema(additional)
	switch {
	case additionalProperties.Truth == statement.Unwritten:
		// Left out, or a null, which states nothing: no catch-all is written.
	case additionalProperties.Truth.ReadsFalse():
		model.Additional = ir.AdditionalClosed
	default:
		ref, refDiags := Ref(loweringContext, types, depth, additionalProperties, pointer+ids.Ptr("additionalProperties"))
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
		model.Additional = ir.AdditionalClosedAfterComposition
	}
	return diags
}

// forbidRest drops from a closed model's catch-all the value typing the keys no
// pattern matches, which the closure allows none of, and the catch-all itself
// when no pattern is left (docs/ir/models.md#catch-alls). Each conjunct of a
// closure beside a catch-all calls it once the closure is decided.
func forbidRest(loweringContext lowering.Ctx, model *ir.Model) {
	if model.Additional != ir.AdditionalClosed || model.AdditionalProperties == nil {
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
func patternProperties(loweringContext lowering.Ctx, types *compile.Types, depth int, schema *statement.Schema, pointer jsontext.Pointer) ([]ir.PatternProperties, []ir.Diagnostic) {
	pp := schema.ObjectKeywords().PatternProperties
	if len(pp) == 0 {
		return nil, nil
	}
	var diags []ir.Diagnostic
	out := make([]ir.PatternProperties, 0, len(pp))
	for _, subschema := range pp {
		ref, refDiags := Ref(loweringContext, types, depth, loweringContext.Statements().Subschema(subschema), pointer+ids.Ptr("patternProperties", subschema.Name))
		diags = append(diags, refDiags...)
		out = append(out, ir.PatternProperties{Pattern: subschema.Name, Value: ref})
	}
	return out, diags
}
