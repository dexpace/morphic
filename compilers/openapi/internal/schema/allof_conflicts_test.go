// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

func TestAllOf_OverlappingInlineEntriesReconcile(t *testing.T) {
	t.Parallel()
	// Two inline allOf entries redeclare the same fields — the shape GitHub's
	// webhook `forkee` uses (a documented object plus a doc-stripped duplicate
	// that marks some fields required). allOf is an intersection, so each wire
	// name must reconcile to a single property, not append a duplicate.
	spec := openapitest.ComponentSpec(`    Forkish:
      allOf:
        - type: object
          properties:
            id: {type: integer, description: the identifier}
            name: {type: string}
        - type: object
          required: [id]
          properties:
            id: {type: integer}
            url: {type: string}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model, ok := doc.Types[componentID("Forkish")].(*ir.Model)
	require.True(t, ok, "Forkish should be a model")

	byWire := map[string]int{}
	for _, property := range model.Properties {
		byWire[property.WireName]++
	}
	assert.Equal(t, 1, byWire["id"], "id declared in both entries reconciles to one property")
	assert.Equal(t, 1, byWire["name"])
	assert.Equal(t, 1, byWire["url"])
	require.Len(t, model.Properties, 3, "no duplicate properties across overlapping inline entries")

	var id ir.Property
	for _, property := range model.Properties {
		if property.WireName == "id" {
			id = property
		}
	}
	assert.True(t, id.Required, "required in the second entry => required on the merged model (allOf intersection)")
	assert.Equal(t, "the identifier", id.Docs.Description,
		"the richer (documented) declaration defines the reconciled shape")
}

func TestAllOf_ReconcileAccumulatesRicherDetailWhateverTheOrder(t *testing.T) {
	t.Parallel()
	// The bare declaration comes first and the richer one second: reconciliation
	// must still surface every optional detail, so entry order never loses
	// information (the reverse of the forkee documented-first shape).
	spec := openapitest.ComponentSpec(`    Tokenish:
      allOf:
        - type: object
          properties:
            token: {type: string}
        - type: object
          required: [token]
          properties:
            token:
              type: string
              format: password
              description: the access token
              default: none
              minLength: 1
              deprecated: true
              examples: [abc]
              xml: {name: tok}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model, ok := doc.Types[componentID("Tokenish")].(*ir.Model)
	require.True(t, ok, "Tokenish should be a model")
	require.Len(t, model.Properties, 1, "token reconciles to a single property")

	tok := model.Properties[0]
	assert.True(t, tok.Required, "required in the richer entry => required on the merged property")
	assert.True(t, tok.Secret, "secrecy (format:password) adopted from the richer entry")
	assert.Equal(t, "the access token", tok.Docs.Description, "description adopted whichever entry carries it")
	require.NotNil(t, tok.Default, "default adopted from the richer entry")
	require.NotNil(t, tok.Constraints, "constraints adopted from the richer entry")
	require.NotNil(t, tok.Constraints.MinLength, "minLength adopted from the richer entry")
	require.NotNil(t, tok.Deprecation, "deprecation adopted from the richer entry")
	require.NotNil(t, tok.XML, "xml hints adopted from the richer entry")
	require.Len(t, tok.Examples, 1, "examples adopted from the richer entry")
}

// TestAllOf_RedeclarationOrsSecret pins that a redaction one entry writes
// survives the fold in both declaration orders, and that it costs the fold
// nothing else: `format: password` names no shape, so both declarations share
// the bare string's target and every detail folds rather than the losing one
// being dropped whole.
func TestAllOf_RedeclarationOrsSecret(t *testing.T) {
	t.Parallel()
	secret := "            token: {type: string, format: password}\n"
	bounded := "            token: {type: string, minLength: 3, description: the token}\n"
	entry := "        - type: object\n          properties:\n"
	for _, testCase := range []struct{ name, first, second string }{
		{"password first", secret, bounded},
		{"password second", bounded, secret},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			spec := openapitest.ComponentSpec("    Tokenish:\n      allOf:\n" +
				entry + testCase.first + entry + testCase.second)
			doc, diags := schema.LowerSpec(t, spec)
			assert.Empty(t, diags, "nothing conflicts")
			model, ok := doc.Types[componentID("Tokenish")].(*ir.Model)
			require.True(t, ok, "Tokenish should be a model")
			require.Len(t, model.Properties, 1, "token reconciles to a single property")
			tok := model.Properties[0]
			assert.True(t, tok.Secret, "either entry's redaction makes the merged field secret")
			assert.Equal(t, ir.TypeID("type/primitive/string"), tok.Type.Target, "both entries share the target")
			require.NotNil(t, tok.Constraints, "the other entry's bound is folded, not dropped")
			assert.Equal(t, new(int64(3)), tok.Constraints.MinLength)
			assert.Equal(t, "the token", tok.Docs.Description)
			assert.Empty(t, tok.Unmodeled, "no declaration was kept as a passed-over one")
		})
	}
}

// TestAllOf_RedeclarationMarksAPromotedSecretOnly holds the marker of a folded
// field to the redaction the declarations ask for. One a key asks for marks the
// field in either order. A declared one does not, though its declaration lists
// the marker for a promoted date the field drops with its deprecation, the
// later declaration's being kept.
func TestAllOf_RedeclarationMarksAPromotedSecretOnly(t *testing.T) {
	t.Parallel()
	const marker ir.Inferred = "extension-promotion"
	bare := "            token: {type: string}\n"
	keyed := "            token: {type: string, x-sensitive: true}\n"
	deprecated := "            token: {type: string, deprecated: true}\n"
	dated := "            token: {type: string, format: password, deprecated: true, x-sunset: \"2030-01-01\"}\n"
	entry := "        - type: object\n          properties:\n"
	for _, testCase := range []struct {
		name, first, second string
		want                ir.Inferred
	}{
		{"a key's redaction second", bare, keyed, marker},
		{"a key's redaction first", keyed, bare, marker},
		{"a declared redaction beside a dropped promoted date", dated, deprecated, ""},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			spec := openapitest.ComponentSpec("    Tokenish:\n      allOf:\n" +
				entry + testCase.first + entry + testCase.second)
			doc, _ := schema.LowerSpec(t, spec)
			model, ok := doc.Types[componentID("Tokenish")].(*ir.Model)
			require.True(t, ok, "Tokenish should be a model")
			require.Len(t, model.Properties, 1, "token reconciles to a single property")
			assert.True(t, model.Properties[0].Secret)
			assert.Equal(t, testCase.want, model.Properties[0].Provenance.Inferred)
		})
	}
}

func TestAllOf_ConflictingRedeclaredDescriptionDiagnosed(t *testing.T) {
	t.Parallel()
	// Two entries describe the same field differently. The later declaration in
	// source order wins the description, and the dropped one is surfaced as an
	// info diagnostic rather than vanishing silently.
	spec := openapitest.ComponentSpec(`    Clashish:
      allOf:
        - type: object
          properties:
            id: {type: integer, description: the first meaning}
        - type: object
          properties:
            id: {type: integer, description: a different meaning}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags) // a description clash is info-level, never an error
	model, ok := doc.Types[componentID("Clashish")].(*ir.Model)
	require.True(t, ok, "Clashish should be a model")
	require.Len(t, model.Properties, 1, "id still reconciles to one property")
	assert.Equal(t, "a different meaning", model.Properties[0].Docs.Description,
		"the later declaration in source order wins the description")
	assert.True(t, openapitest.HasDiagAt(diags, diag.DegradedConstruct, ir.SeverityInfo),
		"a differing redeclared description is surfaced, not dropped silently")
}

func TestAllOf_ConflictingRedeclaredTypeDiagnosedAndKept(t *testing.T) {
	t.Parallel()
	// allOf is an intersection, so a field one entry types `string` and another
	// types `integer` describes an unsatisfiable schema. Reconciliation keeps the
	// later declaration's shape, where a spec writes the specialization, but must
	// not swallow the conflict — it names the field and both entry sites so the
	// author can find and fix them.
	spec := openapitest.ComponentSpec(`    Conflictish:
      allOf:
        - type: object
          properties:
            id: {type: string}
        - type: object
          properties:
            id: {type: integer}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags) // a redeclaration conflict is a warning, not a refusal
	model, ok := doc.Types[componentID("Conflictish")].(*ir.Model)
	require.True(t, ok, "Conflictish should be a model")
	require.Len(t, model.Properties, 1, "id still reconciles to one property")
	assert.Equal(t, ir.TypeID("type/primitive/integer"), model.Properties[0].Type.Target,
		"the later declaration in source order wins the shape")

	conflicts := conflictDiags(diags)
	require.Len(t, conflicts, 1, "the incompatible type redeclaration is diagnosed exactly once")
	diagnostic := conflicts[0]
	assert.Equal(t, ir.SeverityWarning, diagnostic.Severity, "a usable-but-suspicious model is a warning")
	assert.Contains(t, diagnostic.Message, `"id"`, "the diagnostic names the conflicting field")
	assert.Contains(t, diagnostic.Message, "allOf/0", "the diagnostic names the first entry site")
	assert.Contains(t, diagnostic.Message, "allOf/1", "the diagnostic names the second entry site")

	// A diagnostic is not part of the document, so the losing declaration is
	// also kept where a consumer reading the IR will reach it (GitHub #424).
	passedOver, ok := model.Properties[0].Unmodeled["openapi:conflicting-redeclaration"+
		"/components/schemas/Conflictish/allOf/0/properties/id"]
	require.True(t, ok,
		"the discarded type is kept beside the chosen one; got %v", model.Properties[0].Unmodeled)
	assert.Equal(t, ir.ReasonDegradedLowering, passedOver.Reason)
	assert.JSONEq(t, `{"type":"string"}`, string(passedOver.Value),
		"and it is the declaration the first entry wrote, not the one that won")
	assert.Equal(t, jsontext.Pointer("/components/schemas/Conflictish/allOf/0/properties/id"), passedOver.Provenance.Pointer)
}

// TestAllOf_OverlappingPrimitivesAreReportedNotConflicting pins that two
// formats whose kinds share values draw one info at the declaration that loses,
// instead of the unsatisfiable-type warning, keep the later declaration's kind
// and keep the earlier one, in either entry order.
func TestAllOf_OverlappingPrimitivesAreReportedNotConflicting(t *testing.T) {
	t.Parallel()
	const at = "/components/schemas/Overlapish/allOf/0/properties/n"
	for _, order := range [][2]string{{"int32", "uint32"}, {"uint32", "int32"}} {
		t.Run(order[0]+" first", func(t *testing.T) {
			t.Parallel()
			bounds := [2]int{10, 20}
			if order[0] == "uint32" {
				bounds = [2]int{20, 10}
			}
			spec := openapitest.ComponentSpec(fmt.Sprintf(`    Overlapish:
      allOf:
        - type: object
          properties:
            n: {type: integer, format: %s, minimum: %d}
        - type: object
          properties:
            n: {type: integer, format: %s, minimum: %d}
`, order[0], bounds[0], order[1], bounds[1]))
			doc, diags := schema.LowerSpec(t, spec)
			openapitest.RequireNoErrorDiags(t, diags)
			model, ok := doc.Types[componentID("Overlapish")].(*ir.Model)
			require.True(t, ok, "Overlapish should be a model")
			require.Len(t, model.Properties, 1)
			assert.Equal(t, ir.TypeID("type/primitive/"+order[1]), model.Properties[0].Type.Target, "the later declaration's kind stays")

			assert.Empty(t, conflictDiags(diags), "overlapping kinds are not an unsatisfiable type")
			assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, at),
				"overlap", "the overlap is reported at the declaration that lost, as an info")
			var atProperty []ir.Diagnostic
			for _, diagnostic := range diags {
				if diagnostic.Provenance.Pointer == at {
					atProperty = append(atProperty, diagnostic)
				}
			}
			assert.Len(t, atProperty, 1, "exactly one diagnostic at the property; got %v", atProperty)
			assert.Contains(t, model.Properties[0].Unmodeled,
				"openapi:conflicting-redeclaration"+at, "and that declaration is kept")
		})
	}
}

