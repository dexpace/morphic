// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Member is one name to resolve in a scope. No function changes one, so it is
// safe for concurrent use.
type Member struct {
	// ID is the entity's ID, or the key of a symbol derived from one.
	ID string
	// Rendered is its identifier, bare, with what shaped it; Inferred and
	// Suffixed order it.
	Rendered Rendered
	// Name is what the member was rendered from: its Neutral tells a collision,
	// and FromHint and Inferred order it.
	Name Name
	// Rank orders the members, ascending: the target's to give.
	Rank int
}

// Collision is a member that took a suffix because its rendered name is one
// another member of a different neutral name holds, and the symbol each was
// given. No function changes one, so it is safe for concurrent use.
type Collision struct {
	RenamedSymbol, ExistingSymbol string
	Renamed, Existing             Member
}

// Resolve names every member of one scope (docs/emitters/refine/naming.md),
// returning each member's Rendered with Identifier its symbol, which a member
// of a second scope takes, and the collisions sorted by the renamed member's
// ID. Ranks are named ascending, each in two passes: declared names before
// hints, of each the inferred or suffixed last, then by ID. The first gives
// each its escaped name where it is free, the second each other that name with
// the lowest free suffix, 2 up. It refuses, with [ErrInvalidScope], the zero
// scope and a member list it cannot name, and, with [ErrInvalidTables], the
// zero tables.
func Resolve(scope Scope, tables Tables, members []Member) (map[string]Rendered, []Collision, error) {
	if scope.compared == nil {
		return nil, nil, fmt.Errorf("a scope was not built by its constructor: %w", ErrInvalidScope)
	}
	if err := checkTables(tables); err != nil {
		return nil, nil, err
	}
	ordered := slices.SortedFunc(slices.Values(members), compareMembers)
	if err := checkMembers(ordered); err != nil {
		return nil, nil, err
	}
	state := resolution{
		scope:      scope,
		caseTables: tables.caseTables,
		holders:    make(map[string]Member, len(ordered)),
		next:       map[string]int{},
		symbols:    make(map[string]Rendered, len(ordered)),
	}
	for start := 0; start < len(ordered); {
		end := start + 1
		for end < len(ordered) && ordered[end].Rank == ordered[start].Rank {
			end++
		}
		state.nameRank(ordered[start:end])
		start = end
	}
	slices.SortFunc(state.collisions, func(left, right Collision) int { return strings.Compare(left.Renamed.ID, right.Renamed.ID) })
	return state.symbols, state.collisions, nil
}

// compareMembers orders members by rank, then a declared name before a hint,
// then an inferred or suffixed identifier after one that is neither, then by ID.
func compareMembers(left, right Member) int {
	return cmp.Or(
		cmp.Compare(left.Rank, right.Rank),
		compareFalseFirst(left.Name.FromHint, right.Name.FromHint),
		compareFalseFirst(isInferredOrSuffixed(left), isInferredOrSuffixed(right)),
		strings.Compare(left.ID, right.ID),
	)
}

// compareFalseFirst orders false before true.
func compareFalseFirst(left, right bool) int {
	switch {
	case left == right:
		return 0
	case right:
		return -1
	default:
		return 1
	}
}

// isInferredOrSuffixed reports whether the names of its characters or a
// heuristic of Render or RenderPathSegment gave member's identifier, or an
// earlier scope suffixed it. The name's own mark is read on the name as well as
// on what Render or RenderPathSegment returned, so a member rendered by other
// means is ordered alike.
func isInferredOrSuffixed(member Member) bool {
	return member.Name.Inferred != "" || member.Rendered.Inferred != "" || member.Rendered.Suffixed
}

// checkMembers refuses, in two sweeps over the members in order, an empty or
// repeated ID, and then an empty identifier or neutral name, so a list with
// two faults draws the first sweep's error whatever order it arrived in.
func checkMembers(ordered []Member) error {
	seen := make(map[string]struct{}, len(ordered))
	for _, member := range ordered {
		if member.ID == "" {
			return fmt.Errorf("a member has an empty ID: %w", ErrInvalidScope)
		}
		if _, repeated := seen[member.ID]; repeated {
			return fmt.Errorf("member ID %q is named twice: %w", member.ID, ErrInvalidScope)
		}
		seen[member.ID] = struct{}{}
	}
	for _, member := range ordered {
		if member.Rendered.Identifier == "" {
			return fmt.Errorf("member %q has no identifier: %w", member.ID, ErrInvalidScope)
		}
		if member.Name.Neutral == "" {
			return fmt.Errorf("member %q has no neutral name: %w", member.ID, ErrInvalidScope)
		}
	}
	return nil
}

// resolution is one Resolve call's state: who holds each key as the scope
// compares names, the next suffix to try for each stem, and what is named so
// far.
type resolution struct {
	scope      Scope
	caseTables CaseTables
	holders    map[string]Member
	next       map[string]int
	symbols    map[string]Rendered
	collisions []Collision
}

// pending is a member pass one could not name, with its escaped name and key.
type pending struct {
	base, key string
	member    Member
}

// nameRank names one rank's members, ordered, in its two passes.
func (state *resolution) nameRank(rank []Member) {
	var waiting []pending
	for _, member := range rank {
		base, key := state.scope.escaped(member.Rendered.Identifier)
		if state.unavailable(key) {
			waiting = append(waiting, pending{member: member, base: base, key: key})
			continue
		}
		state.give(member, base, key, false /* suffixed */)
	}
	for _, postponed := range waiting {
		symbol, key := state.suffixed(postponed.base, postponed.key)
		if holder, held := state.holders[postponed.key]; held && holder.Name.Neutral != postponed.member.Name.Neutral {
			state.collisions = append(state.collisions, Collision{
				Renamed: postponed.member, Existing: holder, RenamedSymbol: symbol, ExistingSymbol: state.symbols[holder.ID].Identifier,
			})
		}
		state.give(postponed.member, symbol, key, true /* suffixed */)
	}
}

// unavailable reports whether a member holds key or the scope reserves it.
func (state *resolution) unavailable(key string) bool {
	_, held := state.holders[key]
	_, reserved := state.scope.reserved[key]
	return held || reserved
}

// give names member symbol, under key.
func (state *resolution) give(member Member, symbol, key string, suffixed bool) {
	state.holders[key] = member
	rendered := member.Rendered
	rendered.Identifier = symbol
	rendered.Suffixed = rendered.Suffixed || suffixed
	state.symbols[member.ID] = rendered
}

// suffixed returns base with the lowest numeric suffix, 2 up, whose key
// nothing holds and the scope does not reserve, and that key. The suffix
// follows "_" after a digit or a mark, which the grammar keeps in the word of
// the digit after it. The next suffix to try is kept per stem, keyed by the
// base's key and the separator, which the fold leaves as they are: a suffix
// once unavailable stays so. The search's bound is never reached: the base's
// own key is held or reserved and is no candidate.
func (state *resolution) suffixed(base, baseKey string) (string, string) {
	separator := ""
	if last, _ := utf8.DecodeLastRuneInString(base); state.caseTables.isDigitOrMark(last) {
		separator = "_"
	}
	stem := baseKey + separator
	suffix := max(state.next[stem], 2)
	candidate := base + separator + strconv.Itoa(suffix)
	key := state.scope.compared(candidate)
	bound := len(state.holders) + len(state.scope.reserved)
	for probes := 0; probes < bound && state.unavailable(key); probes++ {
		suffix++
		candidate = base + separator + strconv.Itoa(suffix)
		key = state.scope.compared(candidate)
	}
	state.next[stem] = suffix + 1
	return candidate, key
}
