// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package compilerkit

import (
	"context"

	"github.com/dexpace/morphic/ir"
)

// Violations is the refusals Finish would hand over, read without finishing, so
// a test can observe each step that records one.
func (t *TypeInterner) Violations() []string { return t.refused }

// RunFixups is runFixups, for the tests that drive a settlement on its own.
func (t *TypeInterner) RunFixups(ctx context.Context) []ir.Diagnostic { return t.runFixups(ctx) }

// Fulfil is fulfil, for the tests that drive the promised builds on their own.
func (t *TypeInterner) Fulfil(ctx context.Context) []ir.Diagnostic { return t.fulfil(ctx) }

// Len is how many types t interns, for the tests that count what a step
// interns without finishing.
func (t *TypeInterner) Len() int { return len(t.reg) }
