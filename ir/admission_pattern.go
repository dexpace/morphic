// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// maxPatternWork bounds the work of judging one text against one pattern: the
// pattern's size, its length with each count's operand written out as many
// times as it counts, times the text's length plus one, which Go's regexp
// matches in time proportional to. A pattern past it is not compiled, and a
// judgment past it answers unknown.
const maxPatternWork = 1 << 20

// patternMatcher is what a reader holds of a pattern it has read: the matcher
// Go's regexp compiles from it, nil where it lies outside the subset of
// ECMA-262 both dialects read alike (scanPattern), or past maxPatternWork, and
// its size.
type patternMatcher struct {
	matcher *regexp.Regexp
	size    int
}

// patternMatchers holds each pattern a reader has read, for its life.
type patternMatchers map[string]patternMatcher

// patternAnswer judges text against an ECMA-262 pattern as a RegExp
// written without flags tests it, a search for a match anywhere in it: yes or
// no where the pattern lies in the subset Go's regexp reads alike, text holds
// no character past the Basic Multilingual Plane, which ECMA-262 reads as two
// code units, and the judgment's work is within maxPatternWork, and unknown
// otherwise. matchers holds what earlier judgments read, and nil compiles the
// pattern afresh.
func patternAnswer(pattern, text string, matchers patternMatchers) admissionAnswer {
	if !basicMultilingual(text) {
		return undecided()
	}
	read := matchers.matcher(pattern)
	if read.matcher == nil || read.size > maxPatternWork/(len(text)+1) {
		return undecided()
	}
	return answerOf(read.matcher.MatchString(text))
}

// matcher returns what is held of pattern, reading each pattern once for the
// matchers' life.
func (matchers patternMatchers) matcher(pattern string) patternMatcher {
	if matchers == nil {
		return compileReadAlike(pattern)
	}
	read, held := matchers[pattern]
	if !held {
		read = compileReadAlike(pattern)
		matchers[pattern] = read
	}
	return read
}

// compileReadAlike compiles pattern where both dialects read it alike and its
// size is within maxPatternWork, and holds no matcher where it is not or Go's
// regexp refuses it, as it does an unclosed group, a count past 1,000 or a
// nesting past its depth bound.
func compileReadAlike(pattern string) patternMatcher {
	size, alike := scanPattern(pattern)
	if !alike || size > maxPatternWork {
		return patternMatcher{size: size}
	}
	matcher, err := regexp.Compile(pattern)
	if err != nil {
		return patternMatcher{size: size}
	}
	return patternMatcher{matcher: matcher, size: size}
}

// basicMultilingual reports whether text is UTF-8 holding no character past
// U+FFFF.
func basicMultilingual(text string) bool {
	if !utf8.ValidString(text) {
		return false
	}
	for _, char := range text {
		if char > 0xFFFF {
			return false
		}
	}
	return true
}

// patternItem is what a pattern's scan read last, which says whether a
// quantifier may follow it.
type patternItem uint8

const (
	// itemNone is the start of the pattern, of a group or of an
	// alternative, which holds nothing to repeat.
	itemNone patternItem = iota
	// itemAtom is a character, a class or a group, which a quantifier may
	// repeat.
	itemAtom
	// itemAssertion is ^, $, \b or \B, which ECMA-262 refuses to repeat and
	// Go's regexp repeats.
	itemAssertion
	// itemRepeated is a quantified atom, which a ? makes lazy.
	itemRepeated
	// itemLazy is a lazy quantified atom, which nothing more may follow as a
	// quantifier.
	itemLazy
)

// patternScan is one scan of a pattern: what is left to read, the size of the
// pattern and of each group open within it, read so far with its counts
// written out (sizes), the size of the item read last, which a count repeats,
// all of them together (total), and what it read last.
type patternScan struct {
	rest     string
	sizes    []int
	lastSize int
	total    int
	last     patternItem
	alike    bool
}

// scanPattern returns pattern's size, stopping once it passes maxPatternWork,
// and reports whether pattern lies in the subset of ECMA-262's grammar, read
// without flags, that Go's regexp reads alike: characters, escaped
// punctuation, \t, \n, \v, \f, \r and \x with two hex digits; classes and
// ranges; \d, \D, \w, \W, \b and \B; ^ and $; capturing and (?:) groups;
// alternation; and *, +, ?, {n}, {n,} and {n,m}, each greedy or lazy
// (docs/ir/values.md#patterns).
func scanPattern(pattern string) (size int, alike bool) {
	if !basicMultilingual(pattern) {
		return 0, false
	}
	scan := patternScan{rest: pattern, sizes: []int{0}, alike: true}
	for scan.alike && scan.rest != "" && scan.total <= maxPatternWork {
		scan.step()
	}
	return scan.total, scan.alike
}

