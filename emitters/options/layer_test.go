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
		raw     string
		pointer string
	}{
		{raw: `null`, pointer: ""},
		{raw: `{"name":null}`, pointer: "/name"},
		{raw: `{"count":null}`, pointer: "/count"},
		{raw: `{"rows":null}`, pointer: "/rows"},
		{raw: `{"rows":{"a":null}}`, pointer: "/rows/a"},
		{raw: `{"nested":null}`, pointer: "/nested"},
		{raw: `{"nested":{"label":null}}`, pointer: "/nested/label"},
		{raw: `{"pointer":null}`, pointer: "/pointer"},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			t.Parallel()
			got, err := options.DecodeLayer(freshDefaults(), []byte(tc.raw))
			require.ErrorIs(t, err, options.ErrNullMember)
			assert.EqualError(t, err, strconv.Quote(tc.pointer)+": "+options.ErrNullMember.Error())
			assert.NotContains(t, err.Error(), "interface {}")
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

// partlyEncoded holds a member its JSON form leaves out and members it holds
// as raw JSON: one alone, and a map of them, as a hint's Extra is.
type partlyEncoded struct {
	Name   string                    `json:"name,omitempty"`
	Hidden string                    `json:"-"`
	Raw    jsontext.Value            `json:"raw,omitempty"`
	Extra  map[string]jsontext.Value `json:"extra,omitempty"`
}

func TestDecodeLayer_CopiesWhatItsJSONFormHolds(t *testing.T) {
	t.Parallel()
	got, err := options.DecodeLayer(partlyEncoded{Name: "n", Hidden: "h"},
		[]byte(`{"raw":{"a":null},"extra":{"a":{"b":null}}}`))
	require.NoError(t, err, "a null inside a member held as raw JSON is that member's to judge")
	want := partlyEncoded{
		Name:  "n",
		Raw:   jsontext.Value(`{"a":null}`),
		Extra: map[string]jsontext.Value{"a": jsontext.Value(`{"b":null}`)},
	}
	assert.Empty(t, cmp.Diff(want, got), "a member tagged - is not copied, and a raw member keeps what raw writes (-want +got)")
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

// TestDecodeLayer_KeepsNumbersAsWritten holds member sorting to leaving
// numbers as written: a 64-bit integer past float64's exact range decodes
// exact, a fractional form is refused for an integer field, and a raw JSON
// member keeps its written form.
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

	t.Run("raw JSON member keeps its written number", func(t *testing.T) {
		t.Parallel()
		got, err := options.DecodeLayer(member[jsontext.Value]{}, []byte(`{"f":1.0}`))
		require.NoError(t, err)
		assert.Equal(t, jsontext.Value("1.0"), got.F)
	})
}

type hiddenEmbedded struct {
	Label string `json:"label,omitempty"`
}

type normalEmbeddedUnexported struct {
	hiddenEmbedded
}

type normalEmbeddedTagUnexported struct {
	hiddenEmbedded `json:",embed"`
}

type namedValueUnexported struct {
	hiddenEmbedded `json:"in"`
}

type namedPointerUnexported struct {
	*hiddenEmbedded `json:"in"`
}

type namedOmitZeroUnexported struct {
	hiddenEmbedded `json:"in,omitzero"`
}

type nestedPointerBadUnexported struct {
	Child *namedValueUnexported `json:"child,omitzero"`
}

type nestedSliceBadUnexported struct {
	Items []namedPointerUnexported `json:"items,omitempty"`
}

type nestedArrayBadUnexported struct {
	Items [1]namedValueUnexported `json:"items"`
}

type nestedMapBadUnexported struct {
	Rows map[string]namedPointerUnexported `json:"rows,omitempty"`
}

type embeddedHolderOfBad struct {
	hiddenEmbedded `json:"in"`
}

type nestedEmbeddedValueBad struct {
	embeddedHolderOfBad
}

type nestedEmbeddedPointerBad struct {
	*embeddedHolderOfBad
}

type cyclicValidUnexported struct {
	hiddenEmbedded

	Next *cyclicValidUnexported `json:"next,omitzero"`
}

type cyclicBadUnexported struct {
	hiddenEmbedded `json:"in"`

	Next *cyclicBadUnexported `json:"next,omitzero"`
}

type ignoredBadUnexported struct {
	Skip namedValueUnexported `json:"-"`
	Keep string               `json:"keep,omitempty"`
}

type ignoredAnonymousUnexported struct {
	hiddenEmbedded `json:"-"`

	Keep string `json:"keep,omitempty"`
}

type privateFieldBadUnexported struct {
	private namedValueUnexported
	Keep    string `json:"keep,omitempty"`
}

type hiddenScalar int

type namedScalarUnexported struct {
	hiddenScalar `json:"in"`
}

func rejectAcrossEntryPoints[T any](t *testing.T, defaults T, layerRaw, versionedRaw string) {
	t.Helper()
	var zero T

	gotLayer, layerErr := options.DecodeLayer(defaults, []byte(layerRaw))
	require.Error(t, layerErr)
	assert.ErrorContains(t, layerErr, "unexported anonymous struct field")
	assert.False(t, strings.HasSuffix(layerErr.Error(), "."), "error must be unpunctuated: %q", layerErr.Error())
	assert.Empty(t, cmp.Diff(zero, gotLayer, cmp.AllowUnexported(
		hiddenEmbedded{}, namedValueUnexported{}, namedPointerUnexported{},
		namedOmitZeroUnexported{}, embeddedHolderOfBad{}, nestedEmbeddedValueBad{},
		nestedEmbeddedPointerBad{}, cyclicBadUnexported{},
	)), "DecodeLayer returns zero value (-want +got)")

	schema := options.Schema[T]{Versions: []options.Version[T]{{Defaults: defaults}}}
	gotDecode, stated, report, decodeErr := options.Decode(schema, []byte(versionedRaw), behindCode)
	require.Error(t, decodeErr)
	assert.ErrorContains(t, decodeErr, "unexported anonymous struct field")
	assert.False(t, strings.HasSuffix(decodeErr.Error(), "."), "error must be unpunctuated: %q", decodeErr.Error())
	assert.Zero(t, stated)
	assert.Empty(t, report)
	assert.Empty(t, cmp.Diff(zero, gotDecode, cmp.AllowUnexported(
		hiddenEmbedded{}, namedValueUnexported{}, namedPointerUnexported{},
		namedOmitZeroUnexported{}, embeddedHolderOfBad{}, nestedEmbeddedValueBad{},
		nestedEmbeddedPointerBad{}, cyclicBadUnexported{},
	)), "Decode returns zero value (-want +got)")

	_, encodeErr := options.Encode(defaults)
	require.Error(t, encodeErr)
	assert.ErrorContains(t, encodeErr, "unexported anonymous struct field")
	assert.False(t, strings.HasSuffix(encodeErr.Error(), "."), "error must be unpunctuated: %q", encodeErr.Error())
}

// TestDecode_RejectsNamedUnexportedAnonymousStructFields holds Decode,
// DecodeLayer, and Encode to returning clean errors instead of panicking on
// unexported anonymous struct fields with explicit JSON names, while normal
// embedded unexported structs and ignored fields continue to work.
func TestDecode_RejectsNamedUnexportedAnonymousStructFields(t *testing.T) {
	t.Parallel()

	t.Run("normal embedded unexported structs still work", func(t *testing.T) {
		t.Parallel()
		gotLayer, err := options.DecodeLayer(normalEmbeddedUnexported{Label: "a"}, []byte(`{"label":"b"}`))
		require.NoError(t, err)
		assert.Equal(t, "b", gotLayer.Label)

		schema := options.Schema[normalEmbeddedUnexported]{Versions: []options.Version[normalEmbeddedUnexported]{
			{Defaults: normalEmbeddedUnexported{Label: "a"}},
			{Defaults: normalEmbeddedUnexported{Label: "b"}},
		}}
		gotDecode, stated, report, err := options.Decode(schema, []byte(`{"version":1}`), behindCode)
		require.NoError(t, err)
		assert.Equal(t, 1, stated)
		assert.Equal(t, "a", gotDecode.Label)
		assert.Len(t, report, 1)

		gotTag, err := options.DecodeLayer(normalEmbeddedTagUnexported{}, []byte(`{"label":"c"}`))
		require.NoError(t, err)
		assert.Equal(t, "c", gotTag.Label)

		gotCyclic, err := options.DecodeLayer(cyclicValidUnexported{}, []byte(`{"label":"root","next":{"label":"leaf"}}`))
		require.NoError(t, err)
		assert.Equal(t, "root", gotCyclic.Label)
		require.NotNil(t, gotCyclic.Next)
		assert.Equal(t, "leaf", gotCyclic.Next.Label)

		_, err = options.Encode(gotCyclic)
		require.NoError(t, err)
		_, err = options.Encode(nil)
		require.NoError(t, err)
	})

	t.Run("ignored dash fields and non-anonymous unexported fields stay allowed", func(t *testing.T) {
		t.Parallel()
		gotIgnored, err := options.DecodeLayer(ignoredBadUnexported{}, []byte(`{"keep":"ok"}`))
		require.NoError(t, err)
		assert.Equal(t, "ok", gotIgnored.Keep)
		_, err = options.Encode(gotIgnored)
		require.NoError(t, err)

		gotAnonIgnored, err := options.DecodeLayer(ignoredAnonymousUnexported{}, []byte(`{"keep":"ok"}`))
		require.NoError(t, err)
		assert.Equal(t, "ok", gotAnonIgnored.Keep)
		_, err = options.Encode(gotAnonIgnored)
		require.NoError(t, err)

		gotPrivate, err := options.DecodeLayer(privateFieldBadUnexported{private: namedValueUnexported{}}, []byte(`{"keep":"ok"}`))
		require.NoError(t, err)
		assert.Equal(t, "ok", gotPrivate.Keep)
		assert.Empty(t, gotPrivate.private.Label)
		_, err = options.Encode(gotPrivate)
		require.NoError(t, err)
	})

	t.Run("unexported anonymous non-struct field falls through to json/v2 error", func(t *testing.T) {
		t.Parallel()
		sample := namedScalarUnexported{hiddenScalar: 1}
		assert.Equal(t, hiddenScalar(1), sample.hiddenScalar)
		_, err := options.Encode(sample)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "unexported anonymous struct field")
	})

	t.Run("direct value and pointer named unexported anonymous structs fail cleanly", func(t *testing.T) {
		t.Parallel()
		rejectAcrossEntryPoints(t, namedValueUnexported{Label: "a"}, `{"in":{"label":"b"}}`, `{"version":1,"in":{"label":"b"}}`)
		rejectAcrossEntryPoints(t, namedPointerUnexported{}, `{"in":{"label":"b"}}`, `{"version":1,"in":{"label":"b"}}`)
		rejectAcrossEntryPoints(t, namedPointerUnexported{hiddenEmbedded: &hiddenEmbedded{Label: "a"}}, `{}`, `{"version":1}`)
		rejectAcrossEntryPoints(t, namedOmitZeroUnexported{}, `{}`, `{"version":1}`)
	})

	t.Run("nested via pointer, slice, array, map, embedded struct, and cycle fail cleanly", func(t *testing.T) {
		t.Parallel()
		rejectAcrossEntryPoints(t, nestedPointerBadUnexported{}, `{}`, `{"version":1}`)
		rejectAcrossEntryPoints(t, nestedSliceBadUnexported{}, `{}`, `{"version":1}`)
		rejectAcrossEntryPoints(t, nestedArrayBadUnexported{}, `{}`, `{"version":1}`)
		rejectAcrossEntryPoints(t, nestedMapBadUnexported{}, `{}`, `{"version":1}`)
		rejectAcrossEntryPoints(t, nestedEmbeddedValueBad{}, `{}`, `{"version":1}`)
		rejectAcrossEntryPoints(t, nestedEmbeddedPointerBad{}, `{}`, `{"version":1}`)
		rejectAcrossEntryPoints(t, cyclicBadUnexported{}, `{}`, `{"version":1}`)
	})
}

