// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options_test

import (
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/options"
)

// partlyEncoded holds a member of each shape its JSON form leaves out, and
// members it holds as raw JSON: one alone, and a map of them, as a hint's Extra
// is.
type partlyEncoded struct {
	Name        string                    `json:"name,omitempty"`
	Hidden      string                    `json:"-"`
	HiddenList  [][]string                `json:"-"`
	HiddenTable map[string][]string       `json:"-"`
	HiddenRaw   *jsontext.Value           `json:"-"`
	Raw         jsontext.Value            `json:"raw,omitempty"`
	Extra       map[string]jsontext.Value `json:"extra,omitempty"`
}

func TestDecodeLayer_CopiesWhatItsJSONFormHolds(t *testing.T) {
	t.Parallel()
	got, err := options.DecodeLayer(partlyEncoded{
		Name: "n", Hidden: "h", HiddenList: [][]string{nil}, HiddenTable: map[string][]string{"h": nil},
		HiddenRaw: new(jsontext.Value("1")),
	}, []byte(`{"raw":{"a":null},"extra":{"a":{"b":null}}}`))
	require.NoError(t, err, "a null inside a member held as raw JSON is that member's to judge")
	want := partlyEncoded{
		Name:  "n",
		Raw:   jsontext.Value(`{"a":null}`),
		Extra: map[string]jsontext.Value{"a": jsontext.Value(`{"b":null}`)},
	}
	assert.Empty(t, cmp.Diff(want, got), "a member tagged - is not copied, and a raw member keeps what raw writes (-want +got)")
}

// sortedPorts is a list that writes itself sorted, a nil one as null.
type sortedPorts []int

// MarshalJSON writes the ports in order.
func (value sortedPorts) MarshalJSON() ([]byte, error) {
	sorted := slices.Clone([]int(value))
	slices.Sort(sorted)
	return json.Marshal(sorted, json.FormatNilSliceAsNull(true))
}

// wordList is a list of words written between commas, a blank one left out.
type wordList []string

// MarshalText writes the words that are not blank.
func (value wordList) MarshalText() ([]byte, error) {
	words := slices.DeleteFunc(slices.Clone(value), func(word string) bool { return word == "" })
	return []byte(strings.Join(words, ",")), nil
}

// UnmarshalText reads what MarshalText writes.
func (value *wordList) UnmarshalText(text []byte) error {
	*value = strings.Split(string(text), ",")
	return nil
}

// style is one of a table's, which styleName holds by its name.
type style struct {
	Name    string
	Indents []int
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
	return map[string]*style{"go": {Name: "go", Indents: []int{}}}
})

// linkedNode is a node of a tree each of whose children points back to it.
type linkedNode struct {
	Name     string        `json:"name"`
	Children []*linkedNode `json:"children"`
	Parent   *linkedNode   `json:"-"`
}

// newLinkedNode returns a root linked to its one child.
func newLinkedNode() *linkedNode {
	root := &linkedNode{Name: "root", Children: []*linkedNode{{Name: "child", Children: []*linkedNode{}}}}
	root.Children[0].Parent = root
	return root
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

// portDemanding is a listener that refuses an object writing no port.
type portDemanding struct {
	Port int `json:"port"`
}

// UnmarshalJSON reads the object, refusing one that writes no port.
func (value *portDemanding) UnmarshalJSON(raw []byte) error {
	var read struct {
		Port *int `json:"port"`
	}
	if err := json.Unmarshal(raw, &read); err != nil || read.Port == nil {
		return errors.Join(errors.New("a port is wanted"), err)
	}
	value.Port = *read.Port
	return nil
}

// pageLimit is a number of pages, or no limit, written null.
type pageLimit struct {
	Unlimited bool
	Pages     int
}

// MarshalJSON writes the number, or null for no limit.
func (value pageLimit) MarshalJSON() ([]byte, error) {
	if value.Unlimited {
		return []byte("null"), nil
	}
	return json.Marshal(value.Pages)
}

// UnmarshalJSON reads what MarshalJSON writes.
func (value *pageLimit) UnmarshalJSON(raw []byte) error {
	*value = pageLimit{Unlimited: string(raw) == "null"}
	return json.Unmarshal(raw, &value.Pages)
}

// server presets its members and reads the rest from the decoder it is handed,
// which carries that decoder's options into it.
type server struct {
	Hosts []string `json:"hosts"`
	Style *string  `json:"style"`
}

// UnmarshalJSONFrom reads the object over the presets.
func (value *server) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	type members server
	read := members{Hosts: []string{"localhost"}, Style: new("plain")}
	err := json.UnmarshalDecode(decoder, &read)
	*value = server(read)
	return err
}

