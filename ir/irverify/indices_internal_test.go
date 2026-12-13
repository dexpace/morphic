// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"go/types"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// indexViolations runs the index check and drops the truncation flag, which the
// cases below assert nothing about.
func indexViolations(doc *ir.Document) []Violation {
	vs, _ := runCheck(checkIndices, doc)
	return vs
}

// docWithSuccessStatus wraps one operation declaring a single response and one
// HTTP binding carrying the given SuccessStatus map.
func docWithSuccessStatus(status map[int]int) *ir.Document {
	return &ir.Document{Services: []ir.Service{{
		ID: "service/x",
		Groups: []ir.OperationGroup{{Operations: []ir.Operation{{
			ID:        "operation/x",
			Responses: []ir.Response{{}},
			Bindings: ir.OperationBindings{HTTP: []ir.HTTPBinding{{
				Method: "GET", SuccessStatus: status,
			}}},
		}}}},
	}}}
}

func TestCheckIndices_ResponseIndexOutOfRange(t *testing.T) {
	got := indexViolations(docWithSuccessStatus(map[int]int{-1: 200}))
	require.Len(t, got, 1)
	assert.Equal(t, "ir/response-index-out-of-range", got[0].Code)
	assert.Contains(t, got[0].Message, "none of the 1 declared responses")

	got = indexViolations(docWithSuccessStatus(map[int]int{1: 202}))
	require.Len(t, got, 1)
	assert.Equal(t, "document.Services[0].Groups[0].Operations[0].Bindings.HTTP[0].SuccessStatus[1]", got[0].Path)
}

// TestCheckIndices_ResponseIndexIsPlacedOnItsBinding holds the path to the
// binding the key sits on: here only the second binding is out of range.
func TestCheckIndices_ResponseIndexIsPlacedOnItsBinding(t *testing.T) {
	doc := docWithSuccessStatus(map[int]int{0: 200})
	operation := &doc.Services[0].Groups[0].Operations[0]
	operation.Bindings.HTTP = append(operation.Bindings.HTTP, ir.HTTPBinding{Method: "POST", SuccessStatus: map[int]int{3: 201}})

	got := indexViolations(doc)
	require.Len(t, got, 1)
	assert.Equal(t, "document.Services[0].Groups[0].Operations[0].Bindings.HTTP[1].SuccessStatus[3]", got[0].Path)
}

func TestCheckIndices_ResponseIndexInRangeIsClean(t *testing.T) {
	assert.Empty(t, indexViolations(docWithSuccessStatus(map[int]int{0: 200})))
}

// TestVerify_ReportsOutOfRangeIndices pins that Verify runs the check, not just
// the test: a dangling reference carried as an index has to reach a caller that
// only ever calls Verify.
func TestVerify_ReportsOutOfRangeIndices(t *testing.T) {
	found := Verify(docWithSuccessStatus(map[int]int{4: 200}))
	codes := make([]string, 0, len(found))
	for _, violation := range found {
		codes = append(codes, violation.Code)
	}
	assert.Contains(t, codes, "ir/response-index-out-of-range")
}

// indexCarrierFields is every ir field checkIndices reaches by name through
// reflection, with the shape it relies on: the field's own kind, and the element
// kind of a slice or the key kind of a map where the check calls Int() on one.
//
// checkIndices names its carriers because an integer index is invisible to a
// type-driven walk (see its comment). Naming them costs a coupling the compiler
// cannot check, and this is what checks it: a rename or a retype in ir fails
// here rather than panicking inside Verify on the first document that carries
// the field.
var indexCarrierFields = []struct {
	owner reflect.Type
	field string
	kind  reflect.Kind
	// inner is the element kind of a slice or the key kind of a map;
	// reflect.Invalid where the check does not look inside.
	inner reflect.Kind
}{
	{operationType, "Responses", reflect.Slice, reflect.Invalid},
	{operationType, "Bindings", reflect.Struct, reflect.Invalid},
	{reflect.TypeFor[ir.OperationBindings](), "HTTP", reflect.Slice, reflect.Struct},
	{reflect.TypeFor[ir.HTTPBinding](), "SuccessStatus", reflect.Map, reflect.Int},
}

