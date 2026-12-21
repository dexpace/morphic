// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"runtime"
	"runtime/debug"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/artifacts"
	"github.com/dexpace/morphic/engine/emit"
	"github.com/dexpace/morphic/engine/project"
	"github.com/dexpace/morphic/ir"
)

// buildIdentity returns what a manifest records of the build that generated
// it (manifest.Inputs.Emitter): Morphic's version, a space, and the Go release
// that built it, the runtime's where info is nil or names none.
func buildIdentity(info *debug.BuildInfo) string {
	release := runtime.Version()
	if info != nil && info.GoVersion != "" {
		release = info.GoVersion
	}
	return ModuleVersion(info) + " " + release
}

// readBuildIdentity is buildIdentity of the running binary's build.
func readBuildIdentity() string {
	info, _ := debug.ReadBuildInfo()
	return buildIdentity(info)
}

// planWrites plans each generation's writes and prunes under the output root
// its target's project entry names, in key order, before the run's verdict
// (docs/emitters/write-integrate.md): planning reads each root and writes
// nothing. Each plan records the document, the plan, the build and the
// target's configuration it was made from. It returns the plans and their
// findings, each plan's in turn.
func planWrites(ctx context.Context, identity string, configured project.Project, generated emit.Result) ([]artifacts.Planned, []ir.Diagnostic, error) {
	writes := make([]artifacts.Planned, 0, len(generated.Generations))
	var findings []ir.Diagnostic
	for _, targetGeneration := range generated.Generations {
		configuration := sha256.Sum256([]byte(targetGeneration.Configuration.Canonical))
		inputs := manifest.Inputs{
			Doc: generated.DocumentDigest, Plan: generated.PlanVersion, Emitter: identity,
			Config: hex.EncodeToString(configuration[:]),
		}
		planned, found, err := artifacts.Plan(ctx, configured.Targets[targetGeneration.Target].Output, targetGeneration, inputs)
		if err != nil {
			return nil, nil, fmt.Errorf("engine: plan the writes of target %q: %w", targetGeneration.Target, err)
		}
		writes = append(writes, planned)
		findings = append(findings, found...)
	}
	return writes, findings, nil
}
