// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming_test

import (
	"fmt"
	"go/types"
	"maps"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/naming"
	"github.com/dexpace/morphic/internal/decls"
	"github.com/dexpace/morphic/ir"
)

// TestValues_AreSafeForConcurrentUse calls each exported function and method
// from several goroutines over a set of values no function of the package has
// been handed, so the goroutines make the first calls on it, and requires each
// answer to equal a serial call's over a second set built alike. A write into a
// value of the set, on a first call or on any, is what `make race` reports,
// each row over several sets as one run can miss a race. Package state, which
// the serial call would fill first, TestPackage_KeepsNoStateButItsSentinels
// holds the package to keeping none of.
func TestValues_AreSafeForConcurrentUse(t *testing.T) {
	t.Parallel()
	const goroutines, sets = 8, 4
	for _, name := range slices.Sorted(maps.Keys(concurrentCalls)) {
		call := concurrentCalls[name]
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want, err := call(newColdValues(t))
			require.NoError(t, err)
			for set := range sets {
				values := newColdValues(t)
				answers, errs := make([]string, goroutines), make([]error, goroutines)
				var group sync.WaitGroup
				for i := range goroutines {
					group.Go(func() { answers[i], errs[i] = call(values) })
				}
				group.Wait()
				for i := range goroutines {
					require.NoError(t, errs[i], "set %d, goroutine %d", set, i)
					assert.Equal(t, want, answers[i], "set %d, goroutine %d", set, i)
				}
			}
		})
	}
}

// TestValues_HaveARowForEveryExportedFunction holds concurrentCalls' keys to
// the functions and methods the package exports, so a new one gains a row
// before it ships. That each row calls the function it names is read from the
// row.
func TestValues_HaveARowForEveryExportedFunction(t *testing.T) {
	t.Parallel()
	pkg, err := decls.Load("github.com/dexpace/morphic/emitters/naming")
	require.NoError(t, err)
	var exported []string
	for object := range pkg.Objects[types.Object]() {
		switch object := object.(type) {
		case *types.Func:
			if object.Exported() {
				exported = append(exported, object.Name())
			}
		case *types.TypeName:
			named, isNamed := object.Type().(*types.Named)
			require.True(t, isNamed, "%s is no named type", object.Name())
			for method := range named.Methods() {
				if method.Exported() {
					exported = append(exported, object.Name()+"."+method.Name())
				}
			}
		default:
		}
	}
	require.NotEmpty(t, exported, "the package exports no function, so this proves nothing")
	assert.Equal(t, slices.Sorted(slices.Values(exported)), slices.Sorted(maps.Keys(concurrentCalls)))
}

// TestPackage_KeepsNoStateButItsSentinels holds the package-level variables
// the package declares to its four sentinel errors, so no function keeps state
// between calls, as a cache filled on a first call would, which no row of
// TestValues_AreSafeForConcurrentUse reaches: its serial call fills it first.
func TestPackage_KeepsNoStateButItsSentinels(t *testing.T) {
	t.Parallel()
	pkg, err := decls.Load("github.com/dexpace/morphic/emitters/naming")
	require.NoError(t, err)
	var variables []string
	for variable := range pkg.Objects[*types.Var]() {
		variables = append(variables, variable.Name())
	}
	assert.Equal(t, []string{"ErrName", "ErrRole", "ErrScope", "ErrTables"}, variables)
}

// coldValues are the values one set of TestValues_AreSafeForConcurrentUse
// shares between its goroutines, each built fresh and handed to no function of
// the package before them.
type coldValues struct {
	cases          naming.CaseTables
	tables         naming.Tables
	acronyms       map[string]string
	characterNames naming.CharacterNames
	categories     []naming.Category
	ranges         []naming.RuneRange
	unwritable     naming.RuneSet
	role           naming.Role
	path           naming.PathRole
	reserved       []string
	scope          naming.Scope
	user           naming.Name
	extension      []string
	members        []naming.Member
	meeting        naming.Meeting
}

// The sources of two names that differ in their words and render alike under
// the acronym id.
const (
	userSource    = "user_id_caf\u00e9_\u0301x"
	spelledSource = "user_i_d_caf\u00e9_\u0301x"
)

// newColdValues builds one set of cold values. What the members render comes
// from Render over twins of their names, over tables of their own, and the
// meeting is written out from members of its own, so no value of the set was
// handed to a function of the package.
func newColdValues(t *testing.T) coldValues {
	t.Helper()
	role := goField(t)
	role.PathCap = capAt(t, 16)
	return coldValues{
		cases: caseTables(t), tables: tablesWithNames(t), acronyms: newAcronyms(),
		characterNames: naming.CharacterNamesVersion1(), categories: []naming.Category{naming.Mark},
		ranges: []naming.RuneRange{{First: 'x', Last: 'z'}, {First: 'a', Last: 'c'}}, unwritable: marks(t),
		role: role, path: pathRole(t, "pkg", 16), reserved: []string{"default"},
		scope: scopeOf(t, naming.Folded, "default"), user: nameFrom(t, userSource), extension: []string{"create"},
		members: newMembers(t), meeting: newMeeting(t),
	}
}

