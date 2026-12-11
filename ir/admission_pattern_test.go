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
		want := ir.AdmitsUnknown
		if row.read {
			require.NotEqual(t, ecmaRefuses, row.ecma, "a pattern ECMA-262 refuses is read: %q", row.pattern)
			want = map[ecmaAnswer]ir.Admission{ecmaMatches: ir.AdmitsYes, ecmaMatchesNot: ir.AdmitsNo}[row.ecma]
		}
		got := ir.ConstraintsAdmit(&ir.Constraints{Pattern: row.pattern}, textValue(row.text))
		assert.Equal(t, want, got, "%s: %q against %q", row.construct, row.pattern, row.text)
	}
}

// TestConstraintsAdmit_AnswersUnknownForTextOrAPatternNotUTF8 pins a text or a
// pattern that is no UTF-8, which ECMA-262's code units do not spell, as
// unknown.
func TestConstraintsAdmit_AnswersUnknownForTextOrAPatternNotUTF8(t *testing.T) {
	t.Parallel()
	assert.Equal(t, ir.AdmitsUnknown, ir.ConstraintsAdmit(&ir.Constraints{Pattern: "^a"}, textValue("a\xff")), "a text")
	assert.Equal(t, ir.AdmitsUnknown, ir.ConstraintsAdmit(&ir.Constraints{Pattern: "^a\xff"}, textValue("a")), "a pattern")
}

// TestConstraintsAdmit_AnswersUnknownForBytesBesideAPattern pins bytes beside
// a pattern, which bounds bytes as it does text but which ir does not read
// against octets, as unknown, and as no where a length refuses them anyway.
func TestConstraintsAdmit_AnswersUnknownForBytesBesideAPattern(t *testing.T) {
	t.Parallel()
	octets := ir.Value{Kind: ir.ValueBytes, Bytes: []byte("b")}
	assert.Equal(t, ir.AdmitsUnknown, ir.ConstraintsAdmit(&ir.Constraints{Pattern: "^a"}, octets), "a pattern alone")
	assert.Equal(t, ir.AdmitsNo, ir.ConstraintsAdmit(&ir.Constraints{Pattern: "^a", MaxLength: new(int64(0))}, octets),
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
		want  ir.Admission
	}{
		{"an alias, matched", refTo("type/alias"), nil, textValue("ab"), ir.AdmitsYes},
		{"an alias, unmatched", refTo("type/alias"), nil, textValue("b"), ir.AdmitsNo},
		{"an enum, a member matched", refTo("type/enum"), nil, textValue("ab"), ir.AdmitsYes},
		{"an enum, a member unmatched", refTo("type/enum"), nil, textValue("b"), ir.AdmitsNo},
		{"a union, matched", refTo("type/union"), nil, textValue("ab"), ir.AdmitsYes},
		{"a union, unmatched", refTo("type/union"), nil, textValue("b"), ir.AdmitsNo},
		{"a property, matched", refTo("type/model"), nil, objectOf("p", textValue("ab")), ir.AdmitsYes},
		{"a property, unmatched", refTo("type/model"), nil, objectOf("p", textValue("b")), ir.AdmitsNo},
		{"a position, matched", primitiveRef(ir.PrimitiveString), &ir.Constraints{Pattern: "^a"}, textValue("ab"), ir.AdmitsYes},
		{"a position, unmatched", primitiveRef(ir.PrimitiveString), &ir.Constraints{Pattern: "^a"}, textValue("b"), ir.AdmitsNo},
		{"a position, matched past a length it breaks", primitiveRef(ir.PrimitiveString),
			&ir.Constraints{Pattern: "^a", MaxLength: new(int64(1))}, textValue("ab"), ir.AdmitsNo},
		{"a position, an unread pattern beside a length it breaks", primitiveRef(ir.PrimitiveString),
			&ir.Constraints{Pattern: "^(?=a)", MaxLength: new(int64(1))}, textValue("ab"), ir.AdmitsNo},
	} {
		assert.Equal(t, tc.want, admitsAt(reader, tc.ref, tc.own, tc.value), "%s", tc.name)
	}
}