// TestIndexCarrierFields_MatchTheIRShape fails when a field checkIndices reads
// by name is renamed or retyped in ir.
func TestIndexCarrierFields_MatchTheIRShape(t *testing.T) {
	t.Parallel()
	for _, c := range indexCarrierFields {
		f, ok := c.owner.FieldByName(c.field)
		require.True(t, ok, "%s has no field %s, which checkIndices reads by name",
			c.owner.Name(), c.field)
		require.Equal(t, c.kind, f.Type.Kind(), "%s.%s", c.owner.Name(), c.field)
		if c.inner == reflect.Invalid {
			continue
		}
		inner := f.Type.Elem()
		if c.kind == reflect.Map {
			inner = f.Type.Key()
		}
		assert.Equal(t, c.inner, inner.Kind(), "%s.%s element or key", c.owner.Name(), c.field)
	}
}

// integerFields classifies every integer-typed field the ir package declares as
// a reference (an index into a slice, needing an explicit bounds check) or a
// magnitude that addresses nothing. Neither checker's reflection walk can tell
// them apart, so the test below fails when ir grows an integer field nobody has
// classified.
//
// It stays hand-written because nothing can derive it: an ID-keyed registry is
// recognizable from Document's own shape (ir.KeyedClasses), while an
// index is an int like any other.
var integerFields = map[string]string{
	"HTTPBinding.SuccessStatus": "keys index Operation.Responses; bounds-checked by checkIndices",
	"Provenance.Source":         "index into Document.Sources; bounds-checked by checkProvenance",
	"Provenance.WrittenBy":      "index into Document.Sources, 0 for none; checkProvenance holds it to an overlay entry",

	// Deliberately unchecked. Index selects an element of the tuple a variant or
	// subtype happens to be, so the slice it addresses is not fixed by the
	// discriminator's own node: variants that are not tuples have no element list
	// at all. Bounding it needs a rule for that case which docs/ir does not
	// state, so it is left out rather than guessed at.
	"Discriminator.TupleElementIndex": "tuple element position; addresses no one slice, see comment",

	// The ir package's own traversal machinery, which is not IR data at all: the
	// scan reaches every integer field the package declares, and classifying one
	// costs less than a filter that could hide a real index behind it.
	"refKey.ptr":                  "address that identifies a reference the walk has met, not a position",
	"refKey.n":                    "slice length that identifies a reference the walk has met, not a position",
	"descentRef.n":                "slice length that identifies a reference a traversal is inside, not a position",
	"insideRef.depth":             "how many steps led the walk into a reference, not a position in any IR slice",
	"WalkPath.depth":              "how many of the walk's steps lead to a value, not a position in any IR slice",
	"pathStep.kind":               "how a step reaches its value, an enumeration rather than a position",
	"pathStep.n":                  "the field, element or integer map key a step took, set by the walk as it took it, not IR data",
	"pathStep.form":               "how a step holds the map key it took, an enumeration rather than a position",
	"mapEntry.number":             "an integer map key the walk copied to order and spell it, not IR data",
	"mapEntry.form":               "how an entry holds its map key, an enumeration rather than a position",
	"valueWalk.all":               "the set of a walk's visitors, one bit each, not a position",
	"valueWalk.always":            "the set of unfiltered visitors, one bit each, not a position",
	"valueWalk.filtered":          "the set of filtered visitors, one bit each, not a position",
	"valueWalk.onStruct":          "filtered visitors matching any struct, one bit each, not a position",
	"valueWalk.onString":          "filtered visitors matching any string, one bit each, not a position",
	"valueWalk.onPlainString":     "filtered visitors matching built-in string alone, one bit each, not a position",
	"valueWalk.onNamedString":     "filtered visitors matching any named string, one bit each, not a position",
	"valueWalk.byStructType":      "filtered visitors keyed by struct type, bitmasks rather than positions",
	"valueWalk.byStringType":      "filtered visitors keyed by string type, bitmasks rather than positions",
	"typeInterest.mask":           "filtered visitors interested in one reflect.Type, one bit each, not a position",
	"WalkFilter.Kinds":            "kind filter bitmask for FilterVisitor, not a position",
	"FilteredVisitor.kinds":       "kind filter bitmask held by FilteredVisitor, not a position",
	"valueWalk.limit":             "how many values a walk may show each visitor, a count",
	"valueWalk.count":             "how many values a traversal has shown any visitor, a count",
	"valueWalk.pruned":            "how many values a traversal showed beneath each visitor's pruning, counts",
	"valueWalk.cut":               "the set of a walk's visitors shown their limit, one bit each, not a position",
	"stepLimit.stepsLeft":         "how many steps a typed walk may still take, a count",
	"valueWalk.shown":             "how many values a walk has shown, which spaces its asks of a context, not a position",
	"entryFrame.base":             "where a map's entries start on the traversal's own stack, not a position in any IR slice",
	"entryFrame.end":              "where a map's entries end on the traversal's own stack, not a position in any IR slice",
	"entryFrame.slot":             "the first of a map's slots in the traversal's own copy storage, not a position in any IR slice",
	"entryStore.used":             "how many slots of the traversal's own copy storage are in use, not a position in any IR slice",
	"flattener.index":             "where a wire name sits among a flattening's own members, not a position in any IR slice",
	"flattener.aliasReads":        "how many alias scalars a flattening's own alias index has read, a count",
	"flattener.steps":             "how much a flattening has read, not a position",
	"FlatteningReader.aliasReads": "how many alias scalars a flattening reader's alias index has read, a count",
	"FlatteningReader.steps":      "how much a flattening reader's walks have read, not a position",
	"MemberReader.own": "where each declaration of a wire name sits in a model's own Properties, read off " +
		"that slice by the reader, not IR data",
	"MemberReader.aliasReads": "how many alias scalars a member reader's alias index has read, a count",
	"MemberReader.steps":      "how much a member reader's walks have read, not a position",
	"SensitivityReader.steps": "how much a sensitivity reader's walks have read, not a position",
	"countedComponents.of": "where a model's composition component sits in a property-count reader's own lists, " +
		"not a position in any IR slice",
	"narrowState.at":    "where a union sits in a narrowing walk's own list of variants to read, not a position in any IR slice",
	"walked.steps":      "how much a narrowing walk has read, not a position",
	"loggedPath.shared": "how many steps a kept path shares with the one kept before it, not a position in any IR slice",
	"loggedPath.end":    "where a kept path's own steps end in its log's storage, not a position in any IR slice",

	// An alias chain index's own state, and what its readers keep beside it:
	// places in the index's own list of the types it has read, never IR data.
	"AliasChainIndex.at":                 "where each type an index has read sits in its own entries, not a position in any IR slice",
	"aliasChainEntry.end":                "where an alias's chain end sits in its index's own entries, not a position in any IR slice",
	"aliasChainEntry.jumps":              "where an alias's ancestors sit in its index's own entries, not a position in any IR slice",
	"aliasChainEntry.depth":              "how many aliases lie above a chain's end, a count",
	"aliasChainEntry.state":              "how far an index has read a type, not a position",
	"ConstraintIntersection.disagreeing": "the keywords no one value holds, one bit each, not a position",
	"keywordSlot.count":                  "where a Constraints holds a count keyword, the keyword's own value, not a position",
	"AliasChainValues.values":            "keyed by where a type sits in its index's own entries, not a position in any IR slice",

	// A value admission reader's walks, which no document holds either.
	"admissionSearch.depth":                   "how deep into the value its node lies, a count",
	"admissionAnswer.admission":               "a reader's answer, an enumeration, not a position",
	"admissionCall.judgmentsLeft":             "how many judgments an Admits call may still take, a count",
	"PatternCache.budgetLeft":                 "how much pattern-compilation work the cache may still spend, a count",
	"patternMatcher.size":                     "the work a compiled pattern weighs, counts written out, not a position",
	"patternScan.sizes":                       "the work each open group of a scanned pattern weighs, not a position",
	"patternMatcher.state":                    "how far a pattern cache has processed a pattern, an enumeration rather than a position",
	"patternScan.lastSize":                    "the work the item a quantifier would repeat weighs, not a position",
	"patternScan.total":                       "the work a scanned pattern weighs so far, not a position",
	"patternScan.last":                        "what a scan read last, an enumeration rather than a position",
	"enumMembers.shallowest":                  "the least depth a list or object member is spelled at, a count of levels",
	"classMember.width":                       "how many bytes of a pattern a class member spans, a count",
	"enumMembers.count":                       "how many members an enum lists, a count",
	"ValueAdmissionReader.nextFlatteningRank": "monotone counter assigning post-order topological ranks to cached model flattening components, not a position in any IR slice",
	"ValueAdmissionReader.propertyMinRank":    "lowest topologicalRank among flattening components declaring each wire name, for O(1) ancestor pruning, not a position in any IR slice",
	"memberWalkStep.next":                     "index of the next parent flattening component visited over a chain root's parents during a member-declaration walk, not IR data",
	"modelFlatteningFacts.topologicalRank":    "post-order topological rank of a cached model flattening component, not a position in any IR slice",

	// An ir.Editor's own state, which is no part of a document either.
	"serviceTree.work": "how many nodes an edit has stepped through, and elements it has built, in the service tree, a count",
	"idCounts.fields":  "for each struct type, which of its fields an edit's ID check enters, read off the type",
	"idCounts.entered": "how many values an edit's ID check has entered, a count",
	"idCounts.sorted":  "how many lists an edit's ID check has sorted, a count",
	"idCount.node":     "how many times the node an update starts from declares an ID, a count",
	"idCount.change":   "how many times the node an update ends with declares an ID, a count",

	// The ir package's reading of its own types, which is not IR data either.
	"idField.index":       "the field through which a struct type declares its identity, read off the type",
	"refField.index":      "the field of a struct type that holds IDs an empty-reference reading reads, read off the type",
	"refField.shape":      "how a field holds its IDs, an enumeration rather than a position",
	"refField.rule":       "what an empty ID means at a field, an enumeration rather than a position",
	"keyedRegistry.index": "the Document field that keys a registry map, read off Document's type",

	"DocRef.StartByte":          "byte offset into Docs.Description; bounds-checked by checkDocRefs",
	"DocRef.EndByte":            "byte offset into Docs.Description; bounds-checked by checkDocRefs",
	"Property.WireID":           "protobuf field number / thrift id, not a position",
	"Variant.WireID":            "protobuf oneof field number or ordinal, not a position",
	"StatusRange.From":          "HTTP status code",
	"StatusRange.To":            "HTTP status code",
	"WireIDRange.From":          "wire ID bound, not a position",
	"WireIDRange.To":            "wire ID bound, not a position",
	"Constraints.Precision":     "digit count",
	"Constraints.Scale":         "digit count",
	"Constraints.MinLength":     "length bound",
	"Constraints.MaxLength":     "length bound",
	"Constraints.MinItems":      "length bound",
	"Constraints.MaxItems":      "length bound",
	"Constraints.MinProperties": "property-count bound",
	"Constraints.MaxProperties": "property-count bound",
	"Position.Line":             "line inside a source file, not a position in any IR slice",
	"Position.Column":           "column inside a source file, not a position in any IR slice",
	"Decimal.exp":               "power of ten the leading significant digit carries, not a position",
}

