// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"cmp"
	"encoding/json/jsontext"
	"iter"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/merge"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// lowerAllOf hoists an allOf schema as a Model, classifying each entry per
// docs/compilers/openapi.md#allof-classification, which also says which
// entries are flattened first. Inline entries contribute their properties,
// with provenance into their source entry.
//
// Value constraints written beside the allOf (minProperties, ...), or on an entry
// that folds, are read as lowerModelAt reads a plain object's, on the same field,
// not Unmodeled (GitHub #407). A composition that leaves only a
// catch-all is a map, as a plain object's is (objectNode). Where discriminated is
// false, a union the model composes, mixin where not nil, took s's discriminator
// (lowerSubtypeUnion). when may defer registering it (composeOneReference).
func lowerAllOf(loweringContext lowering.Ctx, types *compile.Types, depth int, schema *statement.Schema, pointer jsontext.Pointer, discriminated bool, mixin *loweredUnionSite,
	when registration,
) (builtPosition, []ir.Diagnostic) {
	if built, diags, composed := composeOneReference(loweringContext, types, depth, schema, pointer, discriminated, mixin, when); composed {
		return built, diags
	}
	var diags []ir.Diagnostic
	var pendingKeeps annotation.PendingKeeps
	built := internNode(loweringContext, types, pointer, func(common ir.TypeCommon) (ir.TypeDef, keySet) {
		// The one flattened list; the readers composeModel calls take it, not
		// schema.
		typeDef, read, modelDiags := composeModel(loweringContext, types, depth, schema, pointer, discriminated, common, readAllOf(loweringContext, schema, pointer), &pendingKeeps)
		diags = modelDiags
		diags = append(diags, composeMixin(loweringContext, types, depth, typeDef, mixin, pointer)...)
		return typeDef, read
	})
	built.pendingKeeps.AddAll(pendingKeeps)
	return built, diags
}

// registration is when a node the walk builds is registered: at its build, as
// a node is wherever a revisit may meet it, or once the frame lowering its
// position has finished it and judged what it holds (schemaBody, hoistHolding).
type registration bool

const (
	registeredAtBuild      registration = false
	registeredWhenFinished registration = true
)

// composeOneReference builds, on no registry, the Model schema, written at
// pointer, composes where it is one reference and what is written beside it
// (composesOneReference), when is registeredWhenFinished and no union is mixed
// in, for the frame lowering the position to register it where it holds
// anything (schemaBody). It reports false where it builds none.
func composeOneReference(loweringContext lowering.Ctx, types *compile.Types, depth int, schema *statement.Schema, pointer jsontext.Pointer, discriminated bool,
	mixin *loweredUnionSite, when registration,
) (builtPosition, []ir.Diagnostic, bool) {
	if when != registeredWhenFinished || mixin != nil {
		return builtPosition{}, nil, false
	}
	comp := readAllOf(loweringContext, schema, pointer)
	if !composesOneReference(loweringContext, schema, comp) {
		return builtPosition{}, nil, false
	}
	common := commonFor(loweringContext, loweringContext.IDs().ForPointer(pointer), pointer)
	built := builtPosition{id: common.ID, pending: true}
	typeDef, read, diags := composeModel(loweringContext, types, depth, schema, pointer, discriminated, common, comp, &built.pendingKeeps)
	built.node, built.read, built.closesAfterComposition = typeDef, read, closedAfterComposition(typeDef)
	return built, diags, true
}

// composesOneReference reports whether comp, the conjuncts of schema, is one
// $ref and what is written beside it, lowering to an object alone, whose Model
// holds nothing but its Base where the keywords beside keep nothing: that
// position then lowers as the reference alone does, and a node built for it
// elsewhere is that same Model (buildOwnNode). A read cut short composes
// whatever it holds.
func composesOneReference(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition) bool {
	if len(comp.entries) != 1 || comp.entries[0].schema.Ref == nil {
		return false
	}
	kinds, _ := lowersTo(loweringContext, loweringContext.Statements().Read(schema))
	return kinds == kindObject
}

