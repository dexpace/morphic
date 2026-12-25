// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/netip"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/options"
	"github.com/dexpace/morphic/pathquote"
)

// nestedLayer is a member a layer holds by value and through a pointer.
type nestedLayer struct {
	Label string `json:"label,omitempty"`
}

// layer is a configuration layer holding each kind of member DecodeLayer
// reads over its defaults: a string, a number, a struct, a map and a pointer.
type layer struct {
	Name    string            `json:"name,omitempty"`
	Count   int               `json:"count,omitzero"`
	Nested  nestedLayer       `json:"nested,omitzero"`
	Rows    map[string]string `json:"rows,omitempty"`
	Pointer *nestedLayer      `json:"pointer,omitzero"`
}

// freshDefaults returns a new defaults value on each call, so no row shares a
// map or a pointer with another.
func freshDefaults() layer {
	return layer{
		Name:    "default",
		Count:   1,
		Nested:  nestedLayer{Label: "inner"},
		Rows:    map[string]string{"a": "1"},
		Pointer: &nestedLayer{Label: "pointed"},
	}
}

func TestDecodeLayer_ReadsOverACopyOfItsDefaults(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		raw  string
		want func() layer
	}{
		{name: "an empty object keeps every default", raw: `{}`, want: freshDefaults},
		{name: "a number replaces its default", raw: `{"count":2}`, want: func() layer {
			layerValue := freshDefaults()
			layerValue.Count = 2
			return layerValue
		}},
		{name: "a map merges key by key", raw: `{"rows":{"b":"2"}}`, want: func() layer {
			layerValue := freshDefaults()
			layerValue.Rows = map[string]string{"a": "1", "b": "2"}
			return layerValue
		}},
		{name: "a map entry replaces its default", raw: `{"rows":{"a":"9"}}`, want: func() layer {
			layerValue := freshDefaults()
			layerValue.Rows = map[string]string{"a": "9"}
			return layerValue
		}},
		{name: "a struct member replaces its default", raw: `{"nested":{"label":"x"}}`, want: func() layer {
			layerValue := freshDefaults()
			layerValue.Nested.Label = "x"
			return layerValue
		}},
		{name: "a pointer's member replaces its default", raw: `{"pointer":{"label":"p"}}`, want: func() layer {
			layerValue := freshDefaults()
			layerValue.Pointer = &nestedLayer{Label: "p"}
			return layerValue
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := options.DecodeLayer(freshDefaults(), []byte(tc.raw))
			require.NoError(t, err)
			assert.Empty(t, cmp.Diff(tc.want(), got), "(-want +got)")
		})
	}
}

func TestDecodeLayer_WritesNotItsDefaults(t *testing.T) {
	t.Parallel()
	defaults := freshDefaults()

	got, err := options.DecodeLayer(defaults, []byte(`{"rows":{"b":"2"}}`))
	require.NoError(t, err)
	assert.Empty(t, cmp.Diff(freshDefaults(), defaults), "decoding wrote the defaults (-want +got)")

	got.Rows["c"] = "3"
	got.Pointer.Label = "written"
	assert.Empty(t, cmp.Diff(freshDefaults(), defaults), "the result shares a map or a pointer with the defaults (-want +got)")

	kept, err := options.DecodeLayer(defaults, []byte(`{"rows":{"b":"2"}}`))
	require.NoError(t, err)
	defaults.Rows["d"] = "4"
	defaults.Pointer.Label = "owner"
	want := freshDefaults()
	want.Rows["b"] = "2"
	assert.Empty(t, cmp.Diff(want, kept), "writing the defaults reached a layer decoded before (-want +got)")
}

func TestDecodeLayer_RefusesAMemberWrittenNull(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		raw   string
		place string
	}{
		{raw: `null`, place: "top-level value"},
		{raw: `{"name":null}`, place: `"/name"`},
		{raw: `{"count":null}`, place: `"/count"`},
		{raw: `{"rows":null}`, place: `"/rows"`},
		{raw: `{"rows":{"a":null}}`, place: `"/rows/a"`},
		{raw: `{"nested":null}`, place: `"/nested"`},
		{raw: `{"nested":{"label":null}}`, place: `"/nested/label"`},
		{raw: `{"pointer":null}`, place: `"/pointer"`},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			t.Parallel()
			got, err := options.DecodeLayer(freshDefaults(), []byte(tc.raw))
			require.ErrorIs(t, err, options.ErrNullMember)
			assert.EqualError(t, err, tc.place+": "+options.ErrNullMember.Error())
			assert.Empty(t, cmp.Diff(layer{}, got), "(-want +got)")
		})
	}
}

