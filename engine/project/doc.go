// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package project holds the project configuration a run generates from
// (docs/emitters/contract/project.md): the plan's policy, and for each target
// its output root and its options, undecoded. Decode reads the file strictly,
// as every versioned configuration is read, resolving a relative output
// against the file's directory; Validate holds a project to what every run
// needs of one, however it was built; ValidateUpgradeReport holds the findings
// a caller hands a run beside a project to the upgrade reports Decode returns.
package project
