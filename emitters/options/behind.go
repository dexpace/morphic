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
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pathquote"
)

var (
	jsonMarshalerType   = reflect.TypeFor[json.Marshaler]()
	jsonMarshalerToType = reflect.TypeFor[json.MarshalerTo]()
)

// encodedValue is one value of an encoded configuration, or the document that
// holds it. It knows the object it is a member of and its name there, so a
// pointer is spelled only for a value the report names.
type encodedValue struct {
	parent *encodedValue
	// fields caches the reachable JSON member types for the struct missing a
	// child at this position, populated lazily only when a child is absent.
	fields map[string]reflect.Type
	// concrete is the Go struct value the encoder wrote this object from, when
	// it encodes by its fields rather than a custom marshaler.
	concrete reflect.Value
	name     string
	// members holds an object's members in byte order of name.
	members []*encodedValue
	// encoded is the value's text, a slice of the whole encoding.
	encoded jsontext.Value
}

// isObject reports whether the value is an object.
func (v *encodedValue) isObject() bool { return v.encoded.Kind() == '{' }

// defaultChange is a default two decodes hold differently, or one holds alone:
// at, a value either encoding holds at its pointer, and how the report
// describes each decode's, before under the stated version's defaults and after
// under the last's.
type defaultChange struct {
	at            *encodedValue
	before, after string
}

// upgradeReport returns one info finding coded behindCode for each default at
// which stated and current differ, by pointer (docs/emitters/contract/options.md).
// stated is the configuration decoded over its version's defaults, current
// over the last version's, so a setting the configuration writes is alike in
// both and only a default that moved differs. A value that does not encode is
// an error rather than a report with a hole.
func upgradeReport[T any](stated, current T, versionStated, last int, behindCode string) ([]ir.Diagnostic, error) {
	before, beforeErr := encode(stated)
	after, afterErr := encode(current)
	if err := errors.Join(beforeErr, afterErr); err != nil {
		return nil, fmt.Errorf("upgrade report from options version %d: %w", versionStated, err)
	}
	return reportBetween(before, after, versionStated, last, behindCode)
}

// reportBetween compares before and after and writes one info finding coded
// behindCode for each default they hold differently.
func reportBetween(before, after *encoding, versionStated, last int, behindCode string) ([]ir.Diagnostic, error) {
	changes, err := changesBetween(before, after)
	if err != nil {
		return nil, fmt.Errorf("upgrade report from options version %d: %w", versionStated, err)
	}
	diagnostics := make([]ir.Diagnostic, 0, len(changes))
	for _, change := range changes {
		diagnostics = append(diagnostics, ir.NewDiagnostic(ir.SeverityInfo, behindCode,
			fmt.Sprintf("%s: %s at options version %d, the one stated, and %s at version %d, the current one",
				pathquote.Quote(change.at.pointerTail()), change.before, versionStated, change.after, last),
			ir.Provenance{Source: ir.NoSource}))
	}
	return diagnostics, nil
}

// encoding is a configuration encoded once, with the concrete Go struct each
// of its struct objects was written from, in ascending order of offset.
type encoding struct {
	text  []byte
	types []writtenType
}

// writtenType is the concrete Go struct the encoder wrote the value at an
// offset from, or the zero reflect.Value for any other value.
type writtenType struct {
	concrete reflect.Value
	offset   int64
	// awaitsHeld says the last value the encoder named at the offset is a
	// non-nil pointer or interface, whose held value it names there next.
	awaitsHeld bool
}

// encode encodes value deterministically, recording each struct value written.
func encode(value any) (*encoding, error) {
	written := &encoding{}
	recordType := json.MarshalToFunc(func(encoder *jsontext.Encoder, element any) error {
		// The encoder names a map's keys too, at a name's offset, where no value
		// begins. A value of T any always arrives as a pointer to it.
		written.record(encoder.OutputOffset(), reflect.ValueOf(element).Elem())
		return errors.ErrUnsupported
	})
	text, err := json.Marshal(value, json.Deterministic(true), json.WithMarshalers(recordType))
	if err != nil {
		return nil, err
	}
	written.text = text
	return written, nil
}

