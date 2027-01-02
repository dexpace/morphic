// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/ident"
	"github.com/dexpace/morphic/ir"
)

func TestCollisionDiagnostic_NamesBothEntitiesAndWhatEachWasGiven(t *testing.T) {
	t.Parallel()
	_, collisions, err := ident.Resolve(scopeOf(t, ident.Folded, "Straße"), tablesOf(t),
		[]ident.Member{member("type/a", "Straße", "straße"), member("type/b", "Strasse_", "strasse_x")})
	require.NoError(t, err)
	require.Len(t, collisions, 1)
	at := ir.Provenance{Source: 0, Node: "type/b"}
	existing := ir.Provenance{Source: 0, Node: "type/a"}
	diagnostic := ident.CollisionDiagnostic(collisions[0], at, existing)
	assert.Equal(t, ir.SeverityWarning, diagnostic.Severity)
	assert.Equal(t, ident.CodeCollision, diagnostic.Code)
	assert.Equal(t, at, diagnostic.Provenance)
	assert.Equal(t, []ir.Related{{Role: ir.RelatedPrevailing, Provenance: existing}}, diagnostic.Related)
	assert.Equal(t, `two names collide in one scope: "type/b" renders "Strasse_" and is given "Strasse_2", `+
		`beside "type/a", which renders "Straße" and is given "Straße_"`, diagnostic.Message,
		"the other member's symbol, an escape, is not what it rendered")
}
