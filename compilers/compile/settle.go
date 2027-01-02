// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package compile

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/dexpace/morphic/ir"
)

// A Settlement is a decision that reads nodes other lowerings intern. A walk
// lowers one declaration at a time, so mid-walk such a decision would follow
// declaration order (invariant 3). Deferred to Finish, it reads the registry
// whole.
type Settlement interface {
	// Settle may rewrite nodes already in reg, except an alias scalar or what a
	// chain reading takes from its Base target, which Finish refuses with
	// [AliasBaseRewritten] (compile/alias-base-rewritten). It must not remove a
	// node, which would leave every reference to it dangling, and adds one only
	// through Register, which holds a minted node to a namespace of its own, or
	// PrimitiveRef. aliases indexes reg's alias chains, one index for every
	// settlement. One settling many nodes asks ctx between them and returns once
	// it is done.
	Settle(ctx context.Context, reg ir.TypeRegistry, aliases *ir.AliasChainIndex) []ir.Diagnostic
}

// Defer queues settlement for Finish to settle. A nil settlement cannot be
// taken and is refused, as is one deferred after Finish, which would never be.
func (t *Types) Defer(settlement Settlement) { t.queue(&t.pending, "defer", settlement) }

// QueueSettlementBeforeDeferredOnes queues settlement for Finish to settle
// before every settlement Defer queued, whenever either was queued, and refuses
// what Defer refuses. It is for a settlement that finishes a node its lowering
// left open, because finishing it reads nodes not built yet, such as a field
// several declarations write: every settlement Defer queued then reads that
// node finished, whether it only reads it or rewrites it too.
func (t *Types) QueueSettlementBeforeDeferredOnes(settlement Settlement) {
	t.queue(&t.completing, "complete", settlement)
}

// queue appends settlement to settlements, which verb names, or refuses it as
// Defer documents.
func (t *Types) queue(settlements *[]Settlement, verb string, settlement Settlement) {
	if t.settled {
		t.refuse("%s rejected: the registry has already settled", verb)
		return
	}
	if settlement == nil {
		t.refuse("%s rejected: nil settlement", verb)
		return
	}
	*settlements = append(*settlements, settlement)
}

// settle takes every Settlement once, those QueueSettlementBeforeDeferredOnes
// queued first, each kind in the order queued, and returns their diagnostics,
// then an AliasBaseRewritten error for each alias a settlement changed
// (aliasDigests): the check that lets one alias index serve every settlement.
// It stops once ctx is done. A settlement changing the registry's size
// otherwise than Register and PrimitiveRef do is refused, a compiler bug; a
// swap of one node for another leaves its dangling references to
// passes.Validate and irverify.
func (t *Types) settle(ctx context.Context) []ir.Diagnostic {
	t.settled = true
	completing, deferred := t.completing, t.pending
	t.completing, t.pending = nil, nil
	if len(completing) == 0 && len(deferred) == 0 {
		return nil
	}
	if ctx.Err() != nil {
		return nil
	}
	pending := slices.Concat(completing, deferred)
	diags := make([]ir.Diagnostic, 0, len(pending))
	digests := newAliasDigests()
	digests.digestAliases(t.reg, maps.Keys(t.reg))
	aliases := ir.NewAliasChainIndex(t.reg.Lookup)
	for i, settlement := range pending {
		if (i > 0 || len(digests.baseNamed) > 0) && ctx.Err() != nil {
			return diags
		}
		before, minted := len(t.reg), t.minted
		diags = append(diags, settlement.Settle(ctx, t.reg, aliases)...)
		if after := len(t.reg); after != before+t.minted-minted {
			t.refuse("settlement %T changed the registry from %d to %d nodes, having registered %d; "+
				"a settlement rewrites nodes the registry holds, and adds one only through Register or PrimitiveRef",
				settlement, before, after, t.minted-minted)
		}
		digests.digestAliases(t.reg, slices.Values(t.registered))
		t.registered = t.registered[:0]
	}
	if len(digests.baseNamed) == 0 || ctx.Err() != nil {
		return diags
	}
	if rewritten := digests.rewrittenAliases(t.reg); len(rewritten) > 0 {
		settlementDescription := settlementNames(pending)
		for _, alias := range rewritten {
			diags = append(diags, ir.NewDiagnostic(ir.SeverityError, AliasBaseRewritten,
				"internal: "+settlementDescription+" rewrote the alias "+string(alias)+", or what a reading of its chain takes from "+
					"the node its Base names, which every reader of an alias chain reads once for the settlements",
				ir.Provenance{Source: ir.NoSource}))
		}
	}
	return diags
}

// settlementNames describes the concrete type or types of the settlements that
// ran before an alias rewrite was detected, sorted and deduplicated when more
// than one ran.
func settlementNames(ran []Settlement) string {
	if len(ran) == 1 {
		return fmt.Sprintf("settlement %T", ran[0])
	}
	names := make([]string, len(ran))
	for i, settlement := range ran {
		names[i] = fmt.Sprintf("%T", settlement)
	}
	slices.Sort(names)
	names = slices.Compact(names)
	if len(names) == 1 {
		return "settlement " + names[0]
	}
	return "one of the settlements (" + strings.Join(names, ", ") + ")"
}
