// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schemaast

import (
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/dialect"
	"github.com/dexpace/morphic/compilers/openapi/internal/refmodel"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
)

// Source is what a SchemaCache reads: the bindings holding each schema of the
// documents and where it was read, and the rows each position's schema is read
// with, those of the dialect in force there (dialect.Table.RulesAt).
type Source struct {
	Bindings *refmodel.Bindings
	Rules    dialect.Table
}

// SchemaCache reads schema objects into statements and remembers
// each, keyed by the parser's value, which is one per coordinate
// (docs/parser-library.md#alias-expansion). What it remembers turns on the
// documents and their bindings alone, so every walk of a run shares one. It is
// not safe for concurrent use.
type SchemaCache struct {
	src        Source
	schemas    map[*model]*Schema
	statements map[*model]*NormalizedSchema
	// besideRefs and references hold the two conjuncts of each schema object
	// writing a reference beside keys it reads (conjoins), each built once:
	// the keys as an allOf entry reads them, and the reference.
	besideRefs, references map[*Schema]*Schema
	// without holds each schema read less some of its keys (Without), built
	// once per schema and set of keys.
	without map[withoutKey]*Schema
	// expansions holds the reference each schema object writing a dynamic
	// one makes once expanded (Expansion), built once.
	expansions map[*Schema]*Schema
	// conjoined holds each conjunction of a position with one branch of its
	// union (Conjoined), built once.
	conjoined map[conjoinedKey]*NormalizedSchema
	// reads counts the schema objects read, which the tests hold to one each,
	// and lookups the statements Of looks up, which they hold Read to none of
	// for a schema Of has built the statement of.
	reads, lookups int
}

// NewSchemaCache returns a SchemaCache reading from src, which has read nothing yet. The
// zero Rules reads every key with the zero rows, which define none.
func NewSchemaCache(src Source) *SchemaCache {
	return &SchemaCache{
		src: src, schemas: map[*model]*Schema{}, statements: map[*model]*NormalizedSchema{},
		besideRefs: map[*Schema]*Schema{}, references: map[*Schema]*Schema{}, without: map[withoutKey]*Schema{},
		expansions: map[*Schema]*Schema{}, conjoined: map[conjoinedKey]*NormalizedSchema{},
	}
}

// withoutKey names a schema read less some of its keys: the schema, and the
// keys, in the order it writes them, joined by a byte no key can hold.
type withoutKey struct {
	schema *Schema
	keys   string
}

// Without returns schema read less each key names, schema itself where it
// writes none of them: a copy read as a schema written with the other keys
// alone would be, with a statement of its own listing no entry. A reader handed
// it reads none of the keys left out, as an allOf entry folding only what its
// conjuncts agree on is read (docs/compilers/openapi.md#allof-inline-residue).
// It is built once per schema and set of keys.
func (t *SchemaCache) Without(schema *Schema, names []string) *Schema {
	var left []string
	for _, key := range schema.Keys {
		if slices.Contains(names, key.Name) {
			left = append(left, key.Name)
		}
	}
	if len(left) == 0 {
		return schema
	}
	key := withoutKey{schema: schema, keys: strings.Join(left, "\x00")}
	if held, ok := t.without[key]; ok {
		return held
	}
	less := *schema
	less.of, less.Ref, less.PositionRef, less.EntrySiblingRef = nil, nil, nil, nil
	named := func(name string) bool { return slices.Contains(left, name) }
	less.Keys = slices.DeleteFunc(slices.Clone(schema.Keys), func(entryKey Key) bool { return named(entryKey.Name) })
	less.Extensions = slices.DeleteFunc(slices.Clone(schema.Extensions), func(extension Extension) bool { return named(extension.Name) })
	less.Unknown = slices.DeleteFunc(slices.Clone(schema.Unknown), named)
	less.partial = true
	index(&less)
	content := make([]*yaml.Node, 0, 2*len(less.Keys))
	for _, entryKey := range less.Keys {
		content = append(content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: entryKey.Name}, entryKey.Node)
	}
	less.Node = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: content}
	less.Kinds, less.Values, less.Format, less.Number, less.String = nil, nil, nil, nil, nil
	less.Array, less.Object, less.Choice, less.Logic, less.Annotations = nil, nil, nil, nil, nil
	fillListed(&less)
	less.of = &NormalizedSchema{Schema: &less}
	t.without[key] = &less
	return &less
}