// composeModel builds the Model of schema, written at pointer, composing comp,
// its flattened conjuncts, adding to pendingKeeps what its entries keep beside
// it, and returns what it read of schema.
func composeModel(loweringContext lowering.Ctx, types *compile.Types, depth int, schema *statement.Schema, pointer jsontext.Pointer,
	discriminated bool, common ir.TypeCommon, comp allOfComposition, pendingKeeps *annotation.PendingKeeps,
) (ir.TypeDef, keySet, []ir.Diagnostic) {
	if bottomAt(loweringContext, schema) {
		return composeBottom(loweringContext, schema, common, comp, pointer)
	}
	if _, inferred := lowersTo(loweringContext, loweringContext.Statements().Read(schema)); inferred || decisionOf(loweringContext, schema).inferred {
		// No conjunct declares the kind: the model is one by the
		// kind-inference policy's reading of their shape keywords, those
		// outside every union where a $ref beside them admits every kind.
		common.Provenance.Inferred = ir.JoinInferred(common.Provenance.Inferred, lowering.KindInferenceHeuristic)
	}
	cons, diags := ConstraintsOf(loweringContext, &common.Unmodeled, schema, positionFlattenedEntries(loweringContext, schema, pointer, ir.TypeRef{}), pointer, comp.homes.value)
	model := &ir.Model{TypeCommon: common, Constraints: cons}
	diags = append(diags, diagDisjointConjuncts(loweringContext, schema, comp, composedShape)...)
	fields := newModelFields(loweringContext, types, model)
	base, hasBase := selectAllOfBase(loweringContext, comp.entries, schema, common.ID)
	diags = append(diags, fillAllOf(loweringContext, types, depth, model, fields, comp, schema, base, hasBase, pendingKeeps)...)
	addWritingPendingKeeps(loweringContext, pendingKeeps, schema, comp, comp.kept, nil, textBoundIntersection{})
	if !propertiesRestated(loweringContext, schema, comp) {
		diags = append(diags, fillModelProperties(loweringContext, types, depth, fields, schema, pointer)...)
	}
	requireMembers(model, compositionRequired(schema.ObjectKeywords().Required, comp))
	diags = append(diags, fillComposedAdditional(loweringContext, types, depth, model, schema, comp)...)
	diags = append(diags, typeUnevaluatedCatchAll(loweringContext, types, depth, model, schema, comp.pointer)...)
	diags = append(diags, diagComposedCatchAll(loweringContext, model, schema, comp)...)
	addFalseEntryPendingKeeps(loweringContext, pendingKeeps, comp)
	diags = append(diags, applyFalseEntries(loweringContext, model, comp)...)
	if discriminated {
		written := modelDiscriminator(loweringContext, schema)
		discriminator, discDiags := lowerDiscriminator(loweringContext, types, written.discriminator, pointer+written.rel, model, nil)
		diags = append(diags, discDiags...)
		model.Discriminator = discriminator
		holdModelDiscriminator(loweringContext, types, written, pointer, model)
	}
	var first *statement.Schema // the base's hierarchy tags the model first
	if hasBase {
		first = refBranchTarget(loweringContext, comp.entries[base].schema)
	}
	tag, tagDiags := subtypeDiscriminatorValue(loweringContext, schema, common.ID, pointer, first)
	model.DiscriminatorValue = tag.value
	diags = append(diags, tagDiags...)
	deferSubtypeTag(loweringContext, types, tag, common.ID, pointer)
	return objectNode(model), modelReads(schema, model, comp.homes.value), diags
}

// composeBottom builds the bottom of an allOf whose conjuncts' kinds share
// none, written at pointer: the closed Model with no member a `false` schema
// lowers to, which reads none of the keywords beside the allOf, so each is kept
// under its own key, and keeps each entry written there whole under its entry
// key, a $ref written beside nothing else as a refinement keeps one it passes
// over (docs/compilers/openapi.md#allof-refinement). The conjuncts sharing no
// value, which schema writes, are reported at pointer.
func composeBottom(loweringContext lowering.Ctx, schema *statement.Schema, common ir.TypeCommon, comp allOfComposition, pointer jsontext.Pointer,
) (ir.TypeDef, keySet, []ir.Diagnostic) {
	model := &ir.Model{TypeCommon: common, Additional: ir.AdditionalClosed}
	diags := diagDisjointConjuncts(loweringContext, schema, comp, bottomShape)
	whole := map[jsontext.Pointer]bool{}
	for _, entry := range comp.entries {
		if entry.schema.Ref == nil && entry.pointer.Parent() == pointer+"/allOf" && !dropsAllBeside(entry) {
			whole[entry.pointer] = true
		}
	}
	var refs []keptRefEntry
	for _, entry := range comp.entries {
		switch {
		case entry.pointer != pointer && entry.pointer.Parent() != pointer+"/allOf":
			// A flattened wrapper's entries are kept with it; a $ref beside the
			// keywords is an entry at the position itself.
		case entry.schema.Ref != nil && !whole[entry.pointer]:
			refs = append(refs, keptRefEntry{entry: entry})
		case entry.schema.Ref == nil && !dropsAllBeside(entry):
			node := entry.schema.Node
			if entry.schema.WrittenBeside != nil {
				// An entry writing a $ref beside other keys is kept once, as
				// written, its reference among them.
				node = heldAt(loweringContext, entry.pointer).Node
			}
			_, keptDiags := keepNode(loweringContext, &model.Unmodeled, comp.entryKey(entry.pointer),
				node, ir.ReasonDegradedLowering, entry.pointer)
			diags = append(diags, keptDiags...)
		}
	}
	_, refDiags := keepRefConjuncts(loweringContext, &model.Unmodeled, refs, pointer)
	return model, 0, append(diags, refDiags...)
}

// dropsAllBeside reports whether entry is what an allOf entry writes beside a
// $ref (besideRef) and writes only vendor extensions no JSON holds
// (annotation.ExtensionNoJSONHolds), which every keeping leaves out, so the
// entry reads as its twin writing the $ref alone.
func dropsAllBeside(entry allOfEntry) bool {
	return besideRef(entry) && !slices.ContainsFunc(entry.schema.Keys, func(key statement.Key) bool {
		return !annotation.ExtensionNoJSONHolds(entry.schema.Schema, key.Name)
	})
}

// writesBeside reports whether the $ref entry of a written at pointer writes
// beside its reference anything a keeping holds (dropsAllBeside).
func (a allOfComposition) writesBeside(pointer jsontext.Pointer) bool {
	return slices.ContainsFunc(a.entries, func(entry allOfEntry) bool {
		return entry.pointer == pointer && besideRef(entry) && !dropsAllBeside(entry)
	})
}

// allOfEntry is one inline-or-ref entry of an allOf composition after nested
// wrappers are flattened into the list (GitHub #599).
type allOfEntry struct {
	schema *statement.Statement
	// pointer is where the entry was written, never rewritten to a flat index:
	// property IDs, provenance, diagnostics, the entry's Unmodeled key
	// (entryKey) and its name (lowering.NameAt) all derive from it.
	pointer jsontext.Pointer
	// wrapper marks a flattened wrapper, which contributes its properties and
	// required list, and is kept verbatim only for what else it writes.
	wrapper bool
	// capped marks an inline entry whose allOf was not flattened because it sits
	// past statement.MaxFlattenDepth, so the diagnostic can say why it was kept.
	capped bool
	// split marks the reference of an entry writing one beside other keys,
	// which the statement lists apart from them (statement.Entry.Split).
	split bool
}

