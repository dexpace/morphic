// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"reflect"
	"slices"
	"strings"
)

var (
	_ Visitor         = (*IDReferences)(nil)
	_ FilteredVisitor = (*IDReferences)(nil)
)

// propertyIDType is the reflect.Type of [PropertyID], the one class of ID no
// registry resolves; see [IDReferences] for why.
var propertyIDType = reflect.TypeFor[PropertyID]()

// ownIDField names the field of a struct that holds the identity the struct
// declares. A string of a map-keyed class at such a field is its node's
// declaration, which irverify holds to the node's key, and no reference.
// TestIDReferences_AKeyedClassIsNamedIDOnlyWhereDeclared holds that no struct
// names a field so unless it declares.
const ownIDField = "ID"

// IDReference is one typed-ID reference a walk reached: its class, the ID it
// names, and where it sits.
type IDReference struct {
	// IDType is the Go type of the ID, which names the registry it resolves in.
	IDType reflect.Type
	// ID is the identity referenced.
	ID string
	// Path locates the reference, as [WalkDocument] spells it.
	Path string
}

// IDReferences gathers, as a [Visitor], the typed-ID references a walk reaches
// and what they resolve against, so both checkers report a dangling reference
// alike. A value's Go type is what makes it a reference: a [ChannelID]
// references Document.Channels wherever it sits, bar a registry node's own ID,
// so no field is listed and none can be forgotten.
//
// Integer indices have nothing to key on, and a [PropertyID] names a position
// inside a model, so neither is kept; each is resolved by hand where checked.
// Only [NewIDReferences] builds a usable one, for one walk on one goroutine.
type IDReferences struct {
	// labels names the registry each class of reference resolves in, and so
	// holds every class a reference can be of.
	labels map[reflect.Type]string
	// keyed holds, for each class a Document map is keyed by, the keys that map
	// holds.
	keyed map[reflect.Type]map[string]bool
	// declared holds the IDs the walk's nodes declare for every other class,
	// read through ids.
	declared map[reflect.Type]map[string]bool
	ids      IDLookup
	// sites holds the references that may not resolve, in walk order, each
	// with its path unspelled at the same position of paths.
	sites []IDReference
	paths PathLog
}

// NewIDReferences returns the IDReferences of a walk of doc, holding the IDs
// each of doc's map-keyed registries declares. Every other class resolves
// against what the walk's nodes declare, PropertyID aside; such a registry is
// labelled "<noun> declarations". A nil doc keys nothing, so a reference into
// one of its maps is unresolved rather than the call panicking.
func NewIDReferences(doc *Document) *IDReferences {
	idReferences := &IDReferences{
		labels:   map[reflect.Type]string{},
		keyed:    map[reflect.Type]map[string]bool{},
		declared: map[reflect.Type]map[string]bool{},
	}
	for _, reg := range keyedRegistries() {
		idReferences.labels[reg.class] = reg.label
		idReferences.keyed[reg.class] = registryKeys(doc, reg.index)
	}
	for class := range idClasses {
		if _, keyed := idReferences.keyed[class]; keyed || class == propertyIDType {
			continue
		}
		idReferences.labels[class] = EntityKindName(class) + " declarations"
	}
	return idReferences
}

// WalkFilter names the values Visit reads: structs for declarations and named
// strings for typed-ID references.
func (*IDReferences) WalkFilter() WalkFilter {
	return WalkFilter{Kinds: WalkStructs | WalkNamedStrings}
}

// Visit records the identity value declares, if any, and keeps value if it is a
// reference that may not resolve, asking for value's children either way.
//
// A reference resolving as the walk reaches it, in a map-keyed registry or to
// an identity already declared, is not kept. A map-keyed node's own ID is its
// declaration, never kept. Any other is kept for [IDReferences.Unresolved], its
// path unspelled, since a declared class's registry is complete only once the
// walk is over. An empty ID is no reference: some positions spell "none" with
// one (Discriminator.Default).
func (r *IDReferences) Visit(value reflect.Value, at WalkPath) bool {
	switch value.Kind() {
	case reflect.Struct:
		r.declare(value)
	case reflect.String:
		r.refer(value, at)
	default:
		// no other kind is a reference or declares an identity
	}
	return true
}

// declare records the identity struct value declares, if any, unless a Document
// map keys its class: those resolve against the map, whatever a node declares.
func (r *IDReferences) declare(value reflect.Value) {
	class, id, declares := r.ids.DeclaredIDOf(value)
	if !declares || id == "" {
		return
	}
	if _, keyed := r.keyed[class]; keyed {
		return
	}
	ids := r.declared[class]
	if ids == nil {
		ids = map[string]bool{}
		r.declared[class] = ids
	}
	ids[id] = true
}

