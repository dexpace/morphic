// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

func assertParamStyles(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	operation, ok := operationByName(doc, "search")
	require.True(t, ok)
	require.Len(t, operation.Bindings.HTTP, 1)
	byParam := map[string]ir.HTTPParamBinding{}
	for _, pb := range operation.Bindings.HTTP[0].ParamBindings {
		byParam[pb.WireName] = pb
	}
	httpParamBinding := byParam["q"]
	assert.Equal(t, "form", httpParamBinding.Style, "query default style is form")
	assert.Nil(t, httpParamBinding.Explode, "q writes no explode, so the IR states none")
	assert.Equal(t, "deepObject", byParam["filter"].Style)
	assert.Equal(t, "application/json", byParam["payload"].ContentType, "content-style param records its media type")
	assert.True(t, byParam["path"].AllowReserved,
		"reserved characters passing through unescaped is a wire fact, not a style")
	assert.False(t, httpParamBinding.AllowReserved, "and the default is to escape them")

	// "path" is a query parameter in this 3.1 document, the one location the
	// keyword belongs to before 3.2 — so a declaration of it, which the
	// assertion above pins, is not the off-query case the warning reports.
	assert.Zero(t, openapitest.CountDiagsAt(diags, diag.InapplicableLocationKeyword, ir.SeverityWarning),
		"a 3.1 query declaration of allowReserved reports nothing")

	assertAllowEmptyValueLowers(t, operation)

	// The path item's shared parameter merges into both of its operations and
	// interns its schema once, at the path item's own pointer (issue #36).
	clearSearch, ok := operationByName(doc, "clearSearch")
	require.True(t, ok, "the path item's second operation is registered")
	searchReqID, ok := openapitest.ParamBySource(operation, "requestId")
	require.True(t, ok, "search inherits the path-item-level parameter")
	clearReqID, ok := openapitest.ParamBySource(clearSearch, "requestId")
	require.True(t, ok, "clearSearch inherits the same path-item-level parameter")
	assert.Equal(t, searchReqID.Type.Target, clearReqID.Type.Target,
		"both operations resolve the shared path-item parameter to the same interned schema")
	assert.Equal(t, ir.TypeID("type/anonymous/paths/~1search/parameters/0/schema"), searchReqID.Type.Target,
		"the shared schema is hoisted at the path item's own pointer, not a per-operation one")
}

// assertAllowEmptyValueLowers covers the last serialization flag to reach
// ir.HTTPParamBinding. Style, explode, allowReserved and the content-style media
// type land on the binding above; allowEmptyValue used to be read nowhere at
// all, so a document declaring it produced IR indistinguishable from one that
// did not (GitHub #39), and then only verbatim on the logical Parameter.
func assertAllowEmptyValueLowers(t *testing.T, operation ir.Operation) {
	t.Helper()
	bare, ok := openapitest.ParamBySource(operation, "bare")
	require.True(t, ok, "the allowEmptyValue parameter still lowers")
	assert.NotContains(t, bare.Unmodeled, "openapi:allowEmptyValue", "and keeps nothing verbatim")
	require.Len(t, operation.Bindings.HTTP, 1)
	for _, b := range operation.Bindings.HTTP[0].ParamBindings {
		assert.Equal(t, b.Param == bare.ID, b.AllowEmptyValue,
			"%s: only the parameter declaring it allows an empty value", b.WireName)
	}
}

// paramSlot is what OpenAPI identifies a parameter by: its name and location.
// Two parameters may legally share a name at different locations, so a map
// keyed on the name alone silently keeps one of such a pair and compares the
// other against nothing.
type paramSlot struct {
	Name     string
	Location ir.HTTPLocation
}

// paramWire is what a parameter's binding states of its serialization: the
// style, which the location fills in when none is written, and the explode, which
// is only what the parameter writes, nil where it writes none. The two sit
// together because OpenAPI reads explode through the style: the style's default
// answers an omitted explode, and an emitter applies it.
type paramWire struct {
	Style   string
	Explode *bool
}

