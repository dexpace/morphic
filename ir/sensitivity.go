// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

// SensitivityLookup reads whether a type is Sensitive, or whether its Base
// chain reaches one, across one registry (docs/ir/type-graph.md). A chain
// follows models and scalars, the kinds with a Base, and ends at a type the
// registry does not hold or a cycle. Each type whose Base it follows is read
// once per reader, so a chain many types or declarations name is walked once.
// Like a [FlattenedModel], it describes the registry as it was when it read it.
// A SensitivityLookup is not safe for concurrent use.
type SensitivityLookup struct {
	types TypeRegistry
	// known holds, for each type with a Base a walk has passed, whether its
	// chain reaches a Sensitive type: false while the type is on the chain
	// being read, so a chain returning to it ends there.
	known map[TypeID]bool
	// steps counts the turns the walks have taken, each reading one type: what
	// they cost.
	steps int
}

// NewSensitivityLookup returns a SensitivityLookup over types that has read
// nothing.
func NewSensitivityLookup(types TypeRegistry) *SensitivityLookup {
	return &SensitivityLookup{types: types}
}

// Sensitive reports whether id names a type that is Sensitive, or whose Base
// chain reaches one, a scalar's or a model's (docs/ir/type-graph.md). It is
// false for an empty ID, a type the registry does not hold, a nil entry, or a
// cycle holding no Sensitive type.
func (r *SensitivityLookup) Sensitive(id TypeID) bool {
	if id == "" {
		return false
	}
	var chain []TypeID
	var found bool
	// Each turn ends the walk or marks a type not marked before, so the walk
	// takes no more turns than the registry holds types, and one.
	for {
		r.steps++
		if known, read := r.known[id]; read {
			found = known
			break
		}

		typeDef := r.types[id]
		if IsNilTypeDef(typeDef) {
			break
		}
		if typeDef.Common().Sensitive {
			found = true
			break
		}

		var base *TypeRef
		switch typed := typeDef.(type) {
		case *Scalar:
			base = typed.Base
		case *Model:
			base = typed.Base
		case *Primitive, *Union, *Enum, *List, *Map, *Tuple, *Literal, *External, *Any:
			// No other kind has a Base to inherit through.
		default:
		}
		if base == nil || base.Target == "" {
			break
		}

		if r.known == nil {
			r.known = map[TypeID]bool{}
		}
		r.known[id] = false
		chain = append(chain, id)
		id = base.Target
	}

	for _, typeID := range chain {
		r.known[typeID] = found
	}

	return found
}
