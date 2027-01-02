// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/ident"
)

// marks returns the rune set of the marks.
func marks(t *testing.T) ident.RuneSet {
	t.Helper()
	set, err := ident.NewRuneSet([]ident.Category{ident.Mark}, nil)
	require.NoError(t, err)
	return set
}

// byteLimitOf returns the byte limit of bytes.
func byteLimitOf(t *testing.T, bytes int) ident.ByteLimit {
	t.Helper()
	limit, err := ident.NewByteLimit(bytes)
	require.NoError(t, err)
	return limit
}

// goField is a role as Go's exported field states it: Pascal, the leading
// word field, an upper-case letter first, each mark written by its name.
func goField(t *testing.T) ident.Role {
	t.Helper()
	return ident.Role{Convention: pascal, LeadingWord: "field", Start: ident.UpperCaseLetterOnly,
		Unwritable: marks(t), WrittenByName: true}
}

// kotlinProperty is a role as Kotlin's property states it: camel, no digit or
// mark first, each mark kept for backticks.
func kotlinProperty(t *testing.T) ident.Role {
	t.Helper()
	return ident.Role{Convention: camel, LeadingWord: "field", Start: ident.NoDigitOrMark, Unwritable: marks(t)}
}

func TestRole_ValidateTakesTheFirstTargetsRoles(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	for _, role := range []ident.Role{
		goField(t), kotlinProperty(t),
		{Convention: upperSnake, LeadingWord: "value", Start: ident.NoDigitOrMark},
		{Convention: pascal, LeadingWord: "type", Start: ident.NoDigitOrMark, MaxPathBytes: byteLimitOf(t, 110)},
		{Convention: snake, LeadingWord: "arg", Start: ident.NoDigitOrMark},
	} {
		assert.NoError(t, role.Validate(tables), "%+v", role)
	}
}

func TestRole_ValidateRefuses(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	letters, err := ident.NewRuneSet([]ident.Category{ident.Letter}, nil)
	require.NoError(t, err)
	upperCaseLetters, err := ident.NewRuneSet([]ident.Category{ident.UpperCaseLetter}, nil)
	require.NoError(t, err)
	latinCapitals, err := ident.NewRuneSet(nil, []ident.RuneRange{{First: 'P', Last: 'R'}})
	require.NoError(t, err)
	oneCapital, err := ident.NewRuneSet(nil, []ident.RuneRange{{First: 'A', Last: 'A'}})
	require.NoError(t, err)
	digits, err := ident.NewRuneSet([]ident.Category{ident.Digit}, nil)
	require.NoError(t, err)
	underscore, err := ident.NewRuneSet(nil, []ident.RuneRange{{First: '_', Last: '_'}})
	require.NoError(t, err)
	letterU, err := ident.NewRuneSet(nil, []ident.RuneRange{{First: 'u', Last: 'u'}})
	require.NoError(t, err)
	field := goField(t)
	argument := ident.Role{Convention: snake, LeadingWord: "arg", Start: ident.NoDigitOrMark}
	with := func(base ident.Role, change func(*ident.Role)) ident.Role {
		change(&base)
		return base
	}
	for _, tc := range []struct {
		name   string
		role   ident.Role
		reason string
	}{
		{"the zero first case", with(argument, func(role *ident.Role) { role.Convention.First = 0 }), "cases"},
		{"a rest case past the three", with(argument, func(role *ident.Role) { role.Convention.Rest = 99 }), "cases"},
		{"a separator outside the two", with(argument, func(role *ident.Role) { role.Convention.Separator = "-" }), "separator"},
		{"no separator and a Lower rest", with(field, func(role *ident.Role) { role.Convention.Rest = ident.Lower }), "unmarked"},
		{"no separator and an Upper rest", with(field, func(role *ident.Role) { role.Convention.Rest = ident.Upper }), "unmarked"},
		{"no separator and an Upper first", with(field, func(role *ident.Role) { role.Convention.First = ident.Upper }), "unmarked"},
		{"the zero start rule", with(argument, func(role *ident.Role) { role.Start = 0 }), "neither NoDigitOrMark"},
		{"a start rule past the two", with(argument, func(role *ident.Role) { role.Start = 99 }), "neither NoDigitOrMark"},
		{"a Lower first beside UpperCaseLetterOnly, though its leading word is a capital",
			with(field, func(role *ident.Role) { role.Convention, role.LeadingWord = camel, "ℤ" }), "Lower"},
		{"an empty leading word", with(field, func(role *ident.Role) { role.LeadingWord = "" }), "neutral form"},
		{"a cased leading word", with(field, func(role *ident.Role) { role.LeadingWord = "Field" }), "neutral form"},
		{"two leading words", with(field, func(role *ident.Role) { role.LeadingWord = "my_field" }), "neutral form"},
		{"a leading word the grammar splits", with(field, func(role *ident.Role) { role.LeadingWord = "field1" }), "neutral form"},
		{"a leading word beginning with a mark", with(field, func(role *ident.Role) { role.LeadingWord = "\u0301x" }), "refuses"},
		{"a leading word with no upper case", with(field, func(role *ident.Role) { role.LeadingWord = "ßx" }), "refuses"},
		{"a leading word beginning with a mark under NoDigitOrMark", with(argument, func(role *ident.Role) { role.LeadingWord = "\u0301x" }), "refuses"},
		{"writing every letter by name under UpperCaseLetterOnly", with(field, func(role *ident.Role) { role.Unwritable = letters }), "by name"},
		{"writing upper-case letters by name under UpperCaseLetterOnly", with(field, func(role *ident.Role) { role.Unwritable = upperCaseLetters }), "by name"},
		{"writing some capitals by name under UpperCaseLetterOnly", with(field, func(role *ident.Role) { role.Unwritable = latinCapitals }), "by name"},
		{"writing one capital by name under UpperCaseLetterOnly", with(field, func(role *ident.Role) { role.Unwritable = oneCapital }), "by name"},
		{"writing digits by name, which a character's name holds", with(argument, func(role *ident.Role) { role.Unwritable, role.WrittenByName = digits, true }), "which the package writes"},
		{"writing _ by name, which a break holds", with(argument, func(role *ident.Role) { role.Unwritable, role.WrittenByName = underscore, true }), "which the package writes"},
		{"writing u by name, which a character's name begins with", with(argument, func(role *ident.Role) { role.Unwritable, role.WrittenByName = letterU, true }), "which the package writes"},
	} {
		err = tc.role.Validate(tables)
		require.ErrorIs(t, err, ident.ErrInvalidRole, tc.name)
		assert.ErrorContains(t, err, tc.reason, tc.name)
	}
	for _, character := range "_0123456789uabcdefABCDEF" {
		set, runeSetErr := ident.NewRuneSet(nil, []ident.RuneRange{{First: character, Last: character}})
		require.NoError(t, runeSetErr)
		kept, byName := kotlinProperty(t), argument
		kept.Unwritable, byName.Unwritable, byName.WrittenByName = set, set, true
		assert.ErrorContains(t, byName.Validate(tables), "which the package writes", "%q written by name", character)
		if strings.ContainsRune("_0123456789", character) {
			assert.ErrorContains(t, kept.Validate(tables), "which the package writes", "%q kept, which a suffix writes", character)
			continue
		}
		assert.NoError(t, kept.Validate(tables), "%q kept for quoting, which no suffix writes", character)
	}
	latin1, err := ident.NewRuneSet(nil, []ident.RuneRange{{First: 0x80, Last: 0xFF}})
	require.NoError(t, err)
	for _, tc := range []struct {
		name   string
		set    ident.RuneSet
		letter string
	}{
		{"a range beginning on a capital", latinCapitals, "U+0050"},
		{"a range beginning before its first capital", latin1, "U+00C0"},
		{"every letter", letters, "U+0041"},
		{"every upper-case letter", upperCaseLetters, "U+0041"},
	} {
		err = with(field, func(role *ident.Role) { role.Unwritable = tc.set }).Validate(tables)
		assert.ErrorContains(t, err, "by name "+tc.letter+",", "%s: the refusal names the first upper-case letter it holds", tc.name)
	}
	assert.ErrorIs(t, field.Validate(ident.Tables{}), ident.ErrInvalidTables, "the zero tables")
	acronymed := tablesWithAcronyms(t, map[string]string{"field": "fIELD"})
	assert.ErrorContains(t, field.Validate(acronymed), "refuses", "a leading word an acronym writes lower-case first")
}