// record records the concrete struct the encoder is about to write at offset.
// What is recorded past offset is of a member the encoder wrote, saw to be
// empty and took back, as omitempty has it, and so is what is recorded at
// offset, unless value is what the pointer or interface recorded there holds.
func (e *encoding) record(offset int64, value reflect.Value) {
	kept := len(e.types)
	for kept > 0 && e.types[kept-1].offset > offset {
		kept--
	}
	e.types = e.types[:kept]
	awaitsHeld := (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) && !value.IsNil()
	concrete := structSnapshot(value)
	if kept > 0 && e.types[kept-1].offset == offset {
		if e.types[kept-1].awaitsHeld {
			e.types[kept-1].awaitsHeld = awaitsHeld
			e.types[kept-1].concrete = concrete
			return
		}
		e.types = e.types[:kept-1]
	}
	e.types = append(e.types, writtenType{offset: offset, concrete: concrete, awaitsHeld: awaitsHeld})
}

// structSnapshot returns an independent copy of value when it is a Go struct
// encoded by its fields, or the zero reflect.Value otherwise: json/v2 reuses
// one addressable map-value slot across entries, so retaining value directly
// would alias the next entry.
func structSnapshot(value reflect.Value) reflect.Value {
	if value.Kind() != reflect.Struct || implementsMarshaler(value.Type()) {
		return reflect.Value{}
	}
	return reflect.ValueOf(value.Interface())
}

// implementsMarshaler reports whether structType or its pointer implements
// json.Marshaler or json.MarshalerTo.
func implementsMarshaler(structType reflect.Type) bool {
	pointer := reflect.PointerTo(structType)
	return pointer.Implements(jsonMarshalerType) || pointer.Implements(jsonMarshalerToType)
}

// tree reads the encoding once, token by token, to its tree, whose document
// holds the configuration as an object holds its one member: an object member
// by member, and anything else whole. The decoder keeps the stack, so a value's
// depth costs no call depth and no object is read twice.
func (e *encoding) tree() (*encodedValue, error) {
	// The encoder refused a name twice, so the decoder keeps no set of names.
	decoder := jsontext.NewDecoder(bytes.NewReader(e.text), jsontext.AllowDuplicateNames(true))
	types := e.types
	concreteAt := func(offset int64) reflect.Value {
		for len(types) > 0 && types[0].offset < offset {
			types = types[1:]
		}
		if len(types) == 0 || types[0].offset != offset {
			return reflect.Value{}
		}
		return types[0].concrete
	}
	document := &encodedValue{}
	open := []openObject{{value: document}}
	var name string
	var err error
	// The encoder's own text decodes, so the loop ends at io.EOF, and any other
	// error ends it as one.
	for err == nil {
		offset, kind := decoder.InputOffset(), decoder.PeekKind()
		innermost := open[len(open)-1]
		switch container, read := decoder.StackIndex(decoder.StackDepth()); {
		case kind == '}':
			_, err = decoder.ReadToken()
			innermost.value.encoded = e.text[innermost.start:decoder.InputOffset()]
			innermost.value.sortMembers()
			open = open[:len(open)-1]
		case container == '{' && read%2 == 0:
			var token jsontext.Token
			token, err = decoder.ReadToken()
			name = token.String()
		case kind == '{':
			object := &encodedValue{parent: innermost.value, name: name, concrete: concreteAt(offset)}
			innermost.value.members = append(innermost.value.members, object)
			_, err = decoder.ReadToken()
			open = append(open, openObject{value: object, start: decoder.InputOffset() - 1})
		default:
			var found jsontext.Value
			if found, err = decoder.ReadValue(); err == nil {
				end := decoder.InputOffset()
				innermost.value.members = append(innermost.value.members, &encodedValue{
					parent: innermost.value, name: name, encoded: e.text[end-int64(len(found)) : end],
				})
			}
		}
	}
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return document, err
}

// openObject is an object whose members are being read, begun at start.
type openObject struct {
	value *encodedValue
	start int64
}

// sortMembers puts an object's members in byte order of name, no two of which
// share one, since json refuses a name twice as it encodes.
func (v *encodedValue) sortMembers() {
	slices.SortFunc(v.members, func(a, b *encodedValue) int { return strings.Compare(a.name, b.name) })
}