// Expansion returns the statement of the reference schema makes, writing a
// dynamic one under keyword whose value is value, expanded to land on at
// (docs/compilers/openapi.md#dynamic-ref): a schema object writing it alone,
// bound to at as a $ref landing there is, which a composition takes as its
// entry as it takes a $ref's. It is built once for schema.
func (t *SchemaCache) Expansion(schema *Schema, keyword string, value *yaml.Node, at reftable.DocumentPointer) *NormalizedSchema {
	if otherSchema, ok := t.expansions[schema]; ok {
		return otherSchema.of
	}
	site := reftable.SchemaRef{Site: schema.At, Hop: reftable.Hop{Target: at, Ref: value.Value, Status: reftable.Resolved}, Keyword: keyword}
	otherSchema := &Schema{At: schema.At, Ref: &Reference{Keyword: keyword, Text: value.Value, Entry: site, Bound: true}, m: schema.m}
	if i, _ := schema.find(keyword); i >= 0 {
		otherSchema.Keys = []Key{schema.Keys[i]}
	}
	otherSchema.Node = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: keyword}, value,
	}}
	otherSchema.of = &NormalizedSchema{Schema: otherSchema}
	t.expansions[schema] = otherSchema
	return otherSchema.of
}

// ReferenceTargets returns the table of the documents t's bindings read, nil
// for a nil t and for bindings that read none.
func (t *SchemaCache) ReferenceTargets() *reftable.ReferenceTargetTable {
	if t == nil {
		return nil
	}
	return t.src.Bindings.Table()
}

// At returns the statement of the schema the bindings hold at documentPointer,
// a FormAbsent one where they hold none.
func (t *SchemaCache) At(documentPointer reftable.DocumentPointer) *NormalizedSchema {
	return t.Of(t.src.Bindings.SchemaAt(documentPointer))
}

// Subschema returns the statement of the schema subschema names.
func (t *SchemaCache) Subschema(subschema Subschema) *NormalizedSchema {
	return t.Of(subschema.m)
}

// Read returns the statement of the schema object schema, for a caller
// lowering an entry as a position of its own: the one Of built over schema,
// which schema keeps, so that a schema read once more costs no lookup, or, for
// the keywords beside an allOf entry's reference (besideRefOf), one listing its
// own allOf and no reference. A nil schema reads as FormAbsent, and so does one
// no table read, which holds no value. schema is one t read: a schema another
// table built a statement over keeps that statement, whichever table is asked.
func (t *SchemaCache) Read(schema *Schema) *NormalizedSchema {
	switch {
	case schema == nil:
		return t.Of(nil)
	case schema.of != nil:
		return schema.of
	case schema.EntrySiblingRef != nil:
		st := &NormalizedSchema{Schema: schema}
		schema.of = st
		t.flatten(st)
		return st
	}
	return t.Of(schema.m)
}

// readKeys places each key schema's node writes, in the order the parser holds
// them (yamltree.View.MappingPairs), in the slot rules give it, marks those
// schema.Unknown lists, the keys the parser's model holds no field for, and
// marks schema Truncated where its merges run past yamltree.MergeDepthLimit.
// Past indexAbove keys it indexes them first, so that marking, and every later
// Key, finds a key without scanning.
func readKeys(schema *Schema, rules specrules.SchemaRules) {
	view := yamltree.New()
	pairs := view.MappingPairs(schema.Node)
	schema.Truncated = !view.Expanded(schema.Node)
	if len(pairs) == 0 {
		return
	}
	schema.Keys = make([]Key, len(pairs))
	for i, pair := range pairs {
		slot, later := rules.Slot(pair.Key)
		schema.Keys[i] = Key{Name: pair.Key, Node: pair.Val, Slot: slot, DefinedOnlyInLaterMinor: later,
			Form: rules.FormOf(pair.Key, pair.Val), Modeled: true}
	}
	index(schema)
	for _, name := range schema.Unknown {
		if i, _ := schema.find(name); i >= 0 {
			schema.Keys[i].Modeled = false
		}
	}
}

// index maps each key of schema to its place, past indexAbove keys, and leaves
// schema none at or below it.
func index(schema *Schema) {
	schema.index = nil
	if len(schema.Keys) <= indexAbove {
		return
	}
	schema.index = make(map[string]int, len(schema.Keys))
	for i, key := range schema.Keys {
		schema.index[key.Name] = i
	}
}

// flatten lists the inline allOf entries of st's schema as the lowering
// flattens them: in source order, depth first, an entry writing a reference
// beside other keywords (conjoins) listed as that reference and then those
// keywords (besideRefOf), an entry that writes an allOf and no reference,
// whatever else it writes, replaced by its entries and then listed itself as a
// Wrapper, while at most MaxFlattenDepth lists hold it, and listed Capped past
// that. It walks an explicit stack of at most MaxFlattenDepth+1 lists, reading
// each entry's schema object and never an entry's statement, so it adds no
// recursion.
func (t *SchemaCache) flatten(st *NormalizedSchema) {
	t.flattenFrom(st, st.AllOf, nil)
}

