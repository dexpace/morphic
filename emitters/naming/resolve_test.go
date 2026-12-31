// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming_test

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/naming"
	"github.com/dexpace/morphic/ir"
)

// member is a member of id rendered identifier from neutral words.
func member(id, identifier, neutral string) naming.Member {
	return naming.Member{ID: id, Name: naming.Name{Neutral: neutral}, Rendered: plain(identifier)}
}

// scopeOf returns a scope comparing by comparison and escaping reserved.
func scopeOf(t *testing.T, comparison naming.Comparison, reserved ...string) naming.Scope {
	t.Helper()
	scope, err := naming.NewScope(comparison, reserved)
	require.NoError(t, err)
	return scope
}

// resolved resolves members in scope, in each arrival order the permutations
// of their indexes give, requires one result of all, and returns each
// member's symbol and the meetings as pairs of IDs.
func resolved(t *testing.T, scope naming.Scope, members ...naming.Member) (map[string]string, [][2]string) {
	t.Helper()
	var first map[string]naming.Rendered
	var firstMeetings []naming.Meeting
	for i, order := range permutations(len(members)) {
		arrived := make([]naming.Member, len(members))
		for position, index := range order {
			arrived[position] = members[index]
		}
		symbols, meetings, err := naming.Resolve(scope, tablesOf(t), arrived)
		require.NoError(t, err)
		if i == 0 {
			first, firstMeetings = symbols, meetings
			continue
		}
		require.Empty(t, cmp.Diff(first, symbols), "symbols in arrival order %v", order)
		require.Empty(t, cmp.Diff(firstMeetings, meetings), "meetings in arrival order %v", order)
	}
	symbols := map[string]string{}
	for id, rendered := range first {
		symbols[id] = rendered.Identifier
	}
	pairs := make([][2]string, 0, len(firstMeetings))
	for _, meeting := range firstMeetings {
		pairs = append(pairs, [2]string{meeting.Member.ID, meeting.Met.ID})
	}
	return symbols, pairs
}

// permutations returns every order of count indexes, for count up to five.
func permutations(count int) [][]int {
	if count == 0 {
		return [][]int{{}}
	}
	var orders [][]int
	for _, shorter := range permutations(count - 1) {
		for position := 0; position <= len(shorter); position++ {
			orders = append(orders, slices.Insert(slices.Clone(shorter), position, count-1))
		}
	}
	return orders
}

func TestResolve_Suffixes(t *testing.T) {
	t.Parallel()
	exact := scopeOf(t, naming.Exact)
	for _, tc := range []struct {
		name    string
		members []naming.Member
		want    map[string]string
	}{
		{"two of one name", []naming.Member{member("a", "Get", "get"), member("b", "Get", "get")},
			map[string]string{"a": "Get", "b": "Get2"}},
		{"a name ending in a digit", []naming.Member{member("a", "V12", "v_12"), member("b", "V12", "v_12")},
			map[string]string{"a": "V12", "b": "V12_2"}},
		{"a suffix another holds", []naming.Member{member("a", "Get", "get"), member("b", "Get2", "get_2"), member("c", "Get", "get")},
			map[string]string{"a": "Get", "b": "Get2", "c": "Get3"}},
		{"a digit past ASCII", []naming.Member{member("a", "a٣", "a_٣"), member("b", "a٣", "a_٣")},
			map[string]string{"a": "a٣", "b": "a٣_2"}},
		{"a name ending in a mark", []naming.Member{member("a", "Cafe\u0301", "cafe\u0301"), member("b", "Cafe\u0301", "cafe\u0301")},
			map[string]string{"a": "Cafe\u0301", "b": "Cafe\u0301_2"}},
		{"a digit and a mark", []naming.Member{member("a", "X1\u0301", "x_1\u0301"), member("b", "X1\u0301", "x_1\u0301")},
			map[string]string{"a": "X1\u0301", "b": "X1\u0301_2"}},
		{"bare symbols", []naming.Member{member("a", "class", "class"), member("b", "class", "class")},
			map[string]string{"a": "class", "b": "class2"}},
		{"four of one name", []naming.Member{member("a", "R", "r"), member("b", "R", "r"), member("c", "R", "r"), member("d", "R", "r")},
			map[string]string{"a": "R", "b": "R2", "c": "R3", "d": "R4"}},
	} {
		symbols, _ := resolved(t, exact, tc.members...)
		assert.Equal(t, tc.want, symbols, tc.name)
	}
}