// position is a place the report's walk visits, by what each encoding holds
// there, nil where it holds nothing. beforeZero and afterZero hold the Go type
// of the zero an absent side left out from its enclosing struct, or nil when
// that side holds no default there.
type position struct {
	before, after         *encodedValue
	beforeZero, afterZero reflect.Type
}

// changesBetween returns each default before and after hold differently, or one
// of them alone, in the report's order: by pointer, segment by segment, each
// unescaped segment by its bytes. It walks both trees once, in step, on a stack
// of its own.
func changesBetween(before, after *encoding) ([]defaultChange, error) {
	beforeTree, beforeErr := before.tree()
	afterTree, afterErr := after.tree()
	var changes []defaultChange
	pending := position{before: beforeTree, after: afterTree}.appendMembers(nil)
	// One error ends the walk, wherever it came from: a tree's never does, since
	// the encoder's text decodes, and a zero that does not encode does.
	err := errors.Join(beforeErr, afterErr)
	for err == nil && len(pending) > 0 {
		at := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if at.isWalkedByMember() {
			pending = at.appendMembers(pending)
			continue
		}
		var change defaultChange
		var differs bool
		if change, differs, err = at.change(); differs {
			changes = append(changes, change)
		}
	}
	return changes, err
}

// isWalkedByMember reports whether the report reads the position member by
// member: both encodings hold an object there, or one holds an object with a
// member and the other holds nothing. Any other is one default compared whole:
// an object beside a value of another kind, and one with no members that the
// other encoding lacks, among them.
func (at position) isWalkedByMember() bool {
	if at.before != nil && at.after != nil {
		return at.before.isObject() && at.after.isObject()
	}
	return len(cmp.Or(at.before, at.after).members) > 0
}

// change returns how the two encodings hold the default at the position, and
// whether they differ.
func (at position) change() (defaultChange, bool, error) {
	before, beforeErr := valueAt(at.before, at.beforeZero)
	after, afterErr := valueAt(at.after, at.afterZero)
	if err := errors.Join(beforeErr, afterErr); err != nil || bytes.Equal(before, after) {
		return defaultChange{}, false, err
	}
	return defaultChange{at: cmp.Or(at.before, at.after), before: describeDefault(before), after: describeDefault(after)}, true, nil
}

// appendMembers appends to pending the positions beneath at, one for each
// member name either encoding's object holds there, in descending byte order,
// so the walk's stack visits them ascending.
func (at position) appendMembers(pending []position) []position {
	before, after := at.before.objectMembers(), at.after.objectMembers()
	first := len(pending)
	for len(before) > 0 || len(after) > 0 {
		var next position
		order := memberOrder(before, after)
		if order <= 0 {
			next.before, before = before[0], before[1:]
		}
		if order >= 0 {
			next.after, after = after[0], after[1:]
		}
		if next.before == nil {
			next.beforeZero = omittedFieldType(at.before, at.beforeZero, at.after, next.after.name)
		}
		if next.after == nil {
			next.afterZero = omittedFieldType(at.after, at.afterZero, at.before, next.before.name)
		}
		pending = append(pending, next)
	}
	slices.Reverse(pending[first:])
	return pending
}

// memberOrder compares the names of the first of before and of after, a list
// with none left sorting last.
func memberOrder(before, after []*encodedValue) int {
	switch {
	case len(after) == 0:
		return -1
	case len(before) == 0:
		return 1
	default:
		return strings.Compare(before[0].name, after[0].name)
	}
}

// omittedFieldType returns the Go type of the zero that the own side left out
// for member name, or nil when that side has no reachable exported struct field
// named name. When own is nil, other never enters as own at this position, so
// other.fields safely caches the fields of reflect.Zero(ownZero).
func omittedFieldType(own *encodedValue, ownZero reflect.Type, other *encodedValue, name string) reflect.Type {
	if own != nil {
		if !own.concrete.IsValid() {
			return nil
		}
		if own.fields == nil {
			own.fields = reachableFields(own.concrete)
		}
		return own.fields[name]
	}
	if ownZero == nil || ownZero.Kind() != reflect.Struct || implementsMarshaler(ownZero) {
		return nil
	}
	if other.fields == nil {
		other.fields = reachableFields(reflect.Zero(ownZero))
	}
	return other.fields[name]
}

