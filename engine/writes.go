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
	"github.com/dexpace/morphic/engine/filesync"
	"github.com/dexpace/morphic/engine/generation"
	"github.com/dexpace/morphic/engine/project"
	"github.com/dexpace/morphic/ir"
)

// buildIdentity returns what a manifest records of the build that generated
// it (manifest.Inputs.MorphicBuild): Morphic's version, a space, and the Go
// release that built it, the runtime's where info is nil or names none.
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

// reconcileWrites reconciles each generation's writes and prunes under the
// output root its target's project entry names, in key order, before the run's
// verdict (docs/emitters/write-integrate.md): reconciliation reads each root
// and writes nothing. Each changeset records the document, the plan, the build
// and the target's configuration it was made from. It returns the changesets
// and their diagnostics, each changeset's in turn.
func reconcileWrites(ctx context.Context, identity string, projectConfig project.Config, generated generation.Result) ([]filesync.Changeset, []ir.Diagnostic, error) {
	changesets := make([]filesync.Changeset, 0, len(generated.TargetOutputs))
	var diagnostics []ir.Diagnostic
	for _, targetGeneration := range generated.TargetOutputs {
		configurationDigest := sha256.Sum256([]byte(targetGeneration.Configuration.Canonical))
		inputs := manifest.Inputs{
			DocumentDigest: generated.DocumentDigest, PlanDigest: generated.PlanDigest, MorphicBuild: identity,
			ConfigDigest: hex.EncodeToString(configurationDigest[:]),
		}
		changeset, found, err := filesync.Reconcile(ctx, projectConfig.Targets[targetGeneration.Target].Output, targetGeneration, inputs)
		if err != nil {
			return nil, nil, fmt.Errorf("engine: %w", err)
		}
		changesets = append(changesets, changeset)
		diagnostics = append(diagnostics, found...)
	}
	return changesets, diagnostics, nil
}
