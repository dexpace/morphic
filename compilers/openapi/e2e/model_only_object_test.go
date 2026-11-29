// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// stringEntries is an allOf's entries: n schemas `{type: string}`, then extra.
func stringEntries(n int, extra ...string) string {
	entries := slices.Repeat([]string{"{type: string}"}, n)
	return "[" + strings.Join(append(entries, extra...), ", ") + "]"
}

// bigEnum is a component Big, a string whose enum lists n members.
func bigEnum(n int) string {
	members := make([]string, 0, n)
	for i := range n {
		members = append(members, fmt.Sprintf("v%d", i))
	}
	return "Big: {type: string, enum: [" + strings.Join(members, ", ") + "]}"
}

// requireComponentScalar requires the component name's own node to be a
// Scalar whose base is target, and returns it.
func requireComponentScalar(t *testing.T, doc *ir.Document, name string, target ir.TypeID) *ir.Scalar {
	t.Helper()
	scalar, ok := typeByName(doc, name).(*ir.Scalar)
	require.True(t, ok, "%s is a scalar: got %T", name, typeByName(doc, name))
	require.NotNil(t, scalar.Base, name)
	assert.Equal(t, target, scalar.Base.Target, name)
	return scalar
}

// TestModelOnlyObject_PastTheConjunctBoundTheConjunctsDecide holds an allOf of
// more string entries than the election compares: an entry writing nothing
// past its kind says nothing, so 65 such entries are the string 64 are, with
// no report, and one more bound among them is held by that string.
func TestModelOnlyObject_PastTheConjunctBoundTheConjunctsDecide(t *testing.T) {
	t.Parallel()
	doc, diags := parseVerified(t, admissionSpec("3.1.0", "",
		"Within: {allOf: "+stringEntries(64)+"}",
		"Past: {allOf: "+stringEntries(65)+"}",
		"Bounded: {allOf: "+stringEntries(64, "{type: string, maxLength: 3}")+"}",
	))
	stringType := ir.PrimitiveTypeID(ir.PrimitiveString)
	requireComponentScalar(t, doc, "Within", stringType)
	requireComponentScalar(t, doc, "Past", stringType)
	assert.Empty(t, diagsUnder(diags, "/components/schemas/Past"), "no report")
	bounded := requireComponentScalar(t, doc, "Bounded", stringType)
	assert.Equal(t, &ir.Constraints{MaxLength: new(int64(3))}, bounded.Constraints)
}

// TestModelOnlyObject_PastTheFlatteningDepthIsTheTopTypeKeepingTheAllOf holds
// a string nested in allOfs past the flattening depth, whose kinds the read
// cannot reach: the position is the top type keeping its allOf whole beside
// the bound's own report, never a Model, while one level less is the string.
func TestModelOnlyObject_PastTheFlatteningDepthIsTheTopTypeKeepingTheAllOf(t *testing.T) {
	t.Parallel()
	nested := func(depth int) string {
		body := "{type: string}"
		for range depth {
			body = "{allOf: [" + body + "]}"
		}
		return body
	}
	doc, diags := parseVerified(t, admissionSpec("3.1.0", "", "Within: "+nested(33), "Past: "+nested(34)))
	requireComponentScalar(t, doc, "Within", ir.PrimitiveTypeID(ir.PrimitiveString))
	past := requireComponentScalar(t, doc, "Past", ir.PrimitiveTypeID(ir.PrimitiveAny))
	assert.Equal(t, ir.ReasonDegradedLowering, unmodeledEntry(t, past.Unmodeled, "openapi:allOf").Reason)
	assert.NotEmpty(t, diagsUnder(diags, "/components/schemas/Past/allOf/0/"), "the bound's own report stands")
}

// TestModelOnlyObject_AnUnreadableConstIsNoConjunct holds a const no reading
// converts, kept and reported as before: it is no conjunct of the reading, so
// an allOf of it alone is the top type, not a Model.
func TestModelOnlyObject_AnUnreadableConstIsNoConjunct(t *testing.T) {
	t.Parallel()
	doc, _ := parseFull(t, admissionSpec("3.1.0", "", "S: {allOf: [{const: .nan}]}"))
	requireComponentScalar(t, doc, "S", ir.PrimitiveTypeID(ir.PrimitiveAny))
}

