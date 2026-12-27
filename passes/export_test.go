// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes

import (
	"context"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
)

// DanglingRefs is checkDanglingRefs over what one walk of doc reads, as validate
// runs it, for the external tests.
func DanglingRefs(tb testing.TB, doc *ir.Document) []ir.Diagnostic {
	tb.Helper()
	walked := walkedFor(tb, doc)
	return checkDanglingRefs(walked.refs, walked.truncated)
}

// KeptPropertyIDs returns where the PropertyID references one walk of doc keeps
// for checkPropertyIDRefs to settle sit, in walk order, for the external tests.
func KeptPropertyIDs(tb testing.TB, doc *ir.Document) []string {
	tb.Helper()
	properties := walkedFor(tb, doc).properties
	paths := make([]string, 0, len(properties.sites))
	for _, at := range properties.paths.All() {
		paths = append(paths, at.String())
	}
	return paths
}

// WalkVisitors returns the visitors Validate's one walk of doc carries, in
// order, for the external tests to walk doc with themselves.
func WalkVisitors(tb testing.TB, doc *ir.Document) []ir.Visitor {
	tb.Helper()
	var visitors []ir.Visitor
	_, err := walkDocument(tb.Context(), doc, func(_ context.Context, _ any, _ string, vs ...ir.Visitor) (bool, error) {
		visitors = vs
		return false, nil
	})
	require.NoError(tb, err)
	return visitors
}

// walkedFor is what validate's one walk of doc reads under tb's context,
// failing tb unless the walk finishes.
func walkedFor(tb testing.TB, doc *ir.Document) walked {
	tb.Helper()
	walked, err := walkDocument(tb.Context(), doc, ir.WalkDocumentContext)
	require.NoError(tb, err)
	return walked
}

// AppendTypeIDs is appendTypeIDs, for the external tests.
var AppendTypeIDs = appendTypeIDs

// MaxWireShapeWalk is maxWireShapeWalk, for the external tests that read a
// union to the bound.
const MaxWireShapeWalk = maxWireShapeWalk

// WireShapeReads is how many cache misses checkValues takes over doc across
// wireShapeCache's three tables, however many values, members and positions
// ask.
func WireShapeReads(tb testing.TB, doc *ir.Document) int {
	tb.Helper()
	chains := newAliasChains(doc)
	wireShapes := &wireShapeCache{chains: chains}
	_, err := checkValues(tb.Context(), doc, chains, newValueAdmission(doc.Types.Lookup, chains.index, nil), wireShapes, liveTypeIDs(doc))
	require.NoError(tb, err)
	return wireShapes.reads
}

// ValidateWith is validate, walking the document with walk, for the external
// tests that count the walks.
var ValidateWith = validate

// Families is how many rule families Validate runs, each after an ask of its
// context.
func Families() int { return len(families(context.Background(), &ir.Document{}, walked{}, nil)) }

// NameFamilies is how many families of scopes Names reads, each after a check
// of its context.
func NameFamilies() int {
	var check nameCheck
	return len(check.families())
}

// FamilyAllocs returns the allocations one run of each rule family Validate
// runs over doc makes, in the order it runs them, as testing.AllocsPerRun
// counts. The walk they read is taken beforehand, and so is the index they
// ask, its hierarchy and its exposure built in full, so each family is
// measured at its own cost and not at the index's.
func FamilyAllocs(tb testing.TB, doc *ir.Document) []float64 {
	tb.Helper()
	read := walkedFor(tb, doc)
	facts := irfacts.New(doc)
	facts.Subtypes("") // builds the hierarchy
	for range len(doc.Types) + 1 {
		facts.Exposes("", "") // each takes a step, so the walks run out and the exposure is built
	}
	run := families(tb.Context(), doc, read, facts)
	costs := make([]float64, 0, len(run))
	for _, family := range run {
		costs = append(costs, testing.AllocsPerRun(5, func() { _, _ = family() }))
	}
	return costs
}

// FamilyFindings returns what family i of the rule families Validate runs, in
// the order it runs them, reports over doc, taken from one walk of doc and the
// index it asks, so a test reads one family apart from the others.
func FamilyFindings(tb testing.TB, doc *ir.Document, i int) []ir.Diagnostic {
	tb.Helper()
	run := families(tb.Context(), doc, walkedFor(tb, doc), irfacts.New(doc))
	require.Less(tb, i, len(run), "family %d of %d", i, len(run))
	diags, err := run[i]()
	require.NoError(tb, err)
	return diags
}

// WalkAllocs returns the allocations the one walk Validate takes of doc makes,
// as testing.AllocsPerRun counts.
func WalkAllocs(tb testing.TB, doc *ir.Document) float64 {
	tb.Helper()
	return testing.AllocsPerRun(5, func() { _ = walkedFor(tb, doc) })
}

// PropertyIDRefs returns checkPropertyIDRefs over what one walk of doc reads,
// as validate runs it, for the external tests to measure.
func PropertyIDRefs(tb testing.TB, doc *ir.Document) func() []ir.Diagnostic {
	tb.Helper()
	walked := walkedFor(tb, doc)
	return func() []ir.Diagnostic { return checkPropertyIDRefs(walked.properties, walked.refs, walked.truncated) }
}

