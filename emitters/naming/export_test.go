// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming

// ParseCaseTables exposes parseCaseTables, so the tests hold the parser to
// damaged text that the held versions never are.
func ParseCaseTables(version, text string) (CaseTables, error) { return parseCaseTables(version, text) }

// Unicode17 is the text of Unicode 17.0.0's case tables, whose digest a test
// pins.
const Unicode17 = unicode17
