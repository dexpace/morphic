// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass

import (
	"context"
	"fmt"
	"slices"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
	"github.com/dexpace/morphic/scratchstate"
)

// checkDiscriminators reports discriminator mappings whose target either does
// not exist or is not a legal variant/subtype, a model discriminator whose tag
// property the model does not expose, a union variant no payload carrying its
// tag can be, and a variant or subtype no route names, stopping promptly once
// ctx is done. facts indexes doc, live is its sorted live types, chains the
// run's memo of its alias chains, and admission its budgeted value admission
// reader.
func checkDiscriminators(ctx context.Context, doc *ir.Document, live []ir.TypeID, facts *irfacts.DocumentFacts,
	chains *aliasChains, admission *valueAdmission,
) ([]ir.Diagnostic, error) {
	var diags []ir.Diagnostic
	var read discriminatorReads
	for _, id := range live {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		switch t := doc.Types[id].(type) {
		case *ir.Union:
			diags = append(diags, checkUnionDiscriminator(doc, t, &read)...)
			tagDiags, err := checkVariantTags(ctx, chains, admission, live, t, &read.tags)
			if err != nil {
				return nil, err
			}
			diags = append(diags, tagDiags...)
			diags = append(diags, checkUnroutedVariants(doc.Types, chains, t, &read.routes)...)
		case *ir.Model:
			diags = append(diags, checkModelDiscriminator(doc, facts, t, &read)...)
		case *ir.Primitive, *ir.Scalar, *ir.Enum, *ir.List, *ir.MapT, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
			// Only Union and Model can declare a discriminator; every other
			// TypeDef kind has nothing to check.
		default:
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return append(diags, checkUnroutedSubtypes(doc.Types, live, facts, &read.routes)...), nil
}

// discriminatorReads is what checkDiscriminators reads each discriminator
// through, so none costs a collection of its own: a union's variant targets,
// a mapping's keys, sorted, and what the tag and route checks read.
type discriminatorReads struct {
	variants scratchstate.Map[ir.TypeID, bool]
	keys     []string
	tags     variantTagReads
	routes   routeReads
}

// checkUnionDiscriminator requires each mapping target to be one of the union's
// variant targets. It asks nothing of what a variant declares of the tag
// (docs/ir/unions.md#tag-modes), which checkVariantTags reads.
func checkUnionDiscriminator(doc *ir.Document, union *ir.Union, read *discriminatorReads) []ir.Diagnostic {
	if union.Discriminator == nil {
		return nil
	}
	variants := read.variants.Emptied()
	for _, variant := range union.Variants {
		variants[variant.Type.Target] = true
	}
	return checkMapping(doc, union.Discriminator, string(union.ID), read, func(target ir.TypeID) bool {
		return variants[target]
	})
}

// checkModelDiscriminator requires each mapping target to be a declared subtype
// of the discriminated base model, or the base itself where it is not
// Abstract, whose own instances are a payload too
// (docs/ir/models.md#discriminator), and the tag property to be one this model
// exposes. Its routes and tag are asked of facts, the one index of the run.
func checkModelDiscriminator(doc *ir.Document, facts *irfacts.DocumentFacts, model *ir.Model, read *discriminatorReads) []ir.Diagnostic {
	if model.Discriminator == nil {
		return nil
	}
	diags := checkDiscriminatorProperty(facts, model)
	return append(diags, checkMapping(doc, model.Discriminator, string(model.ID), read, func(target ir.TypeID) bool {
		return (target == model.ID && !model.Abstract) || facts.IsSubtype(target, model.ID)
	})...)
}

// checkDiscriminatorProperty requires a model discriminator's tag property to be
// one the model exposes — its own, or one it composes in.
//
// checkPropertyIDRefs already holds every PropertyID to naming a property the
// document declares somewhere. This is the tighter claim available where the
// root is written down: a tag on a property of some unrelated model routes
// nothing, and an emitter building a decoder reads the tag off *this* model's
// instance. A tag naming a declaration the model's flattening overrides passes,
// though docs/ir/models.md#the-flattening has it name the one taken, as
// appendUnknownPartDiags says.
func checkDiscriminatorProperty(facts *irfacts.DocumentFacts, model *ir.Model) []ir.Diagnostic {
	property := model.Discriminator.Property
	if property == "" || facts.Exposes(model.ID, property) {
		return nil
	}
	where := string(model.ID)
	return []ir.Diagnostic{diag(ir.SeverityError, "pass/discriminator-unknown-property",
		fmt.Sprintf("discriminator on %s tags property %q, which the model neither declares nor composes in", where, property),
		where)}
}

// checkMapping validates every routing target a discriminator names — each
// wire-value mapping entry, each decode-only route, and the Default an
// unrecognized tag falls back to. Each names the type an instance
// deserializes into, so each must resolve in the registry and satisfy member.
//
// A target that resolves nowhere is reported here and again by
// checkDanglingRefs, deliberately: ir/dangling-type-ref says the document is
// not referentially closed, while pass/discriminator-missing-variant says this
// discriminator cannot route that wire value, which a polymorphic decoder's
// emitter subscribes to. Neither consumer should need the other's code.
func checkMapping(doc *ir.Document, discriminator *ir.Discriminator, where string, read *discriminatorReads,
	member func(ir.TypeID) bool,
) []ir.Diagnostic {
	diags := checkRoutes(doc, discriminator.Mapping, "mapping", where, read, member)
	diags = append(diags, checkRoutes(doc, discriminator.DecodeOnlyRoutes, "decode-only route", where, read, member)...)
	if discriminator.Default == "" {
		return diags
	}
	if legal, why := mappingTarget(doc, discriminator.Default, member); !legal {
		diags = append(diags, missingVariant("default", where, discriminator.Default, why))
	}
	return diags
}

// checkRoutes reports each target routes maps a wire value to that is no legal
// target (mappingTarget), labelling its position as a route of kind, such as
// "mapping", keyed by its wire value.
func checkRoutes(doc *ir.Document, routes map[string]ir.TypeID, kind, where string, read *discriminatorReads,
	member func(ir.TypeID) bool,
) []ir.Diagnostic {
	var diags []ir.Diagnostic
	// Asked in ascending key order, sorted in read's list, so map iteration
	// reaches neither the output nor the questions member asks.
	read.keys = read.keys[:0]
	for key := range routes {
		read.keys = append(read.keys, key)
	}
	slices.Sort(read.keys)
	for _, key := range read.keys {
		target := routes[key]
		if target == "" {
			continue // it names nothing to route to, which checkEmptyRefs reports alone
		}
		if legal, why := mappingTarget(doc, target, member); !legal {
			diags = append(diags, missingVariant(fmt.Sprintf("%s %q", kind, key), where, target, why))
		}
	}
	return diags
}

// missingVariant reports that the discriminator on where routes position to
// target, which why says is no legal target.
func missingVariant(position, where string, target ir.TypeID, why string) ir.Diagnostic {
	return diag(ir.SeverityError, "pass/discriminator-missing-variant",
		fmt.Sprintf("discriminator %s on %s references %q, which %s", position, where, target, why),
		where)
}

// mappingTarget reports whether target is a legal mapping target and, when it is
// not, the clause naming why. The two failures read differently on purpose: a
// target no type declares is a broken reference, while a declared one that fails
// member is a well-formed reference to the wrong type, and the reader should not
// have to cross-check the registry to tell them apart.
func mappingTarget(doc *ir.Document, target ir.TypeID, member func(ir.TypeID) bool) (legal bool, why string) {
	if _, declared := doc.Types[target]; !declared {
		return false, "no type in the document declares"
	}
	if !member(target) {
		return false, "is not a variant of it"
	}
	return true, ""
}