type anyFieldHolder struct {
	Value any `json:"value,omitempty"`
}

type anySlicePrefixHolder struct {
	Full   []any `json:"full,omitempty"`
	Prefix []any `json:"prefix,omitempty"`
}

type anyArrayHolder struct {
	Items   [1]any `json:"items"`
	Numbers [1]int `json:"numbers"`
}

type cyclicAnyHolder struct {
	Next  *cyclicAnyHolder `json:"next,omitzero"`
	Value any              `json:"value,omitempty"`
}

type hiddenAnyEmbedded struct {
	Value any `json:"value,omitempty"`
}

type embeddedHiddenAnyValue struct {
	hiddenAnyEmbedded
}

type embeddedHiddenAnyPointer struct {
	*hiddenAnyEmbedded
}

type ignoredAndPrivateAny struct {
	private any
	Skip    any    `json:"-"`
	Keep    string `json:"keep,omitempty"`
}

type copyInjectingAny struct {
	Value any `json:"value,omitempty"`
}

func (target *copyInjectingAny) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	if target.Value == nil {
		if err := decoder.SkipValue(); err != nil {
			return err
		}
		target.Value = &namedValueUnexported{}
		return nil
	}
	return errors.ErrUnsupported
}

type decodeInjectingAny struct {
	Value  any  `json:"value,omitempty"`
	Inject bool `json:"inject,omitzero"`
}

