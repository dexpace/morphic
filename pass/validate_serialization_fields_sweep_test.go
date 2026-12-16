// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass_test

import (
	"cmp"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/decls"
	"github.com/dexpace/morphic/ir"
)

// serializationField is how a row sets one field of a type that says how a position
// is written, as a producer writes it, and whether a string example of the
// position's list is then reported, with why the emitter contract reads the
// field so.
type serializationField[T any] struct {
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

// sweepSerializationFields holds rows to name each field of T once, and runs each
// against the document doc builds with the row's field set, whose string
// example of a list a pipeDelimited style writes as text until a field says
// otherwise.
func sweepSerializationFields[T any](t *testing.T, owner string, doc func(set func(*T)) *ir.Document, rows map[string]serializationField[T]) {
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

// TestValidate_EachSerializationFieldDecidesAStyleTextAsTheContractDoes sets each
// field of an HTTP parameter binding, of a header's own and of an encoding,
// read off the IR's types, as a producer writes it beside a pipeDelimited
// style, and holds whether a string example of a list is then reported to
// what docs/emitters/docs-and-mock.md#one-set-of-examples and
// docs/emitters/plan/bindings.md read of the field. A field the IR gains fails
// it until a row says how it is read. A binding at each location, a media type
// of each kind, and each style and explode beside one, at a list and an object,
// are rows too.
func TestValidate_EachSerializationFieldDecidesAStyleTextAsTheContractDoes(t *testing.T) {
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
	sweepSerializationFields(t, "HTTPParamBinding", func(set func(*ir.HTTPParamBinding)) *ir.Document {
		return parameterDoc(func(*ir.Parameter) {}, set)
	}, map[string]serializationField[ir.HTTPParamBinding]{
		"Param":           {func(paramBinding *ir.HTTPParamBinding) { paramBinding.Param = "parameter/x/other" }, true, "the binding writes the parameter it names"},
		"ParamPath":       {func(paramBinding *ir.HTTPParamBinding) { paramBinding.ParamPath = member }, true, "the binding writes a member, not the parameter"},
		"Location":        {func(paramBinding *ir.HTTPParamBinding) { paramBinding.Location = ir.HTTPLocationHeader }, false, "where the text goes: every location's row below holds the style writing it"},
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
			paramBinding.Location, paramBinding.BodyPath = ir.HTTPLocationBodyProperty, member
		}, false, "the contract has a stated style write the parameter wherever it lands; #2603 asks whether one in the body writes anything"},
	})
	// A media type whose values are JSON's and one whose are not, since a media
	// type writes a position whichever it is.
	mediaTypes := []string{"application/json", "text/plain"}
	sweepContentTypes(t, mediaTypes, func(location ir.HTTPLocation, contentType string) *ir.Document {
		return parameterDoc(func(*ir.Parameter) {}, func(paramBinding *ir.HTTPParamBinding) {
			paramBinding.Location, paramBinding.ContentType = location, contentType
		})
	})
	sweepSerializationFields(t, "Header", headerDoc, map[string]serializationField[ir.Header]{
		"Style":   {func(header *ir.Header) { header.Style = "deepObject" }, true, "deepObject writes no list"},
		"Explode": {func(header *ir.Header) { header.Explode = new(true) }, true, "an exploded delimited style writes neither shape"},
		"Prefix":  {func(header *ir.Header) { header.Prefix = new("x-") }, true, "a prefix spreads a map over headers of its own"},
	})
	encodings := map[string]serializationField[ir.Encoding]{
		"Name": {func(encoding *ir.Encoding) { encoding.Name = "http-date" }, false,
			"a header's scheme excuses the kind, and a parameter's leaves its binding's style writing it (#2178)"},
		"WireType":  {func(encoding *ir.Encoding) { encoding.WireType = &stringT }, false, "a wire type alone writes nothing in place of the style"},
		"MediaType": {func(encoding *ir.Encoding) { encoding.MediaType = "application/json" }, true, "a media type writes the position, whatever its style"},
		"Schema":    {func(encoding *ir.Encoding) { encoding.Schema = &stringT }, false, "a decoded shape alone writes nothing in place of the style"},
	}
	sweepSerializationFields(t, "a header's Encoding", func(set func(*ir.Encoding)) *ir.Document {
		return headerDoc(func(header *ir.Header) {
			header.Encoding = &ir.Encoding{}
			set(header.Encoding)
		})
	}, encodings)
	sweepSerializationFields(t, "a parameter's Encoding", func(set func(*ir.Encoding)) *ir.Document {
		return parameterDoc(func(parameter *ir.Parameter) {
			parameter.Encoding = &ir.Encoding{}
			set(parameter.Encoding)
		}, func(*ir.HTTPParamBinding) {})
	}, encodings)
	sweepMediaTypesBesideStyles(t, mediaTypes, map[string]mediaTypeWriter{
		"a binding's ContentType": func(style string, explode *bool, mediaType string, typ ir.TypeRef) *ir.Document {
			return parameterDoc(func(parameter *ir.Parameter) { parameter.Type = typ }, func(paramBinding *ir.HTTPParamBinding) {
				paramBinding.Style, paramBinding.Explode, paramBinding.ContentType = style, explode, mediaType
			})
		},
		"a header's Encoding": func(style string, explode *bool, mediaType string, typ ir.TypeRef) *ir.Document {
			return headerDoc(func(header *ir.Header) {
				header.Type, header.Style, header.Explode, header.Encoding = typ, style, explode, &ir.Encoding{MediaType: mediaType}
			})
		},
		"a parameter's Encoding": func(style string, explode *bool, mediaType string, typ ir.TypeRef) *ir.Document {
			return parameterDoc(func(parameter *ir.Parameter) {
				parameter.Type, parameter.Encoding = typ, &ir.Encoding{MediaType: mediaType}
			},
				func(paramBinding *ir.HTTPParamBinding) { paramBinding.Style, paramBinding.Explode = style, explode })
		},
	})
}

