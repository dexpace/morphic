// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming

import (
	"fmt"

	"github.com/dexpace/morphic/ir"
)

// CodeCollision is the warning a target relays for each Meeting Resolve
// returns: two names of different words told apart in one scope
// (docs/emitters/refine/naming.md).
const CodeCollision = "emitters/naming/collision"

// Collision is the warning for meeting, placed at at, the member's place, and
// naming as related met, the place of the member whose claim on the name was
// chosen. Its message names both, the identifier each rendered and the symbol
// each was given, so two targets word it alike.
func Collision(meeting Meeting, at, met ir.Provenance) ir.Diagnostic {
	message := fmt.Sprintf("names of different words render alike in one scope: %q renders %q and is given %q, "+
		"beside %q, which renders %q and is given %q",
		meeting.Member.ID, meeting.Member.Rendered.Identifier, meeting.MemberSymbol,
		meeting.Met.ID, meeting.Met.Rendered.Identifier, meeting.MetSymbol)
	diagnostic := ir.NewDiagnostic(ir.SeverityWarning, CodeCollision, message, at)
	diagnostic.Related = []ir.Related{{Role: ir.RelatedChosen, Provenance: met}}
	return diagnostic
}