func (target *decodeInjectingAny) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	var parsed struct {
		Inject bool `json:"inject,omitzero"`
	}
	if err := json.UnmarshalDecode(decoder, &parsed); err != nil {
		return err
	}
	target.Inject = parsed.Inject
	if parsed.Inject {
		target.Value = namedValueUnexported{Label: "x"}
	}
	return nil
}

// TestDecode_RejectsNamedUnexportedAnonymousStructsBehindInterfaces holds
// Encode, DecodeLayer, and Decode to rejecting unsupported structs hidden
// behind runtime interfaces, containers, cycles, or custom UnmarshalJSONFrom
// hooks instead of panicking.
func TestDecode_RejectsNamedUnexportedAnonymousStructsBehindInterfaces(t *testing.T) {
	t.Parallel()

	assertRejected := func(t *testing.T, err error) {
		t.Helper()
		require.Error(t, err)
		assert.ErrorContains(t, err, "unexported anonymous struct field")
		assert.False(t, strings.HasSuffix(err.Error(), "."), "error must be unpunctuated: %q", err.Error())
	}

	t.Run("Encode rejects unsupported structs behind interfaces, slices, arrays, maps, and cycles", func(t *testing.T) {
		t.Parallel()
		cyclicBad := &cyclicAnyHolder{}
		cyclicBad.Next = &cyclicAnyHolder{Next: cyclicBad, Value: namedValueUnexported{}}

		sharedBacking := []any{"ok", namedValueUnexported{}}
		cyclicSliceBad := make([]any, 2)
		cyclicSliceBad[0] = namedValueUnexported{}
		cyclicSliceBad[1] = cyclicSliceBad

		for name, sample := range map[string]any{
			"any holding value":                 anyFieldHolder{Value: namedValueUnexported{}},
			"any holding pointer":               anyFieldHolder{Value: &namedValueUnexported{}},
			"any holding typed nil pointer":     anyFieldHolder{Value: (*namedValueUnexported)(nil)},
			"slice of any":                      []any{"ok", namedValueUnexported{}},
			"subslice prefix before full slice": anySlicePrefixHolder{Full: sharedBacking, Prefix: sharedBacking[:1]},
			"array of any":                      anyArrayHolder{Items: [1]any{namedValueUnexported{}}},
			"map string to any":                 map[string]any{"bad": namedValueUnexported{}},
			"map any key to string":             map[any]string{namedValueUnexported{}: "x"},
			"static bad map key":                map[namedValueUnexported]string{},
			"cyclic pointer struct":             cyclicBad,
			"cyclic slice":                      cyclicSliceBad,
			"embedded unexported value any":     embeddedHiddenAnyValue{hiddenAnyEmbedded{Value: namedValueUnexported{}}},
			"embedded unexported pointer any":   embeddedHiddenAnyPointer{&hiddenAnyEmbedded{Value: namedValueUnexported{}}},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				_, err := options.Encode(sample)
				assertRejected(t, err)
			})
		}
	})

	t.Run("valid interface values, ignored fields, and cycles terminate cleanly", func(t *testing.T) {
		t.Parallel()
		_, err := options.Encode(anyFieldHolder{Value: "ok"})
		require.NoError(t, err)
		_, err = options.Encode(anyArrayHolder{Items: [1]any{"ok"}, Numbers: [1]int{1}})
		require.NoError(t, err)
		_, err = options.Encode(ignoredAndPrivateAny{
			private: namedValueUnexported{},
			Skip:    namedValueUnexported{},
			Keep:    "ok",
		})
		require.NoError(t, err)

		cyclicPointer := &cyclicAnyHolder{}
		cyclicPointer.Next = cyclicPointer
		_, err = options.Encode(cyclicPointer)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "unexported anonymous struct field")

		cyclicSlice := make([]any, 1)
		cyclicSlice[0] = cyclicSlice
		_, err = options.Encode(cyclicSlice)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "unexported anonymous struct field")

		cyclicMap := map[string]any{}
		cyclicMap["self"] = cyclicMap
		_, err = options.Encode(cyclicMap)
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "unexported anonymous struct field")
	})

	t.Run("DecodeLayer and Decode reject unsupported struct in defaults behind any", func(t *testing.T) {
		t.Parallel()
		defaults := anyFieldHolder{Value: namedValueUnexported{}}

		gotLayer, layerErr := options.DecodeLayer(defaults, []byte(`{}`))
		assertRejected(t, layerErr)
		assert.Empty(t, cmp.Diff(anyFieldHolder{}, gotLayer), "(-want +got)")

		schema := options.Schema[anyFieldHolder]{Versions: []options.Version[anyFieldHolder]{{Defaults: defaults}}}
		gotDecode, stated, report, decodeErr := options.Decode(schema, []byte(`{"version":1}`), behindCode)
		assertRejected(t, decodeErr)
		assert.Zero(t, stated)
		assert.Empty(t, report)
		assert.Empty(t, cmp.Diff(anyFieldHolder{}, gotDecode), "(-want +got)")
	})

	t.Run("DecodeLayer and Decode reject unsupported struct injected by UnmarshalJSONFrom during copy", func(t *testing.T) {
		t.Parallel()
		gotLayer, layerErr := options.DecodeLayer(copyInjectingAny{}, []byte(`{"value":{"in":{"label":"b"}}}`))
		assertRejected(t, layerErr)
		assert.Empty(t, cmp.Diff(copyInjectingAny{}, gotLayer), "(-want +got)")

		schema := options.Schema[copyInjectingAny]{Versions: []options.Version[copyInjectingAny]{
			{Defaults: copyInjectingAny{}},
		}}
		gotDecode, stated, report, decodeErr := options.Decode(schema, []byte(`{"version":1,"value":{"in":{"label":"b"}}}`), behindCode)
		assertRejected(t, decodeErr)
		assert.Zero(t, stated)
		assert.Empty(t, report)
		assert.Empty(t, cmp.Diff(copyInjectingAny{}, gotDecode), "(-want +got)")
	})

	t.Run("Decode rejects unsupported struct injected by UnmarshalJSONFrom during decode before report encode", func(t *testing.T) {
		t.Parallel()
		schema := options.Schema[decodeInjectingAny]{Versions: []options.Version[decodeInjectingAny]{
			{Defaults: decodeInjectingAny{}},
			{Defaults: decodeInjectingAny{}},
		}}
		got, stated, report, err := options.Decode(schema, []byte(`{"version":1,"inject":true}`), behindCode)
		assertRejected(t, err)
		assert.ErrorContains(t, err, "upgrade report from options version 1")
		assert.Zero(t, stated)
		assert.Empty(t, report)
		assert.Empty(t, cmp.Diff(decodeInjectingAny{}, got), "(-want +got)")
	})

	t.Run("multiple unsupported structs in a map report deterministically", func(t *testing.T) {
		t.Parallel()
		type alphaBad struct {
			hiddenEmbedded `json:"in"`
		}
		type zetaBad struct {
			hiddenEmbedded `json:"in"`
		}
		input := map[string]any{"z": zetaBad{}, "a": alphaBad{}}
		_, firstErr := options.Encode(input)
		require.Error(t, firstErr)
		assert.ErrorContains(t, firstErr, "alphaBad")
		for range 32 {
			_, repeatErr := options.Encode(input)
			require.EqualError(t, repeatErr, firstErr.Error())
		}
	})

	t.Run("shared seen types behind nil pointer wrapper report deterministically across entry points", func(t *testing.T) {
		t.Parallel()
		type aaaBad struct {
			hiddenEmbedded `json:"in"`
		}
		type zzzBad struct {
			hiddenEmbedded `json:"in"`
		}
		type innerPair struct {
			First  *aaaBad `json:"first,omitzero"`
			Second *zzzBad `json:"second,omitzero"`
		}
		type wrapNil struct {
			In *innerPair `json:"in,omitzero"`
		}
		input := map[string]any{"k1": zzzBad{}, "k2": wrapNil{In: nil}}
		schema := options.Schema[map[string]any]{Versions: []options.Version[map[string]any]{{Defaults: input}}}

		_, firstEncodeErr := options.Encode(input)
		assertRejected(t, firstEncodeErr)
		assert.ErrorContains(t, firstEncodeErr, "aaaBad")

		_, firstLayerErr := options.DecodeLayer(input, []byte(`{}`))
		assertRejected(t, firstLayerErr)
		assert.EqualError(t, firstLayerErr, firstEncodeErr.Error())

		_, _, _, firstDecodeErr := options.Decode(schema, []byte(`{"version":1}`), behindCode)
		assertRejected(t, firstDecodeErr)
		assert.ErrorContains(t, firstDecodeErr, "aaaBad")

		for range 200 {
			_, encodeErr := options.Encode(input)
			require.EqualError(t, encodeErr, firstEncodeErr.Error())

			gotLayer, layerErr := options.DecodeLayer(input, []byte(`{}`))
			require.EqualError(t, layerErr, firstLayerErr.Error())
			assert.Nil(t, gotLayer)

			gotDecode, stated, report, decodeErr := options.Decode(schema, []byte(`{"version":1}`), behindCode)
			require.EqualError(t, decodeErr, firstDecodeErr.Error())
			assert.Nil(t, gotDecode)
			assert.Zero(t, stated)
			assert.Empty(t, report)
		}
	})

	t.Run("struct with direct bad embedded field still checks subsequent fields for smaller error", func(t *testing.T) {
		t.Parallel()
		type aaaBad struct {
			hiddenEmbedded `json:"in"`
		}
		type zzzDirectAndChild struct {
			hiddenEmbedded `json:"in"`

			Child *aaaBad `json:"child,omitzero"`
		}
		type wrapNilDirectAndChild struct {
			In *zzzDirectAndChild `json:"in,omitzero"`
		}
		var sample wrapNilDirectAndChild
		_, encodeErr := options.Encode(sample)
		assertRejected(t, encodeErr)
		assert.ErrorContains(t, encodeErr, "aaaBad")

		_, layerErr := options.DecodeLayer(sample, []byte(`{}`))
		assertRejected(t, layerErr)
		assert.EqualError(t, layerErr, encodeErr.Error())

		schema := options.Schema[wrapNilDirectAndChild]{Versions: []options.Version[wrapNilDirectAndChild]{{Defaults: sample}}}
		_, stated, report, decodeErr := options.Decode(schema, []byte(`{"version":1}`), behindCode)
		assertRejected(t, decodeErr)
		assert.ErrorContains(t, decodeErr, "aaaBad")
		assert.Zero(t, stated)
		assert.Empty(t, report)

		type hiddenZzz struct {
			Zeta string `json:"zeta,omitempty"`
		}
		type hiddenAaa struct {
			Alpha string `json:"alpha,omitempty"`
		}
		type twoBadEmbedded struct {
			hiddenZzz `json:"z"`
			hiddenAaa `json:"a"`
		}
		var pair twoBadEmbedded
		_, pairErr := options.Encode(pair)
		assertRejected(t, pairErr)
		assert.ErrorContains(t, pairErr, "hiddenAaa")

		type hiddenCarryingChild struct {
			Child *aaaBad `json:"child,omitzero"`
		}
		type zzzBadEmbeddedWithChild struct {
			hiddenCarryingChild `json:"in"`
		}
		type wrapNilBadEmbeddedWithChild struct {
			In *zzzBadEmbeddedWithChild `json:"in,omitzero"`
		}
		var nested wrapNilBadEmbeddedWithChild
		_, nestedErr := options.Encode(nested)
		assertRejected(t, nestedErr)
		assert.ErrorContains(t, nestedErr, "aaaBad")
	})
}