// basket writes its items through the encoder it is handed, which carries that
// encoder's options into them, and reads only a list.
type basket struct{ items []string }

// MarshalJSONTo writes the items as a list.
func (value basket) MarshalJSONTo(encoder *jsontext.Encoder) error {
	return json.MarshalEncode(encoder, value.items)
}

// UnmarshalJSONFrom reads the items, refusing what is no list.
func (value *basket) UnmarshalJSONFrom(decoder *jsontext.Decoder) error {
	if decoder.PeekKind() != '[' {
		return errors.New("items are a list")
	}
	return json.UnmarshalDecode(decoder, &value.items)
}

// lowerName is a key read and written in lower case.
type lowerName string

// MarshalText writes the name in lower case.
func (value lowerName) MarshalText() ([]byte, error) {
	return []byte(strings.ToLower(string(value))), nil
}

// UnmarshalText reads what MarshalText writes.
func (value *lowerName) UnmarshalText(text []byte) error {
	*value = lowerName(text)
	return nil
}

// mirroredName is a key written backwards and read as it is written, so each of
// "ab" and "ba" reads back as the other.
type mirroredName string

// MarshalText writes the name backwards.
func (value mirroredName) MarshalText() ([]byte, error) {
	text := []byte(value)
	slices.Reverse(text)
	return text, nil
}

// UnmarshalText reads the name.
func (value *mirroredName) UnmarshalText(text []byte) error {
	*value = mirroredName(text)
	return nil
}

// marshalsJSON has MarshalJSON alone of the methods json asks a type for, and
// each type after it another alone. A nil one reads back as an empty one.
type marshalsJSON []string

// MarshalJSON writes the list.
func (value marshalsJSON) MarshalJSON() ([]byte, error) { return json.Marshal([]string(value)) }

// marshalsJSONTo has MarshalJSONTo alone.
type marshalsJSONTo []string

// MarshalJSONTo writes the list.
func (value marshalsJSONTo) MarshalJSONTo(encoder *jsontext.Encoder) error {
	return json.MarshalEncode(encoder, []string(value))
}

// unmarshalsJSON has UnmarshalJSON alone.
type unmarshalsJSON []string

// UnmarshalJSON reads the list.
func (value *unmarshalsJSON) UnmarshalJSON(raw []byte) error {
	return json.Unmarshal(raw, (*[]string)(value))
}

// marshalsText has MarshalText alone.
type marshalsText []byte

// MarshalText writes the bytes in base64, as json reads them.
func (value marshalsText) MarshalText() ([]byte, error) {
	return base64.StdEncoding.AppendEncode(nil, value), nil
}

// appendsText has AppendText alone.
type appendsText []byte

// AppendText writes the bytes in base64, as json reads them.
func (value appendsText) AppendText(text []byte) ([]byte, error) {
	return base64.StdEncoding.AppendEncode(text, value), nil
}

// unmarshalsText has UnmarshalText alone.
type unmarshalsText []byte

// UnmarshalText reads the base64 json writes.
func (value *unmarshalsText) UnmarshalText(text []byte) error {
	read, err := base64.StdEncoding.AppendDecode([]byte{}, text)
	*value = read
	return err
}

