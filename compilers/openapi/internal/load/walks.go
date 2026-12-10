// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package load

import (
	"encoding/json/jsontext"
	"fmt"
	"iter"

	soa "github.com/speakeasy-api/openapi/openapi"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
)

// eachModel calls visit with each model of kind T the walk reaches, and the
// pointer that names it.
func eachModel[T any](items iter.Seq[soa.WalkItem], what string,
	visit func(jsontext.Pointer, T) error,
) (jsontext.Pointer, error) {
	return eachSighting(items, what, func(locations soa.Locations, model T) error {
		return visit(jsontext.Pointer(locations.ToJSONPointer()), model)
	})
}

// eachSighting is eachModel handing visit the location of each model in place
// of its pointer, for a visit that reads the pointer of few models it is
// handed, so that it spells no other (listRepeats).
//
// The walk and visit run behind runRecovered, so a panic in either becomes an
// error naming what was running. It stops the walk at site, the model being
// visited, or the root when the walk panicked. An error from visit stops it too.
func eachSighting[T any](items iter.Seq[soa.WalkItem], what string,
	visit func(soa.Locations, T) error,
) (jsontext.Pointer, error) {
	var site jsontext.Pointer
	var location soa.Locations
	matcher := soa.Matcher{Any: func(raw any) error {
		model, ok := raw.(T)
		if !ok {
			return nil
		}
		return visitAt(location, model, visit, &site)
	}}
	err := runRecovered(what, func() error {
		for item := range items {
			location = item.Location
			if err := item.Match(matcher); err != nil {
				return err
			}
		}
		return nil
	})
	return site, err
}

// visitAt calls visit with model, the model at locations, and spells locations
// into site where the visit fails, by an error or a panic. It spells them while
// the walk still holds them, before the walk unwinds: the walk builds a
// location by appending to its parent's, so another item's may share its array.
func visitAt[T any](locations soa.Locations, model T, visit func(soa.Locations, T) error, site *jsontext.Pointer) error {
	failed := true
	defer func() {
		if failed {
			*site = jsontext.Pointer(locations.ToJSONPointer())
		}
	}()
	err := visit(locations, model)
	failed = err != nil
	return err
}

// runRecovered runs f behind diag.Catch and returns its error, or, when it
// panicked, an error naming what was running and quoting the panic. The library
// panics on the caller's goroutine on some shapes its parser accepts
// (docs/parser-library.md#recoverable-panic).
func runRecovered(what string, f func() error) error {
	var err error
	if text, panicked := diag.Catch(func() { err = f() }); panicked {
		return fmt.Errorf("%s panicked: %s", what, text)
	}
	return err
}