// member is a layer holding one member, of type T.
type member[T any] struct {
	F T `json:"f"`
}

// selfDecoded decodes itself through its own UnmarshalJSON.
type selfDecoded struct {
	text string
}

// MarshalJSON writes the text selfDecoded holds as a JSON string.
func (value selfDecoded) MarshalJSON() ([]byte, error) { return json.Marshal(value.text) }

// UnmarshalJSON keeps any JSON value as its text, a null's included.
func (value *selfDecoded) UnmarshalJSON(raw []byte) error {
	value.text = string(raw)
	return nil
}

// decodeLayerOf decodes raw as a layer of type T over T's zero value.
func decodeLayerOf[T any](raw string) error {
	var defaults T
	_, err := options.DecodeLayer(defaults, []byte(raw))
	return err
}

// nullPlace is one row of TestDecodeLayer_RefusesNullWhereverJSONDecodes: a
// layer writing a null where json decodes a value of kind, and the pointer the
// refusal names.
type nullPlace struct {
	name    string
	kind    reflect.Kind
	decode  func(raw string) error
	raw     string
	pointer string
}

// TestDecodeLayer_RefusesNullWhereverJSONDecodes holds the null refusal to
// every kind of value json decodes, each kind reflect declares being a row's
// or one json encodes no value of.
func TestDecodeLayer_RefusesNullWhereverJSONDecodes(t *testing.T) {
	t.Parallel()
	places := []nullPlace{
		{"a bool", reflect.Bool, decodeLayerOf[member[bool]], `{"f":null}`, "/f"},
		{"an int", reflect.Int, decodeLayerOf[member[int]], `{"f":null}`, "/f"},
		{"an int8", reflect.Int8, decodeLayerOf[member[int8]], `{"f":null}`, "/f"},
		{"an int16", reflect.Int16, decodeLayerOf[member[int16]], `{"f":null}`, "/f"},
		{"an int32", reflect.Int32, decodeLayerOf[member[int32]], `{"f":null}`, "/f"},
		{"an int64", reflect.Int64, decodeLayerOf[member[int64]], `{"f":null}`, "/f"},
		{"a uint", reflect.Uint, decodeLayerOf[member[uint]], `{"f":null}`, "/f"},
		{"a uint8", reflect.Uint8, decodeLayerOf[member[uint8]], `{"f":null}`, "/f"},
		{"a uint16", reflect.Uint16, decodeLayerOf[member[uint16]], `{"f":null}`, "/f"},
		{"a uint32", reflect.Uint32, decodeLayerOf[member[uint32]], `{"f":null}`, "/f"},
		{"a uint64", reflect.Uint64, decodeLayerOf[member[uint64]], `{"f":null}`, "/f"},
		{"a uintptr", reflect.Uintptr, decodeLayerOf[member[uintptr]], `{"f":null}`, "/f"},
		{"a float32", reflect.Float32, decodeLayerOf[member[float32]], `{"f":null}`, "/f"},
		{"a float64", reflect.Float64, decodeLayerOf[member[float64]], `{"f":null}`, "/f"},
		{"a string", reflect.String, decodeLayerOf[member[string]], `{"f":null}`, "/f"},
		{"a slice", reflect.Slice, decodeLayerOf[member[[]string]], `{"f":null}`, "/f"},
		{"a slice element", reflect.Slice, decodeLayerOf[member[[]string]], `{"f":["a",null]}`, "/f/1"},
		{"an array", reflect.Array, decodeLayerOf[member[[2]string]], `{"f":null}`, "/f"},
		{"an array element", reflect.Array, decodeLayerOf[member[[2]string]], `{"f":["a",null]}`, "/f/1"},
		{"a map", reflect.Map, decodeLayerOf[member[map[string]string]], `{"f":null}`, "/f"},
		{"a map value", reflect.Map, decodeLayerOf[member[map[string]string]], `{"f":{"a":null}}`, "/f/a"},
		{"a struct", reflect.Struct, decodeLayerOf[member[member[string]]], `{"f":null}`, "/f"},
		{"a struct member", reflect.Struct, decodeLayerOf[member[member[string]]], `{"f":{"f":null}}`, "/f/f"},
		{"a pointer", reflect.Pointer, decodeLayerOf[member[*string]], `{"f":null}`, "/f"},
		{"a pointer to a pointer", reflect.Pointer, decodeLayerOf[member[**string]], `{"f":null}`, "/f"},
		{"an interface", reflect.Interface, decodeLayerOf[member[any]], `{"f":null}`, "/f"},
		{"a value inside an interface", reflect.Interface, decodeLayerOf[member[any]], `{"f":[1,{"a":null}]}`, "/f/1/a"},
		{"a raw value", reflect.Slice, decodeLayerOf[member[jsontext.Value]], `{"f":null}`, "/f"},
		{"a raw value in a map", reflect.Map, decodeLayerOf[member[map[string]jsontext.Value]], `{"f":{"a":null}}`, "/f/a"},
		{"a type decoding itself", reflect.Struct, decodeLayerOf[member[selfDecoded]], `{"f":null}`, "/f"},
		{"a type decoding itself from text", reflect.Struct, decodeLayerOf[member[netip.Addr]], `{"f":null}`, "/f"},
		{"a time", reflect.Struct, decodeLayerOf[member[time.Time]], `{"f":null}`, "/f"},
	}
	for _, place := range places {
		t.Run(place.name, func(t *testing.T) {
			t.Parallel()
			err := place.decode(place.raw)
			require.ErrorIs(t, err, options.ErrNullMember)
			assert.EqualError(t, err, strconv.Quote(place.pointer)+": "+options.ErrNullMember.Error())
		})
	}

	unencodable := map[reflect.Kind]any{
		reflect.Complex64: complex64(1), reflect.Complex128: complex128(1), reflect.Chan: make(chan int),
		reflect.Func: func() {}, reflect.UnsafePointer: unsafe.Pointer(nil),
	}
	covered := map[reflect.Kind]bool{}
	for _, place := range places {
		covered[place.kind] = true
	}
	for kind := reflect.Bool; kind <= reflect.UnsafePointer; kind++ {
		sample, cannotEncode := unencodable[kind]
		if covered[kind] {
			assert.False(t, cannotEncode, "%s is both a row's kind and listed as one json cannot encode", kind)
			continue
		}
		require.True(t, cannotEncode, "%s has no row: add one where json decodes it", kind)
		_, err := json.Marshal(member[any]{F: sample})
		assert.Error(t, err, "json encodes a %s, so it needs a row", kind)
	}
}

