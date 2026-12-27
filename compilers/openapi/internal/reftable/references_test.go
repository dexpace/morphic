// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable_test

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
)

// objectsSpec writes a reference object of each way one reads: chains,
// targets of another kind and of raw YAML, pointers RFC 6901 reads otherwise
// than the parser library, a path item's fields read in place, a loop and a
// read needing itself.
const objectsSpec = `openapi: 3.1.0
info: {title: t, version: '1'}
paths:
  /a:
    $ref: '#/paths/~1b'
    put: {requestBody: {content: {a/b: {schema: {type: string}}}}, responses: {'200': {description: ok}}}
  /b:
    post: {requestBody: {content: {a/b: {schema: {type: string}}}}, responses: {'200': {description: ok}}}
  x-lib:
    q: {name: q, in: query}
components:
  parameters:
    Chain: {$ref: '#/components/parameters/Middle'}
    Middle: {$ref: '#/components/parameters/End'}
    End: {name: e, in: query}
    Header: {$ref: '#/components/headers/H'}
    Schema: {$ref: '#/components/schemas/S'}
    Raw: {$ref: '#/x-p/q'}
    Scalar: {$ref: '#/x-p/s'}
    Slash: {$ref: '#/x-p/q/'}
    Empty: {$ref: '#/x-p/e/'}
    Name: {$ref: '#q'}
    Merged: {$ref: '#/x-m/q'}
    Wide: {$ref: '#/x-p/😀'}
    External: {$ref: 'other.yaml#/P'}
    Resource: {$ref: 'https://x.test/s#/missing'}
    Paths: {$ref: '#/paths/x-lib/q'}
  requestBodies:
    Beside: {$ref: '#/paths/~1a/put/requestBody'}
    Through: {$ref: '#/paths/~1a/post/requestBody'}
    L1: {$ref: '#/components/requestBodies/L2'}
    L2: {$ref: '#/components/requestBodies/L1'}
  responses:
    NeedsB: {$ref: '#/components/responses/NeedsA/headers/H'}
    NeedsA: {$ref: '#/components/responses/NeedsB/headers/H'}
  headers:
    H: {schema: {type: string}}
  schemas:
    S: {type: string}
    Identified: {$id: 'https://x.test/s', type: object}
    D1: {discriminator: {propertyName: k, mapping: {a: '#/components/schemas/S'}}}
    D2: {discriminator: {propertyName: k, mapping: {b: '#/components/schemas/S'}}}
x-p:
  q: {name: q, in: query}
  s: a string
  e: {"": {name: e, in: query}}
  "😀": {name: w, in: query}
x-m: {<<: [{o: {name: o, in: query}}, {q: {name: q, in: query}}]}
`

// referenceAt returns the table's entry for the reference object of kind at
// the source pointer site.
func referenceAt(t *testing.T, table *reftable.ReferenceTargetTable, site jsontext.Pointer, kind reftable.RefKind) reftable.ObjectRef {
	t.Helper()
	reference, ok := table.ObjectRef(documentPointerAt(site), kind)
	require.True(t, ok, "a reference at %s", site)
	return reference
}

// TestBind_ReadsEachReferenceObject pins one row per way a reference object's
// $ref reads: where its chain ends, or why its own hop lands on no object of
// its kind (docs/compilers/openapi.md#references).
func TestBind_ReadsEachReferenceObject(t *testing.T) {
	t.Parallel()
	table := bound(t, objectsSpec, self)
	const params, bodies = "/components/parameters/", "/components/requestBodies/"
	ends := map[jsontext.Pointer]jsontext.Pointer{
		params + "Chain":   params + "End",
		params + "Raw":     "/x-p/q",
		params + "Empty":   "/x-p/e/",
		params + "Merged":  "/x-m/q",
		params + "Wide":    "/x-p/😀",
		params + "Paths":   "/paths/x-lib/q",
		bodies + "Beside":  "/paths/~1a/put/requestBody",
		bodies + "Through": "/paths/~1b/post/requestBody",
	}
	for site, end := range ends {
		kind := reftable.RefParameter
		if strings.HasPrefix(string(site), bodies) {
			kind = reftable.RefRequestBody
		}
		reference := referenceAt(t, table, site, kind)
		assert.Equal(t, reftable.Chain{Status: reftable.Resolved, End: documentPointerAt(end), Hops: hopsTo(site)}, reference.Chain, site)
	}
	fails := map[jsontext.Pointer]reftable.Hop{
		params + "Header":   {Ref: "#/components/headers/H", Status: reftable.Unresolved, Reason: reftable.NotObject, Detail: "parameter"},
		params + "Schema":   {Ref: "#/components/schemas/S", Status: reftable.Unresolved, Reason: reftable.NotObject, Detail: "parameter"},
		params + "Scalar":   {Ref: "#/x-p/s", Status: reftable.Unresolved, Reason: reftable.NotObject, Detail: "parameter"},
		params + "Slash":    {Ref: "#/x-p/q/", Status: reftable.Unresolved, Reason: reftable.NoTarget},
		params + "Name":     {Ref: "#q", Status: reftable.Unresolved, Reason: reftable.BadPointer},
		params + "External": {Ref: "other.yaml#/P", Status: reftable.Unresolved, Reason: reftable.ExternalOff},
		params + "Resource": {Ref: "https://x.test/s#/missing", Status: reftable.Unresolved,
			Reason: reftable.NoResourceTarget, Detail: "https://x.test/s"},
	}
	for site, hop := range fails {
		reference := referenceAt(t, table, site, reftable.RefParameter)
		assert.Equal(t, hop, reference.Hop, site)
		assert.Equal(t, reftable.Unresolved, reference.Chain.Status, site)
	}
	for _, name := range []jsontext.Pointer{"NeedsA", "NeedsB"} {
		reference := referenceAt(t, table, "/components/responses/"+name, reftable.RefResponse)
		assert.Equal(t, reftable.Unpassable, reference.Hop.Reason, "%s: a read needing the read that needs it", name)
	}
}

