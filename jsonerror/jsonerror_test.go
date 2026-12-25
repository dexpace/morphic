// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package jsonerror_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/jsonerror"
	"github.com/dexpace/morphic/pathquote"
)

// document holds a member of each kind of type json decodes by rules of its
// own, and of types that decode themselves.
type document struct {
	Text     string            `json:"text"`
	Flag     bool              `json:"flag"`
	Count    int8              `json:"count"`
	Size     uint8             `json:"size"`
	Ratio    float32           `json:"ratio"`
	Quoted   int               `json:"quoted,string"`
	Portion  float64           `json:"portion,string"`
	Nested   nested            `json:"nested"`
	Pointer  *nested           `json:"pointer"`
	Table    map[string]string `json:"table"`
	Numbered map[int]bool      `json:"numbered"`
	Weighed  map[float64]int   `json:"weighed"`
	List     []string          `json:"list"`
	Pair     [2]string         `json:"pair"`
	Bytes    []byte            `json:"bytes"`
	Digest   [4]byte           `json:"digest"`
	Grades   []grade           `json:"grades"`
	When     time.Time         `json:"when"`
	Any      any               `json:"any"`
	Raw      jsontext.Value    `json:"raw"`
	Channel  chan int          `json:"channel"`
	Refusing refusing          `json:"refusing"`
	Whole    whole             `json:"whole"`
	Streamed streamed          `json:"streamed"`
	Level    level             `json:"level"`
	Port     port              `json:"port"`
	Envelope envelope          `json:"envelope"`
}

// nested is document's struct member, and what whole and streamed decode.
type nested struct {
	Level int `json:"level"`
}

// grade is a byte of a name of its own, so json writes a list of them as an
// array of numbers, where it writes bytes as a string.
type grade byte

// errRefusing is what refusing refuses with.
var errRefusing = errors.New("refusing refuses every value")

// refusing decodes itself, refusing every value.
type refusing struct{}

// UnmarshalJSON refuses.
func (*refusing) UnmarshalJSON([]byte) error { return errRefusing }

// level is a number that decodes itself from text.
type level int

// UnmarshalText refuses every text with strconv's error.
func (*level) UnmarshalText([]byte) error {
	return fmt.Errorf("a level is high or low: %w", strconv.ErrSyntax)
}

// port is a number that decodes itself from text.
type port uint16

// UnmarshalText refuses every text with strconv's error.
func (*port) UnmarshalText([]byte) error {
	return fmt.Errorf("a port is 1 to 65535: %w", strconv.ErrRange)
}

// whole decodes itself through json from the bytes of its value, whose places
// json then names from there.
type whole struct{}

// UnmarshalJSON reads a nested, wrapping json's error in words of its own.
func (*whole) UnmarshalJSON(raw []byte) error {
	var read nested
	if err := json.Unmarshal(raw, &read, json.RejectUnknownMembers(true)); err != nil {
		return fmt.Errorf("a whole value: %w", err)
	}
	return nil
}

// streamed decodes itself through json from the decoder of the whole text.
type streamed struct{}

// UnmarshalJSONFrom reads a nested, wrapping json's error in words of its own.
func (*streamed) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	var read nested
	if err := json.UnmarshalDecode(decoder, &read); err != nil {
		return fmt.Errorf("a streamed value: %w", err)
	}
	return nil
}

// embedded decodes itself from a string holding JSON of its own.
type embedded struct{}

// UnmarshalText reads a nested, wrapping json's error in words of its own.
func (*embedded) UnmarshalText(text []byte) error {
	var read nested
	if err := json.Unmarshal(text, &read); err != nil {
		return fmt.Errorf("JSON in a string: %w", err)
	}
	return nil
}

// envelope decodes itself through json, from an object holding an embedded.
type envelope struct{}

// UnmarshalJSON reads the object, wrapping json's error in words of its own.
func (*envelope) UnmarshalJSON(raw []byte) error {
	var read struct {
		Body embedded `json:"body"`
	}
	if err := json.Unmarshal(raw, &read); err != nil {
		return fmt.Errorf("an envelope: %w", err)
	}
	return nil
}

// decode decodes raw as a document strictly, returning json's error.
func decode(raw string) error {
	var read document
	return json.Unmarshal([]byte(raw), &read, json.RejectUnknownMembers(true))
}

