// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// TestOperationPathChecks_SeeOnlyThePathToTheField is the counting seam for each
// check pruning to what holds the nodes it reads, which changes no finding:
// however much a document holds beside its operations or inside one, the check
// is shown the same values.
func TestOperationPathChecks_SeeOnlyThePathToTheField(t *testing.T) {
	t.Parallel()
	operation := func(params ...ir.Parameter) *ir.Document {
		return &ir.Document{Services: []ir.Service{{Groups: []ir.OperationGroup{{
			Operations: []ir.Operation{{Params: params}},
		}}}}}
	}
	for name, check := range map[string]func(*ir.Document) walkCheck{
		"checkInteractions":      checkInteractions,
		"checkParamChoices":      checkParamChoices,
		"checkPrefixHeaders":     checkPrefixHeaders,
		"checkPrefixBindings":    checkPrefixBindings,
		"checkContentStreams":    checkContentStreams,
		"checkCatchAllEncodings": checkCatchAllEncodings,
		"checkIdempotency":       checkIdempotency,
		"checkWebhookRoutes":     checkWebhookRoutes,
		"checkEnums":             checkEnums,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			shown := func(doc *ir.Document) int {
				visitor, count := check(doc), 0
				ir.WalkDocument(doc, "document", ir.VisitFunc(func(value reflect.Value, at ir.WalkPath) bool {
					count++
					return visitor.visit(value, at)
				}))
				return count
			}

			plain := operation()
			richer := operation(ir.Parameter{ID: "property/a"}, ir.Parameter{ID: "property/b"})
			richer.Types = ir.TypeRegistry{"type/a": &ir.Primitive{}, "type/b": &ir.Primitive{}}
			assert.Equal(t, shown(plain), shown(richer))
		})
	}
}
