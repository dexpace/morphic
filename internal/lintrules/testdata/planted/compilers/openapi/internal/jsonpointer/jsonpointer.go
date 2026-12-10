// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package jsonpointer stands for the compiler's pointer spelling, which may
// call the library's AppendToken, as its tests do to hold it to the library.
package jsonpointer

import "encoding/json/jsontext"

// plantLibrary spells a pointer the library's way, which is excused here.
func plantLibrary(p jsontext.Pointer) jsontext.Pointer {
	return p.AppendToken("x")
}