// paramStylePair is one legal (in, style) combination of the Parameter object.
type paramStylePair struct {
	location ir.HTTPLocation
	style    string
}

// param names the fixture parameter declaring this pair with one explode
// spelling: "<location><Style>" and the suffix.
//
// It is total rather than slicing p.style directly: the table's own comment
// points out that querystring takes no style, which is an invitation to add a
// styleless pair, and a panic inside a name builder says nothing about which
// pair caused it. TestParamStyleTable_MatchesTheSpecification is what rejects
// one, with the pair named.
func (p paramStylePair) param(suffix string) string {
	return string(p.location) + upperFirst(p.style) + suffix
}

// upperFirst capitalizes the first letter of an ASCII style name.
func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// paramStyleLegalPairs is OpenAPI's (in, style) table, read off the
// specification rather than off the fixture: path takes simple|label|matrix,
// query form|spaceDelimited|pipeDelimited|deepObject, header simple, cookie
// form|cookie. querystring is a fifth location that takes no style at all, so
// it has no pair here and assertQuerystringParam covers it instead.
func paramStyleLegalPairs() []paramStylePair {
	return []paramStylePair{
		{ir.HTTPLocationPath, "simple"},
		{ir.HTTPLocationPath, "label"},
		{ir.HTTPLocationPath, "matrix"},
		{ir.HTTPLocationQuery, "form"},
		{ir.HTTPLocationQuery, "spaceDelimited"},
		{ir.HTTPLocationQuery, "pipeDelimited"},
		{ir.HTTPLocationQuery, "deepObject"},
		{ir.HTTPLocationHeader, "simple"},
		{ir.HTTPLocationCookie, "form"},
		{ir.HTTPLocationCookie, "cookie"},
	}
}

// paramStyleDefaultStyles is the other half of the same table: the style each
// location falls back to when a parameter omits `style` entirely.
func paramStyleDefaultStyles() []paramStylePair {
	return []paramStylePair{
		{ir.HTTPLocationPath, "simple"},
		{ir.HTTPLocationQuery, "form"},
		{ir.HTTPLocationHeader, "simple"},
		{ir.HTTPLocationCookie, "form"},
	}
}

// paramStyleMatrixWant generates what param-style-matrix.yaml must lower to
// from the two tables above, rather than restating it beside them. A literal
// expectation and the fixture are two copies of one claim, so deleting a row
// from both leaves nothing to disagree, and counts over a deduplicated set can
// still pass a shrunk fixture when another parameter resolves the same way.
// Generating moves the question up: the table and the fixture can still shrink
// together. TestParamStyleTable_MatchesTheSpecification holds the table to a
// count that is OpenAPI's rather than this package's.
func paramStyleMatrixWant() map[paramSlot]paramWire {
	yes, no := true, false
	want := map[paramSlot]paramWire{}
	for _, paramStylePair := range paramStyleLegalPairs() {
		for _, e := range []struct {
			suffix  string
			explode *bool
		}{
			{"Explode", &yes},
			{"NoExplode", &no},
			{"DefaultExplode", nil},
		} {
			want[paramSlot{paramStylePair.param(e.suffix), paramStylePair.location}] = paramWire{paramStylePair.style, e.explode}
		}
	}
	for _, paramStylePair := range paramStyleDefaultStyles() {
		want[paramSlot{string(paramStylePair.location) + "Defaulted", paramStylePair.location}] = paramWire{paramStylePair.style, nil}
	}
	return want
}

