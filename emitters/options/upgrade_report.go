// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"unicode/utf8"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/jsonerror"
	"github.com/dexpace/morphic/pathquote"
)

const (
	// maxDefaultRunes bounds the runes the report quotes of one default, an
	// ellipsis at each cut end among them.
	maxDefaultRunes = 64
	// unwrittenDefault says what an encoding holding nothing at a place tells of
	// it: there is no default, or there is one the encoding leaves out, as
	// encode does at a zero and omitempty at an empty value.
	unwrittenDefault = "no default, or a false, zero or empty one,"
)

// upgradeReport returns one info finding coded behindCode for each default
// stated and current hold differently, by pointer
// (docs/emitters/contract/options.md). stated is written, the configuration at
// the current shape, decoded over its version's defaults, and current over the
// last version's, so a setting written is alike in both and only a default that
// moved differs. The two are compared as they encode, so the codec alone reads
// their types. A value that does not encode is an error rather than a report
// with a hole.
func upgradeReport[T any](written jsontext.Value, stated, current T, versionStated, lastVersion int, behindCode string) ([]ir.Diagnostic, error) {
	before, err := encode(stated)
	if err != nil {
		return nil, err
	}
	after, err := encode(current)
	if err != nil {
		return nil, err
	}
	return reportBetween(written, before, after, versionStated, lastVersion, behindCode)
}

// encode returns value's JSON text with each struct member at its zero left
// out, whatever its tag. A struct at its zero is itself left out by some tags, so
// writing its members' zeros beside it in the other of two texts would tell them
// apart where they are alike.
func encode(value any) (jsontext.Value, error) {
	text, err := json.Marshal(value, json.Deterministic(true), json.OmitZeroStructFields(true))
	return text, jsonerror.Describe(err)
}

// reportBetween returns upgradeReport's findings for the texts of the two
// decodes and of the configuration.
func reportBetween(written, before, after jsontext.Value, versionStated, lastVersion int, behindCode string) ([]ir.Diagnostic, error) {
	changes, err := changesBetween(written, before, after)
	if err != nil {
		return nil, err
	}
	diagnostics := make([]ir.Diagnostic, 0, len(changes))
	for _, change := range changes {
		beforeText, afterText := change.describe()
		diagnostics = append(diagnostics, ir.NewDiagnostic(ir.SeverityInfo, behindCode,
			fmt.Sprintf("%s: %s at options version %d, the one stated, and %s at version %d, the current one",
				pathquote.Quote(change.pointer), beforeText, versionStated, afterText, lastVersion),
			ir.Provenance{Source: ir.NoSource}))
	}
	return diagnostics, nil
}

// encodedPair is one place of a configuration, what the configuration writes
// there and what each of two texts holds there, as readTree reads each, nil for
// nothing.
type encodedPair struct {
	// pointer is the tail of the place's JSON pointer, all pathquote.Quote
	// reads of it, so that spelling a member's costs no more the deeper it is.
	pointer                string
	written, before, after any
}

// changesBetween returns each place before and after differ at that written
// does not set, by pointer: segment by segment, each unescaped segment by its
// bytes. It walks the texts together on a stack of its own, an object before
// and after both hold, or one alone does, member by member, and compares any
// other value whole, an object with no member that one alone holds among them.
func changesBetween(written, before, after jsontext.Value) ([]defaultChange, error) {
	writtenTree, err := readTree(written)
	if err != nil {
		return nil, err
	}
	beforeTree, err := readTree(before)
	if err != nil {
		return nil, err
	}
	afterTree, err := readTree(after)
	if err != nil {
		return nil, err
	}
	var changes []defaultChange
	pending := []encodedPair{{written: writtenTree, before: beforeTree, after: afterTree}}
	// No input reaches whole's error, so no branch returns it: the loop ends on it.
	for err == nil && len(pending) > 0 {
		pair := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if pair.isSet() {
			continue
		}
		if members, isObject := pair.members(); isObject {
			pending = append(pending, members...)
			continue
		}
		var change defaultChange
		if change, err = pair.whole(); err == nil && !bytes.Equal(change.before, change.after) {
			changes = append(changes, change)
		}
	}
	return changes, err
}

