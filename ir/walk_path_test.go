// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// listOf returns a document whose one example is a list of n string values, so
// a walk of it reaches n elements, each by an index.
func listOf(count int) *ir.Document {
	list := make([]ir.Value, count)
	for i := range list {
		list[i] = ir.Value{Kind: ir.ValueString, String: "s"}
	}
	return &ir.Document{Types: ir.TypeRegistry{"type/m": &ir.Model{
		ID:       "type/m",
		Examples: []ir.Example{{Value: &ir.Value{Kind: ir.ValueList, List: list}}},
	}}}
}

// TestWalkPath_NothingIsRenderedForAVisitThatReadsNoPath holds the walk to
// building no path a visitor does not ask for (GitHub #813). Every element of a
// list is reached by an index, which the walk used to format into a string as it
// went, so a walk of a thousand elements cost a thousand allocations more than a
// walk of ten. A visitor that never reads its path must find the two equal. It is
// not run in parallel: AllocsPerRun measures the process.
func TestWalkPath_NothingIsRenderedForAVisitThatReadsNoPath(t *testing.T) {
	short, long := listOf(10), listOf(1000)
	var reached int
	visit := ir.VisitFunc(func(reflect.Value, ir.WalkPath) bool {
		reached++
		return true
	})
	ir.WalkDocument(long, "document", visit)
	require.Greater(t, reached, 1000, "the walk must reach every element, or the count compares nothing")

	assert.Equal(t,
		testing.AllocsPerRun(10, func() { _ = ir.WalkDocument(short, "document", visit) }),
		testing.AllocsPerRun(10, func() { _ = ir.WalkDocument(long, "document", visit) }),
		"990 more elements must cost no more allocations when no path is read")
}

// TestWalkPath_StringAndAppendToRenderAlike holds the two renderings to one
// spelling at every value of a document, AppendTo after a prefix it keeps.
func TestWalkPath_StringAndAppendToRenderAlike(t *testing.T) {
	t.Parallel()
	doc := &ir.Document{Name: "api", Types: ir.TypeRegistry{"type/x/M": &ir.Model{
		ID:       "type/x/M",
		Examples: []ir.Example{{Value: &ir.Value{Kind: ir.ValueList, List: []ir.Value{{Kind: ir.ValueNull}}}}},
	}}}
	var visits int
	ir.WalkDocument(doc, "document", ir.VisitFunc(func(_ reflect.Value, at ir.WalkPath) bool {
		visits++
		assert.Equal(t, at.String(), string(at.AppendTo(nil)))
		assert.Equal(t, "prefix:"+at.String(), string(at.AppendTo([]byte("prefix:"))))
		return true
	}))
	assert.Positive(t, visits)
}

// TestWalkPath_ZeroValueIsEmpty pins the zero WalkPath, which no walk is behind:
// it renders nothing, rather than dereferencing a walk that is not there.
func TestWalkPath_ZeroValueIsEmpty(t *testing.T) {
	t.Parallel()
	var walkPath ir.WalkPath
	assert.Empty(t, walkPath.String())
	assert.Equal(t, []byte("kept"), walkPath.AppendTo([]byte("kept")))
}

// fieldAt is what WalkPath.Field reports at one path.
type fieldAt struct {
	owner reflect.Type
	name  string
	ok    bool
}

// fieldsOf walks root and returns what WalkPath.Field reports at each path the
// walk reaches, the reports at one path in walk order.
func fieldsOf(root any) map[string][]fieldAt {
	got := map[string][]fieldAt{}
	ir.WalkDocument(root, "document", ir.VisitFunc(func(_ reflect.Value, at ir.WalkPath) bool {
		owner, name, ok := at.Field()
		got[at.String()] = append(got[at.String()], fieldAt{owner, name, ok})
		return true
	}))
	return got
}

