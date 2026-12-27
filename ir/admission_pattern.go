// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	// DefaultPatternCompileBudget is the default total compiled pattern size a
	// [PatternCache] compiles across its lifetime.
	DefaultPatternCompileBudget = 1 << 18
	// maxPatternBytes bounds the byte length of a single pattern compiled.
	maxPatternBytes = 4096
	// maxPatternCompileSize bounds a single pattern's expanded size compiled.
	maxPatternCompileSize = 1 << 14
	// maxPatternWork bounds judging one text against one pattern: the pattern's
	// expanded size times the text's length plus one, which Go's regexp matches
	// in time proportional to.
	maxPatternWork = 1 << 20
	// patternWorkPerJudgment converts a pattern match's bounded work
	// (size * (len(text) + 1)) into judgment units charged identically on cache
	// hits and misses.
	patternWorkPerJudgment = 16
	// maxCachedMatchers caps the number of distinct pattern entries retained in
	// PatternCache.matchers so uncompiled scanned and unsupported entries cannot
	// grow cache memory unboundedly.
	maxCachedMatchers = 4096
)

// PatternCache compiles and caches ECMA-262 regular expressions in the subset
// Go's regexp reads alike (docs/ir/values.md#patterns), bounding total
// compilation size across its lifetime. A nil or zero value has no compile
// budget and answers unknown; construct one with [NewPatternCache]. It is not
// safe for concurrent use.
type PatternCache struct {
	matchers   map[string]patternMatcher
	budgetLeft int
}

// NewPatternCache returns a cache that compiles patterns up to compileBudget
// total size units, clamped below at zero.
func NewPatternCache(compileBudget int) *PatternCache {
	return &PatternCache{budgetLeft: max(compileBudget, 0)}
}

// BudgetLeft returns the remaining compilation size units available in cache,
// or 0 for a nil cache.
func (cache *PatternCache) BudgetLeft() int {
	if cache == nil {
		return 0
	}
	return cache.budgetLeft
}

// ReserveBudget reserves compilation budget for distinct patterns in canonical
// sorted order so compilation admission does not depend on which schema is
// judged first. Actual regex compilation still happens lazily on first match.
// When every pattern fits within the remaining budget at the maximum single
// pattern size, ReserveBudget does nothing. Scanning stops once compile budget,
// cache capacity, or the bounded scan budget runs out. A nil or exhausted
// cache is a no-op.
func (cache *PatternCache) ReserveBudget(patterns []string) {
	if cache == nil || cache.budgetLeft <= 0 || len(patterns) <= cache.budgetLeft/maxPatternCompileSize {
		return
	}
	sorted := slices.Clone(patterns)
	slices.Sort(sorted)
	sorted = slices.Compact(sorted)
	if len(sorted) <= cache.budgetLeft/maxPatternCompileSize {
		return
	}
	scanLeft := cache.budgetLeft
	for _, pattern := range sorted {
		if cache.budgetLeft <= 0 {
			break
		}
		if !cache.preAdmitOne(pattern, &scanLeft) {
			cache.budgetLeft = 0
			break
		}
	}
}

// preAdmitOne admits one distinct pattern during ReserveBudget while cache capacity
// and scanLeft allow, returning false once further scanning must stop.
func (cache *PatternCache) preAdmitOne(pattern string, scanLeft *int) bool {
	if len(pattern) > maxPatternBytes {
		return true
	}
	if _, cached := cache.matchers[pattern]; cached {
		return true
	}
	bytes := max(1, len(pattern))
	if len(cache.matchers) >= maxCachedMatchers || *scanLeft < bytes {
		return false
	}
	*scanLeft -= bytes
	cache.reservePattern(pattern)
	return true
}

// reservePattern scans pattern once and reserves its compile budget in cache
// without compiling it yet, marking unsupported or over-budget patterns so
// later lookups answer unknown in O(1).
func (cache *PatternCache) reservePattern(pattern string) {
	size, alike := scanPattern(pattern)
	cost := max(1, size)
	if !alike || size > maxPatternCompileSize {
		cache.budgetLeft--
		cache.store(pattern, patternMatcher{size: patternScanJudgments(len(pattern)), state: patternUnsupported})
		return
	}
	if cache.budgetLeft >= cost {
		cache.budgetLeft -= cost
		cache.store(pattern, patternMatcher{size: cost, state: patternReserved})
		return
	}
	cache.store(pattern, patternMatcher{size: patternScanJudgments(len(pattern)), state: patternUnsupported})
}