func TestResolve_EscapesAReservedNameAndNeverSuffixesIt(t *testing.T) {
	t.Parallel()
	symbols, meetings := resolved(t, scopeOf(t, naming.Exact, "Result"),
		member("a", "Result", "result"), member("b", "Result", "result"), member("c", "Result", "result"))
	assert.Equal(t, map[string]string{"a": "Result_", "b": "Result_2", "c": "Result_3"}, symbols)
	assert.Empty(t, meetings)

	symbols, _ = resolved(t, scopeOf(t, naming.Exact, "Error"), member("a", "Error", "error"), member("b", "Error2", "error_2"))
	assert.Equal(t, map[string]string{"a": "Error_", "b": "Error2"}, symbols, "an escape is no suffix, and takes no one's name")

	symbols, _ = resolved(t, scopeOf(t, naming.Exact, "Duration", "Duration_"), member("a", "Duration", "duration"))
	assert.Equal(t, map[string]string{"a": "Duration__"}, symbols, "an escaped name that is itself reserved is escaped again")

	escaped, _, err := naming.Resolve(scopeOf(t, naming.Exact, "Result"), tablesOf(t), []naming.Member{member("a", "Result", "result")})
	require.NoError(t, err)
	assert.False(t, escaped["a"].Suffixed, "an escape alone marks no suffix")
}

func TestResolve_AReservedNameTakesTheCollisionSuffixWhereItsScopeSaysSo(t *testing.T) {
	t.Parallel()
	scope, err := naming.NewScopeSuffixingReserved(naming.Exact, []string{"error", "ctx"})
	require.NoError(t, err)
	symbols, meetings := resolved(t, scope, member("a", "error", "error"))
	assert.Equal(t, map[string]string{"a": "error2"}, symbols)
	assert.Empty(t, meetings, "a reserved name is no member to report")
	symbols, _ = resolved(t, scope, member("a", "ctx", "ctx"), member("b", "ctx2", "ctx_2"))
	assert.Equal(t, map[string]string{"a": "ctx3", "b": "ctx2"}, symbols, "in both ID orders")
	symbols, _ = resolved(t, scope, member("b", "ctx", "ctx"), member("a", "ctx2", "ctx_2"))
	assert.Equal(t, map[string]string{"b": "ctx3", "a": "ctx2"}, symbols, "in both ID orders")
	got, _, err := naming.Resolve(scope, tablesOf(t), []naming.Member{member("a", "error", "error")})
	require.NoError(t, err)
	assert.True(t, got["a"].Suffixed)
}

func TestResolve_PassesOverASuffixThatMakesAReservedName(t *testing.T) {
	t.Parallel()
	symbols, _ := resolved(t, scopeOf(t, naming.Exact, "com2"), member("a", "com", "com"), member("b", "com", "com"))
	assert.Equal(t, map[string]string{"a": "com", "b": "com3"}, symbols)
	devices := scopeOf(t, naming.Exact, "com1", "com2", "com3", "com4", "com5", "com6", "com7", "com8", "com9")
	symbols, _ = resolved(t, devices, member("a", "com", "com"), member("b", "com", "com"))
	assert.Equal(t, map[string]string{"a": "com", "b": "com10"}, symbols, "a run of reserved suffixes")
}

func TestResolve_ReadsTheSeparatorAndStemOfTheNameAsWritten(t *testing.T) {
	t.Parallel()
	folded := scopeOf(t, naming.Folded)
	symbols, _ := resolved(t, folded, member("a", "Café", "café"), member("b", "Café", "café"), member("c", "Cafe\u0301", "cafe\u0301"))
	assert.Equal(t, map[string]string{"a": "Café", "b": "Café2", "c": "Cafe\u0301_2"}, symbols,
		"a composed and a decomposed café fold alike, and each stem keeps its own next suffix")
	symbols, _ = resolved(t, folded, member("a", "X\u0345", "x\u0345"), member("b", "X\u0345", "x\u0345"))
	assert.Equal(t, map[string]string{"a": "X\u0345", "b": "X\u0345_2"}, symbols, "U+0345, which folds to a letter, is a mark")
	symbols, _ = resolved(t, folded, member("a", "X\u0130", "xi"), member("b", "X\u0130", "xi"))
	assert.Equal(t, map[string]string{"a": "X\u0130", "b": "X\u01302"}, symbols, "İ, whose fold ends in a mark, is a letter")
}