// TestIntegerFields_AreAllClassified fails when ir declares an integer-typed
// struct field that integerFields does not account for, or when integerFields
// still classifies one ir no longer declares. A new index reference added to
// the IR is invisible to every reflection walk in both checkers, so nothing
// else would notice it going unchecked; a stale entry would leave the table
// describing a field that is gone.
func TestIntegerFields_AreAllClassified(t *testing.T) {
	t.Parallel()
	found := declaredIntegerFields(t)
	require.NotEmpty(t, found, "the ir package must declare integer fields")
	for _, name := range found {
		assert.Contains(t, integerFields, name,
			"ir.%s is an integer field that integerFields does not classify: "+
				"say whether it indexes a slice (and bounds-check it) or not", name)
	}

	for _, name := range slices.Sorted(maps.Keys(integerFields)) {
		assert.True(t, slices.Contains(found, name),
			"integerFields classifies %s, which ir does not declare as an integer field: "+
				"drop the entry, or fix its name", name)
	}
}

// declaredIntegerFields returns "Type.Field" for every struct field in the ir
// package whose type is built from an integer type.
func declaredIntegerFields(t *testing.T) []string {
	t.Helper()
	var names []string
	for _, declaredField := range declaredFields(t) {
		if mentionsInteger(t, declaredField.field.Type(), 0) {
			names = append(names, declaredField.key())
		}
	}
	return names
}

