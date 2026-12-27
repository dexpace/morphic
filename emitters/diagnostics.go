// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters

import (
	"fmt"
	"slices"
	"strings"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irverify"
)

// validateDiagnostics returns nil for findings of the target keyed key that
// irverify.VerifyDiagnostics admits against sources, and that are each coded in
// a namespace the target may report (checkCode); otherwise an error naming a
// rule broken, which a checked call reports as the target's breach
// (docs/emitters/contract/emitter.md#the-codes-a-target-reports). Against no
// sources, a provenance is in range only where it is ir.NoSource.
func validateDiagnostics(key TargetKey, diags []ir.Diagnostic, sources []ir.SourceInfo) error {
	if violations := irverify.VerifyDiagnostics(diags, sources); len(violations) > 0 {
		return fmt.Errorf("finding breaks %s at %s", violations[0].Code, violations[0].Path)
	}
	for index, diag := range diags {
		if err := checkCode(key, diag.Code); err != nil {
			return fmt.Errorf("diagnostic %d: %w", index, err)
		}
	}
	return nil
}

// checkCode returns nil for a code the target keyed key may report:
// emitters/<key>/<name>, its key whole, or emitters/ident/<name> for a finding
// it relays, where name is one segment, so keys "mock" and "mock/go" never
// share a code. Otherwise it returns an error naming the rule broken.
func checkCode(key TargetKey, code string) error {
	name, found := strings.CutPrefix(code, "emitters/"+string(key)+"/")
	if !found {
		name, found = strings.CutPrefix(code, "emitters/"+string(kernelIdent)+"/")
	}
	if !found {
		return fmt.Errorf("code %s is in neither emitters/%s/ nor emitters/%s/", quoteBounded(code), key, kernelIdent)
	}
	if err := checkSegment(name); err != nil {
		return fmt.Errorf("code %s: %w", quoteBounded(code), err)
	}
	return nil
}

// refuseNoArtifacts returns an error naming the first of diags coded
// emitters/<key>/no-artifacts, a code saying a generation wrote nothing, with
// why: what makes that false of the call that returned it. It returns nil
// where none is so coded (docs/emitters/emit/rules.md). A checked call reports
// the error as the target's breach.
func refuseNoArtifacts(key TargetKey, diags []ir.Diagnostic, why string) error {
	code := noArtifactsCode(key)
	for index, diag := range diags {
		if diag.Code == code {
			return fmt.Errorf("diagnostic %d is coded %s, but %s", index, code, why)
		}
	}
	return nil
}

// noArtifactsCode returns emitters/<key>/no-artifacts, the code with which
// the target keyed key says a generation wrote nothing
// (docs/emitters/emit/rules.md).
func noArtifactsCode(key TargetKey) string {
	return "emitters/" + string(key) + "/no-artifacts"
}

// copyDiagnostics returns a deep copy of diags, each Related list copied too:
// a Provenance holds no slice, so this copies a diagnostic whole. A target may
// keep what it returned and change it later, and what a checked call checked
// must be what its caller holds.
func copyDiagnostics(diags []ir.Diagnostic) []ir.Diagnostic {
	copied := slices.Clone(diags)
	for index := range copied {
		copied[index].Related = slices.Clone(copied[index].Related)
	}
	return copied
}
