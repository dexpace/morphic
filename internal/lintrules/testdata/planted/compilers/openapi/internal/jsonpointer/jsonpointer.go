// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package jsonpointer stands for the compiler's pointer spelling, which refuses
// the library's AppendToken in its own production code and excuses it in its
// tests alone.
package jsonpointer

import "encoding/json/jsontext"

// plantLibrary spells a pointer the library's way, which is refused here.
func plantLibrary(base jsontext.Pointer) jsontext.Pointer {
	return base.AppendToken("x") // want "use of `base.AppendToken` forbidden because \"spell a pointer through jsonpointer.Append, in one allocation\" (forbidigo)"
}
