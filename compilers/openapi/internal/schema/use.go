// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"cmp"
	"encoding/json/jsontext"
	"slices"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/promotion"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/compilers/openapi/internal/value"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
	"github.com/dexpace/morphic/ir"
)

// maxFallbackReferenceHops bounds how many $refs one use reads on through
// (styleguide bounded-everything rule), a loop of allOfs each naming the next
// ending on it.
const maxFallbackReferenceHops = 64

// PositionAnnotationSources is what speaks for one position beside the schema
// written there: the entries of its allOf read as written beside it, then what
// it falls back to.
type PositionAnnotationSources struct {
	FlattenedAllOfEntries []annotation.FlattenedAllOfEntry
	// Referents is what the position falls back to, nearest first
	// (docs/compilers/openapi.md#ref-use-site).
	Referents []*schemaast.Schema
	// places[i] is where Referents[i] is written, in whichever document;
	// appendFallbackReferent and appendFallbackReferents write the two
	// together.
	places []referentPlace
	// narrowed is what the position admits where a referent may say more, and nil
	// where every referent's default is taken.
	narrowed *admitted
	// narrowedFrom is the first of Referents past the value set narrowing the
	// position: one before it writes that set or sits beside it, so its default
	// is the position's own, as a plain enum's is.
	narrowedFrom int
	// nullable says the position's reference admits null, whatever narrowed says.
	nullable bool
	// deprecatedBase says the node at the position composes, as its Base, a
	// schema a keyword or a key deprecates, as a decorator over a deprecated
	// target does.
	deprecatedBase bool
}

// Site is u as annotation.Read takes it, for schema, the schema written at the
// position. A position that lost its $ref still reads it, so a Site here is a
// reference site whatever schema writes.
func (u PositionAnnotationSources) Site(schema *schemaast.Schema) annotation.SchemaPositionAnnotationSources {
	return annotation.SchemaPositionAnnotationSources{Kind: annotation.Reference, Node: schema, FlattenedAllOfEntries: u.FlattenedAllOfEntries, Referents: u.Referents}
}

// SiteAt is Site for schema written at pointer, saying what the dialect schema
// is read in spells otherwise, which annotation.Read keeps (dialectIn).
func (u PositionAnnotationSources) SiteAt(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) annotation.SchemaPositionAnnotationSources {
	site := u.Site(schema)
	site.Dialect = dialectIn(loweringContext.Rules().RulesAt(loweringContext.DocPointer(pointer)), schema)
	return site
}

// dialectIn is what schema, read with rules, spells otherwise than 2020-12: the
// keyword naming its identifier, whether the dialect ignores it beside a $ref
// schema writes, as the binder does, whether it defines `dependencies`, and
// whether it reads an `items` list as a tuple (listedTuple).
func dialectIn(rules specrules.SchemaRules, schema *schemaast.Schema) unmodeled.Dialect {
	return unmodeled.Dialect{Identifier: rules.Identifier(), IdentifierIgnored: rules.IgnoresRefFields() && writesRef(schema),
		Dependencies: rules.Defines("dependencies"), ListedTuple: rules.Takes("items", specrules.List)}
}

// writesRef reports whether schema writes a $ref the binder reads as one: a
// string, empty or not, beside its other keywords too
// (schemaast.Schema.PositionRef), or beside those of an allOf entry's rest
// (schemaast.Schema.EntrySiblingRef). A null, a mapping or a list writes none.
func writesRef(schema *schemaast.Schema) bool {
	if schema != nil {
		schema = cmp.Or(schema.PositionRef, schema.EntrySiblingRef, schema)
	}
	node := yamltree.Deref(keyNode(schema, "$ref"))
	return node != nil && node.Kind == yaml.ScalarNode
}

