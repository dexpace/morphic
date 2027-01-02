// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package generation

import (
	"context"

	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
)

// RunBuiltBy is Run building the plan through build.
func RunBuiltBy(ctx context.Context, configured ConfiguredTargets, document *ir.Document,
	build func(*ir.Document, *irfacts.Index, plan.Policy) (*plan.Plan, []ir.Diagnostic),
) (Result, error) {
	return run(ctx, configured, document, build)
}

// Policy returns the policy c builds its plan under.
func (c ConfiguredTargets) Policy() plan.Policy { return c.policy }