// allOfComposition is the flattened allOf of the schema written at pointer: its
// entries, each with the pointer it was written at. A reader that takes it
// cannot reach the unflattened list.
type allOfComposition struct {
	pointer jsontext.Pointer
	entries []allOfEntry
	// entryAt is each entry's index in entries by the pointer it was written
	// at, built with them (newAllOfComposition), so finding an entry's site
	// is a lookup: scanning entries for each entry is quadratic in them.
	entryAt map[jsontext.Pointer]int
	// disjoint names what each conjunct states where the schema draws the
	// warning docs/compilers/openapi.md#allof-disjoint-conjuncts describes, and
	// is nil otherwise (readAllOf).
	disjoint []string
	// speaks marks each entry that folds at the position (allOfEntryFoldingOf),
	// and rebased each whose folding keywords write a relative $ref it reads
	// against another base, so it does not. They are nil where the allOf is not
	// what the position lowers (allOfDecides).
	entryFoldsIntoPosition []bool
	rebased                []bool
	// apart is, by index, what each entry's conjuncts write otherwise, which
	// does not fold (allOfEntryFolding.apart).
	apart []map[string]bool
	// conjoins is the pointer of the entry whose union the position lowers,
	// distributing it across its variants (entryUnion), whose merge consumes it,
	// and empty where no entry's is.
	conjoins jsontext.Pointer
	// mixinKeeps are the unions a routed subtype passes over, which the Union
	// it composes as a mixin keeps, so no entry writing one keeps it as
	// unread keywords (mixinPassedUnions).
	mixinKeeps []conjunctionUnion
	// homes are the bounds the Model composing the entries holds of its flattened
	// entries, decided here once: the value bounds of the types the position
	// admits (boundKinds) that it takes (modelTakes), read alike by the Model, the
	// keeping of its entries' unread keywords (folds) and the variants it composes
	// (composedBody), so an entry's bound folds where they take it.
	homes boundHomes
	// catchAll names the schema object whose additionalProperties and
	// patternProperties the Model composing the entries types (catchAllSourceOf).
	catchAll catchAllSource
	// kept is what each inline entry keeps verbatim beside the Model
	// composing them, by index (entryKeeps).
	kept []keptEntry
	// discriminatorConjunct is the inline entry whose discriminator the Model
	// composing the entries holds (modelDiscriminator), nil for none.
	discriminatorConjunct *statement.Schema
}

// folding is what a's entries fold at the position, as allOfEntryFoldingOf
// read it where the allOf decides there.
func (a allOfComposition) folding() allOfEntryFolding {
	return allOfEntryFolding{entryFoldsIntoPosition: a.entryFoldsIntoPosition, rebased: a.rebased, apart: a.apart}
}

// allOfEntries returns the entries of s's allOf as its statement flattens
// them (statement.Statement.Entries), each with the pointer it was written at,
// under the schema written at pointer. allOf is associative, so the list
// classifies exactly as its flat spelling would.
func allOfEntries(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) allOfComposition {
	entries := loweringContext.Statements().Read(schema).Entries
	out := make([]allOfEntry, 0, len(entries))
	for _, allOfConjunct := range entries {
		out = append(out, allOfEntry{
			schema: loweringContext.Statements().Read(allOfConjunct.Schema), pointer: pointer + allOfConjunct.Rel, wrapper: allOfConjunct.Wrapper, capped: allOfConjunct.Capped, split: allOfConjunct.Split,
		})
	}
	return newAllOfComposition(pointer, out)
}

// newAllOfComposition is the composition of entries under the schema written
// at pointer, each indexed by the pointer it was written at.
func newAllOfComposition(pointer jsontext.Pointer, entries []allOfEntry) allOfComposition {
	entryAt := make(map[jsontext.Pointer]int, len(entries))
	for i, entry := range entries {
		if _, seen := entryAt[entry.pointer]; !seen {
			entryAt[entry.pointer] = i
		}
	}
	return allOfComposition{pointer: pointer, entries: entries, entryAt: entryAt}
}

// entryIndex is the index in a.entries of the entry written at pointer, and
// false where none is.
func (a allOfComposition) entryIndex(pointer jsontext.Pointer) (int, bool) {
	i, found := a.entryAt[pointer]
	return i, found
}

// readAllOf is allOfEntries of the schema written at pointer, with what its
// conjuncts jointly admit read and, where the allOf is what the position
// lowers, which entries fold there (allOfEntryFoldingOf) and which writes the
// union the position lowers (entryUnion), for a lowering that composes it. That
// gate is positionFlattenedEntries', so an entry gives up a keyword only where
// a reader of the position takes it up; both composers pass it, and the report
// of an allOf the choice passed over does not.
func readAllOf(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) allOfComposition {
	comp := allOfEntries(loweringContext, schema, pointer)
	comp.disjoint = disjointNames(loweringContext, schema, comp)
	comp.homes = boundHomes{value: modelTakes(boundKinds(loweringContext, schema))}
	comp.catchAll = catchAllSourceOf(schema, comp)
	if allOfDecides(loweringContext, schema) {
		allOfEntryFolding := allOfEntryFoldingOf(loweringContext, schema)
		comp.entryFoldsIntoPosition, comp.rebased, comp.apart = allOfEntryFolding.entryFoldsIntoPosition, allOfEntryFolding.rebased, allOfEntryFolding.apart
	}
	if unionSite, _, ok := entryUnion(loweringContext, schema, pointer); ok {
		comp.conjoins = unionSite.pointer
	}
	comp.mixinKeeps = mixinPassedUnions(loweringContext, schema)
	if written := modelDiscriminator(loweringContext, schema); written.conjunctSchema != schema {
		comp.discriminatorConjunct = written.conjunctSchema
	}
	comp.kept = entryKeeps(loweringContext, schema, comp, func(i int) []string { return compositionUnreadKeywords(loweringContext, schema, comp, i) },
		comp.folding(), catchAllKeyword)
	return comp
}