// hopsTo is how many $refs the chain from site in objectsSpec reads.
func hopsTo(site jsontext.Pointer) int {
	if site == "/components/parameters/Chain" {
		return 2
	}
	return 1
}

// TestBind_ReportsALoopOfReferenceObjectsAtItsLeastMember pins a loop of
// reference objects as a loop of schema $refs is read: found whole, at its
// least member, its kind named, each member's chain Cyclic.
func TestBind_ReportsALoopOfReferenceObjectsAtItsLeastMember(t *testing.T) {
	t.Parallel()
	table := bound(t, objectsSpec, self)
	var loops []reftable.Loop
	for _, loop := range table.Loops() {
		if loop.Kind != 0 {
			loops = append(loops, loop)
		}
	}
	l1, l2 := documentPointerAt("/components/requestBodies/L1"), documentPointerAt("/components/requestBodies/L2")
	assert.Equal(t, []reftable.Loop{{Members: []reftable.DocumentPointer{l1, l2}, Site: l1, Kind: reftable.RefRequestBody}}, loops)
	for _, documentPointer := range []reftable.DocumentPointer{l1, l2} {
		reference, ok := table.ObjectRef(documentPointer, reftable.RefRequestBody)
		require.True(t, ok)
		assert.Equal(t, reftable.Chain{Status: reftable.Cyclic, PositionLiesOnReferenceCycle: true}, reference.Chain)
	}
}

// TestBind_ReferenceObjectsAnswerAlikeInEitherOrder pins that what the table
// reads of reference objects depends on what the document says, not the
// order it says it in.
func TestBind_ReferenceObjectsAnswerAlikeInEitherOrder(t *testing.T) {
	t.Parallel()
	before, rest, ok := strings.Cut(objectsSpec, "  parameters:\n")
	require.True(t, ok)
	params, after, ok := strings.Cut(rest, "  requestBodies:\n")
	require.True(t, ok)
	lines := strings.SplitAfter(params, "\n")
	slices.Reverse(lines)
	reversed := before + "  parameters:\n" + strings.Join(lines, "") + "  requestBodies:\n" + after
	forward, backward := bound(t, objectsSpec, self), bound(t, reversed, self)
	assert.Equal(t, forward.ObjectRefs(), backward.ObjectRefs())
	assert.Equal(t, forward.ExternalObjectTargets(), backward.ExternalObjectTargets())
	assert.Equal(t, forward.Loops(), backward.Loops())
}

// TestBind_StopsReferenceObjectsAtItsBudget pins the budget over reference
// objects: the cost itself suffices, every limit short of it cuts the table,
// and a reference answered within the cut is answered as in full, or stopped,
// never otherwise, the same way each time.
func TestBind_StopsReferenceObjectsAtItsBudget(t *testing.T) {
	t.Parallel()
	full := bound(t, objectsSpec, self)
	require.False(t, full.Exhausted())
	cfg := self
	cfg.Limit = budget.AtMost(full.Steps())
	require.False(t, bound(t, objectsSpec, cfg).Exhausted(), "the cost itself suffices")
	want := map[reftable.DocumentPointer]reftable.ObjectRef{}
	for _, reference := range full.ObjectRefs() {
		want[reference.Site] = reference
	}
	stopped := 0
	for limit := 1; limit < full.Steps(); limit++ {
		cfg.Limit = budget.AtMost(limit)
		cut := bound(t, objectsSpec, cfg)
		require.True(t, cut.Exhausted(), "limit %d", limit)
		assert.Equal(t, cut.ObjectRefs(), bound(t, objectsSpec, cfg).ObjectRefs(), "limit %d", limit)
		for _, reference := range cut.ObjectRefs() {
			if reference.Hop.Status == reftable.OverBudget || reference.Chain.Status == reftable.OverBudget {
				stopped++
				continue
			}
			assert.Equal(t, want[reference.Site], reference, "limit %d: an answer within the budget is the full one", limit)
		}
	}
	assert.Positive(t, stopped, "some limit stops a reference object")
}

