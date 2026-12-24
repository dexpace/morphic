// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/options"
	"github.com/dexpace/morphic/ir"
)

// randomLeaves holds a member of each kind of plain type but a struct, under
// each tag that decides whether an encoding leaves it out.
type randomLeaves struct {
	PlainFlag    bool              `json:"plainFlag"`
	ZeroFlag     bool              `json:"zeroFlag,omitzero"`
	PlainText    string            `json:"plainText"`
	EmptyText    string            `json:"emptyText,omitempty"`
	PlainNumber  int               `json:"plainNumber"`
	QuotedNumber int               `json:"quotedNumber,string"`
	ZeroNumber   float64           `json:"zeroNumber,omitzero"`
	PlainPair    [2]int            `json:"plainPair"`
	PlainList    []string          `json:"plainList"`
	ZeroList     []string          `json:"zeroList,omitzero"`
	EmptyList    []string          `json:"emptyList,omitempty"`
	PlainPage    *int              `json:"plainPage"`
	ZeroPage     *int              `json:"zeroPage,omitzero"`
	PlainRows    map[string]string `json:"plainRows"`
	EmptyRows    map[string]string `json:"emptyRows,omitempty"`
}

// randomBranch holds randomLeaves by value, through a pointer and in a map.
type randomBranch struct {
	PlainLeaves randomLeaves            `json:"plainLeaves"`
	ZeroLeaves  randomLeaves            `json:"zeroLeaves,omitzero"`
	PlainHeld   *randomLeaves           `json:"plainHeld"`
	ZeroHeld    *randomLeaves           `json:"zeroHeld,omitzero"`
	PlainTable  map[string]randomLeaves `json:"plainTable"`
	EmptyTable  map[string]randomLeaves `json:"emptyTable,omitempty"`
}

// randomOptions holds randomBranch the same ways, so a struct left out whole
// can hold another two levels down.
type randomOptions struct {
	Leaves      randomLeaves            `json:"leaves"`
	PlainBranch randomBranch            `json:"plainBranch"`
	ZeroBranch  randomBranch            `json:"zeroBranch,omitzero"`
	ZeroHeld    *randomBranch           `json:"zeroHeld,omitzero"`
	EmptyTable  map[string]randomBranch `json:"emptyTable,omitempty"`
}

// randomKeys are the keys a random map holds, one of them escaped in a pointer.
var randomKeys = []string{"a", "b/c", "d"}

// randomize sets each member beneath value to one of a few values, its zero
// among them, one time in rarity, and leaves the others.
func randomize(random *rand.Rand, value reflect.Value, rarity int) {
	if value.Kind() == reflect.Struct {
		for _, member := range value.Fields() {
			randomize(random, member, rarity)
		}
		return
	}
	if random.IntN(rarity) != 0 {
		return
	}
	switch value.Kind() {
	case reflect.Bool:
		value.SetBool(random.IntN(2) == 0)
	case reflect.String:
		value.SetString([]string{"", "x", "y"}[random.IntN(3)])
	case reflect.Int:
		value.SetInt(int64(random.IntN(3)))
	case reflect.Float64:
		value.SetFloat(float64(random.IntN(3)) / 2)
	case reflect.Array:
		randomize(random, value.Index(random.IntN(value.Len())), 1)
	case reflect.Slice:
		value.Set([]reflect.Value{
			reflect.Zero(value.Type()), reflect.MakeSlice(value.Type(), 0, 0), reflect.ValueOf([]string{"x"}), reflect.ValueOf([]string{""}),
		}[random.IntN(4)])
	case reflect.Pointer:
		value.SetZero()
		if random.IntN(3) != 0 {
			value.Set(reflect.New(value.Type().Elem()))
			randomize(random, value.Elem(), 4)
		}
	case reflect.Map:
		value.SetZero()
		if random.IntN(4) == 0 {
			return
		}
		value.Set(reflect.MakeMap(value.Type()))
		for _, key := range randomKeys[:random.IntN(len(randomKeys)+1)] {
			entry := reflect.New(value.Type().Elem()).Elem()
			randomize(random, entry, 4)
			value.SetMapIndex(reflect.ValueOf(key), entry)
		}
	default:
		panic("no random " + value.Kind().String())
	}
}

