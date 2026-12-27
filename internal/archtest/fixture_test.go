// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package archtest_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"github.com/stretchr/testify/require"
)

// parseSyntheticFile parses src as the file name for an in-memory test fixture.
func parseSyntheticFile(t *testing.T, fset *token.FileSet, name, src string, mode parser.Mode) *ast.File {
	t.Helper()
	f, err := parser.ParseFile(fset, name, src, mode)
	require.NoError(t, err)
	return f
}

// typeCheckSyntheticPackage type-checks files as the package path, reading what
// each imports from imported and then from fallback, where there is one, and
// fails the test where they cannot: a fixture that does not type-check proves
// nothing.
func typeCheckSyntheticPackage(t *testing.T, fset *token.FileSet, path string, files []*ast.File, info *types.Info,
	imported map[string]*types.Package, fallback types.Importer,
) *types.Package {
	t.Helper()
	conf := types.Config{Importer: importerFunc(func(imports string) (*types.Package, error) {
		if pkg, ok := imported[imports]; ok {
			return pkg, nil
		}
		if fallback != nil {
			return fallback.Import(imports)
		}
		return nil, fmt.Errorf("%s imports %s, which is not built before it", path, imports)
	})}
	pkg, err := conf.Check(path, fset, files, info)
	require.NoError(t, err, "the synthetic package must type-check, or it proves nothing")
	return pkg
}