// TestModelOnlyObject_PastTheMemberBoundWhatIsLeftDecides holds a $ref whose
// target's members pass the read's bound: beside an entry saying nothing past
// its kind it is the reference alone, and beside a format it lowers as its
// flat twin, the format beside the target's enum, never a Model.
func TestModelOnlyObject_PastTheMemberBoundWhatIsLeftDecides(t *testing.T) {
	t.Parallel()
	big := bigEnum(4097)
	twin := "FTwin" + strings.TrimSuffix(strings.TrimPrefix(big, "Big"), "}") + ", format: uuid}"
	doc, _ := parseVerified(t, admissionSpec("3.1.0", "", big, twin,
		"S: {allOf: [{$ref: '#/components/schemas/Big'}, {type: string}]}",
		"F: {allOf: [{$ref: '#/components/schemas/Big'}, {format: uuid}]}",
	))
	requireComponentScalar(t, doc, "S", componentID("Big"))
	f, flat := kindNode(t, doc, componentID("F")), kindNode(t, doc, componentID("FTwin"))
	require.Equal(t, flat.Kind(), f.Kind(), "F lowers as its flat twin")
	if flatEnum, ok := flat.(*ir.Enum); ok {
		fEnum, ok := f.(*ir.Enum)
		require.True(t, ok)
		assert.Equal(t, flatEnum.ValueType, fEnum.ValueType)
		assert.Len(t, fEnum.Members, len(flatEnum.Members))
	}
	_, keeps := flat.Common().Unmodeled["openapi:format"]
	_, kept := f.Common().Unmodeled["openapi:format"]
	assert.Equal(t, keeps, kept, "F keeps its format where its twin does")
}

// TestModelOnlyObject_AChainOfRefsBesideNotesIsAliases holds a chain of 299
// links, each a $ref to the next beside a description, ending in a null: a
// position whose one conjunct is a $ref, with notes beside it, is the
// reference, so each link is an alias of the next however far from the end,
// and none is a Model.
func TestModelOnlyObject_AChainOfRefsBesideNotesIsAliases(t *testing.T) {
	t.Parallel()
	const links = 299
	schemas := make([]string, 0, links+1)
	for i := range links {
		schemas = append(schemas, fmt.Sprintf("C%d: {$ref: '#/components/schemas/C%d', description: d}", i, i+1))
	}
	schemas = append(schemas, fmt.Sprintf("C%d: {type: 'null'}", links))
	doc, _ := parseFull(t, admissionSpec("3.1.0", "", schemas...))
	for i := range links {
		link, ok := typeByName(doc, fmt.Sprintf("C%d", i)).(*ir.Scalar)
		if assert.True(t, ok, "C%d is an alias: got %T", i, typeByName(doc, fmt.Sprintf("C%d", i))) &&
			assert.NotNil(t, link.Base, "C%d", i) {
			assert.Equal(t, componentID(fmt.Sprintf("C%d", i+1)), link.Base.Target, "C%d", i)
		}
	}
}

// TestModelOnlyObject_ALoopBesideAStringIsTheString holds a self-reference
// beside a string's bound: a loop admits every kind, so the kinds are the
// other conjunct's, and the position is the string holding the bound, the
// self-reference kept verbatim with one report at its entry.
func TestModelOnlyObject_ALoopBesideAStringIsTheString(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, admissionSpec("3.1.0", "",
		"CY: {allOf: [{$ref: '#/components/schemas/CY'}, {type: string, maxLength: 3}]}"))
	loop := requireComponentScalar(t, doc, "CY", ir.PrimitiveTypeID(ir.PrimitiveString))
	assert.Equal(t, &ir.Constraints{MaxLength: new(int64(3))}, loop.Constraints)
	assert.Equal(t, ir.ReasonDegradedLowering, unmodeledEntry(t, loop.Unmodeled, "openapi:$ref").Reason)
	assert.Equal(t, []ir.Severity{ir.SeverityInfo},
		diagsAt(diags, diag.DegradedConstruct, "/components/schemas/CY/allOf/0"))
}

// ghostTwins are schemas writing a $ref naming nothing, each with the same
// schema without it.
var ghostTwins = []struct{ name, with, without string }{
	{"G1", "{$ref: '#/components/schemas/Ghost', minLength: 2}", "{minLength: 2}"},
	{"G2", "{allOf: [{$ref: '#/components/schemas/Ghost'}], minLength: 2}", "{minLength: 2}"},
	{"G3", "{$ref: '#/components/schemas/Ghost', description: d}", "{description: d}"},
	{"G4", "{$ref: '#/components/schemas/Ghost', type: string, minLength: 2}", "{type: string, minLength: 2}"},
	{"GC", "{allOf: [{$ref: '#/components/schemas/Ghost'}, {const: a}]}", "{const: a}"},
	{"H", "{type: object, properties: {p: {$ref: '#/components/schemas/Ghost', minLength: 2}}}",
		"{type: object, properties: {p: {minLength: 2}}}"},
}