func TestDecodeLayer_RefusesWhatIsNotAStrictObject(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		raw  string
		want error
	}{
		{name: "an unknown member", raw: `{"bogus":1}`, want: json.ErrUnknownName},
		{name: "an unknown nested member", raw: `{"nested":{"bogus":1}}`, want: json.ErrUnknownName},
		{name: "a name in another case", raw: `{"Name":"x"}`, want: json.ErrUnknownName},
		{name: "a repeated member", raw: `{"name":"a","name":"b"}`, want: jsontext.ErrDuplicateName},
		{name: "a repeated map key", raw: `{"rows":{"a":"1","a":"2"}}`, want: jsontext.ErrDuplicateName},
		{name: "empty input", raw: ``},
		{name: "an array", raw: `[]`},
		{name: "a string", raw: `"x"`},
		{name: "trailing data", raw: `{} {}`},
		{name: "a member of the wrong type", raw: `{"name":1}`},
		{name: "invalid UTF-8", raw: "{\"name\":\"\xff\"}"},
		{name: "a fault after a member that decoded", raw: `{"name":"set","rows":null}`, want: options.ErrNullMember},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := options.DecodeLayer(freshDefaults(), []byte(tc.raw))
			require.Error(t, err)
			if tc.want != nil {
				assert.ErrorIs(t, err, tc.want)
			} else {
				assert.NotErrorIs(t, err, options.ErrNullMember)
			}
			assert.Empty(t, cmp.Diff(layer{}, got), "a refusal returns the zero value (-want +got)")
		})
	}
}

