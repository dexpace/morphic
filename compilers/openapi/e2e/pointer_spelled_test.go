// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"cmp"
	"maps"
	"os"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/internal/exectest"
)

// spelledHop is one step from an object of the rule table to an object it
// holds: what a document writes before and after the object held.
type spelledHop struct {
	open, shut string
	to         specrules.Kind
}

// spelledHops lists the steps from object to each object it holds: under a
// field or a patterned key, in place, as a map's entry or as a list's item.
func spelledHops(object specrules.Object) []spelledHop {
	held := func(key string, shape specrules.Shape, of specrules.Kind) (spelledHop, bool) {
		switch shape {
		case specrules.Nested:
			return spelledHop{"{" + key + ": ", "}", of}, true
		case specrules.Map:
			return spelledHop{"{" + key + ": {k: ", "}}", of}, true
		case specrules.List:
			return spelledHop{"{" + key + ": [", "]}", of}, true
		default:
			return spelledHop{}, false
		}
	}
	var out []spelledHop
	for _, field := range object.Fields {
		if spelledHop, ok := held(field.Name, field.Shape, field.Of); ok {
			out = append(out, spelledHop)
		}
	}
	for _, pattern := range object.Patterned {
		key := "k"
		switch {
		case object.Kind == specrules.Responses:
			key = "'200'"
		case strings.HasPrefix(pattern.Name, "/"):
			key = "/p"
		case strings.Contains(pattern.Name, "{"):
			key = "'{$url}'"
		}
		if spelledHop, ok := held(key, pattern.Shape, pattern.Of); ok {
			out = append(out, spelledHop)
		}
	}
	return out
}

// spelledReach returns the steps from the object of kind start to each object
// the rule table reaches from it, the fewest to each.
func spelledReach(start specrules.Kind) map[specrules.Kind][]spelledHop {
	out := map[specrules.Kind][]spelledHop{start: {}}
	for queue := []specrules.Kind{start}; len(queue) > 0; queue = queue[1:] {
		object, _ := specrules.Table().Object(queue[0])
		for _, spelledHop := range spelledHops(object) {
			if _, seen := out[spelledHop.to]; seen || spelledHop.to == specrules.Reference {
				continue
			}
			out[spelledHop.to] = append(slices.Clone(out[queue[0]]), spelledHop)
			queue = append(queue, spelledHop.to)
		}
	}
	return out
}

// spelledWithin writes inner, an object's text, at the end of hops.
func spelledWithin(hops []spelledHop, inner string) string {
	for _, spelledHop := range slices.Backward(hops) {
		inner = spelledHop.open + inner + spelledHop.shut
	}
	return inner
}

// spelledMany writes n entries of a list of entry, or of a mapping where
// keyed.
func spelledMany(n int, keyed bool, entry string) string {
	items := make([]string, n)
	for i := range items {
		items[i] = entry
		if keyed {
			items[i] = "k" + strconv.Itoa(i) + ": " + entry
		}
	}
	if keyed {
		return "{" + strings.Join(items, ", ") + "}"
	}
	return "[" + strings.Join(items, ", ") + "]"
}

// spelledCase is a document written around a key: every pointer through the
// key grows with it, so what a compile allocates more for a longer key counts
// the pointers it spells through it.
type spelledCase struct {
	name string
	doc  func(key string) string
}

// The entries a case writes under its key: of an object's field, which a
// compile names, and of a value it keeps raw, which costs it nothing an entry.
const (
	spelledEntries    = 300
	spelledRawEntries = 800
)

// spelledShapes lists the values a field is given, by name: as its shape reads
// it first, then every other, so a field is held whatever a document writes
// there.
func spelledShapes(shape specrules.Shape, all bool) map[string]string {
	of := map[string]string{
		"a map of strings": spelledMany(spelledEntries, true, "s"), "a map of objects": spelledMany(spelledEntries, true, "{}"),
		"a list of strings": spelledMany(spelledEntries, false, "s"), "a list of objects": spelledMany(spelledEntries, false, "{}"),
		"a map of lists": spelledMany(spelledEntries, true, "[a, a]"),
	}
	if all {
		return of
	}
	name := "a map of strings"
	switch shape {
	case specrules.List:
		name = "a list of objects"
	case specrules.Map:
		name = "a map of objects"
	case specrules.StringList, specrules.RawList:
		name = "a list of strings"
	default:
	}
	return map[string]string{name: of[name]}
}

