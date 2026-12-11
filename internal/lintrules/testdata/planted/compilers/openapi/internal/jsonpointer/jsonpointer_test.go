// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package jsonpointer

import "encoding/json/jsontext"

// plantLibraryInTest spells a pointer the library's way, which jsonpointer's
// own tests are excused to do so they hold it to the library.
func plantLibraryInTest(base jsontext.Pointer) jsontext.Pointer {
	return base.AppendToken("x")
}