// TestDecode_WordsARefusalForItsWriter holds each stage's refusal of JSON to
// words for whoever wrote it, bounded and naming no Go type: the reading of the
// whole object, the decoding of its members, and, for whoever wrote a schema,
// its defaults and its migrations.
func TestDecode_WordsARefusalForItsWriter(t *testing.T) {
	t.Parallel()
	writingInvalidJSON := twoVersions()
	writingInvalidJSON.Versions[1].Migrate = func(members map[string]jsontext.Value) error {
		members["name"] = jsontext.Value(`{`)
		return nil
	}
	versioned := func(schema options.Schema[settings], raw string) func() error {
		return func() error {
			_, _, _, err := options.Decode(schema, []byte(raw), behindCode)
			return err
		}
	}
	long := strings.Repeat("k", 1<<20)
	for _, tc := range []struct {
		name   string
		decode func() error
		want   string
	}{
		{"no object", versioned(twoVersions(), `[1]`), "configuration: top-level value: want an object, got an array"},
		{"a repeated member", versioned(twoVersions(), `{"name":"a","name":"b"}`), `configuration: "/name": repeated member`},
		{"an unknown member", versioned(twoVersions(), `{"version":1,"`+long+`":1}`), `"…` + long[:63] + `": unknown member`},
		{"another kind", versioned(twoVersions(), `{"version":1,"rows":{"a":1}}`), `"/rows/a": want a string, got a number`},
		{"a layer of invalid UTF-8", func() error { return decodeLayerOf[layer]("{\"name\":\"\xff\"}") },
			`"/name": invalid JSON after byte 9: invalid UTF-8`},
		{"a migration", versioned(writingInvalidJSON, `{"version":1}`),
			`migrated configuration: "/name": invalid JSON after byte 9: unexpected EOF`},
		{"defaults that do not encode", func() error {
			_, err := options.DecodeLayer(unencodable{Channel: make(chan int)}, []byte(`{}`))
			return err
		}, `copy defaults: "/channel": a type with no JSON form`},
		{"defaults that do not decode", func() error {
			_, err := options.DecodeLayer(member[undecodable]{}, []byte(`{}`))
			return err
		}, `copy defaults: "/f": undecodable refuses every value`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.EqualError(t, tc.decode(), tc.want)
		})
	}
}

// partlyEncoded holds a member of each shape its JSON form leaves out, a pointer
// that form writes null at, and members it holds as raw JSON: one alone, and a
// map of them, as a hint's Extra is.
type partlyEncoded struct {
	Name        string                    `json:"name,omitempty"`
	Hidden      string                    `json:"-"`
	HiddenList  []string                  `json:"-"`
	HiddenTable map[string]string         `json:"-"`
	HiddenRaw   *jsontext.Value           `json:"-"`
	Null        *jsontext.Value           `json:"null"`
	Raw         jsontext.Value            `json:"raw,omitempty"`
	Extra       map[string]jsontext.Value `json:"extra,omitempty"`
}

func TestDecodeLayer_CopiesWhatItsJSONFormHolds(t *testing.T) {
	t.Parallel()
	got, err := options.DecodeLayer(partlyEncoded{
		Name: "n", Hidden: "h", HiddenList: []string{"h"}, HiddenTable: map[string]string{"h": "h"},
		HiddenRaw: new(jsontext.Value("1")), Null: new(jsontext.Value(nil)),
	}, []byte(`{"raw":{"a":null},"extra":{"a":{"b":null}}}`))
	require.NoError(t, err, "a null inside a member held as raw JSON is that member's to judge")
	want := partlyEncoded{
		Name:  "n",
		Raw:   jsontext.Value(`{"a":null}`),
		Extra: map[string]jsontext.Value{"a": jsontext.Value(`{"b":null}`)},
	}
	assert.Empty(t, cmp.Diff(want, got), "a member tagged - is not copied, a pointer written null is nil, and a raw member keeps what raw writes (-want +got)")
}