// TestAllOf_EnumPairsAreJudgedByKind pins what an enum side draws at the schema
// level, in either order: an enum over a bare kind it equals or narrows wins
// with no diagnostic; a bare kind that admits one of its members overlaps it,
// which is info; a kind that admits none of them warns, as does another family
// and another enum sharing none of them. A Scalar node of a
// judged kind is judged by member too, and one with no judge refuses nothing.
func TestAllOf_EnumPairsAreJudgedByKind(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, a, b string
		info, warn bool
	}{
		{"enum against uuid", "{type: string, enum: [a]}", "{type: string, format: uuid}", false, true},
		{"enum against int32", "{type: integer, enum: [3000000000]}", "{type: integer, format: int32}", false, true},
		{"enum against a date it admits", `{type: string, enum: ["2024-01-01"]}`, "{type: string, format: date}", true, false},
		{"enum against a uuid scalar", "{type: string, enum: [a]}", "{type: string, format: uuid, contentMediaType: text/plain}", false, true},
		{"enum against a date scalar it admits", `{type: string, enum: ["2024-01-01"]}`, "{type: string, format: date, contentMediaType: text/plain}", true, false},
		{"empty enum against byte", "{type: string, enum: []}", "{type: string, format: byte}", false, true},
		{"enum against byte", "{type: string, enum: [a]}", "{type: string, format: byte}", true, false},
		{"enum against integer", "{type: string, enum: [a]}", "{type: integer}", false, true},
		{"enum against an enum sharing no member", "{type: string, enum: [a]}", "{type: string, enum: [b]}", false, true},
		{"enum against string", "{type: string, enum: [a]}", "{type: string}", false, false},
	}
	for _, testCase := range cases {
		for _, swap := range []bool{false, true} {
			a, b := testCase.a, testCase.b
			if swap {
				a, b = b, a
			}
			t.Run(fmt.Sprintf("%s swapped=%t", testCase.name, swap), func(t *testing.T) {
				t.Parallel()
				_, diags := schema.LowerSpec(t, allOfConflictSpec(a, b))
				openapitest.RequireNoErrorDiags(t, diags)
				assert.Equal(t, testCase.info, openapitest.HasDiagAt(diags, diag.DegradedConstruct, ir.SeverityInfo),
					"the overlap info")
				if testCase.warn {
					assert.Len(t, conflictDiags(diags), 1, "one conflict warning")
					return
				}
				assert.Empty(t, conflictDiags(diags), "no conflict")
			})
		}
	}
}

// TestAllOf_APassedOverRedeclarationIsKeptAsWritten pins what the entry holds
// at the two property shapes that have no schema node of their own to speak of:
// a `$ref` is kept as the `$ref` the position wrote, not as the target it
// names, and a boolean schema — which has no source node to render — is kept as
// its value.
func TestAllOf_APassedOverRedeclarationIsKeptAsWritten(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Str: {type: string}
    Referred:
      allOf:
        - type: object
          properties:
            id: {$ref: '#/components/schemas/Str'}
        - type: object
          properties:
            id: {type: integer}
    Nothing:
      allOf:
        - type: object
          properties:
            id: false
        - type: object
          properties:
            id: {type: integer}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	for _, testCase := range []struct{ model, want string }{
		{"Referred", `{"$ref":"#/components/schemas/Str"}`},
		{"Nothing", `false`},
	} {
		model, ok := doc.Types[componentID(testCase.model)].(*ir.Model)
		require.True(t, ok, "%s should be a model", testCase.model)
		require.Len(t, model.Properties, 1)
		key := "openapi:conflicting-redeclaration/components/schemas/" + testCase.model + "/allOf/0/properties/id"
		passedOver, ok := model.Properties[0].Unmodeled[key]
		require.True(t, ok, "%s keeps its losing declaration; got %v", testCase.model, model.Properties[0].Unmodeled)
		assert.JSONEq(t, testCase.want, string(passedOver.Value))
	}
}

