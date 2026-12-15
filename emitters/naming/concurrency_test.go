// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/naming"
	"github.com/dexpace/morphic/ir"
)

// TestValues_AreSafeForConcurrentUse calls every function that reads a value
// the package built over one set of them from several goroutines, which make
// the first calls on it, as the package's doc says a target may, and requires
// each to answer as a serial call over a second set built alike does. A function writing a shared
// value, on its first call or on any, is what `make race` reports here;
// without the race detector, the test holds the answers alone.
func TestValues_AreSafeForConcurrentUse(t *testing.T) {
	t.Parallel()
	const goroutines = 8
	want, err := newSharedValues(t).answer()
	require.NoError(t, err)
	values := newSharedValues(t)
	answers, errs := make([]string, goroutines), make([]error, goroutines)
	var group sync.WaitGroup
	for i := range goroutines {
		group.Go(func() { answers[i], errs[i] = values.answer() })
	}
	group.Wait()
	for i := range goroutines {
		require.NoError(t, errs[i], "goroutine %d", i)
		assert.Equal(t, want, answers[i], "goroutine %d", i)
	}
}

// sharedValues are the built values every goroutine of
// TestValues_AreSafeForConcurrentUse reads.
type sharedValues struct {
	user       naming.Name
	spelled    naming.Name
	tables     naming.Tables
	cases      naming.CaseTables
	scope      naming.Scope
	role       naming.Role
	path       naming.PathRole
	unwritable naming.RuneSet
}

// newSharedValues builds the values: two names that render alike, tables with
// an acronym they use, a scope reserving a name, a capped role writing marks by
// name, a path role, and a rune set.
func newSharedValues(t *testing.T) sharedValues {
	t.Helper()
	cases := caseTables(t)
	tables, err := naming.NewTables(map[string]string{"id": "ID"}, naming.CharacterNamesVersion1(), cases)
	require.NoError(t, err)
	user, err := naming.NameOf(ir.NamingFor(userSource), tables)
	require.NoError(t, err)
	spelled, err := naming.NameOf(ir.NamingFor(spelledSource), tables)
	require.NoError(t, err)
	role := goField(t)
	role.PathCap = capAt(t, 16)
	return sharedValues{user: user, spelled: spelled, tables: tables, cases: cases,
		scope: scopeOf(t, naming.Folded, "default"), role: role, path: pathRole(t, "pkg", 16), unwritable: marks(t)}
}

// The sources of the two names, which differ in their words and render alike
// under the acronym id.
const (
	userSource    = "user_id_caf\u00e9_\u0301x"
	spelledSource = "user_i_d_caf\u00e9_\u0301x"
)

// answer names the shared names, which meet, and one extended, each way the
// package does over the shared values, and returns every answer as one text.
func (values sharedValues) answer() (string, error) {
	user, spelled := values.user, values.spelled
	read, readErr := naming.NameOf(ir.NamingFor(userSource), values.tables)
	extended, extendErr := user.Extended([]string{"create"})
	_, tablesErr := naming.NewTables(map[string]string{"id": "ID"}, naming.CharacterNamesVersion1(), values.cases)
	if err := errors.Join(readErr, extendErr, tablesErr); err != nil {
		return "", err
	}
	rendered, renderErr := naming.Render("", user, values.role, values.tables)
	other, otherErr := naming.Render("", spelled, values.role, values.tables)
	created, createdErr := naming.Render("", extended, values.role, values.tables)
	path, pathErr := naming.PathName(user, values.path, values.tables)
	symbols, meetings, resolveErr := naming.Resolve(values.scope, values.tables, []naming.Member{
		{ID: "a", Name: user, Rendered: rendered}, {ID: "b", Name: spelled, Rendered: other},
	})
	if err := errors.Join(renderErr, otherErr, createdErr, pathErr, resolveErr); err != nil {
		return "", err
	}
	if len(meetings) == 0 {
		return "", fmt.Errorf("%v and %v met in no scope", rendered, other)
	}
	collision := naming.Collision(meetings[0], ir.Provenance{}, ir.Provenance{})
	return fmt.Sprint(read, rendered, other, created, path, symbols, meetings, collision.Message,
		values.scope.Reserves("Default"), values.unwritable.Holds(values.cases, '\u0301'),
		values.cases.ToUpper('\u0264'), values.cases.Is(naming.Mark, '\u0301')), nil
}