// TestParamStyleTable_MatchesTheSpecification anchors the (in, style) table to
// OpenAPI's own, which a generated expectation cannot do for itself. Deleting a
// pair and the parameters it generated, then regenerating the golden, leaves
// every check agreeing with the smaller world; only the specification is outside
// that loop. 3.2 tabulates the legal combinations and says "Combinations not
// represented in this table are not permitted", so this count is OpenAPI's and
// changing it is a claim about the format.
//
// It also holds the two halves of the table to each other: a location's default
// style must be a style that location legally takes.
func TestParamStyleTable_MatchesTheSpecification(t *testing.T) {
	t.Parallel()
	pairs := paramStyleLegalPairs()
	require.Len(t, pairs, 10,
		"3.2 permits ten (in, style) pairs; a different number here is a claim about OpenAPI, not about the fixture")

	legal := make(map[paramStylePair]bool, len(pairs))
	for _, paramStylePair := range pairs {
		assert.NotEmpty(t, paramStylePair.style,
			"%s: a pair names a style, and a location that takes none belongs in neither table", paramStylePair.location)
		assert.NotContains(t, legal, paramStylePair, "the (%s, %s) pair is listed twice", paramStylePair.location, paramStylePair.style)
		legal[paramStylePair] = true
	}

	defaults := paramStyleDefaultStyles()
	require.Len(t, defaults, 4, "each location that takes a style at all defaults exactly one")
	locations := make(map[ir.HTTPLocation]bool, len(defaults))
	for _, paramStylePair := range defaults {
		assert.NotContains(t, locations, paramStylePair.location, "%s is given two default styles", paramStylePair.location)
		locations[paramStylePair.location] = true
		assert.Contains(t, legal, paramStylePair,
			"%s defaults to style %q, which is not a pair the table says that location takes",
			paramStylePair.location, paramStylePair.style)
	}
}

// assertParamStyleMatrix pins the whole of OpenAPI's location-dependent
// serialization table at once, against a generated expectation rather than a
// spot check per location. The style is filled where the document writes none,
// and the explode never is (GitHub #627).
//
// The table used to be readable for a whole location without any golden
// noticing: deleting cookie from the arm that defaults it to form left the
// entire suite green, because no committed spec declared a cookie parameter.
// Comparing the (style, explode) every binding states closes that by
// construction — a location that loses its arm changes rows here.
func assertParamStyleMatrix(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	operation, ok := operationByName(doc, "styleMatrix")
	require.True(t, ok)
	require.Len(t, operation.Bindings.HTTP, 1)

	got := make(map[paramSlot]paramWire, len(operation.Bindings.HTTP[0].ParamBindings))
	for _, pb := range operation.Bindings.HTTP[0].ParamBindings {
		slot := paramSlot{Name: pb.WireName, Location: pb.Location}
		require.NotContains(t, got, slot, "two parameter bindings share the slot %+v", slot)
		got[slot] = paramWire{Style: pb.Style, Explode: pb.Explode}
	}
	if diff := cmp.Diff(paramStyleMatrixWant(), got); diff != "" {
		t.Errorf("parameter serialization as lowered (-want +got):\n%s", diff)
	}

	assertQuerystringParam(t, doc)
}

// assertQuerystringParam covers the 3.2 location that binds the whole query
// string. It may declare neither style nor schema, so the media type its
// one-entry content map names is the whole of its stated serialization.
//
// It has an operation to itself because 3.2 forbids a querystring parameter from
// sharing one, or its path item, with any `in: query` parameter; the test
// asserts the operation binds exactly one.
//
// It carries neither style nor explode: 3.2 gives the location no style (GitHub
// #334), and the parameter writes no explode. Both are pinned so a stamped
// form/true default cannot return.
func assertQuerystringParam(t *testing.T, doc *ir.Document) {
	t.Helper()
	operation, ok := operationByName(doc, "querystringOnly")
	require.True(t, ok, "the querystring parameter's own operation is registered")
	require.Len(t, operation.Bindings.HTTP, 1)
	require.Len(t, operation.Bindings.HTTP[0].ParamBindings, 1,
		"the querystring location shares its operation with no other parameter")

	binding := operation.Bindings.HTTP[0].ParamBindings[0]
	require.Equal(t, ir.HTTPLocationQuerystring, binding.Location)
	require.Equal(t, "querystringWhole", binding.WireName, "the querystring parameter binds")
	assert.Equal(t, "application/x-www-form-urlencoded", binding.ContentType,
		"its media type is where its serialization is actually stated")
	assert.Empty(t, binding.Style, "style is not a legal keyword at in: querystring")
	assert.Nil(t, binding.Explode, "and no explode, which it does not write")
}