type unexportedWithRaw struct {
	Extra jsontext.Value `json:",embed"`
}

type unexportedWithRawPointer struct {
	Extra *jsontext.Value `json:",embed"`
}

type unexportedWithMap struct {
	Entries map[string]int `json:",embed"`
}

type unexportedWithMapPointer struct {
	Entries *map[string]int `json:",embed"`
}

type unexportedNormalFields struct {
	Label string `json:"label,omitempty"`
}

type outerUnexportedPointerRaw struct {
	*unexportedWithRaw
}

type outerUnexportedPointerRawPointer struct {
	*unexportedWithRawPointer
}

type outerUnexportedPointerMap struct {
	*unexportedWithMap
}

type outerUnexportedPointerMapPointer struct {
	*unexportedWithMapPointer
}

// ExportedMiddleWithUnexportedPointerRaw promotes an embedded fallback through
// an unexported anonymous pointer-to-struct one level deeper.
type ExportedMiddleWithUnexportedPointerRaw struct {
	*unexportedWithRaw
}

type outerExportedMiddleValue struct {
	ExportedMiddleWithUnexportedPointerRaw
}

type outerExportedMiddlePointer struct {
	*ExportedMiddleWithUnexportedPointerRaw
}

type outerNamedEmbedMiddle struct {
	Middle ExportedMiddleWithUnexportedPointerRaw `json:",embed"`
}

