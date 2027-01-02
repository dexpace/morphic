// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapicases

import (
	_ "embed" // the baselines are embedded files
	"fmt"

	"github.com/dexpace/morphic/internal/harness"
)

// The baselines of what each case oracle finds at the core cases, and at the
// cases outside it that what the core cases find does not explain.
var (
	//go:embed testdata/spelling.txt
	spellingBaseline string
	//go:embed testdata/presence.txt
	presenceBaseline string
	//go:embed testdata/instances.txt
	instanceBaseline string
	//go:embed testdata/full/spelling.txt
	spellingFull string
	//go:embed testdata/full/presence.txt
	presenceFull string
	//go:embed testdata/full/instances.txt
	instanceFull string
)

// FullBaseline returns what case oracle oracle is known to find at every case:
// the lines at the core cases, and those at cases outside the core. A name
// listed in both is an error.
func FullBaseline(oracle harness.Oracle) (harness.FindingsBaseline, error) {
	core, full, err := baselines(oracle)
	if err != nil {
		return nil, err
	}
	return harness.ReadFindingsBaseline([]byte(core + "\n" + full))
}

// baselines returns the text of oracle's baseline at the core cases and of its
// baseline outside them.
func baselines(oracle harness.Oracle) (core, full string, err error) {
	switch oracle {
	case harness.OracleSpelling:
		return spellingBaseline, spellingFull, nil
	case harness.OraclePresence:
		return presenceBaseline, presenceFull, nil
	case harness.OracleInstance:
		return instanceBaseline, instanceFull, nil
	default:
		return "", "", fmt.Errorf("openapicases: oracle %q keeps no baseline", oracle)
	}
}
