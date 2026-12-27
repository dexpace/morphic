// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package unmodeled

import (
	"encoding/json/jsontext"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/costtest"
)

// TestCanonicalRendering_SortsMembersAndKeepsEveryOtherToken holds what a
// rendering writes: each object's members in name order at every level, names
// compared as their written bytes, and every other token as written, so `1`
// and `1.0` stay two values and an array keeps its order.
func TestCanonicalRendering_SortsMembersAndKeepsEveryOtherToken(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ value, want string }{
		"members in name order":            {`{"b":1,"a":2}`, `{"a":2,"b":1}`},
		"already canonical object":         {`{"a":1,"b":"ok","c":[true,false,null,-0.5e+2,1E-3]}`, `{"a":1,"b":"ok","c":[true,false,null,-0.5e+2,1E-3]}`},
		"nested objects sorted":            {`{"z":{"d":[{"y":1,"x":2}],"c":3},"a":null}`, `{"a":null,"z":{"c":3,"d":[{"x":2,"y":1}]}}`},
		"deep already canonical object":    {`{"a":{"b":{"c":{"d":{"e":1}}}}}`, `{"a":{"b":{"c":{"d":{"e":1}}}}}`},
		"deep already canonical array":     {`[[[[[1]]]]]`, `[[[[[1]]]]]`},
		"an array keeps its order":         {`[3,1,2]`, `[3,1,2]`},
		"a number as written":              {`1.0`, `1.0`},
		"escaped string falls back":        {`"a\nb"`, `"a\nb"`},
		"non-ASCII string falls back":      {`"é"`, `"é"`},
		"a name read right":                {`{"example":null}`, `{"example":null}`},
		"names read right in order":        {`{"example":null,"description":"d"}`, `{"description":"d","example":null}`},
		"a scalar":                         {`"text"`, `"text"`},
		"an empty object":                  {`{}`, `{}`},
		"an empty array":                   {`[]`, `[]`},
		"whitespace dropped":               {"{ \"b\" : [ 1 , 2 ] ,\n\"a\": true }", `{"a":true,"b":[1,2]}`},
		"trailing whitespace is valid":     {"{\"a\":1} \n\t ", `{"a":1}`},
		"scalar with trailing whitespace":  {"1  ", `1`},
		"negative zero and exponent forms": {`[-0,0,123,-45.67,8e9,9E-1]`, `[-0,0,123,-45.67,8e9,9E-1]`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, CanonicalRendering(jsontext.Value(tc.value)))
		})
	}
}

// TestCanonicalRendering_ANonJSONValueRendersAsItself holds a value that is no
// JSON, including trailing tokens/bytes and values nested past
// maxRenderingDepth, to rendering as its own bytes behind a NUL, alike only to
// the same bytes, and a value nested to the depth itself to rendering as JSON.
func TestCanonicalRendering_ANonJSONValueRendersAsItself(t *testing.T) {
	t.Parallel()
	nested := func(depth int) string { return strings.Repeat("[", depth) + "1" + strings.Repeat("]", depth) }
	for name, value := range map[string]string{
		"empty":                      "",
		"an unclosed object":         `{"a":`,
		"an unclosed string":         `"abc`,
		"an unclosed array":          `[1`,
		"a bad object separator":     `{"a":1;"b":2}`,
		"a bad array separator":      `[1;2]`,
		"a name that is no string":   `{1:2}`,
		"a mismatched close":         `[}`,
		"a member with no value":     `{"a"}`,
		"an unclosed nested object":  `[{`,
		"a duplicate name":           `{"a":1,"a":2}`,
		"trailing scalar token":      `1 2`,
		"trailing object token":      `{"a":1}{"b":2}`,
		"trailing garbage bytes":     `{"a":1} trailing`,
		"trailing comma after value": `{"a":1},`,
		"bare minus":                 `-`,
		"minus non-digit":            `-a`,
		"trailing dot number":        `1.`,
		"incomplete exponent":        `1e`,
		"incomplete signed exponent": `1e+`,
		"bad keyword":                `tru`,
		"bad escape in string":       `"a\q"`,
		"trailing backslash":         `"a\"`,
		"past the rendering depth":   nested(maxRenderingDepth + 1),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, "\x00"+value, CanonicalRendering(jsontext.Value(value)))
		})
	}
	assert.Equal(t, nested(maxRenderingDepth), CanonicalRendering(jsontext.Value(nested(maxRenderingDepth))), "the depth itself is read")
}