type unexportedMiddleValueHoldingPointer struct {
	*unexportedWithRaw
}

type outerUnexportedValueHoldingPointer struct {
	unexportedMiddleValueHoldingPointer
}

type middleWithUnexportedPointerRaw struct {
	*unexportedWithRaw

	Dynamic any `json:"dynamic,omitempty"`
}

type secondMiddleWithRaw struct {
	ExportedWithRaw
}

type outerUnexportedValueRaw struct {
	unexportedWithRaw
}

type outerUnexportedValueRawPointer struct {
	unexportedWithRawPointer
}

type outerUnexportedValueMap struct {
	unexportedWithMap
}

type outerUnexportedValueMapPointer struct {
	unexportedWithMapPointer
}

// ExportedWithRaw holds an exported raw embedded fallback.
type ExportedWithRaw struct {
	Extra jsontext.Value `json:",embed"`
}

type outerExportedPointerRaw struct {
	*ExportedWithRaw
}

type outerShadowedDirectRaw struct {
	*unexportedWithRaw

	Extra jsontext.Value `json:",embed"`
}

type outerShadowedDirectMap struct {
	*unexportedWithMap

	Entries map[string]int `json:",embed"`
}

type outerShadowedMiddle struct {
	middleWithUnexportedPointerRaw

	Extra jsontext.Value `json:",embed"`
}

