// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/ir"
)

// partUnions remembers what a run's parts and items read of the types they
// name (schemactx.FixupStore), so a union many name is read once a run (GitHub
// #1460): its members (unionMembers), the flags they give a part
// (partTypeFlags), the values an encoding applies to (partValues) and the
// default content type (defaultContentType). The deferred settlements of part
// keys and item defaults (partKeys.Settle, itemDefault.Settle) alone fill it.
// It reads a type's alias chain and its kind, a union's variants and a list's
// or tuple's elements, which no settlement rewrites: a fold, a completion,
// rewrites a model's members before every deferred one
// (compilerkit.TypeInterner.QueueFixupFirst).
type partUnions struct {
	members  map[ir.TypeID]unionRead
	flags    map[unionFlagsKey]structuralFlags
	values   map[ir.TypeID]unionRead
	defaults map[defaultKey]defaultRead
}

// defaultKey is a default content type the store keeps: for a part declared
// of type of, or, where item is set, for the items of type of a sequential
// body holds, under rules, encodedBy saying what the declarations write of
// contentEncoding.
type defaultKey struct {
	rules     specrules.EncodingRules
	of        ir.TypeID
	encodedBy contentEncoding
	item      bool
}

// defaultRead is a default content type the store keeps, and whether the
// values it applies to were read.
type defaultRead struct {
	types []string
	ok    bool
}

// unionRead is a list of types read off a union, and whether it was read.
type unionRead struct {
	refs []ir.TypeRef
	ok   bool
}

// unionFlagsKey is a union whose flags a part reads, in a multipart body or
// not.
type unionFlagsKey struct {
	id        ir.TypeID
	multipart bool
}

// structuralFlags are the structural flags a part's type gives it
// (partTypeFlags). flagsUndecided is the zero value: the type is a kind the
// reading cannot answer for, so neither multi nor file can be set. The four
// decided states encode the (multi, file) combinations: multi where the part
// repeats, file where it is raw bytes in a multipart body.
type structuralFlags uint8

const (
	// flagsUndecided is the zero value: a type whose structural flags cannot
	// be decided from the lowered type alone.
	flagsUndecided structuralFlags = iota
	// flagsNone is a decided part that neither repeats nor carries raw bytes.
	flagsNone
	// flagsFile is a decided single-value raw-bytes part.
	flagsFile
	// flagsMulti is a decided repeated non-file part.
	flagsMulti
	// flagsMultiFile is a decided repeated raw-bytes part.
	flagsMultiFile
)

// decidedFlags returns the decided structuralFlags for the (multi, file) pair.
func decidedFlags(multi, file bool) structuralFlags {
	switch {
	case multi && file:
		return flagsMultiFile
	case multi:
		return flagsMulti
	case file:
		return flagsFile
	default:
		return flagsNone
	}
}

// isDecided reports whether f was decided from the lowered type.
func (f structuralFlags) isDecided() bool { return f != flagsUndecided }

// isMulti reports whether f marks a part that repeats per array item.
func (f structuralFlags) isMulti() bool { return f == flagsMulti || f == flagsMultiFile }

// isFile reports whether f marks a part carrying raw bytes.
func (f structuralFlags) isFile() bool { return f == flagsFile || f == flagsMultiFile }

// combine merges two declarations' structural flags: undecided if either is
// undecided, else multi if either repeats and file if both carry raw bytes.
func (f structuralFlags) combine(other structuralFlags) structuralFlags {
	if !f.isDecided() || !other.isDecided() {
		return flagsUndecided
	}
	return decidedFlags(f.isMulti() || other.isMulti(), f.isFile() && other.isFile())
}

// newPartUnions returns a partUnions that has read nothing.
func newPartUnions() *partUnions {
	return &partUnions{
		members:  map[ir.TypeID]unionRead{},
		flags:    map[unionFlagsKey]structuralFlags{},
		values:   map[ir.TypeID]unionRead{},
		defaults: map[defaultKey]defaultRead{},
	}
}

// partDefault returns the default content type of a part decl declares
// (defaultContentType over partValues), read once for each type, rules and
// encodedBy, and false where the values it applies to are not read. The list
// is shared, so a caller copies it before keeping it.
func (u *partUnions) partDefault(chains *runChains, rules specrules.EncodingRules, decl *ir.Property, encodedBy contentEncoding) ([]string, bool) {
	key := defaultKey{rules: rules, of: decl.Type.Target, encodedBy: encodedBy}
	if cached, read := u.defaults[key]; read {
		return cached.types, cached.ok
	}
	var read defaultRead
	if values, ok := partValues(u, chains, []*ir.Property{decl}); ok {
		read = defaultRead{types: defaultContentType(u, chains, rules, values, encodedBy), ok: true}
	}
	u.defaults[key] = read
	return read.types, read.ok
}

// itemDefault returns the default content type of the items of type item a
// sequential body holds, read once for each type, rules and encodedBy. The
// list is shared, so a caller copies it before keeping it.
func (u *partUnions) itemDefault(chains *runChains, rules specrules.EncodingRules, item ir.TypeRef, encodedBy contentEncoding) []string {
	key := defaultKey{rules: rules, of: item.Target, encodedBy: encodedBy, item: true}
	if cached, read := u.defaults[key]; read {
		return cached.types
	}
	types := defaultContentType(u, chains, rules, []ir.TypeRef{item}, encodedBy)
	u.defaults[key] = defaultRead{types: types, ok: true}
	return types
}

// partUnionsOf returns the run's partUnions, which every copy of serviceContext
// shares.
func partUnionsOf(serviceContext servicectx.Context) *partUnions {
	return schemactx.FixupStore(serviceContext.Context, newPartUnions)
}

// membersOf returns the members of union (unionMembers), read once.
func (u *partUnions) membersOf(chains *runChains, union *ir.Union) ([]ir.TypeRef, bool) {
	if cached, read := u.members[union.ID]; read {
		return cached.refs, cached.ok
	}
	refs, ok := unionMembers(chains, union)
	refs = slices.Clip(refs)
	u.members[union.ID] = unionRead{refs: refs, ok: ok}
	return refs, ok
}

// flagsOf returns the structural flags union's members give a part
// (partTypeFlags), read once for a multipart body and once for any other.
func (u *partUnions) flagsOf(chains *runChains, union *ir.Union, multipart bool) structuralFlags {
	key := unionFlagsKey{id: union.ID, multipart: multipart}
	if flags, read := u.flags[key]; read {
		return flags
	}
	members, ok := u.membersOf(chains, union)
	flags := flagsUndecided
	if ok {
		multi, file := false, multipart && len(members) > 0
		for _, member := range members {
			read := memberFlags(chains, member, multipart)
			multi, file = multi || read.isMulti(), file && read.isFile()
		}
		flags = decidedFlags(multi, file)
	}
	u.flags[key] = flags
	return flags
}

// valuesOf returns the values an encoding of a part of type union applies to
// (partValues): each member's items, read once. The list is shared, so a
// caller reads it and never writes it.
func (u *partUnions) valuesOf(chains *runChains, union *ir.Union) ([]ir.TypeRef, bool) {
	if cached, read := u.values[union.ID]; read {
		return cached.refs, cached.ok
	}
	members, ok := u.membersOf(chains, union)
	var values []ir.TypeRef
	if ok {
		for _, typeRef := range members {
			values = append(values, itemsOf(chains, typeRef)...)
		}
	}
	values = slices.Clip(values)
	u.values[union.ID] = unionRead{refs: values, ok: ok}
	return values, ok
}