// TestValueAdmissionReader_ChargesAPatternItReadsOnce pins what Admits spends
// on a pattern: its compilation size the first time the reader, or a reader
// Fresh relates, compiles it, wherever it is written (1 for a pattern outside
// the subset), and none after, so a limit one short of the first judgment's
// needs answers unknown without compiling or caching it.
func TestValueAdmissionReader_ChargesAPatternItReadsOnce(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		ref         ir.TypeRef
		own         *ir.Constraints
		value       ir.Value
		first       int
		compileCost int
	}{
		{"an alias", refTo("type/alias"), nil, textValue("ab"), 3, 2},
		{"an enum", refTo("type/enum"), nil, textValue("ab"), 3, 2},
		{"a union", refTo("type/union"), nil, textValue("ab"), 4, 2},
		{"a property", refTo("type/model"), nil, objectOf("p", textValue("ab")), 5, 2},
		{"a position", primitiveRef(ir.PrimitiveString), &ir.Constraints{Pattern: "^a"}, textValue("ab"), 3, 2},
		{"a position, outside the subset", primitiveRef(ir.PrimitiveString), &ir.Constraints{Pattern: "^(?=a)"}, textValue("ab"), 2, 1},
	} {
		reader := readerOver(patternedTypes(), nil)
		admission, spent, ok := reader.Admits(tc.ref, tc.own, tc.value, tc.first-1)
		assert.Equal(t, []any{ir.AdmitsUnknown, tc.first - 1, false}, []any{admission, spent, ok}, "%s: one short", tc.name)

		reader = readerOver(patternedTypes(), nil)
		_, spent, ok = reader.Admits(tc.ref, tc.own, tc.value, tc.first)
		assert.Equal(t, []any{tc.first, true}, []any{spent, ok}, "%s: enough", tc.name)
		_, again, _ := reader.Admits(tc.ref, tc.own, tc.value, tc.first)
		_, fresh, _ := reader.Fresh().Admits(tc.ref, tc.own, tc.value, tc.first)
		wantWarm := tc.first - tc.compileCost
		assert.Equal(t, []int{wantWarm, wantWarm}, []int{again, fresh}, "%s: read already", tc.name)
	}
}