func TestAllOf_ConflictingRedeclaredConstraintDiagnosed(t *testing.T) {
	t.Parallel()
	// Same target type, but the two entries pin a keyword with no order to
	// different values. The chosen declaration is arbitrary source order, so the
	// dropped pattern is surfaced rather than silently discarded.
	spec := openapitest.ComponentSpec(`    Boundish:
      allOf:
        - type: object
          properties:
            code: {type: string, pattern: '^a$'}
        - type: object
          properties:
            code: {type: string, pattern: '^b$'}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model, ok := doc.Types[componentID("Boundish")].(*ir.Model)
	require.True(t, ok, "Boundish should be a model")
	require.Len(t, model.Properties, 1, "code reconciles to one property")
	require.NotNil(t, model.Properties[0].Constraints, "the later declaration's constraints are kept")
	assert.Equal(t, "^b$", model.Properties[0].Constraints.Pattern,
		"the later declaration in source order wins the constraint")

	conflicts := conflictDiags(diags)
	require.Len(t, conflicts, 1, "the incompatible constraint redeclaration is diagnosed exactly once")
	diagnostic := conflicts[0]
	assert.Equal(t, ir.SeverityWarning, diagnostic.Severity)
	assert.Contains(t, diagnostic.Message, `"code"`, "the diagnostic names the conflicting field")
	assert.Contains(t, diagnostic.Message, "allOf/0")
	assert.Contains(t, diagnostic.Message, "allOf/1")
}

func TestAllOf_CompatibleRedeclarationReportsNothing(t *testing.T) {
	t.Parallel()
	// The reconcilable case: identical target type, the second entry only adds
	// `required`. This must report nothing — a redeclaration is not by itself a
	// conflict, only an incompatible one is.
	spec := openapitest.ComponentSpec(`    Compatish:
      allOf:
        - type: object
          properties:
            id: {type: integer}
        - type: object
          required: [id]
          properties:
            id: {type: integer}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model, ok := doc.Types[componentID("Compatish")].(*ir.Model)
	require.True(t, ok, "Compatish should be a model")
	require.Len(t, model.Properties, 1, "id reconciles to one property")
	assert.True(t, model.Properties[0].Required, "required from the second entry is OR-ed in")

	assert.Empty(t, conflictDiags(diags),
		"a compatible redeclaration is not a conflict")
}

func TestAllOf_PropertyAlongsideAllOfReconciles(t *testing.T) {
	t.Parallel()
	// A property declared directly on the allOf schema redeclares a field an inline
	// entry already contributed; the sibling and the entry declaration reconcile
	// into one property instead of colliding on the wire.
	spec := openapitest.ComponentSpec(`    Mixish:
      required: [id]
      properties:
        id: {type: integer}
      allOf:
        - type: object
          properties:
            id: {type: integer, description: the identifier}
            name: {type: string}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model, ok := doc.Types[componentID("Mixish")].(*ir.Model)
	require.True(t, ok, "Mixish should be a model")
	require.Len(t, model.Properties, 2, "id (entry + sibling) reconciles to one; name stays its own")

	var id ir.Property
	for _, property := range model.Properties {
		if property.WireName == "id" {
			id = property
		}
	}
	assert.True(t, id.Required, "required alongside allOf => required on the reconciled property")
	assert.Equal(t, "the identifier", id.Docs.Description,
		"detail from the entry declaration survives reconciliation with the sibling property")
}

// TestAllOf_ReconcileAccumulatesRicherDetailForAnUnknownFormat is
// TestAllOf_ReconcileAccumulatesRicherDetailWhateverTheOrder with a format that
// hoists, in the richer entry.
func TestAllOf_ReconcileAccumulatesRicherDetailForAnUnknownFormat(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Tokenish:
      allOf:
        - type: object
          properties:
            token: {type: string}
        - type: object
          required: [token]
          properties:
            token:
              type: string
              format: hex-token
              description: the access token
              default: none
              minLength: 1
              deprecated: true
              examples: [abc]
              xml: {name: tok}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model, ok := doc.Types[componentID("Tokenish")].(*ir.Model)
	require.True(t, ok, "Tokenish should be a model")
	require.Len(t, model.Properties, 1, "token reconciles to a single property")

	tok := model.Properties[0]
	assert.Equal(t, ir.KindScalar, doc.Types[tok.Type.Target].Kind(), "the format's scalar types the field")
	assert.True(t, tok.Required)
	sc, ok := doc.Types[tok.Type.Target].(*ir.Scalar)
	require.True(t, ok)
	assert.Equal(t, "the access token", sc.Docs.Description, "the description stays on the scalar that wrote it")
	assert.NotNil(t, sc.Deprecation, "so does the deprecation")
	assert.Len(t, sc.Examples, 1, "and the examples")
	require.NotNil(t, tok.Default)
	assert.Nil(t, tok.Constraints, "the field leaves its bound to the scalar it names")
	require.NotNil(t, sc.Constraints)
	require.NotNil(t, sc.Constraints.MinLength)
	assert.Equal(t, int64(1), *sc.Constraints.MinLength)
	require.NotNil(t, sc.XML)
	assert.Empty(t, tok.Unmodeled)
}

// TestObject_MapRedeclaredAsAModelIsNoConflict pins that an allOf entry
// declaring a property as a map and another declaring it as a model is no
// conflicting redeclaration: both are objects, and one instance can satisfy
// both. Comparing node kinds alone reported it, and only in the order where
// the model was built first, so the spec runs in both orders.
func TestObject_MapRedeclaredAsAModelIsNoConflict(t *testing.T) {
	t.Parallel()
	const (
		a      = "    A: {type: object, properties: {b: {$ref: '#/components/schemas/B'}}}\n"
		b      = "    B:\n      allOf:\n        - properties: {m: {type: object, additionalProperties: {type: string}}}\n        - properties: {m: {$ref: '#/components/schemas/A'}}\n"
		inline = "    C:\n      allOf:\n        - properties: {meta: {type: object, additionalProperties: {type: string}}}\n        - properties: {meta: {type: object, properties: {a: {type: string}}}}\n"
	)
	for _, src := range []string{a + b + inline, inline + b + a} {
		_, diags := parseFull(t, openapitest.ComponentSpec(src))
		openapitest.RequireNoErrorDiags(t, diags)
		assert.Empty(t, conflictDiags(diags), "a map and a model can describe one object")
	}
}

func TestAllOf_UntypedRedeclarationDoesNotConflict(t *testing.T) {
	t.Parallel()
	// One entry leaves the field schemaless (the top type), the other types it.
	// `any` intersects with everything under allOf, so this is a narrowing, not a
	// contradiction — it must not be reported.
	spec := openapitest.ComponentSpec(`    Anyish:
      allOf:
        - type: object
          properties:
            id: {description: the identifier}
        - type: object
          properties:
            id: {type: integer}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model, ok := typeByName(doc, "Anyish").(*ir.Model)
	require.True(t, ok, "Anyish should be a model")
	require.Len(t, model.Properties, 1, "id reconciles to one property")
	assert.Empty(t, conflictDiags(diags),
		"the schemaless top type never conflicts with a sibling redeclaration")
}

func TestAllOf_EquivalentNumericBoundsDoNotConflict(t *testing.T) {
	t.Parallel()
	// The same bound spelled two ways (10 and 10.0) denotes one value, so it must
	// compare equal by magnitude and report nothing.
	spec := openapitest.ComponentSpec(`    Boundish:
      allOf:
        - type: object
          properties:
            n: {type: number, minimum: 10}
        - type: object
          properties:
            n: {type: number, minimum: 10.0}
`)
	_, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Empty(t, conflictDiags(diags),
		"10 and 10.0 are the same numeric bound, not a conflict")
}

func TestAllOf_ScalarVersusObjectRedeclarationConflicts(t *testing.T) {
	t.Parallel()
	// A scalar in one entry and a structural type in the other cannot both hold.
	spec := openapitest.ComponentSpec(`    Mixed:
      allOf:
        - type: object
          properties:
            f: {type: string}
        - type: object
          properties:
            f:
              type: object
              properties:
                x: {type: string}
`)
	_, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	conflicts := conflictDiags(diags)
	require.Len(t, conflicts, 1, "a scalar against an object is diagnosed once")
	assert.Contains(t, conflicts[0].Message, `"f"`)
}

func TestAllOf_DistinctInlineObjectsDoNotConflict(t *testing.T) {
	t.Parallel()
	// Two entries redeclare the field as distinct inline objects. Each hoists its
	// own model at its own pointer, so the targets differ — but two objects of the
	// same kind are not provably contradictory, and conflict detection never
	// guesses.
	spec := openapitest.ComponentSpec(`    Objish:
      allOf:
        - type: object
          properties:
            f:
              type: object
              properties:
                x: {type: string}
        - type: object
          properties:
            f:
              type: object
              properties:
                x: {type: string}
`)
	_, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Empty(t, conflictDiags(diags),
		"two distinct inline objects for one field are not a provable conflict")
}

func TestAllOf_ConstraintAndFormatConflictsDiagnosed(t *testing.T) {
	t.Parallel()
	// Each way a redeclaration can contradict across entries: a differing
	// minimum, exclusiveMinimum, pattern or multipleOf, a bound and a multipleOf
	// that differ past the magnitude a rational will build, and two
	// format-derived primitives (uuid vs date-time).
	// Each keeps the first declaration but surfaces exactly one conflict naming
	// the field, both entry sites, and — for the constraint cases — the
	// offending keyword with both of its conflicting values, so the author
	// never has to diff both entries by hand.
	cases := []struct {
		name, a, b, wantDetail string
	}{
		{
			name:       "pattern",
			a:          "{type: string, pattern: '^a$'}",
			b:          "{type: string, pattern: '^b$'}",
			wantDetail: `conflicting pattern ("^b$" and "^a$")`,
		},
		{
			name: "uuid vs date-time",
			a:    "{type: string, format: uuid}",
			b:    "{type: string, format: date-time}",
			// A type conflict, not a constraint one — checked via the
			// type-conflict message shape in TestAllOf_TypeConflictMessageNamesBothTypes.
			wantDetail: "incompatible types",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			_, diags := schema.LowerSpec(t, allOfConflictSpec(testCase.a, testCase.b))
			openapitest.RequireNoErrorDiags(t, diags)
			conflicts := conflictDiags(diags)
			require.Len(t, conflicts, 1, "%s is diagnosed exactly once", testCase.name)
			assert.Contains(t, conflicts[0].Message, `"v"`, "the diagnostic names the field")
			assert.Contains(t, conflicts[0].Message, "allOf/0", "names the first entry site")
			assert.Contains(t, conflicts[0].Message, "allOf/1", "names the second entry site")
			assert.Contains(t, conflicts[0].Message, testCase.wantDetail,
				"%s: the diagnostic names what actually differs", testCase.name)
		})
	}
}

func TestAllOf_CompatibleConstraintRedeclarationsReportNothing(t *testing.T) {
	t.Parallel()
	// The false-positive guards for the constraint path: a keyword present on
	// only one entry (both entries still carry constraints) is intersected,
	// not a conflict — and the merge must genuinely carry both keywords
	// forward on the reconciled property, not just stay quiet about the one it
	// used to drop; one magnitude spelled two ways is one value, whether or not
	// it is one a rational will build; and an unknown-format scalar narrows the
	// plain type it is based on, so it wins with nothing to report.
	cases := []struct {
		name         string
		a, b         string
		assertMerged func(t *testing.T, constraints *ir.Constraints)
	}{
		{
			name: "one-sided keywords",
			a:    "{type: string, maxLength: 10}",
			b:    "{type: string, minLength: 2}",
			assertMerged: func(t *testing.T, constraints *ir.Constraints) {
				t.Helper()
				require.NotNil(t, constraints)
				require.NotNil(t, constraints.MaxLength, "the first entry's maxLength is kept")
				require.NotNil(t, constraints.MinLength, "the second entry's minLength is adopted, not dropped")
				assert.Equal(t, int64(10), *constraints.MaxLength)
				assert.Equal(t, int64(2), *constraints.MinLength)
			},
		},
		{
			name: "one-sided pattern",
			a:    "{type: string, maxLength: 10}",
			b:    "{type: string, pattern: '^a'}",
			assertMerged: func(t *testing.T, constraints *ir.Constraints) {
				t.Helper()
				require.NotNil(t, constraints)
				require.NotNil(t, constraints.MaxLength, "the first entry's maxLength is kept")
				assert.Equal(t, int64(10), *constraints.MaxLength)
				assert.Equal(t, "^a", constraints.Pattern, "the second entry's pattern is adopted, not dropped")
			},
		},
		{
			// minimum and exclusiveMinimum are two keywords, so an entry
			// declaring one and an entry declaring the other intersect to a
			// field carrying both — not to whichever the merge picked.
			name: "minimum and exclusiveMinimum adopted side by side",
			a:    "{type: number, minimum: 1}",
			b:    "{type: number, exclusiveMinimum: 5}",
			assertMerged: func(t *testing.T, constraints *ir.Constraints) {
				t.Helper()
				require.NotNil(t, constraints)
				require.NotNil(t, constraints.Min, "the first entry's minimum stays")
				assert.Equal(t, "1", constraints.Min.String())
				require.NotNil(t, constraints.ExclusiveMin, "the second entry's exclusiveMinimum is adopted beside it")
				assert.Equal(t, "5", constraints.ExclusiveMin.String())
			},
		},
		{name: "equivalent multipleOf", a: "{type: number, multipleOf: 2}", b: "{type: number, multipleOf: 2.0}"},
		// Both DecimalLiteral keywords at a magnitude math/big will not build as a
		// rational. The value is the same on either entry, so there is nothing
		// to report; a comparison that gave up on the magnitude instead would
		// call one value two and fail a --fail-on warning build.
		{
			name: "equal minimum too large for a rational",
			a:    "{type: number, minimum: 1e1000001}",
			b:    "{type: number, minimum: 10e1000000}",
		},
		{
			name: "equal multipleOf too large for a rational",
			a:    "{type: number, multipleOf: 1e1000001}",
			b:    "{type: number, multipleOf: 10e1000000}",
		},
		{name: "custom format over base", a: "{type: string, format: weird}", b: "{type: string}"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, allOfConflictSpec(testCase.a, testCase.b))
			assert.Empty(t, diags, "%s draws no diagnostic", testCase.name)
			if testCase.assertMerged == nil {
				return
			}
			model, ok := typeByName(doc, "T").(*ir.Model)
			require.True(t, ok, "T should be a model")
			require.Len(t, model.Properties, 1, "v reconciles to one property")
			testCase.assertMerged(t, model.Properties[0].Constraints)
		})
	}
}

func TestAllOf_OpaqueScalarVsPrimitiveNoConflict(t *testing.T) {
	t.Parallel()
	// An opaque scalar (format without a base type) is unknown, not structural,
	// so it's not provably incompatible with a primitive. The "never guess"
	// principle means we don't flag this as a conflict.
	spec := openapitest.ComponentSpec(`    OpaqueTest:
      allOf:
        - type: object
          properties:
            id: {type: string}
        - type: object
          properties:
            id: {format: custom}
`)
	_, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Empty(t, conflictDiags(diags),
		"opaque scalar vs primitive is not flagged as a conflict")
}

func TestAllOf_ThreeWayRedeclarationProducesTwoDiagnostics(t *testing.T) {
	t.Parallel()
	// Three entries typing one field differently fold as one set: the first
	// declaration wins, and each other is reported against it, so two
	// diagnostics, though all three pairs are incompatible.
	spec := openapitest.ComponentSpec(`    ThreeWay:
      allOf:
        - type: object
          properties:
            id: {type: string}
        - type: object
          properties:
            id: {type: integer}
        - type: object
          properties:
            id: {type: boolean}
`)
	_, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	conflicts := conflictDiags(diags)
	require.Len(t, conflicts, 2, "three-way redeclaration produces two diagnostics")
}

func TestAllOf_ThreeWayCompatibleRedeclarationReportsNothing(t *testing.T) {
	t.Parallel()
	// When three allOf entries declare the same field with compatible types
	// (all the same), no conflict is reported.
	spec := openapitest.ComponentSpec(`    ThreeWayCompat:
      allOf:
        - type: object
          properties:
            id: {type: string}
        - type: object
          properties:
            id: {type: string}
        - type: object
          properties:
            id: {type: string}
`)
	_, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Empty(t, conflictDiags(diags),
		"three-way compatible redeclaration reports nothing")
}

func TestAllOf_SatisfiableNarrowingsReportNothing(t *testing.T) {
	t.Parallel()
	// Each case narrows a base type to a stricter but satisfiable shape under
	// allOf intersection (enum of the base's own primitive, const pinning a
	// legal value, a union narrowed to one of its own members) — none is a
	// provable contradiction, so a bare scalar sibling against any of these must
	// not be flagged.
	cases := []struct {
		name, a, b string
	}{
		{"enum narrows base type", "{type: string}", "{type: string, enum: [active, inactive]}"},
		{"const narrows base type", "{type: string}", "{type: string, const: dog}"},
		{"union narrowed to one member", "{type: [string, integer]}", "{type: string}"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			_, diags := schema.LowerSpec(t, allOfConflictSpec(testCase.a, testCase.b))
			openapitest.RequireNoErrorDiags(t, diags)
			assert.Empty(t, conflictDiags(diags), "%s must not be reported as a conflict", testCase.name)
		})
	}
}

