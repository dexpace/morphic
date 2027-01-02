// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package docloader

import (
	"context"

	"github.com/dexpace/morphic/compilers"
)

var (
	_ compilers.DocumentReader   = Overlay{}
	_ compilers.DirectoryLocator = Overlay{}
)

// Overlay reads each document Memory holds from it, and every other through
// Fallback: a spec held in memory, such as an edited buffer, read as the file
// at its path while the documents beside it stay on disk.
//
// Whether Memory holds a request's document is judged before its confinement or
// limit, so each is applied by the reader serving the request, and a document
// Memory does not hold is read exactly as Fallback alone reads it. A nil Memory
// holds none, and a nil Fallback reads through Default. Overlay is safe for
// concurrent reads when Fallback is.
type Overlay struct {
	Memory   *Memory
	Fallback compilers.DocumentReader
}

// LocateDirectory implements compilers.DirectoryLocator as Fallback does, or
// Default for a nil Fallback, since every document Memory does not hold is read
// there. A Fallback locating none leaves dir as spelled.
func (o Overlay) LocateDirectory(dir string) string {
	switch fallback := o.Fallback.(type) {
	case nil:
		return Default{}.LocateDirectory(dir)
	case compilers.DirectoryLocator:
		return fallback.LocateDirectory(dir)
	default:
		return dir
	}
}

// ReadDocument implements compilers.DocumentReader.
func (o Overlay) ReadDocument(ctx context.Context, req compilers.DocumentRequest) (compilers.DocumentRead, error) {
	if o.Memory.holds(req.Location) {
		return o.Memory.ReadDocument(ctx, req)
	}
	if o.Fallback == nil {
		return Default{}.ReadDocument(ctx, req)
	}
	return o.Fallback.ReadDocument(ctx, req)
}