// TestModelOnlyObject_ARefNamingNothingLowersAsItsSchemaWithoutIt holds a
// $ref landing on no schema, which admits every kind and cuts nothing: the
// position lowers as the same schema without the $ref, which it keeps
// verbatim beside the one unresolved-reference error, at 3.1 and at 3.0,
// where the warning that 3.0 ignores the keywords beside a $ref also stands.
func TestModelOnlyObject_ARefNamingNothingLowersAsItsSchemaWithoutIt(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.1.0", "3.0.3"} {
		for _, tc := range ghostTwins {
			t.Run(version+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				doc, diags := parseFull(t, admissionSpec(version, "", "S: "+tc.with))
				twin, _ := parseFull(t, admissionSpec(version, "", "S: "+tc.without))
				got, want := typeByName(doc, "S"), typeByName(twin, "S")
				require.NotNil(t, got)
				require.NotNil(t, want)
				assert.Equal(t, want.Kind(), got.Kind())
				unmodeled := ir.Unmodeled{}
				for key, entry := range got.Common().Unmodeled {
					if strings.HasPrefix(key, "openapi:$ref") || key == "openapi:allOf/0" {
						assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason, key)
						continue
					}
					unmodeled[key] = entry
				}
				if wantKept := want.Common().Unmodeled; len(wantKept) == 0 {
					assert.Empty(t, unmodeled, "nothing but the $ref is kept")
				} else {
					assert.Equal(t, wantKept, unmodeled, "nothing but the $ref is kept")
				}
				scalar, isScalar := got.(*ir.Scalar)
				if wantScalar, wantsScalar := want.(*ir.Scalar); isScalar && wantsScalar {
					assert.Equal(t, wantScalar.Base, scalar.Base)
					assert.Equal(t, wantScalar.Constraints, scalar.Constraints)
				}
				model, isModel := got.(*ir.Model)
				if wantModel, wantsModel := want.(*ir.Model); isModel && wantsModel {
					gotP, _ := propertyByWire(model, "p")
					wantP, _ := propertyByWire(wantModel, "p")
					assert.Equal(t, wantP.Type, gotP.Type, "the property's type")
					assert.Equal(t, wantP.Constraints, gotP.Constraints, "the property's bound")
				}
				var others []string
				for _, d := range diags {
					if d.Code != diag.UnresolvedRef && d.Code != diag.LaterVersionConstruct {
						others = append(others, d.Code+" "+string(d.Provenance.Pointer))
					}
				}
				assert.Empty(t, others, "no other report")
				assert.Len(t, withCodeOf(diags, diag.UnresolvedRef), 1)
			})
		}
	}
}

// withCodeOf returns the findings of diags under code.
func withCodeOf(diags []ir.Diagnostic, code string) []ir.Diagnostic {
	return slices.DeleteFunc(slices.Clone(diags), func(d ir.Diagnostic) bool { return d.Code != code })
}

// TestModelOnlyObject_AValueSetIsElectedBeforeACutRead holds a value set
// beside a $ref naming nothing, and an empty one beside a $ref naming a
// schema: each is elected by its keyword before any read, in every spelling,
// so the entry spelling lowers as the value set does beside the allOf, the
// Enum keeping the $ref, and an empty one is the closed empty Enum with its
// warning, drawn where the enum is written.
func TestModelOnlyObject_AValueSetIsElectedBeforeACutRead(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, admissionSpec("3.1.0", "",
		"O: {type: object, properties: {a: {type: string}}}",
		"Str: {type: string}",
		"Beside: {$ref: '#/components/schemas/Missing', enum: [a]}",
		"Wrap: {allOf: [{$ref: '#/components/schemas/Missing'}], enum: [a]}",
		"Entry: {allOf: [{$ref: '#/components/schemas/Missing'}, {enum: [a]}]}",
		"EntryObj: {allOf: [{$ref: '#/components/schemas/O'}, {enum: []}]}",
		"WrapObj: {allOf: [{$ref: '#/components/schemas/O'}], enum: []}",
		"EntryStr: {allOf: [{$ref: '#/components/schemas/Str'}, {enum: []}]}",
		"WrapStr: {allOf: [{$ref: '#/components/schemas/Str'}], enum: []}",
	))
	for _, name := range []string{"Beside", "Wrap", "Entry"} {
		enum, ok := typeByName(doc, name).(*ir.Enum)
		if assert.True(t, ok, "%s is the value set: got %T", name, typeByName(doc, name)) {
			assert.Len(t, enum.Members, 1, name)
			assert.Contains(t, enum.Unmodeled, "openapi:$ref", name)
		}
	}
	for name, written := range map[string]string{"EntryObj": "/allOf/1", "WrapObj": "", "EntryStr": "/allOf/1", "WrapStr": ""} {
		enum, ok := typeByName(doc, name).(*ir.Enum)
		if assert.True(t, ok, "%s is the empty value set: got %T", name, typeByName(doc, name)) {
			assert.Empty(t, enum.Members, name)
			assert.True(t, enum.Closed, name)
		}
		assert.Equal(t, []ir.Severity{ir.SeverityWarning},
			diagsAt(diags, diag.EmptyEnum, "/components/schemas/"+name+written), "%s: where the enum is written", name)
	}
}

