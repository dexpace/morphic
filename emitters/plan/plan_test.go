// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
	"github.com/dexpace/morphic/ir/irtest"
)

// widgetDoc returns a fresh document of one model over one base, stamped as a
// compiled one is, with a source and a diagnostic of its own.
func widgetDoc() *ir.Document {
	base := irtest.ModelOf("type/base", func(model *ir.Model) {
		model.Properties = []ir.Property{property(model.ID, "id", func(member *ir.Property) { member.Required = true })}
	})
	widget := irtest.ModelOf("type/widget", func(model *ir.Model) {
		model.Base = &ir.TypeRef{Target: base.ID}
		model.Properties = []ir.Property{property(model.ID, "name", nil)}
	})
	doc := irtest.DocOf(base, widget, &ir.Union{ID: "type/either", Exclusive: true})
	doc.IRVersion = ir.IRVersion
	doc.Name = "widgets"
	doc.Sources = []ir.SourceInfo{{Path: "widgets.yaml"}}
	doc.Diagnostics = []ir.Diagnostic{ir.NewDiagnostic(ir.SeverityInfo, "test/note", "a note", ir.Provenance{})}
	return doc
}

// everyParams is where purityDoc's marked parameter binding sits: the first
// of its operation's first HTTP binding.
const everyParams = "operation/every/bindings/http/0/paramBindings/0"

func TestBuild_ANilDocumentPlansAsAnEmptyOne(t *testing.T) {
	t.Parallel()

	fromNil, diagnostics := plan.Build(nil, nil, plan.Policy{})
	require.Empty(t, diagnostics)
	require.NotNil(t, fromNil, "a nil document has a plan")
	fromEmpty := build(t, &ir.Document{}, plan.Policy{})

	assert.Empty(t, cmp.Diff(fromEmpty, fromNil), "(-empty +nil)")
	assert.Empty(t, fromNil.Types)
	assert.NotEmpty(t, fromNil.Version, "an empty document has a digest as any other has")
}

// purityDoc builds widgetDoc with a type for each path a policy switch takes:
// a union whose routes are written out of its variants' names, a base holding
// a discriminator, and a closed enum whose bounds judge its members; and with
// an operation bound to every protocol whose request a ranking chooses from,
// its first HTTP binding holding a parameter no style arranges.
func purityDoc() *ir.Document {
	doc := widgetDoc()
	doc.Services = []ir.Service{{ID: "service/one", Groups: []ir.OperationGroup{group("group/one", "", []ir.Operation{
		operation("operation/every", func(o *ir.Operation) {
			bindEveryProtocol(o)
			bindParams(o)
			sendsContents("Application/JSON; charset=utf-8", "multipart/form-data", "application/json")(o)
		}),
	})}}}
	maxLength := int64(1)
	for _, typeDef := range []ir.TypeDef{
		namedModel("type/cat", "Cat"),
		&ir.Union{ID: "type/pets", WireTagged: true, Variants: variantsOf("type/cat"),
			Discriminator: &ir.Discriminator{PropertyName: "kind", Mapping: map[string]ir.TypeID{}}},
		irtest.ModelOf("type/pet", func(model *ir.Model) {
			model.Properties = []ir.Property{property(model.ID, "kind", nil)}
			model.Discriminator = &ir.Discriminator{Property: "type/pet/kind"}
		}),
		&ir.Enum{ID: "type/size", Closed: true, ValueType: ir.PrimitiveString, Members: []ir.EnumMember{
			{ID: "enum-member/size/s", Value: ir.Value{Kind: ir.ValueString, String: "s"}},
			{ID: "enum-member/size/xl", Value: ir.Value{Kind: ir.ValueString, String: "xl"}},
		}, Constraints: &ir.Constraints{MaxLength: &maxLength, Pattern: "^s$"}},
	} {
		doc.Types[typeDef.Common().ID] = typeDef
	}
	return doc
}