// spelledLeaves lists values a raw value holds many of, by name: the first
// three wherever one stands, the rest too where all is set. Each is one a
// reader could place a finding at, or read otherwise than as written.
func spelledLeaves(all bool) map[string]string {
	leaves := map[string]string{"a key written twice": "{a: 1, a: 2}", "a merge": "{<<: {a: 1}, a: 2}", "a mapping": "{a: 1, b: 2}"}
	if !all {
		return leaves
	}
	maps.Copy(leaves, map[string]string{
		"binary": "!!binary aGk=", "infinity": ".inf", "hex": "0x10", "a huge number": "1e400", "a null key": "{~: 1}",
		"a timestamp": "2001-01-01", "a set": "!!set {a, b}", "an integer key": "{1: a}", "a boolean key": "{true: a}",
		"a tag": "!foo bar", "a long integer": "123456789012345678901234567890", "an empty key": "{'': 1}",
		"not a number": ".nan", "a $ref": "{$ref: '#/nowhere'}", "an ordered map": "!!omap [a: 1]", "a tagged string": "!!str 5",
		"a nested value": "{a: [{b: {c: [1, {d: 2, e: [3]}]}}]}",
	})
	return leaves
}

// spelledRawSpots lists where a document keeps a value raw, the value at `@`.
var spelledRawSpots = map[string]string{
	"a root extension":      "x-e: @\n",
	"a schema's example":    "components: {schemas: {S: {example: @}}}\n",
	"a schema's default":    "components: {schemas: {S: {default: @}}}\n",
	"a schema's enum":       "components: {schemas: {S: {enum: [@]}}}\n",
	"a schema's const":      "components: {schemas: {S: {const: @}}}\n",
	"a schema's examples":   "components: {schemas: {S: {examples: [@]}}}\n",
	"a schema's extension":  "components: {schemas: {S: {x-e: @}}}\n",
	"an example's value":    "components: {examples: {E: {value: @}}}\n",
	"a parameter's example": "components: {parameters: {P: {name: n, in: query, schema: {type: string}, example: @}}}\n",
	"a link's values":       "components: {links: {L: {operationId: o, requestBody: @, parameters: {p: @}}}}\n",
	"an unknown field":      "components: {schemas: {S: {zz: @}}}\ninfo2: @\n",
	"a server variable":     "servers: [{url: u, variables: {v: {default: d, x-e: @}}}]\n",
}

// spelledCases lists the documents of a version: each field of each object a
// component's $ref reaches, once, under a raw mount named by the key; a raw value
// inside each object of the table, the key inside it; and each raw spot
// holding each leaf under the key. all widens the values and the leaves.
func spelledCases(version string, all bool) []spelledCase {
	head := "openapi: " + version + "\ninfo: {title: t, version: '1'}\n"
	var cases []spelledCase
	components, _ := specrules.Table().Object(specrules.Components)
	fielded := map[string]bool{}
	for _, field := range components.Fields {
		for kind, hops := range spelledReach(field.Of) {
			object, _ := specrules.Table().Object(kind)
			for _, specrulesField := range object.Fields {
				if field.Shape != specrules.Map || fielded[object.Name+" "+specrulesField.Name] {
					continue
				}
				fielded[object.Name+" "+specrulesField.Name] = true
				for shape, value := range spelledShapes(specrulesField.Shape, all) {
					cases = append(cases, spelledCase{name: field.Name + " " + object.Name + " " + specrulesField.Name + " as " + shape,
						doc: func(key string) string {
							return head + key + ": " + spelledWithin(hops, "{"+specrulesField.Name+": "+value+"}") + "\n" +
								"components: {" + field.Name + ": {A: {$ref: '#/" + key + "'}}}\n"
						}})
				}
			}
		}
	}
	for kind, hops := range spelledReach(specrules.Document) {
		object, _ := specrules.Table().Object(kind)
		names := []string{"x-e", "zz"}
		for _, field := range object.Fields {
			if field.Shape == specrules.AnyShapeUnchecked || field.Shape == specrules.RawMap || field.Shape == specrules.RawList {
				names = append(names, field.Name)
			}
		}
		for _, name := range names {
			cases = append(cases, spelledCase{name: "inside " + object.Name + " " + name, doc: func(key string) string {
				body := spelledWithin(hops, "{"+name+": {"+key+": "+spelledMany(spelledRawEntries, true, "1")+"}}")
				return head + strings.TrimSuffix(strings.TrimPrefix(body, "{"), "}") + "\n"
			}})
		}
	}
	for spot, body := range spelledRawSpots {
		for leaf, text := range spelledLeaves(all) {
			cases = append(cases, spelledCase{name: spot + " holding " + leaf, doc: func(key string) string {
				return head + strings.ReplaceAll(body, "@", "{"+key+": "+spelledMany(spelledRawEntries, false, text)+"}")
			}})
		}
	}
	slices.SortFunc(cases, func(a, b spelledCase) int { return cmp.Compare(a.name, b.name) })
	return cases
}

// compileBytes returns the bytes a compile of src allocates.
func compileBytes(t *testing.T, src string) int {
	t.Helper()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	_, _, err := openapi.New().Compile(t.Context(), []compilers.Source{openapitest.SourceOf(src)}, compilers.Options{})
	runtime.ReadMemStats(&after)
	require.NoError(t, err)
	return int(after.TotalAlloc - before.TotalAlloc)
}