// randomConfiguration returns a configuration writing some of the members of a
// struct of type goType, one written an object writing some of its own.
func randomConfiguration(t *testing.T, random *rand.Rand, goType reflect.Type) map[string]any {
	t.Helper()
	written := map[string]any{}
	for field := range goType.Fields() {
		if random.IntN(6) != 0 {
			continue
		}
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		written[name] = randomWritten(t, random, field)
	}
	return written
}

// randomWritten returns what a configuration writes for field: an object for a
// struct, a map or a pointer to a struct, a null for a pointer at times, and
// otherwise a random value as json writes it.
func randomWritten(t *testing.T, random *rand.Rand, field reflect.StructField) any {
	t.Helper()
	held := field.Type
	if held.Kind() == reflect.Pointer {
		if held = held.Elem(); random.IntN(3) == 0 {
			return jsontext.Value("null")
		}
	}
	switch {
	case held.Kind() == reflect.Struct:
		return randomConfiguration(t, random, held)
	case held.Kind() == reflect.Map && held.Elem().Kind() == reflect.Struct:
		return map[string]any{randomKeys[random.IntN(len(randomKeys))]: randomConfiguration(t, random, held.Elem())}
	case held.Kind() == reflect.Map:
		return map[string]any{randomKeys[random.IntN(len(randomKeys))]: []string{"", "w"}[random.IntN(2)]}
	}
	value := reflect.New(held).Elem()
	randomize(random, value, 1)
	encoded, err := json.Marshal(value.Interface(), json.StringifyNumbers(strings.HasSuffix(string(field.Tag), `string"`)))
	require.NoError(t, err)
	return jsontext.Value(encoded)
}

// movedOracle finds what the report should say of two values by reading their
// Go types, which the report never does.
type movedOracle struct {
	t     *testing.T
	moved []movedPlace
	// set counts the places the configuration sets whole.
	set int
}

// movedPlace is one default two values hold differently, by its unescaped path.
type movedPlace struct {
	path          []string
	before, after string
}

// place is what one of the two values holds at a path: a struct's member, whose
// zero is no more than none, or an entry of a map or what a pointer points to,
// whose zero is a value.
type place struct {
	value    reflect.Value
	isMember bool
	tag      string
}

// isHeld reports whether the place holds a value the report tells from none.
func (p place) isHeld() bool {
	if !p.value.IsValid() || (p.isMember && p.value.IsZero()) {
		return false
	}
	hasLength := p.value.Kind() == reflect.Slice || p.value.Kind() == reflect.Map || p.value.Kind() == reflect.String
	return !strings.HasSuffix(p.tag, ",omitempty") || !hasLength || p.value.Len() > 0
}

// compare records each default beneath path that before and after hold
// differently and written does not set.
func (o *movedOracle) compare(path []string, written any, before, after place) {
	if _, isObject := written.(map[string]any); written != nil && !isObject {
		o.set++
		return
	}
	switch {
	case !before.isHeld() && !after.isHeld():
		return
	case !before.isHeld():
		before.value = reflect.Value{}
	case !after.isHeld():
		after.value = reflect.Value{}
	}
	for _, side := range []*place{&before, &after} {
		if side.value.Kind() == reflect.Pointer {
			side.value = side.value.Elem()
		}
	}
	held := before.value
	if !held.IsValid() {
		held = after.value
	}
	if held.Kind() != reflect.Struct && held.Kind() != reflect.Map {
		if texts := [2]string{o.text(before), o.text(after)}; texts[0] != texts[1] {
			o.moved = append(o.moved, movedPlace{path: path, before: texts[0], after: texts[1]})
		}
		return
	}
	names, beforeMembers := membersOf(before.value)
	afterNames, afterMembers := membersOf(after.value)
	members, _ := written.(map[string]any)
	names = append(names, afterNames...)
	slices.Sort(names)
	anyHeld := false
	for _, name := range slices.Compact(names) {
		anyHeld = anyHeld || beforeMembers[name].isHeld() || afterMembers[name].isHeld()
		o.compare(append(slices.Clip(path), name), members[name], beforeMembers[name], afterMembers[name])
	}
	if !anyHeld && before.value.IsValid() != after.value.IsValid() {
		o.moved = append(o.moved, movedPlace{path: path, before: o.emptyText(before), after: o.emptyText(after)})
	}
}