// TestBuild_LeavesTheDocumentAsItFoundIt holds Build to writing nothing of
// the document on each path a policy switch takes. It compares the document
// with a second one built alike, not their encodings, so a write the encoding
// drops, such as an empty map in place of a nil one, fails too.
func TestBuild_LeavesTheDocumentAsItFoundIt(t *testing.T) {
	t.Parallel()
	doc, untouched := purityDoc(), purityDoc()
	everySwitch := plan.Policy{OpenUnions: true, OpenEnums: true, StrictExclusive: true, ProtocolEffects: true}
	ranked := plan.Policy{ContentRanking: []string{"multipart", "json"}}

	for _, policy := range append(singleSwitchPolicies(), everySwitch, ranked) {
		_, diagnostics := plan.Build(doc, irfacts.New(doc), policy)
		requireUnarranged(t, diagnostics, everyParams)

		assert.Empty(t, cmp.Diff(untouched, doc), "under %+v (-untouched +built)", policy)
	}
}

// TestBuild_RecordsThePolicyItRanUnder holds Plan.Policy to the policy Build
// ran under, its ranking a copy that a later write to the caller's does not
// move, and an empty ranking held as nil, so the plan decodes to what encoded
// it.
func TestBuild_RecordsThePolicyItRanUnder(t *testing.T) {
	t.Parallel()
	policy := plan.Policy{
		ContentRanking: []string{"json", "form"},
		OpenUnions:     true, OpenEnums: true, StrictExclusive: true, ProtocolEffects: true,
	}

	built := build(t, widgetDoc(), policy)
	assert.Equal(t, policy, built.Policy)

	policy.ContentRanking[0] = "binary"
	assert.Equal(t, []string{"json", "form"}, built.Policy.ContentRanking, "the plan holds its own ranking")

	empty := build(t, widgetDoc(), plan.Policy{ContentRanking: []string{}})
	assert.Nil(t, empty.Policy.ContentRanking, "an empty ranking is held as the nil it encodes as")
	raw, err := json.Marshal(empty)
	require.NoError(t, err)
	var decoded plan.Plan
	require.NoError(t, json.Unmarshal(raw, &decoded))
	assert.Empty(t, cmp.Diff(empty, &decoded), "(-built +decoded)")
}

// TestBuild_VersionNamesTheDocumentAndThePolicy holds the plan's identity
// (T-31): one document under one policy has one version, a policy field or
// anything the document says moves it, and the document's sources and
// diagnostics, which Build never reads, do not.
func TestBuild_VersionNamesTheDocumentAndThePolicy(t *testing.T) {
	t.Parallel()
	version := func(mutate func(*ir.Document), policy plan.Policy) string {
		doc := widgetDoc()
		if mutate != nil {
			mutate(doc)
		}
		built := build(t, doc, policy)
		require.Len(t, built.Version, 64, "a SHA-256 in hexadecimal")
		return built.Version
	}
	reference := version(nil, plan.Policy{})

	assert.Equal(t, reference, version(nil, plan.Policy{}), "one document under one policy")
	assert.Equal(t, reference, version(func(doc *ir.Document) {
		doc.Sources = []ir.SourceInfo{{Path: "moved/widgets.yaml"}, {Path: "overlay.yaml"}}
	}, plan.Policy{}), "the sources are left out of the digest")
	assert.Equal(t, reference, version(func(doc *ir.Document) { doc.Sources = nil }, plan.Policy{}))
	assert.Equal(t, reference, version(func(doc *ir.Document) {
		doc.Diagnostics = append(doc.Diagnostics,
			ir.NewDiagnostic(ir.SeverityWarning, "test/other", "reworded", ir.Provenance{}))
	}, plan.Policy{}), "the diagnostics are left out of the digest")
	assert.Equal(t, reference, version(func(doc *ir.Document) { doc.Diagnostics = nil }, plan.Policy{}))

	moved := map[string]string{
		"OpenUnions":      version(nil, plan.Policy{OpenUnions: true}),
		"OpenEnums":       version(nil, plan.Policy{OpenEnums: true}),
		"StrictExclusive": version(nil, plan.Policy{StrictExclusive: true}),
		"ProtocolEffects": version(nil, plan.Policy{ProtocolEffects: true}),
		"the document's name": version(func(doc *ir.Document) {
			doc.Name = "gadgets"
		}, plan.Policy{}),
		"a type's fact the plan does not read": version(func(doc *ir.Document) {
			doc.Types["type/widget"].Common().Docs.Description = "a widget"
		}, plan.Policy{}),
		"a type the registry gains": version(func(doc *ir.Document) {
			doc.Types["type/other"] = &ir.Any{ID: "type/other"}
		}, plan.Policy{}),
		"the IR's version": version(func(doc *ir.Document) {
			doc.IRVersion = "0.0.1"
		}, plan.Policy{}),
	}
	seen := map[string]string{reference: "the reference"}
	for what, got := range moved {
		assert.NotContains(t, seen, got, "%s shares a version with %s", what, seen[got])
		seen[got] = what
	}
}