// Default returns the default the nearest schema of u's chain writes for the
// carrier at pointer holding schema, reading the chain hop by hop, and a
// warning at that default's own position where no ir.Value holds it. The
// carrier then takes none: a later hop's default is not what the nearest
// writes.
func (u PositionAnnotationSources) Default(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) (*ir.Value, []ir.Diagnostic) {
	chain := u.Site(schema).Chain()
	own := len(chain) - len(u.Referents) + u.narrowedFrom
	for i, statementSchema := range chain {
		node := statementSchema.Default()
		if node == nil || u.narrowed != nil && i >= own && !u.takes(node) {
			continue
		}
		irValue, err := value.FromNode(node)
		if err != nil {
			return nil, []ir.Diagnostic{diag.Newf(ir.SeverityWarning, diag.UnloweredConstruct, u.defaultAt(loweringContext, i, pointer),
				"default is no value the IR holds, so no property, header or parameter reading it takes one: %s",
				diag.OneLine(err))}
		}
		return &irValue, nil
	}
	return nil, nil
}

// defaultAt places the default the schema at index i of u.Site's chain writes,
// for the carrier at pointer: the site's own, a flattened entry's, or a
// referent's where it is written, in whichever document. A referent the
// bindings place nowhere is reported at the carrier, which reads it.
func (u PositionAnnotationSources) defaultAt(loweringContext schemactx.Context, i int, pointer jsontext.Pointer) ir.Provenance {
	switch entryIndex := i - 1; {
	case i == 0:
		return loweringContext.Place().At(jsonpointer.Append(pointer, "default"))
	case entryIndex < len(u.FlattenedAllOfEntries):
		return loweringContext.Place().At(jsonpointer.Append(u.FlattenedAllOfEntries[entryIndex].At, "default"))
	}
	refIndex := i - 1 - len(u.FlattenedAllOfEntries)
	if refIndex >= len(u.places) || !u.places[refIndex].known {
		return loweringContext.Place().At(pointer)
	}
	at := u.places[refIndex]
	return at.doc.At(jsonpointer.Append(at.pointer, "default"))
}

// takes reports whether the position admits node: the narrowing does, or node
// is the null its reference admits.
func (u PositionAnnotationSources) takes(node *yaml.Node) bool {
	return u.narrowed.takes(node) || (u.nullable && isNullValue(node))
}

// fallbackKeys returns what the mapped keys of what u falls back to lend its
// position. They are read along the chain its keywords are, nearest first
// (Referents): the nearest deprecated, by a keyword or a key, lends its
// members, any stating a deprecation by a key states it of the use, and any
// asking for redaction asks it of the use. No `deprecated` withdraws them, as
// none withdraws another's keyword (annotation.EffectiveDeprecated).
func (u PositionAnnotationSources) fallbackKeys(loweringContext schemactx.Context) promotion.Referent {
	from := promotion.Referent{HasBaseDeprecation: u.deprecatedBase}
	fallbackReferent := false
	for _, schema := range u.Referents {
		read := keysOf(loweringContext, schema)
		from.Redacted = from.Redacted || read.Redacted
		from.Deprecated = from.Deprecated || read.Deprecated
		deprecated := deprecates(schema)
		from.HasBaseDeprecation = from.HasBaseDeprecation || deprecated
		if !fallbackReferent && (read.Deprecated || deprecated) {
			from.Members, fallbackReferent = read.Members, true
		}
	}
	return from
}

// deprecates reports whether schema writes `deprecated: true`, which a `false`
// or none does not.
func deprecates(schema *schemaast.Schema) bool {
	return schema != nil && schema.Annotations != nil && schema.Annotations.Deprecated != nil && *schema.Annotations.Deprecated
}

// keysOf reads what the mapped keys of schema, a schema a use falls back to,
// lend it, as the policy answers once for each schema
// (promotion.Promoter.Referent).
func keysOf(loweringContext schemactx.Context, schema *schemaast.Schema) promotion.Referent {
	promoter := loweringContext.Promoter()
	return promoter.Referent(schema, deprecates(schema), func() ir.Unmodeled {
		if schema == nil {
			return nil
		}
		return annotation.SchemaExtensionsNamed(schema.Extensions, promoter.Keys())
	})
}

// readThroughAllOfReference is how a use of a schema reads past it, into the
// one $ref its allOf writes (throughRef).
type readThroughAllOfReference struct {
	// admits is what the schema admits, read only where narrows says it is less
	// than ref admits: a default no narrowing excludes reads as beside a $ref.
	admits admitted
	// ref is nil for a refinement writing no $ref.
	ref *schemaast.NormalizedSchema
	// lost marks a ref the position does not lower to, so no Base reaches it.
	passedOver bool
	// narrows reports that the schema admits less than ref admits, so admits
	// is read.
	narrows bool
}