// reachableFields returns the JSON member name and Go type of every reachable
// exported field on structValue under encoding/json/v2's rules: value-embedded
// structs and non-nil embedded struct pointers are followed breadth-first,
// while nil embedded pointers, ignored fields and embedded fallbacks are skipped.
func reachableFields(structValue reflect.Value) map[string]reflect.Type {
	fields := make(map[string]reflect.Type)
	visited := map[reflect.Type]bool{structValue.Type(): true}
	queue := []reflect.Value{structValue}
	for head := 0; head < len(queue); head++ {
		current := queue[head]
		structType := current.Type()
		for i := range structType.NumField() {
			field := structType.Field(i)
			name, embedded, keep := jsonField(field)
			if !keep {
				continue
			}
			if embedded {
				if target, ok := embeddedStruct(current.Field(i)); ok && !visited[target.Type()] {
					visited[target.Type()] = true
					queue = append(queue, target)
				}
				continue
			}
			if _, seen := fields[name]; !seen {
				fields[name] = field.Type
			}
		}
	}
	return fields
}

// jsonField returns a struct field's JSON member name, whether json/v2 embeds
// it into its enclosing object, and whether it participates in JSON encoding.
func jsonField(field reflect.StructField) (name string, embedded, keep bool) {
	tag := field.Tag.Get("json")
	if tag == "-" || (!field.IsExported() && !field.Anonymous) {
		return "", false, false
	}
	name, options, _ := strings.Cut(tag, ",")
	if options == "embed" || (field.Anonymous && name == "") {
		return "", true, true
	}
	if name == "" {
		name = field.Name
	}
	return name, false, true
}

// embeddedStruct returns the struct value an embedded field promotes members
// from, dereferencing one non-nil unnamed pointer, or false for a nil pointer,
// a fallback (map or jsontext.Value) or a custom marshaler.
func embeddedStruct(value reflect.Value) (reflect.Value, bool) {
	if value.Kind() == reflect.Pointer && value.Type().Name() == "" {
		if value.IsNil() {
			return reflect.Value{}, false
		}
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct || implementsMarshaler(value.Type()) {
		return reflect.Value{}, false
	}
	return value, true
}

// valueAt returns what an encoding holds at a position: own's text, the zero
// of zero's type when left out from a struct, else nil, as for a pointer's
// zero, which is no default.
func valueAt(own *encodedValue, zero reflect.Type) (jsontext.Value, error) {
	if own != nil {
		return own.encoded, nil
	}
	if zero == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(reflect.Zero(zero).Interface(), json.Deterministic(true))
	if err != nil || string(encoded) == "null" {
		return nil, err
	}
	return encoded, nil
}

// objectMembers returns the value's members, none for no value.
func (v *encodedValue) objectMembers() []*encodedValue {
	if v == nil {
		return nil
	}
	return v.members
}

// pointerTail spells at least the tail of v's JSON pointer pathquote.Quote
// keeps, walking upward from v and stopping once escaped runes exceed
// pathquote.MaxRunes so deep paths and long keys stay bounded per finding.
func (v *encodedValue) pointerTail() string {
	var buffer [(pathquote.MaxRunes + 2) * utf8.UTFMax]byte
	start := len(buffer)
	runes := 0
	for at := v; at.parent.parent != nil && runes <= pathquote.MaxRunes; at = at.parent {
		for end := len(at.name); end > 0 && runes <= pathquote.MaxRunes; {
			character, size := utf8.DecodeLastRuneInString(at.name[:end])
			end -= size
			switch character {
			case '~':
				start -= 2
				buffer[start], buffer[start+1] = '~', '0'
				runes += 2
			case '/':
				start -= 2
				buffer[start], buffer[start+1] = '~', '1'
				runes += 2
			default:
				start -= size
				copy(buffer[start:], at.name[end:end+size])
				runes++
			}
		}
		if runes <= pathquote.MaxRunes {
			start--
			buffer[start] = '/'
			runes++
		}
	}
	return string(buffer[start:])
}

// describeDefault names a default as the report writes it, bounded, nil being
// none.
func describeDefault(value jsontext.Value) string {
	if value == nil {
		return "no default"
	}
	return fmt.Sprintf("the default %.64q", string(value))
}
