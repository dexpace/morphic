// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package engine

import (
	"context"
	"fmt"

	"github.com/dexpace/morphic/engine/docloader"
)

// maxConfigurationBytes bounds a file that configures a run, a triage file or a
// project file, 16 MiB. A rule and a target each take a few hundred bytes, so
// the bound holds one for each of tens of thousands of findings, past what the
// largest spec measured reports.
const maxConfigurationBytes = 16 << 20

// readConfigurationFile reads the file at path, a regular file and never a URL,
// no further than maxConfigurationBytes. A file it cannot read and one past the
// bound are each an error naming path and what the file is, as noun says it.
func readConfigurationFile(ctx context.Context, noun, path string) ([]byte, error) {
	data, err := docloader.ReadRegularFile(ctx, path, maxConfigurationBytes)
	if err != nil {
		return nil, fmt.Errorf("engine: read %s %q: %w", noun, path, err)
	}
	if len(data) > maxConfigurationBytes {
		return nil, fmt.Errorf("engine: %s %q holds more than %d bytes", noun, path, maxConfigurationBytes)
	}
	return data, nil
}