func TestResolve_NamesTheSymbolEachMeetingMemberWasGiven(t *testing.T) {
	t.Parallel()
	later := member("c", "Foo2", "foo_2")
	later.Rank = 1
	_, meetings, err := naming.Resolve(scopeOf(t, naming.Exact), tablesOf(t), []naming.Member{member("a", "Foo", "foo"), member("b", "Foo", "foo"), later})
	require.NoError(t, err)
	require.Len(t, meetings, 1)
	assert.Equal(t, [4]string{"c", "Foo2_2", "b", "Foo2"},
		[4]string{meetings[0].Member.ID, meetings[0].MemberSymbol, meetings[0].Met.ID, meetings[0].MetSymbol}, "a holder suffixed")
	_, meetings, err = naming.Resolve(scopeOf(t, naming.Exact, "Type"), tablesOf(t), []naming.Member{member("a", "Type", "type"), member("b", "Type_", "type_x")})
	require.NoError(t, err)
	require.Len(t, meetings, 1)
	assert.Equal(t, [4]string{"b", "Type_2", "a", "Type_"},
		[4]string{meetings[0].Member.ID, meetings[0].MemberSymbol, meetings[0].Met.ID, meetings[0].MetSymbol}, "a holder escaped")
}

func TestResolve_ComparesFoldedWhereTheScopeDoes(t *testing.T) {
	t.Parallel()
	pair := []naming.Member{member("a", "Straße", "straße"), member("b", "Strasse", "strasse")}
	symbols, meetings := resolved(t, scopeOf(t, naming.Folded), pair...)
	assert.Equal(t, map[string]string{"a": "Straße", "b": "Strasse2"}, symbols)
	assert.Equal(t, [][2]string{{"b", "a"}}, meetings)
	symbols, meetings = resolved(t, scopeOf(t, naming.Exact), pair...)
	assert.Equal(t, map[string]string{"a": "Straße", "b": "Strasse"}, symbols)
	assert.Empty(t, meetings)
	symbols, _ = resolved(t, scopeOf(t, naming.Folded, "Error"), member("a", "ERROR", "error"))
	assert.Equal(t, map[string]string{"a": "ERROR_"}, symbols, "a reserved Error reserves ERROR")
}

func TestResolve_ReportsOnlyMembersOfDifferentNeutralNames(t *testing.T) {
	t.Parallel()
	symbols, meetings := resolved(t, scopeOf(t, naming.Exact), member("a", "Get", "get"), member("b", "Get", "get"))
	assert.Equal(t, map[string]string{"a": "Get", "b": "Get2"}, symbols)
	assert.Empty(t, meetings)
	_, meetings = resolved(t, scopeOf(t, naming.Exact), member("a", "UserID", "user_id"), member("b", "UserID", "user_i_d"))
	assert.Equal(t, [][2]string{{"b", "a"}}, meetings)
}

func TestResolve_SortsItsMeetingsByMember(t *testing.T) {
	t.Parallel()
	later := member("a", "X", "z")
	later.Rank = 1
	_, meetings := resolved(t, scopeOf(t, naming.Exact), member("c", "X", "x"), member("d", "X", "y"), later)
	assert.Equal(t, [][2]string{{"a", "c"}, {"d", "c"}}, meetings, "a later rank's meeting found last, listed first")
}

func TestResolve_NamesALowerRankFirst(t *testing.T) {
	t.Parallel()
	shape := member("type/a/create", "UserCreate", "user_create")
	shape.Rank = 1
	symbols, _ := resolved(t, scopeOf(t, naming.Exact), shape, member("type/z", "UserCreate", "user_create"))
	assert.Equal(t, map[string]string{"type/z": "UserCreate", "type/a/create": "UserCreate2"}, symbols)

	later := member("c", "Foo2", "foo_2")
	later.Rank = 1
	symbols, _ = resolved(t, scopeOf(t, naming.Exact), member("a", "Foo", "foo"), member("b", "Foo", "foo"), later)
	assert.Equal(t, map[string]string{"a": "Foo", "b": "Foo2", "c": "Foo2_2"}, symbols, "a later rank takes no name an earlier rank gets")
}

