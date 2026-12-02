// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"reflect"
	"strconv"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/scratchstate"
)

// checkParamChoices asserts that each choice among an operation's parameters
// chooses (docs/ir/operations.md#choices-among-parameters): it has two variants
// or more (ir/param-choice-single), each naming a parameter
// (ir/param-variant-empty), none twice, as a set lists an entry once
// (ir/set-entry-duplicate), and that no two choices of an operation, or two
// variants of a choice, share a source name, which a consumer keys them by
// (ir/param-choice-name-duplicate). An empty ID is checkEmptyRefs's. It
// prunes all but operationPath, for checkStreamingModes's reason, and reads
// each operation's choices off the operation.
func checkParamChoices(*ir.Document) walkCheck {
	var vs []Violation
	// Every variant and every operation is read through these, so neither
	// costs a map of its own.
	var seen scratchstate.Map[ir.ParameterID, int]
	var named scratchstate.Map[string, int]
	return walkCheck{
		visit: func(value reflect.Value, at ir.WalkPath) bool {
			if value.Type() != operationType {
				return operationPath[value.Type()]
			}
			if operation, ok := reflect.TypeAssert[ir.Operation](value); ok && len(operation.ParamChoices) > 0 {
				names := make([]ir.Naming, len(operation.ParamChoices))
				for i, choice := range operation.ParamChoices {
					where := at.String() + ".ParamChoices[" + strconv.Itoa(i) + "]"
					vs = appendChoiceViolations(vs, choice, where, &seen)
					vs = appendNameViolations(vs, variantNames(choice), where+".Variants", &named)
					names[i] = choice.Name
				}
				vs = appendNameViolations(vs, names, at.String()+".ParamChoices", &named)
			}
			return false
		},
		report: reporting(&vs),
	}
}

// appendChoiceViolations reports what choice, at where, fails of a choice.
func appendChoiceViolations(vs []Violation, choice ir.ParamChoice, where string, seen *scratchstate.Map[ir.ParameterID, int]) []Violation {
	if len(choice.Variants) < 2 {
		vs = append(vs, Violation{
			Code:    "ir/param-choice-single",
			Message: "choice " + strconv.Quote(choice.Name.Source) + " has fewer than two variants, so it chooses nothing",
			Path:    where,
		})
	}
	for j, variant := range choice.Variants {
		at := where + ".Variants[" + strconv.Itoa(j) + "]"
		if len(variant.Params) == 0 {
			vs = append(vs, Violation{
				Code:    "ir/param-variant-empty",
				Message: "variant " + strconv.Quote(variant.Name.Source) + " names no parameter",
				Path:    at,
			})
			continue
		}
		first := seen.Emptied()
		for k, id := range variant.Params {
			if id == "" {
				continue // checkEmptyRefs reports each empty one, a repeat among them
			}
			if earlier, repeated := first[id]; repeated {
				vs = append(vs, Violation{
					Code:    "ir/set-entry-duplicate",
					Message: "set entry " + strconv.Quote(string(id)) + " is listed here and at index " + strconv.Itoa(earlier),
					Path:    at + ".Params[" + strconv.Itoa(k) + "]",
				})
				continue
			}
			first[id] = k
		}
	}
	return vs
}

// variantNames returns the name of each of choice's variants, in order.
func variantNames(choice ir.ParamChoice) []ir.Naming {
	names := make([]ir.Naming, len(choice.Variants))
	for i, variant := range choice.Variants {
		names[i] = variant.Name
	}
	return names
}

// appendNameViolations reports each of names, those of the list at where,
// whose source name an earlier one shares, at its own index.
func appendNameViolations(vs []Violation, names []ir.Naming, where string, named *scratchstate.Map[string, int]) []Violation {
	first := named.Emptied()
	for i, name := range names {
		if earlier, repeated := first[name.Source]; repeated {
			vs = append(vs, Violation{
				Code:    "ir/param-choice-name-duplicate",
				Message: "name " + strconv.Quote(name.Source) + " is given here and at index " + strconv.Itoa(earlier),
				Path:    where + "[" + strconv.Itoa(i) + "].Name",
			})
			continue
		}
		first[name.Source] = i
	}
	return vs
}