// TestBuild_VersionHashesTheDigestThenThePolicy holds the version to the two
// things the plan's documents say it hashes, computed here apart from Build:
// the SHA-256 of the document's canonical JSON with its sources and
// diagnostics left out, then the policy's canonical JSON.
func TestBuild_VersionHashesTheDigestThenThePolicy(t *testing.T) {
	t.Parallel()
	policy := plan.Policy{OpenUnions: true, OpenEnums: true, StrictExclusive: true, ProtocolEffects: true}
	doc := widgetDoc()
	unstripped, err := json.Marshal(doc)
	require.NoError(t, err)
	require.Contains(t, string(unstripped), `"sources"`, "the fixture must carry sources before stripping")
	require.Contains(t, string(unstripped), `"diagnostics"`, "the fixture must carry diagnostics before stripping")

	stripped := widgetDoc()
	stripped.Sources, stripped.Diagnostics = nil, nil
	document, err := json.Marshal(stripped)
	require.NoError(t, err)
	require.NotContains(t, string(document), `"sources"`)
	require.NotContains(t, string(document), `"diagnostics"`)
	digest := sha256.Sum256(document)
	policyJSON, err := json.Marshal(policy, ir.CanonicalOptions())
	require.NoError(t, err)
	want := sha256.Sum256(append(digest[:], policyJSON...))

	assert.Equal(t, hex.EncodeToString(want[:]), build(t, doc, policy).Version)
}

// singleSwitchPolicies returns the zero policy and one turning on each switch
// alone.
func singleSwitchPolicies() []plan.Policy {
	return []plan.Policy{
		{},
		{OpenUnions: true},
		{OpenEnums: true},
		{StrictExclusive: true},
		{ProtocolEffects: true},
	}
}

// versionGolden holds the version of one document under each policy.
const versionGolden = "testdata/version.golden.txt"

// TestBuild_VersionIsPinned holds the version of one document, under each
// policy, to a golden (T-31): what Build hashes is the same from run to run
// and from build to build, so a toolchain or a codec that moves a byte of it,
// a policy's encoding or a document's but for its sources and diagnostics,
// fails here, and -update records the move. The document is stamped with a
// version of its own, so a bump of the IR's moves nothing, and neither do the
// document's sources and diagnostics nor a field it leaves unset that the
// encoding omits.
func TestBuild_VersionIsPinned(t *testing.T) {
	t.Parallel()
	doc := widgetDoc()
	doc.IRVersion = "0.0.0"
	var pinned strings.Builder
	for _, policy := range singleSwitchPolicies() {
		raw, err := json.Marshal(policy, ir.CanonicalOptions())
		require.NoError(t, err)
		fmt.Fprintf(&pinned, "%s %s\n", build(t, doc, policy).Version, raw)
	}

	irtest.CompareBytes(t, versionGolden, []byte(pinned.String()))
}

func TestBuild_ADocumentThatDoesNotEncodeHasNoVersion(t *testing.T) {
	t.Parallel()
	doc := widgetDoc()
	doc.Name = "not UTF-8: \xff"

	built, diagnostics := plan.Build(doc, irfacts.New(doc), plan.Policy{})

	require.Len(t, diagnostics, 1)
	assert.Equal(t, ir.SeverityError, diagnostics[0].Severity)
	assert.Equal(t, "emitters/plan/unencodable", diagnostics[0].Code)
	assert.Contains(t, diagnostics[0].Message, "invalid UTF-8")
	assert.NotContains(t, diagnostics[0].Message, "plan: version:", "the diagnostic states the version failure once")
	assert.Equal(t, ir.NoSource, diagnostics[0].Provenance.Source, "the finding names no place in a source")
	require.NotNil(t, built)
	assert.Empty(t, built.Version)
	assert.Len(t, built.Types, len(doc.Types), "the types are planned all the same")
}

