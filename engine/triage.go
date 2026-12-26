// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package engine

import (
	"context"
	"fmt"

	"github.com/dexpace/morphic/engine/triage"
)

// ReadTriage reads the triage file at path, a regular file as a spec is, for
// RunOptions.Triage: no further than 16 MiB, and decoded and checked as
// triage.Decode says. A file it cannot read, one past the bound and one Decode
// refuses are each an error naming path.
func ReadTriage(ctx context.Context, path string) ([]triage.Rule, error) {
	data, err := readConfigurationFile(ctx, "triage file", path)
	if err != nil {
		return nil, err
	}
	rules, err := triage.Decode(data)
	if err != nil {
		return nil, fmt.Errorf("engine: triage file %q: %w", path, err)
	}
	return rules, nil
}
