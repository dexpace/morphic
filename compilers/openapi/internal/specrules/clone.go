// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules

import "slices"

// clone returns o sharing no storage with it, down to each list its fields,
// rules, patterns and defaults hold.
func (o Object) clone() Object {
	o.Fields = cloneEach(o.Fields, Field.clone)
	o.Patterned = cloneEach(o.Patterned, func(pattern Pattern) Pattern {
		pattern.Cites = slices.Clone(pattern.Cites)
		return pattern
	})
	o.Rules = cloneEach(o.Rules, Rule.clone)
	o.Defaults = cloneEach(o.Defaults, func(defaultValue Default) Default {
		defaultValue.Cites = slices.Clone(defaultValue.Cites)
		return defaultValue
	})
	return o
}

// clone returns f sharing no storage with it.
func (f Field) clone() Field {
	f.Values = cloneEach(f.Values, func(value Value) Value {
		value.When = cloneTerms(value.When)
		return value
	})
	f.Alts, f.Cites = slices.Clone(f.Alts), slices.Clone(f.Cites)
	f.Within = cloneEach(f.Within, func(within Within) Within {
		within.Cites = slices.Clone(within.Cites)
		return within
	})
	return f
}

// clone returns r sharing no storage with it.
func (r Rule) clone() Rule {
	r.Fields, r.Names, r.Cites = slices.Clone(r.Fields), slices.Clone(r.Names), slices.Clone(r.Cites)
	r.When = cloneTerms(r.When)
	return r
}

// cloneTerms returns terms sharing no storage with them.
func cloneTerms(terms []Term) []Term {
	return cloneEach(terms, func(term Term) Term {
		term.In = slices.Clone(term.In)
		return term
	})
}

// cloneEach returns a new list holding cloneItem of each of items, nil for nil.
func cloneEach[T any](items []T, cloneItem func(T) T) []T {
	if items == nil {
		return nil
	}
	cloned := make([]T, len(items))
	for i, item := range items {
		cloned[i] = cloneItem(item)
	}
	return cloned
}
