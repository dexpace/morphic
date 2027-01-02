// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"fmt"
	"go/types"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// registryChecks are the checks that range over a document's registries and
// tables themselves rather than through the walk.
var registryChecks = []func(*ir.Document) []Violation{
	checkRegistryKeys, checkIDs, checkMemberIDs, checkPrimitiveIDs, checkPrimitiveKinds, checkAuthKinds, checkModelEnums, checkVersions, checkEnumMemberKinds,
	checkUnresolvedSchemes, checkOAuthScopes, checkUnions, checkDiscriminatorRoutes, checkAffectedNodes, checkMaps, checkMapKeys, checkCatchAlls,
	checkBoundKinds, checkRequires, checkVersion, checkDocument,
}

// registryCheckName is a registryChecks entry's function name, without its
// package path.
func registryCheckName(check func(*ir.Document) []Violation) string {
	full := runtime.FuncForPC(reflect.ValueOf(check).Pointer()).Name()
	_, name, _ := strings.CutLast(full, ".")
	return name
}

// TestRegistryChecks_ListsEveryRegistryCheck holds registryChecks to every
// function shaped like one, Verify aside, so a check written later is held to
// the cost the test below pins.
func TestRegistryChecks_ListsEveryRegistryCheck(t *testing.T) {
	t.Parallel()
	listed := map[string]bool{}
	for _, check := range registryChecks {
		listed[registryCheckName(check)] = true
	}
	shape, err := verifyDecls(t).Named("Violation")
	require.NoError(t, err)
	var shaped []string
	for _, fn := range packageFuncs(t) {
		params, results := fn.sig.Params(), fn.sig.Results()
		if fn.name == "Verify" || fn.sig.Recv() != nil || params.Len() != 1 || results.Len() != 1 {
			continue
		}
		doc, isPtr := params.At(0).Type().(*types.Pointer)
		list, isSlice := results.At(0).Type().(*types.Slice)
		if isPtr && types.TypeString(doc.Elem(), nil) == irPath+".Document" &&
			isSlice && types.Identical(list.Elem(), shape) {
			shaped = append(shaped, fn.name)
		}
	}
	for _, name := range shaped {
		assert.True(t, listed[name], "%s is shaped like a registry check but is not in registryChecks", name)
	}
	assert.Len(t, listed, len(shaped), "registryChecks lists each check once, and only functions shaped like one")
}

// TestRegistryChecks_ACleanEntryCostsNothing holds every registry check to a
// cost that does not grow with the entries it ranges over when none has
// anything to report: no path is spelled for an entry before there is a
// violation to place there, and a model's or a flow's collection is read into
// one map the check empties for each rather than one of its own. Twice the
// entries must cost no more, past the index of 100 from which strconv builds
// the string an index spells. It is not run in parallel: AllocsPerRun measures
// the process.
func TestRegistryChecks_ACleanEntryCostsNothing(t *testing.T) {
	few, many := cleanRegistry(100), cleanRegistry(200)
	checks := map[string]func(*ir.Document) []Violation{
		"declarationViolations": func(doc *ir.Document) []Violation { return declarationViolations(doc.IDSpaces) },
	}
	for _, check := range registryChecks {
		checks[registryCheckName(check)] = check
	}
	for name, check := range checks {
		require.Empty(t, check(many), "%s: the fixture is clean, or what is measured is a report", name)
		assert.Equal(t,
			testing.AllocsPerRun(10, func() { _ = check(few) }),
			testing.AllocsPerRun(10, func() { _ = check(many) }),
			"%s: twice the entries cost more", name)
	}
}

