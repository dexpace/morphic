// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/options"
)

// partlyEncoded holds a member of each shape its JSON form leaves out, two that
// form writes null at, and members it holds as raw JSON: one alone, and a map of
// them, as a hint's Extra is.
type partlyEncoded struct {
	Name        string                    `json:"name,omitempty"`
	Hidden      string                    `json:"-"`
	HiddenList  []string                  `json:"-"`
	HiddenTable map[string]string         `json:"-"`
	HiddenRaw   *jsontext.Value           `json:"-"`
	Null        *[]string                 `json:"null"`
	RawNull     jsontext.Value            `json:"rawNull"`
	Raw         jsontext.Value            `json:"raw,omitempty"`
	Extra       map[string]jsontext.Value `json:"extra,omitempty"`
}

func TestDecodeLayer_CopiesWhatItsJSONFormHolds(t *testing.T) {
	t.Parallel()
	got, err := options.DecodeLayer(partlyEncoded{
		Name: "n", Hidden: "h", HiddenList: []string{"h"}, HiddenTable: map[string]string{"h": "h"},
		HiddenRaw: new(jsontext.Value("1")), Null: new([]string), RawNull: jsontext.Value("null"),
	}, []byte(`{"raw":{"a":null},"extra":{"a":{"b":null}}}`))
	require.NoError(t, err, "a null inside a member held as raw JSON is that member's to judge")
	want := partlyEncoded{
		Name:  "n",
		Raw:   jsontext.Value(`{"a":null}`),
		Extra: map[string]jsontext.Value{"a": jsontext.Value(`{"b":null}`)},
	}
	assert.Empty(t, cmp.Diff(want, got), "a member tagged - is not copied, what is written null is nil, and a raw member keeps what raw writes (-want +got)")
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

// sortedPorts is a list that writes itself sorted, a nil one as an empty one.
type sortedPorts []int

// MarshalJSON writes the ports in order.
func (value sortedPorts) MarshalJSON() ([]byte, error) {
	return json.Marshal(slices.Sorted(slices.Values(value)))
}

// heldNils holds a nil list, map or raw value at each place one can stand.
type heldNils struct {
	List     []string                     `json:"list"`
	Table    map[string]string            `json:"table"`
	Raw      jsontext.Value               `json:"raw"`
	Refusing patterns                     `json:"refusing"`
	Sorted   sortedPorts                  `json:"sorted"`
	RawList  []jsontext.Value             `json:"rawList"`
	RawPair  [2]jsontext.Value            `json:"rawPair"`
	Lists    map[string][]string          `json:"lists"`
	Tables   []map[string]string          `json:"tables"`
	Nested   map[string]*heldNils         `json:"nested"`
	Any      any                          `json:"any"`
	Embedded map[string]map[string]string `json:",embed"`
}

// newHeldNils returns a heldNils holding a nil at each of its places, and one
// inside a list, an array, a map and a struct.
func newHeldNils() heldNils {
	return heldNils{
		RawList:  []jsontext.Value{nil, jsontext.Value(`1`)},
		RawPair:  [2]jsontext.Value{jsontext.Value(`1`), nil},
		Lists:    map[string][]string{"nil": nil, "empty": {}},
		Tables:   []map[string]string{nil, {}},
		Nested:   map[string]*heldNils{"a": {RawList: []jsontext.Value{nil}}, "b": nil},
		Embedded: map[string]map[string]string{"c": nil},
	}
}

// TestDecodeLayer_CopiesNilAsNil holds a nil list, map or raw value of the
// defaults to nil in the copy, wherever it stands, no null handed to a type
// refusing one, and an empty one to an empty one.
func TestDecodeLayer_CopiesNilAsNil(t *testing.T) {
	t.Parallel()
	got, err := options.DecodeLayer(newHeldNils(), []byte(`{}`))
	require.NoError(t, err)
	assert.Equal(t, newHeldNils(), got)
}

// listener takes port 8080 where a configuration writes none, so a port of zero
// it holds is not one left out.
type listener struct {
	Port int    `json:"port"`
	Host string `json:"host"`
}

// UnmarshalJSON reads the object over the port a listener takes.
func (value *listener) UnmarshalJSON(raw []byte) error {
	type members listener
	read := members{Port: 8080}
	err := json.Unmarshal(raw, &read)
	*value = listener(read)
	return err
}

// TestDecodeLayer_CopiesWhatItsTypeCallsZero holds a default to what it holds
// where its type calls the whole of it zero, or a member of it is at a zero its
// decoder tells from one left out.
func TestDecodeLayer_CopiesWhatItsTypeCallsZero(t *testing.T) {
	t.Parallel()
	limited, err := options.DecodeLayer(member[switched]{F: switched{Limit: 5}}, []byte(`{"f":{"on":true}}`))
	require.NoError(t, err)
	assert.Equal(t, switched{On: true, Limit: 5}, limited.F, "a limit held while off is the default once on")

	unset, err := options.DecodeLayer(member[listener]{F: listener{Host: "h"}}, []byte(`{}`))
	require.NoError(t, err)
	assert.Equal(t, listener{Host: "h"}, unset.F)
}

// style is one of a table's, which styleName holds by its name.
type style struct {
	Name   string
	Indent int
}

// styleName names a style of its table, the one its decoder points to.
type styleName struct{ Style *style }

// MarshalText writes the style's name.
func (value styleName) MarshalText() ([]byte, error) { return []byte(value.Style.Name), nil }

// UnmarshalText points to the style of that name, shared by all that name it.
func (value *styleName) UnmarshalText(text []byte) error {
	value.Style = sharedStyles()[string(text)]
	return nil
}

// sharedStyles returns the one table every styleName is read from.
var sharedStyles = sync.OnceValue(func() map[string]*style {
	return map[string]*style{"go": {Name: "go", Indent: 4}}
})

// linkedNode is a node of a tree each of whose children points back to it.
type linkedNode struct {
	Name     string        `json:"name"`
	Children []*linkedNode `json:"children"`
	Parent   *linkedNode   `json:"-"`
}

// UnmarshalJSON reads the node and links its children to it.
func (value *linkedNode) UnmarshalJSON(raw []byte) error {
	type members linkedNode
	var read members
	err := json.Unmarshal(raw, &read)
	*value = linkedNode(read)
	for _, child := range value.Children {
		child.Parent = value
	}
	return err
}

// TestDecodeLayer_CopiesATypeByItsOwnCodec holds the copy of a default to what
// its type's codec reads back, whose places need not be the default's: a list
// written in another order, and one of a table every value shares, which the copy
// leaves as it is.
func TestDecodeLayer_CopiesATypeByItsOwnCodec(t *testing.T) {
	t.Parallel()
	ports, err := options.DecodeLayer(member[sortedPorts]{F: sortedPorts{443, 0, 80}}, []byte(`{}`))
	require.NoError(t, err)
	assert.Equal(t, sortedPorts{0, 80, 443}, ports.F)

	named, err := options.DecodeLayer(member[styleName]{F: styleName{Style: &style{Name: "go"}}}, []byte(`{}`))
	require.NoError(t, err)
	assert.Same(t, sharedStyles()["go"], named.F.Style)
	assert.Equal(t, style{Name: "go", Indent: 4}, *named.F.Style, "the copy wrote the table its style is of")
}

// TestDecodeLayer_CopiesATreeItsDecoderLinks holds the copy of a default to ending
// where the type's decoder links what it reads into a cycle.
func TestDecodeLayer_CopiesATreeItsDecoderLinks(t *testing.T) {
	t.Parallel()
	root := linkedNode{Name: "root", Children: []*linkedNode{{Name: "child"}}}
	root.Children[0].Parent = &root
	linked, err := options.DecodeLayer(member[*linkedNode]{F: &root}, []byte(`{}`))
	require.NoError(t, err)
	require.Len(t, linked.F.Children, 1)
	assert.Same(t, linked.F, linked.F.Children[0].Parent)
	assert.NotSame(t, &root, linked.F)
}