// patterns is a list whose own decoder refuses a null.
type patterns []string

// UnmarshalJSON reads a list, refusing anything else.
func (value *patterns) UnmarshalJSON(raw []byte) error {
	if raw[0] != '[' {
		return errors.New("patterns are a list")
	}
	var read []string
	err := json.Unmarshal(raw, &read)
	*value = read
	return err
}

// embeddedZeros is embedded in heldZeros under its unexported name, so reflect
// sets its fields and not the struct.
type embeddedZeros struct {
	Promoted jsontext.Value `json:"promoted"`
	Label    string         `json:"label"`
}

// heldZeros holds, at each place a value can, one whose zero json writes as text
// it reads back as another value.
type heldZeros struct {
	embeddedZeros

	List       []string                  `json:"list"`
	Table      map[string]string         `json:"table"`
	Raw        jsontext.Value            `json:"raw"`
	Itself     selfDecoded               `json:"itself"`
	NullsKept  patterns                  `json:"nullsKept"`
	RawList    []jsontext.Value          `json:"rawList"`
	RawPair    [2]jsontext.Value         `json:"rawPair"`
	RawRows    map[string]jsontext.Value `json:"rawRows"`
	ListInside *[]string                 `json:"listInside"`
	Nested     map[string]*heldZeros     `json:"nested"`
	Interface  any                       `json:"interface"`
}

// newHeldZeros returns a heldZeros holding a zero at each of its places.
func newHeldZeros() heldZeros {
	return heldZeros{
		Label:      "embedded",
		RawList:    []jsontext.Value{nil, jsontext.Value(`null`), jsontext.Value(`1`)},
		RawPair:    [2]jsontext.Value{jsontext.Value(`1`), nil},
		RawRows:    map[string]jsontext.Value{"none": nil, "null": jsontext.Value(`null`)},
		ListInside: new([]string),
		Nested:     map[string]*heldZeros{"a": {RawList: []jsontext.Value{nil}}, "b": nil},
	}
}

// TestDecodeLayer_CopiesAZeroAsAZero holds each default at its zero, wherever
// one is held, to that zero in the copy, no null handed to a type refusing one,
// and a raw null a default states to the null it is.
func TestDecodeLayer_CopiesAZeroAsAZero(t *testing.T) {
	t.Parallel()
	got, err := options.DecodeLayer(newHeldZeros(), []byte(`{}`))
	require.NoError(t, err)
	assert.Equal(t, newHeldZeros(), got)
}

// unencodable holds a channel, which encodes only while it is nil and omitted.
type unencodable struct {
	Channel chan int `json:"channel,omitzero"`
}

// undecodable writes a JSON string its own decoder refuses.
type undecodable struct{}

// errUndecodable is what undecodable's decoder refuses its own encoding with.
var errUndecodable = errors.New("undecodable refuses every value")

// MarshalJSON writes a value UnmarshalJSON refuses.
func (undecodable) MarshalJSON() ([]byte, error) { return []byte(`"x"`), nil }

// UnmarshalJSON refuses every value, the one MarshalJSON writes among them.
func (*undecodable) UnmarshalJSON([]byte) error { return errUndecodable }

func TestDecodeLayer_RefusesDefaultsItCannotCopy(t *testing.T) {
	t.Parallel()

	nilChannel, err := options.DecodeLayer(unencodable{}, []byte(`{}`))
	require.NoError(t, err, "a nil channel is omitted and copies")
	assert.Nil(t, nilChannel.Channel)

	openChannel, err := options.DecodeLayer(unencodable{Channel: make(chan int)}, []byte(`{}`))
	require.Error(t, err)
	assert.ErrorContains(t, err, "copy defaults")
	assert.Nil(t, openChannel.Channel)

	_, err = options.DecodeLayer(undecodable{}, []byte(`{}`))
	require.ErrorIs(t, err, errUndecodable)
	assert.ErrorContains(t, err, "copy defaults")
}

