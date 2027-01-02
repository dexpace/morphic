// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestRefConjunction_KeysSayingNothingBesideARefLeaveItTheReference holds that a key
// saying nothing of the instance, a comment, an anchor or the schemas a
// reference reaches, makes no conjunction beside a $ref: a property names the
// target as a bare $ref does, and a component over a string is its alias.
func TestRefConjunction_KeysSayingNothingBesideARefLeaveItTheReference(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"$comment: c", "$anchor: a", "$defs: {D: {type: string}}"} {
		spec := admissionSpec("3.1.0", "", "Obj: {type: object, properties: {a: {type: string}}}",
			"Str: {type: string}",
			"Use: {$ref: '#/components/schemas/Str', "+key+"}",
			"H: {type: object, properties: {p: {$ref: '#/components/schemas/Obj', "+key+"}}}")
		doc, _ := compileUnrefused(t, spec)
		model := openapitest.RequireKind[*ir.Model](t, kindNode(t, doc, componentID("H")), key)
		require.Len(t, model.Properties, 1, key)
		assert.Equal(t, componentID("Obj"), model.Properties[0].Type.Target, "%s: the property names the target", key)
		use := openapitest.RequireKind[*ir.Scalar](t, kindNode(t, doc, componentID("Use")), "%s: the component is the alias", key)
		assert.Equal(t, componentID("Str"), use.Base.Target, key)
	}
}