func TestAllOf_EnumVersusIncompatibleTypeStillConflicts(t *testing.T) {
	t.Parallel()
	// Guard against over-correcting the enum false-positive fix: an enum whose
	// declared ValueType is string still provably conflicts with an
	// incompatible primitive (integer).
	_, diags := schema.LowerSpec(t, allOfConflictSpec(
		"{type: string, enum: [active, inactive]}", "{type: integer}"))
	openapitest.RequireNoErrorDiags(t, diags)
	conflicts := conflictDiags(diags)
	require.Len(t, conflicts, 1, "enum of strings vs integer is still a provable conflict")
	assert.Contains(t, conflicts[0].Message, `"v"`, "the diagnostic names the conflicting field")
}

func TestAllOf_TypeConflictMessageNamesBothTypes(t *testing.T) {
	t.Parallel()
	// The type-conflict diagnostic must say what actually differs, not just
	// that something did: the two conflicting types as the author wrote them,
	// each beside the place writing it, so the author can see at a glance what
	// disagreed without cross-referencing the spec, and no type ID, which the
	// author never wrote.
	_, diags := schema.LowerSpec(t, allOfConflictSpec("{type: string}", "{type: integer}"))
	openapitest.RequireNoErrorDiags(t, diags)
	conflicts := conflictDiags(diags)
	require.Len(t, conflicts, 1)
	assert.Contains(t, conflicts[0].Message, "/components/schemas/T/allOf/1/properties/v and /components/schemas/T/allOf/0/properties/v "+
		"disagree: incompatible types integer and string; chose what /components/schemas/T/allOf/1/properties/v says", "names each entry's type, the chosen one's first")
	assert.NotContains(t, conflicts[0].Message, "type/", "names no type ID")
}

func TestAllOf_PropertyAlongsideAllOfConflictMessageIsAccurate(t *testing.T) {
	t.Parallel()
	// A property declared directly on the schema alongside allOf redeclares a
	// field the inline entry also declares. The co-declared property is read
	// after the allOf, as a schema's own properties are, so it wins the tie and
	// the entry is reported, and the message must not claim "allOf entries
	// redeclare" — it must read correctly for a co-declared sibling property
	// too (merge.ModelPropertyDeclarations's MergeProperty folds both cases the
	// same way).
	spec := openapitest.ComponentSpec(`    Along:
      type: object
      properties:
        id: {type: string}
      allOf:
        - type: object
          properties:
            id: {type: integer}
`)
	_, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	conflicts := conflictDiags(diags)
	require.Len(t, conflicts, 1, "the co-declared property conflict is diagnosed once")
	diagnostic := conflicts[0]
	assert.Contains(t, diagnostic.Message, `"id"`, "the diagnostic names the conflicting field")
	assert.NotContains(t, diagnostic.Message, "allOf entries",
		"the redeclaration site is a co-declared property, not an allOf entry")
	assert.Equal(t, jsontext.Pointer("/components/schemas/Along/allOf/0/properties/id"), diagnostic.Provenance.Pointer,
		"the diagnostic sits at the entry the co-declared property overrides")
	assert.Contains(t, diagnostic.Message, "/components/schemas/Along/properties/id", "and names the property kept")
}

// redeclaredModelsSpec declares Meeting, then T and U, which compose it with an
// inline object in each order.
const redeclaredModelsSpec = `    Meeting:
      type: object
      properties:
        id: {type: string}
    T:
      allOf:
        - {type: object, properties: {data: {$ref: '#/components/schemas/Meeting'}}}
        - {type: object, properties: {data: {type: object, properties: {ai: {type: string}}}}}
    U:
      allOf:
        - {type: object, properties: {data: {type: object, properties: {ai: {type: string}}}}}
        - {type: object, properties: {data: {$ref: '#/components/schemas/Meeting'}}}
`

// composedField returns the model the field wire of the component name composes
// to, and asserts its ID is the fold's key, <component>/allOf/properties/<wire>,
// in the composed space, and that it is anonymous and points back at that key.
func composedField(t *testing.T, doc *ir.Document, name, wire string) *ir.Model {
	t.Helper()
	property := propertyOf(t, doc, name, wire)
	field := "/components/schemas/" + name + "/allOf/properties/" + wire
	want := ir.TypeID("type/composed" + field)
	require.Equal(t, want, property.Type.Target)
	model, ok := doc.Types[want].(*ir.Model)
	require.True(t, ok, "%s should hold a registered model", want)
	assert.Equal(t, field, string(model.Provenance.Pointer), "it points back at the declaration")
	assert.True(t, model.Anonymous)
	return model
}

// TestAllOf_AFieldRedeclaredAsTwoModelsComposesThem pins GitHub #1085 in both
// entry orders: the field names one minted model holding both declarations, so
// neither the component's properties nor the inline object's are lost, and the
// entry order decides nothing but the order inline nodes are named in. The
// component stays the Base as the sole $ref does in a written allOf, and each
// declaration keeps the node its own pointer denotes.
func TestAllOf_AFieldRedeclaredAsTwoModelsComposesThem(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(redeclaredModelsSpec))
	assert.Empty(t, diags, "nothing is lost, so nothing is reported")

	for _, testCase := range []struct {
		name, inline string
	}{
		{"T", "type/anonymous/components/schemas/T/allOf/1/properties/data"},
		{"U", "type/anonymous/components/schemas/U/allOf/0/properties/data"},
	} {
		model := composedField(t, doc, testCase.name, "data")
		require.NotNil(t, model.Base, testCase.name)
		assert.Equal(t, componentID("Meeting"), model.Base.Target, testCase.name)
		require.Len(t, model.Mixins, 1, testCase.name)
		assert.Equal(t, ir.TypeID(testCase.inline), model.Mixins[0].Target, testCase.name)
		assert.Empty(t, model.Properties, "%s: the composition stays in source form", testCase.name)
		assert.Empty(t, propertyOf(t, doc, testCase.name, "data").Unmodeled, "%s: nothing is kept", testCase.name)

		inline, ok := doc.Types[ir.TypeID(testCase.inline)].(*ir.Model)
		require.True(t, ok, testCase.name)
		require.Len(t, inline.Properties, 1, testCase.name)
		assert.Equal(t, "ai", inline.Properties[0].WireName, testCase.name)
	}
}