type outerShadowedMiddlePointer struct {
	*middleWithUnexportedPointerRaw

	Extra jsontext.Value `json:",embed"`
}

type outerShadowedNamedMiddle struct {
	Middle *middleWithUnexportedPointerRaw `json:",embed"`
	Extra  jsontext.Value                  `json:",embed"`
}

type outerCanceledDirect struct {
	*unexportedWithRaw
	*unexportedWithMap

	Label string `json:"label,omitempty"`
}

type outerCanceledMiddle struct {
	middleWithUnexportedPointerRaw
	secondMiddleWithRaw

	Label string `json:"label,omitempty"`
}

type outerUnexportedPointerNoFallback struct {
	*unexportedNormalFields
}

type outerShadowedAndRegularFirst struct {
	middleWithUnexportedPointerRaw

	Extra   jsontext.Value                 `json:",embed"`
	Regular middleWithUnexportedPointerRaw `json:"regular,omitzero"`
}

type outerRegularBeforeShadowed struct {
	Regular middleWithUnexportedPointerRaw `json:"regular,omitzero"`
	Middle  middleWithUnexportedPointerRaw `json:",embed"`
	Extra   jsontext.Value                 `json:",embed"`
}

type hiddenEmbeddedMap map[string]int

type outerUnexportedEmbeddedMap struct {
	hiddenEmbeddedMap `json:",embed"`
}

type marshaledMapKey string

func (key marshaledMapKey) MarshalText() ([]byte, error) {
	return []byte(key), nil
}

type outerMarshaledKeyEmbeddedMap struct {
	Entries map[marshaledMapKey]int `json:",embed"`
}

type outerNamedEmbedTag struct {
	Extra jsontext.Value `json:"extra,embed"`
}

func rejectFallbackAcrossEntryPoints[T any](t *testing.T, defaults T, layerRaw, versionedRaw string) {
	t.Helper()
	var zero T
	allow := cmp.AllowUnexported(
		unexportedWithRaw{}, unexportedWithRawPointer{}, unexportedWithMap{}, unexportedWithMapPointer{},
		outerUnexportedPointerRaw{}, outerUnexportedPointerRawPointer{}, outerUnexportedPointerMap{},
		outerUnexportedPointerMapPointer{}, ExportedMiddleWithUnexportedPointerRaw{},
		outerExportedMiddleValue{}, outerExportedMiddlePointer{}, outerNamedEmbedMiddle{},
		unexportedMiddleValueHoldingPointer{}, outerUnexportedValueHoldingPointer{},
		middleWithUnexportedPointerRaw{}, outerShadowedAndRegularFirst{}, outerRegularBeforeShadowed{},
	)

	gotLayer, layerErr := options.DecodeLayer(defaults, []byte(layerRaw))
	require.Error(t, layerErr)
	assert.ErrorContains(t, layerErr, "embedded fallback cannot pass through unexported anonymous pointer field")
	assert.False(t, strings.HasSuffix(layerErr.Error(), "."), "error must be unpunctuated: %q", layerErr.Error())
	assert.Empty(t, cmp.Diff(zero, gotLayer, allow), "DecodeLayer returns zero value (-want +got)")

	schema := options.Schema[T]{Versions: []options.Version[T]{{Defaults: defaults}}}
	gotDecode, stated, report, decodeErr := options.Decode(schema, []byte(versionedRaw), behindCode)
	require.Error(t, decodeErr)
	assert.ErrorContains(t, decodeErr, "embedded fallback cannot pass through unexported anonymous pointer field")
	assert.False(t, strings.HasSuffix(decodeErr.Error(), "."), "error must be unpunctuated: %q", decodeErr.Error())
	assert.Zero(t, stated)
	assert.Empty(t, report)
	assert.Empty(t, cmp.Diff(zero, gotDecode, allow), "Decode returns zero value (-want +got)")

	_, encodeErr := options.Encode(defaults)
	require.Error(t, encodeErr)
	assert.ErrorContains(t, encodeErr, "embedded fallback cannot pass through unexported anonymous pointer field")
	assert.False(t, strings.HasSuffix(encodeErr.Error(), "."), "error must be unpunctuated: %q", encodeErr.Error())
}