// TestValueAdmissionReader_ReadsAPatternAsASearch pins a pattern as a search
// for a match anywhere in the text, as ECMA-262's RegExp test makes, not one
// the whole text must match.
func TestValueAdmissionReader_ReadsAPatternAsASearch(t *testing.T) {
	t.Parallel()
	reader := readerOver(admissionTypes(), nil)
	for _, tc := range []struct {
		pattern, text string
		want          ir.Admission
	}{
		{"b", "abc", ir.AdmitsYes},
		{"^b", "abc", ir.AdmitsNo},
		{"b$", "abc", ir.AdmitsNo},
		{"[0-9]+", "v12", ir.AdmitsYes},
		{"^[0-9]+$", "v12", ir.AdmitsNo},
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
	assert.Equal(t, ir.AdmitsYes, ir.ConstraintsAdmit(holdsA, textValue(within)), "maxPatternWork at bound (size 1)")
	assert.Equal(t, ir.AdmitsUnknown, ir.ConstraintsAdmit(holdsA, textValue("b"+within)), "maxPatternWork one past bound (size 1)")

	// Exact maxPatternWork boundary for size 1006 ("a{1000}"): 1041 vs 1042 bytes.
	thousand := "a{1000}" // 1 + 6 + 999 = 1006
	assert.Equal(t, ir.AdmitsNo, ir.ConstraintsAdmit(&ir.Constraints{Pattern: thousand}, textValue(strings.Repeat("b", 1041))),
		"maxPatternWork at bound (size 1006, 1006*1042 <= 1<<20)")
	assert.Equal(t, ir.AdmitsUnknown, ir.ConstraintsAdmit(&ir.Constraints{Pattern: thousand}, textValue(strings.Repeat("b", 1042))),
		"maxPatternWork one past bound (size 1006, 1006*1043 > 1<<20)")

	// Exact maxPatternBytes boundary: 4096 vs 4097 bytes (against empty text so 4096*1 <= 1<<20).
	bytes4096 := strings.Repeat("a", 4096)
	bytes4097 := strings.Repeat("a", 4097)
	assert.Equal(t, ir.AdmitsNo, ir.ConstraintsAdmit(&ir.Constraints{Pattern: bytes4096}, textValue("")), "maxPatternBytes at 4096")
	assert.Equal(t, ir.AdmitsUnknown, ir.ConstraintsAdmit(&ir.Constraints{Pattern: bytes4097}, textValue("")), "maxPatternBytes at 4097")

	// Exact maxPatternCompileSize boundary (16384 vs 16385) for fixed counts:
	// 16 * 1006 = 16096, plus 288 literals = 16384 (byte len 400 <= 4096).
	compile16384 := strings.Repeat(thousand, 16) + strings.Repeat("b", 288)
	compile16385 := strings.Repeat(thousand, 16) + strings.Repeat("b", 289)
	assert.Equal(t, ir.AdmitsNo, ir.ConstraintsAdmit(&ir.Constraints{Pattern: compile16384}, textValue("")), "maxPatternCompileSize at 16384")
	assert.Equal(t, ir.AdmitsUnknown, ir.ConstraintsAdmit(&ir.Constraints{Pattern: compile16385}, textValue("")), "maxPatternCompileSize at 16385")

	// Counted optional repetitions {0,1000}: 1 + 8 + 999*2 = 2007 each.
	// 8 * 2007 = 16056, plus 328 literals = 16384 vs 329 = 16385.
	optional := "a{0,1000}"
	opt16384 := strings.Repeat(optional, 8) + strings.Repeat("b", 328)
	opt16385 := strings.Repeat(optional, 8) + strings.Repeat("b", 329)
	assert.Equal(t, ir.AdmitsNo, ir.ConstraintsAdmit(&ir.Constraints{Pattern: opt16384}, textValue("")), "optional count at 16384")
	assert.Equal(t, ir.AdmitsUnknown, ir.ConstraintsAdmit(&ir.Constraints{Pattern: opt16385}, textValue("")), "optional count at 16385")
	assert.Equal(t, ir.AdmitsUnknown, ir.ConstraintsAdmit(&ir.Constraints{Pattern: strings.Repeat(optional, 900)}, textValue("")),
		"pathological 900x a{0,1000} rejected unread")
}

// TestPatternCache_MatchesCachesAndBoundsCompileBudget pins PatternCache's
// caching, pre-compile work check, compile-budget enforcement, and nil/zero
// safety.
func TestPatternCache_MatchesCachesAndBoundsCompileBudget(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 0, (*ir.PatternCache)(nil).BudgetLeft())
	assert.Equal(t, ir.AdmitsUnknown, (*ir.PatternCache)(nil).Match("^a", "a"))
	assert.Equal(t, 0, (&ir.PatternCache{}).BudgetLeft())
	assert.Equal(t, ir.AdmitsUnknown, (&ir.PatternCache{}).Match("^a", "a"))
	assert.Equal(t, 0, ir.NewPatternCache(-5).BudgetLeft())
	assert.Equal(t, ir.DefaultPatternCompileBudget, ir.NewPatternCache(ir.DefaultPatternCompileBudget).BudgetLeft())

	// Pre-compile maxPatternWork check skips compilation and leaves budget untouched.
	cache := ir.NewPatternCache(2000)
	assert.Equal(t, ir.AdmitsUnknown, cache.Match("a{1000}", strings.Repeat("b", 1042)), "exceeds maxPatternWork before compile")
	assert.Equal(t, 2000, cache.BudgetLeft(), "work-rejected pattern does not spend compile budget")
	assert.Equal(t, ir.AdmitsNo, cache.Match("a{1000}", "b"), "shorter text compiles and matches")
	assert.Equal(t, 2000-1006, cache.BudgetLeft(), "compile spends expanded size once")
	assert.Equal(t, ir.AdmitsNo, cache.Match("a{1000}", "c"), "cached pattern reuses compiled matcher")
	assert.Equal(t, 2000-1006, cache.BudgetLeft(), "cached lookup spends nothing")
	assert.Equal(t, ir.AdmitsUnknown, cache.Match("a{1000}", strings.Repeat("b", 1042)), "cached pattern still enforces maxPatternWork")

	// Empty pattern costs 1, matches BMP text, and is bounded on huge text.
	small := ir.NewPatternCache(3)
	assert.Equal(t, ir.AdmitsYes, small.Match("", "abc"))
	assert.Equal(t, 2, small.BudgetLeft())
	assert.Equal(t, ir.AdmitsYes, small.Match("^a", "ab"))
	assert.Equal(t, 0, small.BudgetLeft())
	assert.Equal(t, ir.AdmitsYes, small.Match("^a", "ax"), "already cached patterns still match at zero budget")
	assert.Equal(t, ir.AdmitsUnknown, small.Match("^b", "b"), "new pattern refused when compile budget is exhausted")
	assert.Equal(t, ir.AdmitsUnknown, small.Match("^(?=b)", "b"), "unsupported pattern also stops at zero budget")
}
