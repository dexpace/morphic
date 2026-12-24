// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options

import (
	"bytes"
	"encoding"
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
	textAppenderType    = reflect.TypeFor[encoding.TextAppender]()
	textMarshalerType   = reflect.TypeFor[encoding.TextMarshaler]()
	jsontextValueType   = reflect.TypeFor[jsontext.Value]()
)

// encodedValue is one value of an encoded configuration, or the document that
// holds it. It knows the object it is a member of and its name there, so a
// pointer is spelled only for a value the report names.
type encodedValue struct {
	parent *encodedValue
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
// pointer, a value either encoding holds at its pointer, and how the report
// describes each decode's, before under the stated version's defaults and after
// under the last's.
type defaultChange struct {
	pointer       *encodedValue
	before, after string
}

// upgradeReport returns one info finding coded behindCode for each default at
// which stated and current differ, by pointer (docs/emitters/contract/options.md).
// stated is the configuration decoded over its version's defaults, current
// over the last version's, so a setting the configuration writes is alike in
// both and only a default that moved differs. A value that does not encode is
// an error rather than a report with a hole.
func upgradeReport[T any](stated, current T, versionStated, lastVersion int, behindCode string) ([]ir.Diagnostic, error) {
	before, beforeErr := encode(stated)
	after, afterErr := encode(current)
	if err := errors.Join(beforeErr, afterErr); err != nil {
		return nil, fmt.Errorf("upgrade report from options version %d: %w", versionStated, err)
	}
	return reportBetween(before, after, versionStated, lastVersion, behindCode)
}

// reportBetween compares before and after and writes one info finding coded
// behindCode for each default they hold differently.
func reportBetween(before, after *typedEncoding, versionStated, lastVersion int, behindCode string) ([]ir.Diagnostic, error) {
	changes, err := changesBetween(before, after)
	if err != nil {
		return nil, fmt.Errorf("upgrade report from options version %d: %w", versionStated, err)
	}
	diagnostics := make([]ir.Diagnostic, 0, len(changes))
	for _, change := range changes {
		diagnostics = append(diagnostics, ir.NewDiagnostic(ir.SeverityInfo, behindCode,
			fmt.Sprintf("%s: %s at options version %d, the one stated, and %s at version %d, the current one",
				pathquote.Quote(change.pointer.pointerTail()), change.before, versionStated, change.after, lastVersion),
			ir.Provenance{Source: ir.NoSource}))
	}
	return diagnostics, nil
}

// typedEncoding is a configuration encoded once, with the concrete Go struct
// each of its struct objects was written from, in ascending order of offset.
type typedEncoding struct {
	text  []byte
	types []writtenType
}

// writtenType is the concrete Go struct the encoder wrote the value at an
// offset from, or the zero reflect.Value for any other value.
type writtenType struct {
	concrete reflect.Value
	offset   int64
}

// typeRecorder records concrete Go struct values as json.Marshal writes them.
type typeRecorder struct {
	written     *typedEncoding
	customDepth int
}

// encode encodes value deterministically, recording each struct value written.
func encode(value any) (*typedEncoding, error) {
	if err := checkSupportedValue(value); err != nil {
		return nil, err
	}
	recorder := typeRecorder{written: &typedEncoding{}}
	recordType := json.MarshalToFunc(recorder.marshal)
	text, err := json.Marshal(value, json.Deterministic(true), json.WithMarshalers(recordType))
	if err != nil {
		return nil, err
	}
	recorder.written.text = text
	return recorder.written, nil
}

// marshal is the json.MarshalToFunc hook that records concrete Go structs
// written by default encoding while invoking json.MarshalerTo methods with
// customDepth incremented so delegated json.MarshalEncode calls stay opaque.
func (r *typeRecorder) marshal(encoder *jsontext.Encoder, element any) error {
	if r.customDepth > 0 {
		return errors.ErrUnsupported
	}
	// The encoder names a map's keys too, at a name's offset, where no value
	// begins. A value of T any always arrives as a pointer to it.
	value := reflect.ValueOf(element).Elem()
	offset := encoder.OutputOffset()
	if value.Kind() != reflect.Pointer && value.Kind() != reflect.Interface {
		if marshaler, ok := element.(json.MarshalerTo); ok {
			return r.marshalCustom(encoder, marshaler, value, offset)
		}
	}
	r.written.record(offset, structSnapshot(value, implementsMarshaler))
	return errors.ErrUnsupported
}

// marshalCustom runs a value's MarshalJSONTo under customDepth so any inner
// json.MarshalEncode calls record nothing. If MarshalJSONTo declines with
// errors.ErrUnsupported, the fallback representation is recorded using
// implementsNonStreamingMarshaler so another custom marshaler stays opaque
// while a plain struct keeps its concrete value.
func (r *typeRecorder) marshalCustom(
	encoder *jsontext.Encoder,
	marshaler json.MarshalerTo,
	value reflect.Value,
	offset int64,
) error {
	r.written.record(offset, reflect.Value{})
	r.customDepth++
	defer func() { r.customDepth-- }()
	err := marshaler.MarshalJSONTo(encoder)
	if err == nil {
		return nil
	}
	if !errors.Is(err, errors.ErrUnsupported) {
		return err
	}
	r.written.record(offset, structSnapshot(value, implementsNonStreamingMarshaler))
	return errors.ErrUnsupported
}

// record records the concrete struct the encoder is about to write at offset,
// or the zero reflect.Value for any other value. Entries past offset are of a
// member the encoder wrote, saw to be empty and took back, as omitempty does;
// an entry at offset is overwritten by what took its place, or by the value a
// pointer or interface recorded there holds.
func (e *typedEncoding) record(offset int64, concrete reflect.Value) {
	kept := len(e.types)
	for kept > 0 && e.types[kept-1].offset > offset {
		kept--
	}
	e.types = e.types[:kept]
	if kept > 0 && e.types[kept-1].offset == offset {
		e.types[kept-1].concrete = concrete
		return
	}
	e.types = append(e.types, writtenType{offset: offset, concrete: concrete})
}

// structSnapshot returns an independent copy of value when it is a Go struct
// that isCustom does not classify as a custom marshaler, or the zero
// reflect.Value otherwise: json/v2 reuses one addressable map-value slot across
// entries, so retaining value directly would alias the next entry.
func structSnapshot(value reflect.Value, isCustom func(reflect.Type) bool) reflect.Value {
	if value.Kind() != reflect.Struct || isCustom(value.Type()) {
		return reflect.Value{}
	}
	return reflect.ValueOf(value.Interface())
}

// implementsMarshaler reports whether valueType or its pointer implements a
// custom JSON or text marshaler interface.
func implementsMarshaler(valueType reflect.Type) bool {
	return reflect.PointerTo(valueType).Implements(jsonMarshalerToType) ||
		implementsNonStreamingMarshaler(valueType)
}

// implementsNonStreamingMarshaler reports whether valueType or its pointer
// implements a custom JSON or text marshaler other than json.MarshalerTo.
func implementsNonStreamingMarshaler(valueType reflect.Type) bool {
	pointer := reflect.PointerTo(valueType)
	return pointer.Implements(jsonMarshalerType) ||
		pointer.Implements(textAppenderType) ||
		pointer.Implements(textMarshalerType)
}

// tree reads the encoding once, token by token, to its tree, whose document
// holds the configuration as an object holds its one member: an object member
// by member, and anything else whole. The decoder keeps the stack, so a value's
// depth costs no call depth and no object is read twice.
func (e *typedEncoding) tree(layouts layoutCache) (*encodedValue, error) {
	// The encoder refused a name twice, so the decoder keeps no set of names.
	decoder := jsontext.NewDecoder(bytes.NewReader(e.text), jsontext.AllowDuplicateNames(true))
	types := e.types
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
			childRaw := innermost.isRawChild(name)
			object := &encodedValue{parent: innermost.value, name: name}
			var rawKeys map[string]struct{}
			if !childRaw {
				object.concrete = takeConcrete(&types, offset)
				rawKeys, err = object.rawFallbackKeys(layouts)
			}
			innermost.value.members = append(innermost.value.members, object)
			if err == nil {
				_, err = decoder.ReadToken()
				open = append(open, openObject{
					value:   object,
					rawKeys: rawKeys,
					start:   decoder.InputOffset() - 1,
					raw:     childRaw,
				})
			}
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

// takeConcrete advances types past entries before offset and returns the
// concrete struct recorded at offset, or the zero reflect.Value if none.
func takeConcrete(types *[]writtenType, offset int64) reflect.Value {
	remaining := *types
	for len(remaining) > 0 && remaining[0].offset < offset {
		remaining = remaining[1:]
	}
	*types = remaining
	if len(remaining) > 0 && remaining[0].offset == offset {
		return remaining[0].concrete
	}
	return reflect.Value{}
}

// rawFallbackKeys returns the top-level member names written by v's dominant
// embedded jsontext.Value fallback, or nil when v has none or it is empty.
// Because json.Marshal rejects duplicate member names, every name present in
// that raw JSON came from the fallback rather than a struct field.
func (v *encodedValue) rawFallbackKeys(layouts layoutCache) (map[string]struct{}, error) {
	if !v.concrete.IsValid() {
		return nil, nil
	}
	layout := layouts.forType(v.concrete.Type())
	if !layout.fallbackIsJSONValue {
		return nil, nil
	}
	field, present := fieldByPath(v.concrete, layout.fallbackPath)
	if !present {
		return nil, nil
	}
	if field.Kind() == reflect.Pointer {
		if field.IsNil() {
			return nil, nil
		}
		field = field.Elem()
	}
	raw, _ := reflect.TypeAssert[jsontext.Value](field)
	if len(raw) == 0 {
		return nil, nil
	}
	return topLevelKeys(raw)
}

// topLevelKeys reads the unescaped top-level member names of a JSON object
// value in one pass, skipping each member's value.
func topLevelKeys(raw jsontext.Value) (map[string]struct{}, error) {
	decoder := jsontext.NewDecoder(bytes.NewReader(raw), jsontext.AllowDuplicateNames(true))
	_, err := decoder.ReadToken()
	var keys map[string]struct{}
	for err == nil && decoder.PeekKind() != '}' {
		var token jsontext.Token
		if token, err = decoder.ReadToken(); err == nil {
			if keys == nil {
				keys = make(map[string]struct{})
			}
			keys[token.String()] = struct{}{}
			err = decoder.SkipValue()
		}
	}
	return keys, err
}

// openObject is an object whose members are being read, begun at start. raw
// marks an object inside raw embedded JSON, which inherits no concrete struct;
// rawKeys names the direct members written by value's embedded jsontext.Value.
type openObject struct {
	value   *encodedValue
	rawKeys map[string]struct{}
	start   int64
	raw     bool
}

// isRawChild reports whether the member named name under o belongs to raw
// embedded JSON rather than a struct field.
func (o openObject) isRawChild(name string) bool {
	if o.raw {
		return true
	}
	_, ok := o.rawKeys[name]
	return ok
}

// sortMembers puts an object's members in byte order of name, no two of which
// share one, since json refuses a name twice as it encodes.
func (v *encodedValue) sortMembers() {
	slices.SortFunc(v.members, func(a, b *encodedValue) int { return strings.Compare(a.name, b.name) })
}

// fieldEncoding is the Go type, number-stringification rule, and omission rule
// of one JSON struct member.
type fieldEncoding struct {
	goType    reflect.Type
	stringify bool
	omittable bool
}

// promotedField is one visible JSON member of a struct, with its field index
// path from the root struct and its value encoding.
type promotedField struct {
	encoding fieldEncoding
	path     []int
	explicit bool
}

// structLayout is the statically resolved JSON member table and unique
// dominant embedded fallback path (jsontext.Value or string-keyed map) of a Go
// struct type under encoding/json/v2's level-by-level dominance rules.
type structLayout struct {
	fields              map[string]promotedField
	fallbackPath        []int
	fallbackIsJSONValue bool
}

// layoutCache caches resolved struct layouts by Go type within one report pass
// so typedEncoding stays immutable across concurrent ReportBetween calls.
type layoutCache map[reflect.Type]structLayout

// forType returns the resolved JSON struct layout for structType, computing
// and caching it on first lookup.
func (c layoutCache) forType(structType reflect.Type) structLayout {
	if layout, ok := c[structType]; ok {
		return layout
	}
	layout := resolveStructType(structType)
	c[structType] = layout
	return layout
}

// reportCache caches resolved struct layouts and zero-value MarshalerTo probe
// results within one report pass so typedEncoding stays immutable across
// concurrent ReportBetween calls.
type reportCache struct {
	layouts                 layoutCache
	zeroDeclinesMarshalerTo map[reflect.Type]bool
}

// probeZeroMarshalerTo reports whether a zero value of goType, which must
// implement json.MarshalerTo on its pointer, declines encoding with
// errors.ErrUnsupported without mutating the encoder, caching the result per
// type for the report pass.
func (c *reportCache) probeZeroMarshalerTo(goType reflect.Type) (bool, error) {
	if declines, cached := c.zeroDeclinesMarshalerTo[goType]; cached {
		return declines, nil
	}
	encoder := jsontext.NewEncoder(io.Discard)
	marshaler, _ := reflect.TypeAssert[json.MarshalerTo](reflect.New(goType))
	err := marshaler.MarshalJSONTo(encoder)
	var declines bool
	if err != nil {
		if !errors.Is(err, errors.ErrUnsupported) {
			return false, err
		}
		if encoder.StackDepth() != 0 || encoder.OutputOffset() != 0 {
			return false, fmt.Errorf("zero %s: MarshalJSONTo mutated encoder before returning ErrUnsupported", goType)
		}
		declines = true
	}
	if c.zeroDeclinesMarshalerTo == nil {
		c.zeroDeclinesMarshalerTo = make(map[reflect.Type]bool)
	}
	c.zeroDeclinesMarshalerTo[goType] = declines
	return declines, nil
}

// embeddedStruct is one struct visited along a specific embedding path during
// layout resolution. visitChildren is false once structType has already been
// seen, stopping cycles and exponential diamond walks while still visiting
// direct fields so same-depth diamond duplicates cancel.
type embeddedStruct struct {
	structType    reflect.Type
	path          []int
	visitChildren bool
}

// depthFallback records how many embedded fallback fields an embedding depth
// declared and the fallback's field path and kind (jsontext.Value or map).
// Two fallbacks at the same depth cancel each other and shadow deeper ones.
type depthFallback struct {
	path        []int
	count       int
	isJSONValue bool
}

// parsedField is the tag classification of one direct Go struct field.
type parsedField struct {
	name      string
	embedded  bool
	explicit  bool
	stringify bool
	omittable bool
}

// valuePair is a place the report's walk visits, by what each encoding holds
// there, nil where it holds nothing. beforeZero and afterZero hold the Go type,
// stringify rule, and omission rule of the zero an absent side left out from
// its enclosing struct, or the zero fieldEncoding when that side holds no
// default.
type valuePair struct {
	before, after         *encodedValue
	beforeZero, afterZero fieldEncoding
}

// changesBetween returns each default before and after hold differently, or one
// of them alone, in the report's order: by pointer, segment by segment, each
// unescaped segment by its bytes. It walks both trees once, in step, on a stack
// of its own.
func changesBetween(before, after *typedEncoding) ([]defaultChange, error) {
	cache := reportCache{layouts: make(layoutCache)}
	beforeTree, beforeErr := before.tree(cache.layouts)
	afterTree, afterErr := after.tree(cache.layouts)
	var changes []defaultChange
	pending := valuePair{before: beforeTree, after: afterTree}.appendMembers(
		nil, cache.layouts, beforeTree.concrete, afterTree.concrete,
	)
	// One error ends the walk, wherever it came from: a tree's never does, since
	// the encoder's text decodes, and a zero that does not encode does.
	err := errors.Join(beforeErr, afterErr)
	for err == nil && len(pending) > 0 {
		pair := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		pending, changes, err = pair.visit(pending, changes, &cache)
	}
	return changes, err
}

// visit either expands p into its members on pending or appends a whole-value
// defaultChange to changes when both sides differ.
func (p valuePair) visit(
	pending []valuePair,
	changes []defaultChange,
	cache *reportCache,
) ([]valuePair, []defaultChange, error) {
	if p.before != nil && p.after != nil {
		if p.before.isObject() && p.after.isObject() {
			return p.appendMembers(pending, cache.layouts, p.before.concrete, p.after.concrete), changes, nil
		}
		if !bytes.Equal(p.before.encoded, p.after.encoded) {
			changes = append(changes, defaultChange{
				pointer: p.before,
				before:  describeDefault(p.before.encoded),
				after:   describeDefault(p.after.encoded),
			})
		}
		return pending, changes, nil
	}
	return p.visitOneSided(pending, changes, cache)
}

// visitOneSided resolves a valuePair where exactly one encoding holds a value:
// walking member by member when the present side is a non-empty object and the
// absent side is an omitted struct, absent default, or empty object, or
// comparing the two values whole otherwise.
func (p valuePair) visitOneSided(
	pending []valuePair,
	changes []defaultChange,
	cache *reportCache,
) ([]valuePair, []defaultChange, error) {
	present, absentZero := p.before, p.afterZero
	if present == nil {
		present, absentZero = p.after, p.beforeZero
	}
	if len(present.members) > 0 {
		if absentZero.goType == nil {
			return p.appendOneSidedMembers(pending, cache.layouts, reflect.Value{}), changes, nil
		}
		structValue, isStruct, err := cache.omittedStructValue(absentZero.goType)
		if err != nil {
			return nil, nil, err
		}
		if isStruct {
			return p.appendOneSidedMembers(pending, cache.layouts, structValue), changes, nil
		}
	}
	absentEncoded, err := zeroValue(absentZero)
	if err != nil {
		return nil, nil, err
	}
	if len(present.members) > 0 && (len(absentEncoded) == 0 || string(absentEncoded) == "{}") {
		return p.appendOneSidedMembers(pending, cache.layouts, reflect.Value{}), changes, nil
	}
	if bytes.Equal(absentEncoded, present.encoded) {
		return pending, changes, nil
	}
	beforeEncoded, afterEncoded := present.encoded, absentEncoded
	if p.before == nil {
		beforeEncoded, afterEncoded = absentEncoded, present.encoded
	}
	changes = append(changes, defaultChange{
		pointer: present,
		before:  describeDefault(beforeEncoded),
		after:   describeDefault(afterEncoded),
	})
	return pending, changes, nil
}

// appendOneSidedMembers appends the present side's members to pending,
// supplying absentStruct as the omitted struct context for the missing side.
func (p valuePair) appendOneSidedMembers(
	pending []valuePair,
	layouts layoutCache,
	absentStruct reflect.Value,
) []valuePair {
	if p.before == nil {
		return p.appendMembers(pending, layouts, absentStruct, reflect.Value{})
	}
	return p.appendMembers(pending, layouts, reflect.Value{}, absentStruct)
}

// appendMembers appends to pending the valuePairs beneath p, one for each
// member name either encoding's object holds there, in descending byte order,
// so the walk's stack visits them ascending.
func (p valuePair) appendMembers(
	pending []valuePair,
	layouts layoutCache,
	beforeStruct, afterStruct reflect.Value,
) []valuePair {
	before, after := p.before.objectMembers(), p.after.objectMembers()
	first := len(pending)
	for len(before) > 0 || len(after) > 0 {
		var next valuePair
		order := memberOrder(before, after)
		if order <= 0 {
			next.before, before = before[0], before[1:]
		}
		if order >= 0 {
			next.after, after = after[0], after[1:]
		}
		if next.before == nil {
			next.beforeZero = omittedFieldEncoding(layouts, beforeStruct, next.after.name)
		} else if next.after == nil {
			next.afterZero = omittedFieldEncoding(layouts, afterStruct, next.before.name)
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

// omittedFieldEncoding returns the fieldEncoding of the zero that structValue
// left out for member name, or the zero fieldEncoding when structValue is
// invalid or has no present struct field named name.
func omittedFieldEncoding(layouts layoutCache, structValue reflect.Value, name string) fieldEncoding {
	if !structValue.IsValid() {
		return fieldEncoding{}
	}
	promoted, ok := layouts.forType(structValue.Type()).fields[name]
	if !ok {
		return fieldEncoding{}
	}
	if _, present := fieldByPath(structValue, promoted.path); !present {
		return fieldEncoding{}
	}
	return promoted.encoding
}

// omittedStructValue resolves the zero Go struct value of goType when it
// encodes by its fields (including a json.MarshalerTo-only struct whose zero
// declines with errors.ErrUnsupported).
func (c *reportCache) omittedStructValue(goType reflect.Type) (reflect.Value, bool, error) {
	if goType.Kind() != reflect.Struct {
		return reflect.Value{}, false, nil
	}
	if !implementsMarshaler(goType) {
		return reflect.Zero(goType), true, nil
	}
	if implementsNonStreamingMarshaler(goType) {
		return reflect.Value{}, false, nil
	}
	declines, err := c.probeZeroMarshalerTo(goType)
	if err != nil || !declines {
		return reflect.Value{}, false, err
	}
	return reflect.Zero(goType), true, nil
}

// resolveStructType resolves root's visible JSON struct fields depth by depth
// under Go 1.27 encoding/json/v2's rules: shallower depth shadows deeper,
// same-depth conflicts resolve to a unique explicit tag or cancel, and
// visitChildren with a shared seen set stops cycles and diamond blowup while
// preserving multi-level diamond cancellation.
func resolveStructType(root reflect.Type) structLayout {
	layout := structLayout{fields: make(map[string]promotedField)}
	resolvedNames := make(map[string]bool)
	seen := map[reflect.Type]bool{root: true}
	var fallbackResolved bool
	currentDepth := []embeddedStruct{{structType: root, visitChildren: true}}
	for len(currentDepth) > 0 {
		var nextDepth []embeddedStruct
		var fallback depthFallback
		candidates := make(map[string][]promotedField)
		for _, entry := range currentDepth {
			nextDepth = scanStructNode(entry, resolvedNames, seen, candidates, nextDepth, &fallback)
		}
		if !fallbackResolved && fallback.count > 0 {
			fallbackResolved = true
			if fallback.count == 1 {
				layout.fallbackPath = fallback.path
				layout.fallbackIsJSONValue = fallback.isJSONValue
			}
		}
		for name, group := range candidates {
			resolvedNames[name] = true
			if dominant, ok := dominantField(group); ok {
				layout.fields[name] = dominant
			}
		}
		currentDepth = nextDepth
	}
	return layout
}

// scanStructNode inspects one struct's direct fields, recording non-embedded
// candidates not yet resolved at a shallower depth and enqueuing embedded
// structs onto nextDepth.
func scanStructNode(
	entry embeddedStruct,
	resolvedNames map[string]bool,
	seen map[reflect.Type]bool,
	candidates map[string][]promotedField,
	nextDepth []embeddedStruct,
	fallback *depthFallback,
) []embeddedStruct {
	for i := range entry.structType.NumField() {
		field := entry.structType.Field(i)
		parsed, keep := parseJSONField(field)
		if !keep {
			continue
		}
		if parsed.embedded {
			nextDepth = enqueueEmbedded(entry, i, field, seen, nextDepth, fallback)
			continue
		}
		if resolvedNames[parsed.name] {
			continue
		}
		candidates[parsed.name] = append(candidates[parsed.name], promotedField{
			path: append(slices.Clip(entry.path), i),
			encoding: fieldEncoding{
				goType:    field.Type,
				stringify: parsed.stringify,
				omittable: parsed.omittable,
			},
			explicit: parsed.explicit,
		})
	}
	return nextDepth
}

// parseJSONField classifies one struct field under encoding/json/v2's tag
// rules, reporting false for ignored or non-anonymous unexported fields.
func parseJSONField(field reflect.StructField) (parsedField, bool) {
	tag := field.Tag.Get("json")
	if tag == "-" || (!field.IsExported() && !field.Anonymous) {
		return parsedField{}, false
	}
	name, tagOptions, _ := strings.Cut(tag, ",")
	if (name == "" && tagOptions == "embed") ||
		(field.Anonymous && name == "" && indirectType(field.Type).Kind() == reflect.Struct) {
		return parsedField{embedded: true}, true
	}
	explicit := name != ""
	if !explicit {
		name = field.Name
	}
	parsed := parsedField{name: name, explicit: explicit}
	for option := range strings.SplitSeq(tagOptions, ",") {
		switch option {
		case "string":
			parsed.stringify = true
		case "omitzero", "omitempty":
			parsed.omittable = true
		}
	}
	return parsed, true
}

// enqueueEmbedded handles an embedded field: counting exported embedded
// fallbacks regardless of visitChildren and enqueuing embedded structs onto
// nextDepth when entry.visitChildren holds, matching encoding/json/v2's BFS
// rules.
func enqueueEmbedded(
	entry embeddedStruct,
	index int,
	field reflect.StructField,
	seen map[reflect.Type]bool,
	nextDepth []embeddedStruct,
	fallback *depthFallback,
) []embeddedStruct {
	fieldType := indirectType(field.Type)
	switch {
	case fieldType.Kind() == reflect.Struct && !implementsMarshaler(fieldType):
		if entry.visitChildren {
			nextDepth = append(nextDepth, embeddedStruct{
				structType:    fieldType,
				path:          append(slices.Clip(entry.path), index),
				visitChildren: !seen[fieldType],
			})
		}
		seen[fieldType] = true
	case !field.IsExported():
		return nextDepth
	case fieldType == jsontextValueType:
		fallback.count++
		fallback.isJSONValue = true
		fallback.path = append(slices.Clip(entry.path), index)
	case fieldType.Kind() == reflect.Map && fieldType.Key().Kind() == reflect.String &&
		!implementsMarshaler(fieldType.Key()):
		fallback.count++
		fallback.isJSONValue = false
		fallback.path = append(slices.Clip(entry.path), index)
	}
	return nextDepth
}

// dominantField picks the unique winning field among same-depth candidates:
// the sole candidate, or the sole candidate carrying an explicit JSON name.
func dominantField(candidates []promotedField) (promotedField, bool) {
	if len(candidates) == 1 {
		return candidates[0], true
	}
	var dominant promotedField
	var explicitCount int
	for _, candidate := range candidates {
		if candidate.explicit {
			dominant = candidate
			explicitCount++
		}
	}
	if explicitCount == 1 {
		return dominant, true
	}
	return promotedField{}, false
}

// fieldByPath walks path from structValue through embedded structs and
// pointers, returning the target field value and true when every intermediate
// embedded pointer is non-nil.
func fieldByPath(structValue reflect.Value, path []int) (reflect.Value, bool) {
	current := structValue
	for _, index := range path[:len(path)-1] {
		current = current.Field(index)
		if current.Kind() == reflect.Pointer {
			if current.IsNil() {
				return reflect.Value{}, false
			}
			current = current.Elem()
		}
	}
	return current.Field(path[len(path)-1]), true
}

// zeroValue returns the encoded JSON form of zero's type when left out from an
// enclosing struct, or nil (no default) when zero carries no type or is an
// omittable field whose zero encodes as JSON null.
func zeroValue(zero fieldEncoding) (jsontext.Value, error) {
	if zero.goType == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(reflect.Zero(zero.goType).Interface(),
		json.Deterministic(true), json.StringifyNumbers(zero.stringify))
	if err != nil || (zero.omittable && string(encoded) == "null") {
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
	var runes int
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