// allOfRefEntries yields the statements of the $ref entries of s's allOf
// after flattening: the view an ancestor walk needs, which reads no pointer.
func allOfRefEntries(loweringContext lowering.Ctx, schema *statement.Schema) iter.Seq[*statement.Statement] {
	return func(yield func(*statement.Statement) bool) {
		for _, allOfConjunct := range loweringContext.Statements().Read(schema).Entries {
			if allOfConjunct.Ref != nil && !yield(loweringContext.Statements().Read(allOfConjunct.Schema)) {
				return
			}
		}
	}
}

// FlatEntry is one entry of the allOf FlattenedAllOf reads.
type FlatEntry struct {
	// Schema is the entry as written, or the wrapper a run of its own entries
	// ended with.
	Schema *statement.Statement
	// Ref marks an entry that names its schema by $ref, which the reader follows
	// itself and bounds on its own.
	Ref bool
	// Capped marks an inline entry whose own allOf sits past
	// statement.MaxFlattenDepth and was not flattened, so the reader has not reached
	// what it declares.
	Capped bool
}

// FlattenedAllOf returns s's allOf as the lowering reads it, so a reader outside
// this package takes the same flattening and the same cap, in the same order
// (docs/compilers/openapi.md#allof-classification). It reads the entries
// allOfEntries does.
func FlattenedAllOf(loweringContext lowering.Ctx, schema *statement.Schema) []FlatEntry {
	entries := loweringContext.Statements().Read(schema).Entries
	out := make([]FlatEntry, 0, len(entries))
	for _, allOfConjunct := range entries {
		out = append(out, FlatEntry{Schema: loweringContext.Statements().Read(allOfConjunct.Schema), Ref: allOfConjunct.Ref != nil, Capped: allOfConjunct.Capped})
	}
	return out
}

// entryKey is the Unmodeled key an allOf entry at bptr is kept under: "openapi:"
// and its path from the composed schema. The path's tokens are `allOf` and
// decimal indices, so trimming the prefix is exact.
func (a allOfComposition) entryKey(bptr jsontext.Pointer) string {
	return "openapi:" + a.entryPath(bptr)
}

// entryPath is the path of the allOf entry at bptr from the composed schema,
// "$ref" for the reference the composed schema writes beside its keywords.
func (a allOfComposition) entryPath(bptr jsontext.Pointer) string {
	if bptr == a.pointer {
		return "$ref"
	}
	return strings.TrimPrefix(string(bptr), string(a.pointer)+"/")
}

// subject names the schema writing a's conjuncts in a report: "this allOf",
// or, where the schema writes a $ref beside its keywords, the conjunct that
// reference is, or no allOf at all, "this schema", which writes none to name.
func (a allOfComposition) subject() string {
	if len(a.entries) == 0 || a.entries[0].pointer == a.pointer {
		return "this schema"
	}
	return "this allOf"
}

// compositionRequired collects every required-property name declared across an
// allOf composition, in source order: each entry's required list (a flattened
// wrapper's included), then own, the list the composed schema writes itself. An
// entry is read from its local schema, never its resolved $ref target — that
// required list belongs to the target's own model (issue #29).
func compositionRequired(own []string, comp allOfComposition) []string {
	var out []string
	for _, entry := range comp.entries {
		// A boolean entry writes no object keyword, so ObjectKeywords reads none.
		out = append(out, entry.schema.ObjectKeywords().Required...)
	}
	return append(out, own...)
}

// fillAllOf classifies and lowers the entries of comp into m (GitHub #599).
//
// An inline entry merges in place: its `properties` and `required`
// (requireMembers) merge, its catch-all keywords where it closes the model
// (catchAllSourceOf), what it writes for the position folds there
// (allOfEntryFoldingOf), and the rest stays verbatim beside the model
// (keepUnmergedEntry, GitHub
// #123).
//
// A $ref entry is the reference alone, composing what it names
// (fillRefEntry). The keywords written beside its $ref are an inline entry
// of their own at its pointer, merged as above, a oneOf or anyOf among them
// lowering as on any entry (docs/ir/models.md#composition-entries).
func fillAllOf(loweringContext lowering.Ctx, types *compile.Types, depth int, model *ir.Model, fields modelFields, comp allOfComposition,
	position *statement.Schema, base int, hasBase bool, pendingKeeps *annotation.PendingKeeps,
) []ir.Diagnostic {
	var diags []ir.Diagnostic
	var failed []int
	var uncomposed []keptRefEntry
	restated := propertiesRestated(loweringContext, position, comp)
	for i, entry := range comp.entries {
		switch {
		case entry.schema.Ref == nil:
			if !restated {
				diags = append(diags, fillModelProperties(loweringContext, types, depth, fields, entry.schema.Schema, entry.pointer)...)
			}
			diags = append(diags, keepUnmergedEntry(loweringContext, pendingKeeps, comp, i, nodeShape(ir.KindModel))...)
		case composesRef(loweringContext, entry, position):
			refDiags, resolved := fillRefEntry(loweringContext, types, fields, entry, hasBase && i == base)
			diags = append(diags, refDiags...)
			if !resolved {
				failed = append(failed, i)
			}
		default:
			uncomposed = append(uncomposed, keptRefEntry{entry: entry})
		}
	}
	apart, failedDiags := keepFailedRefs(loweringContext, pendingKeeps, comp, failed)
	diags = append(diags, failedDiags...)
	return append(diags, keepUncomposedRefs(loweringContext, types, model, comp.pointer, apart, uncomposed)...)
}

