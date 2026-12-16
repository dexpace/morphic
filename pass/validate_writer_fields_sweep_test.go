// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass_test

import (
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// writerField is how a row sets one field of a type that says how a position
// is written, as a producer writes it, and whether a string example of the
// position's list is then reported, with why the emitter contract reads the
// field so.
type writerField[T any] struct {
	set      func(*T)
	reported bool
	why      string
}

// fieldNames returns the names of the fields T declares, an embedded one
// left out, so a row set is held to every field the IR gives T.
func fieldNames[T any]() []string {
	var names []string
	for field := range reflect.TypeFor[T]().Fields() {
		if !field.Anonymous {
			names = append(names, field.Name)
		}
	}
	slices.Sort(names)
	return names
}

// sweepWriterFields holds rows to name each field of T once, and runs each
// against the document doc builds with the row's field set, whose string
// example of a list a pipeDelimited style writes as text until a field says
// otherwise.
func sweepWriterFields[T any](t *testing.T, owner string, doc func(set func(*T)) *ir.Document, rows map[string]writerField[T]) {
	t.Helper()
	require.Equal(t, fieldNames[T](), slices.Sorted(maps.Keys(rows)), "%s: a row for each field, and a field for each row", owner)
	require.Empty(t, found(t, doc(func(*T) {}), exampleCode), "%s: the style writes the example before any row sets a field", owner)
	for name, row := range rows {
		t.Run(owner+"."+name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, row.reported, len(found(t, doc(row.set), exampleCode)) != 0, "reported: %s", row.why)
		})
	}
}

// TestValidate_EachWriterFieldDecidesAStyleTextAsTheContractDoes sets each
// field of an HTTP parameter binding, of a header's own and of an encoding,
// read off the IR's types, as a producer writes it beside a pipeDelimited
// style, and holds whether a string example of a list is then reported to
// what docs/emitters/docs-and-mock.md#one-set-of-examples and
// docs/emitters/plan/bindings.md read of the field. A field the IR gains fails
// it until a row says how it is read.
func TestValidate_EachWriterFieldDecidesAStyleTextAsTheContractDoes(t *testing.T) {
	t.Parallel()
	example := []ir.Example{{Value: text("a|b")}}
	member := []ir.PropertyID{"property/m/a"}
	parameterDoc := func(setParameter func(*ir.Parameter), setBinding func(*ir.HTTPParamBinding)) *ir.Document {
		return parameterOperation(func(parameter *ir.Parameter) {
			parameter.Examples = example
			setParameter(parameter)
		}, bindsQ(func(paramBinding *ir.HTTPParamBinding) {
			paramBinding.Style = "pipeDelimited"
			setBinding(paramBinding)
		}))
	}
	headerDoc := func(set func(*ir.Header)) *ir.Document {
		return headerOperation(func(header *ir.Header) {
			header.Style, header.Examples = "pipeDelimited", example
			set(header)
		})
	}
	sweepWriterFields(t, "HTTPParamBinding", func(set func(*ir.HTTPParamBinding)) *ir.Document {
		return parameterDoc(func(*ir.Parameter) {}, set)
	}, map[string]writerField[ir.HTTPParamBinding]{
		"Param":           {func(paramBinding *ir.HTTPParamBinding) { paramBinding.Param = "parameter/x/other" }, true, "the binding writes the parameter it names"},
		"ParamPath":       {func(paramBinding *ir.HTTPParamBinding) { paramBinding.ParamPath = member }, true, "the binding writes a member, not the parameter"},
		"Location":        {func(paramBinding *ir.HTTPParamBinding) { paramBinding.Location = ir.HTTPLocationHeader }, false, "where the text goes, not whether a style writes it"},
		"WireName":        {func(paramBinding *ir.HTTPParamBinding) { paramBinding.WireName = "w" }, false, "the name the text goes under"},
		"Style":           {func(paramBinding *ir.HTTPParamBinding) { paramBinding.Style = "deepObject" }, true, "deepObject writes no list"},
		"Explode":         {func(paramBinding *ir.HTTPParamBinding) { paramBinding.Explode = new(true) }, true, "an exploded delimited style writes neither shape"},
		"AllowReserved":   {func(paramBinding *ir.HTTPParamBinding) { paramBinding.AllowReserved = true }, false, "how the text is escaped"},
		"AllowEmptyValue": {func(paramBinding *ir.HTTPParamBinding) { paramBinding.AllowEmptyValue = true }, false, "whether an empty value is sent"},
		"PathPattern":     {func(paramBinding *ir.HTTPParamBinding) { paramBinding.PathPattern = "a/*" }, false, "the segments the text fills"},
		"Prefix":          {func(paramBinding *ir.HTTPParamBinding) { paramBinding.Prefix = new("x-") }, true, "a prefix spreads a map over fields of its own"},
		"ContentType": {func(paramBinding *ir.HTTPParamBinding) { paramBinding.ContentType = "application/json" }, true,
			"a media type writes the parameter, whatever style is stated beside it"},
		"BodyPath": {func(paramBinding *ir.HTTPParamBinding) {
			paramBinding.Location, paramBinding.BodyPath, paramBinding.Style = ir.HTTPLocationBodyProperty, member, ""
		}, true, "a body property's binding states no style"},
	})
	sweepWriterFields(t, "Header", headerDoc, map[string]writerField[ir.Header]{
		"Style":   {func(header *ir.Header) { header.Style = "deepObject" }, true, "deepObject writes no list"},
		"Explode": {func(header *ir.Header) { header.Explode = new(true) }, true, "an exploded delimited style writes neither shape"},
		"Prefix":  {func(header *ir.Header) { header.Prefix = new("x-") }, true, "a prefix spreads a map over headers of its own"},
	})
	encodings := map[string]writerField[ir.Encoding]{
		"Name": {func(encoding *ir.Encoding) { encoding.Name = "http-date" }, false,
			"a header's scheme excuses the kind, and a parameter's leaves its binding's style writing it (#2178)"},
		"WireType":  {func(encoding *ir.Encoding) { encoding.WireType = &stringT }, false, "a wire type alone writes nothing in place of the style"},
		"MediaType": {func(encoding *ir.Encoding) { encoding.MediaType = "application/json" }, true, "a media type writes the position, whatever its style"},
		"Schema":    {func(encoding *ir.Encoding) { encoding.Schema = &stringT }, false, "a decoded shape alone writes nothing in place of the style"},
	}
	sweepWriterFields(t, "a header's Encoding", func(set func(*ir.Encoding)) *ir.Document {
		return headerDoc(func(header *ir.Header) {
			header.Encoding = &ir.Encoding{}
			set(header.Encoding)
		})
	}, encodings)
	sweepWriterFields(t, "a parameter's Encoding", func(set func(*ir.Encoding)) *ir.Document {
		return parameterDoc(func(parameter *ir.Parameter) {
			parameter.Encoding = &ir.Encoding{}
			set(parameter.Encoding)
		}, func(*ir.HTTPParamBinding) {})
	}, encodings)
}