// The keys a case is written around, and what a compile may allocate for each
// byte the long one adds: spelledPerNode pointers for each node the total
// names through the key, and spelledPerKey for the key itself. A compile
// spells a named node's pointer under a hundred times, in the walks of the
// binder, the rule table and the lowering and in the IDs.
const (
	spelledShortKey = 20
	spelledLongKey  = 920
	spelledPerNode  = 200
	spelledPerKey   = 300
)

// spelledMinors lists a version of each minor the rule table tells apart, the
// last the one whose cases are widened.
var spelledMinors = []string{"3.0.3", "3.1.1", "3.2.0"}

// spelledGCPercent is the pace the child collects at (debug.SetGCPercent).
const spelledGCPercent = 400

// spelledAlone names the variable telling a run of this test binary that it is
// the child TestCompile_SpellsNoPointerTheNamedTotalLeavesOut starts.
const spelledAlone = "MORPHIC_E2E_SPELLED_ALONE"

// TestCompile_SpellsNoPointerTheNamedTotalLeavesOut holds a whole compile to
// the total the pointer bound's second weighing takes
// (docs/compilers/openapi.md#source-budgets): for each case spelledCases
// lists, what a compile allocates more for a longer key is within a constant
// of what the total grows by, so no walk spells a pointer at each entry of a
// value the total counts by its root. A short run holds the last minor alone.
// The count is process-wide, so the cases run in a child running nothing else,
// and the test runs in parallel with the rest of the package.
func TestCompile_SpellsNoPointerTheNamedTotalLeavesOut(t *testing.T) {
	if os.Getenv(spelledAlone) == "" {
		t.Parallel()
		runAloneInChild(t, spelledAlone)
		return
	}
	previous := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	// The count is of bytes allocated, which collecting less often moves only
	// by what a collection empties, as a pool, alike for both compiles of a
	// case. The child's heap stays small, so it collects at a fourth the pace.
	previousPercent := debug.SetGCPercent(spelledGCPercent)
	t.Cleanup(func() { debug.SetGCPercent(previousPercent) })
	for i, version := range spelledMinors {
		last := i == len(spelledMinors)-1
		if last || !testing.Short() {
			spellsWithinTheTotal(t, spelledCases(version, last && !testing.Short()))
		}
	}
}

// runAloneInChild runs t's test in a child, a run of this test binary told by
// the variable named alone that it is the child, and fails t where the child
// does not report the test passed. The child takes -test.short from this run,
// and times out where this run does, with its own stacks.
func runAloneInChild(t *testing.T, alone string) {
	t.Helper()
	var timeout time.Duration // none, as this run has none
	if deadline, bounded := t.Deadline(); bounded {
		timeout = time.Until(deadline)
	}
	args := []string{"-test.run=^" + t.Name() + "$", "-test.v", "-test.short=" + strconv.FormatBool(testing.Short()),
		"-test.timeout=" + timeout.String()}
	out, err := exectest.Command(t.Context(), t, []string{alone + "=1"}, os.Args[0], args...).CombinedOutput()
	require.NoError(t, err, "the child running %s failed:\n%s", t.Name(), out)
	// A pattern naming no test passes too, having run nothing.
	require.Contains(t, string(out), "--- PASS: "+t.Name()+" ", "the child ran %s:\n%s", t.Name(), out)
}

// spellsWithinTheTotal holds each of cases to what its total grows by, the
// fewest of three compiles where one is past. A case whose total is not taken
// is left to the first total.
func spellsWithinTheTotal(t *testing.T, cases []spelledCase) {
	t.Helper()
	short, long := strings.Repeat("K", spelledShortKey), strings.Repeat("K", spelledLongKey)
	taken := 0
	for _, spelledCase := range cases {
		narrow, wide := spelledCase.doc(short), spelledCase.doc(long)
		low, whole := reftable.NamedPointerBytes(t.Context(), openapitest.YAMLDocument(t, narrow), 1<<22)
		high, alsoWhole := reftable.NamedPointerBytes(t.Context(), openapitest.YAMLDocument(t, wide), 1<<22)
		if !whole || !alsoWhole {
			continue
		}
		taken++
		allowed := (spelledPerNode*(high-low)/(spelledLongKey-spelledShortKey) + spelledPerKey) * (spelledLongKey - spelledShortKey)
		spent := compileBytes(t, wide) - compileBytes(t, narrow)
		for range 2 {
			if spent <= allowed {
				break
			}
			spent = min(spent, compileBytes(t, wide)-compileBytes(t, narrow))
		}
		assert.LessOrEqual(t, spent, allowed, "%s: the pointers spelled through the key, for %d bytes the total names", spelledCase.name, high-low)
	}
	require.Greater(t, taken, len(cases)*9/10, "the total is taken for the cases")
}
