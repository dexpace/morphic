// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pathfold_test

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/pathfold"
)

// portableRule is one rule Portable holds a segment to: the words its error
// names, whether it reads one character at a time, a segment breaking it
// alone, and whether a segment breaks it, read apart from every other rule.
type portableRule struct {
	breaks      func(segment string) bool
	words       string
	alone       string
	byCharacter bool
}

// The rules Portable holds a segment to, as its error names them.
const (
	emptyRule        = "is empty"
	notUTF8Rule      = "is not UTF-8"
	tooLongRule      = "is longer than 255 bytes"
	refusedRule      = "which Windows refuses in a name"
	unassignedRule   = "which Unicode leaves unassigned"
	endsInADotRule   = "ends in a dot or a space"
	deviceNameRule   = "is the Windows device name"
	windowsForbidden = `<>:"/\|?*`
)

// marks is a run of 31 combining acute accents, one more than Portable admits.
var marks = strings.Repeat("\u0301", 31)

// portableRules returns Portable's rules in the order its doc lists them.
func portableRules() []portableRule {
	holds := func(refused func(rune) bool) func(string) bool {
		return func(segment string) bool { return strings.ContainsFunc(segment, refused) }
	}
	return []portableRule{
		{words: emptyRule, alone: "", breaks: func(segment string) bool { return segment == "" }},
		{words: notUTF8Rule, alone: "a\xff", breaks: func(segment string) bool { return !utf8.ValidString(segment) }},
		{words: tooLongRule, alone: strings.Repeat("a", pathfold.MaxSegmentBytes+1),
			breaks: func(segment string) bool { return len(segment) > pathfold.MaxSegmentBytes }},
		{words: refusedRule, alone: "a<b", byCharacter: true, breaks: holds(func(character rune) bool {
			return character < 0x20 || strings.ContainsRune(windowsForbidden, character)
		})},
		{words: unassignedRule, alone: "a\u0378", byCharacter: true, breaks: holds(func(character rune) bool {
			return unicode.Is(unicode.Cn, character)
		})},
		{words: markRunPhrase, alone: "a" + marks, breaks: func(segment string) bool { return pathfold.LongestMarkRun(segment) > 30 }},
		{words: endsInADotRule, alone: "a.", breaks: func(segment string) bool {
			return strings.HasSuffix(segment, ".") || strings.HasSuffix(segment, " ")
		}},
		{words: deviceNameRule, alone: "con", breaks: func(segment string) bool {
			_, found := pathfold.WindowsDeviceName(segment)
			return found
		}},
	}
}

// portablePair is two of Portable's rules, by their words, the earlier in its
// doc's order first, and whether the later is broken at an earlier character.
type portablePair struct {
	earlier, later string
	laterFirst     bool
}

// segmentsBreakingTwoRules returns a segment breaking each two rules one
// segment can break, and one breaking the later of two rules read a character
// at a time at an earlier character than the earlier.
func segmentsBreakingTwoRules() map[portablePair]string {
	long := func(prefix string) string {
		return prefix + strings.Repeat("a", pathfold.MaxSegmentBytes+1-len(prefix))
	}
	return map[portablePair]string{
		{notUTF8Rule, tooLongRule, false}:       strings.Repeat("\xff", pathfold.MaxSegmentBytes+1),
		{notUTF8Rule, refusedRule, false}:       "\xff<",
		{notUTF8Rule, unassignedRule, false}:    "\xff\u0378",
		{notUTF8Rule, markRunPhrase, false}:     "\xffa" + marks,
		{notUTF8Rule, endsInADotRule, false}:    "\xff.",
		{notUTF8Rule, deviceNameRule, false}:    "con.\xff",
		{tooLongRule, refusedRule, false}:       long("<"),
		{tooLongRule, unassignedRule, false}:    long("\u0378"),
		{tooLongRule, markRunPhrase, false}:     long("a" + marks),
		{tooLongRule, endsInADotRule, false}:    strings.Repeat("a", pathfold.MaxSegmentBytes) + ".",
		{tooLongRule, deviceNameRule, false}:    long("con."),
		{refusedRule, unassignedRule, true}:     "\u0378<",
		{refusedRule, markRunPhrase, false}:     "<a" + marks,
		{refusedRule, endsInADotRule, false}:    "a<.",
		{refusedRule, deviceNameRule, false}:    "con.<",
		{unassignedRule, markRunPhrase, false}:  "\u0378a" + marks,
		{unassignedRule, endsInADotRule, false}: "\u0378.",
		{unassignedRule, deviceNameRule, false}: "con.\u0378",
		{markRunPhrase, endsInADotRule, false}:  "a" + marks + ".",
		{markRunPhrase, deviceNameRule, false}:  "con.a" + marks,
		{endsInADotRule, deviceNameRule, false}: "con.",
	}
}