// assertParamQuerystring pins the 3.2 querystring location, where the whole
// query string binds from the parameter's content: the binding carries that
// media type and neither style nor explode, which the location forbids (GitHub
// #334).
//
// The third operation holds what param-style-matrix does not: a declared explode
// survives at a location that takes no style. param-style-matrix declares
// neither keyword there, so a lowering that dropped every explode on a binding
// with no style would leave it green. This case also
// pins the one diag.InvalidLocationKeyword this fixture raises; see that code's
// GoDoc for why it is a warning.
func assertParamQuerystring(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	report, ok := operationByName(doc, "runReport")
	require.True(t, ok)
	require.Len(t, report.Bindings.HTTP, 1)
	require.Len(t, report.Bindings.HTTP[0].ParamBindings, 1)
	qs := report.Bindings.HTTP[0].ParamBindings[0]
	assert.Equal(t, ir.HTTPLocationQuerystring, qs.Location)
	assert.Equal(t, "application/x-www-form-urlencoded", qs.ContentType,
		"the media type is the whole of a querystring binding's declared serialization")
	assert.Empty(t, qs.Style, "style is not a legal keyword at in: querystring")
	assert.Nil(t, qs.Explode, "and no explode, which it does not write")

	summary, ok := operationByName(doc, "summarize")
	require.True(t, ok)
	require.Len(t, summary.Bindings.HTTP, 1)
	require.Len(t, summary.Bindings.HTTP[0].ParamBindings, 1)
	httpParamBinding := summary.Bindings.HTTP[0].ParamBindings[0]
	assert.Equal(t, ir.HTTPLocationQuery, httpParamBinding.Location)
	assert.Equal(t, "form", httpParamBinding.Style, "a query parameter still takes its own location's default")
	assert.Nil(t, httpParamBinding.Explode, "but no explode, which it does not write")

	raw, ok := operationByName(doc, "rawReport")
	require.True(t, ok)
	require.Len(t, raw.Bindings.HTTP, 1)
	require.Len(t, raw.Bindings.HTTP[0].ParamBindings, 1)
	declared := raw.Bindings.HTTP[0].ParamBindings[0]
	assert.Equal(t, ir.HTTPLocationQuerystring, declared.Location)
	assert.Empty(t, declared.Style, "no style is invented beside a declared explode either")
	require.NotNil(t, declared.Explode, "but the explode the document declares is not dropped")
	assert.False(t, *declared.Explode)

	assert.Equal(t,
		"parameter field explode is not allowed for in=querystring; lowered as declared",
		openapitest.DiagMessageAt(t, diags, diag.InvalidLocationKeyword, ir.SeverityWarning,
			"/paths/~1reports~1raw/get/parameters/0/explode"))
}

