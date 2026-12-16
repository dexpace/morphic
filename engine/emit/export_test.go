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
func RunBuiltBy(ctx context.Context, configured Configured, doc *ir.Document,
	build func(*ir.Document, *irfacts.DocumentFacts, plan.Policy) (*plan.Plan, []ir.Diagnostic),
) (Result, error) {
	return run(ctx, configured, doc, build)
}

// Policy returns the policy configured builds its plan under.
func (c Configured) Policy() plan.Policy { return c.policy }