// flattenFrom appends to st's entries those of list, each flattened as flatten
// flattens an allOf entry, the first of the lists it walks: its entry i is
// written at rels[i] below st's schema where rels names one each, and at
// /allOf/<i> where rels is nil.
func (t *SchemaCache) flattenFrom(st *NormalizedSchema, list []Subschema, rels []jsontext.Pointer) {
	type frame struct {
		list  []Subschema
		rels  []jsontext.Pointer
		next  int
		owner *Schema
		rel   jsontext.Pointer
	}
	stack := []frame{{list: list, rels: rels}}
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		if top.next == len(top.list) {
			owner, rel := top.owner, top.rel
			stack = stack[:len(stack)-1]
			if owner != nil {
				st.Entries = append(st.Entries, AllOfConjunct{Schema: owner, Rel: rel, Wrapper: true})
			}
			continue
		}
		entry := t.read(top.list[top.next].m)
		rel := top.rel + "/allOf/" + jsontext.Pointer(strconv.Itoa(top.next))
		if top.rels != nil {
			rel = top.rels[top.next]
		}
		top.next++
		if conjoins(entry) {
			st.Entries = append(st.Entries, AllOfConjunct{Schema: t.reference(entry), Rel: rel, Split: true})
			entry = t.besideRefOf(entry)
		}
		wraps := entry.Ref == nil && len(entry.AllOf) > 0
		if wraps && len(stack) <= MaxFlattenDepth {
			stack = append(stack, frame{list: entry.AllOf, owner: entry, rel: rel})
			continue
		}
		st.Entries = append(st.Entries, AllOfConjunct{Schema: entry, Rel: rel, Capped: wraps})
	}
}

// Conjoined returns the statement of the allOf of position's body, less the
// keys drop names and the keywords at holder writing the union, and branch,
// one branch of that union written at rel below position. Its Rels stay
// position's, so each conjunct is read where it is written. It is built once
// per position and branch.
func (t *SchemaCache) Conjoined(position *Schema, drop []string, holder jsontext.Pointer, branch *NormalizedSchema, rel jsontext.Pointer,
) *NormalizedSchema {
	key := conjoinedKey{position: position, rel: rel}
	if st, ok := t.conjoined[key]; ok {
		return st
	}
	conjunction := *t.Without(position, drop)
	conjunction.PositionRef, conjunction.AllOf = position.PositionRef, nil
	for i, sub := range position.AllOf {
		// An entry holding more than the holder stays, its union read once
		// more beside the branch it lists, which admits what the branch does.
		if entry := t.read(sub.m); "/allOf/"+jsontext.Pointer(strconv.Itoa(i)) != holder || conjoins(entry) || len(entry.AllOf) > 0 {
			conjunction.AllOf = append(conjunction.AllOf, sub)
		}
	}
	sub := Subschema{m: branch.m}
	conjunction.AllOf = append(conjunction.AllOf, sub)
	st := &NormalizedSchema{Schema: &conjunction}
	conjunction.of = st
	for _, entry := range t.Read(position).Entries {
		if holder != "" && entry.Rel == holder && entry.Ref == nil {
			continue
		}
		if entry.Ref == nil {
			entry.Schema = t.withoutBeside(entry.Schema, drop)
		}
		st.Entries = append(st.Entries, entry)
	}
	t.flattenFrom(st, []Subschema{sub}, []jsontext.Pointer{rel})
	t.conjoined[key] = st
	return st
}

// withoutBeside is Without for an allOf entry, which may write its keys beside
// a reference: the keys beside it read less those drop names, still naming
// that reference as written beside them (Schema.EntrySiblingRef).
func (t *SchemaCache) withoutBeside(schema *Schema, drop []string) *Schema {
	less := t.Without(schema, drop)
	if less == schema || schema.EntrySiblingRef == nil {
		return less
	}
	beside := *less
	beside.EntrySiblingRef = schema.EntrySiblingRef
	beside.of = &NormalizedSchema{Schema: &beside}
	return &beside
}

// conjoinedKey names the conjunction of a position with the branch written at
// rel below it (Conjoined).
type conjoinedKey struct {
	position *Schema
	rel      jsontext.Pointer
}

// conjoins reports whether schema writes a reference and a key beside it that
// it reads. JSON Schema applies the keywords beside a $ref to the instance with
// it (Core 2020-12 §8.2.3.1), so schema says what an allOf of the two says: the
// reference is one conjunct and the keywords beside it another
// (docs/compilers/openapi.md#ref-use-site). A reference merged in past
// yamltree.MergeDepthLimit, which no key of schema names, conjoins as any does.
func conjoins(schema *Schema) bool {
	if schema.Form != FormObject || schema.Ref == nil {
		return false
	}
	return slices.ContainsFunc(schema.Keys, func(key Key) bool { return ReadBeside(key, schema.Ref.Keyword) })
}

