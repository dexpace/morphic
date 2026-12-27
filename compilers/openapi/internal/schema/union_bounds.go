// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"context"
	"encoding/json/jsontext"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/ir"
)

// deferUnionBoundsCheck queues a settlement check on a closed Union holding
// Constraints so a union whose variants are all closed value sets (Literals or
// closed Enums) with every value refused by the union's Constraints draws one
// openapi/unsatisfiable-schema warning, matching boundsRefuseEveryMember on
// Enum.
func deferUnionBoundsCheck(loweringContext schemactx.Context, types *compilerkit.TypeInterner, union *ir.Union, pointer jsontext.Pointer) {
	if union.Constraints == nil || !union.Closed || len(union.Variants) == 0 {
		return
	}
	types.Defer(unionBoundsReading{loweringContext: loweringContext, id: union.ID, pointer: pointer})
}

// unionBoundsReading checks whether a closed Union's own Constraints refuse
// every value of every variant once all referenced types are settled.
type unionBoundsReading struct {
	loweringContext schemactx.Context
	id              ir.TypeID
	pointer         jsontext.Pointer
}

// Settle warns when every variant of the closed Union id is a closed finite
// value set whose every value is refused by the union's Constraints.
func (r unionBoundsReading) Apply(_ context.Context, registry ir.TypeRegistry, aliases *ir.AliasChainIndex) []ir.Diagnostic {
	union, ok := registry[r.id].(*ir.Union)
	if !ok || !union.Closed || union.Constraints == nil || len(union.Variants) == 0 {
		return nil
	}
	if !unionBoundsRefuseEveryVariant(r.loweringContext, registry, aliases, union) {
		return nil
	}
	return []ir.Diagnostic{r.loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, r.pointer,
		"the union and the bounds this schema writes share no value, every variant's value lying outside the bounds, so no "+
			"instance satisfies it; it lowered as the union as written, holding the bounds in its constraints — "+
			"widen the bounds or change the variants")}
}

// unionBoundsRefuseEveryVariant reports whether every variant of union is a
// non-nullable closed finite value set (Literal or closed Enum) whose every
// value is refused by union.Constraints within maxValueSetAdmissionJudgments,
// while union.Constraints itself admits at least one value of each checked kind.
func unionBoundsRefuseEveryVariant(loweringContext schemactx.Context, registry ir.TypeRegistry, aliases *ir.AliasChainIndex, union *ir.Union) bool {
	reader := enumBoundsReader(loweringContext)
	left := maxValueSetAdmissionJudgments
	checked := false
	for _, variant := range union.Variants {
		if variant.Type.Nullable {
			return false
		}
		target := throughAliases(aliases, variant.Type.Target)
		switch node := registry[target].(type) {
		case *ir.Literal:
			checked = true
			if !constraintRefusesValue(reader, union.Constraints, node.Value, &left) {
				return false
			}
			continue
		case *ir.Enum:
			if !node.Closed {
				return false
			}
			for _, member := range node.Members {
				checked = true
				if !constraintRefusesValue(reader, union.Constraints, member.Value, &left) {
					return false
				}
			}
			continue
		case *ir.Primitive, *ir.Scalar, *ir.Model, *ir.List, *ir.Map, *ir.Tuple, *ir.Union, *ir.External, *ir.Any:
		default:
		}
		return false
	}
	return checked
}

// constraintRefusesValue reports whether cons refuses val within *left
// judgments while cons itself admits at least one value of val.Kind.
func constraintRefusesValue(reader *ir.ValueChecker, cons *ir.Constraints, val ir.Value, left *int) bool {
	if ir.ConstraintsUnsatisfiable(cons, val.Kind) {
		return false
	}
	admission, used, ok := reader.CheckConstraintsWithin(cons, val, *left)
	*left -= used
	return ok && admission == ir.MatchInvalid
}
