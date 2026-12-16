// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/dexpace/morphic/ir"
)

// leaf is a value the upgrade report compares whole, at the unescaped
// segments of its JSON pointer.
type leaf struct {
	segments []string
	value    jsontext.Value
}

// moved is a leaf whose value differs between two decodes: before, under the
// stated version's defaults, and after, under the last's. Either is nil where
// that decode holds no leaf there, a default added or removed.
type moved struct {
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
			fmt.Sprintf("%.64q: %s at options version %d, the one stated, and %s at version %d, the current one",
				jsonPointer(change.segments), describeDefault(change.before), statedVersion,
				describeDefault(change.after), last),
			ir.Provenance{Source: ir.NoSource}))
	}
	return diagnostics, nil
}

// leavesOf encodes value and walks it to its leaves: an object is walked
// member by member, and anything else is a leaf compared whole. The walk keeps
// its own stack, so a value's depth costs no call depth.
func leavesOf(value any) ([]leaf, error) {
	encoded, err := json.Marshal(value, json.Deterministic(true))
	if err != nil {
		return nil, err
	}
	var leaves []leaf
	stack := []leaf{{value: encoded}}
	for len(stack) > 0 && err == nil {
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if top.value.Kind() != '{' {
			leaves = append(leaves, top)
			continue
		}
		// The encoder wrote these bytes, so they decode; an error stops the
		// walk rather than leaving a hole in it.
		var members map[string]jsontext.Value
		err = json.Unmarshal(top.value, &members)
		for name, member := range members {
			stack = append(stack, leaf{segments: append(slices.Clip(top.segments), name), value: member})
		}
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

	var changes []moved
	for pointer, either := range pointers {
		was, is := beforeAt[pointer].value, afterAt[pointer].value
		if was != nil && is != nil && bytes.Equal(was, is) {
			continue
		}
		changes = append(changes, moved{segments: either.segments, before: was, after: is})
	}
	slices.SortFunc(changes, func(a, b moved) int { return slices.Compare(a.segments, b.segments) })
	return changes
}

// leavesByPointer indexes leaves by their JSON pointer, which names one leaf
// each.
func leavesByPointer(leaves []leaf) map[string]leaf {
	byPointer := make(map[string]leaf, len(leaves))
	for _, each := range leaves {
		byPointer[jsonPointer(each.segments)] = each
	}
	return byPointer
}

// jsonPointer spells segments as an RFC 6901 JSON pointer.
func jsonPointer(segments []string) string {
	escape := strings.NewReplacer("~", "~0", "/", "~1")
	var pointer strings.Builder
	for _, segment := range segments {
		pointer.WriteByte('/')
		pointer.WriteString(escape.Replace(segment))
	}
	return pointer.String()
}

// describeDefault names a default as the report writes it, bounded.
func describeDefault(value jsontext.Value) string {
	if value == nil {
		return "no default"
	}
	return fmt.Sprintf("the default %.64q", string(value))
}
