// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package beneath stands for a package beneath emitters/naming, which the
// case-table rule holds as it holds the package itself.
package beneath

import "unicode" // want "import 'unicode' is not allowed from list 'naming-case-tables': ask the case tables, a named Unicode version's, what a character is (depguard)"

// plantBeneath names the building release's Unicode version.
func plantBeneath() string {
	return unicode.Version
}
