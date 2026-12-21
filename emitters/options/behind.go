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
	"io"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pathquote"
)

// node is one value of an encoded configuration: an object, holding its
// members by name, or a leaf compared whole. It knows its parent and its name
// there, so a pointer is spelled only for a leaf the report names.
type node struct {
	parent  *node
	name    string
	members map[string]*node
	leaf    jsontext.Value
	// written is the Go type the encoder wrote the value from, nil inside a
	// value it wrote whole, as a jsontext.Value member's.
	written reflect.Type
}

// moved is a leaf two decodes hold differently, or one holds alone: at, a
// node either encoding holds at its pointer, and how the report describes
// each decode's value, before under the stated version's defaults and after
// under the last's.
type moved struct {
	at            *node
	before, after string
}

// upgradeReport returns one info finding coded behindCode for each leaf at
// which stated and current differ, by pointer (docs/emitters/contract/options.md).
// stated is the configuration decoded over its version's defaults, current
// over the last version's, so a setting the configuration writes is alike in
// both and only a default that moved differs. A value that does not encode is
// an error rather than a report with a hole.
func upgradeReport[T any](stated, current T, statedVersion, last int, behindCode string) ([]ir.Diagnostic, error) {
	before, beforeErr := encodedTree(stated)
	after, afterErr := encodedTree(current)
	if err := errors.Join(beforeErr, afterErr); err != nil {
		return nil, fmt.Errorf("upgrade report from options version %d: %w", statedVersion, err)
	}
	changes, err := movedLeaves(before, after)
	if err != nil {
		return nil, fmt.Errorf("upgrade report from options version %d: %w", statedVersion, err)
	}

	diagnostics := make([]ir.Diagnostic, 0, len(changes))
	for _, change := range changes {
		diagnostics = append(diagnostics, ir.NewDiagnostic(ir.SeverityInfo, behindCode,
			fmt.Sprintf("%s: %s at options version %d, the one stated, and %s at version %d, the current one",
				pathquote.Quote(string(change.at.pointer())), change.before, statedVersion, change.after, last),
			ir.Provenance{Source: ir.NoSource}))
	}
	return diagnostics, nil
}

// encodedTree encodes value and reads it once, token by token, to its tree:
// an object member by member, and anything else a leaf. Each node records the
// Go type the encoder wrote it from, which the encoder names at the offset
// the decoder later reads it at; the decoder keeps the stack, so a value's
// depth costs no call depth and no subtree is read twice.
func encodedTree(value any) (*node, error) {
	written := make(map[int64]reflect.Type)
	recordType := json.MarshalToFunc(func(encoder *jsontext.Encoder, value any) error {
		// The first type named at an offset is the member's own, a pointer's
		// before what it points to. The encoder names a map's keys too, at a
		// name's offset, which the decoder reads no value at. A value of T any
		// always arrives as a pointer to it.
		if _, named := written[encoder.OutputOffset()]; !named {
			written[encoder.OutputOffset()] = reflect.TypeOf(value).Elem()
		}
		return errors.ErrUnsupported
	})
	// An encoding error leaves the loop unentered; the bytes the encoder wrote
	// decode, so the loop ends at io.EOF, and any other error ends it as one.
	encoded, err := json.Marshal(value, json.Deterministic(true), json.WithMarshalers(recordType))
	decoder := jsontext.NewDecoder(bytes.NewReader(encoded))
	var root *node
	var open []*node
	var name string
	for err == nil {
		offset, kind := decoder.InputOffset(), decoder.PeekKind()
		switch container, read := decoder.StackIndex(decoder.StackDepth()); {
		case kind == '}':
			_, err = decoder.ReadToken()
			open = open[:len(open)-1]
		case container == '{' && read%2 == 0:
			var token jsontext.Token
			token, err = decoder.ReadToken()
			name = token.String()
		case kind == '{':
			object := &node{members: make(map[string]*node), written: written[offset]}
			if _, err = decoder.ReadToken(); err == nil {
				root = place(root, open, name, object)
				open = append(open, object)
			}
		default:
			var found jsontext.Value
			if found, err = decoder.ReadValue(); err == nil {
				root = place(root, open, name, &node{leaf: found.Clone(), written: written[offset]})
			}
		}
	}
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return root, err
}

// place puts value as the member name of the innermost object open, and
// returns the root: value itself where no object is open. json refuses a
// name twice as it encodes, so each name is new to its object.
func place(root *node, open []*node, name string, value *node) *node {
	if len(open) == 0 {
		return value
	}
	value.parent, value.name = open[len(open)-1], name
	value.parent.members[name] = value
	return root
}

// position is a place the report's walk visits, by what each encoding holds
// there, nil where it holds nothing. beforeZero and afterZero say that an
// encoding holding nothing there left out the zero of the other's type: it
// leaves out a struct's member at its zero, and so the zero struct's members.
type position struct {
	before, after         *node
	beforeZero, afterZero bool
}

