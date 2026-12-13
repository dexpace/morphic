// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package jsonpointer_test

import (
	"encoding/json/jsontext"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
)

// TestPath_SpellsAsAppend holds a path to Append over every token: each push
// spells what Append spells below the path before it, a child what Append
// spells below the path, and a pop the path before the push.
func TestPath_SpellsAsAppend(t *testing.T) {
	t.Parallel()
	for _, start := range []jsontext.Pointer{"", "/components/schemas"} {
		var path jsonpointer.Path
		path.Reset(start)
		for _, token := range tokens {
			before := path.Pointer()
			assert.Equal(t, jsonpointer.Append(before, token, token), path.Child(token, token), "Child(%q)", token)
			mark := path.Push(token)
			assert.Equal(t, jsonpointer.Append(before, token), path.Pointer(), "Push(%q)", token)
			path.Pop(mark)
			assert.Equal(t, before, path.Pointer(), "Pop after Push(%q)", token)
			path.Push(token)
		}
		assert.Equal(t, jsonpointer.Append(start, tokens...), path.Pointer(), "the pushes left in place")
	}
}

// TestPath_PushesAnIndexAsItsDecimal pins an item's index spelled as its
// decimal, as strconv spells it.
func TestPath_PushesAnIndexAsItsDecimal(t *testing.T) {
	t.Parallel()
	var path jsonpointer.Path
	for _, i := range []int{0, 7, 10, 12345} {
		mark := path.PushIndex(i)
		assert.Equal(t, jsontext.Pointer("/"+strconv.Itoa(i)), path.Pointer())
		path.Pop(mark)
	}
	assert.Equal(t, jsontext.Pointer(""), path.Pointer())
}

// TestPath_PopsToNoMarkPastItsEnd pins that a mark past the path's end, as a
// pop out of order would give, leaves the path as it stands rather than
// reading again the bytes of a push already popped, and that Mark is where a
// pop returns it to.
func TestPath_PopsToNoMarkPastItsEnd(t *testing.T) {
	t.Parallel()
	var path jsonpointer.Path
	start := path.Mark()
	inner := path.Push("a")
	deep := path.Push("b")
	path.Pop(inner)
	path.Pop(deep + 1)
	assert.Equal(t, jsontext.Pointer(""), path.Pointer(), "the path is where the first pop left it")
	path.Pop(-1)
	assert.Equal(t, start, path.Mark())
}

// TestPath_ResetKeepsNothingOfTheWalkBefore pins that a reset path is its start
// alone, whatever was pushed before.
func TestPath_ResetKeepsNothingOfTheWalkBefore(t *testing.T) {
	t.Parallel()
	var path jsonpointer.Path
	path.Push("a")
	path.Reset("/b")
	assert.Equal(t, jsontext.Pointer("/b"), path.Pointer())
	assert.Equal(t, len("/b"), path.Mark())
}

// TestPath_AllocatesOnlyToSpell pins that pushing and popping reuse the
// buffer, and that spelling the path or a child takes one allocation. It is
// not parallel, as the count is the process's.
func TestPath_AllocatesOnlyToSpell(t *testing.T) {
	var path jsonpointer.Path
	path.Reset("/paths/~1pets")
	walk := func() {
		mark := path.Push("get")
		path.Pop(path.PushIndex(12))
		path.Pop(mark)
	}
	walk()
	require.Equal(t, jsontext.Pointer("/paths/~1pets"), path.Pointer())
	assert.InDelta(t, 0, testing.AllocsPerRun(100, walk), 0, "a walk reusing the buffer")
	var spelled jsontext.Pointer
	assert.InDelta(t, 1, testing.AllocsPerRun(100, func() { spelled = path.Pointer() }), 0, "the path")
	assert.InDelta(t, 1, testing.AllocsPerRun(100, func() { spelled = path.Child("get", "a/b") }), 0, "a child")
	assert.Equal(t, jsontext.Pointer("/paths/~1pets/get/a~1b"), spelled)
}
