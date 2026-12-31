// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emitters_test

import (
	"slices"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters"
)

// The rules a key breaks, each as TargetKey.Validate's error words it.
const (
	ruleEmpty    = "is empty"
	ruleBegins   = "begins with"
	ruleHolds    = "holds"
	ruleReserved = "names the kernel package"
)

// keyRefusal is a key Validate refuses, the segment its error names and the
// rule that segment breaks.
type keyRefusal struct {
	name, segment, rule string
	key                 emitters.TargetKey
}

// TestValidate_Refuses breaks each rule of a key in a row of its own, at the
// first segment and at a later one, and names each kernel package as the
// whole key and as its first segment. It refuses the character just past
// each end of a to z and just past 9, as TestValidate_Admits admits each end;
// "/", just before 0, parts segments, so a code's name refuses it
// (TestGenerate_RefusesABreachOfTheFindings). Each error names the segment
// and the rule it breaks, and a character the rule refuses is quoted whole: a
// multibyte one as itself, an invalid byte as its escape.
func TestValidate_Refuses(t *testing.T) {
	t.Parallel()
	// The last elements of the kernel's package paths, written out so a row
	// refuses each by name.
	kernelPackages := []string{
		"pathfold", "pathfmt", "jsonerror", "symbolkey", "options", "plan", "naming", "typemap", "runtimepolicy",
		"hints", "vendorextensions", "refine", "layout", "docrefs", "manifest", "surface",
	}
	kernelRows := make([]keyRefusal, 0, 2*len(kernelPackages))
	for _, kernel := range kernelPackages {
		kernelRows = append(kernelRows,
			keyRefusal{name: "the kernel package " + kernel, key: emitters.TargetKey(kernel), segment: kernel, rule: ruleReserved},
			keyRefusal{name: "the kernel package " + kernel + " as the first segment", key: emitters.TargetKey(kernel + "/x"), segment: kernel, rule: ruleReserved})
	}
	tests := slices.Concat([]keyRefusal{
		{name: "an empty key", key: "", segment: "", rule: ruleEmpty},
		{name: "an empty segment between two", key: "a//b", segment: "", rule: ruleEmpty},
		{name: "an empty last segment", key: "go/", segment: "", rule: ruleEmpty},
		{name: "an empty first segment", key: "/go", segment: "", rule: ruleEmpty},
		{name: "a dash first", key: "-go", segment: "-go", rule: ruleBegins},
		{name: "a dash first in a later segment", key: "go/-x", segment: "-x", rule: ruleBegins},
		{name: "an uppercase letter", key: "Go", segment: "Go", rule: ruleHolds + ` "G"`},
		{name: "an underscore", key: "go_x", segment: "go_x", rule: ruleHolds + ` "_"`},
		{name: "a colon, just after 9", key: "go:x", segment: "go:x", rule: ruleHolds + ` ":"`},
		{name: "a grave accent, just before a", key: "go`", segment: "go`", rule: ruleHolds + " \"`\""},
		{name: "a left brace, just after z", key: "go{", segment: "go{", rule: ruleHolds + ` "{"`},
		{name: "a multibyte letter", key: "gö", segment: "gö", rule: ruleHolds + ` "ö"`},
		{name: "an invalid byte", key: "go\xff", segment: "go\xff", rule: ruleHolds + ` "\xff"`},
	}, kernelRows)
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.key.Validate()
			require.Error(t, err)
			assert.NotErrorIs(t, err, emitters.ErrContract, "a key's error is plain until Register wraps it")
			assert.Contains(t, err.Error(), "segment "+strconv.Quote(tc.segment)+" "+tc.rule)
		})
	}
}

// TestValidate_Admits holds the rule to the keys it is written for: a
// language, a language on a platform, a target for a language, a segment
// opening on a digit, a kernel package's name past the first segment, and a
// first segment that only begins with one, since the rule reserves the name
// and not its prefixes. A segment holding each end of the ranges a segment
// may hold, a, z, 0 and 9, is admitted too.
func TestValidate_Admits(t *testing.T) {
	t.Parallel()
	for _, key := range []emitters.TargetKey{"go", "kotlin-jvm", "mock/go", "0go", "go/plan", "planner", "options-x", "az09"} {
		assert.NoError(t, key.Validate(), key)
	}
}