// TestWalkPath_FieldIsTheFieldThePathEndsIn holds Field to the last segment
// String spells: the field and the struct it is spelled on, a promoted field on
// the struct embedding it however deep, and none for a path ending in an
// element, a map entry, the root or an embedded struct, which spells nothing of
// its own.
func TestWalkPath_FieldIsTheFieldThePathEndsIn(t *testing.T) {
	t.Parallel()
	document, model := reflect.TypeFor[ir.Document](), reflect.TypeFor[ir.Model]()
	primitive, naming := reflect.TypeFor[ir.Primitive](), reflect.TypeFor[ir.Naming]()
	doc := fieldsOf(&ir.Document{Types: ir.TypeRegistry{
		"type/p": &ir.Primitive{ID: "type/p"},
		"type/m": &ir.Model{ID: "type/m", Deprecation: &ir.Deprecation{}, Properties: []ir.Property{{ID: "property/m/a"}}},
	}})
	none := fieldAt{}
	for _, tc := range []struct {
		path string
		want []fieldAt
	}{
		{"document", []fieldAt{none, none}},
		{"document.Types", []fieldAt{{document, "Types", true}}},
		{"document.Types[type/p].key", []fieldAt{none}},
		{"document.Types[type/p]", []fieldAt{none, none, none, none}}, // interface, pointer, Primitive, TypeCommon
		{"document.Types[type/p].Name", []fieldAt{{primitive, "Name", true}}},
		{"document.Types[type/p].Name.Source", []fieldAt{{naming, "Source", true}}},
		{"document.Types[type/p].PrimitiveKind", []fieldAt{{primitive, "PrimitiveKind", true}}},
		{"document.Types[type/m].Deprecation", []fieldAt{{model, "Deprecation", true}, {model, "Deprecation", true}}},
		{"document.Types[type/m].Properties", []fieldAt{{model, "Properties", true}}},
		{"document.Types[type/m].Properties[0]", []fieldAt{none}},
		{"document.Types[type/m].Properties[0].Name", []fieldAt{{reflect.TypeFor[ir.Property](), "Name", true}}},
	} {
		assert.Equal(t, tc.want, doc[tc.path], tc.path)
	}

	// Roots that embed a primitive: outer through middle, so a primitive's Name
	// is promoted through three embedded structs, and shadowed beside a Name of
	// its own, which hides the promoted one from Go but not from a walk.
	type (
		middle   struct{ ir.Primitive }
		outer    struct{ middle }
		shadowed struct {
			ir.Primitive
			Name ir.Naming
		}
	)

	outerType := reflect.TypeFor[outer]()
	assert.Equal(t, []fieldAt{none, none, none, none}, fieldsOf(outer{})["document"],
		"outer and the three structs it embeds, each spelled as the root")
	assert.Equal(t, []fieldAt{{outerType, "Name", true}}, fieldsOf(outer{})["document.Name"],
		"a field promoted through three embedded structs is spelled on the outermost")

	shadowedType := reflect.TypeFor[shadowed]()
	assert.Equal(t, []fieldAt{{shadowedType, "Name", true}, {shadowedType, "Name", true}}, fieldsOf(shadowed{})["document.Name"],
		"the promoted Name and the one beside it are both spelled on shadowed")
}

// TestWalkPath_FieldOfTheZeroPathIsNone pins the zero WalkPath, which no walk
// is behind: it ends in no field.
func TestWalkPath_FieldOfTheZeroPathIsNone(t *testing.T) {
	t.Parallel()
	owner, name, ok := ir.WalkPath{}.Field()
	assert.Nil(t, owner)
	assert.Empty(t, name)
	assert.False(t, ok)
}