// TestCanonicalRendering_FlatCanonicalFastPathAllocatesOnce pins the 1-alloc
// fast path for already-canonical compact JSON values (no decoder allocation).
func TestCanonicalRendering_FlatCanonicalFastPathAllocatesOnce(t *testing.T) {
	prev := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(prev) })
	sample := jsontext.Value(`{"a":1,"b":"hello","c":[1,2,3],"d":{"x":true,"y":null}}`)
	allocs := testing.AllocsPerRun(20, func() {
		rendered := CanonicalRendering(sample)
		if len(rendered) != len(sample) {
			t.Fatalf("unexpected length: %d", len(rendered))
		}
	})
	assert.LessOrEqual(t, allocs, 1.0, "compact canonical JSON allocates only the returned string")

	sameAllocs := testing.AllocsPerRun(20, func() {
		if !CanonicalJSONEqual(sample, sample) {
			t.Fatal("identical compact canonical JSON must compare alike")
		}
	})
	assert.Equal(t, 0.0, sameAllocs, "CanonicalJSONEqual on compact canonical values allocates nothing")
}

// TestRenderedAlike_ComparesValuesMemberOrderAside holds two written values
// alike where they differ in member order and whitespace alone, and apart where
// a number, an array's order, a name, or trailing bytes differ.
func TestRenderedAlike_ComparesValuesMemberOrderAside(t *testing.T) {
	t.Parallel()
	assert.True(t, CanonicalJSONEqual(jsontext.Value(`{"a":1,"b":[1,2]}`), jsontext.Value(`{"b": [1,2], "a": 1}`)))
	for _, pair := range [][2]string{
		{`1`, `1.0`},
		{`[1,2]`, `[2,1]`},
		{`{"a":1}`, `{"b":1}`},
		{`{"a":`, `{"a":1}`},
		{`1`, `1 2`},
		{`{"a":1}`, `{"a":1} trailing`},
	} {
		assert.False(t, CanonicalJSONEqual(jsontext.Value(pair[0]), jsontext.Value(pair[1])), "%s and %s", pair[0], pair[1])
	}
}

// TestWholeMembers_ReadsAnObjectsMembersAsWritten holds the members and names
// read off a whole entry: each member as written, by name, the names in the
// order written, and none for what is no object.
func TestWholeMembers_ReadsAnObjectsMembersAsWritten(t *testing.T) {
	t.Parallel()
	whole := jsontext.Value(`{"type":"string","enum":[ "a" ],"x-k":{"b":1}}`)
	names, members := wholeMembers(whole)
	assert.Equal(t, map[string]string{"type": `"string"`, "enum": `[ "a" ]`, "x-k": `{"b":1}`}, stringsOf(members))
	assert.Equal(t, []string{"type", "enum", "x-k"}, names)
	assert.Equal(t, []string{"enum", "type", "minimum"}, orderedBy([]string{"minimum", "type", "enum"}, []string{"enum", "type"}),
		"in the order written, those it writes none of last")
	assert.Equal(t, []string{"a", "b"}, orderedBy([]string{"b", "a"}, []string{"a", "b", "a"}),
		"duplicate written names keep the first occurrence's rank")
	assert.Equal(t, []string{"only"}, orderedBy([]string{"only"}, []string{"a", "b"}))
	assert.Equal(t, []string{"b", "a"}, orderedBy([]string{"b", "a"}, nil))
	for name, value := range map[string]string{"empty": "", "an array": `[1]`, "a scalar": `"s"`} {
		subNames, subMembers := wholeMembers(jsontext.Value(value))
		assert.Empty(t, subMembers, name)
		assert.Empty(t, subNames, name)
	}
	for name, value := range map[string]string{
		"a name with no value": `{"a"`, "an unclosed value": `{"a":[`, "a name that is no string": `{"a":1,2:3}`,
		"a name that is no UTF-8": "{\"a\":1,\"\xff\":2}",
	} {
		subNames, subMembers := wholeMembers(jsontext.Value(value))
		assert.NotContains(t, subMembers, "b", name)
		assert.LessOrEqual(t, len(subNames), 1, name)
	}
}