// mentionsInteger reports whether a field's type is built from an integer type,
// looking through pointers, slices, arrays, both halves of a map, and every named
// type whichever package declares it, so a `type Ordinal int` index cannot slip
// in unclassified.
//
// A sequence of bytes is raw data, never a list of positions, so it does not
// count: a field typed jsontext.Value, which ir aliases as RawValue, is a payload.
//
// depth bounds the walk. A type may recur through a pointer, slice or map, so
// exceeding the cap means a cycle, and failing beats reporting "not an integer".
func mentionsInteger(t *testing.T, typ types.Type, depth int) bool {
	t.Helper()
	require.Less(t, depth, maxTypeChain, "resolving a field type exceeded %d steps", maxTypeChain)
	switch u := typ.Underlying().(type) {
	case *types.Basic:
		return u.Info()&types.IsInteger != 0
	case *types.Pointer:
		return mentionsInteger(t, u.Elem(), depth+1)
	case *types.Slice:
		return !isByte(u.Elem()) && mentionsInteger(t, u.Elem(), depth+1)
	case *types.Array:
		return !isByte(u.Elem()) && mentionsInteger(t, u.Elem(), depth+1)
	case *types.Map:
		return mentionsInteger(t, u.Key(), depth+1) || mentionsInteger(t, u.Elem(), depth+1)
	default:
		return false // structs, interfaces, funcs, channels: no integer of their own
	}
}