// readThroughAllOfReferenceOf returns the read-through of schema, written at
// pointer, and false for a schema a use does not read past.
func readThroughAllOfReferenceOf(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer) (readThroughAllOfReference, bool) {
	if refinement, refined := refinementOf(loweringContext, schema, pointer); refined {
		allOfReadThrough := readThroughAllOfReference{admits: refinement.admittedTogether}
		if refinement.ref != nil {
			allOfReadThrough.ref, allOfReadThrough.passedOver = refinement.ref.schema, !refinement.principalIs(*refinement.ref)
			allOfReadThrough.narrows = allOfReadThrough.passedOver || refinement.loweredAdmits.narrowedTo(refinement.admittedTogether)
		}
		return allOfReadThrough, true
	}
	ref := throughRef(loweringContext, schema)
	if ref == nil {
		return readThroughAllOfReference{}, false
	}
	if slices.Contains(dispatchOf(schema).skipped, "allOf") {
		admissionReader := newAdmissionReaderFor(loweringContext, schema)
		return readThroughAllOfReference{ref: ref, passedOver: true, admits: admissionReader.written(schema, admissionReader.nullable), narrows: true}, true
	}
	return readThroughAllOfReference{ref: ref}, true
}

// throughRef returns the $ref a use of schema reads on through, or nil: that of
// an allOf an enum or a const beside it passed over, the one a refinement reads
// through (readThrough), or that of a decorator, an allOf composing one $ref
// beside nothing an object holds (decoratesOnly). A union beside a composing
// allOf is distributed across it or kept beside it, so that allOf lends
// nothing. It reads the source and its bindings alone, since a chain asks it of
// every hop.
func throughRef(loweringContext schemactx.Context, schema *schemaast.Schema) *schemaast.NormalizedSchema {
	refs := slices.Collect(allOfRefEntries(loweringContext, schema))
	if slices.Contains(dispatchOf(schema).skipped, "allOf") {
		if len(refs) != 1 {
			return nil
		}
		return refs[0]
	}
	decision := decisionOf(loweringContext, schema)
	if _, refines := decisionRefines(decision); refines {
		i, readsThrough := namedEntry(decisionRef(decision))
		if !readsThrough {
			return nil
		}
		return loweringContext.Statements().Read(loweringContext.Statements().Read(schema).Entries[i].Schema)
	}
	if len(refs) != 1 || !writesConjuncts(schema) || declaresUnion(schema) || !decoratesOnly(loweringContext, schema) {
		return nil
	}
	return refs[0]
}

// decoratesOnly reports whether schema and each entry of its allOf write
// nothing an object holds of its own: no shape keyword claiming an object
// (shapeKinds), and no entry the composition reads apart, a `false` or one
// nested past the flattening depth.
func decoratesOnly(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	comp := allOfEntries(loweringContext, schema, "")
	if shapeKinds(schema)&kindObject != 0 || !refinableEntries(comp.entries) {
		return false
	}
	return !slices.ContainsFunc(comp.entries, func(entry allOfEntry) bool {
		return entry.schema.Ref == nil && shapeKinds(entry.schema.Schema)&kindObject != 0
	})
}

// referenceReferentsNearestFirst returns what read's $ref says of a use,
// nearest first, as a PositionAnnotationSources's referents: what is written beside it, then what it
// lands on lends.
func (read readThroughAllOfReference) referenceReferentsNearestFirst(loweringContext schemactx.Context) PositionAnnotationSources {
	var use PositionAnnotationSources
	use.appendFallbackReferent(read.ref.Schema, placeOf(loweringContext, read.ref))
	use.appendFallbackReferents(fallbackAnnotationsOf(loweringContext, declared(loweringContext, read.ref)))
	return use
}

