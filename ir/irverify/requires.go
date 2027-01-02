// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"strconv"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/scratchmap"
)

// checkRequires asserts each model's RequiredProperties names a member once and names
// none of its own properties (docs/ir/models.md#required-members). A name an
// own property declares is that property's Required, so listing it too gives
// one fact two homes, and a repeat admits nothing more. A repeat is reported at
// its later entry.
func checkRequires(doc *ir.Document) []Violation {
	var vs []Violation
	// Every model is read through these two, so a model costs no map of its
	// own however many properties and entries it has.
	var owned scratchmap.Map[string, bool]
	var listed scratchmap.Map[string, int]
	for id, typeDef := range doc.Types {
		model, isModel := typeDef.(*ir.Model)
		if !isModel || model == nil || len(model.RequiredProperties) == 0 {
			continue // a nil entry is checkRegistryKeys's to report
		}
		own := owned.Reset()
		for _, property := range model.Properties {
			own[property.EffectiveWireName()] = true
		}
		first := listed.Reset()
		for i, name := range model.RequiredProperties {
			if own[name] {
				vs = append(vs, Violation{
					Code:    "ir/requires-own-property",
					Message: "requires " + strconv.Quote(name) + ", which an own property declares and holds as Required",
					Path:    requiresPath(id, i),
				})
			}
			if earlier, repeated := first[name]; repeated {
				vs = append(vs, Violation{
					Code:    "ir/requires-duplicate",
					Message: "requires " + strconv.Quote(name) + " here and at index " + strconv.Itoa(earlier),
					Path:    requiresPath(id, i),
				})
				continue
			}
			first[name] = i
		}
	}
	return vs
}

// requiresPath spells where entry i of the RequiredProperties of the model id sits, for
// a violation to be placed there.
func requiresPath(id ir.TypeID, i int) string {
	return typePath(id) + ".RequiredProperties[" + strconv.Itoa(i) + "]"
}