// TestDescribe_SaysWhatIsWrongAndWhatIsWanted holds each fault of a document to
// one message, naming its place, no Go type and neither of the verbs json/v2
// picks between.
func TestDescribe_SaysWhatIsWrongAndWhatIsWanted(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ raw, want string }{
		{`[1]`, `top-level value: want an object, got an array`},
		{`"x"`, `top-level value: want an object, got a string`},
		{`{"bogus":1}`, `"/bogus": unknown member`},
		{`{"nested":{"bogus":1}}`, `"/nested/bogus": unknown member`},
		{`{"text":"a","text":"b"}`, `"/text": repeated member`},
		{`{"raw":{"a":1,"a":2}}`, `"/raw/a": repeated member`},

		{`{"text":1}`, `"/text": want a string, got a number`},
		{`{"text":true}`, `"/text": want a string, got a boolean`},
		{`{"flag":"x"}`, `"/flag": want a boolean, got a string`},
		{`{"count":"1"}`, `"/count": want an integer, got a string`},
		{`{"size":[]}`, `"/size": want an integer of 0 or more, got an array`},
		{`{"ratio":{}}`, `"/ratio": want a number, got an object`},
		{`{"nested":[]}`, `"/nested": want an object, got an array`},
		{`{"pointer":false}`, `"/pointer": want an object, got a boolean`},
		{`{"table":1}`, `"/table": want an object, got a number`},
		{`{"table":{"a":{"b":1}}}`, `"/table/a": want a string, got an object`},
		{`{"list":{}}`, `"/list": want an array, got an object`},
		{`{"list":["a",2]}`, `"/list/1": want a string, got a number`},
		{`{"pair":"x"}`, `"/pair": want an array, got a string`},
		{`{"bytes":[1]}`, `"/bytes": want a string, got an array`},
		{`{"digest":[1,2,3,4]}`, `"/digest": want a string, got an array`},
		{`{"grades":1}`, `"/grades": want an array, got a number`},
		{`{"grades":"x"}`, `"/grades": want an array, got a string`},
		{`{"when":1}`, `"/when": want a string, got a number`},
		{`{"quoted":1}`, `"/quoted": want a string holding an integer, got a number`},

		{`{"count":1.0}`, `"/count": want an integer, written with no fraction or exponent, got 1.0`},
		{`{"size":-1}`, `"/size": want an integer of 0 or more, written with no fraction or exponent, got -1`},
		{`{"numbered":{"x":true}}`, `"/numbered/x": want a string holding an integer, written with no fraction or exponent, got "x"`},
		{`{"quoted":"1.0"}`, `"/quoted": want a string holding an integer, written with no fraction or exponent, got "1.0"`},
		{`{"weighed":{"x":1}}`, `"/weighed/x": want a string holding a number, got "x"`},
		{`{"portion":"01"}`, `"/portion": want a string holding a number, got "01"`},
		{`{"portion":"NaN"}`, `"/portion": want a string holding a number, got "NaN"`},
		{`{"portion":1.5}`, `"/portion": want a string holding a number, got a number`},
		{`{"count":128}`, `"/count": 128 is out of range`},
		{`{"ratio":1e400}`, `"/ratio": 1e400 is out of range`},
		{`{"any":[-1e999]}`, `"/any/0": -1e999 is out of range`},

		{`{"pair":["a"]}`, `"/pair": too few array elements`},
		{`{"bytes":"%"}`, `"/bytes": illegal base64 data at input byte 0`},
		{`{"digest":"AAAA"}`, `"/digest": decoded length of 3 mismatches array length of 4`},
		{`{"channel":1}`, `"/channel": a type with no JSON form`},
		{`{"refusing":1}`, `"/refusing": refusing refuses every value`},
		{`{"level":"x"}`, `"/level": a level is high or low: invalid syntax`},
		{`{"level":1}`, `"/level": JSON value must be string type`},
		{`{"port":"70000"}`, `"/port": a port is 1 to 65535: value out of range`},
		{`{"whole":{"level":"x"}}`, `"/whole": a whole value: "/level": want an integer, got a string`},
		{`{"whole":{"bogus":1}}`, `"/whole": a whole value: "/bogus": unknown member`},
		{`{"whole":[]}`, `"/whole": a whole value: want an object, got an array`},
		{`{"streamed":{"level":"x"}}`, `"/streamed": a streamed value: "/streamed/level": want an integer, got a string`},
		{`{"envelope":{"body":"{"}}`, `"/envelope": an envelope: "/body": JSON in a string: invalid JSON after byte 1: unexpected EOF`},
		{`{"streamed":[]}`, `"/streamed": a streamed value: want an object, got an array`},

		{``, `top-level value: invalid JSON after byte 0: unexpected EOF`},
		{`{`, `top-level value: invalid JSON after byte 1: unexpected EOF`},
		{`{} {}`, `top-level value: invalid JSON after byte 3: invalid character '{' after top-level value`},
		{`{"list":["a",}`, `"/list": invalid JSON after byte 12: invalid character ',' at start of value`},
		{"{\"text\":\"\xff\"}", `"/text": invalid JSON after byte 9: invalid UTF-8`},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			t.Parallel()
			err := decode(tc.raw)
			require.Error(t, err)
			assert.EqualError(t, jsonerror.Describe(err), tc.want)
		})
	}
}

