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

// TestValues_AreSafeForConcurrentUse calls the package's functions over one
// set of built values from several goroutines at once, as its doc says a
// target may, and requires each to answer as a serial call does. A function
// writing a shared value is what `make race` reports here; without the race
// detector, the test holds the answers alone.
func TestValues_AreSafeForConcurrentUse(t *testing.T) {
	t.Parallel()
	const goroutines = 8
	values := sharedValues{tables: tablesOf(t), cases: caseTables(t), scope: scopeOf(t, naming.Folded, "default"),
		role: goField(t), path: pathRole(t, "pkg", 16), unwritable: marks(t)}
	values.role.PathCap = capAt(t, 16)
	want, err := values.answer()
	require.NoError(t, err)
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
	tables     naming.Tables
	cases      naming.CaseTables
	scope      naming.Scope
	role       naming.Role
	path       naming.PathRole
	unwritable naming.RuneSet
}

// answer names one name each way the package does, over the shared values,
// and returns every answer as one text.
func (values sharedValues) answer() (string, error) {
	name, err := naming.NameOf(ir.NamingFor("caf\u00e9_default_\u0301x"), values.tables)
	if err != nil {
		return "", err
	}
	rendered, renderErr := naming.Render("", name, values.role, values.tables)
	path, pathErr := naming.PathName(name, values.path, values.tables)
	symbols, meetings, resolveErr := naming.Resolve(values.scope, values.tables, []naming.Member{
		{ID: "a", Name: name, Rendered: rendered}, {ID: "b", Name: name, Rendered: rendered},
	})
	if err := errors.Join(renderErr, pathErr, resolveErr); err != nil {
		return "", err
	}
	return fmt.Sprint(rendered, path, symbols, meetings, values.scope.Reserves("Default"),
		values.unwritable.Holds(values.cases, '\u0301'), values.cases.ToUpper('\u0264')), nil
}
