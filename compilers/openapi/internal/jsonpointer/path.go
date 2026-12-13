// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package jsonpointer

import (
	"encoding/json/jsontext"
	"strconv"
	"strings"
)

// Path is the pointer to the position a walk reads, in one buffer the walk
// reuses: a descent pushes a token and pops back to the mark the push returned,
// and the pointer is spelled only where it is read, in one allocation. The
// zero Path is the whole document's.
type Path struct {
	bytes []byte
}

// Reset returns the path to start, keeping its buffer.
func (p *Path) Reset(start jsontext.Pointer) {
	p.bytes = append(p.bytes[:0], start...)
}

// Mark returns the mark Pop returns the path to as it stands.
func (p *Path) Mark() int {
	return len(p.bytes)
}

// Push appends token, spelled as Append spells it, and returns the mark Pop
// returns the path to before it.
func (p *Path) Push(token string) int {
	mark := len(p.bytes)
	p.bytes = AppendEscaped(append(p.bytes, '/'), token)
	return mark
}

// PushIndex appends the index of a list's item as Push appends its decimal
// spelling.
func (p *Path) PushIndex(index int) int {
	mark := len(p.bytes)
	p.bytes = strconv.AppendInt(append(p.bytes, '/'), int64(index), 10)
	return mark
}

// Pop returns the path to mark, which a push or Mark returned. A mark past
// the path's end leaves it as it stands, so no byte an earlier push wrote is
// read again; the walk finding its path elsewhere than it began says so.
func (p *Path) Pop(mark int) {
	if mark >= 0 && mark <= len(p.bytes) {
		p.bytes = p.bytes[:mark]
	}
}

// Pointer spells the path.
func (p *Path) Pointer() jsontext.Pointer {
	return jsontext.Pointer(p.bytes)
}

// Child spells the pointer tokens name below the path, as Append spells them
// below Pointer, in one allocation.
func (p *Path) Child(tokens ...string) jsontext.Pointer {
	var b strings.Builder
	b.Grow(len(p.bytes) + tokensLen(tokens))
	b.Write(p.bytes)
	writeTokens(&b, tokens)
	return jsontext.Pointer(b.String())
}
