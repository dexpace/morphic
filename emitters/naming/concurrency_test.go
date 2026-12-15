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
// from several goroutines over one set of values nothing has read yet, so the
// goroutines make the first calls on it, as the package's doc says a target
// may, and requires each answer to equal a serial call's over a second set
// built alike. A write into a shared value, on a function's first call or on
// any, is what `make race` reports here; without the race detector, the test
// holds the answers alone.
func TestValues_AreSafeForConcurrentUse(t *testing.T) {
	t.Parallel()
	const goroutines = 8
	for _, name := range slices.Sorted(maps.Keys(concurrentCalls)) {
		call := concurrentCalls[name]
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want, err := call(newColdValues(t))
			require.NoError(t, err)
			values := newColdValues(t)
			answers, errs := make([]string, goroutines), make([]error, goroutines)
			var group sync.WaitGroup
			for i := range goroutines {
				group.Go(func() { answers[i], errs[i] = call(values) })
			}
			group.Wait()
			for i := range goroutines {
				require.NoError(t, errs[i], "goroutine %d", i)
				assert.Equal(t, want, answers[i], "goroutine %d", i)
			}
		})
	}
}

// TestValues_EveryExportedFunctionIsCalledConcurrently holds concurrentCalls'
// keys to the functions and methods the package exports, so a new one gains a
// row before it ships.
func TestValues_EveryExportedFunctionIsCalledConcurrently(t *testing.T) {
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

// coldValues are the values one subtest of TestValues_AreSafeForConcurrentUse
// shares between its goroutines, built so that nothing reads them before: the
// names, members and meeting are built over tables, roles and a scope of their
// own.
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
	members        []naming.Member
	meeting        naming.Meeting
}

// The sources of two names that differ in their words and render alike under
// the acronym id.
const (
	userSource    = "user_id_caf\u00e9_\u0301x"
	spelledSource = "user_i_d_caf\u00e9_\u0301x"
)

// newColdValues builds one set of cold values.
func newColdValues(t *testing.T) coldValues {
	t.Helper()
	acronyms := map[string]string{"id": "ID"}
	builder := tablesWithNames(t, acronyms)
	user, err := naming.NameOf(ir.NamingFor(userSource), builder)
	require.NoError(t, err)
	spelled, err := naming.NameOf(ir.NamingFor(spelledSource), builder)
	require.NoError(t, err)
	role := goField(t)
	userRendered, err := naming.Render("", user, role, builder)
	require.NoError(t, err)
	spelledRendered, err := naming.Render("", spelled, role, builder)
	require.NoError(t, err)
	members := []naming.Member{
		{ID: "a", Name: user, Rendered: userRendered}, {ID: "b", Name: spelled, Rendered: spelledRendered},
	}
	_, meetings, err := naming.Resolve(scopeOf(t, naming.Folded, "default"), builder, members)
	require.NoError(t, err)
	require.Len(t, meetings, 1, "the two names meet")
	shared := goField(t)
	shared.PathCap = capAt(t, 16)
	return coldValues{
		cases: caseTables(t), tables: tablesWithNames(t, acronyms), acronyms: acronyms,
		characterNames: naming.CharacterNamesVersion1(), categories: []naming.Category{naming.Mark},
		ranges: []naming.RuneRange{{First: 'x', Last: 'z'}, {First: 'a', Last: 'c'}}, unwritable: marks(t), role: shared,
		path: pathRole(t, "pkg", 16), reserved: []string{"default"}, scope: scopeOf(t, naming.Folded, "default"),
		user: user, members: members, meeting: meetings[0],
	}
}

// tablesWithNames returns tables with acronyms and version 1's character
// names, over case tables of their own.
func tablesWithNames(t *testing.T, acronyms map[string]string) naming.Tables {
	t.Helper()
	tables, err := naming.NewTables(acronyms, naming.CharacterNamesVersion1(), caseTables(t))
	require.NoError(t, err)
	return tables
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
		extended, err := values.user.Extended([]string{"create"})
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