func TestResolve_KeepsANameNothingElseRendersBesideASuffixThatWouldTakeIt(t *testing.T) {
	t.Parallel()
	for _, ids := range [][3]string{{"a", "b", "c"}, {"a", "c", "b"}, {"b", "a", "c"}, {"c", "b", "a"}} {
		symbols, meetings := resolved(t, scopeOf(t, naming.Exact),
			member(ids[0], "Get", "get"), member(ids[1], "Get", "get"), member(ids[2], "Get2", "get_2"))
		assert.Equal(t, "Get2", symbols[ids[2]], "IDs %v: the operation named get2 keeps its name", ids)
		assert.ElementsMatch(t, []string{"Get", "Get3"}, []string{symbols[ids[0]], symbols[ids[1]]}, "IDs %v", ids)
		assert.Empty(t, meetings, "IDs %v", ids)
	}
}

func TestResolve_NamesTheSourcesOwnSpellingBeforeAHeuristicsOrAHints(t *testing.T) {
	t.Parallel()
	led := member("p/1000", "Field1000", "1000")
	led.Rendered.Inferred = naming.InferredLeadingWord
	for _, ids := range [][2]string{{"p/1000", "p/field_1000"}, {"p/x", "p/a"}} {
		led.ID = ids[0]
		symbols, meetings := resolved(t, scopeOf(t, naming.Exact), led, member(ids[1], "Field1000", "field_1000"))
		assert.Equal(t, map[string]string{ids[0]: "Field1000_2", ids[1]: "Field1000"}, symbols, "a leading word, IDs %v", ids)
		assert.Equal(t, [][2]string{{ids[0], ids[1]}}, meetings)
	}

	equal := member("p/=", "Equal", "=")
	equal.Rendered.Inferred = naming.InferredCharacterNames
	symbols, _ := resolved(t, scopeOf(t, naming.Exact), equal, member("p/equal", "Equal", "equal"))
	assert.Equal(t, map[string]string{"p/=": "Equal2", "p/equal": "Equal"}, symbols, "characters' names")

	call := member("op/c", "Call2", "2")
	call.Rendered.Inferred = naming.InferredLeadingWord
	symbols, meetings := resolved(t, scopeOf(t, naming.Exact), member("op/a", "Call", "call"), member("op/b", "Call", "call"), call)
	assert.Equal(t, map[string]string{"op/a": "Call", "op/b": "Call3", "op/c": "Call2"}, symbols, "a suffix takes no shaped member's own name")
	assert.Empty(t, meetings)

	acronymed := member("p/user_id", "UserID", "user_id")
	acronymed.Rendered.Inferred = naming.InferredAcronyms
	symbols, _ = resolved(t, scopeOf(t, naming.Exact), acronymed, member("p/user_i_d", "UserID", "user_i_d"))
	assert.Equal(t, map[string]string{"p/user_id": "UserID2", "p/user_i_d": "UserID"}, symbols, "an acronym")

	anonymous := member("type/anonymous/components/requestBodies/rulesets_Rule/content", "RulesetsRule", "rulesets_rule")
	anonymous.Name.FromHint = true
	declared := member("type/openapi/components/schemas/rulesets_Rule", "RulesetsRule", "rulesets_rule")
	symbols, meetings = resolved(t, scopeOf(t, naming.Exact), anonymous, declared)
	assert.Equal(t, map[string]string{anonymous.ID: "RulesetsRule2", declared.ID: "RulesetsRule"}, symbols, "a hint")
	assert.Empty(t, meetings)
}