// TestAllOf_AComposedFieldKeepsADiscriminatedBase pins the Base a minted model
// takes as a written allOf would: among several $ref declarations, the one
// carrying a discriminator, wherever it is written.
func TestAllOf_AComposedFieldKeepsADiscriminatedBase(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    Plain:
      type: object
      properties:
        note: {type: string}
    Pet:
      type: object
      required: [kind]
      properties:
        kind: {type: string}
      discriminator: {propertyName: kind}
    Owner:
      allOf:
        - {type: object, properties: {pet: {$ref: '#/components/schemas/Plain'}}}
        - {type: object, properties: {pet: {$ref: '#/components/schemas/Pet'}}}
`))
	assert.Empty(t, diags)
	model := composedField(t, doc, "Owner", "pet")
	require.NotNil(t, model.Base)
	assert.Equal(t, componentID("Pet"), model.Base.Target)
	require.Len(t, model.Mixins, 1)
	assert.Equal(t, componentID("Plain"), model.Mixins[0].Target)
}

// TestAllOf_AComposedFieldChoosesTheBaseAWrittenAllOfDoes pins a field declared
// as Plain and as a member of a hierarchy whose discriminator a union holds: one
// beside a union on its allOf entry, or an ancestor's beside its oneOf.
// The minted model's Base is the one a written allOf of the two chooses, in
// either declaration order.
func TestAllOf_AComposedFieldChoosesTheBaseAWrittenAllOfDoes(t *testing.T) {
	t.Parallel()
	ref := func(name string) string { return "{$ref: '#/components/schemas/" + name + "'}" }
	field := func(name string) string {
		return "{type: object, properties: {f: " + ref(name) + "}}"
	}
	for _, doc := range discriminatedOrders(t, "3.1.0", `    Refund:
      discriminator: {propertyName: method}
      allOf:
        - {type: object, properties: {reason: {type: string}}}
        - oneOf: [`+ref("Card")+`, `+ref("Bank")+`]
    Under: {allOf: [`+ref("Tagged")+`, {type: object, properties: {u: {type: string}}}]}
`, `    Tagged:
      oneOf: [`+ref("Card")+`, `+ref("Bank")+`]
      discriminator: {propertyName: method}
    Card: {type: object, required: [method], properties: {method: {type: string}, last4: {type: string}}}
    Bank: {type: object, required: [method], properties: {method: {type: string}, iban: {type: string}}}
    Plain: {type: object, properties: {note: {type: string}}}
    WrittenRefund: {allOf: [`+ref("Plain")+`, `+ref("Refund")+`]}
    WrittenUnder: {allOf: [`+ref("Plain")+`, `+ref("Under")+`]}
    FieldRefund: {allOf: [`+field("Plain")+`, `+field("Refund")+`]}
    FieldUnder: {allOf: [`+field("Plain")+`, `+field("Under")+`]}
`) {
		for written, declared := range map[string]string{"WrittenRefund": "FieldRefund", "WrittenUnder": "FieldUnder"} {
			model, ok := typeByName(doc, written).(*ir.Model)
			require.True(t, ok, written)
			require.NotNil(t, model.Base, written)
			irModel := composedField(t, doc, declared, "f")
			require.NotNil(t, irModel.Base, declared)
			assert.Equal(t, model.Base.Target, irModel.Base.Target, declared)
			assert.Equal(t, model.Mixins, irModel.Mixins, declared)
		}
	}
}

// TestAllOf_EveryDistributedVariantSharesOneComposedField pins the mint across
// variants. A distributed union's variants each fold the body's declarations,
// and each keeps the field's one PropertyID, so each names the one node.
func TestAllOf_EveryDistributedVariantSharesOneComposedField(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    A:
      type: object
      properties:
        a: {type: string}
    B:
      type: object
      properties:
        b: {type: string}
    C:
      type: object
      properties:
        c: {type: string}
    D:
      type: object
      properties:
        d: {type: string}
    S:
      allOf:
        - {type: object, properties: {data: {$ref: '#/components/schemas/A'}}}
        - {type: object, properties: {data: {$ref: '#/components/schemas/B'}}}
      oneOf:
        - {$ref: '#/components/schemas/C'}
        - {$ref: '#/components/schemas/D'}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	const shared = ir.TypeID("type/composed/components/schemas/S/allOf/properties/data")
	for _, variant := range []ir.TypeID{
		"type/composed/components/schemas/S/oneOf/0",
		"type/composed/components/schemas/S/oneOf/1",
	} {
		model, ok := doc.Types[variant].(*ir.Model)
		require.True(t, ok, variant)
		require.Len(t, model.Properties, 1, variant)
		assert.Equal(t, shared, model.Properties[0].Type.Target, variant)
	}
	body, ok := doc.Types[shared].(*ir.Model)
	require.True(t, ok)
	assert.Nil(t, body.Base)
	require.Len(t, body.Mixins, 2)
	assert.Equal(t, componentID("A"), body.Mixins[0].Target)
	assert.Equal(t, componentID("B"), body.Mixins[1].Target)
}

// TestAllOf_AnAliasIsJudgedAsTheTypeItNames pins the judgment through an alias
// component, in either order: an alias of a model composes as that model does,
// and against a kind it is the conflict that model would be.
func TestAllOf_AnAliasIsJudgedAsTheTypeItNames(t *testing.T) {
	t.Parallel()
	alias, other, kind := "{$ref: '#/components/schemas/Z'}", "{$ref: '#/components/schemas/B'}", "{type: string}"
	for _, testCase := range []struct {
		first, second string
		mixins        []ir.TypeID // nil where the pair conflicts
	}{
		{first: alias, second: other, mixins: []ir.TypeID{componentID("Z"), componentID("B")}},
		{first: other, second: alias, mixins: []ir.TypeID{componentID("B"), componentID("Z")}},
		{first: alias, second: kind},
		{first: kind, second: alias},
	} {
		doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(fmt.Sprintf(`    A:
      type: object
      properties:
        a: {type: string}
    B:
      type: object
      properties:
        b: {type: string}
    Z:
      $ref: '#/components/schemas/A'
    T:
      allOf:
        - {type: object, properties: {v: %s}}
        - {type: object, properties: {v: %s}}
`, testCase.first, testCase.second)))
		openapitest.RequireNoErrorDiags(t, diags)
		name := testCase.first + " then " + testCase.second
		if testCase.mixins == nil {
			assert.Len(t, conflictDiags(diags), 1, name)
			continue
		}
		assert.Empty(t, diags, name)
		model := composedField(t, doc, "T", "v")
		require.Len(t, model.Mixins, 2, name)
		assert.Equal(t, testCase.mixins, []ir.TypeID{model.Mixins[0].Target, model.Mixins[1].Target}, name)
	}
}

// TestAllOf_ATypeHoldingAnotherTakesTheField pins that a field composes only what
// no other declaration holds, in either order: a model and an alias of it, a
// model and what composes it, a model and a bare object, and a bare object and
// an alias of it each name one type, which is the narrower, with nothing kept
// and nothing reported. Two aliases of one model adding docs alone, and two
// bare objects declared apart, are one type, the one written first, the
// declaration naming the other kept and reported.
func TestAllOf_ATypeHoldingAnotherTakesTheField(t *testing.T) {
	t.Parallel()
	const spec = `    A:
      type: object
      properties:
        a: {type: string}
    Z:
      $ref: '#/components/schemas/A'
      description: an alias
    Y:
      $ref: '#/components/schemas/A'
      description: another alias
    D:
      allOf:
        - {$ref: '#/components/schemas/A'}
        - {type: object, properties: {d: {type: string}}}
    Bare:
      type: object
    Twin:
      type: object
    MinTwo:
      $ref: '#/components/schemas/Bare'
      minProperties: 2
    T:
      allOf:
        - {type: object, properties: {v: %s}}
        - {type: object, properties: {v: %s}}
`
	ref := func(name string) string { return "{$ref: '#/components/schemas/" + name + "'}" }
	for _, testCase := range []struct {
		name, a, b string
		want       ir.TypeID
	}{
		{"a model and its alias", ref("A"), ref("Z"), componentID("Z")},
		{"a model and what composes it", ref("A"), ref("D"), componentID("D")},
		{"a model and a bare object", ref("A"), "{type: object}", componentID("A")},
		{"a bare object and its alias", ref("Bare"), ref("MinTwo"), componentID("MinTwo")},
	} {
		for _, order := range [][2]string{{testCase.a, testCase.b}, {testCase.b, testCase.a}} {
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(fmt.Sprintf(spec, order[0], order[1])))
			openapitest.RequireNoErrorDiags(t, diags)
			assert.Empty(t, diags, testCase.name)
			property := propertyOf(t, doc, "T", "v")
			assert.Empty(t, property.Unmodeled, testCase.name)
			assert.Equal(t, testCase.want, property.Type.Target, testCase.name)
		}
	}

	// Z and Y, aliases of A adding a description alone, admit what A does, so
	// they are one type, the one written first, and Z's declaration is kept:
	// one info that the two are annotated apart, and one that each lends the
	// field its own description, the later's taken, the other kept
	// (docs/compilers/openapi.md#ref-use-site).
	for _, pair := range [][2]string{{"Z", "Y"}, {"Y", "Z"}} {
		doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(fmt.Sprintf(spec, ref(pair[0]), ref(pair[1]))))
		openapitest.RequireNoErrorDiags(t, diags)
		property := propertyOf(t, doc, "T", "v")
		assert.Equal(t, componentID("Y"), property.Type.Target, "%v", pair)
		at := slices.Index(pair[:], "Z")
		assert.Contains(t, property.Unmodeled, fmt.Sprintf("openapi:conflicting-redeclaration/components/schemas/T/allOf/%d/properties/v", at),
			"%v: the declaration naming Z is kept", pair)
		require.Len(t, diags, 2, "%v", pair)
		for _, diagnostic := range diags {
			assert.Equal(t, diag.DegradedConstruct, diagnostic.Code, "%v", pair)
		}
	}

	for _, pair := range [][2]string{{"Bare", "Twin"}, {"Twin", "Bare"}} {
		doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(fmt.Sprintf(spec, ref(pair[0]), ref(pair[1]))))
		openapitest.RequireNoErrorDiags(t, diags)
		property := propertyOf(t, doc, "T", "v")
		assert.Equal(t, componentID("Bare"), property.Type.Target, "%v: the least", pair)
		require.Len(t, diags, 1, "%v", pair)
		assert.Equal(t, diag.DegradedConstruct, diags[0].Code, "%v", pair)
		assert.Len(t, property.Unmodeled, 1, "%v: the declaration naming Twin is kept", pair)
	}
}

// TestAllOf_AnObjectSayingMoreThanItsTypeComposes pins what keeps a declaration
// from being taken for a bare object. A type the chosen declaration composes
// stays reachable through it, and a bare object it narrows does not, so a
// declaration saying anything else, or an alias that may, composes with a model
// in either order, and the composition reaches what it says.
func TestAllOf_AnObjectSayingMoreThanItsTypeComposes(t *testing.T) {
	t.Parallel()
	const spec = `    A:
      type: object
      properties:
        a: {type: string}
    Bare:
      type: object
    MinTwo:
      $ref: '#/components/schemas/Bare'
      minProperties: 2
    T:
      allOf:
        - {type: object, properties: {v: %s}}
        - {type: object, properties: {v: %s}}
`
	model := "{$ref: '#/components/schemas/A'}"
	inline := func(entry int) ir.TypeID {
		return ir.TypeID(fmt.Sprintf("type/anonymous/components/schemas/T/allOf/%d/properties/v", entry))
	}
	for _, testCase := range []struct {
		name, decl string
		says       func(entry int) ir.TypeID
	}{
		{"a constrained alias", "{$ref: '#/components/schemas/MinTwo'}", func(int) ir.TypeID { return componentID("MinTwo") }},
		{"a title", "{type: object, title: Held}", inline},
		{"a description", "{type: object, description: Held}", inline},
		{"a deprecation", "{type: object, deprecated: true}", inline},
		{"a redaction", "{type: object, format: password}", inline},
		{"an XML name", "{type: object, xml: {name: held}}", inline},
		{"an example", "{type: object, example: {a: held}}", inline},
	} {
		for entry, order := range [][2]string{{testCase.decl, model}, {model, testCase.decl}} {
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(fmt.Sprintf(spec, order[0], order[1])))
			openapitest.RequireNoErrorDiags(t, diags)
			assert.Empty(t, diags, testCase.name)
			assert.Empty(t, propertyOf(t, doc, "T", "v").Unmodeled, testCase.name)
			model := composedField(t, doc, "T", "v")
			parts := model.Mixins
			if model.Base != nil {
				parts = append(slices.Clip(parts), *model.Base)
			}
			assert.ElementsMatch(t, []ir.TypeRef{{Target: componentID("A")}, {Target: testCase.says(entry)}}, parts, testCase.name)
		}
	}
}

// TestAllOf_RelatedStructuresAreNotCalledAConflict pins the warning to pairs
// that cannot both hold (GitHub #899). `["a"]` satisfies a list and a tuple, and
// a `const` object may be a value of a model, so each draws an info saying the
// merge does not compare them, in either order.
func TestAllOf_RelatedStructuresAreNotCalledAConflict(t *testing.T) {
	t.Parallel()
	list := "{type: array, items: {type: string}}"
	tuple := "{type: array, prefixItems: [{type: string}]}"
	model := "{$ref: '#/components/schemas/A'}"
	object := "{const: {a: x}}"
	for _, testCase := range []struct{ name, a, b string }{
		{"a list, then a tuple", list, tuple},
		{"a tuple, then a list", tuple, list},
		{"a model, then a const object", model, object},
		{"a const object, then a model", object, model},
	} {
		spec := openapitest.ComponentSpec(fmt.Sprintf(`    A:
      type: object
      properties:
        a: {type: string}
    B:
      type: object
      properties:
        b: {type: string}
    T:
      allOf:
        - {type: object, properties: {v: %s}}
        - {type: object, properties: {v: %s}}
`, testCase.a, testCase.b))
		doc, diags := schema.LowerSpec(t, spec)
		openapitest.RequireNoErrorDiags(t, diags)
		assert.Empty(t, conflictDiags(diags), testCase.name)
		merged := withCode(diags, diag.DegradedConstruct)
		require.Len(t, merged, 1, testCase.name)
		assert.Contains(t, merged[0].Message, "that the merge does not compare", testCase.name)
		assert.Contains(t, propertyOf(t, doc, "T", "v").Unmodeled,
			"openapi:conflicting-redeclaration/components/schemas/T/allOf/0/properties/v", testCase.name)
	}
}

// TestAllOf_RedeclarationsUnderAnotherBaseStayApart holds two declarations of
// a field written alike but read against two bases, an $id at one naming
// another URI, to two declarations: `n.json` names A at the first and B at the
// second, so the second's `not` is kept and reported rather than folded into
// the first's, whether it lands on the field or on a hoisted enum.
func TestAllOf_RedeclarationsUnderAnotherBaseStayApart(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]string{
		"OnTheField":     "{type: string, not: {$ref: 'n.json'}}",
		"OnAHoistedEnum": "{type: string, enum: [ab, abcdef], not: {$ref: 'n.json'}}",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    A: {$id: 'https://ex.test/a/n.json', type: string, maxLength: 1}
    B: {$id: 'https://ex.test/b/n.json', type: string, minLength: 5}
    S:
      $id: 'https://ex.test/b/s.json'
      allOf:
        - {$id: 'https://ex.test/a/c.json', type: object, properties: {x: `+x+`}}
        - {type: object, properties: {x: `+x+`}}
`))
			openapitest.RequireNoErrorDiags(t, diags)
			model, ok := typeByName(doc, "S").(*ir.Model)
			require.True(t, ok)
			property, ok := openapitest.PropertiesByWire(model.Properties)["x"]
			require.True(t, ok)
			assert.Contains(t, property.Unmodeled, "openapi:conflicting-redeclaration/components/schemas/S/allOf/0/properties/x",
				"the earlier declaration is kept")
			assert.True(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/S/allOf/0/properties/x"),
				"%+v", diags)
		})
	}
}