// propertiesRestated reports whether the properties position and comp's
// inline entries write all restate those of the referent of comp's one $ref
// (restatesReferentProperties), beside no union the composition distributes:
// they say nothing the Base does not, wherever written, so no member folds
// from them (docs/compilers/openapi.md#allof-refinement). A referent on one
// cycle of compositions with position restates none: the cycle folds every
// model's own declarations as one unit, so each declaration counts there.
func propertiesRestated(loweringContext lowering.Ctx, position *statement.Schema, comp allOfComposition) bool {
	ref := oneQuietRef(comp)
	if ref == nil || position == nil || declaresUnion(position) {
		return false
	}
	if referent, _ := declaredOf(loweringContext, ref); referent != nil && onOneCompositionCycle(loweringContext, position, referent.Schema) {
		return false
	}
	conjunctList := []*statement.Schema{position}
	for _, entry := range comp.entries {
		if entry.schema.Ref == nil {
			conjunctList = append(conjunctList, entry.schema.Schema)
		}
	}
	restated := false
	for _, written := range conjunctList {
		if len(written.ObjectKeywords().Properties) == 0 {
			continue
		}
		if !restatesReferentProperties(loweringContext, ref, written) {
			return false
		}
		restated = true
	}
	return restated
}

// composesRef reports whether the $ref entry allOfEntryValue is a Base or a
// Mixin of the composition: the schema it lands on lowers to an object alone,
// null aside (lowersTo), or to the union of a type list holding an object,
// whose object variant it composes (objectVariant), or it leads round a loop
// of references back to position, nil for none, whose Model this is. One
// landing on no schema is handed to fillRefEntry, which resolves nothing and
// leaves it to keepFailedRefs. A model composes only models
// (docs/compilers/openapi.md#allof-classification).
func composesRef(loweringContext lowering.Ctx, allOfEntryValue allOfEntry, position *statement.Schema) bool {
	target, _ := declaredOf(loweringContext, allOfEntryValue.schema)
	if target == nil || position != nil && leadsBackTo(loweringContext, allOfEntryValue.schema, position) {
		return true
	}
	if kinds, _ := lowersTo(loweringContext, target); kinds == kindObject {
		return true
	}
	_, unpacked := objectVariant(loweringContext, allOfEntryValue.schema)
	return unpacked
}

// objectVariant returns the ID of the object variant of the union the $ref
// conjunct ref lands on, an allOf entry or a distributed union's branch, where
// that schema lowers by a type list holding an object (lowerTypeArrayUnion),
// and false for any other: the variant sits at the list's position, one per
// type, so it is named before the union is built. A union a oneOf or anyOf
// writes may hold several objects, or none a model is, and is not unpacked.
func objectVariant(loweringContext lowering.Ctx, ref *statement.Statement) (ir.TypeID, bool) {
	target, at := declaredOf(loweringContext, ref)
	if target == nil || target.Ref != nil || declaresUnion(target.Schema) {
		return "", false
	}
	in, placed := lowering.InDocument(loweringContext, at.Doc)
	if !placed || !lowersTypeArray(in, target.Schema, at.Pointer) {
		return "", false
	}
	i := slices.Index(typingOf(in, target.Schema).types, statement.KindObject)
	if i < 0 {
		return "", false
	}
	return in.IDs().ForPointer(typeVariantAt(at.Pointer, i)), true
}

// keepUncomposedRefs keeps beside model the $ref entries of its composition,
// written at pointer, it does not compose: apart, those whose reference names
// nothing (keepFailedRefs), and uncomposed, those whose target is no object
// alone, ranked together (keepRefConjuncts). It reports each uncomposed one
// kept, resolving its target so the document holds what it names; a failed
// one is reported where it is written.
func keepUncomposedRefs(loweringContext lowering.Ctx, types *compile.Types, model *ir.Model, pointer jsontext.Pointer,
	apart, uncomposed []keptRefEntry,
) []ir.Diagnostic {
	for _, refEntry := range uncomposed {
		resolveSchemaRef(loweringContext, types, refEntry.entry.schema)
	}
	kept, diags := keepRefConjuncts(loweringContext, &model.Unmodeled, slices.Concat(apart, uncomposed), pointer)
	for _, refEntry := range uncomposed {
		if kept[refEntry.entry.pointer] {
			diags = append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, refEntry.entry.pointer, "%s",
				"the schema this $ref names is not an object alone, and a model composes only models, so the $ref "+
					"is kept verbatim under Unmodeled"))
		}
	}
	return diags
}

// fillRefEntry lowers one $ref allOf entry and adds it to the model fields
// builds as its Base, when isBase, or as a Mixin, recording the entry
// (modelFields.compose): what it names, or the object variant of the type
// list it names (objectVariant). A $ref it cannot resolve adds nothing and
// reports false, which keepFailedRefs answers; it is reported unless it lies on a
// loop of $refs, which load reports once (onLoop).
func fillRefEntry(loweringContext lowering.Ctx, types *compile.Types, fields modelFields, allOfEntryValue allOfEntry, isBase bool) ([]ir.Diagnostic, bool) {
	var diags []ir.Diagnostic
	branch := allOfEntryValue.schema
	id, ok := resolveSchemaRef(loweringContext, types, branch)
	if !ok {
		if !onLoop(branch) {
			diags = append(diags, unresolvedRefReport(loweringContext, allOfEntryValue.pointer, branch, "unresolved allOf %s %q%s"))
		}
		return diags, false
	}
	if variant, unpacked := objectVariant(loweringContext, allOfEntryValue.schema); unpacked {
		recordDiscarded(loweringContext, id)
		id = variant
	}
	// Any keyword read beside $ref was already split into an inline entry
	// (statement.MemoizingSchemaReader), so a resolved $ref entry writes none
	// for a node to keep beyond what homeDeclaration checks.
	_, ref, homeDiags := homeDeclaration(loweringContext, types, branch.Schema, ir.TypeRef{Target: id}, allOfEntryValue.pointer, annotation.HomeOwnNode, false)
	diags = append(diags, homeDiags...)
	if isBase {
		fields.model.Base = &ref
	} else {
		fields.model.Mixins = append(fields.model.Mixins, ref)
	}
	fields.compose(ref.Target, allOfEntryValue.pointer)
	return diags, true
}

