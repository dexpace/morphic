// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package options

// Encoding is a configuration encoded for the upgrade report.
type Encoding = encoding

// Encode is encode, the report's encoding of a configuration, so a test counts
// what comes after it apart from the codec, whose pooled buffers cost what the
// race detector makes of them.
var Encode = encode

// DefaultsMoved returns how many defaults the report finds two encodings hold
// differently, reading both.
func DefaultsMoved(before, after *Encoding) (int, error) {
	changes, err := changesBetween(before, after)
	return len(changes), err
}