// TestModelOnlyObject_AValueSetPastTheMemberBoundIsTheSameInEveryOrder holds
// an inline value set beside a $ref whose members pass the read's bound: in
// either order of the entries and beside the allOf it is the Enum of the
// inline set keeping the $ref, with no report that the conjuncts share
// nothing. Within the bound, where the read shows they share nothing, each
// spelling is the closed empty Enum, reported as admitting no instance.
func TestModelOnlyObject_AValueSetPastTheMemberBoundIsTheSameInEveryOrder(t *testing.T) {
	t.Parallel()
	const big, small = "{$ref: '#/components/schemas/Big'}", "{enum: [zz]}"
	spellings := []string{
		"T: {allOf: [" + big + ", " + small + "]}",
		"T: {allOf: [" + small + ", " + big + "]}",
		"T: {allOf: [" + big + "], enum: [zz]}",
	}
	for _, members := range []int{4095, 4096} {
		for _, spelling := range spellings {
			t.Run(fmt.Sprintf("%d/%s", members, spelling), func(t *testing.T) {
				t.Parallel()
				doc, diags := parseFull(t, admissionSpec("3.1.0", "", bigEnum(members), spelling))
				enum, ok := typeByName(doc, "T").(*ir.Enum)
				require.True(t, ok, "got %T", typeByName(doc, "T"))
				assert.Contains(t, enum.Unmodeled, "openapi:$ref")
				unsatisfiable := diagsAt(diags, diag.UnsatisfiableSchema, "/components/schemas/T")
				if members == 4096 {
					assert.Len(t, enum.Members, 1, "the inline set past the bound")
					assert.Empty(t, unsatisfiable, "no report past the bound")
					return
				}
				assert.Empty(t, enum.Members, "the read shows the sets share nothing")
				assert.True(t, enum.Closed)
				assert.Equal(t, []ir.Severity{ir.SeverityWarning}, unsatisfiable)
			})
		}
	}
}

// TestModelOnlyObject_KindsSharingNoneAreTheBottom holds conjuncts whose kinds,
// or whose value sets' value types, share none: the closed Model with no
// member keeping each conjunct verbatim, reported as admitting no instance.
// Value sets of one value type sharing no member are the closed empty Enum of
// that type, beside or on entries alike.
func TestModelOnlyObject_KindsSharingNoneAreTheBottom(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, admissionSpec("3.1.0", "",
		"Str: {type: string}",
		"Int: {type: integer}",
		"Kinds: {allOf: [{type: string}, {type: integer}]}",
		"KindRefs: {allOf: [{$ref: '#/components/schemas/Str'}, {$ref: '#/components/schemas/Int'}]}",
		"Types: {allOf: [{enum: [a]}, {enum: [1]}]}",
		"EnumEntries: {allOf: [{enum: [a, b]}, {enum: [c, d]}]}",
		"EnumBeside: {enum: [a, b], allOf: [{enum: [c, d]}]}",
	))
	for _, name := range []string{"Kinds", "KindRefs", "Types"} {
		model, ok := typeByName(doc, name).(*ir.Model)
		if assert.True(t, ok, "%s is the bottom: got %T", name, typeByName(doc, name)) {
			assert.Empty(t, model.Properties, name)
			assert.Equal(t, ir.AdditionalClosed, model.Additional, name)
			assert.Len(t, model.Unmodeled, 2, "%s keeps each conjunct: %v", name, model.Unmodeled)
		}
		assert.Equal(t, []ir.Severity{ir.SeverityWarning}, diagsAt(diags, diag.UnsatisfiableSchema, "/components/schemas/"+name), name)
	}
	for _, name := range []string{"EnumEntries", "EnumBeside"} {
		enum, ok := typeByName(doc, name).(*ir.Enum)
		if assert.True(t, ok, "%s is the empty value set: got %T", name, typeByName(doc, name)) {
			assert.Empty(t, enum.Members, name)
			assert.True(t, enum.Closed, name)
			assert.Equal(t, ir.PrimitiveString, enum.ValueType, name)
		}
		assert.Equal(t, []ir.Severity{ir.SeverityWarning}, diagsAt(diags, diag.UnsatisfiableSchema, "/components/schemas/"+name), name)
	}
}

