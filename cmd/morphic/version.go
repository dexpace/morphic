// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package main

import "github.com/dexpace/morphic/ir"

// versionTemplate is what --version prints: the build, then the IR schema it
// writes, which is what a consumer storing the output has to pin. The schema's
// version is a constant of the build, so it is spliced in here rather than
// looked up per run.
const versionTemplate = "{{.DisplayName}} version {{.Version}}\nIR schema " + ir.IRVersion + "\n"