// addFalseEntryPendingKeeps adds to pendingKeeps, the pending keeps of the
// Model comp composes, each boolean `false` entry of comp, kept verbatim under
// its entry key with the report that it matches nothing, as what the Model's
// build keeps (docs/compilers/openapi.md#allof-false-branch). The verbatim
// entry tells the closed Model from a plain `additionalProperties: false`; a
// diagnostic does not, being no part of the document.
func addFalseEntryPendingKeeps(loweringContext lowering.Ctx, pendingKeeps *annotation.PendingKeeps, comp allOfComposition) {
	for _, entry := range comp.entries {
		if !entry.schema.Truth.ReadsFalse() {
			continue // `true`, a null and any schema with a body close nothing.
		}
		site := entrySiteAt(comp, entry.pointer, annotation.WritesBeside)
		pendingKeep := pendingKeepOf(loweringContext, site, site.EntryKey, writtenKeyword(site.EntryKey), ir.RawValue("false"), ir.ReasonDegradedLowering, nil)
		pendingKeep.Provenance, pendingKeep.Source = loweringContext.Place().At(entry.pointer), annotation.KeptByBuild
		pendingKeep.Report = []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityInfo, diag.FalseSchema, entry.pointer,
			"boolean false allOf entry matches nothing, so the composition matches nothing; "+
				"composed model closed and the entry kept verbatim under Unmodeled")}
		pendingKeeps.Add(pendingKeep)
	}
}

// applyFalseEntries closes m where comp holds a boolean `false` allOf entry,
// which addFalseEntryPendingKeeps keeps. It runs after fillComposedAdditional,
// whose result it overrides, the catch-all included
// (docs/compilers/openapi.md#allof-false-branch).
//
// A `false` entry admits nothing, so m must not stay open; the rule
// docs/compilers/openapi.md#whole-schema-fallbacks closes a bare `false` schema
// the same way. m keeps the other entries' contributions, because emptying it
// would trade one unreported loss for another. A `true` entry constrains
// nothing.
func applyFalseEntries(loweringContext lowering.Ctx, model *ir.Model, comp allOfComposition) []ir.Diagnostic {
	if slices.ContainsFunc(comp.entries, func(entry allOfEntry) bool { return entry.schema.Truth.ReadsFalse() }) {
		model.Additional = ir.AdditionalClosed
	}
	var diags []ir.Diagnostic
	catchAll := comp.catchAll
	if catchAll.schema != nil && model.Additional == ir.AdditionalClosed && model.AdditionalProperties != nil && model.AdditionalProperties.Value != nil {
		_, keptDiags := keepSchemaKeyword(loweringContext, &model.Unmodeled, catchAll.schema, "additionalProperties",
			ir.ReasonDegradedLowering, catchAll.at)
		diags = append(diags, keptDiags...)
	}
	forbidRest(loweringContext, model)
	return diags
}

// keepUnmergedEntry keeps what the inline allOf entry at index i of comp
// writes that the merge consumes nowhere beside the composed model, as comp.kept
// says: each keyword under its own key and reason, or the entry whole under a
// key comp gives it, so sibling entries never overwrite one another
// (docs/compilers/openapi.md#allof-inline-residue).
func keepUnmergedEntry(loweringContext lowering.Ctx, pendingKeeps *annotation.PendingKeeps, comp allOfComposition, i int, shape string,
) []ir.Diagnostic {
	keptEntryValue := comp.kept[i]
	disjoint := len(comp.disjoint) > 0
	warn := entryExcludesObject(keptEntryValue.entry.schema.Schema) && !disjoint
	return addKeptEntryPendingKeeps(loweringContext, pendingKeeps, comp, keptEntryValue, annotation.WritesBeside, shape, warn, func(otherKeptEntry keptEntry) ir.Diagnostic {
		return diagUnmergedEntry(loweringContext, otherKeptEntry, disjoint)
	})
}

// compositionUnreadKeywords returns what the inline entry i of comp, position's
// allOf, writes that the merge reads nowhere: not its properties and required,
// but where no variant of a union split by kind composes them
// (composesNoObject), what folds where comp says it speaks, the union the
// position lowers with the type and discriminator it reads (unionBesideRest.readsType,
// routesUnion), nor the catch-all of the entry closing the model. A flattened
// entry's allOf is consumed; a boolean entry leaves no unread keywords
// (addFalseEntryPendingKeeps), and a $ref entry homes its siblings on an alias
// (fillRefEntry), unless it names nothing (failedRefUnreadKeywords).
func compositionUnreadKeywords(loweringContext lowering.Ctx, position *statement.Schema, comp allOfComposition, i int) []string {
	typeRead, noObject := readLoweredUnion(loweringContext, position).besideRest.readsType(), composesNoObject(loweringContext, position)
	entry := comp.entries[i]
	if entry.schema.Truth != statement.Stated {
		return nil
	}
	if entry.schema.Ref != nil {
		return failedRefUnreadKeywords(loweringContext, entry)
	}
	folding := comp.folding()
	speaks := folding.entryFoldsIntoPosition != nil && folding.entryFoldsIntoPosition[i]
	conjoined := comp.conjoins != "" && entry.pointer == comp.conjoins
	liftedAt, lifted := liftedEntryUnion(loweringContext, position, comp.pointer)
	closes := comp.catchAll.entryAt(entry.pointer)
	taken := comp.discriminatorConjunct == entry.schema.Schema
	homes := comp.homes
	homes.value |= splitTakes(loweringContext, position)
	return unmergedEntryKeys(entry.schema.Schema, func(keyword string) bool {
		folded := speaks && !folding.apartAt(loweringContext, entry.schema.Schema, i, keyword) &&
			folds(loweringContext, entry.schema.Schema, keyword, homes)
		consumed := mergeConsumes(entry.schema.Schema, keyword, entry.wrapper) && (!objectKeys.has(keyword) || !noObject)
		return consumed || folded || typeRead && keyword == "type" ||
			keyword == "discriminator" && (taken || routesUnion(loweringContext, position, entry.schema.Schema)) ||
			(conjoined && givenToTheUnion(keyword)) || (closes && catchAllKeyword(keyword)) || comp.keptOnMixin(entry.schema.Schema, keyword) ||
			keyword == lifted && entry.pointer+ids.Ptr(keyword) == liftedAt
	})
}

