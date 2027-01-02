// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident_test

import (
	"fmt"
	"go/types"
	"maps"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/ident"
	"github.com/dexpace/morphic/internal/decls"
	"github.com/dexpace/morphic/ir"
)

// TestValues_AreSafeForConcurrentUse calls each exported function and method
// from several goroutines over a set of values no function of the package has
// been handed, so the goroutines make the first calls on it, and requires each
// answer to equal a serial call's over a second set built alike. A write into
// the set, on a first call or any, is what `make race` reports, each row over
// several sets as one run can miss a race. A row reaches a cache in package
// state only while no earlier call has filled it, so
// TestPackage_KeepsNoStateButItsSentinels holds the package to keeping no state.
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
	pkg, err := decls.Load("github.com/dexpace/morphic/emitters/ident")
	require.NoError(t, err)
	var exported []string
	for declared := range pkg.Objects[types.Object]() {
		switch object := declared.(type) {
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

// coldValues are the values one set of TestValues_AreSafeForConcurrentUse
// shares between its goroutines, each built fresh and handed to no function of
// the package before them.
type coldValues struct {
	cases          ident.CaseTables
	tables         ident.Tables
	acronyms       map[string]string
	characterNames ident.CharacterNames
	categories     []ident.Category
	ranges         []ident.RuneRange
	unwritable     ident.RuneSet
	role           ident.Role
	path           ident.PathRole
	reserved       []string
	scope          ident.Scope
	user           ident.Name
	extension      []string
	members        []ident.Member
	collision      ident.Collision
}

// The sources of two names that differ in their words and render alike under
// the acronym id.
const (
	userSource    = "user_id_caf\u00e9_\u0301x"
	spelledSource = "user_i_d_caf\u00e9_\u0301x"
)

// newColdValues builds one set of cold values. What the members render comes
// from Render over twins of their names, over tables of their own, and the
// collision is written out from members of its own, so no value of the set was
// handed to a function of the package.
func newColdValues(t *testing.T) coldValues {
	t.Helper()
	role := goField(t)
	role.MaxPathBytes = byteLimitOf(t, 16)
	return coldValues{
		cases: caseTables(t), tables: tablesWithNames(t), acronyms: newAcronyms(),
		characterNames: ident.CharacterNamesVersion1(), categories: []ident.Category{ident.Mark},
		ranges: []ident.RuneRange{{First: 'x', Last: 'z'}, {First: 'a', Last: 'c'}}, unwritable: marks(t),
		role: role, path: pathRole(t, "pkg", 16), reserved: []string{"default"},
		scope: scopeOf(t, ident.Folded, "default"), user: nameFrom(t, userSource), extension: []string{"create"},
		members: newMembers(t), collision: newCollision(t),
	}
}

// newAcronyms returns a new acronym map holding id.
func newAcronyms() map[string]string {
	return map[string]string{"id": "ID"}
}

// tablesWithNames returns tables with a new acronym map and version 1's
// character names, over case tables of their own.
func tablesWithNames(t *testing.T) ident.Tables {
	t.Helper()
	tables, err := ident.NewTables(newAcronyms(), ident.CharacterNamesVersion1(), caseTables(t))
	require.NoError(t, err)
	return tables
}

// nameFrom returns the name FromIR reads source to, over tables of its own.
func nameFrom(t *testing.T, source string) ident.Name {
	t.Helper()
	name, err := ident.FromIR(ir.NamingFor(source), tablesWithNames(t))
	require.NoError(t, err)
	return name
}

// newMembers returns two members whose names render alike, each name fresh:
// what it renders comes from Render over a twin.
func newMembers(t *testing.T) []ident.Member {
	t.Helper()
	members := make([]ident.Member, 0, 2)
	for i, source := range []string{userSource, spelledSource} {
		rendered, err := ident.Render("", nameFrom(t, source), goField(t), tablesWithNames(t))
		require.NoError(t, err)
		members = append(members, ident.Member{ID: string(rune('a' + i)), Name: nameFrom(t, source), Rendered: rendered})
	}
	return members
}

// newCollision returns a collision of two fresh members whose names render alike,
// the second given the suffix Resolve would give it.
func newCollision(t *testing.T) ident.Collision {
	t.Helper()
	members := newMembers(t)
	return ident.Collision{
		Renamed: members[1], Existing: members[0],
		RenamedSymbol: members[1].Rendered.Identifier + "2", ExistingSymbol: members[0].Rendered.Identifier,
	}
}

// concurrentCalls calls each exported function and method, by its name as the
// package declares it, a method's after its type's, over cold values, and
// returns its answer as text.
var concurrentCalls = map[string]func(values coldValues) (string, error){
	"CaseTables.Is": func(values coldValues) (string, error) {
		return fmt.Sprint(values.cases.Is(ident.Mark, '\u0301')), nil
	},
	"CaseTables.ToUpper":     func(values coldValues) (string, error) { return fmt.Sprint(values.cases.ToUpper('\u0264')), nil },
	"CharacterNamesVersion1": func(coldValues) (string, error) { return fmt.Sprint(ident.CharacterNamesVersion1()), nil },
	"CollisionDiagnostic": func(values coldValues) (string, error) {
		return fmt.Sprint(ident.CollisionDiagnostic(values.collision, ir.Provenance{}, ir.Provenance{})), nil
	},
	"FromIR": func(values coldValues) (string, error) {
		name, err := ident.FromIR(ir.NamingFor(userSource), values.tables)
		return fmt.Sprint(name), err
	},
	"Name.Extended": func(values coldValues) (string, error) {
		extended, err := values.user.Extended(values.extension)
		return fmt.Sprint(extended), err
	},
	"NewByteLimit": func(coldValues) (string, error) {
		limit, err := ident.NewByteLimit(16)
		return fmt.Sprint(limit), err
	},
	"FromOwnerPath": func(values coldValues) (string, error) {
		name, err := ident.FromOwnerPath([]ir.Naming{ir.NamingFor(userSource), {Hint: "item"}}, values.tables)
		return fmt.Sprint(name), err
	},
	"NewRuneSet": func(values coldValues) (string, error) {
		set, err := ident.NewRuneSet(values.categories, values.ranges)
		return fmt.Sprint(set.Contains(values.cases, 'b')), err
	},
	"NewScope": func(values coldValues) (string, error) {
		scope, err := ident.NewScope(ident.Folded, values.reserved, ident.EscapeUnderscore)
		return fmt.Sprint(scope.IsReserved("Default")), err
	},
	"NewTables": func(values coldValues) (string, error) {
		_, err := ident.NewTables(values.acronyms, values.characterNames, values.cases)
		return "", err
	},
	"PathRole.Validate": func(values coldValues) (string, error) { return "", values.path.Validate(values.tables) },
	"Render": func(values coldValues) (string, error) {
		rendered, err := ident.Render("", values.user, values.role, values.tables)
		return fmt.Sprint(rendered), err
	},
	"RenderPathSegment": func(values coldValues) (string, error) {
		path, err := ident.RenderPathSegment(values.user, values.path, values.tables)
		return fmt.Sprint(path), err
	},
	"Resolve": func(values coldValues) (string, error) {
		symbols, collisions, err := ident.Resolve(values.scope, values.tables, values.members)
		return fmt.Sprint(symbols, collisions), err
	},
	"Role.Validate": func(values coldValues) (string, error) { return "", values.role.Validate(values.tables) },
	"RuneSet.Contains": func(values coldValues) (string, error) {
		return fmt.Sprint(values.unwritable.Contains(values.cases, '\u0301')), nil
	},
	"Scope.IsReserved": func(values coldValues) (string, error) { return fmt.Sprint(values.scope.IsReserved("Default")), nil },
	"UnicodeCaseTables": func(coldValues) (string, error) {
		tables, err := ident.UnicodeCaseTables("17.0.0")
		return fmt.Sprint(tables.ToUpper('\u0264')), err
	},
}
