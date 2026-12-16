// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package manifest

import (
	"fmt"
	"path"
	"strconv"
)

// TemporaryPath returns the temporary file through which listedPath is
// replaced (docs/emitters/write-integrate.md): in listedPath's directory, a
// dot, its file's name and number in decimal, the name a pending manifest
// records and checkTemporaryFile reads back. It refuses a negative number and
// a path that is not clean, local and forward-slashed, but not a reserved
// name, so it names the manifest's own temporary file too.
func TemporaryPath(listedPath string, number int64) (string, error) {
	if number < 0 {
		return "", fmt.Errorf("temporary path of %.64q: number %d is negative", listedPath, number)
	}
	if err := checkLocalPath(listedPath); err != nil {
		return "", fmt.Errorf("temporary path: %w", err)
	}
	directory, name := path.Split(listedPath)
	return directory + "." + name + strconv.FormatInt(number, 10), nil
}