// TestWalkPath_FieldAllocatesNothing holds Field to reading the walk's own
// steps, so a visitor may ask it of every value. It is not run in parallel:
// AllocsPerRun measures the process.
func TestWalkPath_FieldAllocatesNothing(t *testing.T) {
	doc := &ir.Document{Types: ir.TypeRegistry{
		"type/p": &ir.Primitive{ID: "type/p"},
		"type/m": &ir.Model{ID: "type/m", Properties: []ir.Property{{ID: "property/m/a"}}},
	}}
	var fields int
	asking := ir.VisitFunc(func(_ reflect.Value, at ir.WalkPath) bool {
		if _, _, ok := at.Field(); ok {
			fields++
		}
		return true
	})
	ir.WalkDocument(doc, "document", asking)
	require.Positive(t, fields, "some path must end in a field, or nothing is measured")

	assert.Empty(t, irtest.AllocatingVisits(doc, asking))
}

// TestWalkPath_LongPathsRenderWhole holds a path longer than String's stack
// buffer to rendering whole: one past it only costs an allocation more.
func TestWalkPath_LongPathsRenderWhole(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("k", 600)
	var got string
	ir.WalkDocument(map[string]int{long: 1}, "document", ir.VisitFunc(func(value reflect.Value, at ir.WalkPath) bool {
		if value.Kind() == reflect.Int {
			got = at.String()
		}
		return true
	}))
	assert.Equal(t, "document["+long+"]", got)
}

// Map key types fmt spells each its own way under %v.
type (
	stringerKey  string
	keyError     string
	formatterKey int
	plainKey     string
)

func (plainKey) Unrelated() {}

func (k stringerKey) String() string { return "<" + string(k) + ">" }

func (k keyError) Error() string { return "error " + string(k) }

func (k formatterKey) Format(state fmt.State, _ rune) { _, _ = fmt.Fprintf(state, "#%d", int(k)) }

// TestWalkPath_MapKeysAreSpelledAsFmtSpellsThem holds a key's path segment to
// fmt's %v of the key, which is what the walk spelled before it rendered keys
// itself: plainly for a string or integer with none of fmt's methods, and
// through the method otherwise. Behind an unexported field fmt cannot call one,
// so it spells the key plainly there too.
func TestWalkPath_MapKeysAreSpelledAsFmtSpellsThem(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		root any
		want string
	}{
		{"a string", map[string]int{"a": 1}, "document[a]"},
		{"a named string", map[ir.TypeID]int{"type/x/A": 1}, "document[type/x/A]"},
		{"a named string with methods, none of them fmt's", map[plainKey]int{"p": 1}, "document[p]"},
		{"a negative int", map[int]int{-7: 1}, "document[-7]"},
		{"an int8", map[int8]int{-8: 1}, "document[-8]"},
		{"a uint", map[uint]int{9: 1}, "document[9]"},
		{"a uint8", map[uint8]int{255: 1}, "document[255]"},
		{"a uintptr", map[uintptr]int{3: 1}, "document[3]"},
		{"a bool", map[bool]int{true: 1}, "document[true]"},
		{"a float", map[float64]int{1.5: 1}, "document[1.5]"},
		{"a Stringer", map[stringerKey]int{"s": 1}, "document[<s>]"},
		{"an error", map[keyError]int{"e": 1}, "document[error e]"},
		{"a Formatter", map[formatterKey]int{4: 1}, "document[#4]"},
		{"a Stringer behind an unexported field", struct{ m map[stringerKey]int }{map[stringerKey]int{"u": 1}}, "document.m[u]"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var got []string
			ir.WalkDocument(tt.root, "document", ir.VisitFunc(func(value reflect.Value, at ir.WalkPath) bool {
				if value.Kind() == reflect.Int && value.Int() == 1 {
					got = append(got, at.String())
				}
				return true
			}))
			assert.Equal(t, []string{tt.want}, got)
		})
	}
}

// countdownKey spells itself as the distance from 100, so its spellings sort in
// the opposite order to its values.
type countdownKey int

func (k countdownKey) String() string { return fmt.Sprint(100 - int(k)) }