func TestDecodeLayer_QuotesANullsPointerBounded(t *testing.T) {
	t.Parallel()
	key := strings.Repeat("k", 4096)
	_, err := options.DecodeLayer(freshDefaults(), []byte(`{"rows":{"`+key+`":null}}`))
	require.ErrorIs(t, err, options.ErrNullMember)
	assert.EqualError(t, err, pathquote.Quote("/rows/"+key)+": "+options.ErrNullMember.Error(),
		"a pointer is quoted by its tail, at most 64 characters long")
}

// nestedTwice is a layer holding two members of one shape, each of which can be
// faulty.
type nestedTwice struct {
	Rows map[string]nestedLayer `json:"rows,omitempty"`
}

// TestDecodeLayer_RefusesOneOfTwoFaultsInEitherOrder holds a configuration with
// two nested faults to one refusal whichever its writer put first: an unknown
// member, a value of another kind and a null alike.
func TestDecodeLayer_RefusesOneOfTwoFaultsInEitherOrder(t *testing.T) {
	t.Parallel()
	for name, faults := range map[string][2]string{
		"unknown members": {`{"bogus":1}`, `{"other":1}`},
		"other kinds":     {`{"label":1}`, `{"label":[]}`},
		"nulls":           {`{"label":null}`, `{"label":null}`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			first, second := `"a":`+faults[0], `"b":`+faults[1]
			_, err := options.DecodeLayer(nestedTwice{}, []byte(`{"rows":{`+first+`,`+second+`}}`))
			require.ErrorContains(t, err, "/rows/a")
			_, reversed := options.DecodeLayer(nestedTwice{}, []byte(`{"rows":{`+second+`,`+first+`}}`))
			assert.EqualError(t, reversed, err.Error())
		})
	}
}

// TestDecodeLayer_RefusesTheFirstFaultInByteOrderOfName holds the fault refused
// to the first in the order of the names' UTF-8 bytes, which UTF-16's code units
// put otherwise: U+FF5E is before U+1F600 by its bytes and after it by those.
func TestDecodeLayer_RefusesTheFirstFaultInByteOrderOfName(t *testing.T) {
	t.Parallel()
	_, err := options.DecodeLayer(freshDefaults(), []byte(`{"rows":{"😀":1,"～":2}}`))
	assert.EqualError(t, err, `"/rows/～": want a string, got a number`)
}

// TestDecodeLayer_RefusesSyntacticFaultBeforeUnknownMemberInEitherOrder holds
// a layer with both a syntactic fault and an unknown member to refusing the
// syntactic fault regardless of member order.
func TestDecodeLayer_RefusesSyntacticFaultBeforeUnknownMemberInEitherOrder(t *testing.T) {
	t.Parallel()

	t.Run("duplicate key and unknown member", func(t *testing.T) {
		t.Parallel()
		_, first := options.DecodeLayer(freshDefaults(), []byte(`{"unknown":1,"name":"a","name":"b"}`))
		require.ErrorIs(t, first, jsontext.ErrDuplicateName)
		_, second := options.DecodeLayer(freshDefaults(), []byte(`{"name":"a","name":"b","unknown":1}`))
		require.ErrorIs(t, second, jsontext.ErrDuplicateName)
		assert.EqualError(t, second, first.Error())
	})

	t.Run("invalid UTF-8 and unknown member", func(t *testing.T) {
		t.Parallel()
		for _, raw := range []string{
			"{\"unknown\":1,\"name\":\"\xff\"}",
			"{\"name\":\"\xff\",\"unknown\":1}",
		} {
			_, err := options.DecodeLayer(freshDefaults(), []byte(raw))
			var syntax *jsontext.SyntacticError
			require.ErrorAs(t, err, &syntax)
			assert.NotErrorIs(t, err, json.ErrUnknownName)
			assert.ErrorContains(t, err, "/name")
		}
	})
}

// TestDecode_LeavesTheConfigurationUnwritten holds a decode that sorts a
// refused configuration's members to sorting a copy, since the bytes are the
// caller's.
func TestDecode_LeavesTheConfigurationUnwritten(t *testing.T) {
	t.Parallel()
	const written = `{"version":1,"rows":{"b":1,"a":2},"name":[]}`
	raw := []byte(written)
	_, err := options.DecodeLayer(freshDefaults(), raw)
	require.Error(t, err)
	assert.Equal(t, written, string(raw))

	_, _, _, err = options.Decode(twoVersions(), raw, behindCode)
	require.Error(t, err)
	assert.Equal(t, written, string(raw))
}