// ResolvePositionAnnotationSources reads what speaks for a carrier holding schemaStatement at pointer,
// which lowered to typeRef: what a $ref names, or what
// readThroughAllOfReferenceOf reads on through, an inline principal speaking as
// a flattened entry, as its node sits at the position. A composition throughRef
// reads no $ref through lends nothing: its Model holds what it composes as Base
// and Mixins.
func ResolvePositionAnnotationSources(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema, typeRef ir.TypeRef, pointer jsontext.Pointer) PositionAnnotationSources {
	if schemaStatement.Ref != nil {
		use := fallbackAnnotationsOf(loweringContext, declared(loweringContext, schemaStatement))
		use.nullable = typeRef.Nullable
		return use
	}
	used := PositionAnnotationSources{FlattenedAllOfEntries: positionFlattenedEntries(loweringContext, schemaStatement.Schema, pointer, typeRef), nullable: typeRef.Nullable}
	readThroughAllOfReference, ok := readThroughAllOfReferenceOf(loweringContext, schemaStatement.Schema, pointer)
	if !ok {
		return used
	}
	if readThroughAllOfReference.ref == nil {
		return used
	}
	used.narrowedFrom = len(used.Referents)
	used.appendFallbackReferents(readThroughAllOfReference.referenceReferentsNearestFirst(loweringContext))
	if readThroughAllOfReference.narrows {
		used.narrowed = &readThroughAllOfReference.admits
	}
	return used
}

// nodeUse reads what speaks for the node a position owns at pointer, which
// lowered to target. A Base reaches what a $ref says, so the node falls back
// only to a $ref its lowering lost; of one its Base holds, it reads only
// whether a keyword or a key along it deprecates the node, which the node's own
// member keys then annotate (promotion.Referent.HasBaseDeprecation).
func nodeUse(loweringContext schemactx.Context, schema *schemaast.Schema, pointer jsontext.Pointer, target ir.TypeRef) PositionAnnotationSources {
	use := PositionAnnotationSources{FlattenedAllOfEntries: positionFlattenedEntries(loweringContext, schema, pointer, target)}
	readThroughAllOfReference, ok := readThroughAllOfReferenceOf(loweringContext, schema, pointer)
	switch {
	case !ok:
	case readThroughAllOfReference.passedOver:
		use.appendFallbackReferents(readThroughAllOfReference.referenceReferentsNearestFirst(loweringContext))
	case readThroughAllOfReference.ref != nil:
		use.deprecatedBase = deprecatedBaseOf(loweringContext, readThroughAllOfReference.ref)
	}
	return use
}

// deprecatedBaseOf reports whether ref (or anything its fallback chain reaches)
// is deprecated by keyword or promoter key.
func deprecatedBaseOf(loweringContext schemactx.Context, ref *schemaast.NormalizedSchema) bool {
	store := schemaRunStoresOf(loweringContext).deprecatedBase
	if got, settled := store[ref]; settled {
		return got
	}
	edges := map[*schemaast.NormalizedSchema][]*schemaast.NormalizedSchema{}
	walkComponentsIn(statementWalkPool(loweringContext), ref,
		func(from *schemaast.NormalizedSchema) []*schemaast.NormalizedSchema {
			next := fallbackDeprecationEdges(loweringContext, from)
			edges[from] = next
			return next
		},
		func(next *schemaast.NormalizedSchema) bool { _, settled := store[next]; return settled },
		func(component closedComponent[*schemaast.NormalizedSchema]) {
			dep := false
			for _, member := range component.members {
				if stated(member.Schema) && (deprecates(member.Schema) || keysOf(loweringContext, member.Schema).Deprecated) {
					dep = true
				}
				for _, edge := range edges[member] {
					if store[edge] {
						dep = true
					}
				}
			}
			for _, member := range component.members {
				store[member] = dep
				delete(edges, member)
			}
		})
	return store[ref]
}

