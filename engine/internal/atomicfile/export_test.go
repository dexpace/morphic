// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package atomicfile

import (
	"context"
	"io"
	"io/fs"
	"os"
)

// ReplaceWithChmod is replace, for the external tests.
var ReplaceWithChmod = replace

// File is file, which a test's double implements.
type File = file

// ReplaceInWith is replaceInRoot with its creation and rename handed in, for
// the external tests.
func ReplaceInWith(ctx context.Context, root *os.Root, name, temporary string, fill func(io.Writer) error,
	create func(directory *os.Root, temporary string, permissions fs.FileMode) (File, error),
	rename func(directory *os.Root, temporary, base string) error,
) error {
	return replaceInRoot(ctx, root, name, temporary, fill, fileOperations{create: create, rename: rename})
}

// DiskOperations returns ReplaceInRoot's own creation and rename, which a
// test's double wraps.
func DiskOperations() (create func(directory *os.Root, temporary string, permissions fs.FileMode) (File, error),
	rename func(directory *os.Root, temporary, base string) error,
) {
	disk := diskOperations()
	return disk.create, disk.rename
}
