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

// ReplaceInWith is replaceIn with its creation and rename handed in, for the
// external tests.
func ReplaceInWith(ctx context.Context, root *os.Root, name, temp string, fill func(io.Writer) error,
	create func(dir *os.Root, temp string, perm fs.FileMode) (File, error),
	rename func(dir *os.Root, temp, base string) error,
) error {
	return replaceIn(ctx, root, name, temp, fill, steps{create: create, rename: rename})
}

// DiskSteps returns ReplaceIn's own creation and rename, which a test's
// double wraps.
func DiskSteps() (create func(dir *os.Root, temp string, perm fs.FileMode) (File, error),
	rename func(dir *os.Root, temp, base string) error,
) {
	disk := diskSteps()
	return disk.create, disk.rename
}
