// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emittertest

import "io/fs"

// ConfigureOn is configure, for the external tests.
var ConfigureOn = configure

// CompareTreeOn is compareTree, for the external tests.
var CompareTreeOn = compareTree

// CompareOrUpdateTree is compareOrUpdateTree, for the external tests.
var CompareOrUpdateTree = compareOrUpdateTree

// TreeOperations is treeOperations, for the external tests.
type TreeOperations = treeOperations

// OperationsOf returns the tree operations of the disk, each of remove,
// mkdirAll and writeFile that is not nil taking its place.
func OperationsOf(remove func(string) error, mkdirAll func(string, fs.FileMode) error,
	writeFile func(string, []byte, fs.FileMode) error,
) TreeOperations {
	operations := diskOperations()
	if remove != nil {
		operations.remove = remove
	}
	if mkdirAll != nil {
		operations.mkdirAll = mkdirAll
	}
	if writeFile != nil {
		operations.writeFile = writeFile
	}
	return operations
}