// isByte reports whether typ is a byte-sized integer: byte, uint8, or a named
// type over either.
func isByte(typ types.Type) bool {
	basic, isBasic := typ.Underlying().(*types.Basic)
	return isBasic && basic.Kind() == types.Uint8
}

// TestCheckIndices_VisitingCostsNoAllocation holds the check's cost for an
// operation whose response indices are in range at nothing once it has met a
// SuccessStatus map: it reads keys into what it keeps, where
// reflect.MapIter.Key allocates a copy of each. It is not run in parallel:
// AllocsPerRun measures the process.
func TestCheckIndices_VisitingCostsNoAllocation(t *testing.T) {
	doc := &ir.Document{Services: []ir.Service{{
		ID: "service/x",
		Groups: []ir.OperationGroup{{Operations: []ir.Operation{{
			ID:        "operation/x",
			Responses: []ir.Response{{}, {}, {}},
			Bindings: ir.OperationBindings{HTTP: []ir.HTTPBinding{
				{Method: "GET", SuccessStatus: map[int]int{0: 200, 1: 201, 2: 202}},
				{Method: "PUT", SuccessStatus: map[int]int{2: 204}},
			}},
		}}}},
	}}}
	check := checkIndices(doc)
	assert.Empty(t, irtest.AllocatingVisits(doc, check.visitor()))
	assert.Empty(t, check.report(declarations{}), "every index addresses a declared response")
}
