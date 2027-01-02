// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/naming"
	"github.com/dexpace/morphic/ir"
)

func TestCollision_NamesBothEntitiesAndWhatEachWasGiven(t *testing.T) {
	t.Parallel()
	_, meetings, err := naming.Resolve(scopeOf(t, naming.Folded, "Straße"), tablesOf(t),
		[]naming.Member{member("type/a", "Straße", "straße"), member("type/b", "Strasse_", "strasse_x")})
	require.NoError(t, err)
	require.Len(t, meetings, 1)
	at := ir.Provenance{Source: 0, Node: "type/b"}
	met := ir.Provenance{Source: 0, Node: "type/a"}
	diagnostic := naming.Collision(meetings[0], at, met)
	assert.Equal(t, ir.SeverityWarning, diagnostic.Severity)
	assert.Equal(t, naming.CodeCollision, diagnostic.Code)
	assert.Equal(t, at, diagnostic.Provenance)
	assert.Equal(t, []ir.Related{{Role: ir.RelatedPrevailing, Provenance: met}}, diagnostic.Related)
	assert.Equal(t, `two names collide in one scope: "type/b" renders "Strasse_" and is given "Strasse_2", `+
		`beside "type/a", which renders "Straße" and is given "Straße_"`, diagnostic.Message,
		"the other member's symbol, an escape, is not what it rendered")
}