// stringsOf is members with each value as a string.
func stringsOf(members map[string]jsontext.Value) map[string]string {
	out := make(map[string]string, len(members))
	for name, value := range members {
		out[name] = string(value)
	}
	return out
}

// nestedRenderingValue is depth objects each nested in the one above it, each
// writing a member before its nested one that sorts after it, so that every
// level reorders.
func nestedRenderingValue(depth int) jsontext.Value {
	return jsontext.Value(strings.Repeat(`{"b":0,"a":`, depth) + "1" + strings.Repeat("}", depth))
}

// renderingBytes returns the fewest bytes one CanonicalRendering of a value
// depth levels deep allocates, of three runs.
func renderingBytes(t *testing.T, depth int) float64 {
	t.Helper()
	prev := runtime.GOMAXPROCS(1)
	t.Cleanup(func() { runtime.GOMAXPROCS(prev) })
	value := nestedRenderingValue(depth)
	fewest := -1.0
	for range 3 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		rendered := CanonicalRendering(value)
		runtime.ReadMemStats(&after)
		require.NotEqual(t, byte(0), rendered[0], "the value renders as JSON")
		if spent := float64(after.TotalAlloc - before.TotalAlloc); fewest < 0 || spent < fewest {
			fewest = spent
		}
	}
	return fewest
}

// TestCanonicalRendering_AllocatesLinearlyInTheDepth holds what rendering a
// deep value allocates to linear growth in its depth: from 2000 levels to 4000
// it grows at most 2.5 times what it grows from 1000 to 2000. A level copying
// what the levels below it rendered grows four times. It does not run in
// parallel, since the count is process-wide.
func TestCanonicalRendering_AllocatesLinearlyInTheDepth(t *testing.T) {
	sizes := [3]int{1000, 2000, 4000}
	var bytes [3]float64
	for k, depth := range sizes {
		bytes[k] = renderingBytes(t, depth)
	}
	costtest.AssertMarginalGrowth(t, sizes, bytes, "rendering bytes")
}

// BenchmarkCanonicalRendering_FlatCanonical measures the 1-alloc compact
// canonical fast path.
func BenchmarkCanonicalRendering_FlatCanonical(b *testing.B) {
	sample := jsontext.Value(`{"a":1,"b":"hello","c":[1,2,3],"d":{"x":true,"y":null}}`)
	b.ReportAllocs()
	for b.Loop() {
		_ = CanonicalRendering(sample)
	}
}

// BenchmarkCanonicalRendering_Unsorted measures the iterative fallback path.
func BenchmarkCanonicalRendering_Unsorted(b *testing.B) {
	sample := jsontext.Value(`{"d":{"y":null,"x":true},"c":[1,2,3],"b":"hello","a":1}`)
	b.ReportAllocs()
	for b.Loop() {
		_ = CanonicalRendering(sample)
	}
}

// BenchmarkOrderedBy measures O(W + K log K) keyword ordering against a wide
// written key list.
func BenchmarkOrderedBy(b *testing.B) {
	written := make([]string, 64)
	keywords := make([]string, 32)
	for i := range written {
		written[i] = "k" + strconv.Itoa(i)
	}
	for i := range keywords {
		keywords[i] = "k" + strconv.Itoa(len(written)-1-i)
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = orderedBy(keywords, written)
	}
}