// cleanRegistry returns a sound document holding n of each entry a registry
// check ranges over, beside a few primitives and named scalars: a model with
// more properties and RequiredProperties entries than a map holds unallocated, unions, a
// map, a model, a map and an enum each holding a bound of its kind, an enum
// whose members sit beneath a path longer than a string built on the stack
// holds, discriminators spelling no route twice, one over more type names than
// a map holds unallocated, an OAuth scheme with as many scopes, a server, a
// declared namespace and a source.
func cleanRegistry(count int) *ir.Document {
	doc := &ir.Document{
		IRVersion: ir.IRVersion,
		Types:     ir.TypeRegistry{},
		Auth:      map[ir.AuthID]ir.AuthScheme{},
		Servers:   map[ir.ServerID]ir.Server{},
		IDSpaces:  map[string][]string{},
		Services:  []ir.Service{{ID: "service/x"}},
	}
	for _, kind := range []ir.PrimitiveKind{ir.PrimitiveString, ir.PrimitiveInt32, ir.PrimitiveBool} {
		doc.Types[ir.PrimitiveTypeID(kind)] = &ir.Primitive{
			ID: ir.PrimitiveTypeID(kind), PrimitiveKind: kind, Provenance: ir.Provenance{Source: ir.NoSource},
		}
	}
	tagged := make([]ir.Variant, 0, 12)
	for j := range 12 {
		named := &ir.Scalar{ID: ir.TypeID(fmt.Sprintf("type/x/Named%d", j)), Name: ir.Naming{Source: fmt.Sprintf("Named%d", j)}}
		doc.Types[named.ID] = named
		tagged = append(tagged, ir.Variant{Type: ir.TypeRef{Target: named.ID}})
	}
	for i := range count {
		suffix := fmt.Sprintf("%04d", i)
		model := &ir.Model{ID: ir.TypeID("type/x/M" + suffix), Constraints: &ir.Constraints{MinProperties: new(int64(1))}}
		model.Discriminator = &ir.Discriminator{
			Mapping: map[string]ir.TypeID{"m": model.ID}, DecodeOnlyRoutes: map[string]ir.TypeID{"M": model.ID},
		}
		for j := range 12 {
			model.Properties = append(model.Properties, ir.Property{WireName: fmt.Sprintf("own%d", j)})
			model.RequiredProperties = append(model.RequiredProperties, fmt.Sprintf("inherited%d", j))
		}
		enumPath := "components/schemas/Enumeration" + suffix
		enum := &ir.Enum{ID: ir.TypeID("type/x/" + enumPath), ValueType: ir.PrimitiveString, Members: []ir.EnumMember{
			{ID: ir.EnumMemberID("enum-member/x/" + enumPath + "/a"), Value: ir.Value{Kind: ir.ValueString, String: "a"}},
			{ID: ir.EnumMemberID("enum-member/x/" + enumPath + "/b"), Value: ir.Value{Kind: ir.ValueString, String: "b"}},
		}, Constraints: &ir.Constraints{MaxLength: new(int64(1))}}
		for _, typeDef := range []ir.TypeDef{
			model, enum,
			&ir.Union{ID: ir.TypeID("type/x/U" + suffix), Variants: []ir.Variant{{}}},
			&ir.Union{
				ID: ir.TypeID("type/x/Tagged" + suffix), WireTagged: true, Variants: tagged,
				Discriminator: &ir.Discriminator{PropertyName: "kind", DecodeOnlyRoutes: map[string]ir.TypeID{"e": "type/x/Named0"}},
			},
			&ir.Map{ID: ir.TypeID("type/x/Map" + suffix), Constraints: &ir.Constraints{MaxProperties: new(int64(1))}},
		} {
			doc.Types[typeDef.Common().ID] = typeDef
		}
		flow := ir.OAuthFlow{Kind: "client_credentials"}
		for j := range 12 {
			flow.Scopes = append(flow.Scopes, ir.OAuthScope{Name: fmt.Sprintf("scope%d", j)})
		}
		scheme := ir.AuthID("auth/x/S" + suffix)
		doc.Auth[scheme] = ir.AuthScheme{ID: scheme, Kind: ir.AuthKindOAuth2, Flows: []ir.OAuthFlow{flow}}
		server := ir.ServerID("server/x/S" + suffix)
		doc.Servers[server] = ir.Server{ID: server}
		doc.IDSpaces[ir.IDKindType] = append(doc.IDSpaces[ir.IDKindType], "s"+suffix)
		doc.Sources = append(doc.Sources, ir.SourceInfo{Format: "openapi@3.1", Hash: strings.Repeat("0", sha256HexLen)})
	}
	return doc
}
