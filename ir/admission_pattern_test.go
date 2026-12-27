// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// ecmaAnswer is what ECMA-262's RegExp, written without flags, answers of a
// text: a match somewhere in it, none, or a refusal of the pattern.
type ecmaAnswer uint8

const (
	ecmaMatches ecmaAnswer = iota
	ecmaMatchesNot
	ecmaRefuses
)

// patternRows hold patterns and texts with ECMA-262's answer, recorded from
// node v26's new RegExp(pattern).test(text), and whether ir reads the pattern:
// rows matching and not for each construct of the subset ir reads, and one for
// each construct outside it, at a text Go's regexp answers otherwise where
// the recording found one.
var patternRows = []struct {
	construct, pattern, text string
	ecma                     ecmaAnswer
	read                     bool
}{
	{"a character", "a", "a", ecmaMatches, true},
	{"a character", "a", "", ecmaMatchesNot, true},
	{"a character", "abc", "abc", ecmaMatches, true},
	{"a character", "abc", "", ecmaMatchesNot, true},
	{"a character", "\u00e9", "\u00e9", ecmaMatches, true},
	{"a character", "\u00e9", "", ecmaMatchesNot, true},
	{"a character", "\u4e2d", "\u4e2d", ecmaMatches, true},
	{"a character", "\u4e2d", "", ecmaMatchesNot, true},
	{"a character", "\uffff", "\uffff", ecmaMatches, true},
	{"a character", "\uffff", "", ecmaMatchesNot, true},
	{"a character", "\u2028", "\u2028", ecmaMatches, true},
	{"a character", "\u2028", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\!", "!", ecmaMatches, true},
	{"escaped punctuation", "\\!", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\\"", "\"", ecmaMatches, true},
	{"escaped punctuation", "\\\"", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\#", "#c", ecmaMatches, true},
	{"escaped punctuation", "\\#", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\$", "$", ecmaMatches, true},
	{"escaped punctuation", "\\$", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\%", "%", ecmaMatches, true},
	{"escaped punctuation", "\\%", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\&", "&", ecmaMatches, true},
	{"escaped punctuation", "\\&", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\'", "'", ecmaMatches, true},
	{"escaped punctuation", "\\'", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\(", "(", ecmaMatches, true},
	{"escaped punctuation", "\\(", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\)", ")", ecmaMatches, true},
	{"escaped punctuation", "\\)", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\*", "*", ecmaMatches, true},
	{"escaped punctuation", "\\*", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\+", "+", ecmaMatches, true},
	{"escaped punctuation", "\\+", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\,", "a{,3}", ecmaMatches, true},
	{"escaped punctuation", "\\,", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\-", "-", ecmaMatches, true},
	{"escaped punctuation", "\\-", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\.", ".", ecmaMatches, true},
	{"escaped punctuation", "\\.", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\/", "/", ecmaMatches, true},
	{"escaped punctuation", "\\/", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\:", ":alpha", ecmaMatches, true},
	{"escaped punctuation", "\\:", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\;", ";", ecmaMatches, true},
	{"escaped punctuation", "\\;", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\<", "<", ecmaMatches, true},
	{"escaped punctuation", "\\<", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\=", "=", ecmaMatches, true},
	{"escaped punctuation", "\\=", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\>", ">", ecmaMatches, true},
	{"escaped punctuation", "\\>", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\?", "?", ecmaMatches, true},
	{"escaped punctuation", "\\?", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\@", "@", ecmaMatches, true},
	{"escaped punctuation", "\\@", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\[", "[", ecmaMatches, true},
	{"escaped punctuation", "\\[", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\\\", "\\", ecmaMatches, true},
	{"escaped punctuation", "\\\\", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\]", "a]", ecmaMatches, true},
	{"escaped punctuation", "\\]", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\^", "^", ecmaMatches, true},
	{"escaped punctuation", "\\^", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\_", "_", ecmaMatches, true},
	{"escaped punctuation", "\\_", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\`", "`", ecmaMatches, true},
	{"escaped punctuation", "\\`", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\{", "{", ecmaMatches, true},
	{"escaped punctuation", "\\{", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\|", "|", ecmaMatches, true},
	{"escaped punctuation", "\\|", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\}", "}", ecmaMatches, true},
	{"escaped punctuation", "\\}", "", ecmaMatchesNot, true},
	{"escaped punctuation", "\\~", "~", ecmaMatches, true},
	{"escaped punctuation", "\\~", "", ecmaMatchesNot, true},
	{"a control escape", "\\t", "\x09", ecmaMatches, true},
	{"a control escape", "\\t", "", ecmaMatchesNot, true},
	{"a control escape", "\\n", "\x0a", ecmaMatches, true},
	{"a control escape", "\\n", "", ecmaMatchesNot, true},
	{"a control escape", "\\v", "\x0b", ecmaMatches, true},
	{"a control escape", "\\v", "", ecmaMatchesNot, true},
	{"a control escape", "\\f", "\x0c", ecmaMatches, true},
	{"a control escape", "\\f", "", ecmaMatchesNot, true},
	{"a control escape", "\\r", "\x0d", ecmaMatches, true},
	{"a control escape", "\\r", "", ecmaMatchesNot, true},
	{"a hex escape, either case", "\\x41", "A", ecmaMatches, true},
	{"a hex escape, either case", "\\x41", "", ecmaMatchesNot, true},
	{"a hex escape, either case", "\\x4a", "J", ecmaMatches, true},
	{"a hex escape, either case", "\\x4a", "", ecmaMatchesNot, true},
	{"a hex escape, either case", "\\x4A", "J", ecmaMatches, true},
	{"a hex escape, either case", "\\x4A", "", ecmaMatchesNot, true},
	{"a hex escape, either case", "\\x00", "\x00", ecmaMatches, true},
	{"a hex escape, either case", "\\x00", "", ecmaMatchesNot, true},
	{"a hex escape, either case", "\\xff", "", ecmaMatchesNot, true},
	{"a hex escape, either case", "\\xFF", "", ecmaMatchesNot, true},
	{"a class", "[abc]", "a", ecmaMatches, true},
	{"a class", "[abc]", "", ecmaMatchesNot, true},
	{"a class", "[^abc]", "A", ecmaMatches, true},
	{"a class", "[^abc]", "", ecmaMatchesNot, true},
	{"a class", "[a^]", "a", ecmaMatches, true},
	{"a class", "[a^]", "", ecmaMatchesNot, true},
	{"a class", "[^^]", "a", ecmaMatches, true},
	{"a class", "[^^]", "", ecmaMatchesNot, true},
	{"a class", "[.]", ".", ecmaMatches, true},
	{"a class", "[.]", "", ecmaMatchesNot, true},
	{"a class", "[$]", "$", ecmaMatches, true},
	{"a class", "[$]", "", ecmaMatchesNot, true},
	{"a class", "[*+?]", "*", ecmaMatches, true},
	{"a class", "[*+?]", "", ecmaMatchesNot, true},
	{"a class", "[{}]", "}", ecmaMatches, true},
	{"a class", "[{}]", "", ecmaMatchesNot, true},
	{"a class", "[(|)]", "|", ecmaMatches, true},
	{"a class", "[(|)]", "", ecmaMatchesNot, true},
	{"a class", "[\\]]", "a]", ecmaMatches, true},
	{"a class", "[\\]]", "", ecmaMatchesNot, true},
	{"a class", "[\\[]", "[", ecmaMatches, true},
	{"a class", "[\\[]", "", ecmaMatchesNot, true},
	{"a class", "[\\\\]", "\\", ecmaMatches, true},
	{"a class", "[\\\\]", "", ecmaMatchesNot, true},
	{"a class", "[\\^]", "^", ecmaMatches, true},
	{"a class", "[\\^]", "", ecmaMatchesNot, true},
	{"a class", "[\\n]", "\x0a", ecmaMatches, true},
	{"a class", "[\\n]", "", ecmaMatchesNot, true},
	{"a class", "[^\\n]", "a", ecmaMatches, true},
	{"a class", "[^\\n]", "", ecmaMatchesNot, true},
	{"a class", "[^a]", "A", ecmaMatches, true},
	{"a class", "[^a]", "", ecmaMatchesNot, true},
	{"a range", "[a-z]", "a", ecmaMatches, true},
	{"a range", "[a-z]", "", ecmaMatchesNot, true},
	{"a range", "[^a-z]", "A", ecmaMatches, true},
	{"a range", "[^a-z]", "", ecmaMatchesNot, true},
	{"a range", "[A-Za-z0-9_]", "a", ecmaMatches, true},
	{"a range", "[A-Za-z0-9_]", "", ecmaMatchesNot, true},
	{"a range", "[\\x41-\\x5a]", "A", ecmaMatches, true},
	{"a range", "[\\x41-\\x5a]", "", ecmaMatchesNot, true},
	{"a range", "[\\x00-\\x1f]", "\x09", ecmaMatches, true},
	{"a range", "[\\x00-\\x1f]", "", ecmaMatchesNot, true},
	{"a range", "[\\--\\/]", "-", ecmaMatches, true},
	{"a range", "[\\--\\/]", "", ecmaMatchesNot, true},
	{"a range", "[!--]", "-", ecmaMatches, true},
	{"a range", "[!--]", "", ecmaMatchesNot, true},
	{"a range", "[---]", "-", ecmaMatches, true},
	{"a range", "[---]", "", ecmaMatchesNot, true},
	{"a range", "[a-a]", "a", ecmaMatches, true},
	{"a range", "[a-a]", "", ecmaMatchesNot, true},
	{"a range", "[\u00e9-\u00fc]", "\u00e9", ecmaMatches, true},
	{"a range", "[\u00e9-\u00fc]", "", ecmaMatchesNot, true},
	{"a range", "[ -~]", "a", ecmaMatches, true},
	{"a range", "[ -~]", "", ecmaMatchesNot, true},
	{"a range", "[A-z]", "a", ecmaMatches, true},
	{"a range", "[A-z]", "", ecmaMatchesNot, true},
	{"a range", "[\\t\\x20-\\x7E]*", "", ecmaMatches, true},
	{"a - at a class edge or after a range", "[-a]", "a", ecmaMatches, true},
	{"a - at a class edge or after a range", "[-a]", "", ecmaMatchesNot, true},
	{"a - at a class edge or after a range", "[a-]", "a", ecmaMatches, true},
	{"a - at a class edge or after a range", "[a-]", "", ecmaMatchesNot, true},
	{"a - at a class edge or after a range", "[a-z-]", "a", ecmaMatches, true},
	{"a - at a class edge or after a range", "[a-z-]", "", ecmaMatchesNot, true},
	{"a - at a class edge or after a range", "[-a-z]", "a", ecmaMatches, true},
	{"a - at a class edge or after a range", "[-a-z]", "", ecmaMatchesNot, true},
	{"a - at a class edge or after a range", "[a-z-9]", "a", ecmaMatches, true},
	{"a - at a class edge or after a range", "[a-z-9]", "", ecmaMatchesNot, true},
	{"a - at a class edge or after a range", "[--/]", "-", ecmaMatches, true},
	{"a - at a class edge or after a range", "[--/]", "", ecmaMatchesNot, true},
	{"a class escape in a class", "[\\d]", "0", ecmaMatches, true},
	{"a class escape in a class", "[\\d]", "", ecmaMatchesNot, true},
	{"a class escape in a class", "[\\D]", "a", ecmaMatches, true},
	{"a class escape in a class", "[\\D]", "", ecmaMatchesNot, true},
	{"a class escape in a class", "[\\w]", "a", ecmaMatches, true},
	{"a class escape in a class", "[\\w]", "", ecmaMatchesNot, true},
	{"a class escape in a class", "[\\W]", "-", ecmaMatches, true},
	{"a class escape in a class", "[\\W]", "", ecmaMatchesNot, true},
	{"a class escape in a class", "[^\\d]", "a", ecmaMatches, true},
	{"a class escape in a class", "[^\\d]", "", ecmaMatchesNot, true},
	{"a class escape in a class", "[^\\D]", "0", ecmaMatches, true},
	{"a class escape in a class", "[^\\D]", "", ecmaMatchesNot, true},
	{"a class escape in a class", "[^\\w]", "-", ecmaMatches, true},
	{"a class escape in a class", "[^\\w]", "", ecmaMatchesNot, true},
	{"a class escape in a class", "[\\w-]", "a", ecmaMatches, true},
	{"a class escape in a class", "[\\w-]", "", ecmaMatchesNot, true},
	{"a class escape in a class", "[-\\w]", "a", ecmaMatches, true},
	{"a class escape in a class", "[-\\w]", "", ecmaMatchesNot, true},
	{"a class escape in a class", "[\\w\\-.]", "a", ecmaMatches, true},
	{"a class escape in a class", "[\\w\\-.]", "", ecmaMatchesNot, true},
	{"a class escape in a class", "[\\d\\w]", "a", ecmaMatches, true},
	{"a class escape in a class", "[\\d\\w]", "", ecmaMatchesNot, true},
	{"a class escape", "\\d", "0", ecmaMatches, true},
	{"a class escape", "\\d", "", ecmaMatchesNot, true},
	{"a class escape", "\\D", "a", ecmaMatches, true},
	{"a class escape", "\\D", "", ecmaMatchesNot, true},
	{"a class escape", "\\w", "a", ecmaMatches, true},
	{"a class escape", "\\w", "", ecmaMatchesNot, true},
	{"a class escape", "\\W", "-", ecmaMatches, true},
	{"a class escape", "\\W", "", ecmaMatchesNot, true},
	{"a class escape", "\\d+", "0", ecmaMatches, true},
	{"a class escape", "\\d+", "", ecmaMatchesNot, true},
	{"a class escape", "^\\w+$", "a", ecmaMatches, true},
	{"a class escape", "^\\w+$", "", ecmaMatchesNot, true},
	{"a class escape", "^\\W*$", "", ecmaMatches, true},
	{"a class escape", "^\\W*$", "a", ecmaMatchesNot, true},
	{"a word boundary", "\\b", "a", ecmaMatches, true},
	{"a word boundary", "\\b", "", ecmaMatchesNot, true},
	{"a word boundary", "\\B", "", ecmaMatches, true},
	{"a word boundary", "\\B", "a", ecmaMatchesNot, true},
	{"a word boundary", "^\\b", "a", ecmaMatches, true},
	{"a word boundary", "^\\b", "", ecmaMatchesNot, true},
	{"a word boundary", "\\b$", "a", ecmaMatches, true},
	{"a word boundary", "\\b$", "", ecmaMatchesNot, true},
	{"a word boundary", "a\\b", "a", ecmaMatches, true},
	{"a word boundary", "a\\b", "", ecmaMatchesNot, true},
	{"a word boundary", "\\ba\\b", "a", ecmaMatches, true},
	{"a word boundary", "\\ba\\b", "", ecmaMatchesNot, true},
	{"a word boundary", "\\Ba", "ba", ecmaMatches, true},
	{"a word boundary", "\\Ba", "", ecmaMatchesNot, true},
	{"a word boundary", "a\\B", "ab", ecmaMatches, true},
	{"a word boundary", "a\\B", "", ecmaMatchesNot, true},
	{"a word boundary", "^\\B$", "", ecmaMatches, true},
	{"a word boundary", "^\\B$", "a", ecmaMatchesNot, true},
	{"an anchor", "^", "", ecmaMatches, true},
	{"an anchor", "$", "", ecmaMatches, true},
	{"an anchor", "^$", "", ecmaMatches, true},
	{"an anchor", "^$", "a", ecmaMatchesNot, true},
	{"an anchor", "^a", "a", ecmaMatches, true},
	{"an anchor", "^a", "", ecmaMatchesNot, true},
	{"an anchor", "a$", "a", ecmaMatches, true},
	{"an anchor", "a$", "", ecmaMatchesNot, true},
	{"an anchor", "^a$", "a", ecmaMatches, true},
	{"an anchor", "^a$", "", ecmaMatchesNot, true},
	{"an anchor", "a^", "", ecmaMatchesNot, true},
	{"an anchor", "$a", "", ecmaMatchesNot, true},
	{"an anchor", "^^a", "a", ecmaMatches, true},
	{"an anchor", "^^a", "", ecmaMatchesNot, true},
	{"an anchor", "a$$", "a", ecmaMatches, true},
	{"an anchor", "a$$", "", ecmaMatchesNot, true},
	{"a group", "(a)", "a", ecmaMatches, true},
	{"a group", "(a)", "", ecmaMatchesNot, true},
	{"a group", "(?:a)", "a", ecmaMatches, true},
	{"a group", "(?:a)", "", ecmaMatchesNot, true},
	{"a group", "()", "", ecmaMatches, true},
	{"a group", "(?:)", "", ecmaMatches, true},
	{"a group", "()a", "a", ecmaMatches, true},
	{"a group", "()a", "", ecmaMatchesNot, true},
	{"a group", "(a)(b)", "ab", ecmaMatches, true},
	{"a group", "(a)(b)", "", ecmaMatchesNot, true},
	{"a group", "((a))", "a", ecmaMatches, true},
	{"a group", "((a))", "", ecmaMatchesNot, true},
	{"a group", "(?:(?:a))", "a", ecmaMatches, true},
	{"a group", "(?:(?:a))", "", ecmaMatchesNot, true},
	{"a group", "^(?:ab|cd)+$", "ab", ecmaMatches, true},
	{"a group", "^(?:ab|cd)+$", "", ecmaMatchesNot, true},
	{"an alternation", "ab|cd", "ab", ecmaMatches, true},
	{"an alternation", "ab|cd", "", ecmaMatchesNot, true},
	{"an alternation", "(a|b)", "a", ecmaMatches, true},
	{"an alternation", "(a|b)", "", ecmaMatchesNot, true},
	{"an alternation", "(?:a|b)c", "abc", ecmaMatches, true},
	{"an alternation", "(?:a|b)c", "", ecmaMatchesNot, true},
	{"an alternation", "|", "", ecmaMatches, true},
	{"an alternation", "a|", "", ecmaMatches, true},
	{"an alternation", "|a", "", ecmaMatches, true},
	{"an alternation", "a||b", "", ecmaMatches, true},
	{"an alternation", "(|a)", "", ecmaMatches, true},
	{"an alternation", "(a|)", "", ecmaMatches, true},
	{"an alternation", "^(a|b)$", "a", ecmaMatches, true},
	{"an alternation", "^(a|b)$", "", ecmaMatchesNot, true},
	{"a quantifier", "a*", "", ecmaMatches, true},
	{"a quantifier", "a+", "a", ecmaMatches, true},
	{"a quantifier", "a+", "", ecmaMatchesNot, true},
	{"a quantifier", "a?", "", ecmaMatches, true},
	{"a quantifier", "a{2}", "aa", ecmaMatches, true},
	{"a quantifier", "a{2}", "", ecmaMatchesNot, true},
	{"a quantifier", "a{2,}", "aa", ecmaMatches, true},
	{"a quantifier", "a{2,}", "", ecmaMatchesNot, true},
	{"a quantifier", "a{2,3}", "aa", ecmaMatches, true},
	{"a quantifier", "a{2,3}", "", ecmaMatchesNot, true},
	{"a quantifier", "^a{0}$", "", ecmaMatches, true},
	{"a quantifier", "^a{0}$", "a", ecmaMatchesNot, true},
	{"a quantifier", "^a{0,0}$", "", ecmaMatches, true},
	{"a quantifier", "^a{0,0}$", "a", ecmaMatchesNot, true},
	{"a quantifier", "^a{1,1}$", "a", ecmaMatches, true},
	{"a quantifier", "^a{1,1}$", "", ecmaMatchesNot, true},
	{"a quantifier", "^a{2,3}$", "aa", ecmaMatches, true},
	{"a quantifier", "^a{2,3}$", "", ecmaMatchesNot, true},
	{"a quantifier", "^(?:ab){2}$", "abab", ecmaMatches, true},
	{"a quantifier", "^(?:ab){2}$", "", ecmaMatchesNot, true},
	{"a quantifier", "\u00e9+", "\u00e9", ecmaMatches, true},
	{"a quantifier", "\u00e9+", "", ecmaMatchesNot, true},
	{"a quantifier", "[a-c]{2}", "ab", ecmaMatches, true},
	{"a quantifier", "[a-c]{2}", "", ecmaMatchesNot, true},
	{"a quantifier", "\\d{3}", "123", ecmaMatches, true},
	{"a quantifier", "\\d{3}", "", ecmaMatchesNot, true},
	{"a lazy quantifier", "a*?", "", ecmaMatches, true},
	{"a lazy quantifier", "a+?", "a", ecmaMatches, true},
	{"a lazy quantifier", "a+?", "", ecmaMatchesNot, true},
	{"a lazy quantifier", "a??", "", ecmaMatches, true},
	{"a lazy quantifier", "a{2}?", "aa", ecmaMatches, true},
	{"a lazy quantifier", "a{2}?", "", ecmaMatchesNot, true},
	{"a lazy quantifier", "a{2,}?", "aa", ecmaMatches, true},
	{"a lazy quantifier", "a{2,}?", "", ecmaMatchesNot, true},
	{"a lazy quantifier", "a{2,3}?", "aa", ecmaMatches, true},
	{"a lazy quantifier", "a{2,3}?", "", ecmaMatchesNot, true},
	{"a lazy quantifier", "\\w*?", "", ecmaMatches, true},
	{"a lazy quantifier", "(?:a?)*?b", "b", ecmaMatches, true},
	{"a lazy quantifier", "(?:a?)*?b", "", ecmaMatchesNot, true},
	{"a quantified group", "(a*)*", "", ecmaMatches, true},
	{"a quantified group", "(a*)+b", "b", ecmaMatches, true},
	{"a quantified group", "(a*)+b", "", ecmaMatchesNot, true},
	{"a quantified group", "(?:a|())*b", "b", ecmaMatches, true},
	{"a quantified group", "(?:a|())*b", "", ecmaMatchesNot, true},
	{"a quantified group", "(?:)+", "", ecmaMatches, true},
	{"a quantified group", "(?:)*", "", ecmaMatches, true},
	{"a quantified group", "(?:^)*a", "a", ecmaMatches, true},
	{"a quantified group", "(?:^)*a", "", ecmaMatchesNot, true},
	{"a quantified group", "(?:\\b)+", "a", ecmaMatches, true},
	{"a quantified group", "(?:\\b)+", "", ecmaMatchesNot, true},
	{"a quantified group", "(?:$)?a", "a", ecmaMatches, true},
	{"a quantified group", "(?:$)?a", "", ecmaMatchesNot, true},
	{"a quantified group", "(a{1,2}){1,2}", "a", ecmaMatches, true},
	{"a quantified group", "(a{1,2}){1,2}", "", ecmaMatchesNot, true},
	{"a quantified group", "(?:a+)?", "", ecmaMatches, true},
	{"a count at Go's bound", "a{1000}", "", ecmaMatchesNot, true},
	{"a count at Go's bound", "^a{1000}$", "", ecmaMatchesNot, true},
	{"a count at Go's bound", "^a{0,1000}$", "", ecmaMatches, true},
	{"a count at Go's bound", "^a{0,1000}$", "A", ecmaMatchesNot, true},
	{"a ] or } alone", "a]", "a]", ecmaMatches, true},
	{"a ] or } alone", "a]", "", ecmaMatchesNot, true},
	{"a ] or } alone", "]", "a]", ecmaMatches, true},
	{"a ] or } alone", "]", "", ecmaMatchesNot, true},
	{"a ] or } alone", "a}", "a}", ecmaMatches, true},
	{"a ] or } alone", "a}", "", ecmaMatchesNot, true},
	{"a ] or } alone", "}", "}", ecmaMatches, true},
	{"a ] or } alone", "}", "", ecmaMatchesNot, true},
	{"a ] or } alone", "a{2}}", "aa}", ecmaMatches, true},
	{"a ] or } alone", "a{2}}", "", ecmaMatchesNot, true},
	{"a search, not anchored", "b", "b", ecmaMatches, true},
	{"a search, not anchored", "b", "", ecmaMatchesNot, true},
	{"a search, not anchored", "bc", "abc", ecmaMatches, true},
	{"a search, not anchored", "bc", "", ecmaMatchesNot, true},
	{"a search, not anchored", "^b", "b", ecmaMatches, true},
	{"a search, not anchored", "^b", "", ecmaMatchesNot, true},
	{"a search, not anchored", "c$", "abc", ecmaMatches, true},
	{"a search, not anchored", "c$", "", ecmaMatchesNot, true},
	{"a search, not anchored", "xyz", "xyz", ecmaMatches, true},
	{"a search, not anchored", "xyz", "", ecmaMatchesNot, true},
	{"a lookaround", "(?=a)", "", ecmaMatchesNot, false},
	{"a lookaround", "(?!a)", "", ecmaMatches, false},
	{"a lookaround", "(?<=a)b", "", ecmaMatchesNot, false},
	{"a lookaround", "(?<!a)b", "", ecmaMatchesNot, false},
	{"a backreference", "(a)\\1", "", ecmaMatchesNot, false},
	{"a backreference", "\\1", "", ecmaMatchesNot, false},
	{"a backreference", "(?<n>a)\\k<n>", "", ecmaMatchesNot, false},
	{"a backreference", "\\k", "", ecmaMatchesNot, false},
	{"a named group", "(?<n>a)", "a", ecmaMatches, false},
	{"a named group", "(?P<n>a)", "", ecmaRefuses, false},
	{"\\s or \\S", "\\s", "\x0b", ecmaMatches, false},
	{"\\s or \\S", "\\S", "\x0b", ecmaMatchesNot, false},
	{"\\s or \\S", "[\\s]", "\x0b", ecmaMatches, false},
	{"\\s or \\S", "[^\\S]", "\x0b", ecmaMatches, false},
	{"a dot", ".", "\x0d", ecmaMatchesNot, false},
	{"a dot", "a.c", "a", ecmaMatchesNot, false},
	{"a dot", ".*", "a", ecmaMatches, false},
	{"an escape of Go's alone", "\\A", "", ecmaMatchesNot, false},
	{"an escape of Go's alone", "\\z", "", ecmaMatchesNot, false},
	{"an escape of Go's alone", "\\Z", "", ecmaMatchesNot, false},
	{"an escape of Go's alone", "\\p{L}", "a", ecmaMatchesNot, false},
	{"an escape of Go's alone", "\\P{L}", "0", ecmaMatchesNot, false},
	{"an escape of Go's alone", "\\pL", "a", ecmaMatchesNot, false},
	{"an escape of Go's alone", "\\Q.\\E", ".", ecmaMatchesNot, false},
	{"an escape of Go's alone", "\\a", "a", ecmaMatches, false},
	{"an escape of Go's alone", "\\e", "", ecmaMatchesNot, false},
	{"an escape of Go's alone", "\\h", "", ecmaMatchesNot, false},
	{"an escape of Go's alone", "\\R", "", ecmaMatchesNot, false},
	{"a flag", "(?i)a", "", ecmaRefuses, false},
	{"a flag", "(?s).", "", ecmaRefuses, false},
	{"a flag", "(?m)^a", "", ecmaRefuses, false},
	{"a flag", "(?i:a)", "a", ecmaMatches, false},
	{"a control letter, NUL or octal escape", "\\cJ", "", ecmaMatchesNot, false},
	{"a control letter, NUL or octal escape", "\\c", "", ecmaMatchesNot, false},
	{"a control letter, NUL or octal escape", "\\0", "a", ecmaMatchesNot, false},
	{"a control letter, NUL or octal escape", "\\01", "a", ecmaMatchesNot, false},
	{"a control letter, NUL or octal escape", "\\012", "a", ecmaMatchesNot, false},
	{"a control letter, NUL or octal escape", "\\7", "", ecmaMatchesNot, false},
	{"a Unicode escape", "\\u0041", "", ecmaMatchesNot, false},
	{"a Unicode escape", "\\u{41}", "", ecmaMatchesNot, false},
	{"a Unicode escape", "\\uD83D\\uDE00", "", ecmaMatchesNot, false},
	{"a hex escape not of two digits", "\\x4", "", ecmaMatchesNot, false},
	{"a hex escape not of two digits", "\\x", "", ecmaMatchesNot, false},
	{"a hex escape not of two digits", "\\xg1", "", ecmaMatchesNot, false},
	{"a hex escape not of two digits", "\\x{41}", "A", ecmaMatchesNot, false},
	{"a hex escape not of two digits", "[\\x4]", "", ecmaMatchesNot, false},
	{"an escape of a letter, a space or past ASCII", "\\X41", "", ecmaMatchesNot, false},
	{"an escape of a letter, a space or past ASCII", "\\U00000041", "", ecmaMatchesNot, false},
	{"an escape of a letter, a space or past ASCII", "\\g", "", ecmaMatchesNot, false},
	{"an escape of a letter, a space or past ASCII", "\\N", "", ecmaMatchesNot, false},
	{"an escape of a letter, a space or past ASCII", "\\\u00e9", "", ecmaMatchesNot, false},
	{"an escape of a letter, a space or past ASCII", "\\ ", "a", ecmaMatchesNot, false},
	{"an empty class", "[]", "", ecmaMatchesNot, false},
	{"an empty class", "[^]", "", ecmaMatchesNot, false},
	{"an empty class", "[]a]", "a", ecmaMatchesNot, false},
	{"an empty class", "[^]a]", "A", ecmaMatchesNot, false},
	{"\\b or \\B in a class", "[\\b]", "", ecmaMatchesNot, false},
	{"\\b or \\B in a class", "[\\B]", "", ecmaMatchesNot, false},
	{"a [ in a class", "[[:alpha:]]", "a", ecmaMatchesNot, false},
	{"a [ in a class", "[[]", "a", ecmaMatchesNot, false},
	{"a [ in a class", "[a[]", "a", ecmaMatches, false},
	{"a class escape at a range's end", "[\\d-z]", "a", ecmaMatchesNot, false},
	{"a class escape at a range's end", "[a-\\d]", "", ecmaMatchesNot, false},
	{"a class escape at a range's end", "[\\w-.]", "a", ecmaMatches, false},
	{"a class escape at a range's end", "[.-\\w]", "", ecmaMatchesNot, false},
	{"a range out of order", "[z-a]", "a", ecmaRefuses, false},
	{"a range out of order", "[\\x5a-\\x41]", "a", ecmaRefuses, false},
	{"a { that opens no count", "a{01}", "a", ecmaMatches, false},
	{"a { that opens no count", "a{00}", "", ecmaMatches, false},
	{"a { that opens no count", "a{1,02}", "a", ecmaMatches, false},
	{"a { that opens no count", "a{,3}", "a", ecmaMatchesNot, false},
	{"a { that opens no count", "a{", "a", ecmaMatchesNot, false},
	{"a { that opens no count", "a{1", "a", ecmaMatchesNot, false},
	{"a { that opens no count", "a{1,", "a", ecmaMatchesNot, false},
	{"a { that opens no count", "a{a}", "a", ecmaMatchesNot, false},
	{"a { that opens no count", "a{ 1}", "a", ecmaMatchesNot, false},
	{"a { that opens no count", "{", "a", ecmaMatchesNot, false},
	{"a { that opens no count", "{1}", "a", ecmaRefuses, false},
	{"a count Go's regexp refuses", "a{1001}", "", ecmaMatchesNot, false},
	{"a count Go's regexp refuses", "a{2,1}", "a", ecmaRefuses, false},
	{"a count Go's regexp refuses", "a{99999}", "", ecmaMatchesNot, false},
	{"a count Go's regexp refuses", "(a{1000}){1000}", "", ecmaMatchesNot, false},
	{"a count Go's regexp refuses", strings.Repeat("(", 1001) + "a" + strings.Repeat(")", 1001), "", ecmaMatchesNot, false},
	{"a quantifier with nothing to repeat", "*a", "a", ecmaRefuses, false},
	{"a quantifier with nothing to repeat", "+a", "a", ecmaRefuses, false},
	{"a quantifier with nothing to repeat", "?a", "a", ecmaRefuses, false},
	{"a quantifier with nothing to repeat", "a|*b", "a", ecmaRefuses, false},
	{"a quantifier with nothing to repeat", "(*a)", "a", ecmaRefuses, false},
	{"a quantifier with nothing to repeat", "^*", "", ecmaRefuses, false},
	{"a quantifier with nothing to repeat", "$+", "", ecmaRefuses, false},
	{"a quantifier with nothing to repeat", "\\b+", "", ecmaRefuses, false},
	{"a quantifier with nothing to repeat", "\\B*", "", ecmaRefuses, false},
	{"a quantifier with nothing to repeat", "^?a", "", ecmaRefuses, false},
	{"a quantifier with nothing to repeat", "x{2}{3}", "a", ecmaRefuses, false},
	{"a quantifier on a quantifier", "a**", "a", ecmaRefuses, false},
	{"a quantifier on a quantifier", "a*+", "a", ecmaRefuses, false},
	{"a quantifier on a quantifier", "a+*", "a", ecmaRefuses, false},
	{"a quantifier on a quantifier", "a???", "a", ecmaRefuses, false},
	{"a quantifier on a quantifier", "a{2}*", "a", ecmaRefuses, false},
	{"a quantifier on a quantifier", "a?+", "a", ecmaRefuses, false},
	{"an unbalanced group", "(a", "a", ecmaRefuses, false},
	{"an unbalanced group", "a)", "a", ecmaRefuses, false},
	{"an unbalanced group", ")", "a", ecmaRefuses, false},
	{"an unbalanced group", "((a)", "a", ecmaRefuses, false},
	{"an unbalanced group", "(?", "a", ecmaRefuses, false},
	{"an unbalanced group", "(?a)", "a", ecmaRefuses, false},
	{"an unbalanced group", "(?#c)", "a", ecmaRefuses, false},
	{"an unclosed class", "[a", "a", ecmaRefuses, false},
	{"an unclosed class", "[", "a", ecmaRefuses, false},
	{"an unclosed class", "[\\", "a", ecmaRefuses, false},
	{"an unclosed class", "[a-", "a", ecmaRefuses, false},
	{"an unclosed class", "[^", "a", ecmaRefuses, false},
	{"an unclosed class", "[a\\", "a", ecmaRefuses, false},
	{"a trailing backslash", "\\", "a", ecmaRefuses, false},
	{"a trailing backslash", "a\\", "a", ecmaRefuses, false},
	{"a character past the BMP", "\U0001f600", "a", ecmaMatchesNot, false},
	{"a character past the BMP", "a\U0001f600?b", "ab", ecmaMatchesNot, false},
	{"a character past the BMP", "[\U0001f600]", "a", ecmaMatchesNot, false},
	{"a character past the BMP", "^\U0001f600$", "a", ecmaMatchesNot, false},
	{"a text past the BMP", "^[^a]{2}$", "\U0001f600", ecmaMatches, false},
	{"a text past the BMP", "^[^a]$", "\U0001f600", ecmaMatchesNot, false},
	{"a text past the BMP", "^\\W\\W$", "\U0001f600", ecmaMatches, false},
	{"a text past the BMP", "a", "a\U0001f600", ecmaMatches, false},
	{"a text past the BMP", "^a", "\U0001f600a", ecmaMatchesNot, false},
}

// TestConstraintsAdmit_ReadsAPatternAsECMA262Does holds ir's answer to
// ECMA-262's for each row of patternRows: yes on a match and no on none where
// ir reads the pattern, and unknown where it does not, whatever ECMA-262
// answers.
func TestConstraintsAdmit_ReadsAPatternAsECMA262Does(t *testing.T) {
	t.Parallel()
	for _, row := range patternRows {
		want := ir.MatchUnknown
		if row.read {
			require.NotEqual(t, ecmaRefuses, row.ecma, "a pattern ECMA-262 refuses is read: %q", row.pattern)
			want = map[ecmaAnswer]ir.MatchResult{ecmaMatches: ir.MatchValid, ecmaMatchesNot: ir.MatchInvalid}[row.ecma]
		}
		got := ir.CheckConstraints(&ir.Constraints{Pattern: row.pattern}, textValue(row.text))
		assert.Equal(t, want, got, "%s: %q against %q", row.construct, row.pattern, row.text)
	}
}

// TestConstraintsAdmit_AnswersUnknownForTextOrAPatternNotUTF8 pins a text or a
// pattern that is no UTF-8, which ECMA-262's code units do not spell, as
// unknown.
func TestConstraintsAdmit_AnswersUnknownForTextOrAPatternNotUTF8(t *testing.T) {
	t.Parallel()
	assert.Equal(t, ir.MatchUnknown, ir.CheckConstraints(&ir.Constraints{Pattern: "^a"}, textValue("a\xff")), "a text")
	assert.Equal(t, ir.MatchUnknown, ir.CheckConstraints(&ir.Constraints{Pattern: "^a\xff"}, textValue("a")), "a pattern")
}

// TestConstraintsAdmit_AnswersUnknownForBytesBesideAPattern pins bytes beside
// a pattern, which bounds bytes as it does text but which ir does not read
// against octets, as unknown, and as no where a length refuses them anyway.
func TestConstraintsAdmit_AnswersUnknownForBytesBesideAPattern(t *testing.T) {
	t.Parallel()
	octets := ir.Value{Kind: ir.ValueBytes, Bytes: []byte("b")}
	assert.Equal(t, ir.MatchUnknown, ir.CheckConstraints(&ir.Constraints{Pattern: "^a"}, octets), "a pattern alone")
	assert.Equal(t, ir.MatchInvalid, ir.CheckConstraints(&ir.Constraints{Pattern: "^a", MaxLength: new(int64(0))}, octets),
		"a length refusing them")
}

// patternedTypes holds a pattern ^a at each place a value admission reader
// reads one: an alias's bounds, an enum's, a union's and a property's.
func patternedTypes() ir.TypeRegistry {
	startsWithA := &ir.Constraints{Pattern: "^a"}
	return admissionTypes(
		aliasOf("type/alias", primitiveRef(ir.PrimitiveString), startsWithA),
		&ir.Enum{ID: "type/enum", ValueType: ir.PrimitiveString, Constraints: startsWithA,
			Members: []ir.EnumMember{{Value: textValue("ab")}, {Value: textValue("b")}}},
		&ir.Union{ID: "type/union", Closed: true, Constraints: startsWithA,
			Variants: []ir.Variant{{Type: primitiveRef(ir.PrimitiveString)}}},
		&ir.Model{ID: "type/model", Properties: []ir.Property{{ID: "property/type/model/p", WireName: "p",
			Type: primitiveRef(ir.PrimitiveString), Constraints: startsWithA}}},
	)
}

// TestValueAdmissionReader_JudgesAPatternWhereverItIsWritten pins a pattern
// on an alias, an enum, a union, a property and a position judging a text: yes
// where it matches and no where not, an enum's listed member included.
func TestValueAdmissionReader_JudgesAPatternWhereverItIsWritten(t *testing.T) {
	t.Parallel()
	reader := readerOver(patternedTypes(), nil)
	for _, tc := range []struct {
		name  string
		ref   ir.TypeRef
		own   *ir.Constraints
		value ir.Value
		want  ir.MatchResult
	}{
		{"an alias, matched", refTo("type/alias"), nil, textValue("ab"), ir.MatchValid},
		{"an alias, unmatched", refTo("type/alias"), nil, textValue("b"), ir.MatchInvalid},
		{"an enum, a member matched", refTo("type/enum"), nil, textValue("ab"), ir.MatchValid},
		{"an enum, a member unmatched", refTo("type/enum"), nil, textValue("b"), ir.MatchInvalid},
		{"a union, matched", refTo("type/union"), nil, textValue("ab"), ir.MatchValid},
		{"a union, unmatched", refTo("type/union"), nil, textValue("b"), ir.MatchInvalid},
		{"a property, matched", refTo("type/model"), nil, objectOf("p", textValue("ab")), ir.MatchValid},
		{"a property, unmatched", refTo("type/model"), nil, objectOf("p", textValue("b")), ir.MatchInvalid},
		{"a position, matched", primitiveRef(ir.PrimitiveString), &ir.Constraints{Pattern: "^a"}, textValue("ab"), ir.MatchValid},
		{"a position, unmatched", primitiveRef(ir.PrimitiveString), &ir.Constraints{Pattern: "^a"}, textValue("b"), ir.MatchInvalid},
		{"a position, matched past a length it breaks", primitiveRef(ir.PrimitiveString),
			&ir.Constraints{Pattern: "^a", MaxLength: new(int64(1))}, textValue("ab"), ir.MatchInvalid},
		{"a position, an unread pattern beside a length it breaks", primitiveRef(ir.PrimitiveString),
			&ir.Constraints{Pattern: "^(?=a)", MaxLength: new(int64(1))}, textValue("ab"), ir.MatchInvalid},
	} {
		assert.Equal(t, tc.want, admitsAt(reader, tc.ref, tc.own, tc.value), "%s", tc.name)
	}
}

// TestValueAdmissionReader_ChargesPatternMatchWorkSymmetrically pins that
// Admits charges pattern match work identically on cache misses, cache hits,
// and Fresh readers (no memo-across-charged-walks asymmetry), leaves
// PatternCache.BudgetLeft untouched when judgments run short, and spends
// compile budget once per distinct pattern across related readers.
func TestValueAdmissionReader_ChargesPatternMatchWorkSymmetrically(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		ref         ir.TypeRef
		own         *ir.Constraints
		value       ir.Value
		patternCut  int
		wantSpent   int
		compileCost int
	}{
		{"an alias", refTo("type/alias"), nil, textValue("ab"), 1, 2, 2},
		{"an enum", refTo("type/enum"), nil, textValue("ab"), 1, 2, 2},
		{"a union", refTo("type/union"), nil, textValue("ab"), 1, 3, 2},
		{"a property", refTo("type/model"), nil, objectOf("p", textValue("ab")), 4, 5, 2},
		{"a position", primitiveRef(ir.PrimitiveString), &ir.Constraints{Pattern: "^a"}, textValue("ab"), 1, 2, 2},
		{"a position, outside the subset", primitiveRef(ir.PrimitiveString), &ir.Constraints{Pattern: "^(?=a)"}, textValue("ab"), 1, 2, 1},
		{"a position, 4 KB unsupported pattern", primitiveRef(ir.PrimitiveString),
			&ir.Constraints{Pattern: strings.Repeat("a", 4094) + "(?"}, textValue("ab"), 1, 257, 1},
	} {
		cache := ir.NewPatternCache(1000)
		reader := ir.NewValueChecker(patternedTypes().Lookup, nil, nil, cache)
		admission, spent, ok := reader.Check(tc.ref, tc.own, tc.value, tc.patternCut)
		assert.Equal(t, []any{ir.MatchUnknown, tc.patternCut, false}, []any{admission, spent, ok}, "%s: cut at pattern", tc.name)
		assert.Equal(t, 1000, cache.BudgetLeft(), "%s: short judgments at pattern leave compile budget untouched", tc.name)

		if tc.wantSpent-1 > tc.patternCut {
			admission, spent, ok = reader.Check(tc.ref, tc.own, tc.value, tc.wantSpent-1)
			assert.Equal(t, []any{ir.MatchUnknown, tc.wantSpent - 1, false}, []any{admission, spent, ok}, "%s: one short", tc.name)
		}

		_, spent, ok = reader.Check(tc.ref, tc.own, tc.value, tc.wantSpent)
		assert.Equal(t, []any{tc.wantSpent, true}, []any{spent, ok}, "%s: first call", tc.name)
		assert.Equal(t, 1000-tc.compileCost, cache.BudgetLeft(), "%s: compile budget spent once", tc.name)

		if tc.wantSpent-1 > tc.patternCut {
			_, warmShort, warmShortOK := reader.Check(tc.ref, tc.own, tc.value, tc.wantSpent-1)
			assert.Equal(t, []any{tc.wantSpent - 1, false}, []any{warmShort, warmShortOK}, "%s: warm one short", tc.name)
		}
		_, warm, warmOK := reader.Check(tc.ref, tc.own, tc.value, tc.wantSpent)
		_, fresh, freshOK := reader.ResetModels().Check(tc.ref, tc.own, tc.value, tc.wantSpent)
		assert.Equal(t, []any{tc.wantSpent, true}, []any{warm, warmOK}, "%s: warm call spends identically", tc.name)
		assert.Equal(t, []any{tc.wantSpent, true}, []any{fresh, freshOK}, "%s: fresh call spends identically", tc.name)
		assert.Equal(t, 1000-tc.compileCost, cache.BudgetLeft(), "%s: warm/fresh do not recompile", tc.name)
	}

	// Shared cache order invariance: calling B before A must not alter A's spend.
	longPattern := "^a{999}$"
	types := admissionTypes(
		&ir.Scalar{ID: "type/big", Base: new(primitiveRef(ir.PrimitiveString)), Constraints: &ir.Constraints{Pattern: longPattern}},
	)
	cacheAB := ir.NewPatternCache(ir.DefaultPatternCompileBudget)
	readerAB := ir.NewValueChecker(types.Lookup, nil, nil, cacheAB)
	ansA1, spentA1, okA1 := readerAB.Check(refTo("type/big"), nil, textValue("bbbbbbbbbb"), 500)
	ansB1, spentB1, okB1 := readerAB.Check(refTo("type/big"), nil, textValue("bbbbbbbbbb"), 500)
	assert.Equal(t, []any{ir.MatchUnknown, 500, false}, []any{ansA1, spentA1, okA1}, "match work bounded on first call")
	assert.Equal(t, []any{ir.MatchUnknown, 500, false}, []any{ansB1, spentB1, okB1}, "match work bounded on cached call too")

	ansPass, spentPass, okPass := readerAB.Check(refTo("type/big"), nil, textValue("bbbbbbbbbb"), 1000)
	ansWarm, spentWarm, okWarm := readerAB.Check(refTo("type/big"), nil, textValue("bbbbbbbbbb"), 1000)
	assert.Equal(t, []any{ir.MatchInvalid, true}, []any{ansPass, okPass}, "sufficient budget succeeds")
	assert.Equal(t, []any{ansPass, spentPass, okPass}, []any{ansWarm, spentWarm, okWarm}, "cached match charges exact same work")
	assert.Greater(t, spentPass, 500, "match work scales with pattern size times text length")
}

// TestValueAdmissionReader_ReadsAPatternAsASearch pins a pattern as a search
// for a match anywhere in the text, as ECMA-262's RegExp test makes, not one
// the whole text must match.
func TestValueAdmissionReader_ReadsAPatternAsASearch(t *testing.T) {
	t.Parallel()
	reader := readerOver(admissionTypes(), nil)
	for _, tc := range []struct {
		pattern, text string
		want          ir.MatchResult
	}{
		{"b", "abc", ir.MatchValid},
		{"^b", "abc", ir.MatchInvalid},
		{"b$", "abc", ir.MatchInvalid},
		{"[0-9]+", "v12", ir.MatchValid},
		{"^[0-9]+$", "v12", ir.MatchInvalid},
	} {
		got := admitsAt(reader, primitiveRef(ir.PrimitiveString), &ir.Constraints{Pattern: tc.pattern}, textValue(tc.text))
		assert.Equal(t, tc.want, got, "%q against %q", tc.pattern, tc.text)
	}
}

// TestConstraintsAdmit_AnswersUnknownPastTheWorkBound pins exact N vs N+1
// boundaries on pattern byte length (4096 vs 4097), compiled expanded size
// (16384 vs 16385, with counted optional repetitions weighing at least 2 per
// repeat), and per-match work (size * (len(text)+1) <= 1<<20).
func TestConstraintsAdmit_AnswersUnknownPastTheWorkBound(t *testing.T) {
	t.Parallel()
	// Exact maxPatternWork boundary for size 1 ("a"): 1<<20 - 1 vs 1<<20 bytes.
	holdsA := &ir.Constraints{Pattern: "a"}
	within := strings.Repeat("b", 1<<20-2) + "a"
	assert.Equal(t, ir.MatchValid, ir.CheckConstraints(holdsA, textValue(within)), "maxPatternWork at bound (size 1)")
	assert.Equal(t, ir.MatchUnknown, ir.CheckConstraints(holdsA, textValue("b"+within)), "maxPatternWork one past bound (size 1)")

	// Exact maxPatternWork boundary for size 1006 ("a{1000}"): 1041 vs 1042 bytes.
	thousand := "a{1000}" // 1 + 6 + 999 = 1006
	assert.Equal(t, ir.MatchInvalid, ir.CheckConstraints(&ir.Constraints{Pattern: thousand}, textValue(strings.Repeat("b", 1041))),
		"maxPatternWork at bound (size 1006, 1006*1042 <= 1<<20)")
	assert.Equal(t, ir.MatchUnknown, ir.CheckConstraints(&ir.Constraints{Pattern: thousand}, textValue(strings.Repeat("b", 1042))),
		"maxPatternWork one past bound (size 1006, 1006*1043 > 1<<20)")

	// Exact maxPatternBytes boundary: 4096 vs 4097 bytes (against empty text so 4096*1 <= 1<<20).
	bytes4096 := strings.Repeat("a", 4096)
	bytes4097 := strings.Repeat("a", 4097)
	assert.Equal(t, ir.MatchInvalid, ir.CheckConstraints(&ir.Constraints{Pattern: bytes4096}, textValue("")), "maxPatternBytes at 4096")
	assert.Equal(t, ir.MatchUnknown, ir.CheckConstraints(&ir.Constraints{Pattern: bytes4097}, textValue("")), "maxPatternBytes at 4097")

	// Exact maxPatternCompileSize boundary (16384 vs 16385) for fixed counts:
	// 16 * 1006 = 16096, plus 288 literals = 16384 (byte len 400 <= 4096).
	compile16384 := strings.Repeat(thousand, 16) + strings.Repeat("b", 288)
	compile16385 := strings.Repeat(thousand, 16) + strings.Repeat("b", 289)
	assert.Equal(t, ir.MatchInvalid, ir.CheckConstraints(&ir.Constraints{Pattern: compile16384}, textValue("")), "maxPatternCompileSize at 16384")
	assert.Equal(t, ir.MatchUnknown, ir.CheckConstraints(&ir.Constraints{Pattern: compile16385}, textValue("")), "maxPatternCompileSize at 16385")

	// Counted optional repetitions {0,1000}: 1 + 8 + 999*2 = 2007 each.
	// 8 * 2007 = 16056, plus 328 literals = 16384 vs 329 = 16385.
	optional := "a{0,1000}"
	opt16384 := strings.Repeat(optional, 8) + strings.Repeat("b", 328)
	opt16385 := strings.Repeat(optional, 8) + strings.Repeat("b", 329)
	assert.Equal(t, ir.MatchInvalid, ir.CheckConstraints(&ir.Constraints{Pattern: opt16384}, textValue("")), "optional count at 16384")
	assert.Equal(t, ir.MatchUnknown, ir.CheckConstraints(&ir.Constraints{Pattern: opt16385}, textValue("")), "optional count at 16385")
	assert.Equal(t, ir.MatchUnknown, ir.CheckConstraints(&ir.Constraints{Pattern: strings.Repeat(optional, 900)}, textValue("")),
		"pathological 900x a{0,1000} rejected unread")
}

// TestPatternCache_MatchesCachesAndBoundsCompileBudget pins PatternCache's
// caching, lazy scanned-pattern reuse, pre-compile work check, compile-budget
// enforcement, ReserveBudget order independence, and nil/zero safety.
func TestPatternCache_MatchesCachesAndBoundsCompileBudget(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 0, (*ir.PatternCache)(nil).BudgetLeft())
	assert.Equal(t, ir.MatchUnknown, (*ir.PatternCache)(nil).Match("^a", "a"))
	(*ir.PatternCache)(nil).ReserveBudget([]string{"^a"})
	assert.Equal(t, 0, (&ir.PatternCache{}).BudgetLeft())
	assert.Equal(t, ir.MatchUnknown, (&ir.PatternCache{}).Match("^a", "a"))
	assert.Equal(t, 0, ir.NewPatternCache(-5).BudgetLeft())
	assert.Equal(t, ir.DefaultPatternCompileBudget, ir.NewPatternCache(ir.DefaultPatternCompileBudget).BudgetLeft())

	// Pre-compile maxPatternWork check caches the scanned size without spending compile budget.
	cache := ir.NewPatternCache(2000)
	longText := strings.Repeat("b", 1042)
	assert.Equal(t, ir.MatchUnknown, cache.Match("a{1000}", longText), "exceeds maxPatternWork before compile")
	assert.Equal(t, 2000, cache.BudgetLeft(), "work-rejected pattern does not spend compile budget")
	assert.Equal(t, ir.MatchUnknown, cache.Match("a{1000}", longText), "repeated work-rejected lookup hits scanned cache")
	assert.Equal(t, 2000, cache.BudgetLeft(), "repeated work-rejected lookup still spends no compile budget")

	// Short judgments on a scanned pattern leave compile budget untouched.
	reader := ir.NewValueChecker(nil, nil, nil, cache)
	ans, spent, ok := reader.CheckConstraintsWithin(&ir.Constraints{Pattern: "a{1000}"}, textValue("b"), 1)
	assert.Equal(t, []any{ir.MatchUnknown, 1, false}, []any{ans, spent, ok})
	assert.Equal(t, 2000, cache.BudgetLeft(), "short judgments on scanned pattern leave compile budget untouched")

	// Short text compiles from the scanned entry and caches the compiled matcher.
	assert.Equal(t, ir.MatchInvalid, cache.Match("a{1000}", "b"), "shorter text compiles and matches")
	assert.Equal(t, 2000-1006, cache.BudgetLeft(), "compile spends expanded size once")
	assert.Equal(t, ir.MatchInvalid, cache.Match("a{1000}", "c"), "cached pattern reuses compiled matcher")
	assert.Equal(t, 2000-1006, cache.BudgetLeft(), "cached lookup spends nothing")
	assert.Equal(t, ir.MatchUnknown, cache.Match("a{1000}", longText), "cached pattern still enforces maxPatternWork")

	// Scanned pattern when remaining compile budget is smaller than its size answers unknown.
	tight := ir.NewPatternCache(100)
	assert.Equal(t, ir.MatchUnknown, tight.Match("a{1000}", longText), "scans without compiling")
	assert.Equal(t, ir.MatchUnknown, tight.Match("a{1000}", "b"), "scanned pattern refused when compile budget is smaller")
	assert.Equal(t, 100, tight.BudgetLeft())

	// Empty pattern costs 1, matches BMP text, and is bounded on huge text.
	small := ir.NewPatternCache(3)
	assert.Equal(t, ir.MatchValid, small.Match("", "abc"))
	assert.Equal(t, 2, small.BudgetLeft())
	assert.Equal(t, ir.MatchValid, small.Match("^a", "ab"))
	assert.Equal(t, 0, small.BudgetLeft())
	assert.Equal(t, ir.MatchValid, small.Match("^a", "ax"), "already cached patterns still match at zero budget")
	assert.Equal(t, ir.MatchUnknown, small.Match("^b", "b"), "new pattern refused when compile budget is exhausted")
	assert.Equal(t, ir.MatchUnknown, small.Match("^(?=b)", "b"), "unsupported pattern also stops at zero budget")

	// ReserveBudget: no-op when distinct patterns fit at maxPatternCompileSize, and
	// canonical sorted order when they do not.
	big := ir.NewPatternCache(ir.DefaultPatternCompileBudget)
	dups := make([]string, 20)
	for i := range dups {
		dups[i] = "^a"
	}
	big.ReserveBudget(dups)
	assert.Equal(t, ir.DefaultPatternCompileBudget, big.BudgetLeft(), "1 distinct pattern stays lazy")

	forward := []string{strings.Repeat("x", 4097), "^(?=u)", "^a{1000}$", "^b{1000}$", "^c{1000}$", "^z"}
	reversed := []string{"^z", "^c{1000}$", "^b{1000}$", "^a{1000}$", "^(?=u)", strings.Repeat("x", 4097)}
	cacheFwd, cacheRev := ir.NewPatternCache(2020), ir.NewPatternCache(2020)
	assert.Equal(t, ir.MatchValid, cacheFwd.Match("^z", "z"), "pre-warmed before ReserveBudget is kept")
	assert.Equal(t, ir.MatchValid, cacheRev.Match("^z", "z"))
	cacheFwd.ReserveBudget(forward)
	cacheRev.ReserveBudget(reversed)
	assert.Equal(t, cacheFwd.BudgetLeft(), cacheRev.BudgetLeft(), "ReserveBudget spends identically regardless of input order")
	for _, pattern := range []string{"^a{1000}$", "^b{1000}$", "^c{1000}$", "^(?=u)", "^z"} {
		assert.Equal(t, cacheFwd.Match(pattern, "z"), cacheRev.Match(pattern, "z"), "ReserveBudget answer matches for %s", pattern)
	}
	assert.Equal(t, ir.MatchInvalid, cacheFwd.Match("^a{1000}$", "z"), "reserved pattern compiles lazily on match")
	assert.Equal(t, ir.MatchUnknown, cacheFwd.Match("^c{1000}$", "z"), "over-budget pattern denied deterministically")

	// CheckConstraintsWithin handles nil reader, limit <= 0, and judgment exhaustion cleanly.
	var nilReader *ir.ValueChecker
	ans, spent, ok = nilReader.CheckConstraintsWithin(&ir.Constraints{Pattern: "^a"}, textValue("a"), 0)
	assert.Equal(t, []any{ir.MatchUnknown, 0, false}, []any{ans, spent, ok})
	ans, spent, ok = nilReader.CheckConstraintsWithin(&ir.Constraints{Pattern: "^a"}, textValue("a"), 5)
	assert.Equal(t, []any{ir.MatchValid, 1, true}, []any{ans, spent, ok})
	ans, spent, ok = reader.CheckConstraintsWithin(&ir.Constraints{Pattern: "^a"}, textValue("a"), 10)
	assert.Equal(t, []any{ir.MatchValid, 1, true}, []any{ans, spent, ok})

	// Repeated over-budget judgment calls on one Admits call never underflow judgmentsLeft.
	twoPatterns := ir.NewValueChecker(nil, nil, nil, ir.NewPatternCache(ir.DefaultPatternCompileBudget))
	ans, spent, ok = twoPatterns.CheckConstraintsWithin(&ir.Constraints{Pattern: "a{1000}"}, textValue("bbbbbbbbbb"), 1)
	assert.Equal(t, []any{ir.MatchUnknown, 1, false}, []any{ans, spent, ok})
}

// TestPatternCache_ChargesWorkBeforeMultilingualAndSkipsScanAtZeroBudget pins
// that oversized patterns charge one judgment before scanning text, non-BMP
// texts charge match judgments without consuming compile budget, exhausted
// compile budget short-circuits uncached patterns in O(1) without scanning,
// over-budget supported patterns cache their scanned size, and single-pass
// basicMultilingual distinguishes valid U+FFFD from invalid UTF-8.
func TestPatternCache_ChargesWorkBeforeMultilingualAndSkipsScanAtZeroBudget(t *testing.T) {
	t.Parallel()
	// Oversized pattern (>4096 bytes) against huge text spends 1 judgment in O(1).
	cache := ir.NewPatternCache(1000)
	reader := ir.NewValueChecker(nil, nil, nil, cache)
	oversized := strings.Repeat("a", 4097)
	hugeText := strings.Repeat("b", 2<<20) + "\U0001f600"
	admission, spent, ok := reader.CheckConstraintsWithin(&ir.Constraints{Pattern: oversized}, textValue(hugeText), 1)
	assert.Equal(t, []any{ir.MatchUnknown, 1, true}, []any{admission, spent, ok}, "oversized pattern spends 1 judgment")
	assert.Equal(t, 1000, cache.BudgetLeft(), "oversized pattern spends no compile budget")

	// Size-1 pattern against non-BMP text charges match judgments and does not
	// spend compile budget on either cache miss or scanned cache hit.
	nonBMP := strings.Repeat("b", 1600) + "\U0001f600"
	wantJudgments := (len(nonBMP) + 1 + 15) / 16
	admission, spent, ok = reader.CheckConstraintsWithin(&ir.Constraints{Pattern: "a"}, textValue(nonBMP), wantJudgments-1)
	assert.Equal(t, []any{ir.MatchUnknown, wantJudgments - 1, false}, []any{admission, spent, ok}, "non-BMP text stops when judgments run short")
	assert.Equal(t, 1000, cache.BudgetLeft(), "short non-BMP check spends no compile budget")

	admission, spent, ok = reader.CheckConstraintsWithin(&ir.Constraints{Pattern: "a"}, textValue(nonBMP), wantJudgments)
	assert.Equal(t, []any{ir.MatchUnknown, wantJudgments, true}, []any{admission, spent, ok}, "non-BMP text charges match judgments on miss")
	assert.Equal(t, 1000, cache.BudgetLeft(), "non-BMP miss spends no compile budget")

	admission, spent, ok = reader.CheckConstraintsWithin(&ir.Constraints{Pattern: "a"}, textValue(nonBMP), wantJudgments)
	assert.Equal(t, []any{ir.MatchUnknown, wantJudgments, true}, []any{admission, spent, ok}, "non-BMP text charges match judgments on scanned hit")
	assert.Equal(t, 1000, cache.BudgetLeft(), "non-BMP scanned hit spends no compile budget")

	// Once compiled on BMP text, a compiled matcher still rejects non-BMP text
	// after charging match judgments.
	admission, _, ok = reader.CheckConstraintsWithin(&ir.Constraints{Pattern: "a"}, textValue("a"), 10)
	assert.Equal(t, []any{ir.MatchValid, true}, []any{admission, ok})
	assert.Equal(t, 999, cache.BudgetLeft())
	admission, spent, ok = reader.CheckConstraintsWithin(&ir.Constraints{Pattern: "a"}, textValue(nonBMP), wantJudgments)
	assert.Equal(t, []any{ir.MatchUnknown, wantJudgments, true}, []any{admission, spent, ok}, "compiled hit rejects non-BMP after charging")

	// Uncached 4 KB unsupported pattern charges proportional scan work when
	// budget > 0, caches patternUnsupported, and skips scan in O(1) at budget == 0.
	bigUnsupported := strings.Repeat("a", 4094) + "(?"
	wantScanCharge := (len(bigUnsupported) + 15) / 16
	admission, spent, ok = reader.CheckConstraintsWithin(&ir.Constraints{Pattern: bigUnsupported}, textValue("a"), wantScanCharge-1)
	assert.Equal(t, []any{ir.MatchUnknown, wantScanCharge - 1, false}, []any{admission, spent, ok}, "unsupported scan charges scanned bytes")
	assert.Equal(t, 999, cache.BudgetLeft(), "exhausted scan leaves compile budget untouched")

	admission, spent, ok = reader.CheckConstraintsWithin(&ir.Constraints{Pattern: bigUnsupported}, textValue("a"), wantScanCharge)
	assert.Equal(t, []any{ir.MatchUnknown, wantScanCharge, true}, []any{admission, spent, ok}, "unsupported scan completes at scanCharge")
	assert.Equal(t, 998, cache.BudgetLeft(), "unsupported pattern consumes 1 compile budget unit to cache")

	admission, spent, ok = reader.CheckConstraintsWithin(&ir.Constraints{Pattern: bigUnsupported}, textValue("a"), wantScanCharge-1)
	assert.Equal(t, []any{ir.MatchUnknown, wantScanCharge - 1, false}, []any{admission, spent, ok}, "cached unsupported hit stops at scanCharge-1")

	admission, spent, ok = reader.CheckConstraintsWithin(&ir.Constraints{Pattern: bigUnsupported}, textValue("a"), wantScanCharge)
	assert.Equal(t, []any{ir.MatchUnknown, wantScanCharge, true}, []any{admission, spent, ok}, "cached unsupported hit charges identically to miss")

	emptyCache := ir.NewPatternCache(0)
	emptyReader := ir.NewValueChecker(nil, nil, nil, emptyCache)
	admission, spent, ok = emptyReader.CheckConstraintsWithin(&ir.Constraints{Pattern: bigUnsupported}, textValue("a"), 1)
	assert.Equal(t, []any{ir.MatchUnknown, 1, true}, []any{admission, spent, ok}, "zero compile budget skips scanPattern in O(1)")

	// Valid U+FFFD and U+FFFF pass single-pass basicMultilingual; invalid UTF-8
	// bytes and non-BMP runes return unknown.
	assert.Equal(t, ir.MatchValid, ir.CheckConstraints(&ir.Constraints{Pattern: "\ufffd"}, textValue("\ufffd")), "valid U+FFFD matches")
	assert.Equal(t, ir.MatchValid, ir.CheckConstraints(&ir.Constraints{Pattern: "\uffff"}, textValue("\uffff")), "valid U+FFFF matches")
	assert.Equal(t, ir.MatchUnknown, ir.CheckConstraints(&ir.Constraints{Pattern: "a"}, textValue("a\xe0\x80")), "truncated UTF-8 returns unknown")
	assert.Equal(t, ir.MatchUnknown, ir.CheckConstraints(&ir.Constraints{Pattern: "a"}, textValue("a\U00010000")), "U+10000 returns unknown")
}