// TestDecode_RejectsEmbeddedFallbackThroughUnexportedAnonymousPointer holds
// Decode, DecodeLayer, and Encode to rejecting structs whose dominant embedded
// fallback passes through an unexported anonymous pointer-to-struct instead of
// panicking, while allowing non-panicking value, shadowed, and canceled shapes.
func TestDecode_RejectsEmbeddedFallbackThroughUnexportedAnonymousPointer(t *testing.T) {
	t.Parallel()

	t.Run("direct and nested dominant fallbacks through unexported anonymous pointers fail cleanly", func(t *testing.T) {
		t.Parallel()
		rejectFallbackAcrossEntryPoints(t, outerUnexportedPointerRaw{}, `{"extra":1}`, `{"version":1,"extra":1}`)
		rejectFallbackAcrossEntryPoints(t, outerUnexportedPointerRawPointer{}, `{"extra":1}`, `{"version":1,"extra":1}`)
		rejectFallbackAcrossEntryPoints(t, outerUnexportedPointerMap{}, `{"extra":1}`, `{"version":1,"extra":1}`)
		rejectFallbackAcrossEntryPoints(t, outerUnexportedPointerMapPointer{}, `{"extra":1}`, `{"version":1,"extra":1}`)
		rejectFallbackAcrossEntryPoints(t, outerExportedMiddleValue{}, `{"extra":1}`, `{"version":1,"extra":1}`)
		rejectFallbackAcrossEntryPoints(t, outerExportedMiddlePointer{}, `{"extra":1}`, `{"version":1,"extra":1}`)
		rejectFallbackAcrossEntryPoints(t, outerNamedEmbedMiddle{}, `{"extra":1}`, `{"version":1,"extra":1}`)
		rejectFallbackAcrossEntryPoints(t, outerUnexportedValueHoldingPointer{}, `{"extra":1}`, `{"version":1,"extra":1}`)
	})

	t.Run("populated defaults still reject cleanly before copyThroughJSON unmarshals into zero value", func(t *testing.T) {
		t.Parallel()
		populatedRaw := outerUnexportedPointerRaw{
			unexportedWithRaw: &unexportedWithRaw{Extra: jsontext.Value(`{"a":1}`)},
		}
		rejectFallbackAcrossEntryPoints(t, populatedRaw, `{}`, `{"version":1}`)

		populatedMap := outerUnexportedPointerMap{
			unexportedWithMap: &unexportedWithMap{Entries: map[string]int{"a": 1}},
		}
		rejectFallbackAcrossEntryPoints(t, populatedMap, `{}`, `{"version":1}`)
	})

	t.Run("shadowed middle struct still rejects when also used as a regular or dynamic field", func(t *testing.T) {
		t.Parallel()
		rejectFallbackAcrossEntryPoints(t, outerShadowedAndRegularFirst{}, `{"extra":1}`, `{"version":1,"extra":1}`)
		rejectFallbackAcrossEntryPoints(t, outerRegularBeforeShadowed{}, `{"extra":1}`, `{"version":1,"extra":1}`)

		dynamicMiddle := middleWithUnexportedPointerRaw{
			Dynamic: middleWithUnexportedPointerRaw{},
		}
		dynamicBad := outerShadowedMiddle{middleWithUnexportedPointerRaw: dynamicMiddle}
		_, err := options.Encode(dynamicBad)
		require.Error(t, err)
		assert.ErrorContains(t, err, "embedded fallback cannot pass through unexported anonymous pointer field")
	})

	t.Run("multiple unsupported fallback structs in a map report deterministically", func(t *testing.T) {
		t.Parallel()
		type alphaFallbackBad struct {
			*unexportedWithRaw
		}
		type zetaFallbackBad struct {
			*unexportedWithMap
		}
		input := map[string]any{"z": zetaFallbackBad{}, "a": alphaFallbackBad{}}
		_, firstErr := options.Encode(input)
		require.Error(t, firstErr)
		assert.ErrorContains(t, firstErr, "alphaFallbackBad")
		assert.ErrorContains(t, firstErr, "embedded fallback cannot pass through unexported anonymous pointer field")
		for range 32 {
			_, repeatErr := options.Encode(input)
			require.EqualError(t, repeatErr, firstErr.Error())
		}
	})

	t.Run("unexported embedded value structs and exported pointer structs with fallbacks stay allowed", func(t *testing.T) {
		t.Parallel()
		gotRaw, err := options.DecodeLayer(outerUnexportedValueRaw{}, []byte(`{"extra":1}`))
		require.NoError(t, err)
		assert.Equal(t, jsontext.Value(`{"extra":1}`), gotRaw.Extra)

		gotRawPointer, err := options.DecodeLayer(outerUnexportedValueRawPointer{}, []byte(`{"extra":1}`))
		require.NoError(t, err)
		require.NotNil(t, gotRawPointer.Extra)
		assert.Equal(t, jsontext.Value(`{"extra":1}`), *gotRawPointer.Extra)

		gotMap, err := options.DecodeLayer(outerUnexportedValueMap{}, []byte(`{"extra":1}`))
		require.NoError(t, err)
		assert.Equal(t, map[string]int{"extra": 1}, gotMap.Entries)

		gotMapPointer, err := options.DecodeLayer(outerUnexportedValueMapPointer{}, []byte(`{"extra":1}`))
		require.NoError(t, err)
		require.NotNil(t, gotMapPointer.Entries)
		assert.Equal(t, map[string]int{"extra": 1}, *gotMapPointer.Entries)

		gotExportedPointer, err := options.DecodeLayer(outerExportedPointerRaw{}, []byte(`{"extra":1}`))
		require.NoError(t, err)
		require.NotNil(t, gotExportedPointer.ExportedWithRaw)
		assert.Equal(t, jsontext.Value(`{"extra":1}`), gotExportedPointer.Extra)
	})

	t.Run("shadowed, canceled, and non-fallback unexported pointer embeds stay allowed", func(t *testing.T) {
		t.Parallel()
		gotDirectRaw, err := options.DecodeLayer(outerShadowedDirectRaw{}, []byte(`{"extra":1}`))
		require.NoError(t, err)
		assert.Equal(t, jsontext.Value(`{"extra":1}`), gotDirectRaw.Extra)

		gotDirectMap, err := options.DecodeLayer(outerShadowedDirectMap{}, []byte(`{"extra":1}`))
		require.NoError(t, err)
		assert.Equal(t, map[string]int{"extra": 1}, gotDirectMap.Entries)

		populatedMiddle := middleWithUnexportedPointerRaw{unexportedWithRaw: &unexportedWithRaw{}}
		gotShadowedMiddle, err := options.DecodeLayer(outerShadowedMiddle{
			middleWithUnexportedPointerRaw: populatedMiddle,
		}, []byte(`{"extra":1}`))
		require.NoError(t, err)
		assert.Equal(t, jsontext.Value(`{"extra":1}`), gotShadowedMiddle.Extra)

		gotShadowedPointer, err := options.DecodeLayer(outerShadowedMiddlePointer{
			middleWithUnexportedPointerRaw: &middleWithUnexportedPointerRaw{
				unexportedWithRaw: &unexportedWithRaw{},
			},
		}, []byte(`{"extra":1}`))
		require.NoError(t, err)
		assert.Equal(t, jsontext.Value(`{"extra":1}`), gotShadowedPointer.Extra)

		gotShadowedNamed, err := options.DecodeLayer(outerShadowedNamedMiddle{
			Middle: &middleWithUnexportedPointerRaw{},
		}, []byte(`{"extra":1}`))
		require.NoError(t, err)
		assert.Equal(t, jsontext.Value(`{"extra":1}`), gotShadowedNamed.Extra)

		gotCanceledDirect, err := options.DecodeLayer(outerCanceledDirect{}, []byte(`{"label":"ok"}`))
		require.NoError(t, err)
		assert.Equal(t, "ok", gotCanceledDirect.Label)
		_, unknownDirectErr := options.DecodeLayer(outerCanceledDirect{}, []byte(`{"extra":1}`))
		require.ErrorIs(t, unknownDirectErr, json.ErrUnknownName)

		gotCanceledMiddle, err := options.DecodeLayer(outerCanceledMiddle{}, []byte(`{"label":"ok"}`))
		require.NoError(t, err)
		assert.Equal(t, "ok", gotCanceledMiddle.Label)
		_, unknownMiddleErr := options.DecodeLayer(outerCanceledMiddle{}, []byte(`{"extra":1}`))
		require.ErrorIs(t, unknownMiddleErr, json.ErrUnknownName)

		gotNoFallback, err := options.DecodeLayer(outerUnexportedPointerNoFallback{}, []byte(`{}`))
		require.NoError(t, err)
		assert.Nil(t, gotNoFallback.unexportedNormalFields)

		_, err = options.Encode(gotShadowedMiddle)
		require.NoError(t, err)
	})

	t.Run("invalid non-fallback embed tags fall through to json/v2 error", func(t *testing.T) {
		t.Parallel()
		unexportedMapSample := outerUnexportedEmbeddedMap{hiddenEmbeddedMap: hiddenEmbeddedMap{"a": 1}}
		assert.Equal(t, hiddenEmbeddedMap{"a": 1}, unexportedMapSample.hiddenEmbeddedMap)
		for name, sample := range map[string]any{
			"unexported embedded map":    unexportedMapSample,
			"marshaled key embedded map": outerMarshaledKeyEmbeddedMap{},
			"named embed tag":            outerNamedEmbedTag{},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				_, err := options.Encode(sample)
				require.Error(t, err)
				assert.NotContains(t, err.Error(), "embedded fallback cannot pass through")
			})
		}
	})
}