// hiddenList is embedded in partlyExported, itself not exported.
type hiddenList []string

// partlyExported holds two lists json does not read beside one it does, neither
// of which reflect sets.
type partlyExported struct {
	hiddenList `json:"-"`

	Names  []string `json:"names"`
	hidden []string
}

// labels is embedded in embedsLabels under a name its tag gives it, itself not
// exported.
type labels struct {
	Names []string `json:"names"`
}

// embedsLabels embeds an unexported struct as a member of its own name.
type embedsLabels struct {
	labels `json:"labels"`

	Count int `json:"count"`
}

// copyCase is a row of TestDecodeLayer_CopiesWhatJSONReadsBackKeepingNil.
type copyCase struct {
	name  string
	check func(t *testing.T)
}

// asJSONReads is a row whose defaults are copied as want, what json alone reads
// back of what it writes of them.
func asJSONReads[T any](name string, defaults, want T) copyCase {
	return copyCase{name, func(t *testing.T) { requireCopy(t, defaults, want, want) }}
}

// keepingNil is a row whose defaults hold a nil that json alone reads back as
// part of read, and that the copy keeps.
func keepingNil[T any](name string, defaults, read T) copyCase {
	return copyCase{name, func(t *testing.T) { requireCopy(t, defaults, read, defaults) }}
}

// requireCopy requires json alone to read defaults back as read, and DecodeLayer
// and Decode to copy them as want.
func requireCopy[T any](t *testing.T, defaults, read, want T) {
	t.Helper()
	encoded, err := json.Marshal(member[T]{F: defaults})
	require.NoError(t, err)
	var alone member[T]
	require.NoError(t, json.Unmarshal(encoded, &alone))
	require.Equal(t, member[T]{F: read}, alone, "what json alone reads back of %s", encoded)

	layered, err := options.DecodeLayer(member[T]{F: defaults}, []byte(`{}`))
	require.NoError(t, err)
	assert.Equal(t, member[T]{F: want}, layered)
	schema := options.Schema[member[T]]{Versions: []options.Version[member[T]]{{Defaults: member[T]{F: defaults}}}}
	versioned, _, _, err := options.Decode(schema, []byte(`{"version":1}`), upgradeCode)
	require.NoError(t, err)
	assert.Equal(t, member[T]{F: want}, versioned)
}