func TestResolve_NamesEveryShapedMemberAfterTheSourcesOwn(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		shape func(*naming.Member)
	}{
		{"a hint", func(shapedMember *naming.Member) { shapedMember.Name.FromHint = true }},
		{"a leading word", func(shapedMember *naming.Member) { shapedMember.Rendered.Inferred = naming.InferredLeadingWord }},
		{"an acronym", func(shapedMember *naming.Member) { shapedMember.Rendered.Inferred = naming.InferredAcronyms }},
		{"characters' names", func(shapedMember *naming.Member) { shapedMember.Rendered.Inferred = naming.InferredCharacterNames }},
		{"a name its characters name, rendered by other means", func(shapedMember *naming.Member) { shapedMember.Name.Inferred = naming.InferredCharacterNames }},
		{"a cut", func(shapedMember *naming.Member) { shapedMember.Rendered.Inferred = naming.InferredShortened }},
		{"an earlier scope's suffix", func(shapedMember *naming.Member) { shapedMember.Rendered.Suffixed = true }},
	} {
		for _, ids := range [][2]string{{"a", "b"}, {"b", "a"}} {
			shapedMember := member(ids[0], "Thing", "thing_shaped")
			tc.shape(&shapedMember)
			symbols, _ := resolved(t, scopeOf(t, naming.Exact), shapedMember, member(ids[1], "Thing", "thing"))
			assert.Equal(t, map[string]string{ids[0]: "Thing2", ids[1]: "Thing"}, symbols, "%s, the shaped member's ID %s", tc.name, ids[0])
		}
	}
}

func TestResolve_NamesADeclaredMemberBeforeAHintWhateverShapedIt(t *testing.T) {
	t.Parallel()
	shapes := map[string]func(*naming.Member){
		"nothing":                   func(*naming.Member) {},
		"a leading word":            func(shaped *naming.Member) { shaped.Rendered.Inferred = naming.InferredLeadingWord },
		"an acronym":                func(shaped *naming.Member) { shaped.Rendered.Inferred = naming.InferredAcronyms },
		"characters' names":         func(shaped *naming.Member) { shaped.Name.Inferred = naming.InferredCharacterNames },
		"a cut":                     func(shaped *naming.Member) { shaped.Rendered.Inferred = naming.InferredShortened },
		"an earlier scope's suffix": func(shaped *naming.Member) { shaped.Rendered.Suffixed = true },
	}
	for declaredBy, shapeDeclared := range shapes {
		for hintedBy, shapeHinted := range shapes {
			for _, ids := range [][2]string{{"a", "b"}, {"b", "a"}} {
				declared, hinted := member(ids[0], "URLNorm", "url_norm"), member(ids[1], "URLNorm", "url_norm")
				hinted.Name.FromHint = true
				shapeDeclared(&declared)
				shapeHinted(&hinted)
				symbols, _ := resolved(t, scopeOf(t, naming.Exact), declared, hinted)
				assert.Equal(t, map[string]string{ids[0]: "URLNorm", ids[1]: "URLNorm2"}, symbols,
					"declared shaped by %s, hinted by %s, IDs %v", declaredBy, hintedBy, ids)
			}
		}
	}
}

func TestResolve_AnAcronymTableRenamesNoDeclaredTypeForAHint(t *testing.T) {
	t.Parallel()
	// The IDs are of the form the OpenAPI compiler gives a component and a
	// response's inline body, whose ID sorts first.
	const anonymous, declared = "type/anonymous/components/responses/UrlNorm/content", "type/openapi/components/schemas/UrlNorm"
	namings := map[string]ir.Naming{
		anonymous: {Hint: "url_norm"},
		declared:  {Source: "UrlNorm", Canonical: "url_norm"},
	}
	for _, acronyms := range []map[string]string{nil, {"url": "URL"}} {
		tables := tablesWithAcronyms(t, acronyms)
		members := make([]naming.Member, 0, len(namings))
		for id, named := range namings {
			name, err := naming.NameOf(named, tables)
			require.NoError(t, err)
			rendered, err := naming.Render("", name, goField(t), tables)
			require.NoError(t, err)
			members = append(members, naming.Member{ID: id, Name: name, Rendered: rendered})
		}
		symbols, _, err := naming.Resolve(scopeOf(t, naming.Exact), tables, members)
		require.NoError(t, err)
		assert.False(t, symbols[declared].Suffixed, "acronyms %v gave the declared type %s", acronyms, symbols[declared].Identifier)
		assert.True(t, symbols[anonymous].Suffixed, "acronyms %v gave the anonymous type %s", acronyms, symbols[anonymous].Identifier)
	}
}