// fallbackDeprecationEdges returns the statements from's fallback chain visits
// directly: its $ref target if resolved, else its lending entries and
// throughRef.
func fallbackDeprecationEdges(loweringContext schemactx.Context, from *schemaast.NormalizedSchema) []*schemaast.NormalizedSchema {
	if from == nil || from.Form != schemaast.FormObject {
		return nil
	}
	if from.Ref != nil {
		if from.Ref.Bound && from.Ref.Entry.Chain.Status != reftable.Resolved {
			return nil
		}
		if next, _ := declaredOf(loweringContext, from); next != nil {
			return []*schemaast.NormalizedSchema{next}
		}
		return nil
	}
	var out []*schemaast.NormalizedSchema
	for _, entry := range lendingEntries(loweringContext, from.Schema) {
		out = append(out, entry.schema)
	}
	if through := throughRef(loweringContext, from.Schema); through != nil {
		out = append(out, through)
	}
	return out
}

// fallbackStore caches fallbackAnnotationsOf per schema so chains of bare $refs
// backfill every hop in a single O(N) walk.
type fallbackStore struct {
	of    map[*schemaast.Schema]PositionAnnotationSources
	reads int
	hops  int
}

// fallbackAnnotationsOf reads what schemaStatement, the schema a $ref lands on,
// lends a use of it, nearest first: each hop of the chain of $refs from
// schemaStatement that writes more than its $ref, the schema the chain ends on,
// the entries of its allOf that fold (lendingEntries), and past a refinement, a
// decorator or a narrowing enum whatever its own $ref lends in turn. Only that
// end is read for what it admits, so the narrowing starts past its entries.
// Every $ref landing on schemaStatement asks, so it is read once a run.
func fallbackAnnotationsOf(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) PositionAnnotationSources {
	store := &schemaRunStoresOf(loweringContext).fallback
	if cached, ok := store.of[schemaStatement.Schema]; ok {
		return cached
	}
	if ref := schemaStatement.Ref; ref != nil && ref.Bound && ref.Entry.Chain.Status != reftable.Resolved && !writesMoreThanRef(schemaStatement.Schema) {
		store.of[schemaStatement.Schema] = PositionAnnotationSources{}
		return PositionAnnotationSources{}
	}
	var bareHops []*schemaast.Schema
	current := schemaStatement
	for current != nil && current.Ref != nil && !writesMoreThanRef(current.Schema) {
		store.hops++
		if _, cached := store.of[current.Schema]; cached {
			break
		}
		bareHops = append(bareHops, current.Schema)
		next, _ := declaredOf(loweringContext, current)
		current = next
	}
	var result PositionAnnotationSources
	if current != nil {
		if cached, ok := store.of[current.Schema]; ok {
			result = cached
		} else {
			store.reads++
			result = readLent(loweringContext, current)
			store.of[current.Schema] = result
		}
	}
	for _, hop := range bareHops {
		store.of[hop] = result
	}
	return result
}

// readLent reads what fallbackAnnotationsOf remembers. A run of aliases is read
// within one turn, so only the read-throughs throughRef reads spend
// maxFallbackReferenceHops, and revisiting a statement stops immediately.
func readLent(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) PositionAnnotationSources {
	var use PositionAnnotationSources
	seen := map[*schemaast.NormalizedSchema]bool{}
	for turn := range maxFallbackReferenceHops {
		if schemaStatement == nil || seen[schemaStatement] {
			break
		}
		seen[schemaStatement] = true
		schema, ok := use.appendFallbackChainRun(loweringContext, schemaStatement)
		if !ok {
			break
		}
		if turn == 0 {
			use.narrowTo(loweringContext, schema)
		}
		through := throughRef(loweringContext, schema)
		if through == nil {
			break
		}
		use.appendFallbackReferent(through.Schema, placeOf(loweringContext, through))
		schemaStatement = declared(loweringContext, through)
	}
	return use
}

// appendFallbackChainRun appends to u.Referents each alias of the run of $refs
// schemaStatement starts that writes more than its $ref, then the schema the
// run ends on and its lending entries, and returns that schema. It is false,
// the run lending nothing past what it appended, where the run ends on no
// schema, as a chain that loops or fails does.
func (u *PositionAnnotationSources) appendFallbackChainRun(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) (*schemaast.Schema, bool) {
	if ref := schemaStatement.Ref; ref != nil && ref.Bound && ref.Entry.Chain.Status != reftable.Resolved {
		return nil, false
	}
	for step := range refChain(loweringContext, schemaStatement) {
		written := step.statement
		if written == nil || written.Form != schemaast.FormObject {
			break
		}
		if written.Ref == nil || writesMoreThanRef(written.Schema) {
			at := placeOf(loweringContext, written)
			u.appendFallbackReferent(written.Schema, at)
			u.lendEntries(loweringContext, written.Schema, at)
		}
		if written.Ref == nil {
			return written.Schema, true
		}
	}
	return nil, false
}