// codecPlan returns a plan carrying HTML/JS characters, numbers in Inferred,
// nested maps and multiple sorted type keys, so the canonical encode options
// Plan's fields exercise would change its bytes if left unpinned.
func codecPlan(t *testing.T, policy plan.Policy) *plan.Plan {
	t.Helper()
	doc := widgetDoc()
	doc.Types["type/base"].(*ir.Model).Properties[0].Deprecation = &ir.Deprecation{Message: "a<b>c&d\u2028e"}
	doc.Types["type/either"].(*ir.Union).Provenance = ir.Provenance{
		Source:   1,
		Pointer:  "/components/schemas/Either",
		Position: ir.Position{Line: 7, Column: 3},
	}
	doc.Types["type/alpha"] = &ir.Any{ID: "type/alpha"}
	doc.Types["type/omega"] = &ir.Any{ID: "type/omega"}
	return build(t, doc, policy)
}

// TestPlan_EncodesAsOneDocument holds the plan's own bytes: it round-trips
// through JSON, pins every canonical option Plan's fields exercise regardless
// of caller options, honours caller indentation, and lets a caller marshaler
// for Plan replace it.
func TestPlan_EncodesAsOneDocument(t *testing.T) {
	t.Parallel()
	built := codecPlan(t, plan.Policy{StrictExclusive: true})

	raw, err := json.Marshal(built)
	require.NoError(t, err)
	for _, want := range []string{
		"\"message\":\"a<b>c&d\u2028e\"",
		`"source":1`,
		`"line":7`,
	} {
		assert.Contains(t, string(raw), want, "plain encoding carries canonical value")
	}

	var decoded plan.Plan
	require.NoError(t, json.Unmarshal(raw, &decoded))
	assert.Empty(t, cmp.Diff(built, &decoded), "(-built +decoded)")

	empty := build(t, &ir.Document{}, plan.Policy{})
	rawEmpty, err := json.Marshal(empty)
	require.NoError(t, err)
	assert.Contains(t, string(rawEmpty),
		`"policy":{"openUnions":false,"openEnums":false,"strictExclusive":false,"protocolEffects":false}`,
		"zero Policy is written")
	var decodedEmpty plan.Plan
	require.NoError(t, json.Unmarshal(rawEmpty, &decodedEmpty))
	assert.Empty(t, cmp.Diff(empty, &decodedEmpty), "a plan of no type decodes to what encoded it (-built +decoded)")

	zeroPolicyOmit, err := json.Marshal(empty, json.OmitZeroStructFields(true))
	require.NoError(t, err)
	assert.Equal(t, string(rawEmpty), string(zeroPolicyOmit), "OmitZeroStructFields must not drop zero Policy")

	for _, tc := range []struct {
		name   string
		option json.Options
	}{
		{"EscapeForHTML", jsontext.EscapeForHTML(true)},
		{"EscapeForJS", jsontext.EscapeForJS(true)},
		{"StringifyNumbers", json.StringifyNumbers(true)},
		{"WithMarshalers for a held type", json.WithMarshalers(json.MarshalFunc(func(ir.TypeID) ([]byte, error) {
			return []byte(`"replaced"`), nil
		}))},
	} {
		got, marshalErr := json.Marshal(built, tc.option)
		require.NoError(t, marshalErr, tc.name)
		assert.Equal(t, string(raw), string(got), "%s must change no byte", tc.name)
	}

	// Deterministic(false) must still sort the five type keys on every run.
	for range 128 {
		got, marshalErr := json.Marshal(built, json.Deterministic(false))
		require.NoError(t, marshalErr)
		require.Equal(t, string(raw), string(got), "Deterministic(false) must change no byte")
	}

	var members map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(raw, &members))
	typesJSON := string(members["types"])
	keys := []string{`"type/alpha":`, `"type/base":`, `"type/either":`, `"type/omega":`, `"type/widget":`}
	last := -1
	for _, key := range keys {
		at := strings.Index(typesJSON, key)
		require.Greater(t, at, last, "types keys must appear in sorted order (%s): %s", key, typesJSON)
		last = at
	}

	indented, err := json.Marshal(built, jsontext.WithIndent("  "))
	require.NoError(t, err)
	assert.Contains(t, string(indented), "\n  \"types\":", "indentation must take effect")
	compacted := jsontext.Value(indented)
	require.NoError(t, compacted.Compact())
	assert.Equal(t, string(raw), string(compacted), "indentation is the only difference from plain encoding")

	replaced, err := json.Marshal(built, json.WithMarshalers(json.MarshalFunc(func(*plan.Plan) ([]byte, error) {
		return []byte(`{"replaced":true}`), nil
	})))
	require.NoError(t, err)
	assert.Equal(t, `{"replaced":true}`, string(replaced))
}

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