// TestDecodeLayer_CopiesWhatJSONReadsBackKeepingNil holds the copy of a default
// to what json alone reads back of what it writes, whatever a type's codec makes
// of either, but that a nil list, map or raw value json reads back as an empty one
// or the text null stays nil, except in an interface, in a type with a codec and
// under a map key that reads back as another.
func TestDecodeLayer_CopiesWhatJSONReadsBackKeepingNil(t *testing.T) {
	t.Parallel()
	type lists = map[string][]string
	type rawRows = map[string]jsontext.Value
	null := jsontext.Value("null")
	for _, tc := range []copyCase{
		asJSONReads("a list written sorted", sortedPorts{443, 0, 80}, sortedPorts{0, 80, 443}),
		asJSONReads("a list written without its blanks", wordList{"", "a"}, wordList{"a"}),
		asJSONReads("a style its decoder shares", styleName{Style: &style{Name: "go"}}, styleName{Style: sharedStyles()["go"]}),
		asJSONReads("a tree its decoder links", newLinkedNode(), newLinkedNode()),
		asJSONReads("a limit its type calls zero", switched{Limit: 5}, switched{Limit: 5}),
		asJSONReads("a port of zero", listener{Host: "h"}, listener{Host: "h"}),
		asJSONReads("a port that is demanded", portDemanding{}, portDemanding{}),
		asJSONReads("no limit, written null", pageLimit{Unlimited: true}, pageLimit{Unlimited: true}),
		asJSONReads("a null over a preset", server{}, server{Hosts: []string{}}),
		asJSONReads("a nil list its codec holds", basket{}, basket{items: []string{}}),
		asJSONReads("a nil list with MarshalJSON", marshalsJSON(nil), marshalsJSON{}),
		asJSONReads("a nil list with MarshalJSONTo", marshalsJSONTo(nil), marshalsJSONTo{}),
		asJSONReads("a nil list with UnmarshalJSON", unmarshalsJSON(nil), unmarshalsJSON{}),
		asJSONReads("nil bytes with MarshalText", marshalsText(nil), marshalsText{}),
		asJSONReads("nil bytes with AppendText", appendsText(nil), appendsText{}),
		asJSONReads("nil bytes with UnmarshalText", unmarshalsText(nil), unmarshalsText{}),
		asJSONReads("a pointer to a type with a codec", new(basket), &basket{items: []string{}}),
		asJSONReads("a raw null", null, null),
		asJSONReads("a pointer to a nil raw value", new(jsontext.Value(nil)), nil),
		asJSONReads("lists json does not read", partlyExported{hiddenList: hiddenList{"a"}, Names: []string{}, hidden: []string{"b"}},
			partlyExported{Names: []string{}}),
		asJSONReads("nil lists json does not read", partlyExported{Names: []string{}}, partlyExported{Names: []string{}}),
		asJSONReads("a key read back as another", map[lowerName][]string{"A": nil}, map[lowerName][]string{"a": {}}),
		asJSONReads("two keys read back as each other", map[mirroredName][]string{"ab": nil, "ba": {"x"}},
			map[mirroredName][]string{"ba": {}, "ab": {"x"}}),
		asJSONReads("two keys read back as each other, their lists of two lengths",
			map[mirroredName][][]string{"ab": {{"x"}}, "ba": {{"y"}, {"z"}}},
			map[mirroredName][][]string{"ba": {{"x"}}, "ab": {{"y"}, {"z"}}}),
		asJSONReads("two keys read back as each other, one holding a nil pointer",
			map[mirroredName]*[]string{"ab": nil, "ba": {"x"}}, map[mirroredName]*[]string{"ba": nil, "ab": {"x"}}),
		asJSONReads("two keys read back as each other, one holding a nil raw value",
			map[mirroredName]jsontext.Value{"ab": nil, "ba": jsontext.Value(`1`)},
			map[mirroredName]jsontext.Value{"ba": null, "ab": jsontext.Value(`1`)}),
		asJSONReads("two keys read back as each other, one holding the bytes of null",
			map[mirroredName][]byte{"ab": nil, "ba": []byte("null")}, map[mirroredName][]byte{"ba": {}, "ab": []byte("null")}),
		asJSONReads("a list in an interface", any([]string(nil)), any([]any{})),
		asJSONReads("a struct embedded unexported", embedsLabels{labels{Names: []string{"a"}}, 1}, embedsLabels{labels{Names: []string{"a"}}, 1}),

		keepingNil("a list in a struct embedded unexported", embedsLabels{Count: 1}, embedsLabels{labels{Names: []string{}}, 1}),
		keepingNil("a list behind a pointer", new([]string), &[]string{}),
		keepingNil("bytes", []byte(nil), []byte{}),
		keepingNil("a row of a map", lists{"nil": nil, "empty": {}}, lists{"nil": {}, "empty": {}}),
		keepingNil("a row of a list", [][]string{nil, {}}, [][]string{{}, {}}),
		keepingNil("a map in a list", []map[string]int{nil, {}}, []map[string]int{{}, {}}),
		keepingNil("a raw value", jsontext.Value(nil), null),
		keepingNil("a raw row of a map", rawRows{"nil": nil, "null": null}, rawRows{"nil": null, "null": null}),
		keepingNil("a raw element of an array", [2]jsontext.Value{nil, null}, [2]jsontext.Value{null, null}),
		keepingNil("a list in a struct in a map", map[string]labels{"a": {}}, map[string]labels{"a": {Names: []string{}}}),
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.check(t)
		})
	}
}
