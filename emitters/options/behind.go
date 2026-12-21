// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pathquote"
)

// leaf is a value the upgrade report compares whole, at its JSON pointer.
type leaf struct {
	pointer jsontext.Pointer
	value   jsontext.Value
}

// moved is a pointer at which two decodes hold different leaves: before,
// under the stated version's defaults, and after, under the last's. Either is
// nil where that decode holds no leaf there, a default added or removed.
type moved struct {
	pointer       jsontext.Pointer
	segments      []string
	before, after jsontext.Value
}

// upgradeReport returns one info finding coded behindCode for each leaf at
// which stated and current differ, by pointer (docs/emitters/contract/options.md).
// stated is the configuration decoded over its version's defaults, current
// over the last version's, so a setting the configuration writes is alike in
// both and only a default that moved differs. A value that does not encode is
// an error rather than a report with a hole.
func upgradeReport[T any](stated, current T, statedVersion, last int, behindCode string) ([]ir.Diagnostic, error) {
	before, beforeErr := leavesOf(stated)
	after, afterErr := leavesOf(current)
	if err := errors.Join(beforeErr, afterErr); err != nil {
		return nil, fmt.Errorf("upgrade report from options version %d: %w", statedVersion, err)
	}

	changes := movedLeaves(before, after)
	diagnostics := make([]ir.Diagnostic, 0, len(changes))
	for _, change := range changes {
		diagnostics = append(diagnostics, ir.NewDiagnostic(ir.SeverityInfo, behindCode,
			fmt.Sprintf("%s: %s at options version %d, the one stated, and %s at version %d, the current one",
				pathquote.Quote(string(change.pointer)), describeDefault(change.before), statedVersion,
				describeDefault(change.after), last),
			ir.Provenance{Source: ir.NoSource}))
	}
	return diagnostics, nil
}

// leavesOf encodes value and reads it once, token by token, to its leaves: an
// object is read member by member, and anything else is a leaf compared whole,
// at the pointer the decoder names. The decoder keeps the stack, so a value's
// depth costs no call depth and no subtree is read twice.
func leavesOf(value any) ([]leaf, error) {
	// An encoding error leaves the loop unentered; the bytes the encoder wrote
	// decode, so the loop ends at io.EOF, and any other error ends it as one.
	encoded, err := json.Marshal(value, json.Deterministic(true))
	decoder := jsontext.NewDecoder(bytes.NewReader(encoded))
	var leaves []leaf
	for err == nil {
		kind := decoder.PeekKind()
		switch container, read := decoder.StackIndex(decoder.StackDepth()); {
		case kind == '{' || kind == '}', container == '{' && read%2 == 0:
			// An object opens or closes, or a member's name comes next.
			_, err = decoder.ReadToken()
		default:
			var found jsontext.Value
			if found, err = decoder.ReadValue(); err == nil {
				leaves = append(leaves, leaf{pointer: decoder.StackPointer(), value: found.Clone()})
			}
		}
	}
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return leaves, err
}

// movedLeaves returns each pointer at which before and after hold different
// leaves, or a leaf on one side only, in the report's order: by pointer,
// segment by segment, each unescaped segment by its bytes, a pointer before
// any it is a prefix of.
func movedLeaves(before, after []leaf) []moved {
	beforeAt, afterAt := leavesByPointer(before), leavesByPointer(after)
	pointers := maps.Clone(beforeAt)
	maps.Copy(pointers, afterAt)

	changes := make([]moved, 0, len(pointers))
	for pointer := range pointers {
		was, is := beforeAt[pointer], afterAt[pointer]
		if was != nil && is != nil && bytes.Equal(was, is) {
			continue
		}
		changes = append(changes, moved{
			pointer: pointer, segments: slices.Collect(pointer.Tokens()), before: was, after: is,
		})
	}
	slices.SortFunc(changes, func(a, b moved) int { return slices.Compare(a.segments, b.segments) })
	return changes
}

// leavesByPointer indexes leaves' values by their JSON pointer, which names one
// leaf each.
func leavesByPointer(leaves []leaf) map[jsontext.Pointer]jsontext.Value {
	byPointer := make(map[jsontext.Pointer]jsontext.Value, len(leaves))
	for _, each := range leaves {
		byPointer[each.pointer] = each.value
	}
	return byPointer
}

// describeDefault names a default as the report writes it, bounded.
func describeDefault(value jsontext.Value) string {
	if value == nil {
		return "no default"
	}
	return fmt.Sprintf("the default %.64q", string(value))
}