// Match judges text against an ECMA-262 pattern as a RegExp written without
// flags tests it, reusing compiled matchers from cache. It answers unknown
// when cache is nil or out of compile budget, pattern lies outside the
// supported subset or compile bounds, text holds a character past the Basic
// Multilingual Plane, or match work exceeds the per-match bound.
func (cache *PatternCache) Match(pattern, text string) MatchResult {
	if cache == nil {
		return MatchUnknown
	}
	return patternAnswer(pattern, text, cache, nil).admission
}

// store records compiled under pattern in cache, lazily allocating its map and
// refusing new keys once maxCachedMatchers entries are cached while still
// allowing updates to existing keys.
func (cache *PatternCache) store(pattern string, compiled patternMatcher) {
	if _, exists := cache.matchers[pattern]; !exists && len(cache.matchers) >= maxCachedMatchers {
		return
	}
	if cache.matchers == nil {
		cache.matchers = map[string]patternMatcher{}
	}
	cache.matchers[pattern] = compiled
}

// storeScanned records a scanned pattern in cache when cache is non-nil so
// later lookups reuse its expanded size without re-scanning.
func (cache *PatternCache) storeScanned(pattern string, size int) {
	if cache != nil {
		cache.store(pattern, patternMatcher{size: size, state: patternScanned})
	}
}

// patternState records how far PatternCache has processed one pattern. Its
// zero value is patternUnsupported.
type patternState uint8

const (
	// patternUnsupported is a pattern outside the supported subset, refused by
	// regexp.Compile, or denied compile budget during ReserveBudget. It is the zero
	// default.
	patternUnsupported patternState = iota
	// patternScanned is a supported pattern whose size was scanned and cached
	// without spending compile budget because the prior text exceeded
	// maxPatternWork, was outside the Basic Multilingual Plane, or needed more
	// compile budget than remained.
	patternScanned
	// patternReserved is a supported pattern whose compile budget was reserved
	// by ReserveBudget and whose regexp.Compile runs lazily on first match.
	patternReserved
	// patternCompiled holds a compiled non-nil matcher ready to match texts.
	patternCompiled
)

// patternMatcher is a pattern as compileReadAlike reads it: its matcher, nil
// unless state is patternCompiled, its expanded size, and its cache state.
type patternMatcher struct {
	matcher *regexp.Regexp
	size    int
	state   patternState
}

// patternAnswer judges text against an ECMA-262 pattern as a RegExp written
// without flags tests it (docs/ir/values.md#patterns): unknown where the
// pattern lies outside the subset Go's regexp reads alike, text holds a
// character past the Basic Multilingual Plane, work passes maxPatternWork, or
// compile or judgment budget runs out. A nil cache compiles uncached.
func patternAnswer(pattern, text string, cache *PatternCache, judgmentsLeft *int) admissionAnswer {
	if len(pattern) > maxPatternBytes {
		spendJudgments(judgmentsLeft, 1)
		return undecided()
	}
	if cache != nil {
		if read, cached := cache.matchers[pattern]; cached {
			return cachedPatternAnswer(pattern, text, cache, read, judgmentsLeft)
		}
	}
	return compileAndMatch(pattern, text, cache, judgmentsLeft)
}

// cachedPatternAnswer judges text against a pattern already recorded in cache.
func cachedPatternAnswer(pattern, text string, cache *PatternCache, read patternMatcher, judgmentsLeft *int) admissionAnswer {
	switch read.state {
	case patternCompiled:
		return matchCompiled(read, text, judgmentsLeft)
	case patternScanned, patternReserved:
		return compileScanned(pattern, text, cache, read, judgmentsLeft)
	case patternUnsupported:
		spendJudgments(judgmentsLeft, patternScanJudgments(len(pattern)))
	}
	return undecided()
}

// compileScanned compiles a previously scanned or pre-admitted pattern on
// demand once text fits within maxPatternWork, judgmentsLeft, and the Basic
// Multilingual Plane.
func compileScanned(pattern, text string, cache *PatternCache, read patternMatcher, judgmentsLeft *int) admissionAnswer {
	if read.size > maxPatternWork/(len(text)+1) {
		spendJudgments(judgmentsLeft, 1)
		return undecided()
	}
	if !spendJudgments(judgmentsLeft, patternMatchJudgments(read.size, len(text))) || !basicMultilingual(text) {
		return undecided()
	}
	if read.state == patternScanned {
		if cache.budgetLeft < read.size {
			return undecided()
		}
		cache.budgetLeft -= read.size
	}
	compiled := compileReadAlike(pattern, read.size)
	cache.store(pattern, compiled)
	return matchAlreadyCharged(compiled, text)
}

