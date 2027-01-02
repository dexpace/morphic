// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package census

import (
	"fmt"
	"go/constant"
	"go/token"
	"go/types"
	"reflect"
	"slices"
	"strings"

	"github.com/dexpace/morphic/internal/decls"
	"github.com/dexpace/morphic/internal/jsonshape"
	"github.com/dexpace/morphic/ir"
)

// IRCoverageSchema is every fact a census counts, read from one package's
// declarations through the JSON shape its root reaches, never listed by hand:
// each member of its structs, the emptiness of each member whose empty value
// differs from its absence, and each value of its enumerations. The zero value
// holds none.
type IRCoverageSchema struct {
	pkgPath string
	// facts are the member facts in the order a report lists them.
	facts   []memberFact
	structs map[string]*structFacts
	sums    map[string]map[variantKey]valueKey
	enums   map[string]*enumeration
	// sortedEnums lists the enumerations by name.
	sortedEnums []*enumeration
}

// memberFact names one member, "<Struct>.<json>", and says whether its
// emptiness is a fact of its own.
type memberFact struct {
	name      string
	emptiable bool
}

// structFacts is what a census reads of one struct type: the Go name of each
// of its fields, by index, and the members among them.
type structFacts struct {
	fields  []string
	members []member
}

// member is one struct member the census counts.
type member struct {
	// index is the member's position among its struct's fields.
	index int
	memberFact
}

// variantKey names a type a sealed sum holds, and whether through a pointer.
type variantKey struct {
	name      string
	byPointer bool
}

// enumeration is a named type that declares constants: its values, each by
// its spelling as a Go literal, so a string quoted and an integer in decimal.
type enumeration struct {
	name     string
	declared map[string]constant.Value
}

// NewIRCoverageSchema derives the coverage schema of ir.Document. It reads
// package ir's declarations through go/packages, which resolves the import path
// from the working directory, so it fails outside the module, and it refuses
// declarations of another IRVersion than this build's, which would describe a
// different IR.
func NewIRCoverageSchema() (IRCoverageSchema, error) {
	return newIRCoverageSchema(ir.IRVersion)
}

// newIRCoverageSchema derives the coverage schema of ir.Document from
// declarations that must be of the IRVersion version.
func newIRCoverageSchema(version string) (IRCoverageSchema, error) {
	root := reflect.TypeFor[ir.Document]()
	loadedPackage, err := decls.Load(root.PkgPath())
	if err != nil {
		return IRCoverageSchema{}, fmt.Errorf("census: %w", err)
	}
	if err := checkVersion(loadedPackage, version); err != nil {
		return IRCoverageSchema{}, err
	}
	return schemaOf(loadedPackage, root.Name())
}

// checkVersion refuses the package loadedPackage unless its IRVersion constant
// is want.
func checkVersion(loadedPackage *decls.Package, want string) error {
	c, isConst := loadedPackage.Types.Scope().Lookup("IRVersion").(*types.Const)
	if !isConst || c.Val().Kind() != constant.String {
		return fmt.Errorf("census: %s declares no IRVersion string constant", loadedPackage.Types.Path())
	}
	if got := constant.StringVal(c.Val()); got != want {
		return fmt.Errorf("census: this build reads IRVersion %s, but the declarations it read are of %s: "+
			"run it from the checkout it was built in", want, got)
	}
	return nil
}

// schemaOf derives the coverage schema of the named type root, which
// loadedPackage declares. A type of another package that the root reaches is no
// fact of this one.
func schemaOf(loadedPackage *decls.Package, root string) (IRCoverageSchema, error) {
	shape, err := jsonshape.Extract(loadedPackage, root)
	if err != nil {
		return IRCoverageSchema{}, fmt.Errorf("census: %w", err)
	}
	schema := IRCoverageSchema{
		pkgPath: loadedPackage.Types.Path(),
		structs: map[string]*structFacts{},
		sums:    map[string]map[variantKey]valueKey{},
		enums:   map[string]*enumeration{},
	}
	var sums []jsonshape.Type
	for _, jsonshapeType := range shape.Types {
		if jsonshapeType.Named.Obj().Pkg() != loadedPackage.Types {
			continue
		}
		if err := schema.add(jsonshapeType); err != nil {
			return IRCoverageSchema{}, err
		}
		if jsonshapeType.DiscriminatorType != nil {
			sums = append(sums, jsonshapeType)
		}
	}
	// A discriminator names its enumeration, which may sort after the sum.
	for _, jsonshapeType := range sums {
		if err := schema.addSum(jsonshapeType); err != nil {
			return IRCoverageSchema{}, err
		}
	}
	slices.SortFunc(schema.facts, func(a, b memberFact) int { return strings.Compare(a.name, b.name) })
	return schema, nil
}