// TestDecode_KeepsRawJSONAsWritten holds a member held as raw JSON to the bytes
// a layer writes it in, and in a versioned configuration, whose members a
// migration can change, to the order and the numbers written.
func TestDecode_KeepsRawJSONAsWritten(t *testing.T) {
	t.Parallel()
	const written = `{"b": 1.0, "a": ["\u0041", {"d":1,"c":2}]}`
	layered, err := options.DecodeLayer(member[jsontext.Value]{}, []byte(`{"f":`+written+`}`))
	require.NoError(t, err)
	assert.Equal(t, written, string(layered.F))

	schema := options.Schema[member[jsontext.Value]]{Versions: []options.Version[member[jsontext.Value]]{{}}}
	versioned, _, _, err := options.Decode(schema, []byte(`{"f":`+written+`,"version":1}`), behindCode)
	require.NoError(t, err)
	assert.Equal(t, `{"b":1.0,"a":["A",{"d":1,"c":2}]}`, string(versioned.F))
}

// readsOrder is a type whose own decoder refuses an object writing b first.
type readsOrder struct{}

// errReadsOrder is what readsOrder refuses with.
var errReadsOrder = errors.New("b is written before a")

// UnmarshalJSON refuses an object writing b first.
func (*readsOrder) UnmarshalJSON(raw []byte) error {
	if strings.HasPrefix(string(raw), `{"b"`) {
		return errReadsOrder
	}
	return nil
}

// TestDecodeLayer_RefusesWhatOnlyTheWrittenOrderFaults holds a layer refused as
// written and admitted sorted to its refusal, never to a value half read.
func TestDecodeLayer_RefusesWhatOnlyTheWrittenOrderFaults(t *testing.T) {
	t.Parallel()
	_, err := options.DecodeLayer(member[readsOrder]{}, []byte(`{"f":{"b":1,"a":2}}`))
	require.ErrorIs(t, err, errReadsOrder)
	_, err = options.DecodeLayer(member[readsOrder]{}, []byte(`{"f":{"a":2,"b":1}}`))
	require.NoError(t, err)
}

// pageSpan is embedded in pageRange, unexported and under a name of its own.
type pageSpan struct{ first, last byte }

// pageRange writes itself as text, so json/v2 never reads its fields.
type pageRange struct {
	pageSpan `json:"span"`
}

// MarshalText writes the range as its two digits about a dash.
func (value pageRange) MarshalText() ([]byte, error) {
	return []byte{value.first, '-', value.last}, nil
}

// UnmarshalText reads what MarshalText writes.
func (value *pageRange) UnmarshalText(text []byte) error {
	value.first, value.last = text[0], text[2]
	return nil
}

// TestDecodeLayer_ReadsATypeByItsOwnCodec holds a layer to every type json/v2
// decodes, one whose codec is its own whatever its fields.
func TestDecodeLayer_ReadsATypeByItsOwnCodec(t *testing.T) {
	t.Parallel()
	defaults := member[pageRange]{F: pageRange{pageSpan{first: '0', last: '0'}}}
	got, err := options.DecodeLayer(defaults, []byte(`{"f":"1-3"}`))
	require.NoError(t, err)
	assert.Equal(t, pageSpan{first: '1', last: '3'}, got.F.pageSpan)
}

// wrappedRows is a map embedded in wrapped, unexported, so reflect sets none of
// its entries.
type wrappedRows map[string]string

// wrapped writes and reads the map it embeds as itself.
type wrapped struct {
	wrappedRows
}

// MarshalJSON writes the rows.
func (value wrapped) MarshalJSON() ([]byte, error) { return json.Marshal(value.wrappedRows) }

// UnmarshalJSON reads what MarshalJSON writes.
func (value *wrapped) UnmarshalJSON(raw []byte) error { return json.Unmarshal(raw, &value.wrappedRows) }