// keptOnMixin reports whether the union holder, an entry of a, writes under
// keyword is one the Union a routed subtype composes as a mixin keeps
// (allOfComposition.mixinKeeps).
func (a allOfComposition) keptOnMixin(holder *statement.Schema, keyword string) bool {
	return slices.ContainsFunc(a.mixinKeeps, func(union conjunctionUnion) bool { return union.holder == holder && string(union.keyword) == keyword })
}

// liftedEntryUnion returns where the union position's conjunction chooses is
// written, position at pointer, and its keyword, where an inline
// entry of its allOf writes it and its null branches lift onto the reference
// to the body (unionLiftsNull), which says all of it; "" where none is.
func liftedEntryUnion(loweringContext lowering.Ctx, position *statement.Schema, pointer jsontext.Pointer) (jsontext.Pointer, string) {
	loweredUnion, ok := readConjunction(loweringContext, position).loweredUnion()
	if !ok || loweredUnion.holder == position || readLoweredUnion(loweringContext, position).besideRest != unionLiftsNull {
		return "", ""
	}
	return loweredUnion.keyword.keywordAt(pointer + loweredUnion.rel), string(loweredUnion.keyword)
}

// diagUnmergedEntry builds the diagnostic announcing the entry k keeps whole,
// naming the keywords so two entries of the same schema are told apart. The
// caller records it.
//
// An entry declaring a type that cannot be an object is a warning rather than
// info: the composed ir.Model asserts the value *is* an object, which the entry
// contradicts. Any other unread keyword only narrows a model the IR describes
// correctly, the under-constrained case
// (docs/compilers/openapi.md#allof-inline-residue). disjoint says the schema
// reports its conjuncts share no value, so this reports unread keywords alone.
func diagUnmergedEntry(loweringContext lowering.Ctx, keptEntryValue keptEntry, disjoint bool) ir.Diagnostic {
	entry, unreadKeywords := keptEntryValue.entry, keptEntryValue.unreadKeywords
	if entryExcludesObject(entry.schema.Schema) && !disjoint {
		names := namesOf(entry)
		message := names.lead + " declares a type that is not an object, which the composed model asserts it is; " + names.kept + " (" +
			strings.Join(keptKeywords(unreadKeywords, entry), ", ") + ") is kept verbatim under Unmodeled"
		if entry.capped {
			message += ", and its own allOf, nested past the flattening depth of " + strconv.Itoa(statement.MaxFlattenDepth) + ", was not flattened"
		}
		return loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, entry.pointer, "%s", message)
	}
	if why := wholeWhy(keptEntryValue); why != "" && !entry.capped {
		return loweringContext.DiagAt(ir.SeverityInfo, wholeCode(keptEntryValue), entry.pointer, "%s", why)
	}
	return loweringContext.DiagAt(ir.SeverityInfo, wholeCode(keptEntryValue), entry.pointer, "%s", unmergedWhy(unreadKeywords, entry))
}

// keptKeywords is the unread keywords as a diagnostic names them: a capped
// entry is kept for its depth, so its allOf is not listed as a keyword the
// merge declines.
func keptKeywords(unreadKeywords []string, allOfEntryValue allOfEntry) []string {
	if !allOfEntryValue.capped {
		return unreadKeywords
	}
	return slices.DeleteFunc(slices.Clone(unreadKeywords), func(k string) bool { return k == "allOf" })
}

// unmergedWhy words why an entry with unread keywords is kept: what merges and
// folds is gone from the unread keywords, which are the rest. A flattened
// entry's nested allOf composes too. A capped one is kept for its depth, not
// for allOf being a keyword the merge declines, so allOf is left out of the
// keywords it lists.
func unmergedWhy(unreadKeywords []string, allOfEntryValue allOfEntry) string {
	const keptTail = " is kept verbatim under Unmodeled"
	names := namesOf(allOfEntryValue)
	switch {
	case allOfEntryValue.wrapper:
		return names.lead + " is merged in place, its nested allOf composes, and nothing reads the rest of it; " + names.kept + " (" +
			strings.Join(unreadKeywords, ", ") + ")" + keptTail
	case allOfEntryValue.capped:
		rest := keptKeywords(unreadKeywords, allOfEntryValue)
		why := names.lead + " is nested past the flattening depth of " + strconv.Itoa(statement.MaxFlattenDepth) +
			", so its own allOf was not flattened, and " + names.kept
		if len(rest) > 0 {
			why += " (" + strings.Join(rest, ", ") + ")"
		}
		return why + keptTail
	default:
		return names.lead + " is merged in place, and nothing reads the rest of it; " + names.kept + " (" +
			strings.Join(unreadKeywords, ", ") + ")" + keptTail
	}
}

