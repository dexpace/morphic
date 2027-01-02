// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package docloader

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"net/url"
	"runtime"

	"github.com/dexpace/morphic/compilers"
)

var _ compilers.DocumentReader = (*Memory)(nil)

// Memory reads documents from sources held in memory, and nothing else: what
// Default would read were each source a file at its Path. A file path or file
// URI finds the source whose Path, dot segments removed, names the same path;
// an http(s) URL the source whose Path is that URL as a request spells it. A
// confined request is judged lexically, as memory holds no symbolic link.
//
// Identity is lexical, as a reference's is: a relative and an absolute path
// naming one file are two documents. Memory is safe for concurrent reads.
type Memory struct {
	docs map[string][]byte
}

// NewMemory returns a Memory serving sources, each under its Path. A source
// with no Path cannot be named, so none is served; two sources whose Paths name
// one document are refused, since a read would have to choose between them.
// Memory keeps each source's bytes and never writes them, so they must not
// change while it serves them; every read is handed a copy of its own.
func NewMemory(sources []compilers.Source) (*Memory, error) {
	memory := &Memory{docs: make(map[string][]byte, len(sources))}
	for i, src := range sources {
		if src.Path == "" {
			continue
		}
		key, err := memoryKey(src.Path)
		if err != nil {
			return nil, fmt.Errorf("source %d: %w", i, err)
		}
		if _, dup := memory.docs[key]; dup {
			return nil, fmt.Errorf("source %d: %q names a document another source names", i, src.Path)
		}
		memory.docs[key] = src.Data
	}
	return memory, nil
}

// memoryKey returns the key a source at path, or a request for it, is found
// under: a path with its dot segments removed, or a URL as a request spells it.
func memoryKey(path string) (string, error) {
	loc, err := locate(compilers.DocumentRequest{Location: path}, runtime.GOOS == "windows")
	if err != nil {
		return "", err
	}
	if loc.url != "" {
		return loc.url, nil
	}
	return loc.path, nil
}

// holds reports whether location names a document m holds, as a request
// naming it finds one, before any confinement or limit is judged. A nil Memory
// holds none.
func (m *Memory) holds(location string) bool {
	if m == nil {
		return false
	}
	key, err := memoryKey(location)
	if err != nil {
		return false
	}
	_, ok := m.docs[key]
	return ok
}

// ReadDocument implements compilers.DocumentReader. A document no source holds
// fails as a file that does not exist does, with fs.ErrNotExist. A held
// document dialled no address, so one held at a path states no space, and one
// held at a URL states the space its host's text says, as the guard reads it
// (textSpace), a name public, as both its space and its bound: the caller
// hands it as what that URL holds, and every read of it states the same,
// whichever asks first. It ignores MaxAddressSpace, as it dials nothing.
func (m *Memory) ReadDocument(ctx context.Context, req compilers.DocumentRequest) (compilers.DocumentRead, error) {
	data, at, err := m.read(ctx, req)
	if err != nil {
		return compilers.DocumentRead{}, err
	}
	read := compilers.DocumentRead{Data: data}
	if u, err := url.Parse(at); err == nil && u.Host != "" {
		space, said := textSpace(u.Hostname())
		if !said {
			space = compilers.AddressSpacePublic
		}
		read.AddressSpace, read.MaxDialedSpace = space, space
	}
	return read, nil
}

// read returns the bytes of the document req names, and the http(s) URL it
// is held at, or "" for one held at a path.
func (m *Memory) read(ctx context.Context, req compilers.DocumentRequest) ([]byte, string, error) {
	if err := checkContext(ctx); err != nil {
		return nil, "", err
	}
	loc, err := locate(req, runtime.GOOS == "windows")
	if err != nil {
		return nil, "", err
	}
	key := loc.url
	if key == "" {
		key = loc.path
		if req.RootDir != "" {
			if _, ok := relativeTo(req.RootDir, loc.path); !ok {
				return nil, "", outside(loc.path, req.RootDir)
			}
		}
	}
	data, ok := m.docs[key]
	if !ok {
		return nil, "", &fs.PathError{Op: "open", Path: key, Err: fs.ErrNotExist}
	}
	if req.Limit > 0 && len(data) > req.Limit {
		return nil, "", tooLarge(key, req.Limit)
	}
	return bytes.Clone(data), loc.url, nil
}