// add records the facts the type jsonshapeType declares: a struct's members and
// an enumeration's values.
func (s *IRCoverageSchema) add(jsonshapeType jsonshape.Type) error {
	if structType, isStruct := jsonshapeType.Named.Underlying().(*types.Struct); isStruct {
		return s.addStruct(jsonshapeType, structType)
	}
	if len(jsonshapeType.Constants) > 0 {
		return s.addEnum(jsonshapeType)
	}
	return nil
}

// addStruct records the members of the struct jsonshapeType, each under its
// JSON name, leaving out an embedding, whose members are its own. Every field
// must be one the encoder reads, since the walk a census counts by reads every
// field.
func (s *IRCoverageSchema) addStruct(jsonshapeType jsonshape.Type, structType *types.Struct) error {
	name := jsonshapeType.Named.Obj().Name()
	sf := &structFacts{fields: make([]string, structType.NumFields())}
	read := make([]bool, structType.NumFields())
	for _, jsonshapeMember := range jsonshapeType.Members {
		read[jsonshapeMember.Index] = true
		if jsonshapeMember.Embedded {
			continue
		}
		fact := memberFact{name: name + "." + jsonshapeMember.Name, emptiable: emptiable(jsonshapeMember)}
		sf.members = append(sf.members, member{index: jsonshapeMember.Index, memberFact: fact})
		s.facts = append(s.facts, fact)
	}
	for i := range structType.NumFields() {
		sf.fields[i] = structType.Field(i).Name()
		if !read[i] {
			return fmt.Errorf("census: the encoder does not write %s.%s, so a census would count what it holds",
				name, sf.fields[i])
		}
	}
	s.structs[name] = sf
	return nil
}

// emptiable reports whether an empty value of the member member means something
// its absence does not: member is a slice or a map tagged omitzero, which the
// encoder writes as [] or {} when it is empty and leaves out only when it is
// nil.
func emptiable(member jsonshape.Member) bool {
	switch member.Field.Type().Underlying().(type) {
	case *types.Slice, *types.Map:
		return slices.Contains(member.Options, "omitzero")
	default:
		return false
	}
}

// addEnum records the values the constants of jsonshapeType give it. It refuses
// a constant that is neither a string nor an integer, since no value of it
// could be counted.
func (s *IRCoverageSchema) addEnum(jsonshapeType jsonshape.Type) error {
	enum := &enumeration{name: jsonshapeType.Named.Obj().Name(), declared: map[string]constant.Value{}}
	for _, c := range jsonshapeType.Constants {
		if k := c.Val().Kind(); k != constant.String && k != constant.Int {
			return fmt.Errorf("census: constant %s has kind %s, want String or Int", c.Name(), k)
		}
		enum.declared[c.Val().ExactString()] = c.Val()
	}
	s.enums[enum.name] = enum
	s.sortedEnums = append(s.sortedEnums, enum)
	return nil
}

// addSum records the variants of the sealed sum jsonshapeType, each with the
// value of its discriminator, which no field holds. The discriminator must be
// one of the package's enumerations, which is where a report lists its values.
func (s *IRCoverageSchema) addSum(jsonshapeType jsonshape.Type) error {
	pkg := jsonshapeType.Named.Obj().Pkg()
	spelled := types.TypeString(jsonshapeType.DiscriminatorType, types.RelativeTo(pkg))
	tag, isNamed := types.Unalias(jsonshapeType.DiscriminatorType).(*types.Named)
	if !isNamed || tag.Obj().Pkg() != pkg {
		return fmt.Errorf("census: %s is tagged by %s, which is no type of its package", jsonshapeType.Named.Obj().Name(), spelled)
	}
	if _, isEnum := s.enums[tag.Obj().Name()]; !isEnum {
		return fmt.Errorf("census: %s is tagged by %s, which declares no constants", jsonshapeType.Named.Obj().Name(), spelled)
	}
	variants := map[variantKey]valueKey{}
	for _, variant := range jsonshapeType.Variants {
		key := variantKey{name: variant.Named.Obj().Name(), byPointer: variant.ByPointer}
		variants[key] = valueKey{enum: tag.Obj().Name(), spelling: variant.DiscriminatorValue.ExactString()}
	}
	s.sums[jsonshapeType.Named.Obj().Name()] = variants
	return nil
}

// declares reports whether the schema's package declares t, a named type, so
// that its values hold facts. The zero schema declares none.
func (s *IRCoverageSchema) declares(t reflect.Type) bool {
	return s.pkgPath != "" && t.PkgPath() == s.pkgPath
}

// compareValues orders two values of one enumeration: integers by magnitude,
// strings by their text.
func compareValues(a, b constant.Value) int {
	if a.Kind() == constant.String {
		return strings.Compare(constant.StringVal(a), constant.StringVal(b))
	}
	return constant.Sign(constant.BinaryOp(a, token.SUB, b))
}