// membersOf returns the members of a struct or the entries of a map by name,
// none for no value.
func membersOf(value reflect.Value) ([]string, map[string]place) {
	members := map[string]place{}
	var names []string
	switch value.Kind() {
	case reflect.Struct:
		for field, member := range value.Fields() {
			tag := field.Tag.Get("json")
			name, _, _ := strings.Cut(tag, ",")
			names = append(names, name)
			members[name] = place{value: member, isMember: true, tag: tag}
		}
	case reflect.Map:
		for _, key := range value.MapKeys() {
			names = append(names, key.String())
			members[key.String()] = place{value: value.MapIndex(key)}
		}
	default:
	}
	return names, members
}

// text is what the report says of a value that is no object, or of none.
func (o *movedOracle) text(at place) string {
	if !at.value.IsValid() {
		return unwritten
	}
	encoded, err := json.Marshal(at.value.Interface(), json.StringifyNumbers(strings.HasSuffix(at.tag, ",string")))
	require.NoError(o.t, err)
	return "the default " + strconv.Quote(string(encoded))
}

// emptyText is what the report says of an object holding no member, or of none.
func (o *movedOracle) emptyText(at place) string {
	if !at.value.IsValid() {
		return unwritten
	}
	return `the default "{}"`
}

// TestDecode_ReportsEachMovedDefaultOfRandomValues holds the report to exactly
// the defaults movedOracle finds, over random defaults at two versions and
// random configurations of plain types: every one that moved, none the
// configuration sets, and none the two versions hold alike, one a struct left
// out whole holds at its zero among them.
func TestDecode_ReportsEachMovedDefaultOfRandomValues(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(1, 2))
	var findings, set int
	for range 800 {
		var first randomOptions
		randomize(random, reflect.ValueOf(&first).Elem(), 8)
		second := cloneThroughJSON(t, first)
		randomize(random, reflect.ValueOf(&second).Elem(), 12)
		written := randomConfiguration(t, random, reflect.TypeFor[randomOptions]())
		written["leaves"] = randomConfiguration(t, random, reflect.TypeFor[randomLeaves]())
		schema := options.Schema[randomOptions]{Versions: []options.Version[randomOptions]{{Defaults: first}, {Defaults: second}}}
		raw, err := json.Marshal(written, json.Deterministic(true))
		require.NoError(t, err)
		_, _, report, err := options.Decode(schema, []byte(strings.Replace(string(raw), "{", `{"version":1,`, 1)), behindCode)
		require.NoError(t, err, "%s", raw)

		before, after := cloneThroughJSON(t, first), cloneThroughJSON(t, second)
		require.NoError(t, json.Unmarshal(raw, &before))
		require.NoError(t, json.Unmarshal(raw, &after))
		oracle := movedOracle{t: t}
		oracle.compare(nil, written, place{value: reflect.ValueOf(before)}, place{value: reflect.ValueOf(after)})
		slices.SortFunc(oracle.moved, func(a, b movedPlace) int { return slices.Compare(a.path, b.path) })
		want := make([]ir.Diagnostic, 0, len(oracle.moved))
		for _, each := range oracle.moved {
			var pointer jsontext.Pointer
			for _, name := range each.path {
				pointer = pointer.AppendToken(name)
			}
			want = append(want, line(string(pointer), each.before, each.after))
		}
		require.Empty(t, cmp.Diff(want, report), "%+v\n%+v\n%s (-want +got)", first, second, raw)
		findings, set = findings+len(want), set+oracle.set
	}
	require.Greater(t, findings, 1000, "too few defaults moved to prove anything")
	require.Greater(t, set, 1000, "too few settings were set to prove anything")
}

// cloneThroughJSON returns a copy of value sharing nothing with it, a nil list
// or map kept nil.
func cloneThroughJSON[T any](t *testing.T, value T) T {
	t.Helper()
	encoded, err := json.Marshal(value, json.FormatNilSliceAsNull(true), json.FormatNilMapAsNull(true))
	require.NoError(t, err)
	var clone T
	require.NoError(t, json.Unmarshal(encoded, &clone))
	return clone
}