// isSet reports whether the configuration sets the place whole, by any value
// but an object, whose own members say what it sets.
func (p encodedPair) isSet() bool {
	_, isObject := p.written.(map[string]any)
	return p.written != nil && !isObject
}

// members returns the pairs beneath p, one for each member either object
// holds, last name first, so a stack pops them in order, and false where there
// is nothing to walk: neither an object on both sides nor an object with a
// member beside nothing.
func (p encodedPair) members() ([]encodedPair, bool) {
	before, beforeIsObject := p.before.(map[string]any)
	after, afterIsObject := p.after.(map[string]any)
	switch {
	case beforeIsObject && afterIsObject:
	case p.after == nil && len(before) > 0, p.before == nil && len(after) > 0:
	default:
		return nil, false
	}
	written, _ := p.written.(map[string]any)
	names := slices.AppendSeq(slices.Collect(maps.Keys(before)), maps.Keys(after))
	slices.Sort(names)
	names = slices.Compact(names)
	members := make([]encodedPair, 0, len(names))
	for _, name := range slices.Backward(names) {
		members = append(members, encodedPair{
			pointer: pointerTail(p.pointer, name), written: written[name], before: before[name], after: after[name],
		})
	}
	return members, true
}

// whole returns the texts of what p holds, not walking into either.
func (p encodedPair) whole() (defaultChange, error) {
	before, beforeErr := textOf(p.before)
	after, afterErr := textOf(p.after)
	// No input reaches either error, so no branch returns the first alone.
	return defaultChange{pointer: p.pointer, before: before, after: after}, cmp.Or(beforeErr, afterErr)
}

// pointerTail returns the end of the JSON pointer of the member called name
// beneath parent, itself such an end: one rune more than pathquote.Quote quotes
// whole, so that it quotes the end as it would the pointer.
func pointerTail(parent, name string) string {
	pointer := string(jsontext.Pointer(parent).AppendToken(name))
	start := len(pointer)
	for range pathquote.MaxRunes + 1 {
		_, size := utf8.DecodeLastRuneInString(pointer[:start])
		start -= size
	}
	return pointer[start:]
}

// defaultChange is a default two versions hold differently: the tail of its
// JSON pointer, and its text under each, nil where the encoding holds nothing
// there.
type defaultChange struct {
	pointer       string
	before, after jsontext.Value
}

// describe says what each version holds at the change. Two texts too long to
// quote whole are each cut around the first byte they differ at, so no two
// that differ read alike.
func (c defaultChange) describe() (before, after string) {
	var same int
	for same < min(len(c.before), len(c.after)) && c.before[same] == c.after[same] {
		same++
	}
	return describeDefault(c.before, same), describeDefault(c.after, same)
}

// describeDefault names a default for the report: text cut to what holds the
// byte at offset, or what nil, no text, tells.
func describeDefault(text jsontext.Value, offset int) string {
	if text == nil {
		return unwrittenDefault
	}
	return fmt.Sprintf("the default %q", excerpt(string(text), offset))
}

// excerpt returns text whole up to maxDefaultRunes runes, else as many of its
// runes, half of them before the byte at offset where it holds so many, with an
// ellipsis for what is cut at either end.
func excerpt(text string, offset int) string {
	if utf8.RuneCountInString(text) <= maxDefaultRunes {
		return text
	}
	start := offset
	for range maxDefaultRunes / 2 {
		_, size := utf8.DecodeLastRuneInString(text[:start])
		start -= size
	}
	end := start
	for range maxDefaultRunes - 2 {
		_, size := utf8.DecodeRuneInString(text[end:])
		end += size
	}
	excerpted := text[start:end]
	if start > 0 {
		excerpted = "…" + excerpted
	}
	if end < len(text) {
		excerpted += "…"
	}
	return excerpted
}