// refKey returns the place in schema, which writes a reference, of the key
// naming it, and false where none does: the model holds a $ref merged in past
// yamltree.MergeDepthLimit, which schema's keys do not list (Truncated).
func refKey(schema *Schema) (int, bool) {
	i, _ := schema.find(schema.Ref.Keyword)
	return i, i >= 0
}

// own returns the schema object js holds as its statement reads it: the
// object itself, or, for one writing a reference beside other keys
// (conjoins), the keywords beside its reference, which is the statement's
// first entry.
func (t *SchemaCache) own(js *model) *Schema {
	schema := t.read(js)
	if conjoins(schema) {
		return t.wordsOf(schema)
	}
	return schema
}

// wordsOf returns schema, which conjoins and a position writes, less its
// reference (lessReference), and the reference as its PositionRef: the
// position's statement lists the two. Of builds it once.
func (t *SchemaCache) wordsOf(schema *Schema) *Schema {
	lessened := lessReference(schema)
	lessened.PositionRef = t.reference(schema)
	return lessened
}

// besideRefOf returns schema, an allOf entry that conjoins, less its reference
// (lessReference): the conjunct its composition lists after that reference,
// as `{allOf: [{$ref: …}, {…}]}` lists it. It writes no reference, its node
// holding its keys alone, so no reader of the composition's conjuncts reads
// the reference twice; it names it EntrySiblingRef, for a reader of how its
// keys are spelt (docs/compilers/openapi.md#ref-use-site).
func (t *SchemaCache) besideRefOf(schema *Schema) *Schema {
	if cached, ok := t.besideRefs[schema]; ok {
		return cached
	}
	otherSchema := lessReference(schema)
	otherSchema.EntrySiblingRef = t.reference(schema)
	content := make([]*yaml.Node, 0, 2*len(otherSchema.Keys))
	for _, key := range otherSchema.Keys {
		content = append(content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key.Name}, key.Node)
	}
	otherSchema.Node = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: content}
	t.besideRefs[schema] = otherSchema
	return otherSchema
}

// lessReference returns a copy of schema, which conjoins, holding every key but
// the one writing its reference, and every slot it fills. It shares schema's
// values.
func lessReference(schema *Schema) *Schema {
	copied := *schema
	copied.Ref, copied.of = nil, nil
	copied.Keys = slices.DeleteFunc(slices.Clone(schema.Keys), func(key Key) bool { return key.Name == schema.Ref.Keyword })
	index(&copied)
	return &copied
}

// reference returns the reference schema, which conjoins, writes, as a schema
// object writing it alone, its node too, and its statement, which lists no
// entry. A reference no key of schema names is read from its text.
func (t *SchemaCache) reference(schema *Schema) *Schema {
	if cached, ok := t.references[schema]; ok {
		return cached
	}
	otherSchema := &Schema{At: schema.At, Ref: schema.Ref, m: schema.m}
	value := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: schema.Ref.Text}
	if i, named := refKey(schema); named {
		otherSchema.Keys, value = []Key{schema.Keys[i]}, schema.Keys[i].Node
	}
	// Its node writes the reference alone, so it reads as the entry
	// `{$ref: …}` would, not as the object it is written in.
	otherSchema.Node = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: schema.Ref.Keyword}, value,
	}}
	otherSchema.of = &NormalizedSchema{Schema: otherSchema}
	t.references[schema] = otherSchema
	return otherSchema
}

// open makes schema's struct of slot, where it has none yet: a key of the
// slot's keywords opens it, whether or not its value is read.
func open(schema *Schema, slot specrules.Slot) {
	switch {
	case slot == specrules.SlotKinds && schema.Kinds == nil:
		schema.Kinds = &Kinds{}
	case slot == specrules.SlotValues && schema.Values == nil:
		schema.Values = &Values{}
	case slot == specrules.SlotFormat && schema.Format == nil:
		schema.Format = &Format{}
	case slot == specrules.SlotNumber && schema.Number == nil:
		schema.Number = &Number{}
	case slot == specrules.SlotText && schema.String == nil:
		schema.String = &String{}
	case slot == specrules.SlotArray && schema.Array == nil:
		schema.Array = &Array{}
	case slot == specrules.SlotObject && schema.Object == nil:
		schema.Object = &Object{}
	case slot == specrules.SlotChoice && schema.Choice == nil:
		schema.Choice = &Choice{}
	case slot == specrules.SlotLogic && schema.Logic == nil:
		schema.Logic = &Logic{}
	case slot == specrules.SlotNotes && schema.Annotations == nil:
		schema.Annotations = &Annotations{}
	}
}