// TestBind_CountsReferenceObjectWorkLinear pins the cost of reference objects
// in steps: twice the aliases in a chain, or twice the references naming the
// head of one, cost about twice the work, as each position of a chain is
// settled once however many references enter it (GitHub #1468).
func TestBind_CountsReferenceObjectWorkLinear(t *testing.T) {
	t.Parallel()
	alias := func(i int) string { return fmt.Sprintf("    P%d: {$ref: '#/components/parameters/P%d'}\n", i, i+1) }
	shapes := map[string]func(b *strings.Builder, n int){
		"a chain": func(b *strings.Builder, count int) {
			for i := range count {
				b.WriteString(alias(i))
			}
			fmt.Fprintf(b, "    P%d: {name: q, in: query}\n", count)
		},
		"references into one chain": func(b *strings.Builder, count int) {
			for i := range 64 {
				b.WriteString(alias(i))
			}
			b.WriteString("    P64: {name: q, in: query}\n")
			for i := range count {
				fmt.Fprintf(b, "    U%d: {$ref: '#/components/parameters/P0'}\n", i)
			}
		},
	}
	for name, shape := range shapes {
		steps := func(count int) int {
			var b strings.Builder
			b.WriteString(head + "components:\n  parameters:\n")
			shape(&b, count)
			table := bound(t, b.String(), self)
			require.False(t, table.Exhausted(), name)
			return table.Steps()
		}
		short, long := steps(1_000), steps(2_000)
		assert.Less(t, long, 5*short/2, "%s: twice the references, about twice the work", name)
	}
}

// TestBind_PlacesEachObjectLandingAtTheLeastReferenceReachingIt pins the
// object landings: each position of raw YAML a reference object's chain lands
// on, read as its kind, placed at the least reference whose chain reaches it.
func TestBind_PlacesEachObjectLandingAtTheLeastReferenceReachingIt(t *testing.T) {
	t.Parallel()
	table := bound(t, head+"components:\n  parameters:\n    B: {$ref: '#/x-p/q'}\n    A: {$ref: '#/x-p/r'}\n"+
		"x-p:\n  r: {$ref: '#/x-p/q'}\n  q: {name: q, in: query}\n", self)
	reached := func(pointer, site jsontext.Pointer) reftable.ExternalObjectTarget {
		return reftable.ExternalObjectTarget{At: documentPointerAt(pointer), Kind: reftable.RefParameter, Name: "spec.yaml", Site: documentPointerAt(site), Reached: true}
	}
	assert.Equal(t, []reftable.ExternalObjectTarget{
		reached("/x-p/q", "/components/parameters/A"),
		reached("/x-p/r", "/components/parameters/A"),
	}, table.ExternalObjectTargets())
}

// TestBind_AReferenceObjectWaitsForAHeldDocument pins reference objects whose
// reading waits for a document an absolute URI names: one naming it, one
// whose chain passes that one, and one whose pointer passes it, each answered
// once the pass has read the document, as if it had been read first.
func TestBind_AReferenceObjectWaitsForAHeldDocument(t *testing.T) {
	t.Parallel()
	table := bound(t, head+`components:
  parameters:
    A: {$ref: 'https://x.test/p.yaml#/P'}
    B: {$ref: '#/components/parameters/A'}
    C: {$ref: '#/components/parameters/A/x-alt'}
`, withDocuments(map[string]string{"https://x.test/p.yaml": "P: {name: p, in: query, x-alt: {name: q, in: query}}\n"}))
	other := reftable.DocID(1)
	require.Equal(t, "https://x.test/p.yaml", table.Document(other).Name)
	for site, end := range map[jsontext.Pointer]reftable.DocumentPointer{
		"A": {Doc: other, Pointer: "/P"},
		"B": {Doc: other, Pointer: "/P"},
		"C": {Doc: other, Pointer: "/P/x-alt"},
	} {
		reference := referenceAt(t, table, "/components/parameters/"+site, reftable.RefParameter)
		assert.Equal(t, reftable.Resolved, reference.Chain.Status, site)
		assert.Equal(t, end, reference.Chain.End, site)
	}
}