// assertQuerystringForbiddenKeywords pins the construct assertParamQuerystring's
// rawReport operation cannot see on its own: explode and allowReserved reported
// at their own pointers rather than only one of the two. See
// diag.InvalidLocationKeyword's GoDoc for why the parser catches neither and why
// this compiler's report is a warning. Both values still lower as declared:
// dropping content the document states is an emitter's call, not a compiler's.
func assertQuerystringForbiddenKeywords(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	explodeOperation, ok := operationByName(doc, "explodeOnly")
	require.True(t, ok)
	require.Len(t, explodeOperation.Bindings.HTTP, 1)
	require.Len(t, explodeOperation.Bindings.HTTP[0].ParamBindings, 1)
	explodeBinding := explodeOperation.Bindings.HTTP[0].ParamBindings[0]
	assert.Equal(t, ir.HTTPLocationQuerystring, explodeBinding.Location)
	require.NotNil(t, explodeBinding.Explode, "the declared explode is not dropped")
	assert.False(t, *explodeBinding.Explode)
	assert.Equal(t,
		"parameter field explode is not allowed for in=querystring; lowered as declared",
		openapitest.DiagMessageAt(t, diags, diag.InvalidLocationKeyword, ir.SeverityWarning,
			"/paths/~1a/get/parameters/0/explode"))

	reservedOperation, ok := operationByName(doc, "reservedOnly")
	require.True(t, ok)
	require.Len(t, reservedOperation.Bindings.HTTP, 1)
	require.Len(t, reservedOperation.Bindings.HTTP[0].ParamBindings, 1)
	reservedBinding := reservedOperation.Bindings.HTTP[0].ParamBindings[0]
	assert.Equal(t, ir.HTTPLocationQuerystring, reservedBinding.Location)
	assert.True(t, reservedBinding.AllowReserved, "the declared allowReserved is not dropped")
	assert.Equal(t,
		"parameter field allowReserved is not allowed for in=querystring; lowered as declared",
		openapitest.DiagMessageAt(t, diags, diag.InvalidLocationKeyword, ir.SeverityWarning,
			"/paths/~1b/get/parameters/0/allowReserved"))
}

// assertParamAllowReservedLocations pins diag.InapplicableLocationKeyword
// through the whole compile: OpenAPI 3.1 applies allowReserved to in: query
// alone, so a path, header or cookie declaration is reported at the keyword's
// own pointer, a declared false among them, while a query declaration reports
// nothing. Every declared value still lowers as declared.
func assertParamAllowReservedLocations(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	operation, ok := operationByName(doc, "report")
	require.True(t, ok)
	require.Len(t, operation.Bindings.HTTP, 1)
	byParam := map[string]ir.HTTPParamBinding{}
	for _, pb := range operation.Bindings.HTTP[0].ParamBindings {
		byParam[pb.WireName] = pb
	}
	require.Len(t, byParam, 4, "every declared parameter binds exactly once")

	assert.True(t, byParam["id"].AllowReserved, "a path declaration still lowers as declared")
	assert.True(t, byParam["X-Trace"].AllowReserved, "a header declaration still lowers as declared")
	assert.False(t, byParam["session"].AllowReserved, "a declared false is kept as false")
	assert.True(t, byParam["q"].AllowReserved, "a query declaration lowers as declared")

	const rule = " in OpenAPI 3.1, which applies it to in=query alone; lowered as declared"
	want := map[string]string{
		"/paths/~1reports~1{id}/get/parameters/0/allowReserved": "parameter field allowReserved has no effect for in=path" + rule,
		"/paths/~1reports~1{id}/get/parameters/1/allowReserved": "parameter field allowReserved has no effect for in=header" + rule,
		"/paths/~1reports~1{id}/get/parameters/2/allowReserved": "parameter field allowReserved has no effect for in=cookie" + rule,
	}
	got := map[string]string{}
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.InapplicableLocationKeyword {
			assert.Equal(t, ir.SeverityWarning, diagnostic.Severity)
			assert.NotContains(t, got, string(diagnostic.Provenance.Pointer), "one declaration, one report")
			got[string(diagnostic.Provenance.Pointer)] = diagnostic.Message
		}
	}
	assert.Equal(t, want, got)
}