// TestModelOnlyObject_ACycleWritingObjectKeywordsComposesAsThePolicyReads holds
// a member of a cycle of allOfs writing object keywords and no type: its kinds
// are those the kind-inference policy reads, so it composes as one outside a
// cycle does, marked as the policy marks it.
func TestModelOnlyObject_ACycleWritingObjectKeywordsComposesAsThePolicyReads(t *testing.T) {
	t.Parallel()
	doc, _ := parseFull(t, admissionSpec("3.1.0", "",
		"N: {properties: {x: {type: string}}, allOf: [{$ref: '#/components/schemas/N2'}]}",
		"N2: {allOf: [{$ref: '#/components/schemas/N'}]}",
		"M: {properties: {x: {type: string}}, allOf: [{$ref: '#/components/schemas/M2'}]}",
		"M2: {properties: {y: {type: string}}}",
	))
	for _, name := range []string{"N", "M"} {
		model, ok := typeByName(doc, name).(*ir.Model)
		require.True(t, ok, "%s composes: got %T", name, typeByName(doc, name))
		assert.True(t, markedKindInference(model), "%s names the kind-inference policy", name)
	}
}

// withoutRefs is doc as its types' JSON encodes it, each kept $ref taken out
// of every node's and member's Unmodeled entries, alone or inside an entry's
// object, then diags but the unresolved references' and the later-version
// warnings of keywords beside one, by severity, code and pointer, sorted; and
// how many references it took out.
func withoutRefs(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) (string, int) {
	t.Helper()
	refs := 0
	strip := func(kept ir.Unmodeled) {
		for key, entry := range kept {
			if strings.HasPrefix(key, "openapi:$ref") {
				refs++
				delete(kept, key)
				continue
			}
			var members map[string]jsontext.Value
			if json.Unmarshal(entry.Value, &members) != nil || members["$ref"] == nil {
				continue
			}
			refs++
			delete(members, "$ref")
			raw, err := json.Marshal(members, json.Deterministic(true))
			require.NoError(t, err)
			entry.Value = raw
			kept[key] = entry
		}
	}
	for _, td := range doc.Types {
		strip(td.Common().Unmodeled)
		if model, isModel := td.(*ir.Model); isModel {
			for _, property := range model.Properties {
				strip(property.Unmodeled)
			}
		}
	}
	raw, err := json.Marshal(doc.Types, json.Deterministic(true))
	require.NoError(t, err)
	var findings []string
	for _, d := range diags {
		if d.Code != diag.UnresolvedRef && d.Code != diag.LaterVersionConstruct {
			findings = append(findings, string(d.Severity)+" "+d.Code+" "+string(d.Provenance.Pointer))
		}
	}
	slices.Sort(findings)
	return string(raw) + "\n" + strings.Join(findings, "\n"), refs
}

// requireLowersWithoutRefs requires the document of version writing schemas
// to lower as the same document with each of refs, a $ref and the separator
// after it as written, taken out, keeping the references it took out, n of
// them, and drawing an unresolved-reference error; it returns the document
// as compiled, its references kept.
func requireLowersWithoutRefs(t *testing.T, version string, schemas, refs []string, n int) *ir.Document {
	t.Helper()
	twinSchemas := slices.Clone(schemas)
	for i := range twinSchemas {
		for _, ref := range refs {
			twinSchemas[i] = strings.ReplaceAll(twinSchemas[i], ref, "")
		}
	}
	stripped, diags := parseFull(t, admissionSpec(version, "", schemas...))
	twin, twinDiags := parseFull(t, admissionSpec(version, "", twinSchemas...))
	assert.NotEmpty(t, withCodeOf(diags, diag.UnresolvedRef), "each $ref naming nothing draws its error")
	got, kept := withoutRefs(t, stripped, diags)
	want, _ := withoutRefs(t, twin, twinDiags)
	assert.Equal(t, want, got, "lowers as %v", twinSchemas)
	assert.Equal(t, n, kept, "each reference kept once")
	doc, _ := parseFull(t, admissionSpec(version, "", schemas...))
	return doc
}
