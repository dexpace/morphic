// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package manifest

import (
	"fmt"
	"path"
	"strconv"

	"github.com/dexpace/morphic/pathquote"
)

// TemporaryPath returns the temporary path through which trackedPath is
// replaced (docs/emitters/write-integrate.md): in trackedPath's directory, a
// dot, its file's name and number in decimal, the path a pending manifest
// records and checkTemporaryFile reads back. It refuses a negative number and
// a path that is not clean, local and forward-slashed, but not a reserved
// name, so it names the manifest's own temporary file too.
func TemporaryPath(trackedPath string, number int64) (string, error) {
	if number < 0 {
		return "", fmt.Errorf("temporary path of %s: number %d is negative", pathquote.Quote(trackedPath), number)
	}
	if err := checkLocalPath(trackedPath); err != nil {
		return "", fmt.Errorf("temporary path: %w", err)
	}
	directory, name := path.Split(trackedPath)
	return directory + "." + name + strconv.FormatInt(number, 10), nil
}
