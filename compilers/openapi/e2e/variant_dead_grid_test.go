// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// TestCompile_AUnionBesideAnyRestDrawsOneWarningPerUnionAtMost holds every schema of a
// grid, a rest of the allOf beside a union of two branches (a string, a
// boolean, a $ref to an object, null), written beside the allOf and on an
// entry, as a oneOf and an anyOf, to one warning per union at most, a rest
// that is a union being one, each at its own pointer: a dead branch's at
// the schema beside a rest admitting objects alone, else at the union keyword,
// as where the nullable-inference policy lifts the null of a union no branch
// of which lives (docs/compilers/openapi.md#union-beside-structure).
func TestCompile_AUnionBesideAnyRestDrawsOneWarningPerUnionAtMost(t *testing.T) {
	t.Parallel()
	rests := map[string]string{
		"str": "{$ref: '#/components/schemas/Str'}", "obj": "{$ref: '#/components/schemas/Obj'}",
		"enum": "{enum: [a, b]}", "union": "{oneOf: [{$ref: '#/components/schemas/Str'}, {type: integer}]}",
		"missing": "{$ref: '#/components/schemas/Missing'}", "top": "{}", "objtype": "{type: object}",
	}
	branches := []string{"{type: string}", "{type: boolean}", "{$ref: '#/components/schemas/Obj'}", "{type: 'null'}"}
	schemas := []string{"Str: {type: string}", "Obj: {type: object, properties: {a: {type: string}}}"}
	objects := map[string]bool{}
	for rest, written := range rests {
		for i := range branches {
			for j := i + 1; j < len(branches); j++ {
				for _, keyword := range []string{"oneOf", "anyOf"} {
					union := fmt.Sprintf("%s: [%s, %s]", keyword, branches[i], branches[j])
					beside := fmt.Sprintf("G%s%d%d%sBeside", rest, i, j, keyword)
					entry := fmt.Sprintf("G%s%d%d%sEntry", rest, i, j, keyword)
					schemas = append(schemas, beside+": {allOf: ["+written+"], "+union+"}",
						entry+": {allOf: ["+written+", {"+union+"}]}")
					// The null branch is the last; beside an object it is lifted
					// where the other branch, no $ref to an object, is dead.
					lifted := j == len(branches)-1 && i != 2
					objects[beside] = (rest == "obj" || rest == "objtype") && !lifted
					objects[entry] = objects[beside]
				}
			}
		}
	}
	_, diags := compileAnnotationSpec(t, "grid", admissionSpec("3.1.0", "", schemas...))
	warned, warnedAt := map[string][]string{}, map[string]map[string]bool{}
	for _, diagnostic := range diags {
		if diagnostic.Severity == ir.SeverityWarning {
			at := strings.TrimPrefix(string(diagnostic.Provenance.Pointer), "/components/schemas/")
			name, union, _ := strings.Cut(at, "/")
			warned[name] = append(warned[name], diagnostic.Message)
			if warnedAt[name] == nil {
				warnedAt[name] = map[string]bool{}
			}
			warnedAt[name][at] = true
			if strings.Contains(diagnostic.Message, "branches") && !strings.HasPrefix(name, "Gunion") {
				assert.Equal(t, objects[name], union == "", "%s: a dead branch is reported at the schema beside objects alone, "+
					"else at its union: %s", at, diagnostic.Message)
			}
		}
	}
	for name, messages := range warned {
		unions := 1
		if strings.HasPrefix(name, "Gunion") {
			unions = 2
		}
		assert.LessOrEqual(t, len(messages), unions, "%s: %q", name, messages)
		assert.Len(t, warnedAt[name], len(messages), "%s: each warning at its own union: %q", name, messages)
	}
	assert.NotEmpty(t, warned, "the grid reaches the reports")
}