// narrowTo has u admit what schema admits where schema, the end of the first
// run of a chain, narrows what its own $ref admits: past it, a referent's
// default is taken only where schema admits it.
func (u *PositionAnnotationSources) narrowTo(loweringContext schemactx.Context, schema *schemaast.Schema) {
	if readThroughAllOfReference, ok := readThroughAllOfReferenceOf(loweringContext, schema, ""); ok && readThroughAllOfReference.narrows {
		u.narrowed, u.narrowedFrom = &readThroughAllOfReference.admits, len(u.Referents)
	}
}

// appendFallbackReferent appends schema, written at, to what u falls back to.
// It and appendFallbackReferents are the only conjuncts of Referents and
// places, which keep each referent's place at its index.
func (u *PositionAnnotationSources) appendFallbackReferent(schema *schemaast.Schema, at referentPlace) {
	u.Referents = append(u.Referents, schema)
	u.places = append(u.places, at)
}

// appendFallbackReferents appends what from falls back to, each referent with
// its place, to what u falls back to.
func (u *PositionAnnotationSources) appendFallbackReferents(from PositionAnnotationSources) {
	u.Referents = append(u.Referents, from.Referents...)
	u.places = append(u.places, from.places...)
}

// lendEntries appends the lending entries of s, written at, each placed
// beneath it.
func (u *PositionAnnotationSources) lendEntries(loweringContext schemactx.Context, schema *schemaast.Schema, at referentPlace) {
	for _, entry := range lendingEntries(loweringContext, schema) {
		u.appendFallbackReferent(entry.schema.Schema, at.beneath(entry.pointer))
	}
}

// writesMoreThanRef reports whether schema, a schema writing a $ref, writes
// anything else, which a use reads; one writing its $ref alone lends nothing.
func writesMoreThanRef(schema *schemaast.Schema) bool {
	node := schema.Node
	return schema.Form != schemaast.FormObject || node == nil || node.Kind != yaml.MappingNode || len(node.Content) > 2
}

// referentPlace is where a referent is written: the document placing it and the
// pointer there, unknown where the bindings place none.
type referentPlace struct {
	doc     provenance.DocLocator
	pointer jsontext.Pointer
	known   bool
}

// placeOf returns where the bindings read schemaStatement, unknown for a schema
// they do not know or a document the compile did not read.
func placeOf(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) referentPlace {
	documentPointer, known := siteOf(schemaStatement.Schema)
	in, read := schemactx.InDocument(loweringContext, documentPointer.Doc)
	return referentPlace{doc: in.Place(), pointer: documentPointer.Pointer, known: known && read}
}

// beneath returns the place of what is written at below, relative to referent,
// and unknown where referent is.
func (referent referentPlace) beneath(below jsontext.Pointer) referentPlace {
	referent.pointer += below
	return referent
}

// DecidingSchema returns the schema deciding what s lowers to, s itself or, past
// a refinement, its principal's, for a reader of the shape alone. A principal
// owning a node, a $ref or a narrower inline entry, is what the position is.
func DecidingSchema(loweringContext schemactx.Context, schema *schemaast.Schema) *schemaast.Schema {
	for range maxFallbackReferenceHops {
		decision := decisionOf(loweringContext, schema)
		_, refines := decisionRefines(decision)
		i, principalIsEntry := namedEntry(decisionPrincipal(decision))
		if !refines || !principalIsEntry {
			// A principal the keywords beside the allOf are is schema's own.
			break
		}
		principal := loweringContext.Statements().Read(loweringContext.Statements().Read(schema).Entries[i].Schema)
		schema = principal.Schema
		if principal.Ref != nil {
			schema = refBranchTarget(loweringContext, principal)
		}
	}
	return schema
}