// assertParamRefInheritance pins the rule
// docs/compilers/openapi.md#ref-use-site at a parameter whose schema is a $ref:
// docs, deprecation and default come from the referent when the use site says
// nothing, and from the use site when it is not. Constraints inherit at neither
// carrier, so the identical property is asserted beside it (GitHub #131). The
// bound the use site declares beside the $ref is asserted at both carriers
// against the referent's own: use-site precedence would publish 100 as the
// whole truth while the document enforces 64
// (docs/ir/annotations.md#what-a-reference-carries-down, GitHub #428).
func assertParamRefInheritance(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	operation, ok := operationByName(doc, "listItems")
	require.True(t, ok)
	cursor, ok := openapitest.ParamBySource(operation, "cursor")
	require.True(t, ok)
	assert.Equal(t, ir.Docs{Summary: "Cursor", Description: "Opaque pagination cursor."}, cursor.Docs)
	assert.NotNil(t, cursor.Deprecation)
	require.NotNil(t, cursor.Default)
	assert.Equal(t, "0", cursor.Default.String)
	assert.Nil(t, cursor.Constraints, "the referent's bound stays on the referent")

	override, ok := openapitest.ParamBySource(operation, "override")
	require.True(t, ok)
	assert.Equal(t, "Cursor for this endpoint only.", override.Docs.Description,
		"a description beside the $ref wins over the referent's")
	assert.Equal(t, "Cursor", override.Docs.Summary,
		"...and a keyword the use site says nothing of still inherits")
	require.NotNil(t, override.Default)
	assert.Equal(t, "9", override.Default.String)
	require.NotNil(t, override.Constraints, "a bound beside the $ref lands on the carrier")
	require.NotNil(t, override.Constraints.MaxLength)
	assert.Equal(t, int64(100), *override.Constraints.MaxLength,
		"and it is the use site's own, not narrowed against the referent's here")

	holder, ok := doc.Types[componentID("Holder")].(*ir.Model)
	require.True(t, ok)
	property, ok := propertyByWire(holder, "cursor")
	require.True(t, ok)
	assert.Equal(t, cursor.Docs, property.Docs, "the property inherits exactly what the parameter does")
	assert.NotNil(t, property.Deprecation)
	require.NotNil(t, property.Default)
	assert.Equal(t, *cursor.Default, *property.Default)
	assert.Nil(t, property.Constraints, "neither carrier inherits the referent's constraints")

	overrideProperty, ok := propertyByWire(holder, "override")
	require.True(t, ok)
	assert.Equal(t, override.Constraints, overrideProperty.Constraints,
		"and a property keeps its own bound exactly as the parameter does")

	decl, ok := doc.Types[componentID("Cursor")].(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, decl.Constraints)
	require.NotNil(t, decl.Constraints.MaxLength)
	assert.Equal(t, int64(64), *decl.Constraints.MaxLength,
		"a consumer that wants the bound reads it off the referent, and conjoins "+
			"it with the use site's: both are in force, and 64 is the narrower")
}

// assertHeaderContentSchema pins that both spellings of a header's type lower
// alike. The content spelling used to reach lowerHeader with no schema at all —
// the header became type/primitive/any and its constraints and xml hints went
// with it, without a diagnostic (GitHub #139).
//
// The two headers declare the same type deliberately: comparing them against
// each other, rather than against a written-out expectation, is what makes the
// assertion about the spellings agreeing rather than about one of them.
func assertHeaderContentSchema(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	operation, ok := operationByName(doc, "getReport")
	require.True(t, ok)
	require.Len(t, operation.Responses, 1)
	headers := operation.Responses[0].Headers
	require.Len(t, headers, 4)

	bySchema, ok := headerByWire(headers, "X-Report-Schema")
	require.True(t, ok)
	byContent, ok := headerByWire(headers, "X-Report-Content")
	require.True(t, ok)

	assert.Equal(t, bySchema.Type, byContent.Type,
		"a content-style header resolves the same type as the schema spelling")
	assert.NotEqual(t, ir.TypeID("type/primitive/any"), byContent.Type.Target,
		"the type is resolved rather than degraded to the top type")
	assert.Equal(t, bySchema.Constraints, byContent.Constraints,
		"the constraints written under content are not dropped with the schema")
	require.NotNil(t, byContent.XML)
	assert.Equal(t, "ReportContent", byContent.XML.Name,
		"the xml hints written under content reach the header")

	require.NotNil(t, byContent.Encoding)
	assert.Equal(t, "application/xml", byContent.Encoding.MediaType,
		"the media type serializing the header's value is kept, which the schema spelling has none of")
	assert.Nil(t, bySchema.Encoding, "the schema spelling names no media type")

	byRef, ok := headerByWire(headers, "X-Report-Ref")
	require.True(t, ok)
	assert.Equal(t, componentID("ReportID"), byRef.Type.Target,
		"a $ref under content resolves to the named component, not to an anonymous copy")

	assertHeaderStyleAndExplodeLower(t, headers)
	assertNoErrorDiags(t, diags)
}

