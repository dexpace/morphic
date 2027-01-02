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
// each tag that decides whether an encoding leaves it out, and of types with a
// codec or a zero of their own.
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
	PlainAny     any               `json:"plainAny"`

	PlainRaw jsontext.Value            `json:"plainRaw"`
	ZeroRaw  jsontext.Value            `json:"zeroRaw,omitzero"`
	RawList  []jsontext.Value          `json:"rawList"`
	RawPair  [2]jsontext.Value         `json:"rawPair"`
	RawRows  map[string]jsontext.Value `json:"rawRows"`

	Ports    sortedPorts         `json:"ports"`
	PortRows map[string]listener `json:"portRows"`
	Listener listener            `json:"listener"`
	Switched switched            `json:"switched"`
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

// randomList returns a new list of type goType, one of four, nil and an empty
// one among them. Raw JSON is a list of bytes, and never one of the objects the
// report walks member by member.
func randomList(random *rand.Rand, goType reflect.Type) any {
	choice := random.IntN(4)
	switch goType {
	case reflect.TypeFor[jsontext.Value]():
		return []jsontext.Value{nil, jsontext.Value(`[]`), jsontext.Value(`null`), jsontext.Value(`1`)}[choice]
	case reflect.TypeFor[[]jsontext.Value]():
		return [][]jsontext.Value{nil, {}, {nil}, {jsontext.Value(`1`)}}[choice]
	case reflect.TypeFor[sortedPorts]():
		return []sortedPorts{nil, {}, {443, 0, 80}, {80, 0, 443}}[choice]
	default:
		return [][]string{nil, {}, {""}, {"x"}}[choice]
	}
}

// randomize sets each member beneath value to one of a few values, its zero
// among them, one time in rarity, and leaves the others.
func randomize(random *rand.Rand, value reflect.Value, rarity int) {
	if value.Kind() == reflect.Struct {
		for _, memberValue := range value.Fields() {
			randomize(random, memberValue, rarity)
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
		value.Set(reflect.ValueOf(randomList(random, value.Type())))
	case reflect.Interface:
		value.SetZero()
		if random.IntN(3) != 0 {
			value.Set(reflect.ValueOf([]string{"x", "y"}[random.IntN(2)]))
		}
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
	// Only a pointer admits a null, and none of these is one. An interface
	// holding a default takes a value of its kind, and those are strings.
	instead := "[]"
	if held.Kind() == reflect.Interface {
		instead = `"w"`
	}
	return jsontext.Value(strings.ReplaceAll(string(encoded), "null", instead))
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
	return p.value.IsValid() && (!p.isMember || !isLeftOut(p.value, p.tag))
}

// isLeftOut reports whether a version's defaults hold nothing at a struct's
// member tagged tag: a zero by its type's IsZero, where it has one, or what a
// copy holds at its zero.
func isLeftOut(value reflect.Value, tag string) bool {
	if zeroer, ok := reflect.TypeAssert[interface{ IsZero() bool }](value); ok {
		return zeroer.IsZero()
	}
	return isCopiedAsZero(value, tag)
}

// isCopiedAsZero reports whether a copy holds a struct's member tagged tag at its
// zero: one at it, one omitempty drops, or a struct of only those.
func isCopiedAsZero(value reflect.Value, tag string) bool {
	switch value.Kind() {
	case reflect.Struct:
		for field, memberValue := range value.Fields() {
			if !isCopiedAsZero(memberValue, field.Tag.Get("json")) {
				return false
			}
		}
		return true
	case reflect.Slice, reflect.Map, reflect.String:
		return value.IsZero() || (strings.HasSuffix(tag, ",omitempty") && value.Len() == 0)
	default:
		return value.IsZero()
	}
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
	var anyHeld bool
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
		for field, memberValue := range value.Fields() {
			tag := field.Tag.Get("json")
			name, _, _ := strings.Cut(tag, ",")
			names = append(names, name)
			members[name] = place{value: memberValue, isMember: true, tag: tag}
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
// the defaults movedOracle finds between the stated version and the last, over
// random defaults at three versions and random configurations stating the first
// or the second: every one that moved, none the configuration
// sets, and none the two versions hold alike, one a struct left out whole holds
// at its zero among them.
func TestDecode_ReportsEachMovedDefaultOfRandomValues(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(1, 2))
	var findings, set int
	for seed := range uint64(800) {
		var schema options.Schema[randomOptions]
		for _, defaults := range randomDefaults(seed) {
			schema.Versions = append(schema.Versions, options.Version[randomOptions]{Defaults: defaults})
		}
		last := len(schema.Versions)
		stated := 1 + random.IntN(last-1)
		written := randomConfiguration(t, random, reflect.TypeFor[randomOptions]())
		written["leaves"] = randomConfiguration(t, random, reflect.TypeFor[randomLeaves]())
		raw, err := json.Marshal(written, json.Deterministic(true))
		require.NoError(t, err)
		versioned := strings.Replace(string(raw), "{", `{"version":`+strconv.Itoa(stated)+`,`, 1)
		_, _, report, err := options.Decode(schema, []byte(versioned), upgradeCode)
		require.NoError(t, err, "%s", raw)

		again := randomDefaults(seed)
		before, after := again[stated-1], again[last-1]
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
			want = append(want, lineBetween(stated, last, string(pointer), each.before, each.after))
		}
		require.Empty(t, cmp.Diff(want, report), "%+v\n%s (-want +got)", schema.Versions, versioned)
		findings, set = findings+len(want), set+oracle.set
	}
	require.Greater(t, findings, 1000, "too few defaults moved to prove anything")
	require.Greater(t, set, 1000, "too few settings were set to prove anything")
}

// randomDefaults returns the defaults of three versions, each past the first the
// one before it with some members moved. Two calls with one seed return values
// alike and sharing nothing.
func randomDefaults(seed uint64) [3]randomOptions {
	var versions [3]randomOptions
	for version := range versions {
		defaults := reflect.ValueOf(&versions[version]).Elem()
		randomize(rand.New(rand.NewPCG(seed, 0)), defaults, 8)
		for step := range uint64(version) {
			randomize(rand.New(rand.NewPCG(seed, 1+step)), defaults, 12)
		}
	}
	return versions
}