// mediaTypeWriter builds a document whose position of type typ a media type
// writes, beside the style and explode it states.
type mediaTypeWriter func(style string, explode *bool, mediaType string, typ ir.TypeRef) *ir.Document

// sweepMediaTypesBesideStyles holds a string example of a list, and of an
// object, to be judged wherever each of writers has one of mediaTypes write its
// position, beside each style HTTPParamBinding.Style names or none and each
// explode: a style or an explode stated beside a media type writes nothing, so
// none of them may bring back the text a style writes of either shape.
func sweepMediaTypesBesideStyles(t *testing.T, mediaTypes []string, writers map[string]mediaTypeWriter) {
	t.Helper()
	styles := []string{"", "simple", "form", "label", "matrix", "cookie", "spaceDelimited", "pipeDelimited", "deepObject"}
	explodes := []struct {
		name    string
		explode *bool
	}{{"unstated", nil}, {"true", new(true)}, {"false", new(false)}}
	shapes := []struct {
		name string
		typ  ir.TypeRef
	}{{"a list", listT}, {"an object", objectT}}
	for name, writer := range writers {
		for _, style := range styles {
			for _, explode := range explodes {
				for _, mediaType := range mediaTypes {
					for _, shape := range shapes {
						t.Run(fmt.Sprintf("%s naming %s beside style %q, explode %s, of %s", name, mediaType, style, explode.name, shape.name), func(t *testing.T) {
							t.Parallel()
							doc := writer(style, explode.explode, mediaType, shape.typ)
							assert.NotEmpty(t, found(t, doc, exampleCode), "a media type writes the position")
						})
					}
				}
			}
		}
	}
}

// sweepContentTypes builds, through doc, a parameter whose binding sits at
// each location the IR declares and names no content type or one of
// mediaTypes, and holds its example to be read as the binding's style's text
// only where it names none: a content type writes the parameter wherever the
// binding sits.
func sweepContentTypes(t *testing.T, mediaTypes []string, doc func(location ir.HTTPLocation, contentType string) *ir.Document) {
	t.Helper()
	loadedPackage, err := decls.Load(reflect.TypeFor[ir.HTTPLocation]().PkgPath())
	require.NoError(t, err)
	locations, err := loadedPackage.StringConsts("HTTPLocation")
	require.NoError(t, err)
	require.NotEmpty(t, locations, "the ir package must declare its HTTP locations")
	for _, location := range locations {
		for _, contentType := range append([]string{""}, mediaTypes...) {
			named := cmp.Or(contentType, "no content type")
			t.Run("HTTPParamBinding at "+location.Value+" naming "+named, func(t *testing.T) {
				t.Parallel()
				reported := len(found(t, doc(ir.HTTPLocation(location.Value), contentType), exampleCode)) != 0
				assert.Equal(t, contentType != "", reported, "reported: a content type writes the parameter, a stated style otherwise")
			})
		}
	}
}
