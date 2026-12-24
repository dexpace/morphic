// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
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
	// it: there is no default, or there is one the encoding leaves out, which
	// omitzero does at a zero and omitempty at an empty value.
	unwrittenDefault = "no default, or a false, zero or empty one,"
)

// upgradeReport returns one info finding coded behindCode for each default
// stated and current hold differently, by pointer
// (docs/emitters/contract/options.md). stated is the configuration decoded over
// its version's defaults, current over the last version's, so a setting the
// configuration writes is alike in both and only a default that moved differs.
// The two are compared as they encode, so the codec alone reads their types. A
// value that does not encode is an error rather than a report with a hole.
func upgradeReport[T any](stated, current T, versionStated, lastVersion int, behindCode string) ([]ir.Diagnostic, error) {
	before, beforeErr := encode(stated)
	after, afterErr := encode(current)
	if err := cmp.Or(beforeErr, afterErr); err != nil {
		return nil, fmt.Errorf("upgrade report from options version %d: %w", versionStated, err)
	}
	return reportBetween(before, after, versionStated, lastVersion, behindCode)
}

// encode returns value's JSON text, the members of each object in one order at
// every depth, one held as raw JSON among them, so one value is one text.
func encode(value any) (jsontext.Value, error) {
	text, err := json.Marshal(value, json.Deterministic(true), jsontext.ReorderRawObjects(true))
	return text, jsonerror.Describe(err)
}

// reportBetween returns upgradeReport's findings for the texts of the two
// decodes.
func reportBetween(before, after jsontext.Value, versionStated, lastVersion int, behindCode string) ([]ir.Diagnostic, error) {
	changes, err := changesBetween(before, after)
	if err != nil {
		return nil, fmt.Errorf("upgrade report from options version %d: %w", versionStated, err)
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

// readMembers reads text: an object as a map[string]any of its members, each
// read so in turn, and any other value as its own jsontext.Value.
func readMembers(text jsontext.Value) (any, error) {
	var read any
	err := json.Unmarshal(text, &read, json.WithUnmarshalers(json.UnmarshalFromFunc(readAllButObjects)))
	return read, err
}

// readAllButObjects reads any value but an object as it is written, leaving an
// object to json, which reads its members through readAllButObjects in turn.
func readAllButObjects(decoder *jsontext.Decoder, read *any) error {
	if decoder.PeekKind() == '{' {
		return errors.ErrUnsupported
	}
	written, err := decoder.ReadValue()
	*read = written.Clone()
	return err
}

// encodedPair is one place of a configuration and what each of two texts holds
// there, as readMembers reads it, nil where the text holds nothing.
type encodedPair struct {
	// pointer is the tail of the place's JSON pointer, all pathquote.Quote
	// reads of it, so that spelling a member's costs no more the deeper it is.
	pointer       string
	before, after any
}

// changesBetween returns each place two texts differ at, by pointer: segment
// by segment, each unescaped segment by its bytes. It walks both together on a
// stack of its own, an object both hold, or one alone does, member by member,
// and compares any other value whole, an object with no member that one text
// alone holds among them.
func changesBetween(before, after jsontext.Value) ([]defaultChange, error) {
	beforeRead, beforeErr := readMembers(before)
	afterRead, afterErr := readMembers(after)
	err := cmp.Or(beforeErr, afterErr)
	var changes []defaultChange
	pending := []encodedPair{{before: beforeRead, after: afterRead}}
	for err == nil && len(pending) > 0 {
		pair := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if members, isObject := pair.members(); isObject {
			pending = append(pending, members...)
			continue
		}
		var change defaultChange
		if change, err = pair.whole(); !bytes.Equal(change.before, change.after) {
			changes = append(changes, change)
		}
	}
	return changes, err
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
	names := slices.AppendSeq(slices.Collect(maps.Keys(before)), maps.Keys(after))
	slices.Sort(names)
	names = slices.Compact(names)
	members := make([]encodedPair, 0, len(names))
	for _, name := range slices.Backward(names) {
		members = append(members, encodedPair{
			pointer: pointerTail(p.pointer, name), before: before[name], after: after[name],
		})
	}
	return members, true
}

// whole returns the texts of what p holds, not walking into either.
func (p encodedPair) whole() (defaultChange, error) {
	before, beforeErr := textOf(p.before)
	after, afterErr := textOf(p.after)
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

// textOf returns the JSON text of what readMembers read, nil for nothing.
func textOf(read any) (jsontext.Value, error) {
	switch value := read.(type) {
	case nil:
		return nil, nil
	case jsontext.Value:
		return value, nil
	default:
		return json.Marshal(value, json.Deterministic(true))
	}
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