func TestPlan_RefusesToEncodeAStringThatIsNotUTF8(t *testing.T) {
	t.Parallel()
	unencodable := &plan.Plan{Types: map[ir.TypeID]plan.TypePlan{"type/model": {Undeclared: []string{"\xff"}}}}

	_, err := json.Marshal(unencodable, jsontext.AllowInvalidUTF8(true))

	require.Error(t, err)
	assert.ErrorContains(t, err, "invalid UTF-8")
	assert.NotContains(t, err.Error(), "alias", "the error must not expose the internal alias")
	assert.Equal(t, 1, strings.Count(err.Error(), "within "), "the error must report one JSON pointer: %v", err)
	semanticErr, ok := errors.AsType[*json.SemanticError](err)
	require.True(t, ok, "want *json.SemanticError, got %T: %v", err, err)
	assert.Equal(t, reflect.TypeFor[plan.Plan](), semanticErr.GoType)
}

func TestPlan_MarshalPassesWriteErrorsThrough(t *testing.T) {
	t.Parallel()
	writeErr := errors.New("disk full")

	err := json.MarshalWrite(failingWriter{err: writeErr}, build(t, widgetDoc(), plan.Policy{}))

	require.ErrorIs(t, err, writeErr)
	_, isSemantic := errors.AsType[*json.SemanticError](err)
	assert.False(t, isSemantic, "a writer error must pass through without a SemanticError wrapper: %v", err)
}

// TestPlan_UnmarshalReachesAFixedPoint holds Plan.UnmarshalJSONFrom to the
// fixed-point contract on null, padded null, empty object, null types and a
// plan of an operation holding bindings of every protocol, parameter bindings
// one of which is marked, and a request content.
func TestPlan_UnmarshalReachesAFixedPoint(t *testing.T) {
	t.Parallel()
	doc := documentOf(purityDoc().Services...)
	operations, diagnostics := plan.Build(doc, irfacts.New(doc), plan.Policy{})
	requireUnarranged(t, diagnostics, everyParams)
	operations.Version = ""
	require.NotNil(t, operations.Ops["operation/every"].RequestContent, "the fixture holds a request content")
	require.Len(t, operations.Ops["operation/every"].Bindings.All, 6, "the fixture binds every protocol")
	require.Equal(t, []plan.ParamBind{{Text: true}, {}}, operations.Ops["operation/every"].Bindings.All[1].Params,
		"the fixture holds a marked parameter binding beside an unmarked one")
	rawOperations, err := json.Marshal(operations)
	require.NoError(t, err)
	for name, input := range map[string]string{
		"null":        `null`,
		"padded null": " \n null \n ",
		"empty":       `{}`,
		"null types":  `{"types":null}`,
		"operations":  string(rawOperations),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var first plan.Plan
			require.NoError(t, json.Unmarshal([]byte(input), &first))
			assert.Nil(t, first.Types)
			assert.Empty(t, first.Version)

			raw, err := json.Marshal(&first)
			require.NoError(t, err)
			var second plan.Plan
			require.NoError(t, json.Unmarshal(raw, &second))
			assert.Empty(t, cmp.Diff(first, second), "(-first +second)")
		})
	}
}