// compileAndMatch scans pattern, verifies work and budget bounds before
// calling regexp.Compile, charges match work identically to cached hits on
// judgmentsLeft, charges compile size on cache, and judges text.
func compileAndMatch(pattern, text string, cache *PatternCache, judgmentsLeft *int) admissionAnswer {
	if cache != nil && cache.budgetLeft == 0 {
		spendJudgments(judgmentsLeft, 1)
		return undecided()
	}
	size, alike := scanPattern(pattern)
	cost := max(1, size)
	if !alike || size > maxPatternCompileSize {
		scanCharge := patternScanJudgments(len(pattern))
		if !spendJudgments(judgmentsLeft, scanCharge) {
			return undecided()
		}
		if cache != nil {
			cache.budgetLeft--
			cache.store(pattern, patternMatcher{size: scanCharge, state: patternUnsupported})
		}
		return undecided()
	}
	if cost > maxPatternWork/(len(text)+1) {
		spendJudgments(judgmentsLeft, 1)
		cache.storeScanned(pattern, cost)
		return undecided()
	}
	if !spendJudgments(judgmentsLeft, patternMatchJudgments(cost, len(text))) {
		return undecided()
	}
	if !basicMultilingual(text) {
		cache.storeScanned(pattern, cost)
		return undecided()
	}
	if cache != nil {
		if cache.budgetLeft < cost {
			cache.storeScanned(pattern, cost)
			return undecided()
		}
		cache.budgetLeft -= cost
	}
	compiled := compileReadAlike(pattern, cost)
	if cache != nil {
		cache.store(pattern, compiled)
	}
	return matchAlreadyCharged(compiled, text)
}

// patternScanJudgments returns the judgment units charged for scanning a
// pattern of byte length patternLen, charged identically on cold misses and
// cached unsupported hits.
func patternScanJudgments(patternLen int) int {
	return max(1, (patternLen+patternWorkPerJudgment-1)/patternWorkPerJudgment)
}

// patternMatchJudgments returns the judgment units charged for matching a
// text of length textLen against a pattern of expanded size size.
func patternMatchJudgments(size, textLen int) int {
	work := size * (textLen + 1)
	return max(1, (work+patternWorkPerJudgment-1)/patternWorkPerJudgment)
}

// spendJudgments deducts cost from judgmentsLeft when non-nil, marking the
// budget exhausted without underflow when fewer than cost units remain.
func spendJudgments(judgmentsLeft *int, cost int) bool {
	if judgmentsLeft == nil {
		return true
	}
	if *judgmentsLeft < cost {
		if *judgmentsLeft >= 0 {
			*judgmentsLeft -= cost
		}
		return false
	}
	*judgmentsLeft -= cost
	return true
}

// matchCompiled matches text against a compiled pattern when within
// maxPatternWork, judgmentsLeft, and the Basic Multilingual Plane.
func matchCompiled(read patternMatcher, text string, judgmentsLeft *int) admissionAnswer {
	if read.size > maxPatternWork/(len(text)+1) {
		spendJudgments(judgmentsLeft, 1)
		return undecided()
	}
	if !spendJudgments(judgmentsLeft, patternMatchJudgments(read.size, len(text))) || !basicMultilingual(text) {
		return undecided()
	}
	return answerOf(read.matcher.MatchString(text))
}

// matchAlreadyCharged matches text against a freshly compiled pattern whose
// per-match work and judgment cost were already verified.
func matchAlreadyCharged(read patternMatcher, text string) admissionAnswer {
	if read.matcher == nil {
		return undecided()
	}
	return answerOf(read.matcher.MatchString(text))
}

// compileReadAlike compiles pattern, already verified by scanPattern within
// maxPatternBytes and maxPatternCompileSize, holding no matcher where Go's
// regexp refuses it, as it does an unclosed group or a count past 1,000.
func compileReadAlike(pattern string, size int) patternMatcher {
	matcher, err := regexp.Compile(pattern)
	if err != nil {
		return patternMatcher{size: size, state: patternUnsupported}
	}
	return patternMatcher{matcher: matcher, size: size, state: patternCompiled}
}

