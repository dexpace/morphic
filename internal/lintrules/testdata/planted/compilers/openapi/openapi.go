// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package openapi stands for the OpenAPI compiler's top-level package, which
// spells its pointers through jsonpointer just as its internal packages do.
package openapi

import "encoding/json/jsontext"

// plantPointer spells a pointer through the library's AppendToken, which is
// refused in compilers/openapi as in its internal packages.
func plantPointer(base jsontext.Pointer) jsontext.Pointer {
	return base.AppendToken("x") // want "use of `base.AppendToken` forbidden because \"spell a pointer through jsonpointer.Append, in one allocation\" (forbidigo)"
}
