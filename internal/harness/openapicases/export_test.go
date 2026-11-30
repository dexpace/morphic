// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapicases

import "github.com/dexpace/morphic/internal/harness"

// Record returns what case oracle oracle is known to find at the core cases,
// the lines the core tests hold their run to.
func Record(oracle harness.Oracle) (harness.Recorded, error) {
	core, _, err := records(oracle)
	if err != nil {
		return nil, err
	}
	return harness.ReadRecorded([]byte(core))
}

// Reasons maps each reason a record's line may give to the issue saying why
// its finding stands, which the tests holding each record judge it by.
func Reasons() map[string]string {
	return map[string]string{
		"entry-type-list": "#2039: a type list on an inline allOf entry over an object composition is kept " +
			"verbatim, where beside the allOf it is read",
		"split-degraded-reports": "#2072: unread keywords split across the outer schema and an allOf entry " +
			"draw two openapi/degraded-construct reports, where written together they draw one",
		"entry-array-items": "#2039: an items or prefixItems split from type: array across allOf entries is " +
			"not read into the array shape, where written flat it is",
		"entry-format": "#2107: a format split from type: string across allOf entries or apart from a union " +
			"is kept verbatim rather than electing the formatted primitive, where written flat it elects it",
		"entry-content-keyword": "#2210: a contentEncoding, contentMediaType or contentSchema split from " +
			"type: string across allOf entries is kept verbatim instead of setting the scalar's Encoding",
		"entry-discriminator": "#2052: a discriminator on an allOf entry is kept verbatim rather than setting " +
			"the model or union's discriminator, where written flat it sets it",
		"entry-nullable": "#2109: a 3.0 nullable on an inline allOf entry or split from a union across allOf " +
			"entries is kept verbatim or drops nullability, where written flat it sets Nullable",
		"entry-value-set": "#2119: an enum or const split from its body's type or sibling keywords across " +
			"allOf entries keeps or reports unread keywords differently from when written flat",
		"entry-competing-value-set": "#2118: a const and enum, or a union and enum over a union target, " +
			"placed apart across allOf entries drops or keeps the passed-over keyword differently",
		"entry-union-beside-body": "#2108: a oneOf or anyOf split from a body or its bounds across allOf " +
			"entries lowers to a different carrier or type shape than written flat",
	}
}
