// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package triage applies a caller's rules to a run's diagnostics. A rule names
// one diagnostic code, exactly, and either overrides its severity, everywhere
// or at one place, or suppresses the diagnostics at one place, so they fail no
// run. It decides no verdict: the engine evaluates the resulting findings at
// its threshold, and engine/report renders them (architecture §4).
package triage
