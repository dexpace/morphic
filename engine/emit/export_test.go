// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emit

import (
	"context"

	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
)

// RunBuiltBy is Run building the plan through build.
func RunBuiltBy(ctx context.Context, bound BoundTargets, document *ir.Document,
	build func(*ir.Document, *irfacts.DocumentFacts, plan.Policy) (*plan.Plan, []ir.Diagnostic),
) (Result, error) {
	return run(ctx, bound, document, build)
}

// Policy returns the policy bound builds its plan under.
func (c BoundTargets) Policy() plan.Policy { return c.policy }
