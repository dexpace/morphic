// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package docloader loads the documents a compile's references name, for the
// engine and for any caller that compiles directly. Default reads the local
// file system and http(s) URLs; Memory reads sources already held in memory, as
// Default would read them were they files at their paths; MemoryWithFallback
// reads what a Memory holds from it and the rest through a fallback reader.
// Each implements compilers.DocumentReader.
//
// Default judges each address an http(s) read dials against the request's MaxAddressSpace
// where it is dialled, redirects included, and states the space of the address
// that answered (compilers.DocumentRead).
package docloader
