// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes_test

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

// positionShape is a shape a style writes as text, and the type of a position
// holding it.
type positionShape struct {
	name string
	ref  ir.TypeRef
}

// positionShapes are the two shapes a style writes as text, so each row runs
// at a list and at an object, which deepObject alone writes.
func positionShapes() []positionShape {
	return []positionShape{{"a list", listT}, {"an object", objectT}}
}

// reportedAt is whether a string example is reported at a position of each
// shape.
type reportedAt struct {
	list, object bool
}

// atEither is reportedAt where the shape decides nothing.
func atEither(reported bool) reportedAt { return reportedAt{list: reported, object: reported} }

// at returns whether the example is reported at shape.
func (reported reportedAt) at(shape positionShape) bool {
	if shape.ref == objectT {
		return reported.object
	}
	return reported.list
}

// serializationField is how a row sets one field of a type that says how a
// position is written, as a producer writes it, and whether a string example
// of the position is then reported at each shape, with why the emitter
// contract reads the field so.
type serializationField[T any] struct {
	set      func(*T)
	reported reportedAt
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

// sweepSerializationFields holds rows to name each field of T once, and runs
// each at each of positionShapes against the document doc builds with the
// row's field set, whose string example a pipeDelimited style writes as text
// until a field says otherwise.
func sweepSerializationFields[T any](t *testing.T, owner string, doc func(shape ir.TypeRef, set func(*T)) *ir.Document,
	rows map[string]serializationField[T],
) {
	t.Helper()
	require.Equal(t, fieldNames[T](), slices.Sorted(maps.Keys(rows)), "%s: a row for each field, and a field for each row", owner)
	for _, shape := range positionShapes() {
		require.Empty(t, found(t, doc(shape.ref, func(*T) {}), exampleCode),
			"%s: the style writes the example of %s before any row sets a field", owner, shape.name)
		for name, row := range rows {
			t.Run(owner+"."+name+" of "+shape.name, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, row.reported.at(shape), len(found(t, doc(shape.ref, row.set), exampleCode)) != 0, "reported: %s", row.why)
			})
		}
	}
}