// TestDescribe_NamesAValueThatDoesNotEncode holds an error of an encode to the
// same words.
func TestDescribe_NamesAValueThatDoesNotEncode(t *testing.T) {
	t.Parallel()
	for want, value := range map[string]any{
		`"/a": a type with no JSON form`:                  map[string]any{"a": func() {}},
		`"/a": unsupported value: NaN`:                    map[string]float64{"a": math.NaN()},
		`"/a": invalid JSON after byte 5: invalid UTF-8`:  map[string]string{"a": "\xff"},
		`"/a": invalid JSON after byte 6: unexpected EOF`: map[string]jsontext.Value{"a": jsontext.Value(`{`)},
	} {
		_, err := json.Marshal(value)
		require.Error(t, err, want)
		assert.EqualError(t, jsonerror.Describe(err), want)
	}
}

// illFormed is a type json refuses whatever it decodes.
type illFormed struct {
	Extra int `json:",embed"`
}

// TestDescribe_KeepsWhatJSONSaysOfAnIllFormedType holds json's refusal of a type
// to the words naming what is wrong with it, for whoever wrote the type.
func TestDescribe_KeepsWhatJSONSaysOfAnIllFormedType(t *testing.T) {
	t.Parallel()
	var read illFormed
	err := json.Unmarshal([]byte(`{}`), &read)
	require.Error(t, err)
	assert.EqualError(t, jsonerror.Describe(err),
		"top-level value: embedded Go struct field Extra of type int must be a Go struct, Go map of string key, or jsontext.Value")
}

// TestDescribe_KeepsTheErrorReachable holds what callers match on to errors.Is
// and errors.As through the message.
func TestDescribe_KeepsTheErrorReachable(t *testing.T) {
	t.Parallel()
	for raw, target := range map[string]error{
		`{"bogus":1}`: json.ErrUnknownName, `{"text":"a","text":"b"}`: jsontext.ErrDuplicateName,
		`{"refusing":1}`: errRefusing, `{`: io.ErrUnexpectedEOF,
	} {
		assert.ErrorIs(t, jsonerror.Describe(decode(raw)), target, raw)
	}
	var semantic *json.SemanticError
	require.ErrorAs(t, jsonerror.Describe(decode(`{"list":[1]}`)), &semantic)
	assert.Equal(t, jsontext.Pointer("/list/0"), semantic.JSONPointer)
	var syntactic *jsontext.SyntacticError
	require.ErrorAs(t, jsonerror.Describe(decode(`{`)), &syntactic)
	assert.Equal(t, int64(1), syntactic.ByteOffset)
}

// TestDescribe_ReturnsAnyOtherErrorAsItIs holds nil, an error of another
// library and one wrapping json's, whose words a new message would drop, to
// coming back unchanged.
func TestDescribe_ReturnsAnyOtherErrorAsItIs(t *testing.T) {
	t.Parallel()
	require.NoError(t, jsonerror.Describe(nil))
	for _, err := range []error{errRefusing, fmt.Errorf("a file: %w", decode(`[]`))} {
		assert.Same(t, err, jsonerror.Describe(err))
	}
}