// TestAllOf_ACopyOfAComponentUnderAnotherBaseStaysApart pins a declaration
// written as the schema another declaration names: an $id at the copy's
// entry, or at the resource holding the schema, gives the two different
// bases, so `#n` names A in one and B in the other, and the copy is kept and
// reported. Without a $ref the copy says what the schema says, so that schema
// is the field's type and nothing is kept.
func TestAllOf_ACopyOfAComponentUnderAnotherBaseStaysApart(t *testing.T) {
	t.Parallel()
	const copyUnderAnID = `    E: %[1]s
    S:
      allOf:
        - $id: 'https://ex.test/b/w.json'
          $defs: {b: {$anchor: n, type: string, minLength: 5}}
          type: object
          properties: {x: %[1]s}
        - {type: object, properties: {x: {$ref: '#/components/schemas/E'}}}
`
	const namedInAnotherResource = `    C:
      $id: 'https://ex.test/b/c.json'
      $defs: {b: {$anchor: n, type: string, minLength: 5}, e: %[1]s}
    S:
      allOf:
        - {type: object, properties: {x: %[1]s}}
        - {type: object, properties: {x: {$ref: 'https://ex.test/b/c.json#/$defs/e'}}}
`
	for _, testCase := range []struct {
		name, schemas, not string
		kept               bool
	}{
		{"CopyUnderAnID", copyUnderAnID, "{$ref: '#n'}", true},
		{"CopyUnderAnID", copyUnderAnID, "{const: q}", false},
		{"NamedInAnotherResource", namedInAnotherResource, "{$ref: '#n'}", true},
		{"NamedInAnotherResource", namedInAnotherResource, "{const: q}", false},
	} {
		x := "{type: string, enum: [ab, abcdef], not: " + testCase.not + "}"
		doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0",
			"    A: {$anchor: n, type: string, maxLength: 1}\n"+fmt.Sprintf(testCase.schemas, x)))
		openapitest.RequireNoErrorDiags(t, diags)
		model, ok := typeByName(doc, "S").(*ir.Model)
		require.True(t, ok, testCase.name)
		got, ok := openapitest.PropertiesByWire(model.Properties)["x"]
		require.True(t, ok, testCase.name)
		assert.NotContains(t, got.Type.Target, "/allOf/", "%s %s: the named schema is the type", testCase.name, testCase.not)
		_, kept := got.Unmodeled["openapi:conflicting-redeclaration/components/schemas/S/allOf/0/properties/x"]
		assert.Equal(t, testCase.kept, kept, "%s %s", testCase.name, testCase.not)
		assert.Equal(t, testCase.kept,
			openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/S/allOf/0/properties/x"),
			"%s %s", testCase.name, testCase.not)
	}
}