func TestRole_ValidateTakesCapitalsKeptOrOtherwiseWritten(t *testing.T) {
	t.Parallel()
	tables := tablesOf(t)
	letters, err := ident.NewRuneSet([]ident.Category{ident.Letter}, nil)
	require.NoError(t, err)
	beforeCapitals, err := ident.NewRuneSet(nil, []ident.RuneRange{{First: 0x80, Last: 0xBF}})
	require.NoError(t, err)
	kept := goField(t)
	kept.Unwritable, kept.WrittenByName = letters, false
	assert.NoError(t, kept.Validate(tables), "letters kept for quoting")
	pastASCII, err := ident.NewRuneSet(nil, []ident.RuneRange{{First: 0x80, Last: 0x10FFFF}})
	require.NoError(t, err)
	inASCII := ident.Role{Convention: camel, LeadingWord: "arg", Start: ident.NoDigitOrMark, Unwritable: pastASCII, WrittenByName: true}
	assert.NoError(t, inASCII.Validate(tables), "every letter past ASCII written by name under NoDigitOrMark")
	pastCapitals, err := ident.NewRuneSet(nil, []ident.RuneRange{{First: 0xE0000, Last: 0xE007F}})
	require.NoError(t, err)
	tags := goField(t)
	tags.Unwritable = pastCapitals
	assert.NoError(t, tags.Validate(tables), "a range past every upper-case letter")
	capitalFirst := ident.Role{Convention: ident.Convention{Separator: "_", First: ident.Capital, Rest: ident.Lower},
		LeadingWord: "field", Start: ident.UpperCaseLetterOnly}
	assert.NoError(t, capitalFirst.Validate(tables), "the leading word cased as the first word, Capital, not as the rest")
	symbols := goField(t)
	symbols.Unwritable = beforeCapitals
	assert.NoError(t, symbols.Validate(tables), "a range holding no upper-case letter")
}

func TestNewByteLimit(t *testing.T) {
	t.Parallel()
	for _, bytes := range []int{-1, 0, 1, 15} {
		_, err := ident.NewByteLimit(bytes)
		assert.ErrorIs(t, err, ident.ErrInvalidRole, "%d bytes", bytes)
	}
	for _, bytes := range []int{16, 110, 255} {
		_, err := ident.NewByteLimit(bytes)
		assert.NoError(t, err, "%d bytes", bytes)
	}
}