// TestPlan_UnmarshalReadsThePlanAlone holds Plan.UnmarshalJSONFrom to replacing
// a populated receiver without merging stale members, and leaving the receiver
// untouched on every refused input.
func TestPlan_UnmarshalReadsThePlanAlone(t *testing.T) {
	t.Parallel()
	minimal := &plan.Plan{
		Types: map[ir.TypeID]plan.TypePlan{"type/base": {Flattened: []ir.PropertyID{"type/base/id"}}},
	}
	raw, err := json.Marshal(minimal)
	require.NoError(t, err)

	var fresh plan.Plan
	require.NoError(t, json.Unmarshal(raw, &fresh))
	stale := *codecPlan(t, plan.Policy{StrictExclusive: true})
	require.NoError(t, json.Unmarshal(raw, &stale,
		json.WithUnmarshalers(json.UnmarshalFunc(func([]byte, *plan.Policy) error {
			return errors.New("caller sub-unmarshaler must not run")
		}))))
	assert.Empty(t, cmp.Diff(fresh, stale), "decoding over a populated Plan (-fresh +stale)")

	cleared := *codecPlan(t, plan.Policy{StrictExclusive: true})
	require.NoError(t, json.Unmarshal([]byte(`null`), &cleared))
	assert.Empty(t, cmp.Diff(plan.Plan{}, cleared), "decoding null over a populated Plan clears it (-zero +got)")

	for name, tc := range map[string]struct {
		input   string
		options []json.Options
	}{
		"malformed syntax": {input: `{"version":`},
		"unknown member":   {input: `{"version":"refused","bogus":1}`, options: []json.Options{json.RejectUnknownMembers(false)}},
		"wrong type":       {input: `{"version":123}`},
		"duplicate name": {
			input:   `{"version":"a","version":"b"}`,
			options: []json.Options{jsontext.AllowDuplicateNames(true)},
		},
		"invalid UTF-8": {
			input:   "{\"version\":\"\xff\"}",
			options: []json.Options{jsontext.AllowInvalidUTF8(true)},
		},
		"case-insensitive name": {
			input:   `{"VERSION":"abc"}`,
			options: []json.Options{json.MatchCaseInsensitiveNames(true)},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want := *codecPlan(t, plan.Policy{StrictExclusive: true})
			receiver := *codecPlan(t, plan.Policy{StrictExclusive: true})
			unmarshalErr := json.Unmarshal([]byte(tc.input), &receiver, tc.options...)
			require.Error(t, unmarshalErr)
			assert.Empty(t, cmp.Diff(want, receiver), "a refused decode wrote into its receiver (-want +got)")
		})
	}
}

// TestPlan_UnmarshalErrorsNameThePublicType pins that a SemanticError on Plan
// names plan.Plan rather than the unexported alias UnmarshalJSONFrom decodes
// through, nested field errors keep their own GoType, and a caller unmarshaler
// for Plan runs in its place.
func TestPlan_UnmarshalErrorsNameThePublicType(t *testing.T) {
	t.Parallel()
	var target plan.Plan
	err := json.Unmarshal([]byte(`{"bogus":1}`), &target)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "alias", "the error must not expose the internal alias")
	semanticErr, ok := errors.AsType[*json.SemanticError](err)
	require.True(t, ok, "want *json.SemanticError, got %T: %v", err, err)
	assert.Equal(t, reflect.TypeFor[plan.Plan](), semanticErr.GoType,
		"the error must name plan.Plan, not the internal alias")

	err = json.Unmarshal([]byte(`{"version":123}`), &target)
	require.Error(t, err)
	fieldErr, ok := errors.AsType[*json.SemanticError](err)
	require.True(t, ok, "want *json.SemanticError, got %T: %v", err, err)
	assert.Equal(t, reflect.TypeFor[string](), fieldErr.GoType,
		"errors on nested fields must keep their own GoType")

	err = json.Unmarshal([]byte(`{"bogus":1}`), &target,
		json.WithUnmarshalers(json.UnmarshalFunc(func([]byte, *plan.Plan) error { return nil })))
	assert.NoError(t, err, "a caller unmarshaler for Plan runs in place of UnmarshalJSONFrom")
}
