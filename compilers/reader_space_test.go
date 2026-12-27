// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package compilers_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers"
)

// TestDisallowedAddressError_IsErrDisallowedAddressSpaceNamingTheAddress pins
// that the typed refusal is the sentinel a compile branches on, naming the
// address.
func TestDisallowedAddressError_IsErrDisallowedAddressSpaceNamingTheAddress(t *testing.T) {
	t.Parallel()
	var err error = &compilers.DisallowedAddressError{Address: "10.0.0.5:80", Space: compilers.AddressSpacePrivate}

	assert.ErrorIs(t, err, compilers.ErrDisallowedAddressSpace)
	assert.Equal(t, "10.0.0.5:80: at an address more private than the read may reach", err.Error())
}

// TestDocumentRead_MostPrivateIsTheMorePrivateOfItsSpaces pins the rank of a
// read as a target: its MaxDialedSpace, or AddressSpace where a reader states
// that more private, and unspecified where it states neither.
func TestDocumentRead_MostPrivateIsTheMorePrivateOfItsSpaces(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ space, bound, want compilers.AddressSpace }{
		{compilers.AddressSpaceUnspecified, compilers.AddressSpaceUnspecified, compilers.AddressSpaceUnspecified},
		{compilers.AddressSpacePublic, compilers.AddressSpacePublic, compilers.AddressSpacePublic},
		{compilers.AddressSpaceUnspecified, compilers.AddressSpacePrivate, compilers.AddressSpacePrivate},
		{compilers.AddressSpaceLoopback, compilers.AddressSpacePublic, compilers.AddressSpaceLoopback},
	} {
		got := compilers.DocumentRead{AddressSpace: tc.space, MaxDialedSpace: tc.bound}.MostPrivate()
		assert.Equal(t, tc.want, got, "space %d, bound %d", tc.space, tc.bound)
	}
}