// TestDescribe_BoundsWhatItQuotes holds a message to a bound whatever the length
// of a member's name, a number, or a type's own words, and says a cut one is.
func TestDescribe_BoundsWhatItQuotes(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("k", 1<<20)
	digits := strings.Repeat("9", 1<<20)
	wordy := &json.SemanticError{JSONPointer: "/a", Err: errors.New(long)}
	wrapping := &json.SemanticError{JSONPointer: "/a", Err: fmt.Errorf("%s: %w", long, wordy)}
	unparsed := &jsontext.SyntacticError{JSONPointer: "/a", ByteOffset: 7, Err: errors.New(long)}
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"an unknown member", decode(`{"` + long + `":1}`), pathquote.Quote("/"+long) + ": unknown member"},
		{"a repeated member", decode(`{"table":{"` + long + `":"","` + long + `":""}}`), pathquote.Quote("/table/"+long) + ": repeated member"},
		{"a deep place", decode(`{"any":` + strings.Repeat(`{"a":`, 500) + `1e999` + strings.Repeat("}", 501)),
			pathquote.Quote("/any"+strings.Repeat("/a", 500)) + ": 1e999 is out of range"},
		{"a number of 64 digits", decode(`{"count":` + digits[:64] + `}`), `"/count": ` + digits[:64] + ` is out of range`},
		{"a number of a million", decode(`{"count":` + digits + `}`), `"/count": ` + digits[:64] + `… is out of range`},
		{"a number misspelt over a million", decode(`{"count":1.` + strings.Repeat("0", 1<<20) + `}`),
			`"/count": want an integer, written with no fraction or exponent, got 1.` + strings.Repeat("0", 62) + "…"},
		{"a type's own words", wordy, `"/a": ` + long[:256] + "…"},
		{"a type's own words about json's error", wrapping, `"/a": ` + long[:256] + "…"},
		{"a syntax error's own words", unparsed, `"/a": invalid JSON after byte 7: ` + long[:256] + "…"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Error(t, tc.err)
			assert.EqualError(t, jsonerror.Describe(tc.err), tc.want)
		})
	}
}

// TestDescribe_WritesOneLine holds a type's own words to one line of characters
// that print, whatever they hold, a line separator and a mark reversing the text
// after it among them, neither of which is a control character.
func TestDescribe_WritesOneLine(t *testing.T) {
	t.Parallel()
	err := jsonerror.Describe(&json.SemanticError{JSONPointer: "/a\nb", Err: errors.New("two\nlines, \x1b[31m, \u2028, \u202E and \xff")})
	assert.EqualError(t, err, "\"/a\\nb\": two\uFFFDlines, \uFFFD[31m, \uFFFD, \uFFFD and \uFFFD")
	assert.True(t, utf8.ValidString(err.Error()))
}

// TestDescribe_ReadsErrorsInsideOneAnotherToABound holds errors nested past the
// bound to a message all the same, the innermost keeping its own text.
func TestDescribe_ReadsErrorsInsideOneAnotherToABound(t *testing.T) {
	t.Parallel()
	nest := func(count int) error {
		var err error = &json.SemanticError{JSONPointer: "/end", Err: errRefusing}
		for range count {
			err = &json.SemanticError{JSONPointer: "/a", Err: fmt.Errorf("in: %w", err)}
		}
		return err
	}
	assert.EqualError(t, jsonerror.Describe(nest(8)), `"/a": `+strings.Repeat("in: ", 8)+`"/end": `+errRefusing.Error())
	assert.ErrorContains(t, jsonerror.Describe(nest(9)), "json: ")
}

// TestDescribe_SaysNoMoreThanAnErrorHolds holds errors a type's own codec can
// build, with less than json fills in or with what json never pairs, to a message
// true of them.
func TestDescribe_SaysNoMoreThanAnErrorHolds(t *testing.T) {
	t.Parallel()
	for want, err := range map[string]error{
		"top-level value: a type with no JSON form": &json.SemanticError{},
		"top-level value: a string is not admitted": &json.SemanticError{JSONKind: '"', GoType: reflect.TypeFor[string]()},
		"top-level value: invalid syntax": &json.SemanticError{
			JSONKind: '"', JSONValue: jsontext.Value(`"x"`), GoType: reflect.TypeFor[nested](), Err: strconv.ErrSyntax,
		},
		"top-level value: null is not admitted":      &json.SemanticError{JSONKind: 'n'},
		"top-level value: invalid JSON after byte 7": &jsontext.SyntacticError{ByteOffset: 7},
	} {
		assert.EqualError(t, jsonerror.Describe(err), want)
	}
}
