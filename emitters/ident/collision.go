// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident

import (
	"fmt"

	"github.com/dexpace/morphic/ir"
)

// CodeCollision is the warning a target relays for each Collision Resolve
// returns: two names of different words told apart in one scope
// (docs/emitters/refine/naming.md).
const CodeCollision = "emitters/ident/collision"

// CollisionDiagnostic is the warning for collision, placed at at, the renamed
// member's place, and naming as related existing, the place of the member whose
// claim on the name was chosen. Its message names both, the identifier each
// rendered and the symbol each was given, so two targets word it alike.
func CollisionDiagnostic(collision Collision, at, existing ir.Provenance) ir.Diagnostic {
	message := fmt.Sprintf("two names collide in one scope: %q renders %q and is given %q, "+
		"beside %q, which renders %q and is given %q",
		collision.Renamed.ID, collision.Renamed.Rendered.Identifier, collision.AssignedSymbol,
		collision.Existing.ID, collision.Existing.Rendered.Identifier, collision.ExistingSymbol)
	diagnostic := ir.NewDiagnostic(ir.SeverityWarning, CodeCollision, message, at)
	diagnostic.Related = []ir.Related{{Role: ir.RelatedPrevailing, Provenance: existing}}
	return diagnostic
}