func TestResolve_ASecondScopeOrdersWhatTheFirstSuffixed(t *testing.T) {
	t.Parallel()
	exact := scopeOf(t, naming.Exact)
	for _, ids := range [][3]string{{"a/1", "a/2", "b/1"}, {"z/1", "z/2", "b/1"}} {
		unitA, _, err := naming.Resolve(exact, tablesOf(t), []naming.Member{member(ids[0], "Get", "get"), member(ids[1], "Get", "get")})
		require.NoError(t, err)
		require.True(t, unitA[ids[1]].Suffixed)
		joined := []naming.Member{
			{ID: ids[0], Name: naming.Name{Neutral: "get"}, Rendered: unitA[ids[0]]},
			{ID: ids[1], Name: naming.Name{Neutral: "get"}, Rendered: unitA[ids[1]]},
			member(ids[2], "Get2", "get_2"),
		}
		symbols, meetings := resolved(t, exact, joined...)
		assert.Equal(t, map[string]string{ids[0]: "Get", ids[1]: "Get2_2", ids[2]: "Get2"}, symbols, "IDs %v", ids)
		assert.Equal(t, [][2]string{{ids[1], ids[2]}}, meetings, "IDs %v", ids)
	}
}

func TestResolve_LeavesWhatItDoesNotDecide(t *testing.T) {
	t.Parallel()
	arrived := member("a", "Get2", "get_2")
	arrived.Rendered.Suffixed = true
	arrived.Rendered.Unshortened = "Get2Long"
	duplicate := member("b", "Get", "get")
	duplicate.Rendered.Unshortened = "GetLong"
	symbols, _, err := naming.Resolve(scopeOf(t, naming.Exact), tablesOf(t), []naming.Member{arrived, duplicate, member("c", "Get", "get")})
	require.NoError(t, err)
	assert.True(t, symbols["a"].Suffixed, "a member arriving suffixed that keeps its name stays so")
	assert.Equal(t, "Get2Long", symbols["a"].Unshortened)
	assert.Equal(t, "GetLong", symbols["b"].Unshortened, "a suffixed symbol leaves its Unshortened")
	members := []naming.Member{member("b", "X", "x"), member("a", "X", "x")}
	_, _, err = naming.Resolve(scopeOf(t, naming.Exact), tablesOf(t), members)
	require.NoError(t, err)
	assert.Equal(t, "b", members[0].ID, "the caller's members keep their order")
}

func TestResolve_Refuses(t *testing.T) {
	t.Parallel()
	exact := scopeOf(t, naming.Exact)
	for _, tc := range []struct {
		name    string
		members []naming.Member
		reason  string
	}{
		{"one ID twice", []naming.Member{member("a", "X", "x"), member("a", "Y", "y")}, `"a"`},
		{"one ID twice, apart in rank", []naming.Member{member("a", "X", "x"), {ID: "a", Name: naming.Name{Neutral: "y"}, Rendered: plain("Y"), Rank: 3}}, `"a"`},
		{"an empty ID", []naming.Member{member("", "X", "x")}, "empty ID"},
		{"an empty identifier", []naming.Member{member("a", "", "x")}, `member "a"`},
		{"an empty neutral name", []naming.Member{member("a", "X", "")}, `member "a"`},
		{"an empty identifier beside an ID twice", []naming.Member{member("b", "", "x"), member("a", "X", "x"), member("a", "Y", "y")}, `ID "a"`},
		{"an ID twice, once with an empty identifier", []naming.Member{member("x", "", "x"), member("x", "Y", "y")}, `ID "x"`},
	} {
		for _, order := range permutations(len(tc.members)) {
			arrived := make([]naming.Member, len(order))
			for position, index := range order {
				arrived[position] = tc.members[index]
			}
			_, _, err := naming.Resolve(exact, tablesOf(t), arrived)
			require.ErrorIs(t, err, naming.ErrScope, "%s, order %v", tc.name, order)
			assert.ErrorContains(t, err, tc.reason, "%s, order %v", tc.name, order)
		}
	}
	_, _, err := naming.Resolve(naming.Scope{}, tablesOf(t), nil)
	assert.ErrorIs(t, err, naming.ErrScope, "the zero scope")
	_, _, err = naming.Resolve(exact, naming.Tables{}, nil)
	assert.ErrorIs(t, err, naming.ErrTables, "the zero tables")
}