// step reads the item the scan stands at, and marks the pattern not read
// alike where that item is outside the subset.
func (scan *patternScan) step() {
	switch scan.rest[0] {
	case '\\':
		scan.escape()
	case '[':
		scan.class()
	case '(':
		scan.openGroup()
	case ')':
		scan.closeGroup()
	case '|':
		scan.read(1, itemNone)
	case '^', '$':
		scan.read(1, itemAssertion)
	case '*', '+':
		scan.quantifier(1, 0)
	case '?':
		scan.questionMark()
	case '{':
		scan.braced()
	case '.':
		scan.alike = false // ECMA-262's . refuses \r, U+2028 and U+2029 too
	default:
		_, width := utf8.DecodeRuneInString(scan.rest)
		scan.read(width, itemAtom)
	}
}

// read moves past an item width bytes long, adding it to the size of the
// group it stands in.
func (scan *patternScan) read(width int, last patternItem) {
	scan.rest = scan.rest[width:]
	scan.grow(width)
	scan.lastSize, scan.last = width, last
}

// grow adds added to the size of the innermost group open, and to the total.
func (scan *patternScan) grow(added int) {
	scan.sizes[len(scan.sizes)-1] += added
	scan.total += added
}

// escape reads an escape outside a class: a class escape, a word boundary
// assertion or a character escape (characterEscape).
func (scan *patternScan) escape() {
	if len(scan.rest) < 2 {
		scan.alike = false
		return
	}
	switch scan.rest[1] {
	case 'd', 'D', 'w', 'W':
		scan.read(2, itemAtom)
	case 'b', 'B':
		scan.read(2, itemAssertion)
	default:
		if width, ok := characterEscape(scan.rest); ok {
			scan.read(width, itemAtom)
			return
		}
		scan.alike = false
	}
}

// openGroup reads a group's opening: ( or (?:. Any other (? is a lookaround,
// a named group or a flag group, which Go's regexp lacks or ECMA-262 refuses.
func (scan *patternScan) openGroup() {
	width := 1
	if strings.HasPrefix(scan.rest, "(?") {
		if !strings.HasPrefix(scan.rest, "(?:") {
			scan.alike = false
			return
		}
		width = 3
	}
	scan.rest = scan.rest[width:]
	scan.sizes = append(scan.sizes, width)
	scan.total += width
	scan.last = itemNone
}

// closeGroup reads a group's closing, which some opening must match, the
// group's size, its closing included, adding to the group it stands in.
func (scan *patternScan) closeGroup() {
	if len(scan.sizes) == 1 {
		scan.alike = false
		return
	}
	group := scan.sizes[len(scan.sizes)-1] + 1
	scan.sizes = scan.sizes[:len(scan.sizes)-1]
	scan.rest = scan.rest[1:]
	scan.sizes[len(scan.sizes)-1] += group
	scan.total++
	scan.lastSize, scan.last = group, itemAtom
}

// quantifier reads a quantifier width bytes long, which must follow an atom:
// ECMA-262 refuses one at the start, after another and after an assertion.
// copies is how many more times than once a count writes the atom out.
func (scan *patternScan) quantifier(width, copies int) {
	if scan.last != itemAtom {
		scan.alike = false
		return
	}
	scan.rest = scan.rest[width:]
	scan.grow(width + copies*scan.lastSize)
	scan.last = itemRepeated
}

// questionMark reads ?, which makes a quantifier it follows lazy and
// quantifies anything else.
func (scan *patternScan) questionMark() {
	if scan.last == itemRepeated {
		scan.rest = scan.rest[1:]
		scan.grow(1)
		scan.last = itemLazy
		return
	}
	scan.quantifier(1, 0)
}