// assertHeaderStyleAndExplodeLower covers the header keywords that say how its
// value goes on the wire. A header's explode decides how an object value is
// joined, so dropping it left the IR unable to say how the header serializes —
// and it was dropped without a word (GitHub #39). They lower onto Header.Style
// and Explode, as declared.
func assertHeaderStyleAndExplodeLower(t *testing.T, headers []ir.Header) {
	t.Helper()
	list, ok := headerByWire(headers, "X-Report-List")
	require.True(t, ok)
	assert.Equal(t, "simple", list.Style)
	require.NotNil(t, list.Explode)
	assert.True(t, *list.Explode)
	assert.NotContains(t, list.Unmodeled, "openapi:style", "neither is kept verbatim")
	assert.NotContains(t, list.Unmodeled, "openapi:explode")

	plain, ok := headerByWire(headers, "X-Report-Schema")
	require.True(t, ok)
	assert.Empty(t, plain.Style, "a header that declares neither keyword sets neither")
	assert.Nil(t, plain.Explode)
}

// assertParamContentFields pins GitHub #611: choosing a parameter's or header's
// `content` spelling reads the whole Media Type Object rather than only its
// schema, so the object's examples reach the carrier and what the carrier has
// no home for is kept verbatim under the content entry's own scope. The schema
// spelling beside them chooses no media type and records none of it.
func assertParamContentFields(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	operation, ok := operationByName(doc, "search")
	require.True(t, ok)

	filter, ok := openapitest.ParamBySource(operation, "filter")
	require.True(t, ok)
	require.Len(t, filter.Examples, 1, "the media type's examples reach the parameter")
	assert.Equal(t, "one", filter.Examples[0].Name)
	assert.Equal(t, "One kind", filter.Examples[0].Summary)

	const scope = "openapi:content/application~1json/"
	assert.Equal(t, ir.ReasonVendorExtension, filter.Unmodeled[scope+"x-note"].Reason)
	assert.Equal(t, ir.ReasonUnimplemented, filter.Unmodeled[scope+"itemSchema"].Reason,
		"a parser-modelled field with no ir.Parameter home is kept rather than dropped")

	plain, ok := openapitest.ParamBySource(operation, "plain")
	require.True(t, ok)
	assert.Empty(t, plain.Examples, "the schema spelling chooses no media type to take examples from")
	assert.Empty(t, plain.Unmodeled, "nor any content-scoped entry")

	require.Len(t, operation.Responses, 1)
	require.Len(t, operation.Responses[0].Headers, 1)
	header := operation.Responses[0].Headers[0]
	require.Len(t, header.Examples, 2, "the header's own example and its media type's are both kept")
	assert.Empty(t, header.Examples[0].Name, "its own singular example comes first")
	assert.Equal(t, "hit", header.Examples[1].Name)
	assert.Equal(t, ir.ReasonVendorExtension, header.Unmodeled[scope+"x-hdr"].Reason)

	openapitest.AssertInfoDiagAt(t, diags,
		"/paths/~1search/get/parameters/0/content/application~1json/itemSchema")
}