// TestValidate_EachSerializationFieldDecidesAStyleTextAsTheContractDoes sets each
// field of an HTTP parameter binding, of a header's own and of an encoding,
// read off the IR's types, as a producer writes it beside a pipeDelimited
// style, and holds whether a string example of a list, and of an object, is
// then reported to what docs/emitters/docs-and-mock.md#one-set-of-examples and
// docs/emitters/plan/bindings.md read of the field. A field the IR gains fails
// it until a row says how it is read. A binding at each location, a media type
// of each kind, and each style and explode beside one are rows too.
func TestValidate_EachSerializationFieldDecidesAStyleTextAsTheContractDoes(t *testing.T) {
	t.Parallel()
	example := []ir.Example{{Value: text("a|b")}}
	member := []ir.PropertyID{"property/m/a"}
	parameterDoc := func(shape ir.TypeRef, setParameter func(*ir.Parameter), setBinding func(*ir.HTTPParamBinding)) *ir.Document {
		return parameterOperation(func(parameter *ir.Parameter) {
			parameter.Type, parameter.Examples = shape, example
			setParameter(parameter)
		}, bindsQ(func(paramBinding *ir.HTTPParamBinding) {
			paramBinding.Style = "pipeDelimited"
			setBinding(paramBinding)
		}))
	}
	headerDoc := func(shape ir.TypeRef, set func(*ir.Header)) *ir.Document {
		return headerOperation(func(header *ir.Header) {
			header.Type, header.Style, header.Examples = shape, "pipeDelimited", example
			set(header)
		})
	}
	deepObject := reportedAt{list: true, object: false}
	sweepSerializationFields(t, "HTTPParamBinding", func(shape ir.TypeRef, set func(*ir.HTTPParamBinding)) *ir.Document {
		return parameterDoc(shape, func(*ir.Parameter) {}, set)
	}, map[string]serializationField[ir.HTTPParamBinding]{
		"Param":           {func(paramBinding *ir.HTTPParamBinding) { paramBinding.Param = "parameter/x/other" }, atEither(true), "the binding writes the parameter it names"},
		"ParamPath":       {func(paramBinding *ir.HTTPParamBinding) { paramBinding.ParamPath = member }, atEither(true), "the binding writes a member, not the parameter"},
		"Location":        {func(paramBinding *ir.HTTPParamBinding) { paramBinding.Location = ir.HTTPLocationHeader }, atEither(false), "where the text goes: every location's row below holds the style writing it"},
		"WireName":        {func(paramBinding *ir.HTTPParamBinding) { paramBinding.WireName = "w" }, atEither(false), "the name the text goes under"},
		"Style":           {func(paramBinding *ir.HTTPParamBinding) { paramBinding.Style = "deepObject" }, deepObject, "deepObject writes an object's text and no list's"},
		"Explode":         {func(paramBinding *ir.HTTPParamBinding) { paramBinding.Explode = new(true) }, atEither(true), "an exploded delimited style writes neither shape"},
		"AllowReserved":   {func(paramBinding *ir.HTTPParamBinding) { paramBinding.AllowReserved = true }, atEither(false), "how the text is escaped"},
		"AllowEmptyValue": {func(paramBinding *ir.HTTPParamBinding) { paramBinding.AllowEmptyValue = true }, atEither(false), "whether an empty value is sent"},
		"PathPattern":     {func(paramBinding *ir.HTTPParamBinding) { paramBinding.PathPattern = "a/*" }, atEither(false), "the segments the text fills"},
		"Prefix":          {func(paramBinding *ir.HTTPParamBinding) { paramBinding.Prefix = new("x-") }, atEither(true), "a prefix spreads a map over fields of its own"},
		"ContentType": {func(paramBinding *ir.HTTPParamBinding) { paramBinding.ContentType = "application/json" }, atEither(true),
			"a media type writes the parameter, whatever style is stated beside it"},
		"BodyPath": {func(paramBinding *ir.HTTPParamBinding) {
			paramBinding.Location, paramBinding.BodyPath = ir.HTTPLocationBodyProperty, member
		}, atEither(false), "the contract has a stated style write the parameter wherever it lands; #2603 asks whether one in the body writes anything"},
	})
	// A media type whose values are JSON's and one whose are not, since a media
	// type writes a position whichever it is.
	mediaTypes := []string{"application/json", "text/plain"}
	sweepContentTypes(t, mediaTypes, func(shape ir.TypeRef, location ir.HTTPLocation, contentType string) *ir.Document {
		return parameterDoc(shape, func(*ir.Parameter) {}, func(paramBinding *ir.HTTPParamBinding) {
			paramBinding.Location, paramBinding.ContentType = location, contentType
		})
	})
	sweepSerializationFields(t, "Header", headerDoc, map[string]serializationField[ir.Header]{
		"Style":   {func(header *ir.Header) { header.Style = "deepObject" }, deepObject, "deepObject writes an object's text and no list's"},
		"Explode": {func(header *ir.Header) { header.Explode = new(true) }, atEither(true), "an exploded delimited style writes neither shape"},
		"Prefix":  {func(header *ir.Header) { header.Prefix = new("x-") }, atEither(true), "a prefix spreads a map over headers of its own"},
	})
	encodings := map[string]serializationField[ir.Encoding]{
		"Name": {func(encoding *ir.Encoding) { encoding.Name = "http-date" }, atEither(false),
			"a header's scheme excuses the kind, and a parameter's leaves its binding's style writing it (#2178)"},
		"WireType":  {func(encoding *ir.Encoding) { encoding.WireType = &stringT }, atEither(false), "a wire type alone writes nothing in place of the style"},
		"MediaType": {func(encoding *ir.Encoding) { encoding.MediaType = "application/json" }, atEither(true), "a media type writes the position, whatever its style"},
		"Schema":    {func(encoding *ir.Encoding) { encoding.Schema = &stringT }, atEither(false), "a decoded shape alone writes nothing in place of the style"},
	}
	sweepSerializationFields(t, "a header's Encoding", func(shape ir.TypeRef, set func(*ir.Encoding)) *ir.Document {
		return headerDoc(shape, func(header *ir.Header) {
			header.Encoding = &ir.Encoding{}
			set(header.Encoding)
		})
	}, encodings)
	sweepSerializationFields(t, "a parameter's Encoding", func(shape ir.TypeRef, set func(*ir.Encoding)) *ir.Document {
		return parameterDoc(shape, func(parameter *ir.Parameter) {
			parameter.Encoding = &ir.Encoding{}
			set(parameter.Encoding)
		}, func(*ir.HTTPParamBinding) {})
	}, encodings)
	sweepMediaTypesBesideStyles(t, mediaTypes, map[string]mediaTypeDocument{
		"a binding's ContentType": func(style string, explode *bool, mediaType string, shape ir.TypeRef) *ir.Document {
			return parameterDoc(shape, func(*ir.Parameter) {}, func(paramBinding *ir.HTTPParamBinding) {
				paramBinding.Style, paramBinding.Explode, paramBinding.ContentType = style, explode, mediaType
			})
		},
		"a header's Encoding": func(style string, explode *bool, mediaType string, shape ir.TypeRef) *ir.Document {
			return headerDoc(shape, func(header *ir.Header) {
				header.Style, header.Explode, header.Encoding = style, explode, &ir.Encoding{MediaType: mediaType}
			})
		},
		"a parameter's Encoding": func(style string, explode *bool, mediaType string, shape ir.TypeRef) *ir.Document {
			return parameterDoc(shape, func(parameter *ir.Parameter) { parameter.Encoding = &ir.Encoding{MediaType: mediaType} },
				func(paramBinding *ir.HTTPParamBinding) { paramBinding.Style, paramBinding.Explode = style, explode })
		},
	})
}