// refer keeps string value, reached at path, if it is a reference that may not
// resolve.
func (r *IDReferences) refer(value reflect.Value, path WalkPath) {
	id := value.String()
	if id == "" {
		return
	}
	class := value.Type()
	if _, isRef := r.labels[class]; !isRef {
		return
	}
	ids, keyed := r.keyed[class]
	if !keyed {
		ids = r.declared[class]
	}
	if ids[id] {
		return
	}
	if _, name, ok := path.Field(); keyed && ok && name == ownIDField {
		return
	}
	r.sites = append(r.sites, IDReference{IDType: class, ID: id})
	r.paths.Record(path)
}

// Unresolved returns, in walk order, the references the walk reached that
// resolve in no registry, each with its path. Only these have their paths
// spelled, so a kept reference that resolves once the walk is over costs none.
//
// A declared class's registry is complete only when the walk read every
// declaration. A walk cut short, as truncated says, would report a reference to
// a node past the cap as dangling, so nothing is claimed for such a class then;
// a map-keyed registry is read off the document and still answers.
func (r *IDReferences) Unresolved(truncated bool) []IDReference {
	if !slices.ContainsFunc(r.sites, func(idReference IDReference) bool { return r.dangles(idReference, truncated) }) {
		return nil
	}
	var out []IDReference
	for i, at := range r.paths.All() {
		if idReference := r.sites[i]; r.dangles(idReference, truncated) {
			idReference.Path = at.String()
			out = append(out, idReference)
		}
	}
	return out
}

// dangles reports whether the kept reference idReference resolves in no
// registry, as Unresolved says, truncated saying whether the walk was cut
// short.
func (r *IDReferences) dangles(idReference IDReference, truncated bool) bool {
	_, keyed := r.keyed[idReference.IDType]
	return keyed || (!truncated && !r.declared[idReference.IDType][idReference.ID])
}

// Declares reports whether a node the walk reached declares id as its identity
// of class, which is what a reference of a class no Document map keys resolves
// against. PropertyID is answered too, so a check holding one to a declared
// property need not read the declarations again. A map-keyed class is not: its
// references resolve against the map, so Declares reports false for it.
func (r *IDReferences) Declares(class reflect.Type, id string) bool {
	return r.declared[class][id]
}

// Label returns the name a report spells the registry of class with: the
// lowercased Document field that keys it — "types", "channels" — or "<noun>
// declarations" for a class the walk's declarations resolve. It is empty for a
// class no registry resolves.
func (r *IDReferences) Label(class reflect.Type) string {
	return r.labels[class]
}

// RegistryIDTypes returns the classes of ID a Document field keys a registry map
// by, such as [TypeID] for Types and [ChannelID] for Channels. It reads
// Document's type rather than a document, so it answers alike for every one,
// and covers a registry added to Document the moment it exists.
func RegistryIDTypes() map[reflect.Type]bool {
	regs := keyedRegistries()
	classes := make(map[reflect.Type]bool, len(regs))
	for _, reg := range regs {
		classes[reg.class] = true
	}
	return classes
}

// keyedRegistry is a Document field that keys a registry map by a class of ID:
// the field's index, that class, and the field's name lowercased, which a report
// spells the registry with.
type keyedRegistry struct {
	index int
	class reflect.Type
	label string
}

// keyedRegistries derives the registries Document keys by ID from its own shape:
// a field that is a map keyed by a named string type is one, and the key type
// names the class it resolves. Document.Unmodeled, keyed by plain string, names
// a source construct rather than an identity and is no registry.
func keyedRegistries() []keyedRegistry {
	var regs []keyedRegistry
	doc := reflect.TypeFor[Document]()
	for i := range doc.NumField() {
		field := doc.Field(i)
		if field.Type.Kind() != reflect.Map || !namedString(field.Type.Key()) {
			continue
		}
		regs = append(regs, keyedRegistry{index: i, class: field.Type.Key(), label: strings.ToLower(field.Name)})
	}
	return regs
}

// registryKeys returns the IDs the registry at Document field index keys in
// doc, as a set: one pass over the map, after which a lookup allocates
// nothing, where reflect.Value.MapIndex allocates the key it is given and the
// entry it copies out. A nil doc keys nothing.
func registryKeys(doc *Document, index int) map[string]bool {
	if doc == nil {
		return nil
	}
	member := reflect.ValueOf(doc).Elem().Field(index)
	ids := make(map[string]bool, member.Len())
	key := reflect.New(member.Type().Key()).Elem()
	for entries := member.MapRange(); entries.Next(); {
		key.SetIterKey(entries)
		ids[key.String()] = true
	}
	return ids
}

// EntityKindName names the reference class an ID type identifies: its type name minus
// the ID suffix, lowercased ("ChannelID" → "channel"). Both of Morphic's
// checkers spell a dangling-reference code with it, so one defect reads under
// one code whichever of them reports it.
func EntityKindName(idType reflect.Type) string {
	return strings.ToLower(strings.TrimSuffix(idType.Name(), "ID"))
}