// assertHeaderNameCase covers a header's name read in any case, as HTTP reads
// it, wherever one is written in a document that breaks no rule doing so: the
// operation's x-trace overrides the path item's X-Trace, and two keys of one
// headers map naming one header, a response's and an encoding's, both lower,
// the key later in byte order drawing a warning.
func assertHeaderNameCase(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	list, ok := operationByName(doc, "listTraces")
	require.True(t, ok)
	require.Len(t, list.Params, 1, "the path item's X-Trace is the operation's x-trace")
	assert.Equal(t, "x-trace", list.Params[0].Name.Source)
	assert.Equal(t, ir.TypeID("type/primitive/integer"), list.Params[0].Type.Target, "the operation's declaration wins")

	require.Len(t, list.Responses, 1)
	keys := make([]string, 0, len(list.Responses[0].Headers))
	for _, header := range list.Responses[0].Headers {
		keys = append(keys, header.EffectiveWireName())
	}
	assert.Equal(t, []string{"x-rate", "X-Rate"}, keys, "both keys lower, in source order")

	upload, ok := operationByName(doc, "uploadTrace")
	require.True(t, ok)
	content := requestContent(t, upload)
	require.Len(t, content.Encoding, 1)
	for _, part := range content.Encoding {
		assert.Len(t, part.Headers, 2, "an encoding's two keys both lower")
	}

	const rate = "/paths/~1traces/get/responses/200/headers/x-rate"
	const part = "/paths/~1traces/post/requestBody/content/multipart~1form-data/encoding/part/headers/x-part"
	duplicate := diag.Validation + "/validation-duplicate-key"
	assert.Equal(t, []ir.Severity{ir.SeverityWarning}, diagsAt(diags, duplicate, rate))
	assert.Equal(t, []ir.Severity{ir.SeverityWarning}, diagsAt(diags, duplicate, part))
	drawn := 0
	for _, diagnostic := range diags {
		if diagnostic.Code == duplicate {
			drawn++
		}
	}
	assert.Equal(t, 2, drawn, "the keys lower in byte order draw nothing")
}

// assertHeaderNameSyntax covers a header name no HTTP field can have, each an
// error that still lowers as declared: a headers map's key that is no token,
// the empty one included, wherever the map is, and one header parameter
// spelled in two cases, both kept, each under the ID its spelling gives it.
// What lies beneath a header keyed "" composes from the minted name, beneath
// an Encoding Object another nests too.
func assertHeaderNameSyntax(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	operation, ok := operationByName(doc, "getTrace")
	require.True(t, ok)
	ids := make([]ir.ParameterID, 0, len(operation.Params))
	for _, parameter := range operation.Params {
		ids = append(ids, parameter.ID)
	}
	assert.Equal(t, []ir.ParameterID{
		"parameter/openapi/paths/~1traces/get/parameters/X-Trace/header",
		"parameter/openapi/paths/~1traces/get/parameters/x-trace/header",
	}, ids)
	assert.Equal(t, []ir.Severity{ir.SeverityError},
		diagsAt(diags, diag.DuplicateParameter, "/paths/~1traces/get/parameters/1"))

	require.Len(t, operation.Responses, 1)
	header, ok := headerByWire(operation.Responses[0].Headers, "not a token")
	require.True(t, ok, "a key that is no token lowers as declared")
	assert.Equal(t, "not_a_token", header.Name.Canonical)
	format := diag.Validation + "/validation-invalid-format"
	for _, at := range []string{
		"/paths/~1traces/get/responses/200/headers/not a token",
		"/components/responses/Framed/headers/", "/components/responses/Listed/headers/",
		"/components/responses/Carried/headers/",
		"/components/requestBodies/Parts/content/multipart~1form-data/encoding/part/encoding/inner/headers/",
	} {
		assert.Equal(t, []ir.Severity{ir.SeverityError}, diagsAt(diags, format, at), at)
	}

	for id, hint := range map[ir.TypeID]string{
		"type/anonymous/components/responses/Framed/headers//content/application~1jsonl/itemSchema":   "empty_item",
		"type/anonymous/components/responses/Listed/headers//schema/items":                            "empty_item",
		"type/anonymous/components/responses/Carried/headers//content/application~1json/schema/items": "empty_item",
		"type/anonymous/components/requestBodies/Parts/content/multipart~1form-data/encoding/part/encoding/" +
			"inner/headers//schema/items": "empty_item",
	} {
		node, found := doc.Types[id]
		require.True(t, found, "no node at %s", id)
		assert.Equal(t, hint, node.Common().Name.Hint, "%s", id)
	}
}