// basicMultilingual reports whether text is valid UTF-8 holding no character
// past U+FFFF.
func basicMultilingual(text string) bool {
	for i := 0; i < len(text); {
		char, width := utf8.DecodeRuneInString(text[i:])
		if (char == utf8.RuneError && width == 1) || char > 0xFFFF {
			return false
		}
		i += width
	}
	return true
}

// patternItem is what a pattern's scan read last, which says whether a
// quantifier may follow it. Its zero value is itemNone.
type patternItem uint8

const (
	// itemNone is the zero default: the start of the pattern, of a group or of
	// an alternative, which holds nothing to repeat.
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

// patternScan is one scan of a pattern. sizes holds the size read so far,
// counts written out, of the pattern and of each group open in it; lastSize is
// the last item's, which a count repeats; total is the whole.
type patternScan struct {
	rest     string
	sizes    []int
	lastSize int
	total    int
	last     patternItem
	alike    bool
}

// scanPattern returns pattern's expanded size, stopping once it passes
// maxPatternCompileSize, and reports whether pattern lies in the subset of
// ECMA-262, read without flags, that Go's regexp reads alike
// (docs/ir/values.md#patterns).
func scanPattern(pattern string) (size int, alike bool) {
	if !basicMultilingual(pattern) {
		return 0, false
	}
	scan := patternScan{rest: pattern, sizes: []int{0}, alike: true}
	for scan.alike && scan.rest != "" && scan.total <= maxPatternCompileSize {
		scan.step()
	}
	return scan.total, scan.alike
}

// step reads the item the scan is at, and marks the pattern not read alike
// where that item is outside the subset.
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
		scan.quantifier(1, 0, 0)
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

// read moves past an item width bytes long, adding it to the size of the group
// it is in.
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

// escape reads an escape outside a class.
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

// openGroup reads a group's opening, ( or (?:. Any other (? is outside the
// subset.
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
// group's size, its closing included, adding to the group it is in.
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

// quantifier reads a quantifier width bytes long, which must follow an atom,
// as ECMA-262 refuses one anywhere else. copies is how many more times than
// once a count writes the atom out, each copy weighing unit.
func (scan *patternScan) quantifier(width, copies, unit int) {
	if scan.last != itemAtom {
		scan.alike = false
		return
	}
	scan.rest = scan.rest[width:]
	scan.grow(width + copies*unit)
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
	scan.quantifier(1, 0, 0)
}

// braced reads a { opening a count, {n}, {n,} or {n,m} with n at most m. Any
// other { is outside the subset: Go's regexp reads {01} as characters and
// ECMA-262 as a count.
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
	unit := scan.lastSize
	if bounded && least < most {
		// Counted optional repetitions {n,m} (n < m) and {n,} emit an
		// alternation instruction per repeat in RE2, weighing at least 2.
		unit = max(2, unit)
	}
	scan.quantifier(closing+1, max(most-1, 0), unit)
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

// characterEscape returns the width of the escape text starts with where both
// dialects read it as one character, and false for any other escape, which
// the two read differently or one refuses.
func characterEscape(text string) (width int, ok bool) {
	if len(text) < 2 {
		return 0, false
	}
	switch escaped := text[1]; {
	case strings.IndexByte(`!"#$%&'()*+,-./:;<=>?@[\]^_`+"`"+`{|}~`, escaped) >= 0:
		return 2, true
	case strings.IndexByte("tnvfr", escaped) >= 0:
		return 2, true
	case escaped == 'x' && len(text) >= 4 && isHex(text[2]) && isHex(text[3]):
		return 4, true
	default:
		return 0, false
	}
}

// class reads a class, [...] or [^...]. An empty class is outside the subset:
// ECMA-262 reads [] as matching nothing and [^] anything, where Go's regexp
// reads the ] as a member.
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

// classItem returns the width of the class item text starts with, a member or
// a range, and false where it is outside the subset, as a range with a class
// escape at an end is: ECMA-262 reads it as its members and a -. A range out
// of order is left to Go's regexp, which refuses it as ECMA-262 does.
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

// classAtom reads the member text starts with. A [ is outside the subset, as
// Go's regexp reads [:alpha:] as a named class, and so is \b, a backspace to
// ECMA-262 that Go's regexp refuses.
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