// unmergedEntryKeys returns the keywords the entry declares that consumes does
// not take, in the order the parser's model holds them.
//
// The keys are the entry's own (statement.Schema.Keys) rather than a list of
// keywords worth preserving, which is what keeps this from rotting: a keyword a
// later dialect adds counts as unconsumed the moment a source writes it, with
// nobody to remember it here.
func unmergedEntryKeys(entrySchema *statement.Schema, consumes func(key string) bool) []string {
	out := make([]string, 0, len(entrySchema.Keys))
	for _, key := range entrySchema.Keys {
		if consumes(key.Name) || annotation.WritesKeywordLeftOut(entrySchema, key.Name) {
			continue
		}
		out = append(out, key.Name)
	}
	return out
}

// mergeConsumes reports whether fillAllOf's in-place merge reads entry keyword
// key. It is the complete statement of what the merge keeps; everything else
// the entry wrote is an unread keyword. `allOf` is consumed exactly when
// flattened (docs/compilers/openapi.md#allof-classification); otherwise it is
// an unread keyword like the rest. No build can return it instead: the merge
// reads every inline entry's properties and required whatever the entry builds,
// so what it read is known before any build runs.
func mergeConsumes(entrySchema *statement.Schema, key string, flattened bool) bool {
	switch key {
	case "allOf":
		return flattened // allOfEntries replaced the entry by its own entries
	case "properties":
		return true // fillModelProperties merges these onto m
	case "required":
		return true // requireMembers lands these on m
	case "type":
		return typeReadAs(entrySchema, statement.KindObject) != 0 // an `object`, null aside, restates the composed Model
	default:
		return false
	}
}

// givenToTheUnion reports whether keyword is one an entry whose union the
// position lowers gives up to that union: the union itself (isUnionKeyword),
// and the discriminator, read with the conjunction's union wherever it is
// written (loweredUnionAt).
func givenToTheUnion(keyword string) bool {
	return isUnionKeyword(keyword) || keyword == "discriminator"
}

// entryExcludesObject reports whether the entry declares a type set with no
// `object` in it. An undeclared type set excludes nothing.
func entryExcludesObject(entrySchema *statement.Schema) bool {
	return writesType(entrySchema) && !slices.Contains(entrySchema.Types(), statement.KindObject)
}

// selectAllOfBase returns the index into entries, the conjuncts of the
// composition of position whose node is id, of the one that becomes
// Model.Base, and false when none qualifies (multiple non-hierarchy refs stay
// Mixins): of the $refs the composition takes (composesRef), the one, or of several, of those whose
// $ref lands on a schema taking part in a discriminator hierarchy
// (inHierarchy), one whose hierarchy's mapping routes id before one whose does
// not, then the one whose reference text is the least, so no order written
// decides.
func selectAllOfBase(loweringContext lowering.Ctx, entries []allOfEntry, position *statement.Schema, id ir.TypeID) (int, bool) {
	refIdxs := make([]int, 0, len(entries))
	for i, entry := range entries {
		if entry.schema.Ref != nil && composesRef(loweringContext, entry, position) {
			refIdxs = append(refIdxs, i)
		}
	}
	// Ranked by whether the hierarchy routes id, by reference text, then by
	// where the entry is written, for a $ref written twice.
	// Only a target in a hierarchy can be chosen, so only its routes are read:
	// a walk of the ancestors per $ref costs a wide composition naming no
	// hierarchy a walk of the whole graph each.
	routes := make(map[int]bool, len(refIdxs))
	for _, i := range refIdxs {
		target := refBranchTarget(loweringContext, entries[i].schema)
		routes[i] = len(refIdxs) > 1 && stated(target) && inHierarchy(loweringContext, target) && routesTo(loweringContext, target, id)
	}
	slices.SortStableFunc(refIdxs, func(i, j int) int {
		_, a := refSpelling(entries[i].schema)
		_, b := refSpelling(entries[j].schema)
		return cmp.Or(compareTrueFirst(routes[i], routes[j]), strings.Compare(a, b),
			provenance.ComparePointers(entries[i].pointer, entries[j].pointer))
	})
	return merge.SelectBase(refIdxs, func(i int) bool {
		target := refBranchTarget(loweringContext, entries[i].schema)
		return stated(target) && inHierarchy(loweringContext, target)
	})
}

// routesTo reports whether the mapping of a discriminator schema, a stated
// schema, or one of its discriminated ancestors declares names id, the node a
// composition of schema lowers to; an empty id is no node, which none names.
func routesTo(loweringContext lowering.Ctx, schema *statement.Schema, id ir.TypeID) bool {
	return slices.ContainsFunc(append([]*statement.Schema{schema}, slices.Concat(ancestorLevels(loweringContext, schema)...)...), func(a *statement.Schema) bool {
		discriminator := modelDiscriminator(loweringContext, a).discriminator
		return discriminator != nil && len(mappingTagsFor(loweringContext, discriminator, id)) > 0
	})
}

// compareTrueFirst orders true before false.
func compareTrueFirst(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	default:
		return 1
	}
}

// inHierarchyOf keys what inHierarchy read of one schema.
type inHierarchyOf struct {
	schema *statement.Schema
}

// inHierarchy reports whether schema takes part in a discriminator hierarchy:
// it declares a discriminator, or composes through allOf, at any depth, a
// schema that does, the ancestors whose routes tag it (ancestorLevels).
// It reads the source, so no lowering order decides it, and every composition
// naming schema asks, so it is read once a run.
func inHierarchy(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	return lowering.ReadOncePerRun(loweringContext, inHierarchyOf{schema}, func() bool {
		return discriminates(loweringContext, schema) || len(slices.Concat(ancestorLevels(loweringContext, schema)...)) > 0
	})
}