// ended is a list its own decoder ends with an entry it does not write.
type ended []string

// UnmarshalJSON reads the list and adds its end.
func (value *ended) UnmarshalJSON(raw []byte) error {
	read := make([]string, 0, 2)
	err := json.Unmarshal(raw, &read)
	read = append(read, "end")
	*value = read
	return err
}

// TestDecodeLayer_CopiesATypeByItsOwnCodec holds the copy of a default to what
// its type's codec makes of it, where reflect sets none of what the type holds
// and where the codec reads more than it was written from.
func TestDecodeLayer_CopiesATypeByItsOwnCodec(t *testing.T) {
	t.Parallel()
	rows, err := options.DecodeLayer(member[wrapped]{F: wrapped{wrappedRows{"a": "", "b": "2"}}}, []byte(`{}`))
	require.NoError(t, err)
	assert.Equal(t, wrappedRows{"a": "", "b": "2"}, rows.F.wrappedRows)

	list, err := options.DecodeLayer(member[ended]{F: ended{"a"}}, []byte(`{}`))
	require.NoError(t, err)
	assert.Equal(t, ended{"a", "end"}, list.F)
}

// TestDecode_RefusesOneFaultOfAMap holds a refusal whose fault a map holds, in
// the defaults, in what a migration writes and in what a report encodes, to the
// same one on every run, though Go ranges over a map in no fixed order.
func TestDecode_RefusesOneFaultOfAMap(t *testing.T) {
	t.Parallel()
	faulty := map[string]string{"a": "\xff", "b": "\xff", "c": "\xff"}
	migrating := twoVersions()
	migrating.Versions[1].Migrate = func(members map[string]jsontext.Value) error {
		members["name"], members["list"], members["raw"] = jsontext.Value(`{`), jsontext.Value(`]`), jsontext.Value(`}`)
		return nil
	}
	reported := options.Schema[member[map[string]fragile]]{Versions: []options.Version[member[map[string]fragile]]{{}, {}}}
	for name, decode := range map[string]func() error{
		"a report": func() error {
			_, _, _, err := options.Decode(reported, []byte(`{"version":1,"f":{"a":"refused","b":"refused","c":"refused"}}`), behindCode)
			return err
		},
		"defaults": func() error {
			_, err := options.DecodeLayer(member[map[string]string]{F: faulty}, []byte(`{}`))
			return err
		},
		"a migration": func() error {
			_, _, _, err := options.Decode(migrating, []byte(`{"version":1}`), behindCode)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			first := decode()
			require.Error(t, first)
			for range orderRepeats {
				require.EqualError(t, decode(), first.Error())
			}
		})
	}
}

// numbered is a layer holding a number and a member after it, in name order.
type numbered struct {
	Count uint64 `json:"count"`
	Name  string `json:"name"`
}

// TestDecodeLayer_KeepsNumbersAsWritten holds every number to its written form:
// a 64-bit integer past float64's exact range decodes exact, and finding the
// fault of a layer holding several rewrites none, so an integer that fits is no
// fault and a fraction for an integer stays one.
func TestDecodeLayer_KeepsNumbersAsWritten(t *testing.T) {
	t.Parallel()

	t.Run("64-bit integer past float64 precision", func(t *testing.T) {
		t.Parallel()
		const want int64 = 9007199254740993
		got, err := options.DecodeLayer(member[int64]{}, []byte(`{"f":9007199254740993}`))
		require.NoError(t, err)
		assert.Equal(t, want, got.F)
	})

	t.Run("fractional form refused for an integer field", func(t *testing.T) {
		t.Parallel()
		got, err := options.DecodeLayer(member[int64]{}, []byte(`{"f":1.0}`))
		require.Error(t, err)
		assert.NotErrorIs(t, err, options.ErrNullMember)
		assert.Zero(t, got.F)
	})

	for raw, pointer := range map[string]string{
		`{"name":1,"count":18446744073709551615}`: "/name",
		`{"name":1,"count":1.0}`:                  "/count",
	} {
		_, err := options.DecodeLayer(numbered{}, []byte(raw))
		require.Error(t, err)
		assert.ErrorContains(t, err, pointer, raw)
	}
}
