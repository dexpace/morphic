// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"testing"

	"github.com/dexpace/morphic/ir"
)

// TestAvailability_JSONContract pins Availability's omitempty contract —
// formats without versioning leave the whole field nil on the owning entity,
// and *Availability itself has every member optional, so its zero value must
// marshal to an empty object rather than six empty-slice/empty-string fields —
// and that a fully populated Availability — add/remove/re-add cycles, a
// deprecation version, renames, type changes, and required-flips — survives a
// JSON round trip (docs/ir/availability.md).
func TestAvailability_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.Availability{}, `{}`, *populatedAvailability())
}

// TestVersionedName_JSONContract pins VersionedName's omitempty contract —
// both fields are optional — and that a populated VersionedName round-trips.
func TestVersionedName_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.VersionedName{}, `{}`, ir.VersionedName{Version: "v1", Name: "oldName"})
}

// TestVersionedType_JSONContract pins VersionedType's contract that Type
// carries no omitempty — a prior type is always a concrete TypeRef, never
// implicitly absent, even though the surrounding TypeChangedFrom slice can be
// nil — and that a populated VersionedType round-trips.
func TestVersionedType_JSONContract(t *testing.T) {
	t.Parallel()
	assertJSONContract(t, ir.VersionedType{}, `{"type":{"target":"","nullable":false}}`,
		ir.VersionedType{Version: "v1", Type: populatedTypeRef()})
}

// TestVersionedRequired_ZeroValueShape pins VersionedRequired's contract that
// WasRequired carries no omitempty: "was required: false" at a given version
// is a distinct, meaningful fact from the field being absent, exactly the
// same reasoning invariant #8 applies to Property.Required.
func TestVersionedRequired_ZeroValueShape(t *testing.T) {
	t.Parallel()
	assertZeroValueShape(t, ir.VersionedRequired{}, `{"wasRequired":false}`)
}

// TestVersionedRequired_PopulatedRoundTrip pins that a populated VersionedRequired
// round-trips, and that both boolean states are distinguishable on the wire.
func TestVersionedRequired_PopulatedRoundTrip(t *testing.T) {
	t.Parallel()
	tests := []ir.VersionedRequired{
		{Version: "v1", WasRequired: true},
		{Version: "v2", WasRequired: false},
	}
	for _, want := range tests {
		t.Run(want.Version, func(t *testing.T) {
			t.Parallel()
			assertRoundTrip(t, want)
		})
	}
}