// portableRulesThatCannotMeet returns why no segment breaks each other two
// rules as the key says.
func portableRulesThatCannotMeet() map[portablePair]string {
	const nothing = `"" holds no byte and no character, so breaks no other rule`
	return map[portablePair]string{
		{emptyRule, notUTF8Rule, false}:      nothing,
		{emptyRule, tooLongRule, false}:      nothing,
		{emptyRule, refusedRule, false}:      nothing,
		{emptyRule, unassignedRule, false}:   nothing,
		{emptyRule, markRunPhrase, false}:    nothing,
		{emptyRule, endsInADotRule, false}:   nothing,
		{emptyRule, deviceNameRule, false}:   nothing,
		{refusedRule, unassignedRule, false}: "a character Windows refuses is assigned",
	}
}

// TestPortable_NamesTheFirstRuleBroken holds Portable to naming, of the rules
// a segment breaks, the first its doc lists, but that of two rules read a
// character at a time it names the one broken at the earlier character. Each
// two rules have a segment breaking both, and the later first where both read
// characters, or the reason none exists, so a rule added to portableRules
// fails here until each of its pairs is settled.
func TestPortable_NamesTheFirstRuleBroken(t *testing.T) {
	t.Parallel()
	rules := portableRules()
	segments, reasons := segmentsBreakingTwoRules(), portableRulesThatCannotMeet()
	listed := 0
	for index, earlier := range rules {
		for _, later := range rules[index+1:] {
			for _, laterFirst := range laterFirstOrNot(earlier, later) {
				pair := portablePair{earlier: earlier.words, later: later.words, laterFirst: laterFirst}
				segment, wrote := segments[pair]
				_, reasoned := reasons[pair]
				if wrote == reasoned {
					t.Errorf("%q and %q, the later first %t: need one of a segment and a reason none exists",
						earlier.words, later.words, laterFirst)
					continue
				}
				listed++
				if wrote {
					assertNamesTheFirstRule(t, earlier, later, laterFirst, segment)
				}
			}
		}
	}
	assert.Equal(t, len(segments)+len(reasons), listed, "a segment or a reason names no two rules in their order")
}

// laterFirstOrNot returns the arrangements the order tells apart for two
// rules: both broken in one segment, and, where both read one character at a
// time, the later broken at an earlier character too.
func laterFirstOrNot(earlier, later portableRule) []bool {
	if earlier.byCharacter && later.byCharacter {
		return []bool{false, true}
	}
	return []bool{false}
}

// assertNamesTheFirstRule asserts segment breaks earlier and later, and that
// Portable names the later where it is broken first, and otherwise the
// earlier.
func assertNamesTheFirstRule(t *testing.T, earlier, later portableRule, laterFirst bool, segment string) {
	t.Helper()
	t.Run(earlier.words+" before "+later.words, func(t *testing.T) {
		t.Parallel()
		require.Truef(t, earlier.breaks(segment) && later.breaks(segment), "%q breaks not both", segment)
		named, other := earlier, later
		if laterFirst {
			named, other = later, earlier
		}

		err := pathfold.Portable(segment)

		require.ErrorIs(t, err, pathfold.ErrNotPortable)
		assert.Contains(t, err.Error(), named.words)
		assert.NotContains(t, err.Error(), other.words, "the rule named is not the first")
	})
}

// TestPortable_NamesEachRuleAlone holds each rule of portableRules to the
// words Portable names on the segment breaking it alone, and that segment to
// breaking no other rule, so each reading of a rule above is Portable's.
func TestPortable_NamesEachRuleAlone(t *testing.T) {
	t.Parallel()
	rules := portableRules()
	for _, rule := range rules {
		t.Run(rule.words, func(t *testing.T) {
			t.Parallel()
			for _, other := range rules {
				assert.Equalf(t, other.words == rule.words, other.breaks(rule.alone), "%q against %q", rule.alone, other.words)
			}

			err := pathfold.Portable(rule.alone)

			require.ErrorIs(t, err, pathfold.ErrNotPortable)
			assert.Contains(t, err.Error(), rule.words)
		})
	}
}