// braced reads a { that opens a count, {n}, {n,} or {n,m}, n at most m and
// each written in at most four digits without a leading zero. Any other {,
// which both dialects may read as a character, is outside the subset: Go's
// regexp reads {01} as characters and ECMA-262 as a count. Go's regexp
// refuses a count past 1,000, which compileReadAlike answers unknown.
func (scan *patternScan) braced() {
	closing := strings.IndexByte(scan.rest, '}')
	if closing < 0 {
		scan.alike = false
		return
	}
	low, high, bounded := strings.Cut(scan.rest[1:closing], ",")
	least, okLeast := repeatCount(low)
	most, okMost := least, true
	switch {
	case bounded && high == "":
		most = least + 1 // {n,} writes its operand out n times, then repeats it
	case bounded:
		most, okMost = repeatCount(high)
	}
	if !okLeast || !okMost || least > most {
		scan.alike = false
		return
	}
	scan.quantifier(closing+1, max(most-1, 0))
}

// repeatCount reads a quantifier's count: at most four decimal digits with no
// leading zero.
func repeatCount(digits string) (int, bool) {
	if digits == "" || len(digits) > 4 || len(digits) > 1 && digits[0] == '0' {
		return 0, false
	}
	count := 0
	for i := range len(digits) {
		if digits[i] < '0' || digits[i] > '9' {
			return 0, false
		}
		count = count*10 + int(digits[i]-'0')
	}
	return count, true
}

// characterEscape reads the escape text starts with that both dialects read
// as one character: \ before ASCII punctuation, \t, \n, \v, \f, \r, and \x
// before two hex digits. It returns the escape's width, and false for any
// other escape: \a, another letter and a digit among them, which the two
// dialects read differently or one refuses.
func characterEscape(text string) (width int, ok bool) {
	if len(text) < 2 {
		return 0, false
	}
	switch escaped := text[1]; {
	case strings.IndexByte(`!"#$%&'()*+,-./:;<=>?@[\]^_`+"`"+`{|}~`, escaped) >= 0:
		return 2, true
	case strings.IndexByte("tnvfr", escaped) >= 0:
		return 2, true
	case escaped == 'x' && len(text) >= 4 && isHexDigit(text[2]) && isHexDigit(text[3]):
		return 4, true
	default:
		return 0, false
	}
}

// isHexDigit reports whether digit is a hex digit in either case.
func isHexDigit(digit byte) bool {
	return '0' <= digit && digit <= '9' || 'a' <= digit && digit <= 'f' || 'A' <= digit && digit <= 'F'
}

// class reads a class, [...] or [^...], of characters, escapes both dialects
// read as one character, ranges between two such, and the class escapes \d,
// \D, \w and \W. An empty class is outside the subset: ECMA-262 reads [] as
// matching nothing and [^] anything, where Go's regexp reads the ] as a
// member.
func (scan *patternScan) class() {
	rest := strings.TrimPrefix(scan.rest[1:], "^")
	if strings.HasPrefix(rest, "]") {
		scan.alike = false
		return
	}
	for rest == "" || rest[0] != ']' {
		width, ok := classItem(rest)
		if !ok {
			scan.alike = false
			return
		}
		rest = rest[width:]
	}
	scan.read(len(scan.rest)-len(rest)+1, itemAtom)
}

// classItem reads the class item text starts with, a member or a range, and
// returns its width, and false where it is outside the subset: a range with a
// class escape at either end, which ECMA-262 reads as its members and a -.
// Both dialects refuse a range whose ends are out of order.
func classItem(text string) (int, bool) {
	low := classAtom(text)
	if !low.ok {
		return 0, false
	}
	rest := text[low.width:]
	if !strings.HasPrefix(rest, "-") || strings.HasPrefix(rest, "-]") {
		return low.width, true
	}
	high := classAtom(rest[1:])
	if !high.ok || !low.single || !high.single {
		return 0, false
	}
	return low.width + 1 + high.width, true
}

// classAtom reads the member text starts with, and returns its width and
// whether it is one character: a class escape, which is not, an escape both
// dialects read as one (characterEscape), or a character. A [ is outside the
// subset, as Go's regexp reads [:alpha:] as a named class, and so is \b, a
// backspace to ECMA-262 that Go's regexp refuses.
func classAtom(text string) classMember {
	switch {
	case text == "", text[0] == '[':
		return classMember{}
	case len(text) >= 2 && text[0] == '\\' && strings.IndexByte("dDwW", text[1]) >= 0:
		return classMember{width: 2, ok: true}
	case text[0] == '\\':
		width, ok := characterEscape(text)
		return classMember{width: width, single: true, ok: ok}
	default:
		_, width := utf8.DecodeRuneInString(text)
		return classMember{width: width, single: true, ok: true}
	}
}

// classMember is the member a class starts with (classAtom): its width,
// whether it is one character, and whether it is inside the subset.
type classMember struct {
	width  int
	single bool
	ok     bool
}
