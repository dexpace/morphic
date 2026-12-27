// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapi_test

import (
	"context"
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// TestAttachUnmodeledTargets_MatchesEveryEntryForm pins attachUnmodeledTargets
// across empty landings, dead landings, string entries, object/array trees,
// discriminator routes, objects kept under openapi:residue without the original
// ref, collapsed allOf provenance, and non-matching payloads.
func TestAttachUnmodeledTargets_MatchesEveryEntryForm(t *testing.T) {
	t.Parallel()
	const (
		subID   ir.TypeID = "type/anonymous/components/schemas/Root/$defs/Sub"
		discID  ir.TypeID = "type/anonymous/components/schemas/Root/$defs/Disc"
		defID   ir.TypeID = "type/anonymous/components/schemas/Root/$defs/Def"
		otherID ir.TypeID = "type/anonymous/components/schemas/Root/$defs/Other"
		deadID  ir.TypeID = "type/anonymous/not-in-registry"
	)

	// Fast paths: nil landings and landings naming no live type return true.
	doc := &ir.Document{Types: ir.TypeRegistry{rootModelID: rootModel()}}
	assert.True(t, openapi.AttachUnmodeledTargets(t.Context(), doc, nil))
	assert.True(t, openapi.AttachUnmodeledTargets(t.Context(), doc, map[schema.UnmodeledTargetSite][]schema.UnmodeledTarget{
		{Source: 0, Pointer: "/components/schemas/Root/not"}: {{ID: deadID, Path: "/$ref", Ref: "#/dead"}},
	}))

	root := rootModel()
	root.Unmodeled = ir.Unmodeled{
		"openapi:empty":         {Reason: ir.ReasonVendorExtension, Value: ir.RawValue(`   `), Provenance: ir.Provenance{Source: 0, Pointer: "/components/schemas/Root/x-empty"}},
		"openapi:num":           {Reason: ir.ReasonVendorExtension, Value: ir.RawValue(`42`), Provenance: ir.Provenance{Source: 0, Pointer: "/components/schemas/Root/x-num"}},
		"openapi:other-src":     {Reason: ir.ReasonValidationOnly, Value: ir.RawValue(`{"$ref":"#/sub"}`), Provenance: ir.Provenance{Source: 1, Pointer: "/components/schemas/Root/not"}},
		"openapi:plain-obj":     {Reason: ir.ReasonVendorExtension, Value: ir.RawValue(`{"k":"v"}`), Provenance: ir.Provenance{Source: 0, Pointer: "/components/schemas/Root/x-obj"}},
		"openapi:unrelated-str": {Reason: ir.ReasonVendorExtension, Value: ir.RawValue(`"plain"`), Provenance: ir.Provenance{Source: 0, Pointer: "/components/schemas/Root/not/x-deep"}},
		"openapi:longer-base":   {Reason: ir.ReasonVendorExtension, Value: ir.RawValue(`"plain"`), Provenance: ir.Provenance{Source: 0, Pointer: "/z/deep/path/past/every/landing/pointer"}},
		"openapi:bad-str":       {Reason: ir.ReasonDegradedLowering, Value: ir.RawValue(`"unterminated`), Provenance: ir.Provenance{Source: 0, Pointer: "/components/schemas/Root/allOf/0/$ref"}},
		"openapi:bad-obj":       {Reason: ir.ReasonValidationOnly, Value: ir.RawValue(`{"$ref":`), Provenance: ir.Provenance{Source: 0, Pointer: "/components/schemas/Root/not"}},
		"openapi:$ref":          {Reason: ir.ReasonDegradedLowering, Value: ir.RawValue(`"#/sub"`), Provenance: ir.Provenance{Source: 0, Pointer: "/components/schemas/Root/allOf/0/$ref"}},
		"openapi:$dynamicRef":   {Reason: ir.ReasonDegradedLowering, Value: ir.RawValue(`"#/sub"`), Provenance: ir.Provenance{Source: 0, Pointer: "/components/schemas/Root"}},
		"openapi:exact-str":     {Reason: ir.ReasonDegradedLowering, Value: ir.RawValue(`"#/sub"`), Provenance: ir.Provenance{Source: 0, Pointer: "/components/schemas/Root/allOf/0"}},
		"openapi:miss-str":      {Reason: ir.ReasonDegradedLowering, Value: ir.RawValue(`"#/disc"`), Provenance: ir.Provenance{Source: 0, Pointer: "/components/schemas/Root"}},
		"openapi:not":           {Reason: ir.ReasonValidationOnly, Value: ir.RawValue(`{"$ref":"#/sub"}`), Provenance: ir.Provenance{Source: 0, Pointer: "/components/schemas/Root/not"}},
		"openapi:residue":       {Reason: ir.ReasonDegradedLowering, Value: ir.RawValue(`{"not":{"$ref":"#/sub"}}`), Provenance: ir.Provenance{Source: 0, Pointer: "/components/schemas/Root/allOf/0"}},
		"openapi:arr":           {Reason: ir.ReasonValidationOnly, Value: ir.RawValue(`[{"$ref":"#/sub"}]`), Provenance: ir.Provenance{Source: 0, Pointer: "/components/schemas/Root/oneOf"}},
		"openapi:schema/not":    {Reason: ir.ReasonValidationOnly, Value: ir.RawValue(`{"$ref":"#/sub"}`), Provenance: ir.Provenance{Source: 0, Pointer: "/components/schemas/Root"}},
		"openapi:if-then-else": {
			Reason:     ir.ReasonValidationOnly,
			Value:      ir.RawValue(`{"if":{"$ref":"#/sub"},"then":{"const":{"mapping":{"d":"#/disc"}}}}`),
			Provenance: ir.Provenance{Source: 0, Pointer: "/components/schemas/Root"},
		},
		"openapi:contains": {
			Reason:     ir.ReasonValidationOnly,
			Value:      ir.RawValue(`{"contains":{"$ref":"#/sub"}}`),
			Provenance: ir.Provenance{Source: 0, Pointer: "/components/schemas/Root"},
		},
		"openapi:discriminator": {
			Reason:     ir.ReasonDegradedLowering,
			Value:      ir.RawValue(`{"propertyName":"k","mapping":{"d":"#/disc"},"defaultMapping":"#/def"}`),
			Provenance: ir.Provenance{Source: 0, Pointer: "/components/schemas/Root"},
		},
		"openapi:disc-bad-mapping": {
			Reason:     ir.ReasonDegradedLowering,
			Value:      ir.RawValue(`{"propertyName":"k","mapping":"not-an-object"}`),
			Provenance: ir.Provenance{Source: 0, Pointer: "/components/schemas/Root/allOf/1/discriminator"},
		},
		"openapi:disc-wrong-ref": {
			Reason:     ir.ReasonDegradedLowering,
			Value:      ir.RawValue(`{"propertyName":"k","mapping":{"d":"#/wrong"},"defaultMapping":"#/wrong"}`),
			Provenance: ir.Provenance{Source: 0, Pointer: "/components/schemas/Root/allOf/1/discriminator"},
		},
		"openapi:root-collapsed": {
			Reason:     ir.ReasonValidationOnly,
			Value:      ir.RawValue(`{"$ref":"#/sub"}`),
			Provenance: ir.Provenance{Source: 0, Pointer: ""},
		},
	}

	doc = &ir.Document{
		Types: ir.TypeRegistry{
			rootModelID: root,
			subID:       anonModel(subID),
			discID:      anonModel(discID),
			defID:       anonModel(defID),
			otherID:     anonModel(otherID),
		},
	}

	landings := map[schema.UnmodeledTargetSite][]schema.UnmodeledTarget{
		{Source: 0, Pointer: "/components/schemas/Root/allOf/0"}:                    {{ID: subID, Path: "/$ref", Ref: "#/sub"}},
		{Source: 0, Pointer: "/components/schemas/Root/allOf/0/not"}:                {{ID: subID, Path: "/$ref", Ref: "#/sub"}},
		{Source: 0, Pointer: "/components/schemas/Root/allOf/0/allOf/1/if"}:         {{ID: subID, Path: "/$ref", Ref: "#/sub"}},
		{Source: 0, Pointer: "/components/schemas/Root/allOf/0/contains"}:           {{ID: subID, Path: "/$ref", Ref: "#/sub"}},
		{Source: 0, Pointer: "/components/schemas/Root/allOf/bad/not"}:              {{ID: otherID, Path: "/$ref", Ref: "#/other"}},
		{Source: 0, Pointer: "/components/schemas/Root/not"}:                        {{ID: subID, Path: "/$ref", Ref: "#/sub"}},
		{Source: 0, Pointer: "/components/schemas/Root/oneOf/0"}:                    {{ID: subID, Path: "/$ref", Ref: "#/sub"}},
		{Source: 0, Pointer: "/components/schemas/Root/allOf/1/not"}:                {{ID: subID, Path: "/$ref", Ref: "#/sub"}},
		{Source: 0, Pointer: "/components/schemas/Root/allOf/1"}:                    {{ID: discID, Path: "/mapping/d", Ref: "#/disc", Discriminator: true}},
		{Source: 0, Pointer: "/components/schemas/Root/properties/z/discriminator"}: {{ID: otherID, Path: "/mapping/d", Ref: "#/disc", Discriminator: true}},
		{Source: 0, Pointer: "/components/schemas/Root/allOf/1/discriminator"}: {
			{ID: discID, Path: "/mapping/d", Ref: "#/disc", Discriminator: true},
			{ID: defID, Path: "/defaultMapping", Ref: "#/def", Discriminator: true},
			{ID: discID, Path: "/unexpected", Ref: "#/disc", Discriminator: true},
		},
	}

	assert.True(t, openapi.AttachUnmodeledTargets(t.Context(), doc, landings))

	assert.Empty(t, root.Unmodeled["openapi:empty"].Targets)
	assert.Empty(t, root.Unmodeled["openapi:num"].Targets)
	assert.Empty(t, root.Unmodeled["openapi:other-src"].Targets)
	assert.Empty(t, root.Unmodeled["openapi:plain-obj"].Targets)
	assert.Empty(t, root.Unmodeled["openapi:unrelated-str"].Targets)
	assert.Empty(t, root.Unmodeled["openapi:longer-base"].Targets)
	assert.Empty(t, root.Unmodeled["openapi:bad-str"].Targets)
	assert.Empty(t, root.Unmodeled["openapi:bad-obj"].Targets)
	assert.Empty(t, root.Unmodeled["openapi:miss-str"].Targets)
	assert.Empty(t, root.Unmodeled["openapi:disc-bad-mapping"].Targets)
	assert.Empty(t, root.Unmodeled["openapi:disc-wrong-ref"].Targets)
	assert.Empty(t, root.Unmodeled["openapi:root-collapsed"].Targets)
	assert.Equal(t, map[jsontext.Pointer]ir.TypeID{"": subID}, root.Unmodeled["openapi:$ref"].Targets)
	assert.Equal(t, map[jsontext.Pointer]ir.TypeID{"": subID}, root.Unmodeled["openapi:$dynamicRef"].Targets)
	assert.Equal(t, map[jsontext.Pointer]ir.TypeID{"": subID}, root.Unmodeled["openapi:exact-str"].Targets)
	assert.Equal(t, map[jsontext.Pointer]ir.TypeID{"/$ref": subID}, root.Unmodeled["openapi:not"].Targets)
	assert.Equal(t, map[jsontext.Pointer]ir.TypeID{"/not/$ref": subID}, root.Unmodeled["openapi:residue"].Targets)
	assert.Equal(t, map[jsontext.Pointer]ir.TypeID{"/0/$ref": subID}, root.Unmodeled["openapi:arr"].Targets)
	assert.Equal(t, map[jsontext.Pointer]ir.TypeID{"/$ref": subID}, root.Unmodeled["openapi:schema/not"].Targets)
	assert.Equal(t, map[jsontext.Pointer]ir.TypeID{"/if/$ref": subID}, root.Unmodeled["openapi:if-then-else"].Targets)
	assert.Equal(t, map[jsontext.Pointer]ir.TypeID{"/contains/$ref": subID}, root.Unmodeled["openapi:contains"].Targets)
	assert.Equal(t, map[jsontext.Pointer]ir.TypeID{
		"/mapping/d":      discID,
		"/defaultMapping": defID,
	}, root.Unmodeled["openapi:discriminator"].Targets)

	// Stopped walks (truncated or cancelled) report false so pruning is skipped.
	truncatedStub := func(context.Context, any, string, ...ir.Visitor) (bool, error) { return true, nil }
	assert.False(t, openapi.AttachUnmodeledTargetsWith(t.Context(), doc, landings, truncatedStub))
	cancelledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	assert.False(t, openapi.AttachUnmodeledTargets(cancelledCtx, doc, landings))
}

// TestSeedDiscardedLandings_SeedsDroppedProvenances pins seedDiscardedLandings
// across empty drops, exact and descendant dropped sites (including
// document-root ""), and untouched live sites.
func TestSeedDiscardedLandings_SeedsDroppedProvenances(t *testing.T) {
	t.Parallel()
	const (
		droppedExact ir.TypeID = "type/anonymous/dropped-exact"
		droppedChild ir.TypeID = "type/anonymous/dropped-child"
		droppedRoot  ir.TypeID = "type/anonymous/dropped-root"
		liveOther    ir.TypeID = "type/anonymous/live-other"
		liveSrc      ir.TypeID = "type/anonymous/live-src"
	)
	landings := map[schema.UnmodeledTargetSite][]schema.UnmodeledTarget{
		{Source: 0, Pointer: "/components/schemas/A/not"}:        {{ID: droppedExact, Path: "/$ref", Ref: "#/a"}},
		{Source: 0, Pointer: "/components/headers/H/schema/not"}: {{ID: droppedChild, Path: "/$ref", Ref: "#/b"}},
		{Source: 0, Pointer: "/components/schemas/Live/not"}:     {{ID: liveOther, Path: "/$ref", Ref: "#/c"}},
		{Source: 1, Pointer: "/components/schemas/A/not"}:        {{ID: liveSrc, Path: "/$ref", Ref: "#/d"}},
		{Source: 2, Pointer: "/components/schemas/B/not"}:        {{ID: droppedRoot, Path: "/$ref", Ref: "#/e"}},
	}

	// Fast path: no dropped sites seeds nothing.
	discarded := map[ir.TypeID]bool{}
	openapi.SeedDiscardedLandings(discarded, landings, nil)
	assert.Empty(t, discarded)

	// Dropped provenances seed exact and descendant sites only.
	openapi.SeedDiscardedLandings(
		discarded,
		landings,
		[]ir.Provenance{
			{Source: 0, Pointer: "/components/schemas/A/not"},
			{Source: 0, Pointer: "/components/headers/H/schema"},
			{Source: 2, Pointer: ""},
		},
	)
	assert.Equal(t, map[ir.TypeID]bool{
		droppedExact: true,
		droppedChild: true,
		droppedRoot:  true,
	}, discarded)
}

// TestCompile_UnreferencedComponentDiscriminatorTargets pins that an
// unreferenced components entry holding a schema with discriminator.mapping
// reserves each target schema before Finish and populates Targets on the
// retained Unmodeled entry before pruning.
func TestCompile_UnreferencedComponentDiscriminatorTargets(t *testing.T) {
	t.Parallel()
	const spec = `openapi: 3.1.0
info: {title: T, version: "1"}
paths: {}
components:
  schemas:
    Cat:
      type: object
      properties: {kind: {type: string}}
    Holder:
      type: object
      $defs:
        Hidden:
          type: object
          properties: {kind: {type: string}}
  responses:
    Unused:
      description: unused response carrying a discriminated schema
      content:
        application/json:
          schema:
            type: object
            properties: {kind: {type: string}}
            discriminator:
              propertyName: kind
              mapping:
                cat: '#/components/schemas/Cat'
                hidden: '#/components/schemas/Holder/$defs/Hidden'
`
	doc, diags, err := openapi.New().Compile(t.Context(), []compilers.Source{openapitest.SourceOf(spec)}, compilers.Options{})
	require.NoError(t, err)
	require.NotNil(t, doc)
	openapitest.RequireNoErrorDiags(t, diags)

	const (
		catID    ir.TypeID = "type/openapi/components/schemas/Cat"
		hiddenID ir.TypeID = "type/anonymous/components/schemas/Holder/$defs/Hidden"
	)
	assert.Contains(t, doc.Types, catID, "component schema target stays in the type registry")
	assert.Contains(t, doc.Types, hiddenID, "anonymous $defs target routed from an unreferenced component discriminator is reserved and kept")

	kept, ok := doc.Unmodeled["openapi:components/responses/Unused"]
	require.True(t, ok, "unreferenced response is retained under Document.Unmodeled")
	assert.Equal(t, map[jsontext.Pointer]ir.TypeID{
		"/content/application~1json/schema/discriminator/mapping/cat":    catID,
		"/content/application~1json/schema/discriminator/mapping/hidden": hiddenID,
	}, kept.Targets)
}