// TestWalkPath_EntriesAreOrderedByTheirSpelling holds the walk's order to the
// spelling a path carries, so a key type spelling itself through a method is
// ordered by that spelling and not by its value.
func TestWalkPath_EntriesAreOrderedByTheirSpelling(t *testing.T) {
	t.Parallel()
	var got []string
	ir.WalkDocument(map[countdownKey]int{1: 1, 2: 1}, "document", ir.VisitFunc(func(value reflect.Value, at ir.WalkPath) bool {
		if value.Kind() == reflect.Int && value.Type() != reflect.TypeFor[countdownKey]() {
			got = append(got, at.String())
		}
		return true
	}))
	assert.Equal(t, []string{"document[98]", "document[99]"}, got)
}

// TestWalkPath_IsMapKeyIsTheKeyAlone holds IsMapKey to the step String spells
// with MapKeySuffix: a map entry's key, and not its value, a field, an element,
// the root or the zero path.
func TestWalkPath_IsMapKeyIsTheKeyAlone(t *testing.T) {
	t.Parallel()
	doc := &ir.Document{Services: []ir.Service{{Renames: map[ir.TypeID]ir.Naming{"type/x/M": {Source: "m"}}}}}
	got := map[string]bool{}
	ir.WalkDocument(doc, "document", ir.VisitFunc(func(_ reflect.Value, at ir.WalkPath) bool {
		got[at.String()] = at.IsMapKey()
		return true
	}))
	for path, want := range map[string]bool{
		"document":                                      false,
		"document.Services":                             false,
		"document.Services[0]":                          false,
		"document.Services[0].Renames":                  false,
		"document.Services[0].Renames[type/x/M].key":    true,
		"document.Services[0].Renames[type/x/M]":        false,
		"document.Services[0].Renames[type/x/M].Source": false,
	} {
		require.Contains(t, got, path)
		assert.Equal(t, want, got[path], path)
	}
	assert.False(t, ir.WalkPath{}.IsMapKey(), "the zero path ends in nothing")
}

// TestWalkPath_DepthAndAtSliceAncestors pins Depth and At on the zero path, on
// valid ancestor prefixes, and on out-of-range depths.
func TestWalkPath_DepthAndAtSliceAncestors(t *testing.T) {
	t.Parallel()
	var zero ir.WalkPath
	assert.Equal(t, 0, zero.Depth())
	assert.Empty(t, zero.At(0).String())
	assert.Empty(t, zero.At(-1).String())
	assert.Empty(t, zero.At(1).String())

	docType := reflect.TypeFor[ir.Document]()
	doc := &ir.Document{
		Types: ir.TypeRegistry{
			"type/a/M": &ir.Model{
				ID:         "type/a/M",
				Properties: []ir.Property{{ID: "property/a/M/p", Type: ir.TypeRef{Target: "type/a/M"}}},
			},
		},
	}
	var checkedTarget bool
	ir.WalkDocument(doc, "document", ir.VisitFunc(func(value reflect.Value, at ir.WalkPath) bool {
		assert.Empty(t, at.At(-1).String(), "negative depth returns zero WalkPath")
		assert.Empty(t, at.At(at.Depth()+1).String(), "depth past current returns zero WalkPath")
		assert.Equal(t, "document", at.At(0).String(), "depth 0 is always the walk root")
		assert.Equal(t, at.String(), at.At(at.Depth()).String(), "depth equal to Depth matches self")

		if at.String() == "document.Types[type/a/M].Properties[0].Type.Target" && value.Kind() == reflect.String {
			checkedTarget = true
			assert.Equal(t, 6, at.Depth())
			owner, field, ok := at.At(1).Field()
			assert.True(t, ok)
			assert.Equal(t, docType, owner)
			assert.Equal(t, "Types", field)
			assert.Equal(t, "document.Types", at.At(1).String())
			assert.Equal(t, "document.Types[type/a/M]", at.At(2).String())
		}
		return true
	}))
	assert.True(t, checkedTarget, "walk must reach the nested TypeRef.Target")
}