// TestAllOf_RedeclarationsWritingNoRelativeReferenceFoldUnderAnyBase is the
// other side of TestAllOf_RedeclarationsUnderAnotherBaseStayApart: two
// declarations written alike that write no $ref, or only an absolute one, say
// the same under any base, so they fold to one field, or one hoisted enum, with
// nothing kept or reported.
func TestAllOf_RedeclarationsWritingNoRelativeReferenceFoldUnderAnyBase(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]string{
		"OnTheField":             "{type: string, not: {const: q}}",
		"OnAHoistedEnum":         "{type: string, enum: [ab, abcdef], not: {const: q}}",
		"AbsoluteOnTheField":     "{type: string, not: {$ref: 'https://ex.test/b/n.json'}}",
		"AbsoluteOnAHoistedEnum": "{type: string, enum: [ab, abcdef], not: {$ref: 'https://ex.test/b/n.json'}}",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    B: {$id: 'https://ex.test/b/n.json', type: integer}
    S:
      $id: 'https://ex.test/b/s.json'
      allOf:
        - {$id: 'https://ex.test/a/c.json', type: object, properties: {x: `+x+`}}
        - {type: object, properties: {x: `+x+`}}
`))
			openapitest.RequireNoErrorDiags(t, diags)
			model, ok := typeByName(doc, "S").(*ir.Model)
			require.True(t, ok)
			property, ok := openapitest.PropertiesByWire(model.Properties)["x"]
			require.True(t, ok)
			assert.NotContains(t, property.Unmodeled, "openapi:conflicting-redeclaration/components/schemas/S/allOf/1/properties/x")
			assert.False(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/S/allOf/1/properties/x"),
				"%+v", diags)
		})
	}
}

// TestAllOf_AnAliasOfTheTopTypeAddsNoConjunct pins GitHub #1194 wherever the
// alias sits among the declarations: a component that is `{}` with a
// description is the top type, so beside two models it adds no conjunct and the
// field composes the models, as a bare `{}` does, with nothing kept or reported.
// The description reaches the field, which a reference carries it down to. An
// alias holding examples says something of its values a model would lose, so it
// still keeps the field from composing.
func TestAllOf_AnAliasOfTheTopTypeAddsNoConjunct(t *testing.T) {
	t.Parallel()
	const spec = `    M: {type: object, properties: {m: {type: string}}}
    N: {type: object, properties: {n: {type: string}}}
    Anything: {description: admits every value}
    Sampled: {examples: [1]}
    T:
      allOf:
        - {type: object, properties: {f: %s}}
        - {type: object, properties: {f: %s}}
        - {type: object, properties: {f: %s}}
`
	m, n := "{$ref: '#/components/schemas/M'}", "{$ref: '#/components/schemas/N'}"
	for _, alias := range []string{"{$ref: '#/components/schemas/Anything'}", "{}"} {
		for _, order := range [][3]string{{alias, m, n}, {m, alias, n}, {m, n, alias}} {
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(fmt.Sprintf(spec, order[0], order[1], order[2])))
			openapitest.RequireNoErrorDiags(t, diags)
			name := fmt.Sprint(order)
			assert.Empty(t, diags, name)
			assert.Empty(t, propertyOf(t, doc, "T", "f").Unmodeled, name)
			assert.Equal(t, []ir.TypeRef{{Target: componentID("M")}, {Target: componentID("N")}},
				composedField(t, doc, "T", "f").Mixins, name)
			if alias != "{}" {
				assert.Equal(t, "admits every value", propertyOf(t, doc, "T", "f").Docs.Description, name)
			}
		}
	}

	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(fmt.Sprintf(spec, m, n, "{$ref: '#/components/schemas/Sampled'}")))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Len(t, diags, 2, "an alias holding examples keeps the models apart, each drop reported")
	assert.Equal(t, componentID("Sampled"), propertyOf(t, doc, "T", "f").Type.Target, "a tie goes to the later")
}

// TestAllOf_AStructureStatingNoTypeAdmitsEveryOtherKind pins GitHub #1391 in
// both entry orders: a schema writing `properties` and no `type` constrains
// objects and admits a string, so a scalar or an array declared beside it is
// the narrower, and the field takes it with nothing kept or reported. A schema
// stating `object`, directly or through its allOf, still conflicts with one.
// One whose allOf is a loop writing no type is such a structure too, as a loop
// admits every kind and cuts no read. One holding examples would lose them, so
// the two overlap.
func TestAllOf_AStructureStatingNoTypeAdmitsEveryOtherKind(t *testing.T) {
	t.Parallel()
	const spec = `    Str: {type: string}
    Int: {type: integer}
    List: {type: array, items: {type: string}}
    Wrapped: {allOf: [{$ref: '#/components/schemas/Str'}]}
    Props: {properties: {a: {type: string}}}
    PropsAlias: {$ref: '#/components/schemas/Props', description: d}
    Obj: {type: object, properties: {a: {type: string}}}
    ObjByAllOf: {allOf: [{type: object}], properties: {a: {type: string}}}
    Sampled: {properties: {a: {type: string}}, examples: [{a: x}]}
    Loop: {allOf: [{$ref: '#/components/schemas/Loop2'}], properties: {a: {type: string}}}
    Loop2: {allOf: [{$ref: '#/components/schemas/Loop'}], properties: {b: {type: string}}}
    T:
      allOf:
        - {properties: {f: %s}}
        - {properties: {f: %s}}
`
	ref := func(name string) string { return "{$ref: '#/components/schemas/" + name + "'}" }
	for _, testCase := range []struct {
		narrow, untyped string
		want            ir.TypeID
	}{
		{ref("Str"), ref("Props"), componentID("Str")},
		{ref("Wrapped"), ref("Props"), componentID("Wrapped")},
		{ref("Int"), ref("Props"), componentID("Int")},
		{ref("List"), ref("Props"), componentID("List")},
		{ref("Str"), ref("PropsAlias"), componentID("Str")},
		{ref("Int"), ref("Loop"), componentID("Int")},
		{"{type: string}", "{properties: {a: {type: string}}}", "type/primitive/string"},
	} {
		for _, order := range [][2]string{{testCase.narrow, testCase.untyped}, {testCase.untyped, testCase.narrow}} {
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(fmt.Sprintf(spec, order[0], order[1])))
			openapitest.RequireNoErrorDiags(t, diags)
			name := order[0] + " then " + order[1]
			assert.Empty(t, diags, name)
			property := propertyOf(t, doc, "T", "f")
			assert.Equal(t, testCase.want, property.Type.Target, name)
			assert.Empty(t, property.Unmodeled, name)
		}
	}

	for _, testCase := range []struct {
		other, code string
	}{
		{ref("Obj"), diag.ConflictingRedeclaration},
		{ref("ObjByAllOf"), diag.ConflictingRedeclaration},
		{ref("Sampled"), diag.DegradedConstruct},
	} {
		doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(fmt.Sprintf(spec, testCase.other, ref("Int"))))
		openapitest.RequireNoErrorDiags(t, diags)
		require.Len(t, withCode(diags, testCase.code), 1, testCase.other)
		assert.Equal(t, componentID("Int"), propertyOf(t, doc, "T", "f").Type.Target, testCase.other)
	}
}

// TestAllOf_AnUntypedReadPassingOverAKeywordKeepsTheConflict pins a structure
// writing no `type` beside a string, where a schema its allOf reaches writes
// what can refuse a string: a union, a `not`, a condition, an `enum` or
// `const`, a keyword beside an entry's or an alias's $ref, a $ref landing on
// `false`, or a `false` entry, each read as admitting no string, keeps the
// conflict; a dynamic reference, which the read does not follow, leaves the two
// undecided. A `true` entry, an alias of docs alone and a $ref naming nothing
// refuse nothing, so the string narrows them, the last reported only as
// unresolved.
func TestAllOf_AnUntypedReadPassingOverAKeywordKeepsTheConflict(t *testing.T) {
	t.Parallel()
	const spec = `    Empty: {}
    Props: {properties: {a: {type: string}}}
    NotStr: {not: {type: string}}
    ObjOneOf: {oneOf: [{type: object, required: [a]}, {type: object, required: [b]}]}
    ObjAnyOf: {anyOf: [{type: object}, {type: array}]}
    IfObj: {if: {required: [a]}, then: {type: object}, else: {type: object}}
    AliasOneOf: {$ref: '#/components/schemas/Props', oneOf: [{type: object}]}
    AliasDoc: {$ref: '#/components/schemas/Props', description: d}
    Refuses: false
    Anchored: {$dynamicAnchor: dyn, properties: {a: {type: string}}}
    T:
      allOf:
        - {properties: {f: {allOf: [%s], properties: {b: {type: string}}}}}
        - {properties: {f: {type: string}}}
`
	ref := func(name string) string { return "{$ref: '#/components/schemas/" + name + "'}" }
	compile := func(entry string) (ir.Property, []ir.Diagnostic) {
		doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(fmt.Sprintf(spec, entry)))
		return propertyOf(t, doc, "T", "f"), diags
	}
	for _, entry := range []string{
		ref("NotStr"), ref("ObjOneOf"), ref("IfObj"), ref("AliasOneOf"),
		"{$ref: '#/components/schemas/Empty', type: object}",
		"{$ref: '#/components/schemas/Empty', allOf: [{type: object}]}",
		"{const: {a: x}}", "{anyOf: [{type: object}]}", "{not: {type: string}}", "{$dynamicRef: '#dyn'}",
		"{$recursiveRef: '#'}", "false", ref("Refuses"),
	} {
		property, diags := compile(entry)
		code := diag.ConflictingRedeclaration
		if strings.Contains(entry, "Ref: '#") {
			code = diag.DegradedConstruct
		}
		reported := slices.DeleteFunc(slices.Clone(diags), func(diagnostic ir.Diagnostic) bool {
			return !slices.ContainsFunc(diagnostic.Related, func(related ir.Related) bool { return related.Role == ir.RelatedPrevailing })
		})
		require.Len(t, reported, 1, entry)
		assert.Equal(t, code, reported[0].Code, entry)
		assert.Equal(t, ir.TypeID("type/primitive/string"), property.Type.Target, entry)
		assert.Len(t, property.Unmodeled, 1, "the structure is kept: %s", entry)
	}

	for _, entry := range []string{"true", ref("AliasDoc")} {
		property, diags := compile(entry)
		openapitest.RequireNoErrorDiags(t, diags)
		var atT []ir.Diagnostic
		for _, diagnostic := range diags {
			if strings.HasPrefix(string(diagnostic.Provenance.Pointer), "/components/schemas/T/") {
				atT = append(atT, diagnostic)
			}
		}
		assert.Empty(t, atT, "the fold reports nothing: %s", entry)
		assert.Equal(t, ir.TypeID("type/primitive/string"), property.Type.Target, entry)
		assert.Empty(t, property.Unmodeled, entry)
	}

	property, diags := compile(ref("Missing"))
	for _, diagnostic := range diags {
		if strings.HasPrefix(string(diagnostic.Provenance.Pointer), "/components/schemas/T/") {
			assert.Equal(t, diag.UnresolvedRef, diagnostic.Code, "the fold reports nothing: %+v", diagnostic)
		}
	}
	assert.Equal(t, ir.TypeID("type/primitive/string"), property.Type.Target, "the string narrows a $ref naming nothing")
	require.Len(t, property.Unmodeled, 1, "the $ref alone is kept: %v", property.Unmodeled)
	for key, kept := range property.Unmodeled {
		assert.Equal(t, ir.ReasonDegradedLowering, kept.Reason, key)
		assert.Contains(t, []string{`"#/components/schemas/Missing"`, `{"$ref":"#/components/schemas/Missing"}`},
			string(kept.Value), "%s keeps the $ref and nothing the string does not read", key)
	}

	// A union admitting an object and an array makes the structure no model but
	// a use of the union, which the merge does not compare with a string.
	irProperty, diags := compile(ref("ObjAnyOf"))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Empty(t, withCode(diags, diag.ConflictingRedeclaration), "a union is not compared")
	assert.Equal(t, ir.TypeID("type/primitive/string"), irProperty.Type.Target)
	assert.Len(t, irProperty.Unmodeled, 1, "the union the merge did not compare is kept")
	assert.NotContains(t, irProperty.Unmodeled, "openapi:properties",
		"the structure's own keyword goes with the declaration kept, as its type's shape does")

	// A oneOf and an anyOf on one entry distribute the oneOf over the structure,
	// as on two entries: a union, which the merge does not compare either.
	for _, entry := range []string{
		"{oneOf: [{type: object}, {type: array}], anyOf: [{type: object}]}",
		"{oneOf: [{type: object}, {type: array}]}, {anyOf: [{type: object}]}",
	} {
		property, diags := compile(entry)
		openapitest.RequireNoErrorDiags(t, diags)
		assert.Empty(t, withCode(diags, diag.ConflictingRedeclaration), "a union is not compared: %s", entry)
		var uncompared []ir.Diagnostic
		for _, diagnostic := range withCode(diags, diag.DegradedConstruct) {
			if strings.Contains(diagnostic.Message, "that the merge does not compare") {
				uncompared = append(uncompared, diagnostic)
			}
		}
		assert.Len(t, uncompared, 1, "the field keeps the string and says why: %s", entry)
		assert.Equal(t, ir.TypeID("type/primitive/string"), property.Type.Target, entry)
		assert.Len(t, property.Unmodeled, 1, "the structure is kept: %s", entry)
	}

	// An enum of objects is chosen before the composition, as written without
	// the allOf: a union of literals, which the merge does not compare either.
	irProperty, diags = compile("{enum: [{a: x}]}")
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Empty(t, withCode(diags, diag.ConflictingRedeclaration), "a union of literals is not compared")
	assert.Equal(t, ir.TypeID("type/primitive/string"), irProperty.Type.Target)
	assert.Len(t, irProperty.Unmodeled, 1, "the structure is kept")
}

// TestAllOf_AnUntypedStructureKeepsWhatItsDeclarationWrites pins a structure
// stating no instance type that holds docs or a deprecation, beside a string,
// in both entry orders. Reached through a $ref, the reference carries them
// down to the property, so the string takes the field and the property keeps
// them. Written at the declaration, alone or composing what it reaches, they
// are the structure's own, which a string would lose, so the two overlap: the
// field keeps the first and reports the other.
func TestAllOf_AnUntypedStructureKeepsWhatItsDeclarationWrites(t *testing.T) {
	t.Parallel()
	const spec = `    Described: {description: D, properties: {a: {type: string}}}
    T:
      allOf:
        - {properties: {f: %s}}
        - {properties: {f: %s}}
`
	compile := func(first, second string) (ir.Property, []ir.Diagnostic) {
		doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(fmt.Sprintf(spec, first, second)))
		openapitest.RequireNoErrorDiags(t, diags)
		return propertyOf(t, doc, "T", "f"), diags
	}
	const text, described = "{type: string}", "{$ref: '#/components/schemas/Described'}"
	for _, order := range [][2]string{{text, described}, {described, text}} {
		property, diags := compile(order[0], order[1])
		assert.Empty(t, diags, "%v", order)
		assert.Equal(t, ir.TypeID("type/primitive/string"), property.Type.Target, "%v", order)
		assert.Equal(t, "D", property.Docs.Description, "%v", order)
	}

	for _, inline := range []string{
		"{description: D, properties: {a: {type: string}}}",
		"{deprecated: true, properties: {a: {type: string}}}",
		"{description: D, allOf: [" + described + "]}",
	} {
		for i, order := range [][2]string{{text, inline}, {inline, text}} {
			property, diags := compile(order[0], order[1])
			require.Len(t, diags, 1, "%v", order)
			assert.Equal(t, diag.DegradedConstruct, diags[0].Code, "%v", order)
			want := []ir.TypeID{"type/anonymous/components/schemas/T/allOf/1/properties/f", "type/primitive/string"}[i]
			assert.Equal(t, want, property.Type.Target, "%v", order)
			assert.Len(t, property.Unmodeled, 1, "the other is kept: %v", order)
		}
	}
}

// TestAllOf_ASourceIsReadOnlyInItsOwnDocument pins that what a structure's
// source states is read where the structure was declared, never at the same
// pointer in the composing model's document: another document's object here
// states its type, and the composing document's own schema at that pointer
// states none. The merge reads a site in another document as stating one, so
// the pair stays the conflict it was.
func TestAllOf_ASourceIsReadOnlyInItsOwnDocument(t *testing.T) {
	t.Parallel()
	doc, diags, _ := compileBeside(t, map[string]string{"other.yaml": `components:
  schemas:
    Props: {type: object, properties: {a: {type: string}}}
`}, `openapi: 3.1.0
info: {title: t, version: '1'}
paths: {}
components:
  schemas:
    Props: {properties: {a: {type: string}}}
    T:
      allOf:
        - {properties: {f: {$ref: 'other.yaml#/components/schemas/Props'}}}
        - {properties: {f: {type: integer}}}
`)
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Len(t, withCode(diags, diag.ConflictingRedeclaration), 1, "the other document's object conflicts with an integer")
	assert.Equal(t, ir.TypeID("type/primitive/integer"), propertyOf(t, doc, "T", "f").Type.Target, "the later declaration wins")
}

// TestAllOf_ModelsAlikeAreOneType pins GitHub #1083: a field declared as a
// component model and as an inline object written the same way, a nested
// object included, names the component in either order, and two inline copies
// name one type, with nothing kept or reported. An inline object differing in a
// member still composes with the component.
func TestAllOf_ModelsAlikeAreOneType(t *testing.T) {
	t.Parallel()
	const spec = `    Owner:
      type: object
      properties:
        name: {type: string}
        address: {type: object, properties: {street: {type: string}}}
    T:
      allOf:
        - {type: object, properties: {owner: %s}}
        - {type: object, properties: {owner: %s}}
`
	owner := "{$ref: '#/components/schemas/Owner'}"
	inline := "{type: object, properties: {name: {type: string}, address: {type: object, properties: {street: {type: string}}}}}"
	for _, testCase := range []struct {
		a, b string
		want ir.TypeID
	}{
		{owner, inline, componentID("Owner")},
		{inline, owner, componentID("Owner")},
		{inline, inline, "type/anonymous/components/schemas/T/allOf/0/properties/owner"},
	} {
		doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(fmt.Sprintf(spec, testCase.a, testCase.b)))
		openapitest.RequireNoErrorDiags(t, diags)
		assert.Empty(t, diags)
		property := propertyOf(t, doc, "T", "owner")
		assert.Equal(t, testCase.want, property.Type.Target)
		assert.Empty(t, property.Unmodeled)
	}

	other := "{type: object, properties: {name: {type: string}, address: {type: object, properties: {city: {type: string}}}}}"
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(fmt.Sprintf(spec, owner, other)))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Empty(t, diags)
	model := composedField(t, doc, "T", "owner")
	require.NotNil(t, model.Base)
	assert.Equal(t, componentID("Owner"), model.Base.Target, "a copy differing in a nested member composes")
}

// TestAllOf_AModelComposesWithAMapOrAUnion pins GitHub #1182 in both entry
// orders: a field declared as a model and as a map, or as a model and as a
// union, names one minted model composing both, as a written allOf of them
// does, with nothing kept or reported. The component is the Base as the sole
// $ref, and the inline map or union a Mixin.
func TestAllOf_AModelComposesWithAMapOrAUnion(t *testing.T) {
	t.Parallel()
	const spec = `    A: {type: object, properties: {a: {type: string}}}
    B: {type: object, properties: {b: {type: string}}}
    T:
      allOf:
        - {type: object, properties: {v: %s}}
        - {type: object, properties: {v: %s}}
`
	model := "{$ref: '#/components/schemas/A'}"
	for _, other := range []string{
		"{type: object, additionalProperties: {type: string}}",
		"{oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]}",
	} {
		for i, order := range [][2]string{{model, other}, {other, model}} {
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(fmt.Sprintf(spec, order[0], order[1])))
			openapitest.RequireNoErrorDiags(t, diags)
			name := order[0] + " then " + order[1]
			assert.Empty(t, diags, name)
			assert.Empty(t, propertyOf(t, doc, "T", "v").Unmodeled, name)
			model := composedField(t, doc, "T", "v")
			require.NotNil(t, model.Base, name)
			assert.Equal(t, componentID("A"), model.Base.Target, name)
			require.Len(t, model.Mixins, 1, name)
			inline := fmt.Sprintf("type/anonymous/components/schemas/T/allOf/%d/properties/v", 1-i)
			assert.Equal(t, ir.TypeID(inline), model.Mixins[0].Target, name)
		}
	}
}

// TestAllOf_ContainersOfDifferentModelsComposeTheirMembers pins GitHub #1180 in
// both entry orders: lists, maps or tuples of two different models sit on
// one container whose member is a model composing both, each minted at a
// position of its own, so both models' properties are reached, with nothing
// kept or reported.
func TestAllOf_ContainersOfDifferentModelsComposeTheirMembers(t *testing.T) {
	t.Parallel()
	const spec = `    A: {type: object, properties: {a: {type: string}}}
    B: {type: object, properties: {b: {type: string}}}
    T:
      allOf:
        - {type: object, properties: {v: %s}}
        - {type: object, properties: {v: %s}}
`
	field := "type/composed/components/schemas/T/allOf/properties/v"
	for _, testCase := range []struct {
		shape  string
		member func(ir.TypeDef) ir.TypeRef
		at     string
	}{
		{"{type: array, items: {$ref: '#/components/schemas/%s'}}",
			func(typeDef ir.TypeDef) ir.TypeRef { return typeDef.(*ir.List).ElementType }, "/items"},
		{"{type: object, additionalProperties: {$ref: '#/components/schemas/%s'}}",
			func(typeDef ir.TypeDef) ir.TypeRef { return typeDef.(*ir.Map).Value }, "/additionalProperties"},
		{"{type: array, prefixItems: [{$ref: '#/components/schemas/%s'}]}",
			func(typeDef ir.TypeDef) ir.TypeRef { return typeDef.(*ir.Tuple).ElementTypes[0] }, "/prefixItems/0"},
	} {
		a, b := fmt.Sprintf(testCase.shape, "A"), fmt.Sprintf(testCase.shape, "B")
		for _, order := range [][2]string{{a, b}, {b, a}} {
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(fmt.Sprintf(spec, order[0], order[1])))
			openapitest.RequireNoErrorDiags(t, diags)
			assert.Empty(t, diags, order[0])
			property := propertyOf(t, doc, "T", "v")
			assert.Empty(t, property.Unmodeled, order[0])
			require.Equal(t, ir.TypeID(field), property.Type.Target, order[0])
			member := testCase.member(doc.Types[property.Type.Target])
			require.Equal(t, ir.TypeID(field+testCase.at), member.Target, order[0])
			model, ok := doc.Types[member.Target].(*ir.Model)
			require.True(t, ok, order[0])
			assert.ElementsMatch(t, []ir.TypeID{componentID("A"), componentID("B")}, refTargets(model.Mixins), order[0])
		}
	}
}

// TestAllOf_AMemberBehindAnAliasIsJudgedByWhatItNames pins GitHub #1365 in
// both entry orders: a list's or a map's member written as an enum or a const
// beside a bound is an alias of it, judged by its members, so against a uuid no
// member is, beside a container never empty, the field draws the conflict its
// direct spelling draws.
func TestAllOf_AMemberBehindAnAliasIsJudgedByWhatItNames(t *testing.T) {
	t.Parallel()
	const components = `    E: {type: string, enum: [a, b]}
    C: {const: a}
`
	const uuid = "{type: string, format: uuid}"
	for _, member := range []string{
		"{$ref: '#/components/schemas/E'}", "{$ref: '#/components/schemas/E', maxLength: 5}",
		"{$ref: '#/components/schemas/C'}", "{$ref: '#/components/schemas/C', maxLength: 5}",
	} {
		for _, container := range []struct{ never, other string }{
			{"{type: array, minItems: 1, items: " + member + "}", "{type: array, items: " + uuid + "}"},
			{"{type: object, minProperties: 1, additionalProperties: " + member + "}",
				"{type: object, additionalProperties: " + uuid + "}"},
		} {
			for _, order := range [][2]string{{container.never, container.other}, {container.other, container.never}} {
				_, diags := settledSpec(t, components, order[0], order[1])
				openapitest.RequireNoErrorDiags(t, diags)
				assert.Len(t, conflictDiags(diags), 1, "%v", order)
				assert.Len(t, diags, 1, "%v: and nothing else", order)
			}
		}
	}
}

// TestAllOf_ANullNotOrIfIsTheKeywordLeftOut pins a `not` or an `if` the
// parser's model holds a value for, written as no schema, against a
// redeclaration: it is the keyword left out (docs/compilers/openapi.md#null-schema),
// so a property redeclared as an integer and as a structure writing nothing of
// its instance type but such a keyword, in either order, takes the integer and
// draws no conflict, as the same structure writing none does (GitHub #2036).
func TestAllOf_ANullNotOrIfIsTheKeywordLeftOut(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct{ name, p string }{
		{"a not beside the structure", "{properties: {x: {type: string}}, not: null}"},
		{"a not in its allOf", "{allOf: [{properties: {x: {type: string}}, not: null}]}"},
		{"an if beside the structure", "{properties: {x: {type: string}}, if: null}"},
		{"an if in its allOf", "{allOf: [{properties: {x: {type: string}}, if: null}]}"},
	} {
		for _, order := range [][2]string{{"A", "B"}, {"B", "A"}} {
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    A: {type: object, properties: {p: {type: integer}}}
    B: {type: object, properties: {p: `+testCase.p+`}}
    Plain: {type: object, properties: {p: {properties: {x: {type: string}}}}}
    M: {allOf: [{$ref: '#/components/schemas/`+order[0]+`'}, {$ref: '#/components/schemas/`+order[1]+`'}]}
    N: {allOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/Plain'}]}
`))
			assert.Empty(t, findingsOf(diags, diag.ConflictingRedeclaration), "%s, %s first", testCase.name, order[0])
			for _, name := range []string{"M", "N"} {
				model, ok := typeByName(doc, name).(*ir.Model)
				require.True(t, ok, name)
				require.Len(t, model.Properties, 1, name)
				assert.Equal(t, ir.TypeID("type/primitive/integer"), model.Properties[0].Type.Target, "%s: %s, %s first", name, testCase.name, order[0])
			}
		}
	}
}