// newAcronyms returns a new acronym map holding id.
func newAcronyms() map[string]string {
	return map[string]string{"id": "ID"}
}

// tablesWithNames returns tables with a new acronym map and version 1's
// character names, over case tables of their own.
func tablesWithNames(t *testing.T) naming.Tables {
	t.Helper()
	tables, err := naming.NewTables(newAcronyms(), naming.CharacterNamesVersion1(), caseTables(t))
	require.NoError(t, err)
	return tables
}

// nameFrom returns the name NameOf reads source to, over tables of its own.
func nameFrom(t *testing.T, source string) naming.Name {
	t.Helper()
	name, err := naming.NameOf(ir.NamingFor(source), tablesWithNames(t))
	require.NoError(t, err)
	return name
}

// newMembers returns two members whose names render alike, each name fresh:
// what it renders comes from Render over a twin.
func newMembers(t *testing.T) []naming.Member {
	t.Helper()
	members := make([]naming.Member, 0, 2)
	for i, source := range []string{userSource, spelledSource} {
		rendered, err := naming.Render("", nameFrom(t, source), goField(t), tablesWithNames(t))
		require.NoError(t, err)
		members = append(members, naming.Member{ID: string(rune('a' + i)), Name: nameFrom(t, source), Rendered: rendered})
	}
	return members
}

// newMeeting returns a meeting of two fresh members whose names render alike,
// the second given the suffix Resolve would give it.
func newMeeting(t *testing.T) naming.Meeting {
	t.Helper()
	members := newMembers(t)
	return naming.Meeting{
		Member: members[1], Met: members[0],
		MemberSymbol: members[1].Rendered.Identifier + "2", MetSymbol: members[0].Rendered.Identifier,
	}
}

// concurrentCalls calls each exported function and method, by its name as the
// package declares it, a method's after its type's, over cold values, and
// returns its answer as text.
var concurrentCalls = map[string]func(values coldValues) (string, error){
	"CaseTables.Is": func(values coldValues) (string, error) {
		return fmt.Sprint(values.cases.Is(naming.Mark, '\u0301')), nil
	},
	"CaseTables.ToUpper": func(values coldValues) (string, error) { return fmt.Sprint(values.cases.ToUpper('\u0264')), nil },
	"CapAt": func(coldValues) (string, error) {
		limit, err := naming.CapAt(16)
		return fmt.Sprint(limit), err
	},
	"CharacterNamesVersion1": func(coldValues) (string, error) { return fmt.Sprint(naming.CharacterNamesVersion1()), nil },
	"Collision": func(values coldValues) (string, error) {
		return fmt.Sprint(naming.Collision(values.meeting, ir.Provenance{}, ir.Provenance{})), nil
	},
	"Name.Extended": func(values coldValues) (string, error) {
		extended, err := values.user.Extended(values.extension)
		return fmt.Sprint(extended), err
	},
	"NameOf": func(values coldValues) (string, error) {
		name, err := naming.NameOf(ir.NamingFor(userSource), values.tables)
		return fmt.Sprint(name), err
	},
	"NewRuneSet": func(values coldValues) (string, error) {
		set, err := naming.NewRuneSet(values.categories, values.ranges)
		return fmt.Sprint(set.Holds(values.cases, 'b')), err
	},
	"NewScope": func(values coldValues) (string, error) {
		scope, err := naming.NewScope(naming.Folded, values.reserved)
		return fmt.Sprint(scope.Reserves("Default")), err
	},
	"NewScopeSuffixingReserved": func(values coldValues) (string, error) {
		scope, err := naming.NewScopeSuffixingReserved(naming.Folded, values.reserved)
		return fmt.Sprint(scope.Reserves("Default")), err
	},
	"NewTables": func(values coldValues) (string, error) {
		_, err := naming.NewTables(values.acronyms, values.characterNames, values.cases)
		return "", err
	},
	"PathName": func(values coldValues) (string, error) {
		path, err := naming.PathName(values.user, values.path, values.tables)
		return fmt.Sprint(path), err
	},
	"PathRole.Validate": func(values coldValues) (string, error) { return "", values.path.Validate(values.tables) },
	"Render": func(values coldValues) (string, error) {
		rendered, err := naming.Render("", values.user, values.role, values.tables)
		return fmt.Sprint(rendered), err
	},
	"Resolve": func(values coldValues) (string, error) {
		symbols, meetings, err := naming.Resolve(values.scope, values.tables, values.members)
		return fmt.Sprint(symbols, meetings), err
	},
	"Role.Validate": func(values coldValues) (string, error) { return "", values.role.Validate(values.tables) },
	"RuneSet.Holds": func(values coldValues) (string, error) {
		return fmt.Sprint(values.unwritable.Holds(values.cases, '\u0301')), nil
	},
	"Scope.Reserves": func(values coldValues) (string, error) { return fmt.Sprint(values.scope.Reserves("Default")), nil },
	"UnicodeCaseTables": func(coldValues) (string, error) {
		tables, err := naming.UnicodeCaseTables("17.0.0")
		return fmt.Sprint(tables.ToUpper('\u0264')), err
	},
}