// movedLeaves returns each leaf before and after hold differently, or one of
// them alone, in the report's order: by pointer, segment by segment, each
// unescaped segment by its bytes, a pointer before any it is a prefix of. It
// walks both trees once, in step, on a stack of its own.
func movedLeaves(before, after *node) ([]moved, error) {
	var changes []moved
	pending := []position{{before: before, after: after}}
	for len(pending) > 0 {
		at := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		change, differs, err := at.moved()
		if err != nil {
			return nil, err
		}
		if differs {
			changes = append(changes, change)
		}
		pending = append(pending, at.members()...)
	}
	return changes, nil
}

// moved returns the change at the position, and whether the two encodings
// hold a leaf there differently, or one of them alone.
func (at position) moved() (moved, bool, error) {
	beforeLeaf, afterLeaf := at.before.leafValue(), at.after.leafValue()
	if (beforeLeaf == nil && afterLeaf == nil) || (beforeLeaf != nil && afterLeaf != nil && bytes.Equal(beforeLeaf, afterLeaf)) {
		return moved{}, false, nil
	}
	before, beforeErr := describe(beforeLeaf, at.beforeZero, at.after)
	after, afterErr := describe(afterLeaf, at.afterZero, at.before)
	if err := errors.Join(beforeErr, afterErr); err != nil {
		return moved{}, false, err
	}
	return moved{at: cmp.Or(at.before, at.after), before: before, after: after}, true, nil
}

// members returns the positions beneath at, one for each member name either
// encoding's object holds there, in descending byte order, so the walk's
// stack visits them ascending.
func (at position) members() []position {
	names := make(map[string]bool)
	for _, object := range []*node{at.before, at.after} {
		if object != nil {
			for name := range object.members {
				names[name] = true
			}
		}
	}
	sorted := slices.SortedFunc(maps.Keys(names), func(a, b string) int { return strings.Compare(b, a) })
	positions := make([]position, 0, len(sorted))
	for _, name := range sorted {
		before, after := at.before.member(name), at.after.member(name)
		positions = append(positions, position{
			before: before, after: after,
			beforeZero: before == nil && leavesOutAZero(at.before, at.beforeZero, at.after),
			afterZero:  after == nil && leavesOutAZero(at.after, at.afterZero, at.before),
		})
	}
	return positions
}

// leavesOutAZero reports whether an encoding holding own at a position, or
// nothing where ownZero says it left out a zero there, holds the zero of each
// member beneath it it leaves out: own is an object a Go struct wrote, or own
// is left out and other, the other encoding's object there, says it is a
// struct's zero, not a nil pointer's.
func leavesOutAZero(own *node, ownZero bool, other *node) bool {
	if own != nil {
		return own.members != nil && isStruct(own.written, true)
	}
	return ownZero && isStruct(other.written, false)
}

// isStruct reports whether written is a Go struct, through any pointers to it
// where throughPointers says so; nil, inside a value written whole, is none.
func isStruct(written reflect.Type, throughPointers bool) bool {
	for throughPointers && written != nil && written.Kind() == reflect.Pointer {
		written = written.Elem()
	}
	return written != nil && written.Kind() == reflect.Struct
}

// describe names an encoding's value at a leaf as the report writes it: the
// leaf it holds, the zero it left out of other's type where zero says it left
// one out, else no default.
func describe(leaf jsontext.Value, zero bool, other *node) (string, error) {
	if leaf != nil {
		return describeDefault(leaf), nil
	}
	if !zero || other.written == nil {
		return "no default", nil
	}
	encoded, err := json.Marshal(reflect.Zero(other.written).Interface(), json.Deterministic(true))
	if err != nil {
		return "", err
	}
	if string(encoded) == "null" {
		return "no default", nil
	}
	return describeDefault(encoded), nil
}

// leafValue returns the leaf the node holds, nil for an object or no node.
func (n *node) leafValue() jsontext.Value {
	if n == nil {
		return nil
	}
	return n.leaf
}

// member returns the node's member name, nil for a leaf, no node or a name
// it does not hold.
func (n *node) member(name string) *node {
	if n == nil {
		return nil
	}
	return n.members[name]
}

// pointer spells the node's JSON pointer from its names up to the root.
func (n *node) pointer() jsontext.Pointer {
	var names []string
	for at := n; at.parent != nil; at = at.parent {
		names = append(names, at.name)
	}
	var pointer jsontext.Pointer
	for _, name := range slices.Backward(names) {
		pointer = pointer.AppendToken(name)
	}
	return pointer
}

// describeDefault names a default as the report writes it, bounded.
func describeDefault(value jsontext.Value) string {
	return fmt.Sprintf("the default %.64q", string(value))
}