// TestAllOf_ADistributedVariantIsReadWithItsUnion pins what the source of a
// variant a union beside `type: object` distributes admits: its branch and the
// object beside it together, so the variant built from an array branch admits
// no array, and a redeclaration as a nullable list is not read as narrower than
// it, which would drop the list's null. The two stay unrelated, in either
// order, as they were before the source was read, reported where the
// declaration passed over is written.
func TestAllOf_ADistributedVariantIsReadWithItsUnion(t *testing.T) {
	t.Parallel()
	schemas := []string{
		"    Common: {type: object, properties: {r: {type: object, anyOf: [{type: object}, {items: {}, type: array}, {type: string}]}}}\n",
		"    Coll: {allOf: [{$ref: '#/components/schemas/Common'}, {properties: {r: {type: array, items: {}, nullable: true}}}]}\n",
	}
	for _, order := range [][]string{schemas, {schemas[1], schemas[0]}} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3", order[0]+order[1]))
		model, ok := typeByName(doc, "Coll").(*ir.Model)
		require.True(t, ok)
		require.Len(t, model.Properties, 1)
		assert.True(t, model.Properties[0].Type.Nullable, "the list's null remains")
		assert.Empty(t, findingsOf(diags, diag.ConflictingRedeclaration))
		assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo,
			"/components/schemas/Common/properties/r"), "that the merge does not compare")
	}
}

// TestAllOf_ANullableRestrictionNarrowsAPlainRedeclaration holds a member one
// entry declares as a 3.0 `{type: string, nullable: true, format: email}` and
// the other as `{type: string}`, as github.json's webhook-status commit
// committer and author declare email, to their intersection in either order:
// the email restriction, whose Base keeps its schema's null, named by a use
// admitting none, the two bits intersecting, with nothing kept or reported.
func TestAllOf_ANullableRestrictionNarrowsAPlainRedeclaration(t *testing.T) {
	t.Parallel()
	const (
		restriction = "{type: object, properties: {email: {type: string, nullable: true, format: email}}}"
		plain       = "{type: object, properties: {email: {type: string}}}"
	)
	for _, entries := range [][2]string{{restriction, plain}, {plain, restriction}} {
		doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.0.3", "    C: {allOf: ["+entries[0]+", "+entries[1]+"]}\n"))
		openapitest.RequireNoErrorDiags(t, diags)
		model, ok := typeByName(doc, "C").(*ir.Model)
		require.True(t, ok)
		email := openapitest.PropertiesByWire(model.Properties)["email"]
		assert.False(t, email.Type.Nullable, "the intersection admits no null")
		assert.Empty(t, email.Unmodeled, "no declaration is kept")
		scalar, ok := doc.Types[email.Type.Target].(*ir.Scalar)
		require.True(t, ok, "the email restriction wins; got %v", email.Type.Target)
		require.NotNil(t, scalar.Base)
		assert.Equal(t, ir.TypeRef{Target: "type/primitive/string", Nullable: true}, *scalar.Base, "its Base keeps its schema's null")
		require.NotNil(t, scalar.Encoding)
		assert.Equal(t, "email", scalar.Encoding.Name, "the format is kept")
		assert.Empty(t, diagsUnder(diags, "/components/schemas/C"), "nothing is reported")
	}
}