// UnionReads is how many unions passes.ConstUnions reads in doc, as it reads
// them, which reading each once holds to how many doc has.
func UnionReads(doc *ir.Document) int { return readingOf(doc, nil).reads }

// ReadingWork is the work passes.ConstUnions does watching the members of doc's
// branches, reading doc's unions and building the Enums it makes of them, as
// it counts it, with the references a walk of doc counts.
func ReadingWork(doc *ir.Document) int {
	refs := refsTo(doc.Types)
	ir.WalkDocument(doc, ir.DocumentPath, refs)
	unionReading := readingOf(doc, refs)
	unionReading.rewrite()
	return refs.membersRead + unionReading.work
}

// Watched is how many types passes.ConstUnions counts the references to in doc,
// none of which spares it the walk.
func Watched(doc *ir.Document) int { return len(refsTo(doc.Types).watched) }

// watching returns the typeRefs of ids alone.
func watching(ids []ir.TypeID) *typeRefs {
	typeRefs := refsTo(nil)
	for _, id := range ids {
		typeRefs.watched[id] = true
	}
	return typeRefs
}

// TypeReads is how many Go types a walk of doc for the references to ids
// reads for whether a value of them can hold a TypeID.
func TypeReads(doc *ir.Document, ids ...ir.TypeID) int {
	typeRefs := watching(ids)
	ir.WalkDocument(doc, ir.DocumentPath, typeRefs)
	return typeRefs.typesRead
}

// TypeRefVisits is how many values a walk of doc for the references to ids
// shows its visitor, which pruning holds to what can hold a TypeID.
func TypeRefVisits(doc *ir.Document, ids ...ir.TypeID) int {
	typeRefs, n := watching(ids), 0
	ir.WalkDocument(doc, ir.DocumentPath, ir.VisitFunc(func(value reflect.Value, at ir.WalkPath) bool {
		n++
		return typeRefs.Visit(value, at)
	}))
	return n
}

// NarrowedHolds is narrowedHolds, for the external tests that cross its limit.
func NarrowedHolds(types ir.TypeRegistry, target ir.TypeID, key ir.PropertyID, limit int) bool {
	return narrowedHolds(types, target, key, limit)
}

// WithoutEmptyKeys is withoutEmptyKeys, for the external tests.
var WithoutEmptyKeys = withoutEmptyKeys

// MaxValueJudgments is maxValueJudgments, the judgments a Validate run's value
// admission reader may take.
const MaxValueJudgments = maxValueJudgments

// ValueFindingsWithin is checkValues over doc with the run's value admission
// reader held to judgments, for the external tests that spend them.
func ValueFindingsWithin(doc *ir.Document, judgments int) []ir.Diagnostic {
	chains := newAliasChains(doc)
	admission := newValueAdmission(doc.Types.Lookup, chains.index, nil)
	admission.judgments = judgments
	diags, _ := checkValues(context.Background(), doc, chains, admission, &wireShapeCache{chains: chains}, liveTypeIDs(doc))
	return diags
}

// DiscriminatorFindings runs checkDiscriminators over doc under ctx, for
// external tests measuring its context checks independently of other families.
func DiscriminatorFindings(ctx context.Context, doc *ir.Document) ([]ir.Diagnostic, error) {
	live := liveTypeIDs(doc)
	chains := newAliasChains(doc)
	admission := newValueAdmission(doc.Types.Lookup, chains.index, nil)
	return checkDiscriminators(ctx, doc, live, irfacts.New(doc), chains, admission)
}

// DiscriminatorAndValueFindingsWithin runs checkDiscriminators and checkValues
// over doc sharing one value admission budget held to judgments.
func DiscriminatorAndValueFindingsWithin(doc *ir.Document, judgments int) []ir.Diagnostic {
	live := liveTypeIDs(doc)
	chains := newAliasChains(doc)
	admission := newValueAdmission(doc.Types.Lookup, chains.index, nil)
	admission.judgments = judgments
	diags, _ := checkDiscriminators(context.Background(), doc, live, irfacts.New(doc), chains, admission)
	more, _ := checkValues(context.Background(), doc, chains, admission, &wireShapeCache{chains: chains}, live)
	return append(diags, more...)
}

// EnumAndValueFindingsWithin runs checkMembersOutsideBounds and checkValues
// over doc sharing one value admission budget held to judgments.
func EnumAndValueFindingsWithin(doc *ir.Document, judgments int) []ir.Diagnostic {
	live := liveTypeIDs(doc)
	chains := newAliasChains(doc)
	admission := newValueAdmission(doc.Types.Lookup, chains.index, nil)
	admission.judgments = judgments
	diags, _ := checkMembersOutsideBounds(context.Background(), doc, chains, admission, live)
	more, _ := checkValues(context.Background(), doc, chains, admission, &wireShapeCache{chains: chains}, live)
	return append(diags, more...)
}