// mediaTypeDocument builds a document whose position, of type shape, the field
// it is keyed by has mediaType write, beside the style and explode stated.
type mediaTypeDocument func(style string, explode *bool, mediaType string, shape ir.TypeRef) *ir.Document

// sweepMediaTypesBesideStyles holds a string example to be judged at each of
// positionShapes wherever each of fields names one of mediaTypes at its
// position, beside each style HTTPParamBinding.Style names or none and each
// explode: a style or an explode stated beside a media type writes nothing, so
// none of them may bring back the text a style writes of either shape.
func sweepMediaTypesBesideStyles(t *testing.T, mediaTypes []string, fields map[string]mediaTypeDocument) {
	t.Helper()
	styles := []string{"", "simple", "form", "label", "matrix", "cookie", "spaceDelimited", "pipeDelimited", "deepObject"}
	explodes := []struct {
		name    string
		explode *bool
	}{{"unstated", nil}, {"true", new(true)}, {"false", new(false)}}
	for field, document := range fields {
		for _, style := range styles {
			for _, explode := range explodes {
				for _, mediaType := range mediaTypes {
					for _, shape := range positionShapes() {
						t.Run(fmt.Sprintf("%s naming %s beside style %q, explode %s, of %s", field, mediaType, style, explode.name, shape.name), func(t *testing.T) {
							t.Parallel()
							doc := document(style, explode.explode, mediaType, shape.ref)
							assert.NotEmpty(t, found(t, doc, exampleCode), "a media type writes the position")
						})
					}
				}
			}
		}
	}
}

// sweepContentTypes builds, through doc, a parameter of each of positionShapes
// whose binding sits at each location the IR declares and names no content
// type or one of mediaTypes, and holds its example to be read as the binding's
// style's text only where it names none: a content type writes the parameter
// wherever the binding sits.
func sweepContentTypes(t *testing.T, mediaTypes []string, doc func(shape ir.TypeRef, location ir.HTTPLocation, contentType string) *ir.Document) {
	t.Helper()
	loadedPackage, err := decls.Load(reflect.TypeFor[ir.HTTPLocation]().PkgPath())
	require.NoError(t, err)
	locations, err := loadedPackage.StringConsts("HTTPLocation")
	require.NoError(t, err)
	require.NotEmpty(t, locations, "the ir package must declare its HTTP locations")
	for _, shape := range positionShapes() {
		for _, location := range locations {
			for _, contentType := range append([]string{""}, mediaTypes...) {
				named := cmp.Or(contentType, "no content type")
				t.Run("HTTPParamBinding at "+location.Value+" naming "+named+" of "+shape.name, func(t *testing.T) {
					t.Parallel()
					reported := len(found(t, doc(shape.ref, ir.HTTPLocation(location.Value), contentType), exampleCode)) != 0
					assert.Equal(t, contentType != "", reported, "reported: a content type writes the parameter, a stated style otherwise")
				})
			}
		}
	}
}
