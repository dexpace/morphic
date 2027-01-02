// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package census

import (
	"maps"
	"slices"

	"github.com/dexpace/morphic/internal/decls"
)

// ErrNoDeclaration is the error a census returns for a value its schema's
// declarations do not describe.
var ErrNoDeclaration = errNoDeclaration

// SchemaOf derives the coverage schema of the named type root, which
// loadedPackage declares.
func SchemaOf(loadedPackage *decls.Package, root string) (IRCoverageSchema, error) {
	return schemaOf(loadedPackage, root)
}

// NewIRCoverageSchemaOfVersion derives the IR's coverage schema from
// declarations that must be of the IRVersion version.
func NewIRCoverageSchemaOfVersion(version string) (IRCoverageSchema, error) {
	return newIRCoverageSchema(version)
}

// CheckVersion refuses loadedPackage unless its IRVersion constant is want.
func CheckVersion(loadedPackage *decls.Package, want string) error {
	return checkVersion(loadedPackage, want)
}

// AddAny counts the facts root holds, whatever its type.
func (c *Census) AddAny(root any) error {
	return c.add(root)
}

// WithoutStruct returns s as declarations would that have no struct named name.
func (s IRCoverageSchema) WithoutStruct(name string) IRCoverageSchema {
	s.structs = maps.Clone(s.structs)
	delete(s.structs, name)
	return s
}

// WithFields returns s as declarations would that give the struct name the
// fields named.
func (s IRCoverageSchema) WithFields(name string, fields ...string) IRCoverageSchema {
	s.structs = maps.Clone(s.structs)
	sf := *s.structs[name]
	sf.fields = slices.Clone(fields)
	s.structs[name] = &sf
	return s
}

// WithoutVariant returns s as declarations would in which the sum holds no
// variant named variant.
func (s IRCoverageSchema) WithoutVariant(sum, variant string, byPointer bool) IRCoverageSchema {
	s.sums = maps.Clone(s.sums)
	s.sums[sum] = maps.Clone(s.sums[sum])
	delete(s.sums[sum], variantKey{name: variant, byPointer: byPointer})
	return s
}