// TestBind_ReadsOnePositionAsTwoKinds pins raw YAML that references of two
// kinds reach: a landing of each kind, and a loop of reference objects
// reported once, at its least member, as the lesser kind.
func TestBind_ReadsOnePositionAsTwoKinds(t *testing.T) {
	t.Parallel()
	table := bound(t, head+`components:
  parameters:
    P: {$ref: '#/x-l/q'}
    LP: {$ref: '#/x-l/a'}
  headers:
    H: {$ref: '#/x-l/q'}
    LH: {$ref: '#/x-l/a'}
x-l:
  a: {$ref: '#/x-l/b'}
  b: {$ref: '#/x-l/a'}
  q: {name: q, in: query, schema: {type: string}}
`, self)
	var kinds []reftable.RefKind
	for _, objectLanding := range table.ExternalObjectTargets() {
		if objectLanding.At == documentPointerAt("/x-l/q") {
			kinds = append(kinds, objectLanding.Kind)
		}
	}
	assert.Equal(t, []reftable.RefKind{reftable.RefParameter, reftable.RefHeader}, kinds)
	require.Len(t, table.Loops(), 1)
	assert.Equal(t, reftable.Loop{Members: []reftable.DocumentPointer{documentPointerAt("/x-l/a"), documentPointerAt("/x-l/b")}, Site: documentPointerAt("/x-l/a"),
		Kind: reftable.RefParameter}, table.Loops()[0])
}

// TestPositionOrder_ReadsTheSourceFirstThenEachDocumentByName pins the order a
// table reads positions in, whatever order it read the documents in: b.yaml
// is read first, as a.yaml is named only from it. Within a document a pointer
// is read as it is written, an array index by its number.
func TestPositionOrder_ReadsTheSourceFirstThenEachDocumentByName(t *testing.T) {
	t.Parallel()
	table := bound(t, head+`components:
  parameters:
    A: {$ref: 'b.yaml#/P'}
    B: {$ref: 'b.yaml#/Q'}
`, withDocuments(map[string]string{
		"a.yaml": "P: {name: a, in: query}\n",
		"b.yaml": "P: {name: b, in: query}\nQ: {$ref: 'a.yaml#/P'}\n",
	}))
	b, ok := table.Find("b.yaml")
	require.True(t, ok)
	a, ok := table.Find("a.yaml")
	require.True(t, ok)
	require.Less(t, b, a, "b.yaml is read first")
	order := reftable.PositionOrder(table)
	assert.Negative(t, order(reftable.DocumentPointer{Doc: a, Pointer: "/P"}, reftable.DocumentPointer{Doc: b, Pointer: "/A"}))
	assert.Negative(t, order(documentPointerAt("/z"), reftable.DocumentPointer{Doc: a, Pointer: "/A"}))
	assert.Negative(t, order(reftable.DocumentPointer{Doc: a, Pointer: "/A"}, reftable.DocumentPointer{Doc: a, Pointer: "/P"}))
	assert.Negative(t, order(documentPointerAt("/allOf/9"), documentPointerAt("/allOf/10")), "an index by its number")
}

// TestSortPositions_SortsAsTheTableReadsPositions pins the sort of positions
// by keys written once: it orders them as PositionOrder does, the source's
// first, then each other document's by its name, within one by pointer as it
// is written, whatever order they are given in.
func TestSortPositions_SortsAsTheTableReadsPositions(t *testing.T) {
	t.Parallel()
	table := bound(t, head+`components:
  parameters:
    A: {$ref: 'b.yaml#/P'}
    B: {$ref: 'b.yaml#/Q'}
`, withDocuments(map[string]string{
		"a.yaml": "P: {name: a, in: query}\n",
		"b.yaml": "P: {name: b, in: query}\nQ: {$ref: 'a.yaml#/P'}\n",
	}))
	b, ok := table.Find("b.yaml")
	require.True(t, ok)
	a, ok := table.Find("a.yaml")
	require.True(t, ok)
	want := []reftable.DocumentPointer{documentPointerAt("/allOf/9"), documentPointerAt("/allOf/10"), documentPointerAt("/z"),
		{Doc: a, Pointer: "/A"}, {Doc: a, Pointer: "/P"}, {Doc: b, Pointer: "/A"}}
	positions := []reftable.DocumentPointer{want[4], want[5], want[2], want[1], want[3], want[0]}

	reftable.SortPositions(table, positions)

	assert.Equal(t, want, positions)
	assert.True(t, slices.IsSortedFunc(positions, reftable.PositionOrder(table)), "the order PositionOrder reads")
}

// TestRefKind_SpellsEachKind pins how a kind of object reads in a message.
func TestRefKind_SpellsEachKind(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "schema", reftable.RefKind(0).String())
	assert.Equal(t, "request body", reftable.RefRequestBody.String())
	assert.Equal(t, "media type", reftable.RefMediaType.String())
	assert.Equal(t, "object", (reftable.RefMediaType + 1).String())
}
